package lua

import (
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// A link tile opens only http(s), a path of the panel, tel:, mailto: or a dashboard; a script
// address never reaches the page.

var linkRefused = []string{
	"javascript:alert(1)", "JAVASCRIPT:alert(1)", " javascript:alert(1)", "java\tscript:alert(1)",
	"data:text/html,<script>alert(1)</script>", "vbscript:msgbox(1)", "//evil.example/x", `/\evil.example/x`, "",
}

var linkAllowed = map[string]string{
	"https://example.com/a?b=1": "https://example.com/a?b=1",
	"HTTP://192.168.1.50:3000":  "HTTP://192.168.1.50:3000",
	"/d/x":                      "/d/x",
	"tel:+48123456789":          "tel:+48123456789",
	"mailto:jan@example.com":    "mailto:jan@example.com",
	"start":                     "/d/start",
}

func linkDef(t *testing.T, engine *LuaEngine, dash string) map[string]map[string]interface{} {
	t.Helper()
	var def struct {
		Widgets []map[string]interface{} `json:"widgets"`
	}
	dashJSON(t, engine, `Dashboard.API.getDefinition("`+dash+`")`, &def)
	out := map[string]map[string]interface{}{}
	for _, w := range def.Widgets {
		out[w["id"].(string)] = w
	}
	return out
}

func TestDashboardLinkStaticUrl(t *testing.T) {
	for _, call := range []string{"section('S'):link", "header():link"} {
		for _, u := range linkRefused {
			engine := NewLuaEngine()
			engine.SetGlobal("U", lua.LString(u))
			_, err := engine.Execute("_dashboards = {}\nlocal ok, err = pcall(function()\n  Dashboard.new('e'):" + call + "('l', 'L', 'globe', U)\nend)\nerror(err, 0)")
			engine.Close()
			if err == nil || !strings.Contains(err.Error(), "<string>:3: ") || !strings.Contains(err.Error(), `link("l"): url`) {
				t.Errorf("%s %q: %v", call, u, err)
			}
		}
	}
	// the builder's own dash:link the same
	engine := NewLuaEngine()
	defer engine.Close()
	_, err := engine.Execute("_dashboards = {}\nlocal d = Dashboard.new('f'); d:section('S')\n" +
		"local ok, err = pcall(function() d:link('l', 'L', 'globe', 'javascript:x') end)\nerror(err, 0)")
	if err == nil || !strings.Contains(err.Error(), "<string>:3: ") || !strings.Contains(err.Error(), `link("l"): url`) {
		t.Errorf("builder link: %v", err)
	}

	src := "_dashboards = {}\nDashboard.new('ok'):section('S')"
	i := 0
	ids := map[string]string{}
	for u, want := range linkAllowed {
		id := "l" + string(rune('a'+i))
		i++
		ids[id] = want
		src += ":link('" + id + "', 'L', 'globe', '" + u + "')"
	}
	mustExec(t, engine, src+":build()")
	ws := linkDef(t, engine, "ok")
	for id, want := range ids {
		if ws[id]["url"] != want || ws[id]["disabled"] != false {
			t.Errorf("%s: %v, want %q", id, ws[id], want)
		}
	}
}

func TestDashboardLinkFunctionUrl(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, `
		_dashboards = {}
		U = 'https://example.com'
		Dashboard.new('fn'):section('S')
			:link('l', 'L', 'globe', function() return U end)
			:link('none', 'N', 'globe', function() return nil end)
			:link('boom', 'B', 'globe', function() error('offline') end)
			:build()
	`)
	ws := linkDef(t, engine, "fn")
	if ws["l"]["url"] != "https://example.com" || ws["l"]["disabled"] != false {
		t.Errorf("function url: %v", ws["l"])
	}
	for _, id := range []string{"none", "boom"} {
		if _, has := ws[id]["url"]; has || ws[id]["disabled"] != true {
			t.Errorf("%s: %v", id, ws[id])
		}
	}
	// read again on every definition: a refused answer leaves no address and disables the tile
	for _, u := range linkRefused {
		engine.SetGlobal("U", lua.LString(u))
		w := linkDef(t, engine, "fn")["l"]
		if _, has := w["url"]; has || w["disabled"] != true {
			t.Errorf("%q: %v", u, w)
		}
	}
	for u, want := range linkAllowed {
		engine.SetGlobal("U", lua.LString(u))
		if w := linkDef(t, engine, "fn")["l"]; w["url"] != want || w["disabled"] != false {
			t.Errorf("%q: %v, want %q", u, w, want)
		}
	}
}

// A plugin's dashboard: a script address is refused at the plugin's line, a function's answer
// is checked as a module's.
func TestPluginDashboardLinkUrl(t *testing.T) {
	engine := appsEngine(t)
	for _, u := range []string{"javascript:alert(1)", " JavaScript:alert(1)", "data:text/html,x"} {
		r, e := runPlugin(t, engine, "@jan/zakupy-dom", `Plugin.getPlugin("@jan/zakupy-dom"):dashboard("a"):section("S"):link("l", "L", "globe", "`+u+`")`)
		wantRefused(t, u, r, e)
		if !strings.Contains(e, `link("l"): url`) || strings.Contains(e, "Dashboard.lua") {
			t.Errorf("%q: %s", u, e)
		}
	}
	if _, e := runPlugin(t, engine, "@jan/zakupy-dom", `
		__link = "javascript:alert(1)"
		Plugin.getPlugin("@jan/zakupy-dom"):dashboard("b"):section("S")
			:link("ok", "OK", "globe", "https://example.com")
			:link("fn", "Fn", "globe", function() return __link end)
			:build()`); e != "nil" {
		t.Fatal(e)
	}
	ws := linkDef(t, engine, "zakupy_dom_b")
	if ws["ok"]["url"] != "https://example.com" {
		t.Errorf("static: %v", ws["ok"])
	}
	if _, has := ws["fn"]["url"]; has || ws["fn"]["disabled"] != true {
		t.Errorf("function: %v", ws["fn"])
	}
}
