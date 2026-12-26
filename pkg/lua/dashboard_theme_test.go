package lua

import (
	"strings"
	"testing"
)

// :theme(fn) (#512): the function is called for every definition and app info, so the theme
// follows the state with no reload; an error or no table is no theme, logged once per streak.
const dashThemeSetup = `
	_dashboards = {}
	T = { night = false, mode = 'ok', warns = {} }
	Logger.warn = function(self, msg, ...)
		local s = self:format(msg, ...)
		if s:find("no theme", 1, true) or s:find("wallpaper dropped", 1, true) then T.warns[#T.warns + 1] = s end
	end
	local DAY = { background = '#F2F5F8', accent = '#ff9500', wallpaper = '/static/day.jpg' }
	local NIGHT = { background = '#10141A', wallpaper = 'https://example.com/night.jpg' }
	Dashboard.new('fn'):theme(function()
		if T.mode == 'error' then error('no such mode') end
		if T.mode == 'string' then return 'dark' end
		if T.mode == 'odd' then return { background = '#000', text = 42, wallpaper = 'javascript:alert(1)', [1] = 'x' } end
		return T.night and NIGHT or DAY
	end):section('S', 'grid'):status('s', 'S', 'x', function() return 1 end):build()
	Dashboard.new('tbl'):theme({ accent = '#00FF00' }):section('S', 'grid'):build()
	Dashboard.new('sec'):section('S', 'grid'):theme(function() return { accent = '#123456' } end):build()
	Dashboard.new('pin'):auth('pin'):pin('1234'):theme(function() return { background = '#10141A' } end):section('S', 'grid'):build()
	Dashboard.dynamic('dyn', function(d) d:theme(function() return { background = '#222222' } end):section('S', 'grid') end)
`

func TestDashboardThemeFunction(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, dashThemeSetup)

	theme := func(id string) map[string]any {
		t.Helper()
		var def map[string]any
		dashJSON(t, engine, `Dashboard.API.getDefinition("`+id+`")`, &def)
		if def["error"] != nil || def["widgets"] == nil {
			t.Fatalf("%s: definition %v", id, def)
		}
		th, _ := def["theme"].(map[string]any)
		return th
	}
	background := func(id string) any {
		t.Helper()
		var info map[string]any
		dashJSON(t, engine, `Dashboard.API.getAppInfo("`+id+`")`, &info)
		return info["background"]
	}

	if th := theme("fn"); th["background"] != "#F2F5F8" || th["wallpaper"] != "/static/day.jpg" || th["accent"] != "#ff9500" {
		t.Errorf("day theme = %v", th)
	}
	mustExec(t, engine, `T.night = true`)
	if th := theme("fn"); th["background"] != "#10141A" || th["wallpaper"] != "https://example.com/night.jpg" || th["accent"] != nil {
		t.Errorf("night theme = %v", th)
	}
	if bg := background("fn"); bg != "#10141A" {
		t.Errorf("app background at night = %v", bg)
	}

	// an error or no table: the definition comes without a theme, logged once over the requests
	for _, mode := range []string{"error", "string"} {
		mustExec(t, engine, `T.mode = '`+mode+`'; T.warns = {}`)
		for i := 0; i < 3; i++ {
			if th := theme("fn"); th != nil {
				t.Errorf("%s: theme = %v, want none", mode, th)
			}
			if bg := background("fn"); bg != nil {
				t.Errorf("%s: app background = %v", mode, bg)
			}
		}
		warns := mustExec(t, engine, `return table.concat(T.warns, "\n")`)
		if n := mustExec(t, engine, `return #T.warns`); n != "1" || !strings.Contains(warns, "fn") {
			t.Errorf("%s: logged %s times: %s", mode, n, warns)
		}
		// a table again ends the streak: the next failure is logged again
		mustExec(t, engine, `T.mode = 'ok'`)
		if th := theme("fn"); th["background"] != "#10141A" {
			t.Errorf("%s: after recovery theme = %v", mode, th)
		}
	}
	if n := mustExec(t, engine, `T.mode = 'error'; T.warns = {}; Dashboard.API.getDefinition("fn"); return #T.warns`); n != "1" {
		t.Errorf("a new failure after a table logged %s times", n)
	}

	// only string values go out; the wallpaper is checked as the table form's
	mustExec(t, engine, `T.mode = 'odd'`)
	if th := theme("fn"); len(th) != 1 || th["background"] != "#000" {
		t.Errorf("odd theme = %v, want only the background", th)
	}

	mustExec(t, engine, `T.warns = {}`)

	// the table form as before; a section's :theme takes a function too
	if th := theme("tbl"); len(th) != 1 || th["accent"] != "#00FF00" {
		t.Errorf("table theme = %v", th)
	}
	if th := theme("sec"); th["accent"] != "#123456" {
		t.Errorf("section theme = %v", th)
	}
	if th := theme("dyn"); th["background"] != "#222222" {
		t.Errorf("dynamic dashboard's theme = %v", th)
	}
	// a theme without a wallpaper logs nothing
	if n := mustExec(t, engine, `return #T.warns`); n != "0" {
		t.Errorf("logged: %s", mustExec(t, engine, `return table.concat(T.warns, "\n")`))
	}

	// the manifest is read without auth: a function's state only for a public dashboard
	if bg := background("pin"); bg != nil {
		t.Errorf("PIN dashboard's app background = %v, want none", bg)
	}
	if th := theme("pin"); th["background"] != "#10141A" {
		t.Errorf("PIN dashboard's theme = %v", th)
	}

	// Go keeps a definition between requests only when its last one had no theme function
	for id, want := range map[string]string{"fn": "true", "dyn": "true", "tbl": "false", "nope": "false"} {
		if got := mustExec(t, engine, `return Dashboard.API.themeLive("`+id+`")`); got != want {
			t.Errorf("themeLive(%s) = %s, want %s", id, got, want)
		}
	}
}

// :theme takes a table, a function or nil; anything else is an error at the caller's line.
func TestDashboardThemeBadValue(t *testing.T) {
	for _, call := range []string{`:theme('dark')`, `:theme(42)`, `:section('S', 'grid'):theme(true)`} {
		engine := NewLuaEngine()
		_, err := engine.Execute("_dashboards = {}\nlocal ok, err = pcall(function()\n  Dashboard.new('e')" + call + "\nend)\nerror(err, 0)")
		engine.Close()
		if err == nil {
			t.Errorf("%s: no error", call)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, "<string>:3: ") || !strings.Contains(msg, ":theme()") {
			t.Errorf("%s: %s", call, msg)
		}
	}
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, `_dashboards = {}; Dashboard.new('n'):theme(nil):section('S', 'grid'):build()`)
}
