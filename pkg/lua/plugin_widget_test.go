package lua

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// plugin:widget (#228, stage 4): a plugin defines a scene widget, the user places it with
// section:widget. Options are checked at the user's line, the type is namespaced by its plugin,
// the plugin's code gets values and read-only objects, its time is its own, and its actions go
// through the dashboard's action path.

// a widget the tests place: a tap region "toggle" and a "user" action "lamp" the user maps
const tankPlugin = `
local p = Plugin:new("aquarium", {})
p.taps = 0
p:widget("tank", {
	options = {
		size = { type = "numbers", count = 2, required = true },
		water = { type = "color", default = "#2f8f86" },
		temp = { type = "value" },
		light = { type = "object" },
		fish = { type = "list" },
		name = { type = "string" },
		on = { type = "bool" },
		n = { type = "number" },
	},
	draw = function(s, o)
		s:size(o.size[1], o.size[2])
		s:rect{ w = o.size[1], h = o.size[2], fill = o.water }
		s:text{ x = 10, y = 10, text = Draw.bind("temp", { format = "%.1f °C" }) }
		s:rect{ w = 10, h = 10, fill = "#fff", tap = { action = "toggle", label = "Pompa" } }
		s:rect{ x = 20, w = 10, h = 10, fill = "#fff", tap = { action = "lamp", label = "Światło" } }
	end,
	values = function(o)
		return { temp = o.temp, taps = p.taps, light = o.light and o.light:getValue() or nil }
	end,
	actions = {
		toggle = function(o, v) p.taps = p.taps + 1; return "pompa " .. p.taps end,
		lamp = "user",
	},
	strings = { en = { ["Pompa"] = "Pump", ["Nieużywane"] = "Unused" } },
})
return p
`

func widgetEngine(t *testing.T) *LuaEngine {
	t.Helper()
	engine := sandboxEngine(t, "@jan/aquarium", `{api = 2}`)
	if _, e := runPlugin(t, engine, "@jan/aquarium", tankPlugin); e != "nil" {
		t.Fatalf("plugin: %s", e)
	}
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}
		LAMP = setmetatable({ v = 0 }, { __index = { getValue = function(self) return self.v end,
			switch = function(self) self.v = 1 - self.v end } })`)
	return engine
}

// inModule runs code as modules/<name>.lua (lines from 1) and returns its error, "" without one
func inModule(t *testing.T, engine *LuaEngine, name, code string) string {
	t.Helper()
	out, err := engine.Execute(`
		local f = assert(loadstring(` + "[==[" + code + "]==]" + `, "modules/` + name + `.lua"))
		local ok, e = pcall(f)
		return ok and "" or tostring(e)`)
	if err != nil {
		t.Fatalf("module: %v", err)
	}
	return out
}

func widgetAction(t *testing.T, engine *LuaEngine, dash, widget, action, value, ctx string) map[string]any {
	t.Helper()
	var res map[string]any
	dashJSON(t, engine, `Dashboard.API.executeAction("`+dash+`", "`+widget+`", "`+action+`", `+value+`, `+ctx+`)`, &res)
	return res
}

const tankPlaced = `local d = Dashboard.new('s'):remote(true)
d:section('S')
d:status('t', 'Temp', 'thermometer', function() return 21 end, '°C')
d:widget('aquarium.tank', 'a', 'Akwarium', { size = { 100, 50 }, temp = function() return 21.5 end, light = LAMP }, { actions = { lamp = function() LAMP:switch(); return 'lampa' end } })
d:widget('aquarium.tank', 'ro', 'RO', { size = { 100, 50 } }, { remote = 'readonly', actions = { lamp = function() LAMP:switch() end } })
d:widget('aquarium.tank', 'ask', 'Ask', { size = { 100, 50 } }, { remote = { confirm = true }, actions = { lamp = function() LAMP:switch() end } })
d:build()`

// The user places the plugin's widget: the definition carries its scene (an ordinary scene,
// with the plugin's translations of the strings it uses), the poll its values, a tap its action.
func TestPluginWidget_Placed(t *testing.T) {
	engine := widgetEngine(t)
	if e := inModule(t, engine, "akwa", tankPlaced); e != "" {
		t.Fatal(e)
	}
	w := sceneWidget(t, engine, "s", "a")
	sc, _ := w["scene"].(map[string]any)
	if w["type"] != "scene" || w["error"] != nil || sc == nil || sc["draw"] != float64(1) {
		t.Fatalf("widget = %v", w)
	}
	if got := i18nOf(sc); !reflect.DeepEqual(got, map[string]map[string]string{"en": {"Pompa": "Pump"}}) {
		t.Errorf("i18n = %v, want only the strings the scene uses", got)
	}
	if fill := sc["nodes"].([]any)[0].(map[string]any)["fill"]; fill != "#2f8f86" {
		t.Errorf("the default colour: %v", fill)
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("s")`, &vals)
	if v := vals["a"]; v["temp"] != 21.5 || v["taps"] != float64(0) || v["light"] != float64(0) {
		t.Errorf("values = %v", v)
	}
	if r := widgetAction(t, engine, "s", "a", "toggle", "nil", "{}"); r["success"] != true || r["message"] != "pompa 1" {
		t.Errorf("the plugin's action: %v", r)
	}
	if r := widgetAction(t, engine, "s", "a", "lamp", "nil", "{}"); r["success"] != true || r["message"] != "lampa" {
		t.Errorf("the user's action: %v", r)
	}
	dashJSON(t, engine, `Dashboard.API.getValues("s")`, &vals)
	if v := vals["a"]; v["taps"] != float64(1) || v["light"] != float64(1) {
		t.Errorf("values after the taps = %v", v)
	}
	if r := widgetAction(t, engine, "s", "a", "nope", "nil", "{}"); r["error"] != "Invalid action for scene" {
		t.Errorf("an action of no region: %v", r)
	}
	if r := widgetAction(t, engine, "s", "a", "toggle", "5", "{}"); r["error"] != "Value not allowed" {
		t.Errorf("a value the region does not send: %v", r)
	}
	// drawn once per definition, not per poll
	d1 := mustExec(t, engine, `return Dashboard.API.getDefinition("s")`)
	mustExec(t, engine, `Dashboard.API.getValues("s")`)
	if d2 := mustExec(t, engine, `return Dashboard.API.getDefinition("s")`); d1 != d2 {
		t.Errorf("the definition changed between polls")
	}
}

// Through the cloud a readonly widget acts on nothing, one with remote = {confirm = true} only
// confirmed, one with remote = false is not there; at home all act.
func TestPluginWidget_DashboardAccess(t *testing.T) {
	engine := widgetEngine(t)
	if e := inModule(t, engine, "akwa", tankPlaced+`
Dashboard.new('fam'):remote(true):section('S'):widget('aquarium.tank', 'a', 'A', { size = { 10, 10 } }, { remote = false, actions = { lamp = function() end } }):build()`); e != "" {
		t.Fatal(e)
	}
	member := `{ role = 'member' }`
	for _, c := range []struct{ dash, widget, action, ctx, want string }{
		{"s", "ro", "toggle", member, "readonly"},
		{"s", "ro", "lamp", member, "readonly"},
		{"s", "ask", "toggle", member, "confirmation required"},
		{"s", "ask", "toggle", `{ role = 'member', confirmed = true }`, ""},
		{"s", "ro", "toggle", "{}", ""},
		{"fam", "a", "toggle", member, "Widget not found"},
		{"fam", "a", "toggle", "{}", ""},
	} {
		r := widgetAction(t, engine, c.dash, c.widget, c.action, "nil", c.ctx)
		if c.want == "" && r["success"] != true || c.want != "" && r["error"] != c.want {
			t.Errorf("%s/%s %s %s: %v, want %q", c.dash, c.widget, c.action, c.ctx, r, c.want)
		}
	}
	if n := mustExec(t, engine, `return Plugin._lookup("@jan/aquarium").taps`); n != "3" {
		t.Errorf("the plugin's action ran %s times, want 3", n)
	}
	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("s", "member")`, &def)
	if a := def.widget("ask")["actions"]; fmt.Sprint(a) != "map[lamp:map[confirm:true] toggle:map[confirm:true]]" {
		t.Errorf("actions that ask = %v", a)
	}
	if def.widget("ro")["readonly"] != true {
		t.Errorf("readonly = %v", def.widget("ro"))
	}
}

// values(o, ctx) learns whether this viewer may act on the widget: read-only through the cloud
// with remote = 'readonly', never at home.
func TestPluginWidget_ValuesKnowReadOnly(t *testing.T) {
	engine := sandboxEngine(t, "@jan/ro", `{api = 2}`)
	if _, e := runPlugin(t, engine, "@jan/ro", `
local p = Plugin:new("ro", {})
p:widget("tile", {
	draw = function(s) s:size(10, 10) end,
	values = function(o, ctx) return { ro = ctx.readonly } end,
})
return p`); e != "nil" {
		t.Fatalf("plugin: %s", e)
	}
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	if e := inModule(t, engine, "ro", `Dashboard.new('d'):remote(true):section('S')
		:widget('ro.tile', 'open', 'A')
		:widget('ro.tile', 'ro', 'B', {}, { remote = 'readonly' })
		:build()`); e != "" {
		t.Fatal(e)
	}
	for _, c := range []struct {
		dash, role, widget string
		want               bool
	}{
		{"d", "", "open", false},
		{"d", "", "ro", false},
		{"d", "member", "open", false},
		{"d", "member", "ro", true},
	} {
		var vals map[string]map[string]any
		role := ""
		if c.role != "" {
			role = `, "` + c.role + `"`
		}
		dashJSON(t, engine, `Dashboard.API.getValues("`+c.dash+`"`+role+`)`, &vals)
		if got := vals[c.widget]["ro"]; got != c.want {
			t.Errorf("%s/%s as %q: readonly %v, want %v", c.dash, c.widget, c.role, got, c.want)
		}
	}
}

// The options are checked against the type at the user's line, naming what is valid; a type
// whose plugin is not running is the tile's error, not the module's.
func TestPluginWidget_OptionsAtTheUsersLine(t *testing.T) {
	engine := widgetEngine(t)
	mustExec(t, engine, `HANDLE = setmetatable({}, { __index = {} })`)
	for _, c := range []struct{ code, want string }{
		{`{ size = { 1, 2 }, color = '#fff' }`, `has no option "color" (fish, light, n, name, on, size, temp, water)`},
		{`{}`, `option size is required (numbers)`},
		{`{ size = { 1, 2, 3 } }`, `option size: 2 numbers, got 3`},
		{`{ size = { 1, 'a' } }`, `option size: a list of numbers; item 2 is string`},
		{`{ size = { w = 1 } }`, `option size: a list of numbers { 1, 2 }, not a table with names`},
		{`{ size = { 1, 2 }, water = 'blue' }`, `option water: "blue" is no colour`},
		{`{ size = { 1, 2 }, water = 5 }`, `option water: a colour ("#rrggbb", "#rgb", "#rrggbbaa" or a token such as "$accent"), got number`},
		{`{ size = { 1, 2 }, water = '$acccent' }`, `option water: unknown theme token "acccent" (valid: accent, bg, border,`},
		{`{ size = { 1, 2 }, water = '$accent/5' }`, `option water: "$accent/5" is no colour`},
		{`{ size = { 1, 2 }, on = 1 }`, `option on: true or false, got number`},
		{`{ size = { 1, 2 }, n = 0/0 }`, `option n: a number, got number`},
		{`{ size = { 1, 2 }, name = 5 }`, `option name: a text, got number`},
		{`{ size = { 1, 2 }, fish = { { color = print } } }`, `option fish: a list of plain data`},
		{`{ size = { 1, 2 }, temp = {} }`, `option temp: a function returning the value, an object with getValue, or a constant`},
		{`{ size = { 1, 2 }, light = { v = 1 } }`, `option light: a home object, as _:get("CLU212345678.DOU0001") gives it`},
	} {
		e := inModule(t, engine, "akwa", "local d = Dashboard.new('o'):section('S')\nd:widget('aquarium.tank', 'a', 'A', "+c.code+", { actions = { lamp = print } })")
		if !strings.HasPrefix(e, "modules/akwa.lua:2: ") || !strings.Contains(e, `widget "a": `) || !strings.Contains(e, c.want) {
			t.Errorf("%s: %q, want %q at line 2", c.code, e, c.want)
		}
	}
	for _, c := range []struct{ opts, want string }{
		{`{ values = print }`, `unknown option "values" (actions, icon, remote, size, span, visible)`},
		{`{}`, `action lamp is yours to map: opts.actions = { lamp = function(value) ... end }`},
		{`{ actions = { lamp = print, fly = print } }`, `has no action "fly" (lamp, toggle)`},
		{`{ actions = { lamp = 'x' } }`, `opts.actions must be a table { name = function(value) }`},
	} {
		e := inModule(t, engine, "akwa", "local d = Dashboard.new('o'):section('S')\n\nd:widget('aquarium.tank', 'a', 'A', { size = { 1, 2 } }, "+c.opts+")")
		if !strings.HasPrefix(e, "modules/akwa.lua:3: ") || !strings.Contains(e, c.want) {
			t.Errorf("%s: %q, want %q at line 3", c.opts, e, c.want)
		}
	}
	for _, c := range []struct{ wtype, want string }{
		{`'button'`, `the type is "<plugin>.<name>"`},
		{`'scene'`, `the type is "<plugin>.<name>"`},
		{`5`, `the type is "<plugin>.<name>"`},
	} {
		e := inModule(t, engine, "akwa", "Dashboard.new('o'):section('S'):widget("+c.wtype+", 'a', 'A', {})")
		if !strings.HasPrefix(e, "modules/akwa.lua:1: ") || !strings.Contains(e, c.want) {
			t.Errorf("%s: %q", c.wtype, e)
		}
	}

	// a type nobody defines now: the module loads, the tile says why, the rest of the dashboard works
	logs := captureLog(t)
	if e := inModule(t, engine, "inne", "local d = Dashboard.new('x'):section('S')\nd:status('t', 'T', 'x', function() return 1 end)\nd:widget('fish.pond', 'p', 'Staw', { depth = 3 })\nd:build()"); e != "" {
		t.Fatalf("an unknown type failed the module: %s", e)
	}
	w := sceneWidget(t, engine, "x", "p")
	if w["error"] != `modules/inne.lua:3: widget type "fish.pond" is not available: its plugin is not running or does not define it` || w["scene"] != nil {
		t.Errorf("tile = %v", w)
	}
	mustExec(t, engine, `Dashboard.API.getDefinition("x")`)
	if n := strings.Count(logs.String(), `widget type "fish.pond" is not available`); n != 1 {
		t.Errorf("logged %d times:\n%s", n, logs.String())
	}
}

// A plugin names only its own types: "<shortId>.<name>" under its id, never a core type or another
// plugin's; two plugins with the same short id need the full name; a module's own type goes first.
func TestPluginWidget_Names(t *testing.T) {
	engine := widgetEngine(t)
	for _, name := range []string{`"Tank"`, `"a.b"`, `"@jan/aquarium.x"`, `"x-y"`, `""`, `5`, `string.rep("a", 65)`} {
		_, e := runPlugin(t, engine, "@jan/aquarium", `Plugin.getPlugin("@jan/aquarium"):widget(`+name+`, { draw = function() end })`)
		if !strings.Contains(e, "lower-case letter, then letters, digits and _") {
			t.Errorf("name %s: %s", name, e)
		}
	}
	for _, c := range []struct{ spec, want string }{
		{`{}`, `draw is a function(s, o)`},
		{`{ draw = print, view = print }`, `unknown key "view"`},
		{`{ draw = print, options = { a = { type = "date" } } }`, `type is one of bool, color`},
		{`{ draw = print, options = { a = { type = "number", default = "x" } } }`, `option a: default: a number`},
		{`{ draw = print, options = { a = { type = "object", default = 1 } } }`, `an object option has no default`},
		{`{ draw = print, options = { a = { type = "color", default = "$acent" } } }`, `option a: default: unknown theme token "acent"`},
		{`{ draw = print, options = { a = { type = "string", count = 2 } } }`, `count is a whole number of a "numbers" option`},
		{`{ draw = print, actions = { go = 1 } }`, `action go is a function(o, value), or "user"`},
		{`{ draw = print, strings = { english = {} } }`, `a language by its two letters`},
	} {
		_, e := runPlugin(t, engine, "@jan/aquarium", `Plugin.getPlugin("@jan/aquarium"):widget("x", `+c.spec+`)`)
		if !strings.Contains(e, c.want) {
			t.Errorf("%s: %s, want %q", c.spec, e, c.want)
		}
	}
	// a core type's name is only a name under the plugin
	if r, e := runPlugin(t, engine, "@jan/aquarium", `return Plugin.getPlugin("@jan/aquarium"):widget("scene", { draw = function(s) s:size(1, 1) end })`); e != "nil" || r != "@jan/aquarium.scene" {
		t.Errorf("scene under the plugin: %s %s", r, e)
	}

	// another plugin with the same short id: the short name is ambiguous, the full ones are each its own
	mustExec(t, engine, `PluginSandbox:create("@ola/aquarium", {api = 2})`)
	if r, e := runPlugin(t, engine, "@ola/aquarium", `local p = Plugin:new("aquarium", {})
		return p:widget("tank", { draw = function(s) s:size(7, 7) end })`); e != "nil" || r != "@ola/aquarium.tank" {
		t.Fatalf("the other plugin's: %s %s", r, e)
	}
	e := inModule(t, engine, "akwa", "Dashboard.new('n'):section('S'):widget('aquarium.tank', 'a', 'A', { size = { 1, 1 } }, { actions = { lamp = print } })")
	if !strings.HasPrefix(e, "modules/akwa.lua:1: ") || !strings.Contains(e, `defined by more than one plugin (@jan/aquarium.tank, @ola/aquarium.tank): write the full name`) {
		t.Errorf("ambiguous: %s", e)
	}
	if e := inModule(t, engine, "akwa", `Dashboard.new('n'):section('S')
		:widget('@ola/aquarium.tank', 'o', 'O', {})
		:widget('@jan/aquarium.tank', 'j', 'J', { size = { 3, 3 } }, { actions = { lamp = print } })
	:build()`); e != "" {
		t.Fatal(e)
	}
	if sc := sceneWidget(t, engine, "n", "o")["scene"].(map[string]any); sc["w"] != float64(7) {
		t.Errorf("@ola's: %v", sc)
	}
	if sc := sceneWidget(t, engine, "n", "j")["scene"].(map[string]any); sc["w"] != float64(3) {
		t.Errorf("@jan's: %v", sc)
	}

	// a module's type of that name is the user's and goes first
	if e := inModule(t, engine, "moje", `Draw.widget('aquarium.tank', { draw = function(s) s:size(9, 9) end })
		Dashboard.new('m'):section('S'):widget('aquarium.tank', 'a', 'A'):build()`); e != "" {
		t.Fatal(e)
	}
	if sc := sceneWidget(t, engine, "m", "a")["scene"].(map[string]any); sc["w"] != float64(9) {
		t.Errorf("the module's: %v", sc)
	}
	if e := inModule(t, engine, "moje", `Draw.widget('@x/y.z', { draw = print })`); !strings.Contains(e, `the name is "<set>.<name>"`) {
		t.Errorf("a module's name like a plugin's: %s", e)
	}
	// a plugin has no Draw.widget and no way to the types
	if r, _ := runPlugin(t, engine, "@jan/aquarium", `return tostring(Draw.widget) .. tostring(Draw._registerPlugin) .. tostring(Draw._builtOf)`); r != "nilnilnil" {
		t.Errorf("a plugin reaches Draw's internals: %s", r)
	}
	// a plugin's own dashboard does not place widgets
	mustExec(t, engine, `PluginSandbox:create("@jan/zakupy", {api = 2, dashboards = {lista = {name = "L"}}})`)
	_, e = runPlugin(t, engine, "@jan/zakupy", `Plugin:new("zakupy", {}):dashboard("lista"):section("S"):widget("aquarium.tank", "a", "A", {})`)
	if !strings.Contains(e, "dashboard:widget is not available in a plugin's dashboard") {
		t.Errorf("a plugin's dashboard: %s", e)
	}
}

// What the plugin's code gets: a value option's value, an object option read-only (so a CLU
// object it may not drive), copies of the user's tables; draw reaches neither the dashboard nor
// the builder's insides. An action the user maps runs as the module's code.
func TestPluginWidget_SandboxBoundary(t *testing.T) {
	engine := cluEngine(t)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}; FISH = { { color = '#fff' } }; SEEN = {}`)
	if _, e := runPlugin(t, engine, "@t/a", `
		local p = Plugin:new("a", {})
		p:widget("probe", {
			options = { dou = { type = "object" }, t = { type = "value" }, fish = { type = "list" } },
			draw = function(s, o)
				s:size(10, 10)
				s:rect{ w = 1, h = 1, fill = "#fff", tap = { action = "drive", label = "Jedź" } }
				s:rect{ w = 1, h = 1, fill = "#fff", tap = { action = "read", label = "Czytaj" } }
				s:rect{ w = 1, h = 1, fill = "#fff", tap = { action = "user", label = "Mój" } }
				p.seen = table.concat({ type(_dashboards), type(Dashboard), type(getmetatable), type(rawget),
					tostring(pcall(function() s.x = 1 end)), type(s._st), type(o.t), o.dou:getInfo().id }, ",")
				o.fish[1].color = "#000"
				o.fish[2] = {}
				p.kept = s
			end,
			values = function(o) return { t = o.t, w = tostring(pcall(function() o.dou.x = 1 end)) } end,
			actions = {
				drive = function(o) o.dou:execute(1) end,
				read = function(o) return tostring(o.dou:get(2)) end,
				user = "user",
			},
		})`); e != "nil" {
		t.Fatal(e)
	}
	if e := inModule(t, engine, "probe", `Dashboard.new('p'):section('S')
		:widget('a.probe', 'w', 'W', { dou = _registry["CLU2.DOU1"], t = function() return 4 end, fish = FISH },
			{ actions = { user = function() _registry["CLU2.DOU1"]:execute(7) end } })
	:build()`); e != "" {
		t.Fatal(e)
	}
	if w := sceneWidget(t, engine, "p", "w"); w["error"] != nil {
		t.Fatalf("tile: %v", w)
	}
	if got := mustExec(t, engine, `return Plugin._lookup("@t/a").seen`); got != "nil,nil,nil,nil,false,nil,number,DOU1" {
		t.Errorf("what draw reaches: %s", got)
	}
	if got := mustExec(t, engine, `return FISH[1].color .. #FISH`); got != "#fff1" {
		t.Errorf("the user's table changed by the plugin: %s", got)
	}
	// the builder kept past draw changes nothing in the checked scene
	before := mustExec(t, engine, `return Dashboard.API.getDefinition("p")`)
	if _, e := runPlugin(t, engine, "@t/a", `local s = Plugin.getPlugin("@t/a").kept
		s:rect{ w = 1, h = 1, fill = "#f00" }`); !strings.Contains(e, "the scene is built") {
		t.Errorf("a kept builder: %s", e)
	}
	if _, e := runPlugin(t, engine, "@t/a", `Plugin.getPlugin("@t/a").kept:size(5000, 1)`); !strings.Contains(e, "the scene is built") {
		t.Errorf("a kept builder's size: %s", e)
	}
	if after := mustExec(t, engine, `return Dashboard.API.getDefinition("p")`); after != before {
		t.Errorf("the scene changed after it was checked")
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("p")`, &vals)
	if v := vals["w"]; v["t"] != float64(4) || v["w"] != "false" {
		t.Errorf("values = %v", v)
	}
	for _, a := range []string{"drive", "read"} {
		if r := widgetAction(t, engine, "p", "w", a, "nil", "{}"); r["success"] == true {
			t.Errorf("%s: the plugin acted on a CLU object: %v", a, r)
		}
	}
	if r := widgetAction(t, engine, "p", "w", "user", "nil", "{}"); r["success"] != true {
		t.Errorf("the user's mapping: %v", r)
	}
	if calls := mustExec(t, engine, `return table.concat(__calls, ";")`); calls != "DOU1:execute(7)" {
		t.Errorf("CLU calls = %q, want only the user's", calls)
	}

	// another plugin's object is not given to this one
	mustExec(t, engine, `PluginSandbox:create("@t/b", {api = 2})`)
	if _, e := runPlugin(t, engine, "@t/b", `local b = Plugin:new("b", {}); function b:thing() return { get = function() return 1 end } end`); e != "nil" {
		t.Fatal(e)
	}
	e := inModule(t, engine, "probe", `Dashboard.new('q'):section('S'):widget('a.probe', 'w', 'W', { dou = Plugin.getPlugin("@t/b"):thing() }, { actions = { user = print } })`)
	if !strings.HasPrefix(e, "modules/probe.lua:1: ") || !strings.Contains(e, "an object of @t/b cannot be given to @t/a") {
		t.Errorf("another plugin's object: %s", e)
	}
}

// draw and values run on the plugin's time: one over it is its tile's error and no values, the
// rest of the dashboard is read; an error names the plugin's line, masked, logged once.
func TestPluginWidget_BudgetAndErrors(t *testing.T) {
	logs := captureLog(t)
	engine := budgetEngine(t, "@t/slow")
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}; PluginSandbox:setSecrets("@t/slow", { token = "TAJNE-haslo-1" })`)
	if _, e := runPlugin(t, engine, "@t/slow", `
		local p = Plugin:new("slow", {})
		p:widget("spin", { draw = function(s) while true do end end })
		p:widget("lazy", {
			draw = function(s) s:size(1, 1) end,
			values = function() while true do end end,
		})
		p:widget("broken", {
			draw = function(s)
				s:size(1, 1)
				error("no " .. plugin_secret_probe())
			end,
		})
		function plugin_secret_probe() return p:secret("token") end`); e != "nil" {
		t.Fatal(e)
	}
	// one callback each: an overrun stops the plugin for the rest of its callback
	if e := inModule(t, engine, "wolne", `Dashboard.new('b'):section('S')
		:status('t', 'T', 'x', function() return 1 end)
		:widget('slow.spin', 'spin', 'S')
	:build()`); e != "" {
		t.Fatal(e)
	}
	if e := inModule(t, engine, "wolne2", `Dashboard.new('b2'):section('S'):status('t', 'T', 'x', function() return 1 end):widget('slow.lazy', 'lazy', 'L'):widget('slow.broken', 'broken', 'B'):build()`); e != "" {
		t.Fatal(e)
	}
	if w := sceneWidget(t, engine, "b", "spin"); !strings.Contains(fmt.Sprint(w["error"]), "callback over") {
		t.Errorf("spin = %v", w)
	}
	broken := fmt.Sprint(sceneWidget(t, engine, "b2", "broken")["error"])
	if !strings.Contains(broken, ":10: no ***") || strings.Contains(broken, "TAJNE") {
		t.Errorf("broken = %s", broken)
	}
	var vals map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("b2")`, &vals)
	if _, ok := vals["lazy"]; ok || vals["t"] == nil {
		t.Errorf("values = %v", vals)
	}
	if strings.Contains(logs.String(), "TAJNE") || strings.Count(logs.String(), "widget broken draw") != 1 {
		t.Errorf("logs:\n%s", logs.String())
	}
}

// Stopping the plugin (turned off, suspended, uninstalled) leaves a tile that says so, no values
// and no actions; started again, the tile draws its new type.
func TestPluginWidget_Uninstall(t *testing.T) {
	engine := widgetEngine(t)
	if e := inModule(t, engine, "akwa", tankPlaced); e != "" {
		t.Fatal(e)
	}
	mustExec(t, engine, `PluginSandbox:cleanup("@jan/aquarium")`)
	w := sceneWidget(t, engine, "s", "a")
	if !strings.Contains(fmt.Sprint(w["error"]), `widget type "aquarium.tank" is not available`) || w["scene"] != nil {
		t.Errorf("after uninstall: %v", w)
	}
	var vals map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("s")`, &vals)
	if _, ok := vals["a"]; ok || vals["t"] == nil {
		t.Errorf("values = %v", vals)
	}
	if r := widgetAction(t, engine, "s", "a", "toggle", "nil", "{}"); r["error"] != "The scene is not drawn" {
		t.Errorf("action after uninstall: %v", r)
	}
	// installed again, a new version
	mustExec(t, engine, `PluginSandbox:create("@jan/aquarium", {api = 2})`)
	if _, e := runPlugin(t, engine, "@jan/aquarium", `local p = Plugin:new("aquarium", {})
		p:widget("tank", { options = { size = { type = "numbers" }, temp = { type = "value" }, light = { type = "object" } }, actions = { lamp = "user" },
			draw = function(s, o) s:size(o.size[1] * 2, 5) end })`); e != "nil" {
		t.Fatal(e)
	}
	if sc, _ := sceneWidget(t, engine, "s", "a")["scene"].(map[string]any); sc == nil || sc["w"] != float64(200) {
		t.Errorf("drawn again: %v", sc)
	}
	// a new version without an option the user gives: the tile's error at the user's line
	mustExec(t, engine, `PluginSandbox:cleanup("@jan/aquarium"); PluginSandbox:create("@jan/aquarium", {api = 2})`)
	if _, e := runPlugin(t, engine, "@jan/aquarium", `Plugin:new("aquarium", {}):widget("tank", { draw = function(s) s:size(1, 1) end })`); e != "nil" {
		t.Fatal(e)
	}
	if w := sceneWidget(t, engine, "s", "a"); !strings.HasPrefix(fmt.Sprint(w["error"]), `modules/akwa.lua:4: widget "a": aquarium.tank has no option`) {
		t.Errorf("new version: %v", w)
	}
}

// A module defines a widget type with the same spec; its code is the module's, so an object
// option is the object itself.
func TestPluginWidget_ModuleType(t *testing.T) {
	engine := widgetEngine(t)
	if e := inModule(t, engine, "kafel", `
Draw.widget('dom.kafel', {
	options = { lamp = { type = 'object', required = true }, kolor = { type = 'color', default = '$accent' }, off = { type = 'value' } },
	draw = function(s, o) s:size(10, 10); s:rect{ w = 10, h = 10, fill = o.kolor, tap = { action = 'flip', label = 'Lampa' } } end,
	values = function(o) return { on = o.lamp:getValue() == 1, off = o.off } end,
	actions = { flip = function(o) o.lamp:switch() end },
	strings = { en = { Lampa = 'Lamp' } },
})
Dashboard.new('k'):section('S'):widget('dom.kafel', 'k', 'K', { lamp = LAMP, off = function() return false end }):build()`); e != "" {
		t.Fatal(e)
	}
	if r := widgetAction(t, engine, "k", "k", "flip", "nil", "{}"); r["success"] != true {
		t.Errorf("flip: %v", r)
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("k")`, &vals)
	if vals["k"]["on"] != true || vals["k"]["off"] != false {
		t.Errorf("values = %v", vals)
	}
	if e := inModule(t, engine, "kafel", `Draw.widget('dom.zly', { draw = 1 })`); !strings.HasPrefix(e, "modules/kafel.lua:1: ") || !strings.Contains(e, "draw is a function") {
		t.Errorf("a bad spec: %s", e)
	}
}

// A dynamic dashboard draws a plugin's widget once per period.
func TestPluginWidget_Dynamic(t *testing.T) {
	engine := widgetEngine(t)
	if _, e := runPlugin(t, engine, "@jan/aquarium", `local p = Plugin.getPlugin("@jan/aquarium")
		p.draws = 0
		p:widget("count", { draw = function(s) p.draws = p.draws + 1; s:size(1, 1) end })`); e != "nil" {
		t.Fatal(e)
	}
	mustExec(t, engine, `Dashboard.dynamic('dyn', function(d) d:section('S'):widget('aquarium.count', 'c', 'C') end)`)
	for i := 0; i < 3; i++ {
		mustExec(t, engine, `Dashboard.API.getDefinition("dyn")`)
		mustExec(t, engine, `Dashboard.API.getValues("dyn")`)
	}
	if n := mustExec(t, engine, `return Plugin._lookup("@jan/aquarium").draws`); n != "1" {
		t.Errorf("drawn %s times, want 1", n)
	}
}

// draw(s, o, given): a value option the user gave is in given while it reads nil (a CLU before its
// first report); an option not given, or only defaulted, is not.
func TestPluginWidget_DrawKnowsGivenOptions(t *testing.T) {
	engine := widgetEngine(t)
	if _, e := runPlugin(t, engine, "@jan/aquarium", `local p = Plugin.getPlugin("@jan/aquarium")
		p:widget("probe", {
			options = { temp = { type = "value" }, name = { type = "string", default = "x" }, n = { type = "number" } },
			draw = function(s, o, given)
				p.seen = table.concat({ tostring(given.temp), tostring(o.temp), tostring(given.name), tostring(o.name), tostring(given.n) }, ",")
				s:size(1, 1)
			end,
		})`); e != "nil" {
		t.Fatal(e)
	}
	mustExec(t, engine, `NOREPORT = setmetatable({}, { __index = { getValue = function() return nil end } })`)
	if e := inModule(t, engine, "probe", `Dashboard.new('g'):section('S'):widget('aquarium.probe', 'p', 'P', { temp = NOREPORT }):build()`); e != "" {
		t.Fatal(e)
	}
	if got := mustExec(t, engine, `return Plugin._lookup("@jan/aquarium").seen`); got != "true,nil,nil,x,nil" {
		t.Errorf("given, o = %s, want true,nil,nil,x,nil", got)
	}
}

// The aquarium of the fixtures as a plugin's widget: the plugin draws it from its options, the
// user maps the light to the home's lamp; the scene is the fixture's, the poll its values.
func TestContract_PluginWidget_Aquarium(t *testing.T) {
	fx := loadSceneFixture(t, "aquarium")
	src, err := os.ReadFile(filepath.Join("pkg", "lua", "testdata", "scenes", "aquarium.lua"))
	if err != nil {
		t.Fatal(err)
	}
	engine := sandboxEngine(t, "@vclu/aquarium", `{api = 2}`)
	if _, e := runPlugin(t, engine, "@vclu/aquarium", `
		local p = Plugin:new("aquarium", { name = "Akwarium" })
		local pump = true
		local fixture = (function() `+string(src)+` end)()
		p:widget("aquarium", {
			options = { temp = { type = "value", required = true }, light = { type = "object", required = true },
				heater = { type = "bool", default = false } },
			draw = function(s, o) fixture(s) end,
			values = function(o) return { temp = o.temp, light = o.light:getValue() == 1, pump = pump, heater = o.heater } end,
			actions = {
				toggle_pump = function(o) pump = not pump end,
				toggle_light = "user",
			},
			strings = { en = { ["Światło w akwarium, włączone"] = "Aquarium light, on", ["Karmienie"] = "Feeding" } },
		})`); e != "nil" {
		t.Fatal(e)
	}
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}
		LAMP = setmetatable({ v = 1 }, { __index = { getValue = function(self) return self.v end,
			switch = function(self) self.v = 1 - self.v end } })`)
	if e := inModule(t, engine, "akwarium", `Dashboard.new('fx'):section('Sceny', 'easel')
		:widget('aquarium.aquarium', 'w', 'Akwarium', { temp = function() return 25.5 end, light = LAMP },
			{ actions = { toggle_light = function() LAMP:switch() end } })
	:build()`); e != "" {
		t.Fatal(e)
	}
	w := sceneWidget(t, engine, "fx", "w")
	got, _ := w["scene"].(map[string]any)
	want := fx.Scene
	for _, p := range fx.Errors {
		withoutNode(t, want, p)
	}
	if m, ok := want["symbols"].(map[string]any); ok && len(m) == 0 {
		delete(want, "symbols")
	}
	if d := sameJSON(got, want, "scene"); d != "" {
		t.Fatalf("the plugin's scene differs from the fixture: %s", d)
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("fx")`, &vals)
	if !reflect.DeepEqual(vals["w"], fx.Values) {
		t.Errorf("values = %v, want %v", vals["w"], fx.Values)
	}
	for _, a := range []string{"toggle_pump", "toggle_light"} {
		if r := widgetAction(t, engine, "fx", "w", a, "nil", "{}"); r["success"] != true {
			t.Errorf("%s: %v", a, r)
		}
	}
	dashJSON(t, engine, `Dashboard.API.getValues("fx")`, &vals)
	if vals["w"]["pump"] != false || vals["w"]["light"] != false {
		t.Errorf("after the taps: %v", vals["w"])
	}
}

// A plugin's values() giving a huge table costs the poll a bounded scan, logged once; its noisy
// tile does not use up the log lines of a module's tile.
func TestPluginWidget_HugeValues(t *testing.T) {
	logs := captureLog(t)
	engine := widgetEngine(t)
	if _, e := runPlugin(t, engine, "@jan/aquarium", `local p = Plugin.getPlugin("@jan/aquarium")
		local big = {}
		for i = 1, 30000 do big["v" .. i] = i end -- far above the 1000 entries a poll looks at
		p:widget("big", { draw = function(s) s:size(1, 1) end, values = function() return big end })
		p:widget("noisy", { draw = function(s) s:size(1, 1) end, values = function()
			local t = { ok = 1 }
			for i = 1, 400 do t[i] = i end
			return t
		end })`); e != "nil" {
		t.Fatal(e)
	}
	if e := inModule(t, engine, "duze", `Dashboard.new('h'):section('S'):widget('aquarium.big', 'big', 'B'):widget('aquarium.noisy', 'noisy', 'N')
		:scene('mine', 'M', function(s) s:size(1, 1) end, { values = function() return { bad = {} } end }):build()`); e != "" {
		t.Fatal(e)
	}
	var vals map[string]map[string]any
	start := time.Now()
	for i := 0; i < 5; i++ {
		dashJSON(t, engine, `Dashboard.API.getValues("h")`, &vals)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("5 polls took %v", d)
	}
	if n := len(vals["big"]); n == 0 || n > 500 {
		t.Errorf("big: %d variables", n)
	}
	out := logs.String()
	if c := strings.Count(out, "h/big: more than 500 variables"); c != 1 {
		t.Errorf("%d lines for big:\n%s", c, out)
	}
	if c := strings.Count(out, "h/noisy: variables left out"); c != 1 {
		t.Errorf("%d lines for noisy", c)
	}
	if !strings.Contains(out, "h/mine: variables left out (bad)") {
		t.Errorf("the module's tile did not log:\n%s", out)
	}
}

// A type is defined once while its plugin runs; a dotted short id places by its last dot.
func TestPluginWidget_DefinedOnceAndDottedIds(t *testing.T) {
	engine := widgetEngine(t)
	_, e := runPlugin(t, engine, "@jan/aquarium", `Plugin.getPlugin("@jan/aquarium"):widget("tank", { draw = function(s) s:size(1, 1) end })`)
	if !strings.Contains(e, "already defined; it is defined once, cleanup clears it") {
		t.Errorf("a second definition: %s", e)
	}
	mustExec(t, engine, `PluginSandbox:create("@jan/aqua.rium", {api = 2})`)
	if _, e := runPlugin(t, engine, "@jan/aqua.rium", `Plugin:new("aqua.rium", {}):widget("tank", { draw = function(s) s:size(4, 4) end })`); e != "nil" {
		t.Fatal(e)
	}
	if e := inModule(t, engine, "kropka", `Dashboard.new('d'):section('S'):widget('aqua.rium.tank', 't', 'T'):build()`); e != "" {
		t.Fatal(e)
	}
	if sc, _ := sceneWidget(t, engine, "d", "t")["scene"].(map[string]any); sc == nil || sc["w"] != float64(4) {
		t.Errorf("dotted short id: %v", sceneWidget(t, engine, "d", "t"))
	}
}
