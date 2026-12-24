package lua

import (
	"fmt"
	"strings"
	"testing"
)

// #481: a plugin places its own plugin:widget on its own plugin:dashboard, no module needed.
// Only its own types, nothing that reaches the house, access as on any dashboard.

const jobsDeclared = `{api = 2, dashboards = {dzis = {name = "Dziś"}}}`

// line 14 places the widget (the tests check that tile errors name it)
const jobsPlugin = `
local p = Plugin:new("zadania", {})
local jobs = { list = {} }
p:widget("lista", {
	options = { rows = { type = "number", default = 3 }, title = { type = "value" }, done = { type = "list" } },
	draw = function(s, o)
		s:size(100, 20 * o.rows)
		s:text{ x = 1, y = 1, text = Draw.bind("n", { format = "%d" }) }
		s:rect{ w = 10, h = 10, fill = "#fff", tap = { action = "done", label = "Zrobione" } }
	end,
	values = function(o) return { n = #jobs.list, title = o.title } end,
	actions = { done = function(o, v) table.remove(jobs.list, 1); return "zrobione" end },
})
p:dashboard("dzis"):icon("check2-square"):poll(2):section("Dziś", "check2-square")
	:input("nowe", "Co trzeba zrobić?", "plus-lg", function(text) jobs.list[#jobs.list + 1] = text end)
	:widget("lista", "lista", "Dziś", { rows = 6, title = function() return "na " .. #jobs.list end })
	:widget("@jan/zadania.lista", "pelna", "Pełna nazwa")
	:widget("zadania.lista", "krotka", "Krótka nazwa", nil, { remote = "readonly" })
	:build()
return p
`

func jobsEngine(t *testing.T) *LuaEngine {
	t.Helper()
	engine := sandboxEngine(t, "@jan/zadania", jobsDeclared)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	if _, e := runPlugin(t, engine, "@jan/zadania", jobsPlugin); e != "nil" {
		t.Fatalf("plugin: %s", e)
	}
	return engine
}

// The dashboard is served with the scene (an ordinary "scene" widget), its values follow the
// plugin's state on a poll and a tap runs the plugin's action; no module took part.
func TestContract_PluginOwnWidget_Served(t *testing.T) {
	engine := jobsEngine(t)
	const dash = "zadania_dzis"
	for _, id := range []string{"lista", "pelna", "krotka"} {
		w := sceneWidget(t, engine, dash, id)
		sc, _ := w["scene"].(map[string]any)
		if w["type"] != "scene" || w["error"] != nil || sc == nil {
			t.Fatalf("%s = %v", id, w)
		}
	}
	if sc := sceneWidget(t, engine, dash, "lista")["scene"].(map[string]any); sc["h"] != float64(120) {
		t.Errorf("the plugin's option: h = %v, want 120", sc["h"])
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("`+dash+`")`, &vals)
	if v := vals["lista"]; v["n"] != float64(0) || v["title"] != "na 0" {
		t.Errorf("values = %v", v)
	}
	for _, text := range []string{`"pranie"`, `"zakupy"`} {
		if r := widgetAction(t, engine, dash, "nowe", "submit", text, "{}"); r["success"] != true {
			t.Fatalf("submit: %v", r)
		}
	}
	dashJSON(t, engine, `Dashboard.API.getValues("`+dash+`")`, &vals)
	if v := vals["lista"]; v["n"] != float64(2) || v["title"] != "na 2" {
		t.Errorf("values after two jobs = %v", v)
	}
	if r := widgetAction(t, engine, dash, "lista", "done", "nil", "{}"); r["success"] != true || r["message"] != "zrobione" {
		t.Errorf("the plugin's action: %v", r)
	}
	dashJSON(t, engine, `Dashboard.API.getValues("`+dash+`")`, &vals)
	if v := vals["pelna"]; v["n"] != float64(1) {
		t.Errorf("values after the tap = %v", v)
	}
	if r, _ := runPlugin(t, engine, "@jan/zadania", `return Plugin.getPlugin("@jan/zadania"):has("dashboard:widget")`); r != "true" {
		t.Errorf(`has("dashboard:widget") = %s`, r)
	}
}

// What is not the plugin's own, or reaches the house, is refused at the plugin's line with what
// is wrong; :scene points to the way to draw.
func TestContract_PluginOwnWidget_Refused(t *testing.T) {
	engine := jobsEngine(t)
	// another plugin's type, a module's of the plugin's short name, a type with a "user" action
	luaOut(t, engine, `PluginSandbox:create("@ola/inny", {api = 2})`)
	if _, e := runPlugin(t, engine, "@ola/inny", `Plugin:new("inny", {}):widget("obcy", { draw = function(s) s:size(1, 1) end })`); e != "nil" {
		t.Fatal(e)
	}
	if e := inModule(t, engine, "typ", `Draw.widget('zadania.modul', { draw = function(s) s:size(1, 1) end })`); e != "" {
		t.Fatal(e)
	}
	mustExec(t, engine, `PluginSandbox:cleanup("@jan/zadania"); PluginSandbox:create("@jan/zadania", `+jobsDeclared+`)`)
	setup := `local p = Plugin:new("zadania", {})
p:widget("w", { options = { lamp = { type = "object" }, v = { type = "value" } }, draw = function(s) s:size(1, 1) end })
p:widget("u", { draw = function(s) s:size(1, 1) end, actions = { light = "user" } })
local d = p:dashboard("dzis"):section("S")
`
	for _, c := range []struct{ what, code, want string }{
		{"another plugin's", `d:widget("inny.obcy", "a", "A")`, "places only the widgets the plugin defines"},
		{"another plugin's full", `d:widget("@ola/inny.obcy", "a", "A")`, "not another plugin's or a module's"},
		{"a module's", `d:widget("zadania.modul", "a", "A")`, `the plugin defines no widget "modul"`},
		{"a module's set", `d:widget("dom.kafel", "a", "A")`, "places only the widgets the plugin defines"},
		{"undefined", `d:widget("nic", "a", "A")`, `defines no widget "nic"`},
		{"object option", `d:widget("w", "a", "A", { lamp = Plugin })`, "option lamp: an object option reaches the house"},
		{"value object", `d:widget("w", "a", "A", { v = { getValue = function() return 1 end } })`, "option v: a constant or the plugin's function, not table"},
		{"opts.actions", `d:widget("w", "a", "A", nil, { actions = { x = function() end } })`, "opts.actions maps actions to a module's code"},
		{"user action", `d:widget("u", "a", "A")`, `action light is "user"`},
		{"scene", `d:scene("s", "S", function(s) s:size(1, 1) end)`, "plugin:widget(name, spec) and places it with :widget"},
	} {
		_, e := runPlugin(t, engine, "@jan/zadania", setup+c.code)
		if !strings.Contains(e, c.want) || !strings.Contains(e, ":5: ") {
			t.Errorf("%s: %q, want %q at line 5", c.what, e, c.want)
		}
		if strings.Contains(e, "Draw.lua") || strings.Contains(e, "Dashboard.lua") || strings.Contains(e, "PluginSandbox.lua") {
			t.Errorf("%s: the error names the core: %s", c.what, e)
		}
		mustExec(t, engine, `PluginSandbox:cleanup("@jan/zadania"); PluginSandbox:create("@jan/zadania", `+jobsDeclared+`)`)
	}
	// a module's dashboard places the same types as before: the rule is the plugin's dashboard's
	if e := inModule(t, engine, "m", `Dashboard.new('m'):section('S'):widget('inny.obcy', 'a', 'A'):widget('zadania.modul', 'b', 'B'):build()`); e != "" {
		t.Errorf("a module's dashboard: %s", e)
	}
}

// draw, values and an action that fail go to the plugin's log masked and are the tile's error
// (at the plugin's line); the rest of the dashboard stays.
func TestContract_PluginOwnWidget_Errors(t *testing.T) {
	logs := captureLog(t)
	engine := sandboxEngine(t, "@jan/zadania", jobsDeclared)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}; PluginSandbox:setSecrets("@jan/zadania", { token = "TAJNE-haslo-1" })`)
	if _, e := runPlugin(t, engine, "@jan/zadania", `local p = Plugin:new("zadania", {})
local function tok() return p:secret("token") end
p:widget("zly", { draw = function(s) error("draw " .. tok()) end })
p:widget("liczy", { draw = function(s) s:size(1, 1); s:rect{ w = 1, h = 1, fill = "#fff", tap = { action = "go", label = "Go" } } end,
	values = function() error("values " .. tok()) end, actions = { go = function() error("go " .. tok()) end } })
p:dashboard("dzis"):section("S"):status("ok", "OK", "x", function() return 1 end)
	:widget("zly", "zly", "Z")
	:widget("liczy", "liczy", "L")
	:build()`); e != "nil" {
		t.Fatal(e)
	}
	zly := fmt.Sprint(sceneWidget(t, engine, "zadania_dzis", "zly")["error"])
	if !strings.Contains(zly, "draw ***") || strings.Contains(zly, "TAJNE") {
		t.Errorf("draw error = %s", zly)
	}
	if w := sceneWidget(t, engine, "zadania_dzis", "liczy"); w["error"] != nil {
		t.Errorf("liczy = %v", w)
	}
	var vals map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("zadania_dzis")`, &vals)
	if _, ok := vals["liczy"]; ok || vals["ok"] == nil {
		t.Errorf("values = %v", vals)
	}
	r := widgetAction(t, engine, "zadania_dzis", "liczy", "go", "nil", "{}")
	if e := fmt.Sprint(r["error"]); !strings.Contains(e, "go ***") || strings.Contains(e, "TAJNE") {
		t.Errorf("action = %v", r)
	}
	l := logs.String()
	if strings.Contains(l, "TAJNE") {
		t.Errorf("a secret in the logs:\n%s", l)
	}
	for _, want := range []string{"[@jan/zadania] widget zly draw", "[@jan/zadania] widget liczy values", "[@jan/zadania] widget liczy action go"} {
		if !strings.Contains(l, want) {
			t.Errorf("the plugin's log has no %q:\n%s", want, l)
		}
	}
	// a placed option the type no longer has (a new version): the tile's error names the plugin's line
	mustExec(t, engine, `PluginSandbox:cleanup("@jan/zadania"); PluginSandbox:create("@jan/zadania", `+jobsDeclared+`)`)
	if _, e := runPlugin(t, engine, "@jan/zadania", `local p = Plugin:new("zadania", {})
p:widget("a", { draw = function(s) s:size(1, 1) end })
p:dashboard("dzis"):section("S"):widget("a", "a", "A", { bad = 1 }):build()`); !strings.Contains(e, `:3: `) || !strings.Contains(e, `has no option "bad"`) {
		t.Errorf("an unknown option: %s", e)
	}
}

// Disabled, the dashboard and its type are gone; started again (a reload, an update) both are
// built anew with the new version's drawing.
func TestContract_PluginOwnWidget_Lifecycle(t *testing.T) {
	engine := jobsEngine(t)
	mustExec(t, engine, `PluginSandbox:cleanup("@jan/zadania")`)
	mustLua(t, engine, `tostring(_dashboards["zadania_dzis"])`, "nil")
	if out := luaOut(t, engine, `Dashboard.API.getDefinition("zadania_dzis")`); !strings.Contains(out, "not found") {
		t.Errorf("after cleanup: %s", out)
	}
	// the type is gone too: a module's dashboard placing it gets the tile's error
	if e := inModule(t, engine, "m", `Dashboard.new('m'):section('S'):widget('zadania.lista', 'a', 'A'):build()`); e != "" {
		t.Fatal(e)
	}
	if w := sceneWidget(t, engine, "m", "a"); !strings.Contains(fmt.Sprint(w["error"]), "is not available") {
		t.Errorf("the type after cleanup: %v", w)
	}
	mustExec(t, engine, `PluginSandbox:create("@jan/zadania", `+jobsDeclared+`)`)
	if _, e := runPlugin(t, engine, "@jan/zadania", strings.Replace(jobsPlugin, "20 * o.rows", "30 * o.rows", 1)); e != "nil" {
		t.Fatal(e)
	}
	if sc, _ := sceneWidget(t, engine, "zadania_dzis", "lista")["scene"].(map[string]any); sc == nil || sc["h"] != float64(180) {
		t.Errorf("the new version: %v", sc)
	}
	mustLua(t, engine, `#_dashboardOrder`, "2")
}

// A remote viewer: refused while the user has not granted remote, then as on a module's
// dashboard: a readonly widget acts on nothing, confirm asks first.
func TestContract_PluginOwnWidget_RemoteAccess(t *testing.T) {
	engine := sandboxEngine(t, "@jan/zadania", jobsDeclared)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	if _, e := runPlugin(t, engine, "@jan/zadania", `local p = Plugin:new("zadania", {})
p.n = 0
p:widget("t", { draw = function(s) s:size(1, 1); s:rect{ w = 1, h = 1, fill = "#fff", tap = { action = "go", label = "Go" } } end,
	actions = { go = function() p.n = p.n + 1 end } })
p:dashboard("dzis"):section("S")
	:widget("t", "free", "F")
	:widget("t", "ro", "R", nil, { remote = "readonly" })
	:widget("t", "ask", "A", nil, { remote = { confirm = true } })
	:build()`); e != "nil" {
		t.Fatal(e)
	}
	member := `{ role = 'member' }`
	if r := widgetAction(t, engine, "zadania_dzis", "free", "go", "nil", member); r["error"] != "Dashboard not found" {
		t.Errorf("not granted: %v", r)
	}
	if e := module(t, engine, `Plugin.getPlugin("@jan/zadania"):dashboard("dzis"):remote():roles("domownicy")`); e != "" {
		t.Fatal(e)
	}
	for _, c := range []struct{ widget, ctx, want string }{
		{"free", member, ""},
		{"ro", member, "readonly"},
		{"ask", member, "confirmation required"},
		{"ask", `{ role = 'member', confirmed = true }`, ""},
		{"ro", "{}", ""},
	} {
		r := widgetAction(t, engine, "zadania_dzis", c.widget, "go", "nil", c.ctx)
		if c.want == "" && r["success"] != true || c.want != "" && r["error"] != c.want {
			t.Errorf("%s %s: %v, want %q", c.widget, c.ctx, r, c.want)
		}
	}
	if n := mustExec(t, engine, `return Plugin._lookup("@jan/zadania").n`); n != "3" {
		t.Errorf("the action ran %s times, want 3", n)
	}
	// readonly through the cloud, the PIN of the user's grant at home
	if e := module(t, engine, `Plugin.getPlugin("@jan/zadania"):dashboard("dzis"):auth("pin"):pin("1234")`); e != "" {
		t.Fatal(e)
	}
	if out := luaOut(t, engine, `Dashboard.API.getAuth("zadania_dzis")`); !strings.Contains(out, `"auth":"pin"`) {
		t.Errorf("auth: %s", out)
	}
}

// A module's type of the same full name never stands in for the plugin's own on its dashboard,
// and the plugin's own type counts once its plugin defines it.
func TestContract_PluginOwnWidget_ModuleTypeOfTheSameName(t *testing.T) {
	engine := sandboxEngine(t, "kafle", jobsDeclared)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	if e := inModule(t, engine, "typ", `Draw.widget('kafle.w', { draw = function(s) s:size(7, 7) end })`); e != "" {
		t.Fatal(e)
	}
	if _, e := runPlugin(t, engine, "kafle", `local p = Plugin:new("kafle", {})
p:widget("w", { draw = function(s) s:size(3, 3) end })
p:dashboard("dzis"):section("S"):widget("w", "a", "A"):widget("kafle.w", "b", "B"):build()`); e != "nil" {
		t.Fatal(e)
	}
	for _, id := range []string{"a", "b"} {
		if sc, _ := sceneWidget(t, engine, "kafle_dzis", id)["scene"].(map[string]any); sc == nil || sc["w"] != float64(3) {
			t.Errorf("%s: %v, want the plugin's drawing", id, sc)
		}
	}
}

// The plugin keeps its options and opts tables: what it puts in them after placing changes nothing.
func TestContract_PluginOwnWidget_TablesChangedLater(t *testing.T) {
	engine := sandboxEngine(t, "@jan/zadania", jobsDeclared)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	if _, e := runPlugin(t, engine, "@jan/zadania", `local p = Plugin:new("zadania", {})
p:widget("t", { options = { v = { type = "value" }, lamp = { type = "object" } },
	draw = function(s) s:size(1, 1); s:rect{ w = 1, h = 1, fill = "#fff", tap = { action = "go", label = "Go" } } end,
	values = function(o) return { v = o.v, lamp = o.lamp ~= nil } end, actions = { go = function() return "own" end } })
local options, opts = { v = 1 }, { remote = "readonly" }
p:dashboard("dzis"):section("S"):widget("t", "a", "A", options, opts):build()
options.v = { getValue = function() return 2 end }
options.lamp = p
opts.actions = { go = function() return "mapped" end }
opts.remote = nil`); e != "nil" {
		t.Fatal(e)
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("zadania_dzis")`, &vals)
	if v := vals["a"]; v["v"] != float64(1) || v["lamp"] != false {
		t.Errorf("values = %v", v)
	}
	if r := widgetAction(t, engine, "zadania_dzis", "a", "go", "nil", "{}"); r["message"] != "own" {
		t.Errorf("action = %v", r)
	}
	if e := module(t, engine, `Plugin.getPlugin("@jan/zadania"):dashboard("dzis"):remote()`); e != "" {
		t.Fatal(e)
	}
	if r := widgetAction(t, engine, "zadania_dzis", "a", "go", "nil", `{ role = 'member' }`); r["error"] != "readonly" {
		t.Errorf("remote = %v", r)
	}
}

// A list option is copied once, bounded: a change after placing is not seen, a huge one is refused.
func TestContract_PluginOwnWidget_ListOptionBounded(t *testing.T) {
	engine := sandboxEngine(t, "@jan/zadania", jobsDeclared)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	_, e := runPlugin(t, engine, "@jan/zadania", `local p = Plugin:new("zadania", {})
p:widget("t", { options = { done = { type = "list" } }, draw = function(s) s:size(1, 1) end,
	values = function(o) return { n = #o.done } end })
local done = { 1 }
p:dashboard("dzis"):section("S"):widget("t", "a", "A", { done = done })
	:widget("t", "b", "B", { done = (function() local t = {} for i = 1, 3000 do t[i] = i end return t end)() })
	:build()`)
	if !strings.Contains(e, "option done: plain data up to 2000 values") || !strings.Contains(e, "@jan/zadania:") {
		t.Fatalf("a huge list: %s", e)
	}
	mustExec(t, engine, `PluginSandbox:cleanup("@jan/zadania"); PluginSandbox:create("@jan/zadania", `+jobsDeclared+`)`)
	if _, e := runPlugin(t, engine, "@jan/zadania", `local p = Plugin:new("zadania", {})
p:widget("t", { options = { done = { type = "list" } }, draw = function(s) s:size(1, 1) end,
	values = function(o) return { n = #o.done } end })
local done = { 1 }
p:dashboard("dzis"):section("S"):widget("t", "a", "A", { done = done }):build()
for i = 2, 5000 do done[i] = i end`); e != "nil" {
		t.Fatal(e)
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("zadania_dzis")`, &vals)
	if vals["a"]["n"] != float64(1) {
		t.Errorf("values = %v, want the list as placed", vals["a"])
	}
}
