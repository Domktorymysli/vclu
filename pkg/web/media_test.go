package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/media"
)

// Media (#372): pictures served to the people a dashboard is, uploaded and deleted by the panel.

const mediaDashboards = `
Dashboard.new('pub'):section('S'):image('i', 'Salon', 'media:salon'):build()
Dashboard.new('own'):auth('session'):section('S'):image('i', 'Plan', 'media:plan'):build()
Dashboard.new('pin'):auth('pin'):pin('1234'):section('S'):image('i', 'Ogród', 'media:ogrod'):build()
`

type mediaEnv struct {
	s       *Server
	store   *media.Store
	session string
	csrf    string
}

func newMediaEnv(t *testing.T) *mediaEnv {
	t.Helper()
	dashCache.Invalidate()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	dir := t.TempDir()
	store, err := media.Open(filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	engine.SetMediaResolver(store.URL)
	if _, err := engine.Execute(mediaDashboards); err != nil {
		t.Fatal(err)
	}
	hash, _ := config.HashPassword("secret")
	if err := writeTestConfig(dir, &config.VCLUConfig{Auth: &config.VCLUAuthConfig{Username: "u", PasswordHash: hash}}); err != nil {
		t.Fatal(err)
	}
	s := NewServer(0, "../../web", dir, nil, nil, engine)
	s.SetMediaStore(store)
	session := s.sessions.create()
	return &mediaEnv{s: s, store: store, session: session, csrf: s.sessions.getCSRF(session)}
}

func mediaJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 7), uint8(y * 3), 90, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// req sends a request; auth "session" adds the session cookie and the CSRF token, "nocsrf" only the cookie.
func (e *mediaEnv) req(method, url string, body []byte, ctype, auth string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, bytes.NewReader(body))
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	if auth == "session" || auth == "nocsrf" {
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: e.session})
	}
	if auth == "session" {
		r.Header.Set("X-CSRF-Token", e.csrf)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	e.s.router.ServeHTTP(w, r)
	return w
}

func (e *mediaEnv) upload(t *testing.T, auth, name string, data []byte, extra map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "zdjecie.jpg")
	_, _ = fw.Write(data)
	_ = mw.WriteField("name", name)
	for k, v := range extra {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()
	return e.req("POST", "/api/media", body.Bytes(), mw.FormDataContentType(), auth)
}

func TestMediaAPI_UploadListDelete(t *testing.T) {
	e := newMediaEnv(t)
	pic := mediaJPEG(t, 40, 30)

	if w := e.upload(t, "", "salon", pic, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("upload without a session: %d", w.Code)
	}
	if w := e.upload(t, "nocsrf", "salon", pic, nil); w.Code != http.StatusForbidden {
		t.Fatalf("upload without the CSRF token: %d", w.Code)
	}
	w := e.upload(t, "session", "salon", pic, map[string]string{"description": "Salon od okna"})
	if w.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	var up struct {
		URL    string      `json:"url"`
		Width  int         `json:"width"`
		UsedIn []media.Use `json:"usedIn"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &up)
	if !strings.HasPrefix(up.URL, "/media/") || up.Width != 40 || len(up.UsedIn) != 1 || up.UsedIn[0].Dashboard != "pub" {
		t.Fatalf("upload answer %s", w.Body.String())
	}
	if w := e.upload(t, "session", "salon", pic, nil); w.Code != http.StatusConflict {
		t.Fatalf("the same name again: %d", w.Code)
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="4"/></svg>`)
	if w := e.upload(t, "session", "ikona", svg, nil); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("SVG: %d", w.Code)
	}
	if w := e.upload(t, "session", "Zła Nazwa", pic, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("bad name: %d", w.Code)
	}
	if w := e.upload(t, "session", "duzy", make([]byte, media.MaxUpload+1), nil); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over the limit: %d", w.Code)
	}
	if w := e.upload(t, "session", "zapas", mediaJPEG(t, 20, 20), nil); w.Code != http.StatusOK {
		t.Fatalf("second picture: %d", w.Code)
	}

	if w := e.req("GET", "/api/media", nil, "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("list without a session: %d", w.Code)
	}
	w = e.req("GET", "/api/media", nil, "", "session")
	var list struct {
		Items []struct {
			Name   string      `json:"name"`
			UsedIn []media.Use `json:"usedIn"`
		} `json:"items"`
		Missing []string `json:"missing"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Items) != 2 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if list.Items[0].Name != "salon" || len(list.Items[0].UsedIn) != 1 || len(list.Items[1].UsedIn) != 0 {
		t.Fatalf("used in: %s", w.Body.String())
	}
	if strings.Join(list.Missing, ",") != "ogrod,plan" {
		t.Fatalf("missing %v", list.Missing)
	}

	// rename keeps the address; the dashboard's name is then missing
	w = e.req("PATCH", "/api/media/zapas", []byte(`{"name":"plan","description":"Parter"}`), "application/json", "session")
	if w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	if it, ok := e.store.Get("plan"); !ok || it.Description != "Parter" {
		t.Fatalf("after rename %+v", it)
	}

	w = e.req("DELETE", "/api/media/salon", nil, "", "session")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"dashboard":"pub"`) {
		t.Fatalf("delete of a used picture: %d %s", w.Code, w.Body.String())
	}
	if w := e.req("DELETE", "/api/media/salon?force=1", nil, "", "nocsrf"); w.Code != http.StatusForbidden {
		t.Fatalf("delete without the CSRF token: %d", w.Code)
	}
	if w := e.req("DELETE", "/api/media/salon?force=1", nil, "", "session"); w.Code != 200 {
		t.Fatalf("forced delete: %d", w.Code)
	}
	if _, ok := e.store.Get("salon"); ok {
		t.Fatal("still in the library")
	}
}

func TestMediaFile_AccessAndHeaders(t *testing.T) {
	e := newMediaEnv(t)
	put := func(name string, w, h int) string {
		it, err := e.store.Put(name, "", "test", mediaJPEG(t, w, h), false)
		if err != nil {
			t.Fatal(err)
		}
		return it.URL()
	}
	pub, own, pin, loose := put("salon", 10, 10), put("plan", 11, 10), put("ogrod", 12, 10), put("luzem", 13, 10)

	// with the panel's session every picture, with the headers of an address that never changes
	w := e.req("GET", own, nil, "", "session")
	if w.Code != 200 {
		t.Fatalf("session: %d", w.Code)
	}
	for k, v := range map[string]string{
		"Content-Type":           "image/jpeg",
		"Cache-Control":          "private, max-age=31536000, immutable",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s: %q, want %q", k, got, v)
		}
	}

	// without a session: only what a dashboard the viewer may see names
	if w := e.req("GET", pub, nil, "", ""); w.Code != 200 {
		t.Errorf("a public dashboard's picture: %d", w.Code)
	}
	for _, u := range []string{own, pin, loose} {
		if w := e.req("GET", u, nil, "", ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", u, w.Code)
		}
	}
	cookie := &http.Cookie{Name: "vclu_dash_pin", Value: e.s.makeDashPinCookie("pin", "1234", time.Now().Add(time.Hour).Unix())}
	if w := e.req("GET", pin, nil, "", "", cookie); w.Code != 200 {
		t.Errorf("with the dashboard's PIN: %d", w.Code)
	}
	if w := e.req("GET", own, nil, "", "", cookie); w.Code != http.StatusUnauthorized {
		t.Errorf("another dashboard's picture with a PIN: %d", w.Code)
	}

	// only <hash>.<ext> names
	for _, u := range []string{"/media/index.json", "/media/..%2Findex.json", "/media/" + strings.Repeat("a", 64) + ".jpg"} {
		if w := e.req("GET", u, nil, "", "session"); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", u, w.Code)
		}
	}
	if w := e.req("GET", "/media/"+strings.Repeat("a", 64)+".jpg", nil, "", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("an unknown picture without a session: %d", w.Code)
	}
}

func TestMediaPage(t *testing.T) {
	e := newMediaEnv(t)
	if w := e.req("GET", "/media", nil, "", ""); w.Code != http.StatusFound {
		t.Fatalf("page without a session: %d", w.Code)
	}
	w := e.req("GET", "/media", nil, "", "session")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `accept="image/*"`) || !strings.Contains(w.Body.String(), "media.js") {
		t.Fatalf("page: %d", w.Code)
	}
}

// The wallpaper reaches the page's CSS only as a path of this vclu or https://, escaped.
func TestThemeCSS_Wallpaper(t *testing.T) {
	for wp, want := range map[string]string{
		"/media/ab.jpg":                    `--dash-wallpaper:url("/media/ab.jpg");`,
		"https://example.com/a b.jpg":      `--dash-wallpaper:url("https://example.com/a\20 b.jpg");`,
		`/x");}</style><script>x</script>`: `--dash-wallpaper:url("/x\22 \29 \3b \7d \3c /style\3e \3c script\3e x\3c /script\3e ");`,
		"//example.com/a.jpg":              "",
		"http://example.com/a.jpg":         "",
		"javascript:alert(1)":              "",
		"media:salon":                      "",
	} {
		got := string(themeCSS(map[string]interface{}{"wallpaper": wp, "accent": "#ff9500"}))
		if !strings.Contains(got, "--dash-accent:#ff9500;") {
			t.Errorf("%q: accent lost: %s", wp, got)
		}
		if want == "" && strings.Contains(got, "wallpaper") || want != "" && !strings.Contains(got, want) {
			t.Errorf("%q: %s, want %s", wp, got, want)
		}
	}
	if got := string(themeCSS(map[string]interface{}{"accent": "red;}</style>"})); strings.Contains(got, "red") {
		t.Errorf("a colour that is not a plain value: %s", got)
	}
}

// A restored backup brings the library's index back with its files, and the panel sees it.
func TestMediaBackupRestore(t *testing.T) {
	e := newMediaEnv(t)
	it, err := e.store.Put("salon", "", "test", mediaJPEG(t, 10, 10), false)
	if err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(filepath.Dir(e.s.serverDir), "backup")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createBackupZip(filepath.Join(backupDir, "b.zip"), e.s.serverDir); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Delete("salon"); err != nil {
		t.Fatal(err)
	}
	if w := e.req("POST", "/api/backup/restore", []byte(`{"filename":"b.zip"}`), "application/json", "session"); w.Code != 200 {
		t.Fatalf("restore: %d %s", w.Code, w.Body.String())
	}
	if got, ok := e.store.Get("salon"); !ok || got.Hash != it.Hash {
		t.Fatalf("after restore %+v %v", got, ok)
	}
	if w := e.req("GET", it.URL(), nil, "", "session"); w.Code != 200 {
		t.Fatalf("restored file: %d", w.Code)
	}
}

func TestMediaFile_Head(t *testing.T) {
	e := newMediaEnv(t)
	it, err := e.store.Put("salon", "", "test", mediaJPEG(t, 10, 10), false)
	if err != nil {
		t.Fatal(err)
	}
	w := e.req("HEAD", it.URL(), nil, "", "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %q %d B", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
	if w := e.req("HEAD", "/media/"+strings.Repeat("a", 64)+".jpg", nil, "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("HEAD of an unknown picture: %d", w.Code)
	}
}

// usesCounter counts the scripts asking which pictures dashboards name.
type usesCounter struct {
	LuaExecutor
	mu    sync.Mutex
	asked int
	fail  bool // the dashboards cannot answer (Lua reloading)
}

func (c *usesCounter) Execute(script string) (string, error) {
	if script == media.UsesScript {
		c.mu.Lock()
		c.asked++
		fail := c.fail
		c.mu.Unlock()
		time.Sleep(5 * time.Millisecond) // misses at once overlap
		if fail {
			return "", errors.New("lua: reloading")
		}
	}
	return c.LuaExecutor.Execute(script)
}

func (c *usesCounter) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.asked
}

// A picture a dashboard's function just started showing is let through at once, not after
// mediaUsesTTL; misses ask Lua at most once per mediaUsesRetry.
func TestMediaFile_FunctionPictureAtOnce(t *testing.T) {
	e := newMediaEnv(t)
	lua := &usesCounter{LuaExecutor: e.s.luaExecutor}
	e.s.luaExecutor = lua
	if _, err := lua.Execute(`PIC = 'media:salon'
		Dashboard.new('fn'):section('S'):image('i', 'Ogród', function() return PIC end):build()`); err != nil {
		t.Fatal(err)
	}
	dashCache.Invalidate()
	salon, _ := e.store.Put("salon", "", "test", mediaJPEG(t, 10, 10), false)
	noc, _ := e.store.Put("ogrod_noc", "", "test", mediaJPEG(t, 12, 10), false)
	loose, _ := e.store.Put("luzem", "", "test", mediaJPEG(t, 13, 10), false)
	if w := e.req("GET", salon.URL(), nil, "", ""); w.Code != 200 {
		t.Fatalf("public picture: %d", w.Code)
	}

	// a burst of misses within a second of the last answer does not ask again
	before := lua.count()
	var wg sync.WaitGroup
	burst := func() {
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if w := e.req("GET", loose.URL(), nil, "", ""); w.Code != http.StatusUnauthorized {
					t.Errorf("a picture no dashboard names: %d", w.Code)
				}
			}()
		}
		wg.Wait()
	}
	burst()
	if n := lua.count() - before; n != 0 {
		t.Fatalf("asked %d times within a second of the answer", n)
	}
	// a second later the burst asks once
	e.s.mediaUsesCache.tried = time.Now().Add(-mediaUsesRetry)
	burst()
	if n := lua.count() - before; n != 1 {
		t.Fatalf("asked %d times for a burst of misses", n)
	}

	// the function switches; the viewer's page has run it, the answer kept is still fresh
	if _, err := lua.Execute(`PIC = 'media:ogrod_noc'; Dashboard.API.getDefinition('fn')`); err != nil {
		t.Fatal(err)
	}
	e.s.mediaUsesCache.tried = time.Now().Add(-mediaUsesRetry)
	if w := e.req("GET", noc.URL(), nil, "", ""); w.Code != 200 {
		t.Fatalf("the picture the function now shows: %d", w.Code)
	}
}

// A failed answer from Lua is not kept: the next try a moment later lets the viewer in.
func TestMediaFile_FailedUsesNotKept(t *testing.T) {
	e := newMediaEnv(t)
	lua := &usesCounter{LuaExecutor: e.s.luaExecutor, fail: true}
	e.s.luaExecutor = lua
	it, _ := e.store.Put("salon", "", "test", mediaJPEG(t, 10, 10), false)
	if w := e.req("GET", it.URL(), nil, "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("while Lua fails: %d", w.Code)
	}
	if e.s.mediaUsesCache.uses != nil {
		t.Fatal("a failed answer was kept")
	}
	// within a second the failure is not asked again
	n := lua.count()
	if w := e.req("GET", it.URL(), nil, "", ""); w.Code != http.StatusUnauthorized || lua.count() != n {
		t.Fatalf("right after a failure: %d, asked %d more", w.Code, lua.count()-n)
	}
	lua.mu.Lock()
	lua.fail = false
	lua.mu.Unlock()
	e.s.mediaUsesCache.tried = time.Now().Add(-mediaUsesRetry)
	if w := e.req("GET", it.URL(), nil, "", ""); w.Code != 200 {
		t.Fatalf("after Lua answers again: %d", w.Code)
	}
}

// A picture served without a session asks the dashboards once per change, not per request.
func TestMediaFile_UsesAskedOncePerChange(t *testing.T) {
	e := newMediaEnv(t)
	lua := &usesCounter{LuaExecutor: e.s.luaExecutor}
	e.s.luaExecutor = lua
	it, err := e.store.Put("salon", "", "test", mediaJPEG(t, 10, 10), false)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w := e.req("GET", it.URL(), nil, "", ""); w.Code != 200 {
				t.Errorf("public picture: %d", w.Code)
			}
		}()
	}
	wg.Wait()
	if lua.asked != 1 {
		t.Fatalf("asked %d times for 20 requests", lua.asked)
	}
	// with a session the dashboards are not asked
	if w := e.req("GET", it.URL(), nil, "", "session"); w.Code != 200 || lua.asked != 1 {
		t.Fatalf("session: %d, asked %d", w.Code, lua.asked)
	}
	// a change of the dashboards asks again
	dashCache.Invalidate()
	if w := e.req("GET", it.URL(), nil, "", ""); w.Code != 200 || lua.asked != 2 {
		t.Fatalf("after a change: %d, asked %d", w.Code, lua.asked)
	}
	// and so does the time limit
	e.s.mediaUsesCache.at = time.Now().Add(-mediaUsesTTL)
	if w := e.req("GET", it.URL(), nil, "", ""); w.Code != 200 || lua.asked != 3 {
		t.Fatalf("after the time limit: %d, asked %d", w.Code, lua.asked)
	}
}

// A multipart body is not read for a CSRF form field: without the header it is refused before
// anything is parsed; the panel's uploads send the header.
func TestCSRF_MultipartNeedsTheHeader(t *testing.T) {
	e := newMediaEnv(t)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("_csrf", e.csrf)
	_ = mw.WriteField("name", "salon")
	fw, _ := mw.CreateFormFile("file", "a.jpg")
	_, _ = fw.Write(mediaJPEG(t, 10, 10))
	_ = mw.Close()
	if w := e.req("POST", "/api/media", body.Bytes(), mw.FormDataContentType(), "nocsrf"); w.Code != http.StatusForbidden {
		t.Fatalf("multipart with the token in the form: %d", w.Code)
	}
	if w := e.req("POST", "/api/media", body.Bytes(), mw.FormDataContentType(), "session"); w.Code != 200 {
		t.Fatalf("with the header: %d %s", w.Code, w.Body.String())
	}
	// a form posted the classic way still carries the token as a field
	form := "_csrf=" + e.csrf + "&x=1"
	if w := e.req("POST", "/api/media", []byte(form), "application/x-www-form-urlencoded", "nocsrf"); w.Code == http.StatusForbidden {
		t.Fatalf("urlencoded form with the token: %d", w.Code)
	}
}

func TestThemeCSS_Colours(t *testing.T) {
	for v, ok := range map[string]bool{
		"#ff9500":                true,
		"rgb(255 149 0 / 0.5)":   true,
		"hsl(35 100% 50% / 50%)": true,
		"linear-gradient(135deg, #1a1a2e, #2d1b3d)": true,
		"url(//example.com/a.png)":                  false,
		"URL(/a.png)":                               false,
		"-webkit-image-set(a 1x)":                   false,
		"image-set(a 1x)":                           false,
		"red;}":                                     false,
		`red"`:                                      false,
		"red\\":                                     false,
		"red <":                                     false,
	} {
		got := strings.Contains(string(themeCSS(map[string]interface{}{"background": v})), "--dash-bg:")
		if got != ok {
			t.Errorf("%q: kept %v, want %v", v, got, ok)
		}
	}
}
