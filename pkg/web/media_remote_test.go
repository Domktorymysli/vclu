package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/media"
	"github.com/gin-gonic/gin"
)

// Remote /media/ (#441): through the tunnel and on the LAN listener only pictures a remote
// dashboard names for the viewer, at fixed widths, within limits per member and per home.

const remoteMediaDashboards = `
Dashboard.new('r'):name('Dom'):remote():theme({ wallpaper = 'media:tlo' })
  :section('S'):image('i', 'Salon', 'media:salon'):image('p', 'Plan', 'media:plan', { remote = false })
  :image('m', 'Mała', 'media:mala'):image('d', 'Duża', 'media:duza')
  :build()
Dashboard.new('h'):name('W domu'):section('S'):image('i', 'Kuchnia', 'media:kuchnia'):build()
Dashboard.new('g'):name('Gosia'):remote():roles('gosia'):section('S'):image('i', 'Gosia', 'media:gosia'):build()
Dashboard.new('pin'):name('Ogród'):remote({ pin = true }):pin('1234')
  :section('S'):image('i', 'Ogród', 'media:ogrod'):build()
`

type remoteMediaRig struct {
	s       *Server
	store   *media.Store
	tunnel  http.Handler
	lan     http.Handler
	panel   http.Handler
	token   string
	now     time.Time
	urls    map[string]string
	cookies []*http.Cookie
}

func newRemoteMediaRig(t *testing.T) *remoteMediaRig {
	t.Helper()
	dashCache.Invalidate()
	dashPinLocks = newPinLockout()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	store, err := media.Open(filepath.Join(t.TempDir(), "media"))
	if err != nil {
		t.Fatal(err)
	}
	engine.SetMediaResolver(store.URL)
	if _, err := engine.Execute(remoteMediaDashboards); err != nil {
		t.Fatal(err)
	}
	rig := &remoteMediaRig{store: store, now: time.Unix(1_000_000, 0), urls: map[string]string{}}
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine,
		calendarLimiter: newCalendarLimiter(), live: newLiveFeeds()}
	t.Cleanup(s.live.shutdown)
	s.mediaLimits = newMediaLimiter(func() time.Time { return rig.now })
	s.SetMediaStore(store)
	gin.SetMode(gin.TestMode)
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	g, err := s.local.Issue("cloud:12", install12)
	if err != nil {
		t.Fatal(err)
	}
	m := members(1, "member", install12)
	for i := 1; i <= 8; i++ {
		m.Members = append(m.Members, proto.Member{User: fmt.Sprintf("cloud:%d", i), Role: "member"})
	}
	s.local.SetMembers(m)
	panel := gin.New()
	panel.GET("/media/:file", s.handleMediaFile)
	rig.s, rig.tunnel, rig.lan, rig.panel, rig.token = s, s.TunnelHandler(), s.LocalHandler(), panel, g.Token
	// salon is wide enough for every copy but 2048, mala narrower than the smallest width
	for name, w := range map[string]int{"salon": 1200, "tlo": 900, "plan": 700, "kuchnia": 710,
		"gosia": 720, "ogrod": 730, "luzem": 740, "mala": 300} {
		it, err := store.Put(name, "", "test", mediaJPEG(t, w, w*2/3), false)
		if err != nil {
			t.Fatal(err)
		}
		rig.urls[name] = it.URL()
	}
	return rig
}

func (rig *remoteMediaRig) serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	for _, ck := range rig.cookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// via is a request through the cloud as actor (a member).
func (rig *remoteMediaRig) via(method, actor, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set(proto.HeaderActor, actor)
	req.Header.Set(proto.HeaderRole, "member")
	return rig.serve(rig.tunnel, req)
}

// onLAN is a request on the apps' LAN listener with cloud:12's local token.
func (rig *remoteMediaRig) onLAN(method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", "Bearer "+rig.token)
	return rig.serve(rig.lan, req)
}

// both runs f through the tunnel and on the LAN listener, as cloud:12.
func (rig *remoteMediaRig) both(f func(where string, get func(method, path string) *httptest.ResponseRecorder)) {
	f("tunnel", func(method, path string) *httptest.ResponseRecorder { return rig.via(method, "cloud:12", path) })
	f("LAN", rig.onLAN)
}

func (rig *remoteMediaRig) files(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(rig.store.Dir())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func (rig *remoteMediaRig) setRoles(roles ...string) {
	m := members(2, "member", install12)
	m.Members[0].Roles = roles
	for i := 1; i <= 8; i++ {
		m.Members = append(m.Members, proto.Member{User: fmt.Sprintf("cloud:%d", i), Role: "member"})
	}
	rig.s.local.SetMembers(m)
	rig.s.remoteRolesMu.Lock()
	rig.s.remoteRolesCache = nil
	rig.s.remoteRolesMu.Unlock()
}

// A picture a remote dashboard names goes to its member with the panel's headers; one the
// viewer may not see and one that does not exist get the same 404.
func TestRemoteMedia_Access(t *testing.T) {
	rig := newRemoteMediaRig(t)
	unknown := "/media/" + strings.Repeat("a", 64) + ".jpg"
	missing := rig.via("GET", "cloud:12", unknown)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("unknown picture: %d", missing.Code)
	}
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		for _, name := range []string{"salon", "tlo"} {
			w := get("GET", rig.urls[name])
			if w.Code != http.StatusOK {
				t.Fatalf("%s %s: %d", where, name, w.Code)
			}
			for k, v := range map[string]string{
				"Content-Type":           "image/jpeg",
				"Cache-Control":          "private, max-age=31536000, immutable",
				"X-Content-Type-Options": "nosniff",
			} {
				if got := w.Header().Get(k); got != v {
					t.Errorf("%s %s %s: %q, want %q", where, name, k, got, v)
				}
			}
			stored, _ := os.ReadFile(filepath.Join(rig.store.Dir(), strings.TrimPrefix(rig.urls[name], "/media/")))
			if !bytes.Equal(w.Body.Bytes(), stored) || w.Header().Get("Content-Length") != fmt.Sprint(len(stored)) {
				t.Errorf("%s %s: body %d B, want %d", where, name, w.Body.Len(), len(stored))
			}
			if h := get("HEAD", rig.urls[name]); h.Code != http.StatusOK || h.Body.Len() != 0 ||
				h.Header().Get("Content-Length") != fmt.Sprint(len(stored)) {
				t.Errorf("%s HEAD %s: %d, %d B, length %q", where, name, h.Code, h.Body.Len(), h.Header().Get("Content-Length"))
			}
		}
		// a widget with remote = false, a dashboard not remote, one whose roles leave the
		// viewer out, one behind a PIN not given, and a picture no dashboard names
		for _, name := range []string{"plan", "kuchnia", "gosia", "ogrod", "luzem"} {
			w := get("GET", rig.urls[name])
			if w.Code != http.StatusNotFound || w.Body.String() != missing.Body.String() ||
				w.Header().Get("Content-Type") != missing.Header().Get("Content-Type") {
				t.Errorf("%s %s: %d %q, want the unknown picture's 404", where, name, w.Code, w.Body.String())
			}
		}
	})

	// :roles() let in who has the role
	rig.setRoles("gosia")
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		if w := get("GET", rig.urls["gosia"]); w.Code != http.StatusOK {
			t.Errorf("%s with the role: %d", where, w.Code)
		}
	})
	// someone the members list does not name gets nothing
	if w := rig.via("GET", "cloud:99", rig.urls["salon"]); w.Code != http.StatusNotFound {
		t.Errorf("not a member: %d", w.Code)
	}
	// without the cloud's headers or a local token
	if w := rig.serve(rig.tunnel, httptest.NewRequest("GET", rig.urls["salon"], nil)); w.Code != http.StatusNotFound {
		t.Errorf("tunnel without an actor: %d", w.Code)
	}
	if w := rig.serve(rig.lan, httptest.NewRequest("GET", rig.urls["salon"], nil)); w.Code != http.StatusUnauthorized {
		t.Errorf("LAN without a token: %d", w.Code)
	}

	// the PIN dashboard's picture with its cookie
	rig.cookies = []*http.Cookie{{Name: "vclu_dash_pin", Value: rig.s.makeDashPinCookie("pin", "1234", time.Now().Add(time.Hour).Unix())}}
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		if w := get("GET", rig.urls["ogrod"]); w.Code != http.StatusOK {
			t.Errorf("%s with the PIN: %d", where, w.Code)
		}
	})
}

// ?w= takes only the fixed widths; the copies were made at upload and a request makes no file.
func TestRemoteMedia_Widths(t *testing.T) {
	rig := newRemoteMediaRig(t)
	before := rig.files(t)
	salon, _ := rig.store.Get("salon")
	for _, w := range []int{320, 640, 1080} {
		if !strings.Contains(strings.Join(before, " "), salon.ScaledFile(w)) {
			t.Errorf("no copy at %d right after the upload: %v", w, before)
		}
	}
	mala, _ := rig.store.Get("mala")
	if strings.Contains(strings.Join(before, " "), mala.Hash+"-") {
		t.Errorf("a copy of a picture narrower than every width: %v", before)
	}
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		for w, want := range map[int]int{320: 320, 640: 640, 1080: 1080, 2048: 1200} {
			r := get("GET", fmt.Sprintf("%s?w=%d", rig.urls["salon"], w))
			cfg, _, err := image.DecodeConfig(bytes.NewReader(r.Body.Bytes()))
			if r.Code != http.StatusOK || err != nil || cfg.Width != want || cfg.Height != want*800/1200 {
				t.Errorf("%s w=%d: %d %v %dx%d, want width %d", where, w, r.Code, err, cfg.Width, cfg.Height, want)
			}
			if r.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
				t.Errorf("%s w=%d: cache %q", where, w, r.Header().Get("Cache-Control"))
			}
		}
		// narrower than the width: as it is
		orig := get("GET", rig.urls["mala"])
		if r := get("GET", rig.urls["mala"]+"?w=640"); r.Code != http.StatusOK || !bytes.Equal(r.Body.Bytes(), orig.Body.Bytes()) {
			t.Errorf("%s a narrow picture at 640: %d, %d B (original %d B)", where, r.Code, r.Body.Len(), orig.Body.Len())
		}
		for _, q := range []string{"w=100", "w=0", "w=0320", "w=320&w=640", "w=320&x=1", "x=1", "W=320", "w", "w=", "w=320%00", "w=+320"} {
			if r := get("GET", rig.urls["salon"]+"?"+q); r.Code != http.StatusBadRequest {
				t.Errorf("%s ?%s: %d, want 400", where, q, r.Code)
			}
		}
	})
	if after := rig.files(t); strings.Join(after, " ") != strings.Join(before, " ") {
		t.Errorf("requests changed the files:\n%v\n%v", before, after)
	}
	// the panel keeps the original
	r := rig.serve(rig.panel, httptest.NewRequest("GET", rig.urls["salon"]+"?w=320", nil))
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(r.Body.Bytes())); r.Code != http.StatusOK || err != nil || cfg.Width != 1200 {
		t.Errorf("panel: %d %v %d", r.Code, err, cfg.Width)
	}
}

// Names outside the pattern are refused before the library is asked: they are not even counted.
func TestRemoteMedia_NamesRefusedFirst(t *testing.T) {
	rig := newRemoteMediaRig(t)
	salon, _ := rig.store.Get("salon")
	h := salon.Hash
	bad := []string{"index.json", "..", "..%2Findex.json", "%2e%2e%2Findex.json", h + ".JPG", h + ".jpeg", h + ".gif",
		strings.ToUpper(h) + ".jpg", h[:63] + ".jpg", h + "0.jpg", h + "-320.jpg", h + ".jpg%00", ".tmp-1", h + ".jpg.png"}
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		for i := 0; i < 2*mediaMemberRequests; i++ {
			for _, n := range bad {
				if r := get("GET", "/media/"+n); r.Code != http.StatusNotFound {
					t.Fatalf("%s %s: %d", where, n, r.Code)
				}
			}
		}
	})
	if r := rig.via("GET", "cloud:12", salon.URL()); r.Code != http.StatusOK {
		t.Errorf("after refused names the member's limit is untouched: %d", r.Code)
	}
	// a stored file that became a link is not followed
	path := filepath.Join(rig.store.Dir(), salon.File())
	target := filepath.Join(t.TempDir(), "elsewhere.jpg")
	if err := os.Rename(path, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if r := rig.via("GET", "cloud:12", salon.URL()); r.Code != http.StatusNotFound {
		t.Errorf("through a link: %d", r.Code)
	}
}

// The limits give 429 at their edge, are logged once an hour per member and recover after it.
func TestRemoteMedia_MemberLimits(t *testing.T) {
	rig := newRemoteMediaRig(t)
	logs := captureLog(t)
	url := rig.urls["salon"]
	for i := 0; i < mediaMemberRequests; i++ {
		if r := rig.via("HEAD", "cloud:1", url); r.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i+1, r.Code)
		}
	}
	for i := 0; i < 3; i++ {
		if r := rig.via("HEAD", "cloud:1", url); r.Code != http.StatusTooManyRequests {
			t.Fatalf("over the member's requests: %d", r.Code)
		}
	}
	if n := strings.Count(logs.String(), "cloud:1:"); n != 1 {
		t.Errorf("logged %d times, want once:\n%s", n, logs)
	}
	if r := rig.via("HEAD", "cloud:2", url); r.Code != http.StatusOK {
		t.Errorf("another member: %d", r.Code)
	}
	rig.now = rig.now.Add(mediaWindow)
	if r := rig.via("HEAD", "cloud:1", url); r.Code != http.StatusOK {
		t.Errorf("after the hour: %d", r.Code)
	}

	// bytes: a stored file of a twentieth of the member's budget passes 20 times, not 21
	rig.now = rig.now.Add(mediaWindow)
	big := bytes.Repeat([]byte{0xFF}, mediaMemberBytes/20)
	if err := os.WriteFile(filepath.Join(rig.store.Dir(), strings.TrimPrefix(url, "/media/")), big, 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if r := rig.via("GET", "cloud:3", url); r.Code != http.StatusOK || r.Body.Len() != len(big) {
			t.Fatalf("GET %d: %d, %d B", i+1, r.Code, r.Body.Len())
		}
	}
	if r := rig.via("GET", "cloud:3", url); r.Code != http.StatusTooManyRequests {
		t.Fatalf("over the member's bytes: %d", r.Code)
	}
	if r := rig.onLAN("GET", url); r.Code != http.StatusOK {
		t.Errorf("another member on the LAN: %d", r.Code)
	}
	rig.now = rig.now.Add(mediaWindow - time.Second)
	if r := rig.via("GET", "cloud:3", url); r.Code != http.StatusTooManyRequests {
		t.Errorf("before the hour: %d", r.Code)
	}
	rig.now = rig.now.Add(time.Second)
	if r := rig.via("GET", "cloud:3", url); r.Code != http.StatusOK {
		t.Errorf("bytes after the hour: %d", r.Code)
	}
	for i := 1; i < 20; i++ {
		rig.via("GET", "cloud:3", url)
	}
	if r := rig.via("GET", "cloud:3", url); r.Code != http.StatusTooManyRequests {
		t.Errorf("over the bytes in the next hour: %d", r.Code)
	}
	if n := strings.Count(logs.String(), "cloud:3:"); n != 2 {
		t.Errorf("cloud:3 logged %d times, want once in each hour:\n%s", n, logs)
	}
}

// The home's requests, bytes and requests at once are bounded whoever asks; the LAN and the
// tunnel count together.
func TestRemoteMedia_HomeLimits(t *testing.T) {
	rig := newRemoteMediaRig(t)
	logs := captureLog(t)
	url := rig.urls["salon"]
	// requests: 5 members × 60 = 300
	for m := 1; m <= 5; m++ {
		for i := 0; i < mediaMemberRequests; i++ {
			if r := rig.via("HEAD", fmt.Sprintf("cloud:%d", m), url); r.Code != http.StatusOK {
				t.Fatalf("member %d request %d: %d", m, i+1, r.Code)
			}
		}
	}
	if r := rig.onLAN("HEAD", url); r.Code != http.StatusTooManyRequests {
		t.Errorf("over the home's requests: %d", r.Code)
	}
	rig.now = rig.now.Add(mediaWindow)
	if r := rig.onLAN("HEAD", url); r.Code != http.StatusOK {
		t.Errorf("home requests after the hour: %d", r.Code)
	}

	// bytes: 5 members × 30 MB = 150 MB
	rig.now = rig.now.Add(mediaWindow)
	big := bytes.Repeat([]byte{0xFF}, mediaMemberBytes/20)
	if err := os.WriteFile(filepath.Join(rig.store.Dir(), strings.TrimPrefix(url, "/media/")), big, 0o644); err != nil {
		t.Fatal(err)
	}
	for m := 1; m <= 5; m++ {
		for i := 0; i < 20; i++ {
			if r := rig.via("GET", fmt.Sprintf("cloud:%d", m), url); r.Code != http.StatusOK {
				t.Fatalf("member %d GET %d: %d", m, i+1, r.Code)
			}
		}
	}
	if r := rig.via("GET", "cloud:6", url); r.Code != http.StatusTooManyRequests {
		t.Errorf("over the home's bytes: %d", r.Code)
	}
	rig.now = rig.now.Add(mediaWindow)
	if r := rig.via("GET", "cloud:6", url); r.Code != http.StatusOK {
		t.Errorf("home bytes after the hour: %d", r.Code)
	}

	// at once: four held, the fifth waits and is refused; a slot freed while it waits lets it in
	lim := rig.s.remoteMediaLimits()
	for i := 0; i < mediaHomeAtOnce; i++ {
		if ok, _ := lim.begin(fmt.Sprintf("held%d", i)); !ok {
			t.Fatal("could not hold")
		}
	}
	start := time.Now()
	if r := rig.via("HEAD", "cloud:7", url); r.Code != http.StatusTooManyRequests || time.Since(start) < mediaSlotWait {
		t.Errorf("a fifth at once: %d after %v", r.Code, time.Since(start))
	}
	if strings.Contains(logs.String(), "cloud:7") {
		t.Error("a full moment logged as over the hourly limit")
	}
	time.AfterFunc(100*time.Millisecond, func() { lim.done("held0") })
	if r := rig.via("HEAD", "cloud:7", url); r.Code != http.StatusOK {
		t.Errorf("a slot freed while waiting: %d", r.Code)
	}
	for i := 1; i < mediaHomeAtOnce; i++ {
		lim.done(fmt.Sprintf("held%d", i))
	}

	// one member holds at most two of the home's slots
	for i := 0; i < mediaMemberAtOnce; i++ {
		if ok, _ := lim.begin("cloud:8"); !ok {
			t.Fatal("could not hold")
		}
	}
	if r := rig.via("HEAD", "cloud:8", url); r.Code != http.StatusTooManyRequests {
		t.Errorf("a member's third at once: %d", r.Code)
	}
	if r := rig.via("HEAD", "cloud:7", url); r.Code != http.StatusOK {
		t.Errorf("another member meanwhile: %d", r.Code)
	}
}

// Someone the members list does not name takes nothing of the home's limits.
func TestRemoteMedia_NonMemberNotCounted(t *testing.T) {
	rig := newRemoteMediaRig(t)
	for i := 0; i < 2*mediaHomeRequests; i++ {
		if r := rig.via("HEAD", "cloud:99", rig.urls["salon"]); r.Code != http.StatusNotFound {
			t.Fatalf("not a member: %d", r.Code)
		}
	}
	if r := rig.via("HEAD", "cloud:1", rig.urls["salon"]); r.Code != http.StatusOK {
		t.Errorf("a member after: %d", r.Code)
	}
}

// Requests at once from many goroutines never pass the limit of the home.
func TestMediaLimiter_AtOnceConcurrent(t *testing.T) {
	lim := newMediaLimiter(time.Now)
	var mu sync.Mutex
	in, peak := 0, 0
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if ok, _ := lim.begin(fmt.Sprintf("m%d", i)); !ok {
				return
			}
			mu.Lock()
			in++
			peak = max(peak, in)
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			in--
			mu.Unlock()
			lim.done(fmt.Sprintf("m%d", i))
		}(i)
	}
	wg.Wait()
	if peak > mediaHomeAtOnce || peak == 0 {
		t.Errorf("peak %d at once", peak)
	}
}

// noisePNG is a 1000×1000 PNG of about 4 MB that PNG cannot make smaller.
func noisePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1000, 1000))
	x := uint32(12345)
	for i := range img.Pix {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		img.Pix[i] = byte(x)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// reopenWith edits the library's index as an earlier vclu or a hand would leave it and serves
// the library opened again.
func (rig *remoteMediaRig) reopenWith(t *testing.T, edit func(items map[string]map[string]any)) {
	t.Helper()
	path := filepath.Join(rig.store.Dir(), "index.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var idx struct {
		Items map[string]map[string]any `json:"items"`
	}
	if err := json.Unmarshal(raw, &idx); err != nil {
		t.Fatal(err)
	}
	edit(idx.Items)
	if raw, err = json.Marshal(idx); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := media.Open(rig.store.Dir())
	if err != nil {
		t.Fatal(err)
	}
	rig.store = store
	rig.s.SetMediaStore(store)
}

// A picture above 2.5 MB with no copy within it gets the unknown picture's 404, at any width.
func TestRemoteMedia_NothingWithinMaxServed(t *testing.T) {
	rig := newRemoteMediaRig(t)
	it, err := rig.store.Put("duza", "", "test", noisePNG(t), false)
	if err != nil || it.Size <= media.MaxServed {
		t.Fatalf("test picture: %d B, %v", it.Size, err)
	}
	rig.reopenWith(t, func(items map[string]map[string]any) {
		items["duza"]["scaled"] = []map[string]any{{"w": 320, "over": true}, {"w": 640, "over": true}, {"w": 1080, "over": true}}
	})
	missing := rig.via("GET", "cloud:12", "/media/"+strings.Repeat("a", 64)+".png")
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		for _, q := range []string{"", "?w=320", "?w=640", "?w=1080", "?w=2048"} {
			r := get("GET", it.URL()+q)
			if r.Code != http.StatusNotFound || r.Code != missing.Code || r.Body.String() != missing.Body.String() ||
				r.Header().Get("Content-Type") != missing.Header().Get("Content-Type") {
				t.Errorf("%s %q: %d %q, want the unknown picture's %d %q", where, q, r.Code, r.Body.String(), missing.Code, missing.Body.String())
			}
		}
	})
}

// While a copy is not made yet, ?w= gets the original for a short while only within 2.5 MB.
func TestRemoteMedia_CopyNotMadeYet(t *testing.T) {
	rig := newRemoteMediaRig(t)
	big, err := rig.store.Put("duza", "", "test", noisePNG(t), false)
	if err != nil || big.Size <= media.MaxServed {
		t.Fatalf("test picture: %d B, %v", big.Size, err)
	}
	rig.reopenWith(t, func(items map[string]map[string]any) {
		delete(items["duza"], "scaled")
		delete(items["salon"], "scaled")
	})
	stored, err := os.ReadFile(filepath.Join(rig.store.Dir(), strings.TrimPrefix(rig.urls["salon"], "/media/")))
	if err != nil {
		t.Fatal(err)
	}
	missing := rig.via("GET", "cloud:12", "/media/"+strings.Repeat("a", 64)+".png")
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		for _, q := range []string{"?w=320", "?w=640", "", "?w=2048"} {
			r := get("GET", big.URL()+q)
			if r.Code != http.StatusNotFound || r.Body.String() != missing.Body.String() {
				t.Errorf("%s above 2.5 MB %q: %d %q", where, q, r.Code, r.Body.String())
			}
		}
		r := get("GET", rig.urls["salon"]+"?w=320")
		if r.Code != http.StatusOK || !bytes.Equal(r.Body.Bytes(), stored) || r.Header().Get("Cache-Control") != "private, max-age=300" {
			t.Errorf("%s within 2.5 MB: %d, %d B, cache %q; want the original (%d B) for 300 s",
				where, r.Code, r.Body.Len(), r.Header().Get("Cache-Control"), len(stored))
		}
	})
	// the copies made in the background: then the copy, kept a year
	rig.store.ScaleMissing()
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		r := get("GET", rig.urls["salon"]+"?w=320")
		cfg, _, err := image.DecodeConfig(bytes.NewReader(r.Body.Bytes()))
		if r.Code != http.StatusOK || err != nil || cfg.Width != 320 || r.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
			t.Errorf("%s after the copies: %d %dpx %q", where, r.Code, cfg.Width, r.Header().Get("Cache-Control"))
		}
		if r := get("GET", big.URL()+"?w=2048"); r.Code != http.StatusOK || r.Body.Len() > media.MaxServed {
			t.Errorf("%s above 2.5 MB after the copies: %d, %d B", where, r.Code, r.Body.Len())
		}
	})
}

// A 4 MB PNG goes to the apps as its largest copy within 2.5 MB, with and without ?w=; the panel
// keeps the original.
func TestRemoteMedia_WithinMaxServed(t *testing.T) {
	rig := newRemoteMediaRig(t)
	it, err := rig.store.Put("duza", "", "test", noisePNG(t), false)
	if err != nil || it.Size <= media.MaxServed {
		t.Fatalf("test picture: %d B, %v", it.Size, err)
	}
	rig.both(func(where string, get func(string, string) *httptest.ResponseRecorder) {
		for _, q := range []string{"", "?w=2048", "?w=1080"} {
			r := get("GET", it.URL()+q)
			cfg, format, err := image.DecodeConfig(bytes.NewReader(r.Body.Bytes()))
			if r.Code != http.StatusOK || err != nil || format != "png" || cfg.Width != 640 || r.Body.Len() > media.MaxServed {
				t.Errorf("%s %q: %d %s %dpx, %d B (%v)", where, q, r.Code, format, cfg.Width, r.Body.Len(), err)
			}
		}
	})
	r := rig.serve(rig.panel, httptest.NewRequest("GET", it.URL(), nil))
	if r.Code != http.StatusOK || int64(r.Body.Len()) != it.Size {
		t.Errorf("panel: %d, %d B", r.Code, r.Body.Len())
	}
}
