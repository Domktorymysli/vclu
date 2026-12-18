package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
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
	list := cloudAppActions(engine, nil)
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
	if l[0].PluginName != nil {
		t.Errorf("a plugin name without a loader: %v", l[0].PluginName)
	}
	// the apps show the plugin's name from its manifest, never its id
	named := cloudAppActions(engine, func(id string) any {
		if id == "@vclu/zakupy" {
			return "Zakupy"
		}
		return nil
	})()
	if len(named) != 3 || named[0].PluginName != "Zakupy" {
		t.Errorf("plugin name = %+v", named)
	}
	if b, _ := json.Marshal(named[0]); !strings.Contains(string(b), `"plugin_name":"Zakupy"`) {
		t.Errorf("encoded = %s", b)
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

// A calendar with :remote() reaches the cloud as list (everyone) and, when editable, add (its
// roles, confirmed); one without it, or a wrong call, gets nothing.
func TestCloudCalendarActions(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	// a day a month ahead, said as voice says it: "środa 10.03"
	at := time.Now().AddDate(0, 1, 0)
	day, next := at.Format(time.DateOnly), at.AddDate(0, 0, 1).Format(time.DateOnly)
	weekdays := []string{"niedziela", "poniedziałek", "wtorek", "środa", "czwartek", "piątek", "sobota"}
	said := func(t time.Time) string { return fmt.Sprintf("%s %d.%02d", weekdays[t.Weekday()], t.Day(), t.Month()) }
	if _, err := engine.Execute(fmt.Sprintf(`
		rodzina = Calendar.new('rodzina'):editable():roles('rodzice'):remote():name('Rodzina'):clock({ wait = false }):build()
		Calendar.new('szkola'):remote():clock({ wait = false })
			:event('wf', { title = 'WF', date = '%[1]s', time = '08:00', duration = '45m' })
			:event('nocka', { title = 'Nocka', date = '%[1]s', time = '00:00' })
			:event('impreza', { title = 'Impreza', date = '%[1]s', time = '22:00', duration = '4h' })
			:build()
		Calendar.new('dom'):editable():clock({ wait = false }):build()
	`, day)); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Execute(`Calendar.new('Duzy'):remote()`); err == nil || !strings.Contains(err.Error(), "small letters") {
		t.Errorf("remote() on an id with a capital = %v", err)
	}
	l := cloudAppActions(engine, nil)()
	if len(l) != 3 || l[0].Plugin != "calendar/rodzina" || l[0].Name != "list" || l[0].Params["date"].Type != "date" ||
		l[1].Name != "add" || !l[1].Confirm || len(l[1].Roles) != 1 || l[1].Roles[0] != "rodzice" ||
		l[1].Params["time"].Type != "time" || !l[1].Params["title"].Required || l[1].Params["time"].Required ||
		l[2].Plugin != "calendar/szkola" || l[2].Name != "list" {
		t.Fatalf("list = %+v", l)
	}
	// voice asks for the time of an event, nothing else
	if !l[1].Params["time"].Ask || l[1].Params["duration"].Ask || l[1].Params["title"].Ask || l[0].Params["date"].Ask {
		t.Errorf("ask = %+v, %+v", l[0].Params, l[1].Params)
	}

	run := cloudAppAction(engine, nil)
	call := func(plugin, name string, params map[string]any, confirmed bool, actor proto.Actor) proto.AppActionResult {
		t.Helper()
		return run(proto.AppAction{ID: "c-" + name, Plugin: plugin, Name: name, Params: params, Confirmed: confirmed, Actor: actor},
			time.Now().Add(time.Minute))
	}
	text := func(r proto.AppActionResult) string {
		m, _ := r.Result.(map[string]any)
		s, _ := m["text"].(string)
		return s
	}
	parent := proto.Actor{User: "cloud:7", Role: "member", Roles: []string{"rodzice"}}
	child := proto.Actor{User: "cloud:8", Role: "member", Roles: []string{"dzieci"}}
	owner := proto.Actor{User: "cloud:1", Role: "owner"}
	meeting := map[string]any{"title": "Spotkanie z Kowalskim", "date": day, "time": "15:00"}

	if r := call("calendar/rodzina", "add", meeting, false, parent); r.Reason != proto.ReasonConfirm {
		t.Errorf("add unconfirmed = %+v", r)
	}
	if r := call("calendar/rodzina", "add", meeting, true, child); r.Reason != proto.ReasonForbidden {
		t.Errorf("add without the role = %+v", r)
	}
	r := call("calendar/rodzina", "add", meeting, true, parent)
	if !r.OK || text(r) != "Dodane do kalendarza „Rodzina”: Spotkanie z Kowalskim, "+said(at)+" o 15:00." {
		t.Fatalf("add = %+v", r)
	}
	if by, _ := engine.Execute(`return rodzina:_who('u1').by .. ' ' .. tostring(rodzina:_who('u1').page)`); by != "cloud:7 true" {
		t.Errorf("added by %q", by)
	}
	if r := call("calendar/rodzina", "add", map[string]any{"title": "Urlop", "date": day}, true, owner); !r.OK {
		t.Errorf("an all-day one by the owner = %+v", r)
	}
	admin := proto.Actor{User: "cloud:2", Role: "admin"}
	if r := call("calendar/rodzina", "add", map[string]any{"title": "Przegląd", "date": day, "time": "07:00", "duration": 30.0}, true, admin); !r.OK {
		t.Errorf("an admin without the role = %+v", r)
	}
	r = call("calendar/rodzina", "list", map[string]any{"date": day}, false, child)
	if !r.OK || text(r) != "Kalendarz „Rodzina”, "+said(at)+": cały dzień: Urlop, 07:00–07:30 Przegląd, 15:00–16:00 Spotkanie z Kowalskim." {
		t.Errorf("list = %+v", r)
	}
	// at midnight, and one going on past it
	r = call("calendar/szkola", "list", map[string]any{"date": day}, false, child)
	if !r.OK || text(r) != "Kalendarz „szkola”, "+said(at)+": 00:00 Nocka, 08:00–08:45 WF, 22:00 Impreza." {
		t.Errorf("a day with midnight = %+v", r)
	}
	if r := call("calendar/szkola", "list", map[string]any{"date": next}, false, child); text(r) != "Kalendarz „szkola”, "+said(at.AddDate(0, 0, 1))+": do 02:00 Impreza." {
		t.Errorf("the next day = %+v", r)
	}
	// the change is the person's, through the cloud
	if _, err := engine.Execute(`edits = {} rodzina:on('edit', function(x) edits[#edits + 1] = x.origin .. ' ' .. tostring(x.actor) end)`); err != nil {
		t.Fatal(err)
	}
	if r := call("calendar/rodzina", "add", map[string]any{"title": "Basen", "date": next}, true, parent); !r.OK {
		t.Errorf("add = %+v", r)
	}
	if got, _ := engine.Execute(`return edits[#edits] or 'none'`); got != "remote cloud:7" {
		t.Errorf("edit by %q", got)
	}
	// a paused occurrence does not happen, so voice leaves it out
	if _, err := engine.Execute(fmt.Sprintf(`ferie = Calendar.new('ferie'):remote():clock({ wait = false })
		:event('lekcja', { title = 'Lekcja', date = '%[1]s', time = '09:00' })
		:event('kolo', { title = 'Kółko', date = '%[1]s', time = '12:00', tags = { 'zajecia' } })
		:build()
		ferie:pause('%[1]s..%[1]s', { tags = { 'zajecia' } })`, day)); err != nil {
		t.Fatal(err)
	}
	if r := call("calendar/ferie", "list", map[string]any{"date": day}, false, child); text(r) != "Kalendarz „ferie”, "+said(at)+": 09:00 Lekcja." {
		t.Errorf("a paused one = %+v", r)
	}
	if _, err := engine.Execute(`Calendar.new('ferie'):clock({ wait = false }):build()`); err != nil {
		t.Fatal(err)
	}
	if r := call("calendar/szkola", "list", nil, false, child); !r.OK || !strings.Contains(text(r), "dziś (") {
		t.Errorf("today = %+v", r)
	}

	for name, c := range map[string]struct {
		plugin, action string
		params         map[string]any
	}{
		"not remote":        {"calendar/dom", "list", nil},
		"no such calendar":  {"calendar/nie", "list", nil},
		"add, not editable": {"calendar/szkola", "add", meeting},
		"no such action":    {"calendar/rodzina", "remove", nil},
	} {
		if r := call(c.plugin, c.action, c.params, true, owner); r.Reason != proto.ReasonForbidden {
			t.Errorf("%s = %+v", name, r)
		}
	}
	for name, params := range map[string]map[string]any{
		"no such day":    {"title": "X", "date": "2027-02-30"},
		"in the past":    {"title": "X", "date": time.Now().AddDate(0, 0, -2).Format(time.DateOnly)},
		"in two years":   {"title": "X", "date": time.Now().AddDate(2, 0, 0).Format(time.DateOnly)},
		"no such hour":   {"title": "X", "date": day, "time": "25:00"},
		"a long title":   {"title": strings.Repeat("ą", 81), "date": day},
		"an empty title": {"title": " ", "date": day},
		"no date":        {"title": "X"},
		"unknown param":  {"title": "X", "date": day, "every": "mo"},
		"half a minute":  {"title": "X", "date": day, "time": "10:00", "duration": 0.5},
		"a number title": {"title": 5.0, "date": day},
	} {
		if r := call("calendar/rodzina", "add", params, true, owner); r.Reason != proto.ReasonInvalid {
			t.Errorf("%s = %+v", name, r)
		}
	}
	// built again without :remote(): gone from the list and from calls
	if _, err := engine.Execute(`Calendar.new('szkola'):clock({ wait = false }):build()`); err != nil {
		t.Fatal(err)
	}
	if l := cloudAppActions(engine, nil)(); len(l) != 2 || l[0].Plugin != "calendar/rodzina" {
		t.Errorf("after szkola lost :remote() = %+v", l)
	}
	if r := call("calendar/szkola", "list", nil, false, child); r.Reason != proto.ReasonForbidden {
		t.Errorf("szkola without :remote() = %+v", r)
	}
	if r := run(proto.AppAction{ID: "late", Plugin: "calendar/rodzina", Name: "list", Actor: child}, time.Now().Add(-time.Second)); r.Reason != proto.ReasonExpired {
		t.Errorf("past its deadline = %+v", r)
	}
}

// The app's LAN listener is one of vclu's own ports, which a plugin's HTTP and WebSocket do not reach here.
func TestOwnTCPPortsCloudListener(t *testing.T) {
	dir := t.TempDir()
	if got := ownTCPPorts(dir, 8080); !slices.Contains(got, config.DefaultLocalPort) {
		t.Errorf("no config: %v", got)
	}
	for conf, want := range map[string]int{`{"cloud":{"localPort":9500}}`: 9500, `{"cloud":{"localPort":-1}}`: 0} {
		if err := os.WriteFile(filepath.Join(dir, ".vclu.json"), []byte(conf), 0o600); err != nil {
			t.Fatal(err)
		}
		got := ownTCPPorts(dir, 8080)
		if want == 0 && slices.Contains(got, config.DefaultLocalPort) || want != 0 && !slices.Contains(got, want) {
			t.Errorf("%s: %v", conf, got)
		}
	}
}
