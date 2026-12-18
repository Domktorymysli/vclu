package lua

import (
	"encoding/json"
	"strings"
	"testing"
)

// Media (#372): "media:<name>" wherever a picture's address goes becomes its /media/ address;
// a missing name is one log line and an empty address, never an error.

const mediaSalonURL = "/media/" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" + ".jpg"

func newMediaEngine(t *testing.T, setup string) *LuaEngine {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	engine.SetMediaResolver(func(name string) (string, bool) {
		if name == "salon" {
			return mediaSalonURL, true
		}
		return "", false
	})
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	mustExec(t, engine, setup)
	return engine
}

func mediaDef(t *testing.T, engine *LuaEngine, id string) (widgets map[string]map[string]interface{}, theme map[string]interface{}) {
	t.Helper()
	var def struct {
		Widgets []map[string]interface{} `json:"widgets"`
		Theme   map[string]interface{}   `json:"theme"`
	}
	dashJSON(t, engine, `Dashboard.API.getDefinition("`+id+`")`, &def)
	widgets = map[string]map[string]interface{}{}
	for _, w := range def.Widgets {
		widgets[w["id"].(string)] = w
	}
	return widgets, def.Theme
}

func TestDashboardMedia_ImageResolved(t *testing.T) {
	engine := newMediaEngine(t, `
		Dashboard.new('m')
			:section('Pokoje')
				:image('fixed', 'Salon', 'media:salon')
				:image('fn', 'Salon', function() return 'media:salon' end)
				:image('web', 'Kamera', 'http://192.0.2.5/snap.jpg')
			:build()`)
	w, _ := mediaDef(t, engine, "m")
	for _, id := range []string{"fixed", "fn"} {
		if w[id]["url"] != mediaSalonURL {
			t.Errorf("%s: url %v, want %s", id, w[id]["url"], mediaSalonURL)
		}
	}
	if w["web"]["url"] != "http://192.0.2.5/snap.jpg" {
		t.Errorf("a plain address changed: %v", w["web"]["url"])
	}
}

func TestDashboardMedia_MissingLoggedOnceEmptyTile(t *testing.T) {
	logs := captureLog(t)
	engine := newMediaEngine(t, `
		Dashboard.new('m')
			:section('Pokoje')
				:image('plan', 'Parter', 'media:rzut')
			:build()`)
	for i := 0; i < 3; i++ {
		w, _ := mediaDef(t, engine, "m")
		if u, ok := w["plan"]["url"]; !ok || u != "" {
			t.Fatalf("url %v, want empty", u)
		}
	}
	if n := strings.Count(logs.String(), "media:rzut"); n != 1 {
		t.Fatalf("%d log lines about media:rzut, want 1:\n%s", n, logs.String())
	}
	if !strings.Contains(logs.String(), "m/plan") {
		t.Fatalf("the log does not name the place: %s", logs.String())
	}
}

func TestDashboardMedia_Wallpaper(t *testing.T) {
	logs := captureLog(t)
	engine := newMediaEngine(t, `
		local function dash(id, wp)
			Dashboard.new(id):theme({ accent = '#ff9500', wallpaper = wp }):section('A'):status('s', 'S', function() return 1 end):build()
		end
		dash('media', 'media:salon')
		dash('path', '/static/img/tlo.jpg')
		dash('https', 'https://example.com/tlo.jpg')
		dash('http', 'http://example.com/tlo.jpg')
		dash('proto', '//example.com/tlo.jpg')
		dash('css', '/x.jpg); background: red')
		dash('quote', '/x".jpg')
		dash('js', 'javascript:alert(1)')
		dash('missing', 'media:brak')`)
	want := map[string]interface{}{
		"media": mediaSalonURL, "path": "/static/img/tlo.jpg", "https": "https://example.com/tlo.jpg",
		"http": nil, "proto": nil, "css": nil, "quote": nil, "js": nil, "missing": nil,
	}
	for id, wp := range want {
		_, theme := mediaDef(t, engine, id)
		if theme["wallpaper"] != wp {
			t.Errorf("%s: wallpaper %v, want %v", id, theme["wallpaper"], wp)
		}
		if theme["accent"] != "#ff9500" {
			t.Errorf("%s: accent lost: %v", id, theme)
		}
	}
	if n := strings.Count(logs.String(), "wallpaper dropped"); n != 5 {
		t.Fatalf("%d wallpaper lines, want 5 (one per bad value):\n%s", n, logs.String())
	}
	// the builder's own table is not changed
	if out := mustExec(t, engine, `return _dashboards['media']._theme.wallpaper`); out != "media:salon" {
		t.Fatalf("theme changed in place: %s", out)
	}
}

func TestDashboardMedia_Artwork(t *testing.T) {
	engine := newMediaEngine(t, `
		ART = 'media:salon'
		Dashboard.new('pl')
			:section('Muzyka')
				:player('p', 'Salon', { getState = function() return { playing = true, title = 'x', artwork = ART } end,
					play = function() end })
			:build()`)
	w, _ := mediaDef(t, engine, "pl")
	if w["p"]["artwork"] != mediaSalonURL {
		t.Fatalf("artwork %v", w["p"]["artwork"])
	}
	mustExec(t, engine, `ART = 'media:brak'`)
	var vals map[string]map[string]interface{}
	dashJSON(t, engine, `Dashboard.API.getValues("pl")`, &vals)
	if a, ok := vals["p"]["artwork"]; ok {
		t.Fatalf("missing artwork %v, want none", a)
	}
}

func TestDashboardMedia_Uses(t *testing.T) {
	engine := newMediaEngine(t, `
		Dashboard.new('a'):theme({ wallpaper = 'media:tlo' })
			:section('A'):image('i1', 'S', 'media:salon'):image('i2', 'F', function() return 'media:ogrod' end)
			:build()
		Dashboard.new('b'):section('B'):image('x', 'S', 'media:salon'):build()`)
	read := func() map[string][]map[string]string {
		out := mustExec(t, engine, `return Dashboard.API.media()`)
		var m map[string][]map[string]string
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return m
	}
	m := read()
	if len(m["salon"]) != 2 || len(m["tlo"]) != 1 || m["tlo"][0]["widget"] != "theme" {
		t.Fatalf("uses %v", m)
	}
	if _, ok := m["ogrod"]; ok {
		t.Fatal("a function's picture known before it ran")
	}
	mediaDef(t, engine, "a")
	if u := read()["ogrod"]; len(u) != 1 || u[0]["dashboard"] != "a" || u[0]["widget"] != "i2" {
		t.Fatalf("a function's picture after the definition: %v", u)
	}
}

// For a remote viewer only remote dashboards count, without their widgets marked remote = false.
func TestDashboardMedia_RemoteUses(t *testing.T) {
	engine := newMediaEngine(t, `
		Dashboard.new('r'):remote():theme({ wallpaper = 'media:tlo' })
			:section('A'):image('i1', 'S', 'media:salon'):image('i2', 'P', 'media:plan', { remote = false })
			:image('i3', 'F', function() return 'media:ogrod' end)
			:image('i4', 'G', function() return 'media:garaz' end, { remote = false })
			:build()
		Dashboard.new('h'):section('B'):image('x', 'K', 'media:kuchnia'):build()`)
	mediaDef(t, engine, "r")
	read := func(call string) map[string][]map[string]string {
		out := mustExec(t, engine, "return "+call)
		var m map[string][]map[string]string
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return m
	}
	house := read(`Dashboard.API.media()`)
	for _, n := range []string{"tlo", "salon", "plan", "ogrod", "garaz", "kuchnia"} {
		if len(house[n]) != 1 {
			t.Errorf("house: %s %v", n, house[n])
		}
	}
	remote := read(`Dashboard.API.media("member")`)
	for _, n := range []string{"tlo", "salon", "ogrod"} {
		if len(remote[n]) != 1 || remote[n][0]["dashboard"] != "r" {
			t.Errorf("remote: %s %v", n, remote[n])
		}
	}
	for _, n := range []string{"plan", "garaz", "kuchnia"} {
		if _, ok := remote[n]; ok {
			t.Errorf("remote viewer gets %s: %v", n, remote[n])
		}
	}
}

// Remote uses tell widgets by id: a hidden widget cannot share its id with a shown one. A
// widget without an id does not stop the definition.
func TestDashboardMedia_RemoteSharedIDs(t *testing.T) {
	engine := newMediaEngine(t, `
		OK, ERR = pcall(function()
			Dashboard.new('r'):remote()
				:section('A'):image('w', 'Tajne', function() return 'media:tajne' end, { remote = false })
				:section('B'):status('w', 'Stan', 'key', function() return 1 end)
				:build()
		end)`)
	if out := mustExec(t, engine, `return tostring(OK) .. ' ' .. tostring(ERR)`); !strings.Contains(out, "Duplicate widget ID") {
		t.Errorf("a shared id was taken: %s", out)
	}
	mustExec(t, engine, `Dashboard._mediaUrl('media:a', 'r', nil)`)
	if out := mustExec(t, engine, `return Dashboard.API.media()`); !strings.Contains(out, `"a"`) {
		t.Errorf("a place without an id: %s", out)
	}
}

// Missing names a function keeps changing log at most 200 lines, then one more, until a reload.
func TestDashboardMedia_LoggedNamesCapped(t *testing.T) {
	engine := newMediaEngine(t, `
		WARNED = {}
		Logger.getShared = function() return { warn = function(_, fmt) WARNED[#WARNED + 1] = fmt end } end
		for i = 1, 300 do Dashboard._mediaUrl('media:brak' .. i, 'm', 'fn') end
		Dashboard._mediaUrl('media:brak1', 'm', 'fn')`)
	out := mustExec(t, engine, `return #WARNED .. ' ' .. WARNED[#WARNED] .. ' ' .. Dashboard._mediaLogged['#']`)
	if !strings.HasPrefix(out, "201 [DASHBOARD] more missing media names") || !strings.HasSuffix(out, " 201") {
		t.Fatalf("logged %q", out)
	}
}
