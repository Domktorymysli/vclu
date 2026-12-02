package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/camera"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

const cameraDashboards = `
Camera.register('gate', { url = '%[1]s/gate', auth = 'basic', username = 'admin', password = 'snap-secret',
    streamUsername = 'view', streamPassword = 'p@ss:word',
    streams = { sub = 'rtsp://192.168.0.203:554/Streaming/channels/102', main = 'rtsp://192.168.0.203:554/Streaming/channels/101' } })
Camera.register('vault', { url = '%[1]s/vault', username = 'view', password = 'vault-secret',
    streams = { main = 'rtsp://192.168.0.204/cam/realmonitor?channel=1&subtype=0' } })
Camera.register('boss', { url = '%[1]s/boss', streams = { main = 'rtsp://192.168.0.205/live' } })
Camera.register('hidden', { url = '%[1]s/hidden', streams = { main = 'rtsp://192.168.0.206/live' } })
Camera.register('still', { url = '%[1]s/still' })
Dashboard.new('cams'):name('Kamery'):remote():section('S', 'camera-video')
  :image('gate', 'Brama', Camera.snapshotUrl('gate'), { refresh = 5 })
  :image('still', 'Ogród', Camera.snapshotUrl('still'))
  :build()
Dashboard.new('vault'):name('Sejf'):remote({ pin = true }):pin('1234'):section('S', 'lock')
  :image('vault', 'Sejf', 'https://example.com/x.jpg', { camera = 'vault' }):build()
Dashboard.new('boss'):name('Szef'):remote():roles('owner'):section('S', 'eye')
  :image('boss', 'Szef', Camera.snapshotUrl('boss')):build()
Dashboard.new('home'):name('Dom'):section('S', 'house')
  :image('hidden', 'Dom', Camera.snapshotUrl('hidden')):build()
`

type cameraRig struct {
	s       *Server
	tunnel  http.Handler
	lan     http.Handler
	panel   http.Handler
	token   string
	hits    *atomic.Int32
	now     time.Time
	logs    *bytes.Buffer
	cookies []*http.Cookie
}

// newCameraRig is a vCLU with the cameras above behind a fake camera, the tunnel, the apps' LAN
// listener (a token for cloud:12, a member) and the panel's snapshot route, on one clock.
func newCameraRig(t *testing.T) *cameraRig {
	t.Helper()
	logs := &bytes.Buffer{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	dashCache.Invalidate()
	pinLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 100, burst: 100}
	dashPinLocks = newPinLockout()

	rig := &cameraRig{hits: &atomic.Int32{}, now: time.Unix(1_000_000, 0), logs: logs}
	cam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := rig.hits.Add(1)
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = fmt.Fprintf(w, "jpeg%d", n)
	}))
	t.Cleanup(cam.Close)

	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	cm := camera.NewManager()
	cm.Now = func() time.Time { return rig.now }
	engine.SetCameraManager(cm)
	if _, err := engine.Execute(fmt.Sprintf(cameraDashboards, cam.URL)); err != nil {
		t.Fatal(err)
	}
	fresh := camera.NewFreshLimit()
	fresh.Now = func() time.Time { return rig.now }
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine,
		calendarLimiter: newCalendarLimiter(), cameraManager: cm, cameraFresh: fresh}
	gin.SetMode(gin.TestMode)
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	g, err := s.local.Issue("cloud:12", install12)
	if err != nil {
		t.Fatal(err)
	}
	m := members(1, "member", install12)
	m.Members = append(m.Members, proto.Member{User: "cloud:1", Role: "member"}, proto.Member{User: "cloud:2", Role: "member"})
	s.local.SetMembers(m)
	panel := gin.New()
	panel.GET("/api/camera/:id/snapshot", s.handleAPICameraSnapshot)
	rig.s, rig.tunnel, rig.lan, rig.panel, rig.token = s, s.TunnelHandler(), s.LocalHandler(), panel, g.Token
	return rig
}

func (rig *cameraRig) serve(h http.Handler, req *http.Request) tunnelResp {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	out := tunnelResp{code: w.Code, raw: w.Body.String(), hdr: w.Header()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

// viaTunnel is a request through the cloud as actor (a member).
func (rig *cameraRig) viaTunnel(actor, path string) tunnelResp {
	return rig.tunnelDo(http.MethodGet, actor, path, "")
}

// tunnelDo is a request through the cloud as actor (a member) with the rig's cookies.
func (rig *cameraRig) tunnelDo(method, actor, path, body string) tunnelResp {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(proto.HeaderActor, actor)
	req.Header.Set(proto.HeaderRole, "member")
	for _, ck := range rig.cookies {
		req.AddCookie(ck)
	}
	return rig.serve(rig.tunnel, req)
}

// onLAN is a request on the apps' LAN listener with the rig's token and cookies.
func (rig *cameraRig) onLAN(method, path, body string) tunnelResp {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+rig.token)
	for _, ck := range rig.cookies {
		req.AddCookie(ck)
	}
	return rig.serve(rig.lan, req)
}

func (rig *cameraRig) step(d time.Duration) { rig.now = rig.now.Add(d) }

// The quick view (fresh=1): every viewer shares one cache, fresh for 0.5 s at home (the panel,
// the LAN listener) and 1 s through the cloud, where each viewer gets fresh snapshots for 2
// minutes from their first fresh request and then plain ones (3 s) until they pause for 30 s.
func TestCameraFreshSnapshots(t *testing.T) {
	rig := newCameraRig(t)
	const fresh = "/api/camera/gate/snapshot?fresh=1"
	hits := func() int { return int(rig.hits.Load()) }
	expect := func(what string, r tunnelResp, want int) {
		t.Helper()
		if r.code != http.StatusOK || hits() != want || r.raw != fmt.Sprintf("jpeg%d", want) {
			t.Errorf("%s: %d %q, camera asked %d times, want %d", what, r.code, r.raw, hits(), want)
		}
	}

	r := rig.viaTunnel("cloud:1", fresh)
	expect("first", r, 1)
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("fresh Cache-Control %q", r.hdr.Get("Cache-Control"))
	}
	rig.step(600 * time.Millisecond)
	expect("through the cloud after 0.6 s", rig.viaTunnel("cloud:2", fresh), 1)
	expect("on the LAN after 0.6 s", rig.onLAN(http.MethodGet, fresh, ""), 2)
	rig.step(600 * time.Millisecond)
	expect("on the panel after 0.6 s", rig.serve(rig.panel, httptest.NewRequest(http.MethodGet, fresh, nil)), 3)
	rig.step(600 * time.Millisecond)
	expect("plain after 0.6 s", rig.viaTunnel("cloud:1", "/api/camera/gate/snapshot"), 3)
	rig.step(500 * time.Millisecond)
	expect("through the cloud after 1.1 s", rig.viaTunnel("cloud:1", fresh), 4)

	// cloud:1 keeps asking until the 2 minutes from their first fresh request are over
	for range 6 {
		rig.step(20 * time.Second)
		rig.viaTunnel("cloud:1", fresh)
	}
	last := hits()
	rig.step(1500 * time.Millisecond)
	expect("cloud:1 after 2 minutes, 1.5 s after the last snapshot", rig.viaTunnel("cloud:1", fresh), last)
	expect("cloud:2, who paused for 30 s, at the same moment", rig.viaTunnel("cloud:2", fresh), last+1)
	rig.step(29 * time.Second)
	rig.viaTunnel("cloud:1", fresh) // asking on keeps their window closed
	rig.step(30 * time.Second)
	rig.viaTunnel("cloud:2", fresh)
	last = hits()
	rig.step(1200 * time.Millisecond)
	expect("cloud:1 after a 30 s pause", rig.viaTunnel("cloud:1", fresh), last+1)
}

// GET /api/camera/:id/stream is only on the apps' LAN listener: the stream's address with its
// credentials for a camera on a dashboard the viewer sees and may open (its PIN given); 404 for
// anything else. Nothing of the credentials reaches the log.
func TestCameraStream(t *testing.T) {
	rig := newCameraRig(t)

	r := rig.onLAN(http.MethodGet, "/api/camera/gate/stream", "")
	if r.code != http.StatusOK || r.body["url"] != "rtsp://view:p%40ss%3Aword@192.168.0.203:554/Streaming/channels/101" ||
		r.hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("first stream: %d %s %v", r.code, r.raw, r.hdr)
	}
	if r := rig.onLAN(http.MethodGet, "/api/camera/gate/stream?name=sub", ""); r.code != http.StatusOK ||
		r.body["url"] != "rtsp://view:p%40ss%3Aword@192.168.0.203:554/Streaming/channels/102" {
		t.Errorf("sub: %d %s", r.code, r.raw)
	}
	for _, tc := range []struct{ path, why string }{
		{"/api/camera/gate/stream?name=third", "an unknown name"},
		{"/api/camera/still/stream", "a camera without streams"},
		{"/api/camera/nope/stream", "an unknown camera"},
		{"/api/camera/hidden/stream", "a camera on no remote dashboard"},
		{"/api/camera/boss/stream", "a camera on a dashboard for another role"},
		{"/api/camera/vault/stream", "a camera on a PIN dashboard without the PIN"},
	} {
		if r := rig.onLAN(http.MethodGet, tc.path, ""); r.code != http.StatusNotFound || r.hdr.Get("Cache-Control") != "no-store" ||
			strings.Contains(r.raw, "rtsp") {
			t.Errorf("%s: %d %s", tc.why, r.code, r.raw)
		}
	}

	// the PIN, as for the dashboard's values
	auth := rig.onLAN(http.MethodPost, "/api/dashboard/vault/auth", `{"pin":"1234"}`)
	if auth.code != http.StatusOK {
		t.Fatalf("PIN: %d %s", auth.code, auth.raw)
	}
	rig.cookies = (&http.Response{Header: auth.hdr}).Cookies()
	if r := rig.onLAN(http.MethodGet, "/api/camera/vault/stream", ""); r.code != http.StatusOK ||
		r.body["url"] != "rtsp://view:vault-secret@192.168.0.204/cam/realmonitor?channel=1&subtype=0" {
		t.Errorf("with the PIN: %d %s", r.code, r.raw)
	}

	// the role
	withRole := members(2, "member", install12)
	withRole.Members[0].Roles = []string{"owner"}
	rig.s.local.SetMembers(withRole)
	if r := rig.onLAN(http.MethodGet, "/api/camera/boss/stream", ""); r.code != http.StatusOK || r.body["url"] != "rtsp://192.168.0.205/live" {
		t.Errorf("with the role: %d %s", r.code, r.raw)
	}

	// never without a token, never through the cloud, never on the panel
	req := httptest.NewRequest(http.MethodGet, "/api/camera/gate/stream", nil)
	if r := rig.serve(rig.lan, req); r.code != http.StatusUnauthorized {
		t.Errorf("on the LAN without a token: %d", r.code)
	}
	for _, role := range []string{"member", "owner"} {
		req := httptest.NewRequest(http.MethodGet, "/api/camera/gate/stream", nil)
		req.Header.Set(proto.HeaderActor, "cloud:12")
		req.Header.Set(proto.HeaderRole, role)
		if r := rig.serve(rig.tunnel, req); r.code != http.StatusNotFound || strings.Contains(r.raw, "rtsp") {
			t.Errorf("through the tunnel as %s: %d %s", role, r.code, r.raw)
		}
	}
	panel := &Server{router: gin.New()}
	panel.setupRoutes()
	for _, rt := range panel.router.Routes() {
		if strings.HasPrefix(rt.Path, "/api/camera/") && rt.Path != "/api/camera/:id/snapshot" {
			t.Errorf("the panel serves %s %s", rt.Method, rt.Path)
		}
	}

	for _, secret := range []string{"snap-secret", "p@ss", "vault-secret", "p%40ss", "rtsp://"} {
		if strings.Contains(rig.logs.String(), secret) {
			t.Errorf("the log has %q", secret)
		}
	}
}

// A snapshot of a camera on a PIN dashboard, through the cloud or on the apps' LAN listener, is
// served only with the dashboard's PIN given, as its stream; 404 before, as for the stream.
func TestCameraSnapshotPIN(t *testing.T) {
	for _, via := range []string{"tunnel", "lan"} {
		t.Run(via, func(t *testing.T) {
			rig := newCameraRig(t)
			do := func(method, path, body string) tunnelResp {
				if via == "tunnel" {
					return rig.tunnelDo(method, "cloud:12", path, body)
				}
				return rig.onLAN(method, path, body)
			}
			paths := []string{"/api/camera/vault/snapshot", "/api/camera/vault/snapshot?fresh=1"}
			for _, p := range paths {
				if r := do(http.MethodGet, p, ""); r.code != http.StatusNotFound || strings.Contains(r.raw, "jpeg") {
					t.Errorf("%s without the PIN: %d %s", p, r.code, r.raw)
				}
			}
			if n := rig.hits.Load(); n != 0 {
				t.Errorf("the camera was asked %d times without the PIN", n)
			}
			if r := do(http.MethodGet, "/api/camera/gate/snapshot", ""); r.code != http.StatusOK {
				t.Errorf("a camera on a dashboard without a PIN: %d %s", r.code, r.raw)
			}

			auth := do(http.MethodPost, "/api/dashboard/vault/auth", `{"pin":"1234"}`)
			if auth.code != http.StatusOK {
				t.Fatalf("PIN: %d %s", auth.code, auth.raw)
			}
			rig.cookies = (&http.Response{Header: auth.hdr}).Cookies()
			for _, p := range paths {
				if r := do(http.MethodGet, p, ""); r.code != http.StatusOK || !strings.HasPrefix(r.raw, "jpeg") {
					t.Errorf("%s with the PIN: %d %s", p, r.code, r.raw)
				}
			}
		})
	}
}

// A camera that does not answer is logged by its id and the error, never by its URL: neither a
// password in its query nor a user in it.
func TestCameraSnapshotErrorLogsNoURL(t *testing.T) {
	logs := &bytes.Buffer{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	dead := httptest.NewServer(http.NotFoundHandler())
	addr := dead.Listener.Addr().String()
	dead.Close()

	cm := camera.NewManager()
	cm.Register(&camera.Camera{ID: "q", URL: "http://" + addr + "/snap?user=a&pwd=secret"})
	cm.Register(&camera.Camera{ID: "u", URL: "http://viewer@" + addr + "/snap", Auth: "basic", Username: "viewer"})
	cm.Register(&camera.Camera{ID: "d", URL: "http://" + addr + "/cgi?pwd=secret", Auth: "digest"})
	s := &Server{cameraManager: cm}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/camera/:id/snapshot", s.handleAPICameraSnapshot)
	for _, id := range []string{"q", "u", "d"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/camera/"+id+"/snapshot", nil))
		if w.Code != http.StatusBadGateway {
			t.Errorf("%s: %d", id, w.Code)
		}
	}
	out := logs.String()
	for _, s := range []string{"secret", "pwd=", "viewer", "/snap", "/cgi"} {
		if strings.Contains(out, s) {
			t.Errorf("the log has %q: %s", s, out)
		}
	}
	for _, id := range []string{`"q"`, `"u"`, `"d"`} {
		if !strings.Contains(out, "snapshot "+id) {
			t.Errorf("the log lacks %s: %s", id, out)
		}
	}
}

// A snapshot is passed on only as an image, never as a page the browser would run: anything
// else from the camera is 502, and the browser is told not to guess the type.
func TestCameraSnapshotType(t *testing.T) {
	cam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/none":
			w.Header()["Content-Type"] = nil
		default:
			w.Header().Set("Content-Type", strings.ReplaceAll(strings.TrimPrefix(r.URL.Path, "/"), "_", "/"))
		}
		_, _ = w.Write([]byte("<script>x()</script>"))
	}))
	t.Cleanup(cam.Close)
	cm := camera.NewManager()
	s := &Server{cameraManager: cm}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/camera/:id/snapshot", s.handleAPICameraSnapshot)
	for i, tc := range []struct {
		path, want string
		code       int
	}{
		{"/image_jpeg", "image/jpeg", http.StatusOK},
		{"/image_png", "image/png", http.StatusOK},
		{"/none", "image/jpeg", http.StatusOK},
		{"/text_html", "", http.StatusBadGateway},
		{"/image_svg+xml", "", http.StatusBadGateway},
		{"/application_octet-stream", "", http.StatusBadGateway},
	} {
		id := fmt.Sprintf("c%d", i)
		cm.Register(&camera.Camera{ID: id, URL: cam.URL + tc.path})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/camera/"+id+"/snapshot", nil))
		if w.Code != tc.code || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %v", tc.path, w.Code, w.Header())
		}
		if tc.code == http.StatusOK && w.Header().Get("Content-Type") != tc.want {
			t.Errorf("%s: Content-Type %q", tc.path, w.Header().Get("Content-Type"))
		}
		if tc.code != http.StatusOK && strings.Contains(w.Body.String(), "script") {
			t.Errorf("%s: %s", tc.path, w.Body)
		}
	}
}

// A camera that keeps failing the same way is logged once a minute, and again at once when the
// error changes.
func TestCameraSnapshotFailureLogOnceAMinute(t *testing.T) {
	logs := &bytes.Buffer{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	var html atomic.Bool
	cam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if html.Load() {
			w.Header().Set("Content-Type", "text/html")
			return
		}
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	t.Cleanup(cam.Close)
	now := time.Unix(1_000_000, 0)
	cm := camera.NewManager()
	cm.Now = func() time.Time { return now }
	cm.Register(&camera.Camera{ID: "a", URL: cam.URL})
	cm.Register(&camera.Camera{ID: "b", URL: cam.URL})
	s := &Server{cameraManager: cm}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/camera/:id/snapshot", s.handleAPICameraSnapshot)
	get := func(id string) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/camera/"+id+"/snapshot?fresh=1", nil))
		if w.Code != http.StatusBadGateway {
			t.Errorf("%s: %d", id, w.Code)
		}
	}
	lines := func(id string) int { return strings.Count(logs.String(), `snapshot "`+id+`"`) }

	for range 10 {
		get("a")
		now = now.Add(5 * time.Second)
	}
	get("b")
	if lines("a") != 1 || lines("b") != 1 {
		t.Fatalf("within 50 s: a %d, b %d lines: %s", lines("a"), lines("b"), logs)
	}
	now = now.Add(15 * time.Second)
	get("a")
	if lines("a") != 2 {
		t.Errorf("after a minute: %d lines", lines("a"))
	}
	html.Store(true)
	get("a")
	if lines("a") != 3 || !strings.Contains(logs.String(), "not an image") {
		t.Errorf("a new error: %d lines: %s", lines("a"), logs)
	}
}

// Which dashboards show a camera is cached for a few seconds and read again after a reload;
// the PIN is checked on every request.
func TestCameraDashboardsCached(t *testing.T) {
	rig := newCameraRig(t)
	const gate = "/api/camera/gate/snapshot"
	if r := rig.viaTunnel("cloud:1", gate); r.code != http.StatusOK {
		t.Fatalf("first: %d %s", r.code, r.raw)
	}
	if _, err := rig.s.luaExecutor.Execute(`Dashboard.new('cams'):name('Kamery'):remote():section('S', 'camera-video')
  :image('still', 'Ogród', Camera.snapshotUrl('still')):build()`); err != nil {
		t.Fatal(err)
	}
	if r := rig.viaTunnel("cloud:1", gate); r.code != http.StatusOK {
		t.Errorf("cached: %d %s", r.code, r.raw)
	}
	rig.s.DashboardsReloaded()
	if r := rig.viaTunnel("cloud:1", gate); r.code != http.StatusNotFound {
		t.Errorf("after a reload: %d %s", r.code, r.raw)
	}

	// cached, the PIN dashboard's camera still asks for the PIN on each request
	const vault = "/api/camera/vault/snapshot"
	for range 2 {
		if r := rig.viaTunnel("cloud:1", vault); r.code != http.StatusNotFound {
			t.Errorf("without the PIN: %d %s", r.code, r.raw)
		}
	}
	auth := rig.tunnelDo(http.MethodPost, "cloud:1", "/api/dashboard/vault/auth", `{"pin":"1234"}`)
	rig.cookies = (&http.Response{Header: auth.hdr}).Cookies()
	if r := rig.viaTunnel("cloud:1", vault); r.code != http.StatusOK {
		t.Errorf("with the PIN: %d %s", r.code, r.raw)
	}
	rig.cookies = nil
	if r := rig.viaTunnel("cloud:1", vault); r.code != http.StatusNotFound {
		t.Errorf("the PIN dropped: %d %s", r.code, r.raw)
	}
}

// discardWriter is a ResponseWriter that keeps nothing of the body.
type discardWriter struct{ h http.Header }

func (w *discardWriter) Header() http.Header         { return w.h }
func (w *discardWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *discardWriter) WriteHeader(int)             {}

// Serving a cached snapshot does not copy the image per viewer.
func TestCameraSnapshotServedWithoutCopy(t *testing.T) {
	const size = 500 << 10
	cam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(make([]byte, size))
	}))
	t.Cleanup(cam.Close)
	cm := camera.NewManager()
	cm.Register(&camera.Camera{ID: "c", URL: cam.URL})
	s := &Server{cameraManager: cm}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/camera/:id/snapshot", s.handleAPICameraSnapshot)
	req := httptest.NewRequest(http.MethodGet, "/api/camera/c/snapshot", nil)
	serve := func() { r.ServeHTTP(&discardWriter{h: http.Header{}}, req) }
	serve()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	const n = 50
	for range n {
		serve()
	}
	runtime.ReadMemStats(&after)
	if per := (after.TotalAlloc - before.TotalAlloc) / n; per > size/10 {
		t.Errorf("%d bytes allocated per cached snapshot of %d", per, size)
	}
}
