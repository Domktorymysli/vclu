package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

const routeIDDashboards = `
Dashboard.new('dom'):remote():section('S', 'house'):toggle('l', 'L', 'lamp', function() return false end, function() end):build()
Dashboard.new('dom/x'):remote():roles('gosia'):section('S', 'key')
  :toggle('l', 'L', 'lamp', function() return false end, function() routeIDAction = true end):build()
`

// Paths whose id segment is not carried plainly: each must be the unknown dashboard, never
// "dom/x" checked as "dom" nor anything else.
var oddDashboardPaths = []struct{ method, path string }{
	{"GET", "/api/dashboard/dom%2Fx"},
	{"GET", "/api/dashboard/dom%2fx"},
	{"GET", "/api/dashboard/dom%2Fx/values"},
	{"GET", "/api/dashboard/dom%2Fx/ws"},
	{"POST", "/api/dashboard/dom%2Fx/action"},
	{"GET", "/d/dom%2Fx"},
	{"GET", "/d/dom%2fX"},
	{"GET", "/api/dashboard/dom%252Fx"},
	{"GET", "/d/dom%252fx"},
	{"GET", "/api/dashboard/.."},
	{"GET", "/api/dashboard/%2E%2e/values"},
	{"GET", "/d/%2e%2E"},
	{"GET", "/api/dashboard/dom%5Cx"},
}

func newRouteIDServer(t *testing.T) (*Server, *lua.LuaEngine) {
	t.Helper()
	dashCache.Invalidate()
	actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 100, burst: 100}
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(routeIDDashboards); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine, calendarLimiter: newCalendarLimiter(), live: newLiveFeeds()}
	t.Cleanup(s.live.shutdown)
	gin.SetMode(gin.TestMode)
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	return s, engine
}

func checkOddPaths(t *testing.T, way string, send func(method, path, body string) (int, string), engine *lua.LuaEngine) {
	t.Helper()
	if code, _ := send("GET", "/api/dashboard/dom", ""); code != http.StatusOK {
		t.Fatalf("%s: dom = %d", way, code)
	}
	if code, _ := send("GET", "/api/dashboard/d%6Fm", ""); code != http.StatusOK {
		t.Errorf("%s: dom with an encoded letter = %d", way, code)
	}
	if code, _ := send("GET", "/api/dashboard/dom%2Fx/nope", ""); code != http.StatusNotFound {
		t.Errorf("%s: no such route = %d", way, code)
	}
	for _, p := range oddDashboardPaths {
		body := ""
		if p.method == "POST" {
			body = `{"widgetId":"l","action":"toggle","value":true}`
		}
		code, raw := send(p.method, p.path, body)
		if code != http.StatusNotFound || !strings.Contains(raw, "Dashboard not found") {
			t.Errorf("%s: %s %s = %d %s", way, p.method, p.path, code, raw)
		}
	}
	if v, _ := engine.Execute(`return tostring(routeIDAction)`); v == "true" {
		t.Errorf("%s: an action ran on dom/x", way)
	}
}

// Through the tunnel the access check reads the id the route serves: a member without the
// role never reaches "dom/x" through an id segment decoding to more than one segment.
func TestTunnelDashboardIDAsServed(t *testing.T) {
	s, engine := newRouteIDServer(t)
	s.local.SetMembers(members(1, "member"))
	tunnel := s.TunnelHandler()
	checkOddPaths(t, "tunnel", func(method, path, body string) (int, string) {
		r := do(tunnel, method, path, "member", body)
		return r.code, r.raw
	}, engine)

	// with the role too: such an id is refused, whoever asks
	withRole := members(2, "member")
	withRole.Members[0].Roles = []string{"gosia"}
	s.local.SetMembers(withRole)
	if r := do(tunnel, "GET", "/api/dashboard/dom%2Fx", "member", ""); r.code != http.StatusNotFound {
		t.Errorf("with the role = %d", r.code)
	}
}

// The same on the LAN listener, with a local token.
func TestLocalDashboardIDAsServed(t *testing.T) {
	s, engine := newRouteIDServer(t)
	g, err := s.local.Issue("cloud:12", install12)
	if err != nil {
		t.Fatal(err)
	}
	s.local.SetMembers(members(1, "member", install12))
	lanApp := s.LocalHandler()
	checkOddPaths(t, "lan", func(method, path, body string) (int, string) {
		var req *http.Request
		if body != "" {
			req = httptest.NewRequest(method, path, strings.NewReader(body))
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		req.Header.Set("Authorization", "Bearer "+g.Token)
		w := httptest.NewRecorder()
		lanApp.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}, engine)
}

// The id checked is the one the route serves.
func TestRouteDashboard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.UseRawPath, r.UnescapePathValues = true, true
	var id string
	var ok bool
	r.Use(func(c *gin.Context) { id, ok = routeDashboard(c) })
	r.GET("/api/dashboard/:id/values", func(c *gin.Context) {})
	r.GET("/api/camera/:id/snapshot", func(c *gin.Context) {})
	for _, tc := range []struct {
		path, id string
		ok       bool
	}{
		{"/api/dashboard/dom/values", "dom", true},
		{"/api/dashboard/%C5%82azienka/values", "łazienka", true},
		{"/api/dashboard/dom%2Fx/values", "dom/x", false},
		{"/api/dashboard/dom%252Fx/values", "dom%2Fx", false},
		{"/api/dashboard/../values", "..", false},
		{"/api/camera/a%2Fb/snapshot", "", true},
	} {
		id, ok = "?", false
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", tc.path, nil))
		if id != tc.id || ok != tc.ok {
			t.Errorf("%s = %q %v, want %q %v", tc.path, id, ok, tc.id, tc.ok)
		}
	}
}
