package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

// :remote({ lan, cloud }) (#473): a dashboard reaches the apps on the ways it names, and on the
// other way it is a dashboard that does not exist.
const remoteWaysDashboards = `
st = { lamp = false, sejf = 0 }
for _, id in ipairs({ 'garaz', 'brama' }) do Camera.register(id, { url = 'http://h/' .. id }) end
Dashboard.new('dom'):name('Dom'):remote()
  :section('S', 'house'):toggle('lamp', 'Lampa', 'lamp', function() return st.lamp end, function(v) st.lamp = v end)
  :build()
Dashboard.new('sejf'):name('Sejf'):remote({ cloud = false, pin = true }):pin('1234')
  :section('S', 'safe')
  :button('open', 'Otwórz', 'unlock', function() st.sejf = st.sejf + 1 end)
  :image('cam', 'Garaż', Camera.snapshotUrl('garaz'))
  :build()
Dashboard.new('zdalny'):name('Zdalny'):remote({ lan = false })
  :section('S', 'cloud'):image('cam', 'Brama', Camera.snapshotUrl('brama'))
  :build()
`

type remoteWaysRig struct {
	s      *Server
	engine *lua.LuaEngine
	tunnel http.Handler
	lan    http.Handler
	token  string
}

func newRemoteWaysRig(t *testing.T) *remoteWaysRig {
	t.Helper()
	dashCache.Invalidate()
	actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 100, burst: 100}
	pinLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 1, burst: 5}
	dashPinLocks = newPinLockout()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(remoteWaysDashboards); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine,
		calendarLimiter: newCalendarLimiter(), live: newLiveFeeds()}
	t.Cleanup(s.live.shutdown)
	gin.SetMode(gin.TestMode)
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	g, err := s.local.Issue("cloud:12", install12)
	if err != nil {
		t.Fatal(err)
	}
	s.local.SetMembers(members(1, "member", install12))
	return &remoteWaysRig{s: s, engine: engine, tunnel: s.TunnelHandler(), lan: s.LocalHandler(), token: g.Token}
}

func (rig *remoteWaysRig) onLAN(method, path, body string, cookies ...*http.Cookie) tunnelResp {
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	req.Header.Set("Authorization", "Bearer "+rig.token)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	rig.lan.ServeHTTP(w, req)
	out := tunnelResp{code: w.Code, raw: w.Body.String(), hdr: w.Header()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

// The paths a dashboard is reached by: definition, values, action, PIN, page, socket.
func remoteWaysPaths(id string) [][3]string {
	return [][3]string{
		{"GET", "/api/dashboard/" + id, ""},
		{"GET", "/api/dashboard/" + id + "/values", ""},
		{"POST", "/api/dashboard/" + id + "/action", `{"widgetId":"open","action":"tap"}`},
		{"POST", "/api/dashboard/" + id + "/auth", `{"pin":"1234"}`},
		{"GET", "/d/" + id, ""},
		{"GET", "/api/dashboard/" + id + "/ws", ""},
	}
}

// cloud = false: through the tunnel every request for it is the unknown dashboard's 404, its
// camera too; on the LAN it opens, with its PIN and actions as for :remote().
func TestRemoteWaysTunnelLANOnly(t *testing.T) {
	rig := newRemoteWaysRig(t)
	for _, p := range remoteWaysPaths("nieznany") {
		unknown := do(rig.tunnel, p[0], p[1], "member", p[2])
		path := strings.Replace(p[1], "nieznany", "sejf", 1)
		r := do(rig.tunnel, p[0], path, "member", p[2])
		if unknown.code != http.StatusNotFound || r.code != unknown.code || r.raw != unknown.raw {
			t.Errorf("tunnel %s %s: %d %q, unknown %d %q", p[0], path, r.code, r.raw, unknown.code, unknown.raw)
		}
		if strings.Contains(r.raw, "Sejf") {
			t.Errorf("tunnel %s: names the dashboard: %s", p[1], r.raw)
		}
	}
	if r := do(rig.tunnel, "GET", "/api/camera/garaz/snapshot", "owner", ""); r.code != http.StatusNotFound {
		t.Errorf("tunnel: the LAN-only dashboard's camera = %d", r.code)
	}
	if v, _ := rig.engine.Execute(`return st.sejf`); v != "0" {
		t.Errorf("an action through the tunnel ran: %s", v)
	}

	// on the LAN: the PIN, then the action and the camera (no camera manager: past the check 503)
	if r := rig.onLAN("POST", "/api/dashboard/sejf/action", `{"widgetId":"open","action":"tap"}`); r.code == http.StatusOK {
		t.Errorf("LAN action without the PIN: %d", r.code)
	}
	req := httptest.NewRequest("POST", "/api/dashboard/sejf/auth", strings.NewReader(`{"pin":"1234"}`))
	req.Header.Set("Authorization", "Bearer "+rig.token)
	w := httptest.NewRecorder()
	rig.lan.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("LAN PIN: %d %s", w.Code, w.Body)
	}
	cookies := w.Result().Cookies()
	if r := rig.onLAN("GET", "/api/dashboard/sejf", "", cookies...); r.code != http.StatusOK || r.body["name"] != "Sejf" {
		t.Errorf("LAN definition: %d %s", r.code, r.raw)
	}
	if r := rig.onLAN("POST", "/api/dashboard/sejf/action", `{"widgetId":"open","action":"tap"}`, cookies...); r.code != http.StatusOK {
		t.Errorf("LAN action: %d %s", r.code, r.raw)
	}
	if v, _ := rig.engine.Execute(`return st.sejf`); v != "1" {
		t.Errorf("the LAN action ran %s times", v)
	}
	if r := rig.onLAN("GET", "/api/camera/garaz/snapshot", "", cookies...); r.code != http.StatusServiceUnavailable {
		t.Errorf("LAN camera of the LAN-only dashboard = %d", r.code)
	}
}

// lan = false: on the LAN listener it is the unknown dashboard's 404, its camera too; through the
// tunnel it works as before.
func TestRemoteWaysLANCloudOnly(t *testing.T) {
	rig := newRemoteWaysRig(t)
	for _, p := range remoteWaysPaths("nieznany") {
		unknown := rig.onLAN(p[0], p[1], p[2])
		path := strings.Replace(p[1], "nieznany", "zdalny", 1)
		r := rig.onLAN(p[0], path, p[2])
		if unknown.code != http.StatusNotFound || r.code != unknown.code || r.raw != unknown.raw {
			t.Errorf("LAN %s %s: %d %q, unknown %d %q", p[0], path, r.code, r.raw, unknown.code, unknown.raw)
		}
	}
	if r := rig.onLAN("GET", "/api/camera/brama/snapshot", ""); r.code != http.StatusNotFound {
		t.Errorf("LAN: the cloud-only dashboard's camera = %d", r.code)
	}
	if r := do(rig.tunnel, "GET", "/api/dashboard/zdalny", "member", ""); r.code != http.StatusOK || r.body["name"] != "Zdalny" {
		t.Errorf("tunnel definition: %d %s", r.code, r.raw)
	}
	if r := do(rig.tunnel, "GET", "/api/camera/brama/snapshot", "member", ""); r.code != http.StatusServiceUnavailable {
		t.Errorf("tunnel camera of the cloud-only dashboard = %d", r.code)
	}
	if r := do(rig.tunnel, "GET", "/api/dashboard/dom", "member", ""); r.code != http.StatusOK {
		t.Errorf("tunnel: a dashboard on both ways = %d", r.code)
	}
	if r := rig.onLAN("GET", "/api/dashboard/dom", ""); r.code != http.StatusOK {
		t.Errorf("LAN: a dashboard on both ways = %d", r.code)
	}
}

// The LAN listener lists a member's dashboards itself (the cloud's list never has the LAN-only
// ones): those offered on the LAN, lan: true on those never offered through the cloud.
func TestRemoteWaysLANList(t *testing.T) {
	rig := newRemoteWaysRig(t)
	ping := rig.onLAN("GET", "/api/local/ping", "")
	if caps, _ := ping.body["caps"].([]any); !strings.Contains(mustJSON(caps), `"`+LocalCapDashboards+`"`) {
		t.Errorf("ping caps: %s", ping.raw)
	}
	r := rig.onLAN("GET", PathLocalDashboards, "")
	if r.code != http.StatusOK || r.hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("list: %d %s", r.code, r.raw)
	}
	var list ClientDashboards
	if err := json.Unmarshal([]byte(r.raw), &list); err != nil {
		t.Fatal(err)
	}
	got := map[string]ClientDashboard{}
	var order []string
	for _, d := range list.Dashboards {
		got[d.ID] = d
		order = append(order, d.ID)
	}
	if strings.Join(order, ",") != "dom,sejf" {
		t.Fatalf("listed %s; want dom, sejf (zdalny has lan = false)", r.raw)
	}
	if d := got["sejf"]; !d.LAN || !d.Pin || d.Name != "Sejf" {
		t.Errorf("the LAN-only dashboard: %+v", d)
	}
	if d := got["dom"]; d.LAN || strings.Contains(r.raw, `"dom","name":"Dom","lan"`) {
		t.Errorf("a dashboard on both ways has no lan: %s", r.raw)
	}

	// :roles() as everywhere: gone for a member without the role
	if _, err := rig.engine.Execute(`Dashboard.new('gosia'):remote({ cloud = false }):roles('gosia'):section('S', 'i'):build()`); err != nil {
		t.Fatal(err)
	}
	rig.s.DashboardsReloaded()
	if r := rig.onLAN("GET", PathLocalDashboards, ""); strings.Contains(r.raw, `"gosia"`) {
		t.Errorf("listed without the role: %s", r.raw)
	}
	m := members(2, "member", install12)
	m.Members[0].Roles = []string{"gosia"}
	rig.s.local.SetMembers(m)
	if r := rig.onLAN("GET", PathLocalDashboards, ""); !strings.Contains(r.raw, `"gosia"`) {
		t.Errorf("not listed with the role: %s", r.raw)
	}

	// not through the tunnel, not without a token
	if r := do(rig.tunnel, "GET", PathLocalDashboards, "member", ""); r.code != http.StatusNotFound {
		t.Errorf("through the tunnel: %d", r.code)
	}
	req := httptest.NewRequest("GET", PathLocalDashboards, nil)
	w := httptest.NewRecorder()
	rig.lan.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("without a token: %d", w.Code)
	}
}

// A client of the device API: /api/v1/dashboards leaves out lan = false, marks cloud = false.
func TestRemoteWaysClientList(t *testing.T) {
	s, r := clientsSite(t)
	if _, err := s.luaExecutor.Execute(`
		Dashboard.new('kiosk'):name('Kiosk'):remote({ cloud = false }):roles('kiosk'):section('S', 'i'):build()
		Dashboard.new('daleko'):name('Daleko'):remote({ lan = false }):roles('kiosk'):section('S', 'i'):build()
		Dashboard.new('oba'):name('Oba'):remote():roles('kiosk'):section('S', 'i'):build()
	`); err != nil {
		t.Fatal(err)
	}
	_, token := newClient(t, r, `{"name":"Tablet","profiles":["podglad"],"roles":["kiosk"]}`)
	res := call(r, "GET", "/api/v1/dashboards", token, "")
	raw := mustJSON(res.body)
	if res.code != http.StatusOK || !strings.Contains(raw, `"id":"kiosk","lan":true,"name":"Kiosk"}`) ||
		!strings.Contains(raw, `"id":"oba","name":"Oba"}`) || strings.Contains(raw, "daleko") {
		t.Errorf("client list: %d %s", res.code, raw)
	}
}

// What a person sees (#442) through the tunnel never names a LAN-only dashboard; on the LAN it
// does, with lan: true.
func TestRemoteWaysSees(t *testing.T) {
	rig := newRemoteWaysRig(t)
	tun := do(rig.tunnel, "GET", PathSees, "member", "")
	if tun.code != http.StatusOK || strings.Contains(tun.raw, "sejf") || strings.Contains(tun.raw, "Sejf") || !strings.Contains(tun.raw, `"zdalny"`) {
		t.Errorf("through the tunnel: %d %s", tun.code, tun.raw)
	}
	lan := rig.onLAN("GET", PathSees, "")
	if lan.code != http.StatusOK || !strings.Contains(lan.raw, `"id":"sejf"`) || !strings.Contains(lan.raw, `"lan":true`) {
		t.Errorf("on the LAN: %d %s", lan.code, lan.raw)
	}
}

// The panel's cloud page says which ways a shared dashboard has.
func TestRemoteWaysPanelShared(t *testing.T) {
	rig := newRemoteWaysRig(t)
	out, _ := rig.engine.Execute(`Dashboard.API.remoteList()`)
	got := map[string]sharedDashboard{}
	for _, d := range sharedDashboards(out, nil) {
		got[d.ID] = d
	}
	if d := got["sejf"]; !d.LANOnly || d.CloudOnly {
		t.Errorf("sejf %+v", d)
	}
	if d := got["zdalny"]; d.LANOnly || !d.CloudOnly {
		t.Errorf("zdalny %+v", d)
	}
	if d := got["dom"]; d.LANOnly || d.CloudOnly {
		t.Errorf("dom %+v", d)
	}
}

// A picture only a LAN-only dashboard names is the unknown picture's 404 through the tunnel, one
// only a cloud-only dashboard names the same on the LAN.
func TestRemoteWaysMedia(t *testing.T) {
	rig := newRemoteMediaRig(t)
	if _, err := rig.s.luaExecutor.Execute(`
		Dashboard.new('sejf'):remote({ cloud = false }):section('S'):image('i', 'Luzem', 'media:luzem'):build()
		Dashboard.new('zdalny'):remote({ lan = false }):section('S'):image('i', 'Kuchnia', 'media:kuchnia'):build()
	`); err != nil {
		t.Fatal(err)
	}
	rig.s.DashboardsReloaded()
	unknown := rig.via("GET", "cloud:12", "/media/"+strings.Repeat("a", 64)+".jpg")
	if w := rig.via("GET", "cloud:12", rig.urls["luzem"]); w.Code != http.StatusNotFound || w.Body.String() != unknown.Body.String() {
		t.Errorf("tunnel, LAN-only dashboard's picture: %d %s", w.Code, w.Body)
	}
	if w := rig.onLAN("GET", rig.urls["luzem"]); w.Code != http.StatusOK {
		t.Errorf("LAN, LAN-only dashboard's picture: %d", w.Code)
	}
	if w := rig.onLAN("GET", rig.urls["kuchnia"]); w.Code != http.StatusNotFound || w.Body.String() != unknown.Body.String() {
		t.Errorf("LAN, cloud-only dashboard's picture: %d %s", w.Code, w.Body)
	}
	if w := rig.via("GET", "cloud:12", rig.urls["kuchnia"]); w.Code != http.StatusOK {
		t.Errorf("tunnel, cloud-only dashboard's picture: %d", w.Code)
	}
}

// An id segment carrying a slash is the unknown dashboard on both ways: "dom/sejf" (LAN-only)
// is never checked as "dom".
func TestRemoteWaysEncodedSlash(t *testing.T) {
	rig := newRemoteWaysRig(t)
	if _, err := rig.engine.Execute(`Dashboard.new('dom/sejf'):remote({ cloud = false }):section('S', 'i'):build()`); err != nil {
		t.Fatal(err)
	}
	rig.s.DashboardsReloaded()
	for _, p := range []string{"/api/dashboard/dom%2Fsejf", "/api/dashboard/dom%2fsejf/values", "/d/dom%2Fsejf"} {
		if r := do(rig.tunnel, "GET", p, "member", ""); r.code != http.StatusNotFound {
			t.Errorf("tunnel %s = %d %s", p, r.code, r.raw)
		}
		if r := rig.onLAN("GET", p, ""); r.code != http.StatusNotFound {
			t.Errorf("LAN %s = %d %s", p, r.code, r.raw)
		}
	}
}

// Lua checks the way too: with Go's list claiming the LAN-only dashboard is offered through the
// cloud, the tunnel still gets no definition.
func TestRemoteWaysLuaChecksTheWay(t *testing.T) {
	rig := newRemoteWaysRig(t)
	rig.s.remoteRolesMu.Lock()
	rig.s.remoteDashboardsLocked()
	rig.s.remoteRolesCache["sejf"] = remoteDash{LAN: true, Cloud: true}
	rig.s.remoteRolesMu.Unlock()
	if r := do(rig.tunnel, "GET", "/api/dashboard/sejf", "member", ""); r.code != http.StatusNotFound {
		t.Errorf("tunnel = %d %s", r.code, r.raw)
	}
	if r := rig.onLAN("GET", "/api/dashboard/zdalny", ""); r.code == http.StatusOK {
		t.Errorf("LAN, cloud-only = %d %s", r.code, r.raw)
	}
}
