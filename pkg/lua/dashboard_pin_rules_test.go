package lua

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/notify"
)

// :pin() without :auth() asks for the PIN in the panel too, in either order; :auth("public") or
// :auth("session") given in the chain, before or after :pin(), stays as given.
func TestDashboardPinAsksInPanel(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, `
		local function w(b) return b:section('S'):button('b', 'B', 'i', function() end):build() end
		w(Dashboard.new('a'):pin('1234'))
		w(Dashboard.new('b'):pin('1234'):remote({ pin = true }))
		w(Dashboard.new('c'):auth('public'):pin('1234'):remote({ pin = true }))
		w(Dashboard.new('d'):pin('1234'):auth('public'))
		w(Dashboard.new('e'):auth('session'):pin('1234'))
		w(Dashboard.new('f'))
		w(Dashboard.new('g'):pin(nil))`)
	for id, want := range map[string]string{"a": "pin", "b": "pin", "c": "public", "d": "public", "e": "session", "f": "public", "g": "public"} {
		var a map[string]any
		dashJSON(t, engine, `Dashboard.API.getAuth('`+id+`')`, &a)
		if a["auth"] != want {
			t.Errorf("%s: auth %v, want %s", id, a["auth"], want)
		}
	}
	for pin, want := range map[string]bool{"0000": false, "1234": true} {
		var v struct{ Valid bool }
		dashJSON(t, engine, `Dashboard.API.verifyPin('a', '`+pin+`')`, &v)
		if v.Valid != want {
			t.Errorf("panel PIN %q: valid %v", pin, v.Valid)
		}
	}
	// the remote PIN of an open panel ("c") still asks remotely
	var a map[string]any
	dashJSON(t, engine, `Dashboard.API.getAuth('c', 'member')`, &a)
	if a["auth"] != "pin" {
		t.Errorf("c remotely: %v", a)
	}
}

// remote({ pin = true }) without :pin() does not load: the error names the module's line, also
// with :remote() after the widgets; with :pin() after :remote(), it loads.
func TestDashboardRemotePinNeedsPin(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	for i, code := range []string{
		`Dashboard.new('x1'):remote({ pin = true }):section('S'):button('b', 'B', 'i', function() end):build()`,
		`Dashboard.new('x2'):section('S'):button('b', 'B', 'i', function() end):remote({ pin = true }):build()`,
		`Dashboard.new('x3'):auth('pin'):remote({ pin = true }):section('S'):build()`,
	} {
		if e := inModule(t, engine, "pin_x", code); !strings.Contains(e, "modules/pin_x.lua:1:") || !strings.Contains(e, `:pin("1234")`) {
			t.Errorf("chain %d: %q", i+1, e)
		}
	}
	if out := mustExec(t, engine, `return tostring(_dashboards['x1'] ~= nil or _dashboards['x2'] ~= nil or _dashboards['x3'] ~= nil)`); out != "false" {
		t.Errorf("a refused dashboard registered")
	}
	if e := inModule(t, engine, "pin_ok", `Dashboard.new('ok'):remote({ pin = true }):pin('1234'):section('S'):build()`); e != "" {
		t.Errorf(":pin() after :remote(): %s", e)
	}
}

// A dynamic dashboard refused at its build is that dashboard's error: a warning, nil for it, and
// the other dashboards still listed.
func TestDashboardDynamicRefusedAlone(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, `
		Dashboard.new('home'):remote():section('S'):build()
		Dashboard.dynamic('dyn', function(d) d:remote({ pin = true }):section('S') end)`)
	var list []struct{ ID string }
	dashJSON(t, engine, `Dashboard.API.remoteList()`, &list)
	if len(list) != 1 || list[0].ID != "home" {
		t.Errorf("remote list %+v, want home alone", list)
	}
	var a map[string]any
	dashJSON(t, engine, `Dashboard.API.getAuth('dyn')`, &a)
	if a["error"] == nil {
		t.Errorf("the refused dynamic dashboard answers %v", a)
	}
	// it is asked again next time: still refused, still alone
	dashJSON(t, engine, `Dashboard.API.remoteList()`, &list)
	if len(list) != 1 {
		t.Errorf("second list %+v", list)
	}
}

// push and push:admins with Cloud.notify's to: two pushes, each with an id of its own, and the
// buttons answer on both; a long id keeps the admins' id within 64 characters.
func TestNotify_AdminsPushOwnID(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	setRoutes(t, rs, map[string][]notify.Route{"general": {{Channel: "push"}, {Channel: "push:admins"}}})
	luaOK(t, engine, `LAST = assert(Cloud.notify{ title = "Brama", to = { 7 },
		actions = { { label = "Zamknij", run = function() return "zamknięta" end } } })`)
	if n := sent.count(); n != 2 {
		t.Fatalf("%d pushes, want 2", n)
	}
	sent.mu.Lock()
	people, admins := sent.all[0], sent.all[1]
	sent.mu.Unlock()
	id, _ := people["id"].(string)
	if id == "" || admins["id"] != id+":admins" {
		t.Errorf("ids %v and %v", people["id"], admins["id"])
	}
	if out := mustExec(t, engine, `return LAST`); out != id {
		t.Errorf("Cloud.notify returned %s, the people's push is %s", out, id)
	}
	for _, nid := range []string{id, id + ":admins"} {
		if out := mustExec(t, engine, `return Cloud._action("`+nid+`", "1", "cloud:1", "Ola", "admin")`); !strings.Contains(out, `"ok":true`) || !strings.Contains(out, "zamknięta") {
			t.Errorf("button on %s: %s", nid, out)
		}
	}
	// the admins' push keeps the suffix whatever the route's order
	setRoutes(t, rs, map[string][]notify.Route{"general": {{Channel: "push:admins"}, {Channel: "push"}}})
	luaOK(t, engine, `assert(Cloud.notify{ id = "brama-1", title = "Odwrotnie", to = { 7 } })`)
	sent.mu.Lock()
	a, p := sent.all[len(sent.all)-2], sent.all[len(sent.all)-1]
	sent.mu.Unlock()
	if a["id"] != "brama-1:admins" || p["id"] != "brama-1" {
		t.Errorf("reversed route: admins %v, people %v", a["id"], p["id"])
	}
	long := strings.Repeat("a", 64)
	luaOK(t, engine, `assert(Cloud.notify{ id = "`+long+`", title = "Długie", to = { 7 } })`)
	sent.mu.Lock()
	adm := sent.all[len(sent.all)-2]
	sent.mu.Unlock()
	b, _ := json.Marshal(adm)
	if aid, _ := adm["id"].(string); adm["to"] != "admins" || len(aid) != 64 || !strings.HasSuffix(aid, ":admins") {
		t.Errorf("a long id's admins push: %s", b)
	}
}
