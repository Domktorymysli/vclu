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

// A scheduler with its rules read and its commands recorded instead of sent (the CLU side is
// pkg/lua's tests).
const eventSchedulerDashboards = `
CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80003, EventBus:getShared())
SCH = RemoteEventScheduler:new(CLU212345678, "SCH0001", "harmonogram")
SCH._rules = { { id = 1, enabled = true, rule = "30 6 * * 0,1,2,3,4", minute = 30, hour = 6, days = { 0, 1, 2, 3, 4 } } }
SCH._readAt, SCH._lastState = os.time() + 3600, 1
SENT = {}
function SCH:execute(m, a) SENT[#SENT + 1] = m .. ":" .. tostring(a) end
function SCH:refresh() return self end
Dashboard.new('plan'):remote():section('S')
  :eventScheduler('h', 'Harmonogram', SCH)
  :eventScheduler('ro', 'Harmonogram', SCH, { remote = 'readonly' })
  :build()
`

// Through the cloud's tunnel and the apps' LAN listener: the values say read-only for a
// remote = 'readonly' widget and its actions are 403 with nothing sent; the other widget acts,
// a refused rule is 400 with its reason.
func TestEventSchedulerRemoteRoutes(t *testing.T) {
	dashCache.Invalidate()
	actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 100, burst: 100}
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(eventSchedulerDashboards); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine, calendarLimiter: newCalendarLimiter(), live: newLiveFeeds()}
	t.Cleanup(s.live.shutdown)
	gin.SetMode(gin.TestMode)
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	g, err := s.local.Issue("cloud:12", install12)
	if err != nil {
		t.Fatal(err)
	}
	s.local.SetMembers(members(1, "member", install12))
	tunnel, lanApp := s.TunnelHandler(), s.LocalHandler()
	lan := func(method, path, _ string, body string) tunnelResp {
		var req *http.Request
		if body != "" {
			req = httptest.NewRequest(method, path, strings.NewReader(body))
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		req.Header.Set("Authorization", "Bearer "+g.Token)
		w := httptest.NewRecorder()
		lanApp.ServeHTTP(w, req)
		out := tunnelResp{code: w.Code, raw: w.Body.String(), hdr: w.Header()}
		_ = json.Unmarshal(w.Body.Bytes(), &out.body) // not JSON: raw has it
		return out
	}
	tun := func(method, path, role, body string) tunnelResp { return do(tunnel, method, path, role, body) }

	for name, call := range map[string]func(method, path, role, body string) tunnelResp{"tunnel": tun, "LAN": lan} {
		dashCache.Invalidate()
		def := call("GET", "/api/dashboard/plan", "member", "")
		if def.code != http.StatusOK {
			t.Fatalf("%s definition: %d %s", name, def.code, def.raw)
		}
		if w := widgetOf(def.body, "ro"); w["type"] != "event_scheduler" || w["readonly"] != true || w["disabled"] == true {
			t.Errorf("%s read-only definition %v", name, w)
		}
		vals := call("GET", "/api/dashboard/plan/values", "member", "")
		ro, _ := vals.body["ro"].(map[string]any)
		h, _ := vals.body["h"].(map[string]any)
		if vals.code != http.StatusOK || ro["readonly"] != true || h["readonly"] != false || h["count"] != 1.0 {
			t.Errorf("%s values: %d %s", name, vals.code, vals.raw)
		}
		for _, a := range []string{`"add","value":{"hour":7,"minute":0}`, `"delete","value":{"id":1}`, `"enable","value":{"id":1}`,
			`"disable","value":{"id":1}`, `"start"`, `"stop"`} {
			r := call("POST", "/api/dashboard/plan/action", "member", `{"widgetId":"ro","action":`+a+`}`)
			if r.code != http.StatusForbidden || r.body["error"] != "readonly" {
				t.Errorf("%s read-only %s: %d %s", name, a, r.code, r.raw)
			}
		}
		if got := luaString(t, engine, `return table.concat(SENT, '|')`); got != "" {
			t.Errorf("%s: read-only sent %q", name, got)
		}
		r := call("POST", "/api/dashboard/plan/action", "member", `{"widgetId":"h","action":"add","value":{"hour":7,"minute":5,"days":[5,6]}}`)
		if r.code != http.StatusOK || r.body["success"] != true {
			t.Errorf("%s add: %d %s", name, r.code, r.raw)
		}
		if got := luaString(t, engine, `local s = table.concat(SENT, '|') SENT = {} return s`); got != "2:5 7 * * 5,6" {
			t.Errorf("%s add sent %q", name, got)
		}
		r = call("POST", "/api/dashboard/plan/action", "member", `{"widgetId":"h","action":"add","value":{"hour":7,"minute":5,"days":[]}}`)
		if r.code != http.StatusBadRequest || r.body["error"] != "choose at least one day" {
			t.Errorf("%s refused rule: %d %s", name, r.code, r.raw)
		}
	}
}
