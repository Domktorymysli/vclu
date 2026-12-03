package main

import (
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/history"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// The device list and the commands go between the cloud client and Lua as the protocol has them.
func TestCloudObjectsAndCommand(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		_on = 0
		local lamp = { _lastState = 0, get = function(s) return s._lastState end, set = function() end,
			switchOn = function() _on = _on + 1 end, onChange = function() return function() end end }
		expose(lamp, "light", { id = "lamp", name = "Lampa", area = "Salon" }):pin("0420"):remote({ pin = true }):roles("domownicy")
	`); err != nil {
		t.Fatal(err)
	}
	list, err := cloudObjects(engine, func(path string) string { return "hidden:" + path })()
	if err != nil || len(list) != 1 {
		t.Fatalf("objects %+v %v", list, err)
	}
	if o := list[0]; o.Path != "vclu:lamp" || o.Type != "light" || o.Name != "Lampa" || o.Area != "Salon" ||
		o.Access != proto.AccessPin || len(o.Roles) != 1 || o.Roles[0] != "domownicy" || o.Automations != "hidden:vclu:lamp" {
		t.Errorf("object %+v", o)
	}

	// Lua's :automations() goes to the cloud before the page's level
	if _, err := engine.Execute(`
		local h = { _lastState = 0, get = function(s) return s._lastState end, set = function() end, onChange = function() return function() end end }
		expose(h, "light", { id = "led", name = "LED" }):remote():automations({ readonly = true })
	`); err != nil {
		t.Fatal(err)
	}
	list, _ = cloudObjects(engine, func(path string) string { return "hidden" })()
	if len(list) != 2 || list[1].Path != "vclu:led" || list[1].Automations != "readonly" || list[0].Automations != "hidden" {
		t.Errorf("objects with :automations() %+v", list)
	}

	run := cloudCommand(engine, nil)
	cmd := proto.Cmd{ID: "c1", Path: "vclu:lamp", Action: proto.ActionOn, Pin: "0420",
		Actor: proto.Actor{User: "cloud:7", Roles: []string{"domownicy"}}}
	if r := run(cmd, time.Now().Add(time.Minute)); !r.OK {
		t.Errorf("command = %+v", r)
	}
	if r := run(cmd, time.Now().Add(-time.Second)); r.Reason != proto.ReasonExpired {
		t.Errorf("past its deadline = %+v", r)
	}
	cmd.Actor.Roles = nil
	if r := run(cmd, time.Now().Add(time.Minute)); r.Reason != proto.ReasonForbidden {
		t.Errorf("without the role = %+v", r)
	}
	if out, _ := engine.Execute(`_on`); out != "1" {
		t.Errorf("switchOn ran %s times", out)
	}
}

// A home's cloud app is recorded apart from its member's phone, and learns its name for the history;
// only a well-formed app id gets there.
func TestCmdActor(t *testing.T) {
	app := &proto.ActorApp{ID: "3", Name: "MacBar"}
	for _, c := range []struct {
		actor proto.Actor
		want  string
	}{
		{proto.Actor{User: "cloud:7", Via: "app"}, "cloud:7"},
		{proto.Actor{User: "cloud:7", Via: "home_app", App: app}, "app:3@cloud:7"},
		{proto.Actor{User: "cloud:7", Via: "app", App: app}, "cloud:7"},
		{proto.Actor{User: "cloud:7", Via: "home_app"}, "cloud:7"},
		{proto.Actor{User: "cloud:7", Via: "home_app", App: &proto.ActorApp{ID: "3@cloud:1"}}, "cloud:7"},
	} {
		if got := cmdActor(c.actor); got != c.want {
			t.Errorf("%+v = %q, want %q", c.actor, got, c.want)
		}
	}

	engine := lua.NewLuaEngine()
	defer engine.Close()
	var noted []string
	run := cloudCommand(engine, func(id, name string) { noted = append(noted, id+"="+name) })
	run(proto.Cmd{ID: "c1", Path: "vclu:none", Action: proto.ActionOn, Actor: proto.Actor{User: "cloud:7", Via: "home_app", App: app}}, time.Now().Add(time.Minute))
	run(proto.Cmd{ID: "c2", Path: "vclu:none", Action: proto.ActionOn, Actor: proto.Actor{User: "cloud:7", Via: "app"}}, time.Now().Add(time.Minute))
	if len(noted) != 1 || noted[0] != "3=MacBar" {
		t.Errorf("noted %v", noted)
	}
}

// End to end in vCLU: a command from a home's cloud app changes the device, and the change is
// recorded with the app apart from its member (origin remote, app:<id>@cloud:<id>).
func TestHomeAppCommandInHistory(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	store := history.New(history.DefaultConfig(), nil)
	engine.SetHistoryStore(store)
	if _, err := engine.Execute(`
		local v = VirtualSwitch:new("v")
		_registry["virt.lamp"] = v
		expose(v, "switch", { id = "lamp", name = "Lampa" }):remote()
	`); err != nil {
		t.Fatal(err)
	}
	list, err := cloudObjects(engine, nil)()
	if err != nil || len(list) != 1 {
		t.Fatalf("objects %+v %v", list, err)
	}
	var noted string
	run := cloudCommand(engine, func(id, name string) { noted = id + "=" + name })
	actor := proto.Actor{User: "cloud:7", Name: "Anna", Via: "home_app", App: &proto.ActorApp{ID: "4821930571", Name: "MacBar"}}
	if r := run(proto.Cmd{ID: "c1", Path: list[0].Path, Action: proto.ActionOn, Actor: actor}, time.Now().Add(time.Minute)); !r.OK {
		t.Fatalf("command = %+v", r)
	}
	res, err := store.Search(history.SearchQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, e := range res.Entries {
		if e.Origin == "remote" && e.Actor == "app:4821930571@cloud:7" && e.CorrelationID == "c1" {
			found = true
		}
	}
	if !found || noted != "4821930571=MacBar" {
		t.Errorf("history %+v, noted %q", res.Entries, noted)
	}
}

// A plugin's actions reach the cloud only as the module grants them, and run as the protocol has it.
func TestCloudAppActions(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		PluginSandbox:create("@vclu/zakupy", { actions = {
			add = { allowed = true, description = { pl = "Dodaj" }, params = { item = { type = "string", required = true } } },
			clear_all = { allowed = true, confirm = true, description = "Wyczyść" },
			slow = { allowed = true, description = "Wolna" },
		} })
		local r, e = PluginSandbox:execute("@vclu/zakupy", [==[
			local p = Plugin:new("zakupy", {})
			local items = {}
			p:action("add", function(a) items[#items + 1] = a.item return { text = "Dodano " .. a.item, count = #items } end)
			p:action("clear_all", function() items = {} return { text = "Lista pusta" } end)
			p:action("slow", function() while true do end end)
		]==])
		assert(e == nil, tostring(e))
	`); err != nil {
		t.Fatal(err)
	}
	list := cloudAppActions(engine)
	if l := list(); len(l) != 0 {
		t.Fatalf("listed without a grant: %+v", l)
	}
	run := cloudAppAction(engine, nil)
	a := proto.AppAction{ID: "a1", Plugin: "@vclu/zakupy", Name: "add", Params: map[string]any{"item": "mleko"},
		Actor: proto.Actor{User: "cloud:7"}}
	if r := run(a, time.Now().Add(time.Minute)); r.Reason != proto.ReasonForbidden || r.Message == "" {
		t.Errorf("without a grant = %+v", r)
	}

	if _, err := engine.Execute(`Plugin.getPlugin("@vclu/zakupy"):action("*"):remote()`); err != nil {
		t.Fatal(err)
	}
	l := list()
	if len(l) != 3 || l[0].Name != "add" || l[0].Params["item"].Type != "string" || !l[0].Params["item"].Required ||
		l[1].Name != "clear_all" || !l[1].Confirm || len(l[1].Roles) != 0 {
		t.Fatalf("list = %+v", l)
	}
	if r := run(a, time.Now().Add(time.Minute)); !r.OK || r.Result.(map[string]any)["text"] != "Dodano mleko" {
		t.Errorf("add = %+v", r)
	}
	if r := run(a, time.Now().Add(-time.Second)); r.Reason != proto.ReasonExpired {
		t.Errorf("past its deadline = %+v", r)
	}
	a.Params = map[string]any{"item": 5.0}
	if r := run(a, time.Now().Add(time.Minute)); r.Reason != proto.ReasonInvalid {
		t.Errorf("bad param = %+v", r)
	}
	clear := proto.AppAction{ID: "a2", Plugin: "@vclu/zakupy", Name: "clear_all", Actor: proto.Actor{User: "cloud:7"}}
	if r := run(clear, time.Now().Add(time.Minute)); r.Reason != proto.ReasonConfirm || r.Message != "Potwierdź polecenie." {
		t.Errorf("clear_all unconfirmed = %+v", r)
	}
	clear.Confirmed = true
	if r := run(clear, time.Now().Add(time.Minute)); !r.OK || r.Result.(map[string]any)["text"] != "Lista pusta" {
		t.Errorf("clear_all confirmed = %+v", r)
	}
	// roles: the module narrows one action
	if _, err := engine.Execute(`Plugin.getPlugin("@vclu/zakupy"):action("clear_all"):remote():roles("admin")`); err != nil {
		t.Fatal(err)
	}
	if r := run(clear, time.Now().Add(time.Minute)); r.Reason != proto.ReasonForbidden {
		t.Errorf("clear_all without the role = %+v", r)
	}
	clear.Actor.Roles = []string{"admin"}
	if r := run(clear, time.Now().Add(time.Minute)); !r.OK {
		t.Errorf("clear_all with the role = %+v", r)
	}
	// the PIN: listed as needed, never as the PIN; the person's PIN reaches Lua
	if _, err := engine.Execute(`Plugin.getPlugin("@vclu/zakupy"):action("clear_all"):remote():pin("0420")`); err != nil {
		t.Fatal(err)
	}
	if l := list(); !l[1].Pin || l[0].Pin {
		t.Errorf("list with a PIN = %+v", l)
	}
	for pin, want := range map[string]string{"": proto.ReasonPinRequired, "1111": proto.ReasonPinWrong} {
		clear.Pin = pin
		if r := run(clear, time.Now().Add(time.Minute)); r.Reason != want || r.Message == "" {
			t.Errorf("PIN %q = %+v, want %s", pin, r, want)
		}
	}
	clear.Pin = "0420"
	if r := run(clear, time.Now().Add(time.Minute)); !r.OK {
		t.Errorf("the right PIN = %+v", r)
	}
	// a stuck action is cut at the call's deadline, and the loop serves the next one
	start := time.Now()
	slow := proto.AppAction{ID: "a3", Plugin: "@vclu/zakupy", Name: "slow", Actor: proto.Actor{User: "cloud:7"}}
	if r := run(slow, start.Add(300*time.Millisecond)); r.OK || r.Reason != proto.ReasonExpired {
		t.Errorf("stuck action = %+v", r)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("stuck action held %s", d)
	}
	a.ID, a.Params = "a4", map[string]any{"item": "chleb"}
	if r := run(a, time.Now().Add(time.Minute)); !r.OK {
		t.Errorf("after a stuck one = %+v", r)
	}
}
