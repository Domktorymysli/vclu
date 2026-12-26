package web

import (
	"encoding/json"
	"fmt"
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

// A car dashboard behind a remote PIN (#510): listed with pin, car and items, never the PIN; its
// action takes the PIN as on any PIN dashboard, through the tunnel and on the LAN.
func TestCarPinActions(t *testing.T) {
	rig := newRemoteWaysRig(t)
	if _, err := rig.engine.Execute(`car = { gate = 0 }
		Dashboard.new('brama'):name('Brama'):car():remote({ pin = true }):pin('4821'):section('Brama')
		  :button('gate_in', 'Brama', 'door-open', function() car.gate = car.gate + 1 end)
		  :build()`); err != nil {
		t.Fatal(err)
	}
	rig.s.DashboardsReloaded()
	gates := func() string {
		v, _ := rig.engine.Execute(`return tostring(car.gate)`)
		return v
	}
	list := rig.onLAN("GET", PathLocalDashboards, "")
	if strings.Contains(list.raw, "4821") {
		t.Errorf("the PIN in the LAN list: %s", list.raw)
	}
	var got ClientDashboards
	_ = json.Unmarshal([]byte(list.raw), &got)
	var brama *ClientDashboard
	for i := range got.Dashboards {
		if got.Dashboards[i].ID == "brama" {
			brama = &got.Dashboards[i]
		}
	}
	if brama == nil || !brama.Pin || !brama.Car || len(brama.Items) != 1 || brama.Items[0].ID != "gate_in" {
		t.Fatalf("LAN list: %s", list.raw)
	}

	body := `{"widgetId":"gate_in","action":"tap","source":"car"}`
	cookieOf := func(r tunnelResp) []*http.Cookie {
		var out []*http.Cookie
		for _, ck := range (&http.Response{Header: r.hdr}).Cookies() {
			if ck.Name == "vclu_dash_brama" {
				out = append(out, ck)
			}
		}
		return out
	}
	ways := []struct {
		name string
		send func(method, path, body string, cookies ...*http.Cookie) tunnelResp
	}{
		{"tunnel", func(m, p, b string, ck ...*http.Cookie) tunnelResp { return do(rig.tunnel, m, p, "member", b, ck...) }},
		{"LAN", rig.onLAN},
	}
	for n, w := range ways {
		if r := w.send("POST", "/api/dashboard/brama/action", body); r.code != http.StatusUnauthorized || gates() != fmt.Sprint(n) {
			t.Errorf("%s: without the PIN %d %s, gate %s", w.name, r.code, r.raw, gates())
		}
		wrong := w.send("POST", "/api/dashboard/brama/auth", `{"pin":"0000"}`)
		if wrong.code != http.StatusUnauthorized || len(cookieOf(wrong)) != 0 {
			t.Errorf("%s: wrong PIN %d", w.name, wrong.code)
		}
		if r := w.send("GET", "/api/dashboard/brama/values", ""); r.code != http.StatusUnauthorized {
			t.Errorf("%s: values without the PIN %d", w.name, r.code)
		}
		if r := w.send("POST", "/api/dashboard/brama/action", `{"widgetId":"gate_in","action":"tap","actionId":"car-pin-0001","check":true}`); r.code != http.StatusUnauthorized {
			t.Errorf("%s: check without the PIN %d %s", w.name, r.code, r.raw)
		}
		forged := &http.Cookie{Name: "vclu_dash_brama", Value: "9999999999.00"}
		if r := w.send("POST", "/api/dashboard/brama/action", body, forged); r.code != http.StatusUnauthorized || gates() != fmt.Sprint(n) {
			t.Errorf("%s: a made-up cookie %d, gate %s", w.name, r.code, gates())
		}
		ok := w.send("POST", "/api/dashboard/brama/auth", `{"pin":"4821"}`)
		if ok.code != http.StatusOK || len(cookieOf(ok)) != 1 || strings.Contains(ok.raw, "4821") {
			t.Fatalf("%s: right PIN %d %s", w.name, ok.code, ok.raw)
		}
		if r := w.send("POST", "/api/dashboard/brama/action", body, cookieOf(ok)...); r.code != http.StatusOK || gates() != fmt.Sprint(n+1) {
			t.Errorf("%s: with the PIN %d %s, gate %s", w.name, r.code, r.raw, gates())
		}
		if r := w.send("GET", "/api/dashboard/brama", "", cookieOf(ok)...); r.code != http.StatusOK || r.body["car"] != true || strings.Contains(r.raw, "4821") {
			t.Errorf("%s: definition %d %s", w.name, r.code, r.raw)
		}
	}
	// the cookie of the other dashboard opens nothing here
	if _, err := rig.engine.Execute(`Dashboard.new('inna'):remote({ pin = true }):pin('4821'):section('S'):build()`); err != nil {
		t.Fatal(err)
	}
	rig.s.DashboardsReloaded()
	other := do(rig.tunnel, "POST", "/api/dashboard/inna/auth", "member", `{"pin":"4821"}`)
	var ck []*http.Cookie
	for _, c := range (&http.Response{Header: other.hdr}).Cookies() {
		c.Name = "vclu_dash_brama"
		ck = append(ck, c)
	}
	if len(ck) != 1 {
		t.Fatalf("the other dashboard's PIN: %d %s", other.code, other.raw)
	}
	if r := do(rig.tunnel, "POST", "/api/dashboard/brama/action", "member", body, ck...); r.code != http.StatusUnauthorized || gates() != "2" {
		t.Errorf("another dashboard's cookie: %d, gate %s", r.code, gates())
	}
}
