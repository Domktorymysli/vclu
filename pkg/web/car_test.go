package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

// A car dashboard (#468): an ordinary remote dashboard marked :car(), with roles.
const carTunnelDashboard = `
car = { gate = 0, opened = 0, porch = 0 }
Dashboard.new('auto'):name('Auto'):icon('car-front'):car():remote():roles('gosia')
  :section('Auto')
  :button('gate_in', 'Brama', 'door-open', function() car.gate = car.gate + 1 end, { remote = { confirm = true } })
  :gate('garage', 'Garaż', { open = function() car.opened = car.opened + 1 end, hold = false })
  :toggle('porch', 'Światło', 'lightbulb', function() return false end, function() car.porch = car.porch + 1 end, { remote = 'readonly' })
  :build()
`

// The device API's list carries car and the items as the cloud's list does, so the apps draw
// the car's screen on the LAN too.
func TestClientCarDashboards(t *testing.T) {
	s, r := clientsSite(t)
	if _, err := s.luaExecutor.Execute(carTunnelDashboard); err != nil {
		t.Fatal(err)
	}
	_, token := newClient(t, r, `{"name":"Telefon","profiles":["brama"],"roles":["gosia"]}`)
	res := call(r, "GET", "/api/v1/dashboards", token, "")
	list, _ := res.body["dashboards"].([]any)
	byID := map[string]map[string]any{}
	for _, d := range list {
		m := d.(map[string]any)
		byID[m["id"].(string)] = m
	}
	auto, gosia := byID["auto"], byID["gosia"]
	if res.code != 200 || auto == nil || gosia == nil {
		t.Fatalf("dashboards %d %v", res.code, res.body)
	}
	if _, has := gosia["car"]; has || gosia["items"] != nil {
		t.Errorf("an ordinary dashboard: %v", gosia)
	}
	want := `[{"confirm":true,"icon":"door-open","id":"gate_in","name":"Brama","type":"button"},` +
		`{"icon":"door-closed","id":"garage","name":"Garaż","type":"gate"},` +
		`{"icon":"lightbulb","id":"porch","name":"Światło","readonly":true,"type":"toggle"}]`
	if auto["car"] != true || mustJSON(auto["items"]) != want {
		t.Errorf("car dashboard: %v\nitems %s\nwant  %s", auto, mustJSON(auto["items"]), want)
	}
}

// An item is its widget: an action from the car goes the remote way with the widget's checks
// (roles, readonly, confirm), and a body claiming the car grants nothing.
func TestTunnelCarActions(t *testing.T) {
	dashCache.Invalidate()
	actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 100, burst: 100}
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(tunnelDashboards + carTunnelDashboard); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine, calendarLimiter: newCalendarLimiter(), live: newLiveFeeds()}
	t.Cleanup(s.live.shutdown)
	gin.SetMode(gin.TestMode)
	tunnel := s.TunnelHandler()
	get := func(expr string) string {
		out, err := engine.Execute("return tostring(" + expr + ")")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	act := func(dash, widget, action, extra string) tunnelResp {
		return do(tunnel, "POST", "/api/dashboard/"+dash+"/action", "member",
			`{"widgetId":"`+widget+`","action":"`+action+`","source":"car"`+extra+`}`)
	}

	if r := act("auto", "porch", "toggle", `,"value":true,"confirmed":true,"held":true`); r.code != http.StatusForbidden || get("car.porch") != "0" {
		t.Errorf("readonly from the car: %d %s", r.code, r.raw)
	}
	if r := act("auto", "gate_in", "tap", ""); r.code != http.StatusBadRequest || get("car.gate") != "0" {
		t.Errorf("unconfirmed from the car: %d %s", r.code, r.raw)
	}
	if r := act("auto", "gate_in", "tap", `,"confirmed":true`); r.code != 200 || get("car.gate") != "1" {
		t.Errorf("confirmed from the car: %d %s", r.code, r.raw)
	}
	if r := act("auto", "garage", "open", ""); r.code != 200 || get("car.opened") != "1" {
		t.Errorf("gate from the car: %d %s", r.code, r.raw)
	}
	if r := act("auto", "garage", "close", ""); !strings.Contains(r.raw, "No close function") {
		t.Errorf("a gate without close: %d %s", r.code, r.raw)
	}
	// the car names no other dashboard's widgets, and an ordinary dashboard keeps its checks
	if r := act("auto", "lamp", "toggle", `,"value":true`); !strings.Contains(r.raw, "Widget not found") {
		t.Errorf("another dashboard's widget: %d %s", r.code, r.raw)
	}
	if r := act("home", "ro", "toggle", `,"value":true`); r.code != http.StatusForbidden {
		t.Errorf("readonly with source car: %d %s", r.code, r.raw)
	}
	if r := act("home", "gate", "tap", ""); r.code != http.StatusBadRequest || get("st.gate") != "0" {
		t.Errorf("unconfirmed with source car: %d %s", r.code, r.raw)
	}

	// roles: a member without gosia does not reach the car dashboard
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	s.local.SetMembers(members(1, "member"))
	if r := act("auto", "garage", "open", ""); r.code != http.StatusNotFound || get("car.opened") != "1" {
		t.Errorf("without the role: %d %s", r.code, r.raw)
	}
	if r := do(tunnel, "GET", "/api/dashboard/auto", "member", ""); r.code != http.StatusNotFound {
		t.Errorf("definition without the role: %d", r.code)
	}
	withRole := members(2, "member")
	withRole.Members[0].Roles = []string{"gosia"}
	s.local.SetMembers(withRole)
	if r := do(tunnel, "GET", "/api/dashboard/auto", "member", ""); r.code != 200 || r.body["car"] != true {
		t.Errorf("definition with the role: %d %s", r.code, r.raw)
	}
}
