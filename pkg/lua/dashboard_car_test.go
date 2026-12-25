package lua

import (
	"strings"
	"testing"
)

// Car dashboards (#468): :car() marks a dashboard for the apps' car screen.

const carDash = `_dashboards = {}; _dashboardOrder = {}
GATE_LOG = {}
Dashboard.new('auto'):name('Auto Tytusa'):icon('car-front')
	:car()
	:remote()
	:roles('owner')
	:section('Auto')
		:button('gate_in', 'Brama', 'door-open', function() GATE_LOG[#GATE_LOG + 1] = 'tap' end, { remote = { confirm = true } })
		:gate('garage', 'Garaż', { open = function() GATE_LOG[#GATE_LOG + 1] = 'open' end,
			close = function() GATE_LOG[#GATE_LOG + 1] = 'close' end, stop = function() end, hold = false })
		:toggle('porch', 'Światło', 'lightbulb', function() return true end, function(v) GATE_LOG[#GATE_LOG + 1] = 'porch' end, { remote = 'readonly' })
		:cover('blind', 'Roleta w salonie od ogrodu', 'window', { open = function() end, set = function(p) GATE_LOG[#GATE_LOG + 1] = 'set' end })
		:button('leaving', '  Wychodzę  ', 'Bad Icon!', function() end, { confirm = 'Na pewno?' })
	:build()`

type carItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Type     string `json:"type"`
	Confirm  bool   `json:"confirm"`
	Close    bool   `json:"close"`
	Stop     bool   `json:"stop"`
	Readonly bool   `json:"readonly"`
}

func TestCarDashboardRefusedAtTheLine(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	ok := "local function f() end\nlocal d = Dashboard.new('a'):car():remote():section('S')\n"
	for _, tc := range []struct{ code, want string }{
		{ok + `d:status('t', 'T', 'i', f)`, `a status is not for the car screen`},
		{ok + `d:slider('s', 'S', 0, 10, f, f)`, `a slider is not for the car screen`},
		{ok + `d:button('b', 'B', 'i', f, { hold = true })`, `hold is not for the car screen`},
		{ok + `d:toggle('b', 'B', 'i', f, f, { hold = 500 })`, `hold is not for the car screen`},
		{ok + `d:gate('g', 'G', { open = f })`, `a gate holds Open and Close unless hold = false`},
		{ok + `d:button('b', 'B', 'i', f, { remote = false })`, `remote = false would be an empty tile`},
		{ok + `d:cover('c', 'C', 'i', { close = f })`, `a cover in the car needs fns.open`},
		{ok + `d:button('b.1', 'B', 'i', f)`, `the id of a car widget is letters, digits`},
		{ok + `d:section('Second')`, `a car dashboard has one section`},
		{ok + `d:button('b', 'B', 'i', f, { visible = f })`, `visible is not for the car screen`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):car():remote()\nd:section('S', 'i', { visible = f })", `visible is not for the car screen`},
		{ok + `d:floor('Parter')`, `no floor`},
		{ok + `d:button('a1', 'A', 'i', f):button('a2', 'A', 'i', f):button('a3', 'A', 'i', f):button('a4', 'A', 'i', f):button('a5', 'A', 'i', f):button('a6', 'A', 'i', f):button('a7', 'A', 'i', f)`, `at most 6 widgets`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):car():remote()\nd:header()", `has no header`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):car():remote({ pin = true })", `no PIN on a car dashboard`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):remote({ pin = true }):pin('1234')\nd:car()", `no PIN on a car dashboard`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):section('S'):status('t', 'T', 'i', f)\nd:car()", `a status is not for the car screen`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):header():section('S')\nd:car()", `no header, floor or area`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):car():section('S'):button('b', 'B', 'i', f)\nd:build()", `call :remote()`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):car():remote():section('S')\nd:build()", `needs a widget`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):car():remote({ lan = true }):section('S'):button('b', 'B', 'i', f)\nd:build()", `no remote({ lan = true }) on a car dashboard`},
		{"local f = function() end\nlocal d = Dashboard.new('a'):remote({ lan = true }):car():section('S'):button('b', 'B', 'i', f)\nd:build()", `no remote({ lan = true }) on a car dashboard`},
		{"local f = function() end\nlocal s = Dashboard.new('a'):car():remote():section('S')\ns:build()", `needs a widget`},
		{"local f = function() end\nlocal s = Dashboard.new('a'):car():remote():section('S'):button('b', 'B', 'i', f)\ns:remote(false):build()", `call :remote()`},
	} {
		lines := strings.Count(tc.code, "\n") + 1
		e := inModule(t, engine, "car", tc.code)
		at := "modules/car.lua:" + string(rune('0'+lines)) + ":"
		if !strings.Contains(e, tc.want) || !strings.Contains(e, at) {
			t.Errorf("%s:\n  got %q\n  want %q at %s", tc.code, e, tc.want, at)
		}
	}
	// an opts table turned to remote = false after the check keeps the widget out of the items
	mustExec(t, engine, `local o = {}
		Dashboard.new('later'):car():remote():section('S'):button('x', 'X', 'i', function() end, o):button('y', 'Y', 'i', function() end):build()
		o.remote = false`)
	if out := mustExec(t, engine, `return Dashboard.API.remoteList()`); !strings.Contains(out, `"id":"y"`) || strings.Contains(out, `"id":"x"`) {
		t.Errorf("remote = false later: %s", out)
	}
	// :car() inside Dashboard.dynamic is refused (each request would build it again)
	mustExec(t, engine, `Dashboard.dynamic('dyn', function(d) d:car():remote():section('S'):button('b', 'B', 'i', function() end) end)`)
	if out := mustExec(t, engine, `return Dashboard.API.remoteList()`); strings.Contains(out, `"dyn"`) {
		t.Errorf("a dynamic car dashboard listed: %s", out)
	}
	if e := inModule(t, engine, "car", strings.Split(carDash, "\n")[0]+"\n"+strings.Join(strings.Split(carDash, "\n")[1:], "\n")); e != "" {
		t.Errorf("the issue's car dashboard: %s", e)
	}
}

func TestCarDashboardListed(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, carDash)
	mustExec(t, engine, `Dashboard.new('home'):remote():section('S'):button('b', 'B', 'i', function() end):build()`)

	var list []struct {
		ID    string    `json:"id"`
		Car   bool      `json:"car"`
		Roles []string  `json:"roles"`
		Items []carItem `json:"items"`
	}
	dashJSON(t, engine, `Dashboard.API.remoteList()`, &list)
	if len(list) != 2 || list[1].Car || list[1].Items != nil {
		t.Fatalf("list %+v: an ordinary dashboard has no car or items", list)
	}
	car := list[0]
	if !car.Car || car.ID != "auto" || strings.Join(car.Roles, ",") != "owner" || len(car.Items) != 5 {
		t.Fatalf("car dashboard %+v", car)
	}
	want := []carItem{
		{ID: "gate_in", Name: "Brama", Icon: "door-open", Type: "button", Confirm: true},
		{ID: "garage", Name: "Garaż", Icon: "door-closed", Type: "gate", Close: true, Stop: true},
		{ID: "porch", Name: "Światło", Icon: "lightbulb", Type: "toggle", Readonly: true},
		{ID: "blind", Name: "Roleta w salonie od ogrodu", Icon: "window", Type: "cover"},
		{ID: "leaving", Name: "Wychodzę", Type: "button", Confirm: true}, // a bad icon is left out
	}
	for i, w := range want {
		if car.Items[i] != w {
			t.Errorf("item %d: %+v, want %+v", i, car.Items[i], w)
		}
	}
	out := mustExec(t, engine, `return Dashboard.API.remoteList()`)
	if strings.Contains(out, `"value"`) || strings.Contains(out, `"state"`) || strings.Contains(out, `"close":false`) {
		t.Errorf("items carry state or false booleans: %s", out)
	}

	// the definition, for the house and a remote viewer, and the panel's list
	for _, call := range []string{`Dashboard.API.getDefinition('auto')`, `Dashboard.API.getDefinition('auto', 'member')`} {
		var def struct {
			Car     bool             `json:"car"`
			Widgets []map[string]any `json:"widgets"`
		}
		dashJSON(t, engine, call, &def)
		if !def.Car || len(def.Widgets) != 5 {
			t.Errorf("%s: car %v, %d widgets", call, def.Car, len(def.Widgets))
		}
	}
	var panel []struct {
		ID  string `json:"id"`
		Car bool   `json:"car"`
	}
	dashJSON(t, engine, `Dashboard.API.list()`, &panel)
	for _, d := range panel {
		if d.Car != (d.ID == "auto") {
			t.Errorf("panel list: %+v", d)
		}
	}
}

// A name is cut where the cloud cuts it (60 characters), a long label only warns.
func TestCarDashboardLongNames(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	long := strings.Repeat("ż", 70)
	mustExec(t, engine, `Dashboard.new('a'):car():remote():section('S'):button('b', '`+long+`', 'i', function() end):build()`)
	var list []struct {
		Items []carItem `json:"items"`
	}
	dashJSON(t, engine, `Dashboard.API.remoteList()`, &list)
	if len(list) != 1 || len(list[0].Items) != 1 || list[0].Items[0].Name != strings.Repeat("ż", 60) {
		t.Errorf("long name: %+v", list)
	}
}

// An item is its widget: through the remote path it does what the widget does, with the
// widget's checks, and nothing the widget would not.
func TestCarDashboardActionsAreTheWidgets(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, carDash)
	member := `{ role = "member" }`
	for _, tc := range []struct{ widget, action, value, ctx, want string }{
		{"gate_in", "tap", "nil", member, "confirmation required"},
		{"porch", "toggle", "true", member, "readonly"},
		{"porch", "toggle", "true", `{ role = "member", confirmed = true }`, "readonly"},
		{"garage", "tap", "nil", member, "Invalid action for gate"},
		{"gate_in", "toggle", "true", `{ role = "member", confirmed = true }`, "Invalid action for button"},
		{"nothere", "tap", "nil", member, "Widget not found"},
	} {
		res := widgetAction(t, engine, "auto", tc.widget, tc.action, tc.value, tc.ctx)
		if e, _ := res["error"].(string); !strings.Contains(e, tc.want) {
			t.Errorf("%s %s: %v, want %q", tc.widget, tc.action, res, tc.want)
		}
	}
	if log := mustExec(t, engine, `return table.concat(GATE_LOG, ',')`); log != "" {
		t.Fatalf("refused actions ran: %s", log)
	}
	for _, tc := range []struct{ widget, action, ctx string }{
		{"gate_in", "tap", `{ role = "member", confirmed = true }`},
		{"garage", "open", member}, // hold = false: a tap opens
		{"garage", "close", member},
	} {
		if res := widgetAction(t, engine, "auto", tc.widget, tc.action, "nil", tc.ctx); res["success"] != true {
			t.Errorf("%s %s: %v", tc.widget, tc.action, res)
		}
	}
	if log := mustExec(t, engine, `return table.concat(GATE_LOG, ',')`); log != "tap,open,close" {
		t.Errorf("ran %s", log)
	}

	// a car dashboard behind a remote PIN cannot be made, and one a role does not see is not
	// listed for it: that is Go's (mayView), the list carries the roles
	var def map[string]any
	dashJSON(t, engine, `Dashboard.API.getAuth('auto', 'member')`, &def)
	if def["auth"] != "public" {
		t.Errorf("auth %v", def)
	}
}
