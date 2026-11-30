package lua

import (
	"testing"

	"github.com/Domktorymysli/vclu/pkg/plugins"
)

const wizardActionsInit = `
local p = Plugin:new("zakupy", {})
p:onInit(function(cfg)
    __seen_actions = tostring(cfg._actions)
    __seen_dashboards = tostring(cfg._dashboards)
    __seen_key = cfg.key
end)
p:action("list", function() return "a, b" end)
p:action("add", function(a) return a.item end)
p:action("clear_all", function() return "cleared" end)
return p
`

// The wizard's actions step: the plugin does not get it in its config, and the block it
// writes grants the cloud exactly what was chosen.
func TestPluginWizardActionsStep(t *testing.T) {
	load := func() (*LuaEngine, *plugins.Loader) {
		t.Helper()
		dir := t.TempDir()
		loader := installTestPlugin(t, dir, "@jan/zakupy", map[string]interface{}{"api": 2, "actions": []any{
			map[string]any{"name": "list", "description": "Lista"},
			map[string]any{"name": "add", "description": "Dodaj", "params": map[string]any{"item": map[string]any{"type": "string", "required": true}}},
			map[string]any{"name": "clear_all", "description": "Wyczyść", "confirm": true},
		}}, wizardActionsInit, false)
		engine := apiEngine(t, loader, dir)
		cfg := map[string]any{"key": "kept",
			plugins.ActionsKey:    map[string]any{"*": map[string]any{"remote": true}},
			plugins.DashboardsKey: map[string]any{}}
		if err := loader.LoadPlugin("@jan/zakupy", cfg); err != nil {
			t.Fatal(err)
		}
		return engine, loader
	}
	engine, loader := load()
	env := `PluginSandbox.sandboxes["@jan/zakupy"].environment`
	mustLua(t, engine, env+`.__seen_key`, "kept")
	mustLua(t, engine, env+`.__seen_actions`, "nil")
	mustLua(t, engine, env+`.__seen_dashboards`, "nil")

	declared, err := loader.Actions("@jan/zakupy")
	if err != nil || len(declared) != 3 {
		t.Fatalf("declared: %v %v", declared, err)
	}
	mustLua(t, engine, `PluginSandbox:remoteActions()`, "[]")
	for what, c := range map[string]struct {
		access map[string]plugins.ActionAccess
		want   string
	}{
		"all but one": {map[string]plugins.ActionAccess{"*": {Remote: true}, "list": {Remote: true},
			"add": {Remote: true, Roles: []string{"domownicy"}}, "clear_all": {Remote: false}}, "add:domownicy,list:"},
		"names": {map[string]plugins.ActionAccess{"add": {Remote: true},
			"clear_all": {Remote: true, Roles: []string{"admin", "rodzice"}}}, "add:,clear_all:admin+rodzice"},
		"all": {map[string]plugins.ActionAccess{"*": {Remote: true}, "list": {Remote: true}, "add": {Remote: true},
			"clear_all": {Remote: true}}, "add:,clear_all:,list:"},
	} {
		engine, _ := load() // grants live until a Lua reload
		code := plugins.ActionAccessCode("@jan/zakupy", declared, c.access)
		if e := module(t, engine, code); e != "" {
			t.Fatalf("%s: %s\n%s", what, e, code)
		}
		if got := grantedActions(t, engine); got != c.want {
			t.Errorf("%s: %s, want %s\n%s", what, got, c.want, code)
		}
	}
}
