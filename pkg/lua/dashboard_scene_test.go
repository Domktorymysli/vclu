package lua

import (
	"encoding/json"
	"strings"
	"testing"
)

// section:scene (#228, stage 1): a scene is built once per definition and checked by pkg/scene,
// a broken one is its tile's error at the module's line, the poll carries only its variables,
// and its taps and drags go through the dashboard's action path.

func sceneEngine(t *testing.T, setup string) *LuaEngine {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	mustExec(t, engine, setup)
	return engine
}

func sceneAction(t *testing.T, engine *LuaEngine, widget, action, value, ctx string) map[string]any {
	t.Helper()
	var res map[string]any
	dashJSON(t, engine, `Dashboard.API.executeAction("s", "`+widget+`", "`+action+`", `+value+`, `+ctx+`)`, &res)
	return res
}

// A problem names the line of the node that has it, the valid keys, and the rest of the
// dashboard stays: the other widgets are there and read.
func TestDashboardScene_ErrorsAtTheLine(t *testing.T) {
	logs := captureLog(t)
	engine := sceneEngine(t, `
		Dashboard.new('s'):section('S', 'grid')
			:status('t', 'Temp', 'thermometer', function() return 21 end, '°C')
			:scene('key', 'K', function(s)
				s:size(100, 50)
				s:rect{ w = 10, h = 10, fill = '#fff' }
				s:group{ x = 1 }:rect{ w = 5, h = 5, fil = '#fff' }
			end)
			:scene('label', 'L', function(s)
				s:size(100, 50)
				s:group{ tap = { action = 'go', area = { 0, 0, 10, 10 } } }
			end, { actions = { go = function() end } })
			:scene('long', 'T', function(s)
				s:size(100, 50)
				s:text{ text = string.rep('a', 201) }
			end)
			:scene('many', 'M', function(s)
				s:size(100, 50)
				for i = 1, 3000 do s:rect{ w = 1, h = 1, fill = '#fff' } end
			end)
			:scene('nosize', 'N', function(s)
				s:rect{ w = 1, h = 1, fill = '#fff' }
			end)
			:scene('fn', 'F', function(s)
				s:size(10, 10)
				s:rect{ w = 1, h = 1, fill = function() return '#fff' end }
			end)
			:scene('noaction', 'A', function(s)
				s:size(10, 10)
				s:rect{ w = 1, h = 1, fill = '#fff', tap = { action = 'go', label = 'Go' } }
			end, { actions = { stop = function() end } })
			:scene('fails', 'E', function(s)
				s:size(10, 10)
				local x = nil
				s:rect{ w = x.w }
			end)
			:scene('symbol', 'Y', function(s)
				s:size(10, 10)
				local sym = s:symbol('dot')
				sym:ellipse{ rx = 2, fill = '#fff' }
				sym:ellipse{ rx = 2, fill = '$nope' }
				s:use{ symbol = 'dot' }
			end)
			:scene('ok', 'OK', function(s) s:size(10, 10):rect{ w = 10, h = 10, fill = '$accent' } end)
		:build()`)
	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("s")`, &def)
	for id, want := range map[string]string{
		"key":      `<string>:6: nodes[1].children[0]: unknown key "fil" (valid: cap, dash, drag, fill, flow, h, kind, opacity, r, show, stroke, sw, tap, w, x, y)`,
		"label":    `<string>:10: nodes[0].tap.label: is required`,
		"long":     `<string>:14: nodes[0].text: longer than 200 characters`,
		"many":     `<string>:18: s:rect: more than 2000 nodes in one scene`,
		"nosize":   `<string>:20: w: must be a number above 0`,
		"fn":       `<string>:25: s:rect: rect.fill is a function: a scene is data, its variables come from opts.values`,
		"noaction": `<string>:29: action "go" has no function in opts.actions (stop)`,
		"fails":    `<string>:34: attempt to index`,
		"symbol":   `<string>:40: symbols.dot.nodes[1].fill: unknown theme token "nope"`,
	} {
		w := def.widget(id)
		e, _ := w["error"].(string)
		if !strings.HasPrefix(e, want) || w["scene"] != nil || w["type"] != "scene" {
			t.Errorf("%s: error %q, want %q", id, e, want)
		}
	}
	if w := def.widget("ok"); w["error"] != nil || w["scene"] == nil {
		t.Errorf("ok = %v", w)
	}
	if w := def.widget("t"); w["value"] != float64(21) {
		t.Errorf("the status beside them = %v", w)
	}
	// logged once with the dashboard and the widget, not on every definition
	dashJSON(t, engine, `Dashboard.API.getDefinition("s")`, &def)
	if n := strings.Count(logs.String(), `s/key: the scene is not drawn`); n != 1 {
		t.Errorf("%d log lines for s/key:\n%s", n, logs.String())
	}
	// a broken scene has no values and no actions
	var vals map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("s")`, &vals)
	if _, ok := vals["key"]; ok {
		t.Errorf("values of a broken scene: %v", vals["key"])
	}
	if r := sceneAction(t, engine, "noaction", "go", "nil", "{}"); r["error"] != "The scene is not drawn" {
		t.Errorf("action of a broken scene: %v", r)
	}
}

// What a module gets wrong in section:scene's own arguments fails the module, as every widget's.
func TestDashboardScene_ArgumentErrors(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	draw := `function(s) s:size(1, 1) end`
	for script, want := range map[string]string{
		`Dashboard.new('a'):section('S'):scene(nil, 'L', ` + draw + `)`:                                 "id must be a non-empty string",
		`Dashboard.new('a'):section('S'):scene('x', 'L', {})`:                                           "draw must be a function(s)",
		`Dashboard.new('a'):section('S'):scene('x', 'L', ` + draw + `, { value = 1 })`:                  `unknown option "value" (actions, icon, remote, size, span, values, visible)`,
		`Dashboard.new('a'):section('S'):scene('x', 'L', ` + draw + `, { values = {} })`:                "opts.values must be a function",
		`Dashboard.new('a'):section('S'):scene('x', 'L', ` + draw + `, { actions = { go = 1 } })`:       "opts.actions must be a table",
		`Dashboard.new('a'):header():scene('x', 'L', ` + draw + `)`:                                     "a scene goes in a section, not the header",
		`Dashboard.new('a'):scene('x', 'L', ` + draw + `)`:                                              "Call :section() before adding widgets",
		`Dashboard.new('a'):section('S'):scene('x', 'L', ` + draw + `, { remote = { confirm = 'y' } })`: "opts.remote is false",
		`Draw.bind('')`:                  "the variable is a non-empty string",
		`Draw.bind('a', { bind = 'b' })`: "the variable is the first argument",
		`Draw.bind('a', 'format')`:       "the form is a table",
	} {
		_, err := engine.Execute(script)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", script, err, want)
		} else if !strings.Contains(err.Error(), "<string>:1:") {
			t.Errorf("%s: %v does not name the module's line", script, err)
		}
	}
}

// Draw.bind is the binding's table; a map's keys become the contract's strings, also in a table
// written by hand; a node's tables are copied, so changing them later changes nothing.
func TestDashboardScene_Bindings(t *testing.T) {
	engine := sceneEngine(t, `
		local fill = { bind = 'n', map = { [1] = '#111', [2] = '#222', [2.5] = '#333', [true] = '#444' } }
		Dashboard.new('s'):section('S')
			:scene('b', 'B', function(s)
				s:size(10, 10)
				s:rect{ w = 1, h = 1, fill = fill, opacity = Draw.bind('on', { map = { [true] = 1, [false] = 0.2 }, tween = 300 }) }
				fill.bind = 'changed'
			end)
		:build()`)
	w := sceneWidget(t, engine, "s", "b")
	rect := w["scene"].(map[string]any)["nodes"].([]any)[0].(map[string]any)
	fill, _ := json.Marshal(rect["fill"])
	if string(fill) != `{"bind":"n","map":{"1":"#111","2":"#222","2.5":"#333","true":"#444"}}` {
		t.Errorf("fill = %s", fill)
	}
	op, _ := json.Marshal(rect["opacity"])
	if string(op) != `{"bind":"on","map":{"false":0.2,"true":1},"tween":300}` {
		t.Errorf("opacity = %s", op)
	}
}

const sceneSetup = `
	G = { t = 21.5, on = true, reads = 0, draws = 0 }
	CALLS = {}
	local function thermo(s)
		G.draws = G.draws + 1
		s:size(200, 100)
		s:group{ x = 50, y = 50, drag = { bind = 't', action = 'set', axis = 'x', track = { -40, 40 },
			range = { 16, 26 }, step = 0.5, area = { -40, -10, 80, 20 }, label = 'Nastawa' } }
			:rect{ x = -40, y = -2, w = 80, h = 4, fill = '$border' }
		s:rect{ x = 120, w = 30, h = 30, fill = Draw.bind('on', { map = { [true] = '$accent', [false] = '$dim' } }),
			tap = { action = 'light', label = 'Światło', state = Draw.bind('on') } }
		s:rect{ x = 160, w = 30, h = 30, fill = '#00000000', tap = { action = 'mode', arg = 'eco', label = 'Eko' } }
		s:rect{ x = 160, y = 40, w = 30, h = 30, fill = '#00000000', tap = { action = 'mode', arg = 2, label = 'Komfort' } }
		s:rect{ x = 160, y = 70, w = 30, h = 30, fill = '#00000000', tap = { action = 'echo', arg = Draw.bind('t'), label = 'Echo' } }
	end
	local opts = {
		values = function()
			G.reads = G.reads + 1
			return { t = G.t, on = G.on, nested = { 1 }, [1] = 'x', fn = print }
		end,
		actions = {
			set = function(v) CALLS[#CALLS + 1] = 'set ' .. tostring(v); G.t = v end,
			light = function(v) CALLS[#CALLS + 1] = 'light ' .. tostring(v); G.on = not G.on; return 'ok' end,
			mode = function(v) CALLS[#CALLS + 1] = 'mode ' .. tostring(v) end,
			echo = function(v) CALLS[#CALLS + 1] = 'echo ' .. tostring(v) end,
		},
	}
	Dashboard.new('s'):remote(true):section('S')
		:scene('th', 'Termostat', thermo, opts)
		:scene('ro', 'Read only', thermo, { values = opts.values, actions = opts.actions, remote = 'readonly' })
		:scene('ask', 'Ask', thermo, { values = opts.values, actions = opts.actions, remote = { confirm = true } })
		:scene('off', 'Off', thermo, { values = opts.values, actions = opts.actions, visible = function() return false end })
	:build()
`

// The poll reads values() each time and carries only its variables (numbers, true/false, text);
// the definition does not change with them.
func TestDashboardScene_ValuesPerPoll(t *testing.T) {
	logs := captureLog(t)
	engine := sceneEngine(t, sceneSetup)
	def1 := mustExec(t, engine, `return Dashboard.API.getDefinition("s")`)
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("s")`, &vals)
	if v := vals["th"]; len(v) != 2 || v["t"] != 21.5 || v["on"] != true {
		t.Errorf("values = %v, want only t and on", v)
	}
	if _, ok := vals["off"]; ok {
		t.Errorf("a hidden scene is read: %v", vals["off"])
	}
	mustExec(t, engine, `G.t = 23; G.on = false`)
	dashJSON(t, engine, `Dashboard.API.getValues("s")`, &vals)
	if v := vals["th"]; v["t"] != float64(23) || v["on"] != false {
		t.Errorf("second poll = %v", v)
	}
	if def2 := mustExec(t, engine, `return Dashboard.API.getDefinition("s")`); def2 != def1 {
		t.Errorf("the definition changed with the values:\n%s\n%s", def1, def2)
	}
	if out := mustExec(t, engine, `return G.draws .. ' ' .. G.reads`); out != "4 6" {
		t.Errorf("draws and reads = %s, want 4 6 (each scene drawn once, three read per poll)", out)
	}
	if n := strings.Count(logs.String(), "s/th: variables left out (1, fn, nested)"); n != 1 {
		t.Errorf("%d log lines for nested:\n%s", n, logs.String())
	}

	// values failing or giving no table: no entry, logged once
	mustExec(t, engine, `G.fail = true; Dashboard.new('f'):section('S')
		:scene('x', 'X', function(s) s:size(1, 1) end, { values = function() if G.fail then error('meter gone') end return 5 end })
		:build()`)
	for i := 0; i < 2; i++ {
		out := mustExec(t, engine, `return Dashboard.API.getValues("f")`)
		if out != "[]" && out != "{}" {
			t.Errorf("values of a failing scene: %s", out)
		}
	}
	mustExec(t, engine, `G.fail = false`)
	if out := mustExec(t, engine, `return Dashboard.API.getValues("f")`); out != "[]" && out != "{}" {
		t.Errorf("values giving a number: %s", out)
	}
	if strings.Count(logs.String(), "meter gone") != 1 || !strings.Contains(logs.String(), "f/x: values must return a table") {
		t.Errorf("logs:\n%s", logs.String())
	}
}

// A tap or a drag runs its action with a value one of the scene's regions sends: a drag's within
// its range, a tap's own argument (or any, for an argument bound to a variable).
func TestDashboardScene_Actions(t *testing.T) {
	engine := sceneEngine(t, sceneSetup)
	for _, c := range []struct{ action, value, want string }{
		{"set", "22.5", ""},
		{"set", "26", ""},
		{"set", "26.5", "Value out of range"},
		{"set", "'22'", "Value out of range"},
		{"set", "nil", "Value out of range"},
		{"light", "nil", ""},
		{"light", "true", "Value not allowed"},
		{"mode", "'eco'", ""},
		{"mode", "2", ""},
		{"mode", "'2'", "Value not allowed"},
		{"mode", "'turbo'", "Value not allowed"},
		{"echo", "'anything'", ""},
		{"echo", "{ 1 }", "Value not allowed"},
		{"nope", "nil", "Invalid action for scene"},
	} {
		r := sceneAction(t, engine, "th", c.action, c.value, "{}")
		if c.want == "" && r["success"] != true {
			t.Errorf("%s(%s): %v", c.action, c.value, r)
		}
		if c.want != "" && r["error"] != c.want {
			t.Errorf("%s(%s): %v, want %q", c.action, c.value, r, c.want)
		}
	}
	if out := mustExec(t, engine, `return table.concat(CALLS, ', ')`); out != "set 22.5, set 26, light nil, mode eco, mode 2, echo anything" {
		t.Errorf("calls: %s", out)
	}
	if r := sceneAction(t, engine, "th", "light", "nil", "{}"); r["message"] != "ok" {
		t.Errorf("the action's message: %v", r)
	}
	if r := sceneAction(t, engine, "off", "light", "nil", "{}"); r["error"] != "Widget is hidden" {
		t.Errorf("a hidden scene acted: %v", r)
	}
}

// Through the cloud a readonly scene acts on nothing, one with remote = {confirm = true} only
// confirmed, and its definition says which actions ask; the house's own page is not asked.
func TestDashboardScene_RemoteAccess(t *testing.T) {
	engine := sceneEngine(t, sceneSetup)
	remote := `{ role = 'member' }`
	if r := sceneAction(t, engine, "ro", "light", "nil", remote); r["error"] != "readonly" {
		t.Errorf("readonly through the cloud: %v", r)
	}
	if r := sceneAction(t, engine, "ro", "light", "nil", "{}"); r["success"] != true {
		t.Errorf("readonly at home: %v", r)
	}
	if r := sceneAction(t, engine, "ask", "light", "nil", remote); r["error"] != "confirmation required" {
		t.Errorf("unconfirmed: %v", r)
	}
	if r := sceneAction(t, engine, "ask", "light", "nil", `{ role = 'member', confirmed = true }`); r["success"] != true {
		t.Errorf("confirmed: %v", r)
	}

	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("s", "member")`, &def)
	acts, _ := json.Marshal(def.widget("ask")["actions"])
	if string(acts) != `{"echo":{"confirm":true},"light":{"confirm":true},"mode":{"confirm":true},"set":{"confirm":true}}` {
		t.Errorf("remote actions = %s", acts)
	}
	if ro := def.widget("ro"); ro["readonly"] != true || ro["scene"] == nil {
		t.Errorf("readonly scene = %v", ro)
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("s", "member")`, &vals)
	if _, ok := vals["ro"]["disabled"]; ok || vals["ro"]["t"] == nil {
		t.Errorf("a readonly scene's values carry more than its variables: %v", vals["ro"])
	}
	var home dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("s")`, &home)
	if home.widget("ask")["actions"] != nil {
		t.Errorf("the house's page is asked: %v", home.widget("ask"))
	}
}

// A dynamic dashboard draws a scene once per period, not on every poll; a broken one leaves the
// rest of the dashboard.
func TestDashboardScene_Dynamic(t *testing.T) {
	engine := sceneEngine(t, `
		G = { draws = 0, period = 'morning' }
		Dashboard.timeOfDay = function() return G.period end
		Dashboard.dynamic('dyn', function(d)
			d:section('S')
				:scene('x', 'X', function(s) G.draws = G.draws + 1; s:size(10, 10):rect{ w = G.draws, h = 1, fill = '#fff' } end,
					{ values = function() return { n = 1 } end })
				:scene('bad', 'B', function(s) s:size(10, 10):rect{ w = 1, fill = 'red' } end)
				:status('st', 'S', 'x', function() return 7 end, '')
		end)`)
	for i := 0; i < 3; i++ {
		mustExec(t, engine, `return Dashboard.API.getDefinition("dyn") .. Dashboard.API.getValues("dyn")`)
	}
	if out := mustExec(t, engine, `return G.draws`); out != "1" {
		t.Errorf("drawn %s times in one period", out)
	}
	mustExec(t, engine, `G.period = 'evening'`)
	w := sceneWidget(t, engine, "dyn", "x")
	rect := w["scene"].(map[string]any)["nodes"].([]any)[0].(map[string]any)
	if rect["w"] != float64(2) {
		t.Errorf("not drawn again in a new period: %v", rect)
	}
	if st := sceneWidget(t, engine, "dyn", "st"); st["value"] != float64(7) {
		t.Errorf("the dashboard beside a broken scene: %v", st)
	}
	if bad := sceneWidget(t, engine, "dyn", "bad"); !strings.Contains(bad["error"].(string), "nodes[0]") {
		t.Errorf("bad = %v", bad)
	}
}

// "media:<name>" in an image, and in a value bound to an image's href, is the picture's address.
func TestDashboardScene_Media(t *testing.T) {
	engine := newMediaEngine(t, `
		Dashboard.new('m'):section('S')
			:scene('plan', 'Plan', function(s)
				s:size(100, 50)
				s:image{ href = 'media:salon', w = 100, h = 50 }
				s:image{ href = 'media:rzut', w = 10, h = 10 }
				s:image{ href = Draw.bind('pic'), w = 10, h = 10 }
			end, { values = function() return { pic = 'media:salon', name = 'media:salon' } end })
		:build()`)
	w, _ := mediaDef(t, engine, "m")
	nodes := w["plan"]["scene"].(map[string]any)["nodes"].([]any)
	if h := nodes[0].(map[string]any)["href"]; h != mediaSalonURL {
		t.Errorf("href = %v", h)
	}
	if h := nodes[1].(map[string]any)["href"]; h != "" {
		t.Errorf("a missing picture = %v, want an empty box", h)
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("m")`, &vals)
	if v := vals["plan"]; v["pic"] != mediaSalonURL || v["name"] != "media:salon" {
		t.Errorf("values = %v (only a variable bound to an href is a picture)", v)
	}
}

// Translations are text to text and a scene's settings take what they say; a mistake there is the
// tile's, the dashboard stays. A poll carries at most Draw.MAX_VARIABLES variables, texts cut.
func TestDashboardScene_SettingsAndPollLimits(t *testing.T) {
	logs := captureLog(t)
	engine := sceneEngine(t, `
		local loop = {}; loop.t = loop
		Dashboard.new('s'):section('S', 'grid')
			:status('t', 'Temp', 'thermometer', function() return 21 end, '°C')
			:scene('cycle', 'C', function(s) s:size(10, 10); s:i18n{ en = { a = loop } } end)
			:scene('bg', 'B', function(s) s:size(10, 10); s:bg(function() end) end)
			:scene('size', 'Z', function(s) s:size(0/0, 10) end)
			:scene('many', 'M', function(s) s:size(10, 10) end, { values = function()
				local v = { long = string.rep('x', 5000) }
				for i = 1, 3000 do v['v' .. i] = i end
				return v
			end })
			:build()`)
	def := mustExec(t, engine, `return Dashboard.API.getDefinition("s")`)
	for _, want := range []string{"a translation is text to text", "s:bg takes a colour", "s:size takes two numbers", `"id":"t"`} {
		if !strings.Contains(def, want) {
			t.Errorf("definition lacks %q:\n%s", want, def)
		}
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("s")`, &vals)
	if n := len(vals["many"]); n != 500 {
		t.Errorf("%d variables in a poll, want 500", n)
	}
	if s, ok := vals["many"]["long"].(string); ok && len(s) != 1000 {
		t.Errorf("a text of %d bytes in a poll, want 1000", len(s))
	}
	if !strings.Contains(logs.String(), "more than 500 variables") {
		t.Errorf("logs:\n%s", logs.String())
	}
}
