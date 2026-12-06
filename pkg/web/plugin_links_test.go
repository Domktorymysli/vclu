package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// linksServer: a plugin whose device rows link a relay to a home object, and a house with a
// writable DOUT and one read-only on the Access page.
func linksServer(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := wizardServer(t, nil)
	pdir := filepath.Join(dir, "plugins", "jan--clu", "1.0.0")
	form := `{"settings": {"ip": {"type": "host"}},
	  "devices": {"fields": {"id": {"type": "string", "readonly": true},
	    "lamp": {"type": "object", "bind": "relay_{id}", "preset": "onoff", "objectTypes": ["DOUT"]}}}}`
	if err := os.WriteFile(filepath.Join(pdir, "form.json"), []byte(form), 0o644); err != nil {
		t.Fatal(err)
	}
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(`
		_registry["CLU1.DOU1"] = VirtualSwitch:new("Lampa salon")
		_registry["CLU1.DOU2"] = VirtualSwitch:new("Brama")
		AccessControl.set("mqtt", "CLU1.DOU2", "readonly")`); err != nil {
		t.Fatal(err)
	}
	s.luaExecutor = engine
	return s, dir
}

// A link to a read-only target is refused on save, by its field; a writable one is saved.
func TestPluginsAPIFormRefusesReadOnlyLinkTarget(t *testing.T) {
	s, dir := linksServer(t)
	code, out := wizardCall(t, s, http.MethodPost, `{"devices": [{"id": "a", "lamp": "CLU1.DOU2"}]}`, s.handlePluginsAPISaveForm)
	fields, _ := out["fields"].(map[string]any)
	if code != http.StatusBadRequest || !strings.Contains(fields["device 1: lamp"].(string), "read-only in MQTT") {
		t.Fatalf("read-only target: %d %v", code, out)
	}
	for what, body := range map[string]string{
		"not found":       `{"devices": [{"id": "a", "lamp": "CLU1.NOPE"}]}`,
		"a plugin's path": `{"devices": [{"id": "a", "lamp": "@jan/x:relay"}]}`,
	} {
		if code, out := wizardCall(t, s, http.MethodPost, body, s.handlePluginsAPISaveForm); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", what, code, out)
		}
	}
	if code, out := wizardCall(t, s, http.MethodPost, `{"devices": [{"id": "a", "lamp": "CLU1.DOU1"}]}`, s.handlePluginsAPISaveForm); code != http.StatusOK {
		t.Fatalf("writable target: %d %v", code, out)
	}
	entry, _ := installedEntry(dir, "@jan/clu")
	if rows, _ := entry.Config["devices"].([]any); len(rows) != 1 {
		t.Fatalf("devices: %v", entry.Config["devices"])
	}
}

// The picker lists home objects with what refuses them; the card and the update dialog list
// the links with the target's name.
func TestPluginLinksListed(t *testing.T) {
	s, _ := linksServer(t)
	_, out := wizardCall(t, s, http.MethodGet, "", s.handlePluginsAPILinkTargets)
	raw, _ := json.Marshal(out["objects"])
	if !strings.Contains(string(raw), `"name":"Lampa salon","path":"CLU1.DOU1","readonly":""`) ||
		!strings.Contains(string(raw), `"path":"CLU1.DOU2","readonly":"read-only in MQTT (Access page)"`) {
		t.Fatalf("targets: %s", raw)
	}
	if code, _ := wizardCall(t, s, http.MethodPost, `{"devices": [{"id": "a", "lamp": "CLU1.DOU1"}]}`, s.handlePluginsAPISaveForm); code != http.StatusOK {
		t.Fatal(code)
	}
	mc, _ := config.ReadMasterConfig(s.serverDir)
	views := s.installedPluginsView(mc.Plugins.Installed)
	if len(views) != 1 || len(views[0].Links) != 1 {
		t.Fatalf("views: %+v", views)
	}
	l := views[0].Links[0]
	if l.Object != "relay_a" || l.Target != "CLU1.DOU1" || l.Name != "Lampa salon" || l.State != "off" {
		t.Fatalf("link: %+v", l)
	}
	links := plugins.DescribeLinks(nil, map[string][]plugins.Link{"@jan/clu": {l.Link}})
	if links["@jan/clu"][0].State != "off" || links["@jan/clu"][0].Name != "" {
		t.Fatalf("without Lua: %+v", links)
	}
}
