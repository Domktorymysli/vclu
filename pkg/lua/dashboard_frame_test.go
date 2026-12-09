package lua

import (
	"encoding/json"
	"strings"
	"testing"
)

// A framed page (#374): an http(s) address and its size; anything else fails at the line that sets it.
func TestDashboardFrame(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		_dashboards = {}
		local d = Dashboard.new('fr')
		d:section('S', 'grid')
			:frame('g', 'Grafana', 'http://192.168.0.20:3000/d-solo/abc?panelId=2', { aspect = '16:9', fullscreen = true })
			:frame('h', 'Router', 'https://router.lan/', { height = 400, span = 2 })
		d:frame('p', 'Plain', 'https://example.com')
		d:build()
	`); err != nil {
		t.Fatalf("build: %v", err)
	}
	out, _ := engine.Execute(`Dashboard.API.getDefinition("fr")`)
	var def struct{ Widgets []map[string]any }
	if err := json.Unmarshal([]byte(out), &def); err != nil || len(def.Widgets) != 3 {
		t.Fatalf("definition: %v %s", err, out)
	}
	g, h, p := def.Widgets[0], def.Widgets[1], def.Widgets[2]
	if g["type"] != "frame" || g["url"] != "http://192.168.0.20:3000/d-solo/abc?panelId=2" || g["aspect"] != "16:9" || g["fullscreen"] != true || g["height"] != nil {
		t.Errorf("grafana: %v", g)
	}
	if h["height"] != float64(400) || h["aspect"] != nil || h["fullscreen"] != nil || h["span"] != float64(2) {
		t.Errorf("router: %v", h)
	}
	if p["url"] != "https://example.com" || p["height"] != nil {
		t.Errorf("plain: %v", p)
	}
	if out, _ := engine.Execute(`Dashboard.API.executeAction("fr", "g", "tap")`); !strings.Contains(out, "no server action") {
		t.Errorf("action: %s", out)
	}

	frame := func(args string) string { return ":section('S', 'grid'):frame(" + args + ")" }
	long := "'https://example.com/" + strings.Repeat("a", 2048-20) + "'"
	cases := []struct{ call, want string }{
		{frame(`'f', 'F', 'ftp://nas.lan/'`), "http:// or https://"},
		{frame(`'f', 'F', 'javascript:alert(1)'`), "http:// or https://"},
		{frame(`'f', 'F', '/d/other'`), "http:// or https://"},
		{frame(`'f', 'F', 'https://'`), "http:// or https://"},
		{frame(`'f', 'F', 'https://a.lan/x y'`), "http:// or https://"},
		{frame(`'f', 'F', function() return 'https://a.lan' end`), "http:// or https://"},
		{frame(`'f', 'F', ` + long + `..'b'`), "longer than 2048"},
		{frame(`'f', 'F', 'https://a.lan', { width = 3 }`), `unknown option "width"`},
		{frame(`'f', 'F', 'https://a.lan', { height = 20 }`), "opts.height"},
		{frame(`'f', 'F', 'https://a.lan', { height = 300.5 }`), "opts.height"},
		{frame(`'f', 'F', 'https://a.lan', { aspect = '16/9' }`), "opts.aspect"},
		{frame(`'f', 'F', 'https://a.lan', { aspect = '0:9' }`), "opts.aspect"},
		{frame(`'f', 'F', 'https://a.lan', { aspect = '16:9', height = 300 }`), "cannot both"},
		{frame(`'f', 'F', 'https://a.lan', { fullscreen = 1 }`), "opts.fullscreen"},
		{frame(`'f', 'F', 'https://a.lan', { span = 7 }`), "opts.span"},
		{frame(`'f', 'F', 'https://a.lan', { visible = true }`), "opts.visible"},
		{frame(`'f', 'F', 'https://a.lan', { remote = 'readonly' }`), `unknown option "remote"`},
		{frame(`'f', 'F', 'https://a.lan', 5`), "opts must be a table"},
		{frame(`'', 'F', 'https://a.lan'`), "id must be"},
		{frame(`'f', nil, 'https://a.lan'`), "label must be"},
	}
	for _, c := range cases {
		engine := NewLuaEngine()
		_, err := engine.Execute("_dashboards = {}\nlocal ok, err = pcall(function()\n  Dashboard.new('e')" + c.call + "\nend)\nerror(err, 0)")
		engine.Close()
		if err == nil || !strings.Contains(err.Error(), "<string>:3: ") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.call, err)
		}
	}
	// 2048 characters is still an address
	ok := NewLuaEngine()
	defer ok.Close()
	if _, err := ok.Execute("_dashboards = {}\nDashboard.new('e')" + frame(`'f', 'F', `+long) + ":build()"); err != nil {
		t.Errorf("2048 characters: %v", err)
	}
	// the builder's own method
	b := NewLuaEngine()
	defer b.Close()
	_, err := b.Execute("_dashboards = {}\nlocal ok, err = pcall(function()\n  local b = Dashboard.new('f'); b:section('S', 'g')\n  b:frame('a', 'L', 'file:///etc')\nend)\nerror(err, 0)")
	if err == nil || !strings.Contains(err.Error(), "<string>:4: ") {
		t.Errorf("builder: %v", err)
	}
}

// A frame never goes through vclu cloud: remote viewers get neither the tile nor its address
func TestDashboardFrameNotRemote(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		_dashboards = {}
		Dashboard.new('r'):remote():section('S', 'grid')
			:frame('lan', 'LAN', 'http://192.168.0.20:3000/d-solo/x?auth=1')
			:status('s', 'S', 'info-circle', function() return 1 end)
			:build()
	`); err != nil {
		t.Fatalf("build: %v", err)
	}
	out, _ := engine.Execute(`Dashboard.API.getDefinition('r', 'member')`)
	if strings.Contains(out, "192.168.0.20") || strings.Contains(out, `"frame"`) || !strings.Contains(out, `"s"`) {
		t.Errorf("remote definition: %s", out)
	}
	if out, _ := engine.Execute(`Dashboard.API.getDefinition('r')`); !strings.Contains(out, "192.168.0.20") {
		t.Errorf("local definition: %s", out)
	}
}

// A plugin's dashboard cannot frame a page: it is for the house's own dashboards.
func TestDashboardFramePluginRefused(t *testing.T) {
	engine := sandboxEngine(t, "@jan/a", `{dashboards = {lista = {name = "Lista"}}}`)
	_, e := runPlugin(t, engine, "@jan/a",
		`Plugin:new("a", {}):dashboard("lista"):section("S"):frame("f", "F", "https://example.com"):build()`)
	if !strings.Contains(e, "a plugin's dashboard cannot frame a page") {
		t.Fatalf("section: %s", e)
	}
	_, e = runPlugin(t, engine, "@jan/a",
		`local d = Plugin.getPlugin("@jan/a"):dashboard("lista"); d:section("S"); d:frame("f", "F", "https://example.com")`)
	if !strings.Contains(e, "a plugin's dashboard cannot frame a page") {
		t.Fatalf("builder: %s", e)
	}
}
