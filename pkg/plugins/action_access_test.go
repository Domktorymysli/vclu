package plugins

import (
	"encoding/json"
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

var declaredActions = ManifestActions{
	{Name: "list", Description: LocalText{Text: "Lista"}},
	{Name: "add", Description: LocalText{Text: "Dodaj"}},
	{Name: "clear_all", Description: LocalText{Text: "Wyczyść"}, Confirm: true},
}

func TestCheckActionAccess(t *testing.T) {
	in := map[string]json.RawMessage{
		"*":         json.RawMessage(`{"remote": true}`),
		"add":       json.RawMessage(`{"remote": true, "roles": "Domownicy, gosia,,gosia"}`),
		"clear_all": json.RawMessage(`{"remote": false, "roles": ["admin"]}`),
	}
	out, bad := CheckActionAccess(declaredActions, in)
	if bad != nil {
		t.Fatal(bad)
	}
	if !out["*"].Remote || strings.Join(out["add"].Roles, ",") != "domownicy,gosia" {
		t.Fatalf("%+v", out)
	}
	// staying home drops the roles; what was not sent is not in the answer
	if a := out["clear_all"]; a.Remote || len(a.Roles) != 0 {
		t.Fatalf("home: %+v", a)
	}
	if _, sent := out["list"]; sent {
		t.Fatalf("list was not sent: %+v", out)
	}

	for what, c := range map[string]struct{ name, body, field string }{
		"role":         {"add", `{"remote": true, "roles": ["a b"]}`, "add.roles"},
		"role type":    {"add", `{"remote": true, "roles": [1]}`, "add.roles"},
		"long role":    {"add", `{"remote": true, "roles": "` + strings.Repeat("a", 33) + `"}`, "add.roles"},
		"unknown":      {"add", `{"remote": true, "lua": "x"}`, "add"},
		"remote type":  {"add", `{"remote": "yes"}`, "add"},
		"star roles":   {"*", `{"remote": true, "roles": ["admin"]}`, "*.roles"},
		"star unknown": {"*", `{"remote": true, "pin": "1234"}`, "*"},
		"undeclared":   {"drop", `{"remote": true}`, "drop"},
		"minus":        {"-add", `{"remote": true}`, "-add"},
	} {
		_, bad := CheckActionAccess(declaredActions, map[string]json.RawMessage{c.name: json.RawMessage(c.body)})
		if bad[c.field] == "" {
			t.Errorf("%s: %v", what, bad)
		}
	}
}

func TestSavedActionAccess(t *testing.T) {
	got := SavedActionAccess(declaredActions, nil)
	if len(got) != 4 || got["*"].Remote || got["add"].Remote || got["add"].Roles == nil {
		t.Fatalf("defaults: nothing from the cloud: %+v", got)
	}
	cfg := map[string]any{ActionsKey: map[string]any{
		"*":   map[string]any{"remote": true, "roles": []any{"x"}},
		"add": map[string]any{"remote": true, "roles": []any{"gosia"}}, "gone": map[string]any{"remote": true}}}
	got = SavedActionAccess(declaredActions, cfg)
	if !got["*"].Remote || len(got["*"].Roles) != 0 || got["add"].Roles[0] != "gosia" || len(got) != 4 {
		t.Fatalf("saved: %+v", got)
	}
}

// actionCalls runs the generated block against a stub Plugin and lists the chains it made,
// "name:remote:roles" in order.
func actionCalls(t *testing.T, code string) string {
	t.Helper()
	L := lua.NewState()
	defer L.Close()
	if err := L.DoString(`
		calls = {}
		ran = false
		os = { exit = function() ran = true end }
		local p = {}
		function p:action(...)
			local c = { names = table.concat({ ... }, "+"), remote = "-", roles = "" }
			calls[#calls + 1] = c
			local b = {}
			function b:remote(on) c.remote = tostring(on ~= false); return b end
			function b:roles(...) c.roles = table.concat({ ... }, "+"); return b end
			return b
		end
		Plugin = { getPlugin = function(id) pluginId = id; return p end }`); err != nil {
		t.Fatal(err)
	}
	if err := L.DoString(code); err != nil {
		t.Fatalf("%v\n%s", err, code)
	}
	if err := L.DoString(`
		local out = {}
		for _, c in ipairs(calls) do out[#out + 1] = c.names .. ":" .. c.remote .. ":" .. c.roles end
		got = table.concat(out, ",")`); err != nil {
		t.Fatal(err)
	}
	if L.GetGlobal("ran") != lua.LFalse {
		t.Fatalf("extra code ran\n%s", code)
	}
	return L.GetGlobal("pluginId").String() + " " + L.GetGlobal("got").String()
}

func TestActionAccessCode(t *testing.T) {
	// nothing chosen: no block
	if code := ActionAccessCode("@vclu/zakupy", declaredActions, SavedActionAccess(declaredActions, nil)); code != "" {
		t.Fatalf("default:\n%s", code)
	}
	// "*" with every listed action off is still written: it stands for actions a new version adds
	off := map[string]ActionAccess{"*": {Remote: true}}
	if code := ActionAccessCode("@vclu/zakupy", declaredActions, off); !strings.Contains(code, `:action("*"):remote()`) {
		t.Fatalf("all off:\n%s", code)
	}

	// "*" first, then the actions that differ from it, in the manifest's order
	access := map[string]ActionAccess{"*": {Remote: true}, "list": {Remote: true},
		"add": {Remote: true, Roles: []string{"domownicy", `x")os.exit(`}}, "clear_all": {Remote: false}}
	code := ActionAccessCode("@vclu/zakupy", declaredActions, access)
	if !strings.HasPrefix(code, "-- Akcje pluginu z chmury (kreator pluginu)") || !strings.Contains(code, "Zmieniaj śmiało.\nlocal zakupy = Plugin.getPlugin(\"@vclu/zakupy\")\nif zakupy then\n") {
		t.Fatalf("code:\n%s", code)
	}
	want := `    zakupy:action("*"):remote()
    zakupy:action("add"):remote():roles("domownicy")
    zakupy:action("clear_all"):remote(false)
end`
	if !strings.Contains(code, want) {
		t.Fatalf("code:\n%s", code)
	}
	if got := actionCalls(t, code); got != "@vclu/zakupy *:true:,add:true:domownicy,clear_all:false:" {
		t.Fatalf("ran: %s", got)
	}

	// without "*": only what is on
	access = map[string]ActionAccess{"list": {Remote: true}, "add": {Remote: false, Roles: []string{"a"}},
		"clear_all": {Remote: true, Roles: []string{"admin", "rodzice"}}}
	if got := actionCalls(t, ActionAccessCode("@jan/end", declaredActions, access)); got != "@jan/end list:true:,clear_all:true:admin+rodzice" {
		t.Fatalf("names: %s", got)
	}

	// roles all refused (a config edited by hand) close the action instead of opening it to everyone
	access = map[string]ActionAccess{"list": {Remote: true}, "add": {Remote: true, Roles: []string{"Zła rola"}}}
	if got := actionCalls(t, ActionAccessCode("@jan/x", declaredActions, access)); got != "@jan/x list:true:" {
		t.Fatalf("bad roles, no star: %s", got)
	}
	access["*"] = ActionAccess{Remote: true}
	if got := actionCalls(t, ActionAccessCode("@jan/x", declaredActions, access)); got != "@jan/x *:true:,add:false:,clear_all:false:" {
		t.Fatalf("bad roles, star: %s", got)
	}
}

// The block, from a config edited by hand, reads back as written and runs nothing else.
func TestActionAccessCodeRoundTripsHostileConfig(t *testing.T) {
	for _, s := range hostileTexts {
		cfg := map[string]any{ActionsKey: map[string]any{
			"*":   map[string]any{"remote": true, "roles": []any{s}},
			"add": map[string]any{"remote": true, "roles": []any{s, "ok", "a-b"}},
			s:     map[string]any{"remote": true},
		}}
		code := ActionAccessCode("@jan/do-it", declaredActions, SavedActionAccess(declaredActions, cfg))
		if got := actionCalls(t, code); got != "@jan/do-it *:true:,list:false:,add:true:ok+a-b,clear_all:false:" {
			t.Errorf("%q: %s\n%s", s, got, code)
		}
	}
}
