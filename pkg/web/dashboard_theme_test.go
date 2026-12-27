package web

import (
	"html/template"
	"net/http"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

// :theme(fn) (#512): every page and definition, on the panel, the LAN listener and the tunnel,
// has the theme of now, with no Lua reload; the colours it gives are checked as a table's.
const dashThemeFnSetup = `
	_dashboards = {}
	TH = { night = false, mode = 'ok' }
	Dashboard.new('mode'):name('Tryb'):remote()
		:theme(function()
			if TH.mode == 'error' then error('broken') end
			if TH.mode == 'bad' then return { background = 'url(https://x.example/a.png)', accent = '#ff9500;}body{', wallpaper = '//evil.example/x.jpg' } end
			return TH.night and { background = '#10141A', wallpaper = '/static/night.jpg' }
				or { background = '#F2F5F8', wallpaper = '/static/day.jpg' }
		end)
		:section('S', 'grid'):status('s', 'S', 'x', function() return 1 end)
		:build()
	Dashboard.new('tbl'):name('Stały'):remote():theme({ background = '#101418' }):section('S', 'grid'):build()
`

type themeRig struct {
	engine *lua.LuaEngine
	panel  *gin.Engine
	tunnel http.Handler
	lan    http.Handler
	token  string
}

func newThemeRig(t *testing.T) *themeRig {
	t.Helper()
	dashCache.Invalidate()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(dashThemeFnSetup); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	funcs := templateFuncs()
	funcs["t"] = func(lang, key string) string { return key }
	panel := gin.New()
	panel.SetHTMLTemplate(template.Must(template.New("").Funcs(funcs).ParseGlob("../../web/templates/*.html")))
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine,
		calendarLimiter: newCalendarLimiter(), live: newLiveFeeds(), router: panel}
	t.Cleanup(s.live.shutdown)
	panel.GET("/d/:id", s.handleDashboardPage)
	panel.GET("/api/dashboard/:id", s.handleAPIDashboardDef)
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	g, err := s.local.Issue("cloud:12", install12)
	if err != nil {
		t.Fatal(err)
	}
	s.local.SetMembers(members(1, "member", install12))
	return &themeRig{engine: engine, panel: panel, tunnel: s.TunnelHandler(), lan: s.LocalHandler(), token: g.Token}
}

// get answers path on the panel, the LAN listener and the tunnel, by name
func (rig *themeRig) get(t *testing.T, path string) map[string]tunnelResp {
	t.Helper()
	lan := (&remoteWaysRig{lan: rig.lan, token: rig.token}).onLAN("GET", path, "")
	return map[string]tunnelResp{"panel": do(rig.panel, "GET", path, "", ""), "lan": lan, "tunnel": do(rig.tunnel, "GET", path, "member", "")}
}

func defTheme(r tunnelResp) map[string]any {
	th, _ := r.body["theme"].(map[string]any)
	return th
}

func TestDashboardThemeFunctionServed(t *testing.T) {
	rig := newThemeRig(t)
	check := func(step, bg, wallpaper string) {
		t.Helper()
		for way, r := range rig.get(t, "/d/mode") {
			if r.code != http.StatusOK {
				t.Fatalf("%s %s: page %d %s", step, way, r.code, r.raw)
			}
			if bg != "" && !strings.Contains(r.raw, "--dash-bg:"+bg+";") || bg == "" && strings.Contains(r.raw, "--dash-bg") {
				t.Errorf("%s %s: page CSS without --dash-bg %q", step, way, bg)
			}
			if wallpaper != "" && !strings.Contains(r.raw, `--dash-wallpaper:url("`+wallpaper+`")`) || wallpaper == "" && strings.Contains(r.raw, "--dash-wallpaper") {
				t.Errorf("%s %s: page CSS without wallpaper %q", step, way, wallpaper)
			}
		}
		// twice: a definition read before the change is not served again
		for i := 0; i < 2; i++ {
			for way, r := range rig.get(t, "/api/dashboard/mode") {
				th := defTheme(r)
				if r.code != http.StatusOK || bg != "" && th["background"] != bg || bg == "" && th != nil {
					t.Errorf("%s %s: definition %d theme %v, want background %q", step, way, r.code, th, bg)
				}
			}
		}
	}
	check("day", "#F2F5F8", "/static/day.jpg")
	if _, err := rig.engine.Execute(`TH.night = true`); err != nil {
		t.Fatal(err)
	}
	check("night", "#10141A", "/static/night.jpg")

	// an error: the page opens without a theme
	if _, err := rig.engine.Execute(`TH.mode = 'error'`); err != nil {
		t.Fatal(err)
	}
	check("error", "", "")

	// what the function gives goes through the table form's checks
	if _, err := rig.engine.Execute(`TH.mode = 'bad'`); err != nil {
		t.Fatal(err)
	}
	for way, r := range rig.get(t, "/d/mode") {
		if r.code != http.StatusOK || strings.Contains(r.raw, "--dash-") || strings.Contains(r.raw, "evil.example") {
			t.Errorf("bad %s: %d, the page took a refused value: %s", way, r.code, cssOf(r.raw))
		}
	}
}

// A table theme is as before, its definition kept between requests.
func TestDashboardThemeTableServed(t *testing.T) {
	rig := newThemeRig(t)
	for way, r := range rig.get(t, "/d/tbl") {
		if r.code != http.StatusOK || !strings.Contains(r.raw, "<style>:root{--dash-bg:#101418;}</style>") {
			t.Errorf("%s: %d %s", way, r.code, cssOf(r.raw))
		}
	}
	if r := do(rig.panel, "GET", "/api/dashboard/tbl", "", ""); defTheme(r)["background"] != "#101418" {
		t.Fatalf("definition %v", r.body)
	}
	if _, ok := dashCache.getDef("tbl"); !ok {
		t.Error("a table theme's definition is not cached")
	}
	if _, ok := dashCache.getDef("mode"); ok {
		t.Error("a function theme's definition is cached")
	}
}

// cssOf is the page's theme style element, for messages
func cssOf(page string) string {
	i := strings.Index(page, "<style>:root")
	if i < 0 {
		return "(no theme style)"
	}
	j := strings.Index(page[i:], "</style>")
	if j < 0 {
		return page[i:]
	}
	return page[i : i+j]
}
