package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/plugins"
	"github.com/gin-gonic/gin"
)

// The available list takes the category from the index, a repository without plugins.json from
// its plugin.json; none, a differently cased or an unknown one is Other.
func TestAvailablePluginCategory(t *testing.T) {
	serve := func(files map[string]string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if body, ok := files[r.URL.Path]; ok {
				_, _ = w.Write([]byte(body))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	index := serve(map[string]string{"/plugins.json": `{"namespace":"jan","plugins":[
		{"id":"solar","version":"1.0.0","category":"energy"},
		{"id":"cased","version":"1.0.0","category":"Energy"},
		{"id":"odd","version":"1.0.0","category":"weather"},
		{"id":"none","version":"1.0.0"}]}`})
	single := serve(map[string]string{"/plugin.json": `{"id":"@author/one","version":"0.1.0","category":"tools"}`})
	dir := t.TempDir()
	if err := writeTestConfig(dir, &config.VCLUConfig{Plugins: &config.VCLUPluginsConfig{Repositories: []config.PluginRepository{
		{Name: "index", URL: index.URL, Enabled: true}, {Name: "single", URL: single.URL, Enabled: true}}}}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/plugins/available", nil)
	(&Server{serverDir: dir}).handlePluginsAPIAvailable(c)
	var resp struct {
		Plugins []struct{ FullID, Namespace, Category string }
		Errors  []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || len(resp.Errors) > 0 {
		t.Fatalf("%s: %v", w.Body, err)
	}
	got := map[string]string{}
	for _, p := range resp.Plugins {
		got[p.FullID] = p.Category + " " + p.Namespace
	}
	want := map[string]string{"@jan/solar": "energy jan", "@jan/cased": "other jan", "@jan/odd": "other jan",
		"@jan/none": "other jan", "@author/one": "tools author"}
	if len(got) != len(want) {
		t.Fatalf("plugins %v", got)
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %q, want %q", id, got[id], w)
		}
	}
}

// A plugin whose form writes a module says so in the install dialog and, installed, on its card.
func TestPluginWritesModuleShown(t *testing.T) {
	repo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plugins.json":
			_, _ = w.Write([]byte(`{"namespace":"jan","plugins":[{"id":"foo","version":"1.0.0","path":"plugins/foo"}]}`))
		case "/plugins/foo/plugin.json":
			_, _ = w.Write([]byte(`{"id":"foo","version":"1.0.0","api":2,"permissions":{},"form":"form.json","files":["init.lua"]}`))
		case "/plugins/foo/form.json":
			_, _ = w.Write([]byte(`{"settings":{},"code":true}`))
		case "/plugins/foo/init.lua":
			_, _ = w.Write([]byte("return {}\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(repo.Close)
	dir := t.TempDir()
	repoCfg := config.PluginRepository{Name: "test", URL: repo.URL, Enabled: true}
	if err := writeTestConfig(dir, &config.VCLUConfig{Plugins: &config.VCLUPluginsConfig{Repositories: []config.PluginRepository{repoCfg}}}); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: dir}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/plugins/preview?id=foo&repository=test", nil)
	s.handlePluginsAPIPreview(c)
	var preview struct{ WritesModule bool }
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil || !preview.WritesModule {
		t.Errorf("preview %d %s: %v", w.Code, w.Body, err)
	}

	if err := plugins.NewLoader(dir).DownloadPlugin(repoCfg, "@jan/foo"); err != nil {
		t.Fatal(err)
	}
	views := s.installedPluginsView([]config.InstalledPlugin{{ID: "@jan/foo", Version: "1.0.0", Repository: "test"}})
	if len(views) != 1 || !views[0].WritesModule {
		t.Errorf("installed %+v", views)
	}
}
