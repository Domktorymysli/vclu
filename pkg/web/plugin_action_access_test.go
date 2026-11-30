package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// A plugin that declares a dashboard and actions, "add" allowed, "clear_all" waiting.
func actionWizardServer(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := dashWizardServer(t)
	pj := filepath.Join(dir, "plugins", "jan--clu", "1.0.0", "plugin.json")
	if err := os.WriteFile(pj, []byte(`{"id": "clu", "version": "1.0.0", "api": 2, "permissions": {},
		"dashboards": [{"id": "lista", "name": "Zakupy"}],
		"actions": [{"name": "list", "description": "Lista"}, {"name": "add", "description": {"pl": "Dodaj", "en": "Add"}},
			{"name": "clear_all", "description": "Wyczyść", "confirm": true}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	err := config.UpdateMasterConfig(dir, func(mc *config.VCLUConfig) error {
		mc.Plugins.Installed[0].Grants = &config.PluginGrants{Actions: &[]string{"list", "add"}, ConfirmedActions: &[]string{}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestPluginsAPIFormActionsStep(t *testing.T) {
	s, dir := actionWizardServer(t)
	code, out := wizardCall(t, s, http.MethodGet, "", s.handlePluginsAPIForm)
	if code != http.StatusOK || out["dashboards"] == nil {
		t.Fatalf("form: %d %v", code, out)
	}
	list, _ := out["actions"].([]any)
	if len(list) != 3 {
		t.Fatalf("actions: %v", out["actions"])
	}
	for i, want := range []string{"list:false:false", "add:false:false", "clear_all:true:true"} {
		a := list[i].(map[string]any)
		got := a["name"].(string) + ":" + map[bool]string{true: "true", false: "false"}[a["confirm"] == true] + ":" +
			map[bool]string{true: "true", false: "false"}[a["waiting"] == true]
		if got != want {
			t.Errorf("action %d: %v, want %s", i, a, want)
		}
	}
	access := out["actionAccess"].(map[string]any)
	if len(access) != 4 || access["*"].(map[string]any)["remote"] != false || access["add"].(map[string]any)["remote"] != false {
		t.Fatalf("defaults: %v", access)
	}

	// field errors come back by field, nothing is saved
	code, out = wizardCall(t, s, http.MethodPost, `{"actions": {"add": {"remote": true, "roles": ["a b"]}}}`, s.handlePluginsAPISaveForm)
	if code != http.StatusBadRequest || out["fields"].(map[string]any)["add.roles"] == nil {
		t.Fatalf("bad role: %d %v", code, out)
	}
	for what, body := range map[string]string{
		"with dashboards": `{"actions": {"add": {"remote": true}}, "dashboards": {"lista": {"auth": "session"}}}`,
		"with settings":   `{"actions": {"add": {"remote": true}}, "settings": {}}`,
		"undeclared":      `{"actions": {"drop": {"remote": true}}}`,
		"unknown key":     `{"actions": {"add": {"remote": true, "lua": "x"}}}`,
		"star roles":      `{"actions": {"*": {"remote": true, "roles": ["a"]}}}`,
	} {
		if code, out := wizardCall(t, s, http.MethodPost, body, s.handlePluginsAPISaveForm); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", what, code, out)
		}
	}
	if entry, _ := installedEntry(dir, "@jan/clu"); entry.Config[plugins.ActionsKey] != nil {
		t.Fatalf("a refused step was saved: %v", entry.Config)
	}

	// nothing chosen: the code step has the dashboards' block only
	_, out = wizardCall(t, s, http.MethodGet, "", s.handlePluginsAPIModuleCode)
	if p := out["proposed"].(string); strings.Contains(p, ":action(") || !strings.Contains(p, `clu:dashboard("lista")`) {
		t.Fatalf("nothing chosen:\n%s", p)
	}

	body, _ := json.Marshal(map[string]any{"actions": map[string]any{
		"*": map[string]any{"remote": true}, "list": map[string]any{"remote": true},
		"add":       map[string]any{"remote": true, "roles": "domownicy, Gosia"},
		"clear_all": map[string]any{"remote": false, "roles": []string{"admin"}}}})
	if code, out := wizardCall(t, s, http.MethodPost, string(body), s.handlePluginsAPISaveForm); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, out)
	}
	entry, _ := installedEntry(dir, "@jan/clu")
	if entry.Config["agentKey"] != "kept" || entry.Config[plugins.ActionsKey] == nil {
		t.Fatalf("config: %v", entry.Config)
	}
	// saving one action keeps the others as saved
	if code, out := wizardCall(t, s, http.MethodPost, `{"actions": {"list": {"remote": true}}}`, s.handlePluginsAPISaveForm); code != http.StatusOK {
		t.Fatalf("save one: %d %v", code, out)
	}

	// the code step: after the dashboards' block, "*" first, then what differs from it
	code, out = wizardCall(t, s, http.MethodGet, "", s.handlePluginsAPIModuleCode)
	if code != http.StatusOK {
		t.Fatalf("module code: %d %v", code, out)
	}
	proposed := out["proposed"].(string)
	want := `local clu = Plugin.getPlugin("@jan/clu")
if clu then
    clu:action("*"):remote()
    clu:action("add"):remote():roles("domownicy", "gosia")
    clu:action("clear_all"):remote(false)
end
`
	at, dash := strings.Index(proposed, want), strings.Index(proposed, `clu:dashboard("lista")`)
	if at < 0 || dash < 0 || dash > at || !strings.Contains(proposed, "-- Akcje pluginu z chmury") {
		t.Fatalf("proposed:\n%s", proposed)
	}
	if code, out := wizardCall(t, s, http.MethodPost, `{"hash": "`+out["hash"].(string)+`"}`, s.handlePluginsAPIWriteModuleCode); code != http.StatusOK {
		t.Fatalf("write: %d %v", code, out)
	}
	if got, _ := plugins.ReadModuleCode(dir, "@jan/clu"); got != proposed {
		t.Fatalf("written:\n%s", got)
	}

	// the form shows the saved step again
	_, out = wizardCall(t, s, http.MethodGet, "", s.handlePluginsAPIForm)
	access = out["actionAccess"].(map[string]any)
	if access["*"].(map[string]any)["remote"] != true || access["clear_all"].(map[string]any)["remote"] != false ||
		len(access["add"].(map[string]any)["roles"].([]any)) != 2 {
		t.Fatalf("saved step: %v", access)
	}
}

// A plugin with a form and actions: the saved actions step is not a setting and saving the
// settings keeps it.
func TestPluginsAPIFormActionsNextToForm(t *testing.T) {
	s, dir := wizardServer(t, nil)
	pj := filepath.Join(dir, "plugins", "jan--clu", "1.0.0", "plugin.json")
	_ = os.WriteFile(pj, []byte(`{"id": "clu", "version": "1.0.0", "api": 2, "permissions": {}, "form": "form.json",
		"actions": [{"name": "add", "description": "Dodaj"}]}`), 0o644)
	if code, out := wizardCall(t, s, http.MethodPost, `{"actions": {"add": {"remote": true}}}`, s.handlePluginsAPISaveForm); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, out)
	}
	if code, out := wizardCall(t, s, http.MethodPost, `{"settings": {"ip": "10.0.0.5"}}`, s.handlePluginsAPISaveForm); code != http.StatusOK {
		t.Fatalf("settings: %d %v", code, out)
	}
	entry, _ := installedEntry(dir, "@jan/clu")
	if entry.Config[plugins.ActionsKey] == nil {
		t.Fatalf("saving settings dropped the actions step: %v", entry.Config)
	}
	_, out := wizardCall(t, s, http.MethodGet, "", s.handlePluginsAPIForm)
	if _, leaked := out["settings"].(map[string]any)[plugins.ActionsKey]; leaked || out["actions"] == nil || out["dashboards"] != nil {
		t.Fatalf("form: %v", out)
	}
	// a plugin without actions has no step to save
	_ = os.WriteFile(pj, []byte(`{"id": "clu", "version": "1.0.0", "api": 2, "permissions": {}, "form": "form.json"}`), 0o644)
	if code, _ := wizardCall(t, s, http.MethodPost, `{"actions": {}}`, s.handlePluginsAPISaveForm); code != http.StatusUnprocessableEntity {
		t.Errorf("no actions: %d", code)
	}
}
