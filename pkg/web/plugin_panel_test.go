package web

import (
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/i18n"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// fakePanelPlugins: the loader as the panel sees it, with the plugins running now.
type fakePanelPlugins struct {
	loaded    map[string]*plugins.LoadedPlugin
	suspended map[string]bool
}

func (f *fakePanelPlugins) LoadPlugin(string, map[string]interface{}) error { return nil }
func (f *fakePanelPlugins) UnloadPlugin(id string) error                    { delete(f.loaded, id); return nil }
func (f *fakePanelPlugins) IsLoaded(id string) bool                         { return f.loaded[id] != nil }
func (f *fakePanelPlugins) IsSuspended(id string) bool                      { return f.suspended[id] }
func (f *fakePanelPlugins) Resume(id string)                                { delete(f.suspended, id) }
func (f *fakePanelPlugins) GetLoadedPlugins() map[string]*plugins.LoadedPlugin {
	out := map[string]*plugins.LoadedPlugin{}
	for k, v := range f.loaded {
		out[k] = v
	}
	return out
}

const panelPluginJSON = `{"id": "%s", "name": "Zakupy", "version": "1.2.0", "author": "Jan <b>K</b>", "api": 2,
	"permissions": {"lan": {"ports": [80]}, "mqtt": {"subscribe": ["a/#"]}},
	"dashboards": [{"id": "lista", "name": "Zakupy"}],
	"actions": [{"name": "add", "description": "Dodaj"}],
	"panel": {"name": {"pl": "Zakupy", "en": "Shopping"}, "icon": "cart", "dashboard": "lista"}}`

type panelEnv struct {
	s       *Server
	r       *gin.Engine
	ctl     *fakePanelPlugins
	engine  *lua.LuaEngine
	session string
}

func writePanelPlugin(t *testing.T, dir, ns, short, body string) plugins.PluginManifest {
	t.Helper()
	pdir := filepath.Join(dir, "plugins", ns+"--"+short, "1.2.0")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]string{"plugin.json": body, "init.lua": "return {}", ".complete": "ok"} {
		if err := os.WriteFile(filepath.Join(pdir, name), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var m plugins.PluginManifest
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func newPanelEnv(t *testing.T) *panelEnv {
	t.Helper()
	dashCache.Invalidate()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if err := i18n.Load("../../web/locales"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	m := writePanelPlugin(t, dir, "jan", "zakupy", strings.Replace(panelPluginJSON, "%s", "zakupy", 1))
	writePanelPlugin(t, dir, "ola", "spizarnia", strings.NewReplacer("%s", "spizarnia", `"Zakupy", "en": "Shopping"`, `"Spiżarnia", "en": "Pantry"`).Replace(panelPluginJSON))
	hash, _ := config.HashPassword("secret")
	if err := writeTestConfig(dir, &config.VCLUConfig{
		Auth: &config.VCLUAuthConfig{Username: "u", PasswordHash: hash},
		Plugins: &config.VCLUPluginsConfig{Installed: []config.InstalledPlugin{
			{ID: "@jan/zakupy", Version: "1.2.0", Enabled: true, Grants: &config.PluginGrants{LAN: &config.LANGrant{}}},
			{ID: "@ola/spizarnia", Version: "1.2.0", Enabled: false},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	ctl := &fakePanelPlugins{loaded: map[string]*plugins.LoadedPlugin{"@jan/zakupy": {Manifest: m, Enabled: true}}, suspended: map[string]bool{}}
	s := &Server{serverDir: dir, sessions: newSessionStore(), luaExecutor: engine, pluginController: ctl}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.SetHTMLTemplate(template.Must(template.New("").Funcs(templateFuncs()).ParseGlob("../../web/templates/*.html")))
	r.Use(s.languageMiddleware(), s.authMiddleware())
	r.GET("/integrations/*id", s.handlePluginPanel)
	r.GET("/plugins", s.handlePlugins)
	return &panelEnv{s: s, r: r, ctl: ctl, engine: engine, session: s.sessions.create()}
}

// buildDash makes dashboard id as the plugin owner would (owner "" : a module's).
func (e *panelEnv) buildDash(t *testing.T, id, owner string) {
	t.Helper()
	script := `local d = Dashboard.new('` + id + `'):name('Lista')`
	if owner != "" {
		script += `; d._plugin = '` + owner + `'`
	}
	script += `; d:section('S', 'grid'):status('s1', 'Mleko', 'cart', function() return '2' end):build()`
	if _, err := e.engine.Execute(script); err != nil {
		t.Fatal(err)
	}
}

func (e *panelEnv) get(t *testing.T, path string, logged bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if logged {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: e.session})
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return w
}

func TestPluginPanelNeedsLogin(t *testing.T) {
	e := newPanelEnv(t)
	e.buildDash(t, "zakupy_lista", "@jan/zakupy")
	w := e.get(t, "/integrations/@jan/zakupy", false)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/login" {
		t.Fatalf("without a login: %d %q", w.Code, w.Header().Get("Location"))
	}
	if publicPath("/integrations/@jan/zakupy", []string{"/login", "/static/", "/wizard", "/setup", "/api/health", "/mcp", "/d/", "/api/dashboard/", "/api/v1/", "/media/"}) {
		t.Fatal("the page is a public path")
	}
}

func TestPluginPanelPage(t *testing.T) {
	e := newPanelEnv(t)
	e.buildDash(t, "zakupy_lista", "@jan/zakupy")
	w := e.get(t, "/integrations/@jan/zakupy?lang=en", true)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	page := w.Body.String()
	for _, want := range []string{
		`<div id="dashboardApp" data-id="zakupy_lista" data-plugin="@jan/zakupy">`, `/static/js/dashboard.js`, `id="dashTexts"`,
		`data-state="running"`, `1.2.0`, `Jan &lt;b&gt;K&lt;/b&gt;`, `@jan`,
		`id="pluginPanelWaiting"`, `MQTT`, // asked for, not allowed
		`<i class="bi bi-lightning"></i> add`, // the action waits too
		`href="/plugins?plugin=%40jan%2Fzakupy&amp;open=wizard"`,
		// the sidebar entry, active, with the declared icon
		`href="/integrations/@jan/zakupy" class="nav-item nav-sub-item active" data-tooltip="Shopping"`, `bi bi-cart`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("%q missing", want)
		}
	}
	if strings.Contains(page, "<iframe") {
		t.Error("an iframe on the page")
	}
	// the disabled plugin has no entry, but its page says it is stopped
	if strings.Contains(page, "/integrations/@ola/spizarnia") {
		t.Error("a disabled plugin in the sidebar")
	}
	w = e.get(t, "/integrations/@ola/spizarnia", true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `data-state="disabled"`) ||
		!strings.Contains(w.Body.String(), `id="pluginPanelNote"`) || strings.Contains(w.Body.String(), `id="dashboardApp"`) {
		t.Errorf("disabled: %d", w.Code)
	}
	// other pages list the entry too, and the plugins page links to the page
	w = e.get(t, "/plugins", true)
	if !strings.Contains(w.Body.String(), `href="/integrations/@jan/zakupy"`) || !strings.Contains(w.Body.String(), `panelUrl: '\/integrations\/@jan\/zakupy'`) {
		t.Errorf("plugins page: no link to the panel page")
	}
}

// Enabled, not running (a load error): no entry and the page says so instead of an empty dashboard.
func TestPluginPanelStopped(t *testing.T) {
	e := newPanelEnv(t)
	e.buildDash(t, "zakupy_lista", "@jan/zakupy")
	delete(e.ctl.loaded, "@jan/zakupy")
	w := e.get(t, "/integrations/@jan/zakupy", true)
	page := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(page, `data-state="stopped"`) || strings.Contains(page, `id="dashboardApp"`) {
		t.Fatalf("stopped: %d", w.Code)
	}
	if strings.Contains(page, `href="/integrations/@jan/zakupy"`) {
		t.Error("a stopped plugin in the sidebar")
	}
	e.ctl.suspended["@jan/zakupy"] = true
	if page := e.get(t, "/integrations/@jan/zakupy", true).Body.String(); !strings.Contains(page, `data-state="suspended"`) {
		t.Error("suspended not said")
	}
}

// The page draws only a dashboard the plugin built: a module's or another plugin's with the
// same id is refused, and none is drawn before the plugin builds it.
func TestPluginPanelForeignDashboard(t *testing.T) {
	for _, tc := range []struct{ owner, note string }{
		{"", "dash_foreign"}, {"@ola/zakupy", "dash_foreign"}, {"-", "dash_missing"},
	} {
		e := newPanelEnv(t)
		if tc.owner != "-" {
			e.buildDash(t, "zakupy_lista", tc.owner)
		}
		w := e.get(t, "/integrations/@jan/zakupy?lang=en", true)
		page := w.Body.String()
		if w.Code != http.StatusOK || strings.Contains(page, `id="dashboardApp"`) || strings.Contains(page, "dashboard.js") {
			t.Errorf("owner %q: drawn (%d)", tc.owner, w.Code)
		}
		if want := i18n.Get("en", "plugins.panel."+tc.note); !strings.Contains(page, template.HTMLEscapeString(want)) {
			t.Errorf("owner %q: %q missing", tc.owner, want)
		}
	}
}

func TestPluginPanelNotFound(t *testing.T) {
	e := newPanelEnv(t)
	for _, path := range []string{"/integrations/", "/integrations/@nobody/zakupy", "/integrations/@jan/../zakupy", "/integrations/@JAN/zakupy"} {
		if w := e.get(t, path, true); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

func TestPluginPanelsSorted(t *testing.T) {
	e := newPanelEnv(t)
	mk := func(id, name, icon string) *plugins.LoadedPlugin {
		return &plugins.LoadedPlugin{Manifest: plugins.PluginManifest{ID: id, Panel: &plugins.ManifestPanel{Name: plugins.LocalText{Text: name}, Icon: icon}}}
	}
	e.ctl.loaded = map[string]*plugins.LoadedPlugin{
		"@a/zeta": mk("zeta", "zeta", "cart"), "@b/alfa": mk("alfa", "Alfa", "cart"),
		"@c/bad": mk("bad", "Bad", `cart" onmouseover="x`), "@d/none": {},
	}
	got := e.s.pluginPanels("pl")
	if len(got) != 2 || got[0].ID != "@b/alfa" || got[1].ID != "@a/zeta" {
		t.Fatalf("entries: %+v", got)
	}
}

func (e *panelEnv) runPlugin(t *testing.T, id, code string) string {
	t.Helper()
	if _, err := e.engine.Execute(`local r, err = PluginSandbox:execute("` + id + `", [==[` + code + `]==]) __pp_e = tostring(err)`); err != nil {
		t.Fatal(err)
	}
	out, _ := e.engine.Execute("__pp_e")
	return out
}

// Built through the sandbox: the plugin's own dashboard is drawn; another plugin writing the
// globals it sees changes nothing of the house's dashboards.
func TestPluginPanelSandboxDashboard(t *testing.T) {
	e := newPanelEnv(t)
	if _, err := e.engine.Execute(`PluginSandbox:create("@jan/zakupy", {api = 2, dashboards = {lista = {name = "Zakupy"}}})
		PluginSandbox:create("@ola/spizarnia", {api = 2, dashboards = {lista = {name = "S"}}})`); err != nil {
		t.Fatal(err)
	}
	e.runPlugin(t, "@ola/spizarnia", `_dashboards = {zakupy_lista = {_plugin = "@jan/zakupy"}}
		rawset(_G, "_dashboards", {zakupy_lista = {_plugin = "@jan/zakupy"}})`) // refused or its own globals
	if page := e.get(t, "/integrations/@jan/zakupy", true).Body.String(); strings.Contains(page, `id="dashboardApp"`) {
		t.Fatal("a dashboard another plugin faked is drawn")
	}
	if err := e.runPlugin(t, "@jan/zakupy", `Plugin:new("zakupy", {}):dashboard("lista"):section("A", "cart")
		:status("n", "Mleko", "cart", function() return 2 end):build()`); err != "nil" {
		t.Fatal(err)
	}
	if page := e.get(t, "/integrations/@jan/zakupy", true).Body.String(); !strings.Contains(page, `<div id="dashboardApp" data-id="zakupy_lista" data-plugin="@jan/zakupy">`) {
		t.Fatal("the plugin's own dashboard is not drawn")
	}
	// the page's renderer compares it on every reload: another dashboard taking the id is not drawn
	if def, _ := e.engine.Execute(`Dashboard.API.getDefinition("zakupy_lista")`); !strings.Contains(def, `"plugin":"@jan/zakupy"`) {
		t.Errorf("definition without its plugin: %s", def)
	}
}

// Two plugins of one short name: each page draws its own plugin's dashboard, the later installed
// plugin's under the id the loader gave it, also when that is not the one computed now.
func TestPluginPanelCollision(t *testing.T) {
	e := newPanelEnv(t)
	body := strings.Replace(panelPluginJSON, "%s", "zakupy", 1)
	m := writePanelPlugin(t, e.s.serverDir, "ola", "zakupy", body)
	if err := config.UpdateMasterConfig(e.s.serverDir, func(mc *config.VCLUConfig) error {
		mc.Plugins.Installed[0].Dashboards = map[string]string{"lista": "zakupy_lista"}
		mc.Plugins.Installed = append(mc.Plugins.Installed, config.InstalledPlugin{ID: "@ola/zakupy", Version: "1.2.0", Enabled: true})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e.ctl.loaded["@ola/zakupy"] = &plugins.LoadedPlugin{Manifest: m, Enabled: true}
	loader := plugins.NewLoader(e.s.serverDir)
	own := map[string]string{}
	for _, id := range []string{"@jan/zakupy", "@ola/zakupy"} {
		own[id] = loader.DashboardIDs(id, m.Dashboards)["lista"]
		if _, err := e.engine.Execute(`PluginSandbox:create("` + id + `", {api = 2, notify = true, dashboards = {lista = {name = "Z", real = "` + own[id] + `"}}})`); err != nil {
			t.Fatal(err)
		}
		if err := e.runPlugin(t, id, `Plugin:new("zakupy", {}):dashboard("lista"):section("A", "cart")
			:status("n", "Mleko", "cart", function() return 2 end):build()`); err != "nil" {
			t.Fatalf("%s: %s", id, err)
		}
	}
	if own["@jan/zakupy"] != "zakupy_lista" || own["@ola/zakupy"] == "zakupy_lista" {
		t.Fatalf("ids %v", own)
	}
	drawn := func(id string) {
		t.Helper()
		want := `<div id="dashboardApp" data-id="` + own[id] + `" data-plugin="` + id + `">`
		if page := e.get(t, "/integrations/"+id, true).Body.String(); !strings.Contains(page, want) {
			t.Errorf("%s: no %s", id, want)
		}
	}
	drawn("@jan/zakupy")
	drawn("@ola/zakupy")

	// the first is uninstalled: the other keeps running under its suffix until it is loaded again
	delete(e.ctl.loaded, "@jan/zakupy")
	if _, err := e.engine.Execute(`PluginSandbox:cleanup("@jan/zakupy")`); err != nil {
		t.Fatal(err)
	}
	if err := config.UpdateMasterConfig(e.s.serverDir, func(mc *config.VCLUConfig) error {
		mc.Plugins.Installed = mc.Plugins.Installed[1:]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	drawn("@ola/zakupy")
}
