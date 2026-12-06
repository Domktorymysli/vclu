package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const linkForm = `{
  "settings": {
    "mirror": {"type": "object", "bind": "temp"},
    "from":   {"type": "object", "bind": "level", "direction": "to-plugin", "preset": "percent"}
  },
  "devices": {"fields": {
    "id":    {"type": "string", "required": true, "readonly": true},
    "relay": {"type": "number", "default": 1},
    "lamp":  {"type": "object", "bind": "relay_{id}_{relay}", "preset": "onoff", "objectTypes": ["DOUT"]}
  }}
}`

// bind, preset and direction on an object field: an unknown preset or direction is for a newer
// vclu; bind only on an object field, {field} only of the row, an id of letters and _ . : -.
func TestParseFormLinkFields(t *testing.T) {
	if _, err := ParseForm([]byte(linkForm)); err != nil {
		t.Fatal(err)
	}
	for what, raw := range map[string]string{
		"unknown preset":    `{"settings": {"a": {"type": "object", "bind": "x", "preset": "kelvin"}}}`,
		"unknown direction": `{"settings": {"a": {"type": "object", "bind": "x", "direction": "both"}}}`,
	} {
		if _, err := ParseForm([]byte(raw)); !errors.Is(err, ErrNewerVclu) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for what, raw := range map[string]string{
		"bind on text":       `{"settings": {"a": {"type": "string", "bind": "x"}}}`,
		"preset alone":       `{"settings": {"a": {"type": "object", "preset": "onoff"}}}`,
		"template in a step": `{"settings": {"a": {"type": "object", "bind": "x_{b}"}, "b": {"type": "string"}}}`,
		"template elsewhere": `{"settings": {}, "devices": {"fields": {"a": {"type": "object", "bind": "x_{nope}"}}}}`,
		"template of object": `{"settings": {}, "devices": {"fields": {"a": {"type": "object", "bind": "x_{b}"}, "b": {"type": "object"}}}}`,
		"bad id":             `{"settings": {"a": {"type": "object", "bind": "a b"}}}`,
		"preset unknown key": `{"settings": {"a": {"type": "object", "bind": "x", "presets": "onoff"}}}`,
	} {
		if _, err := ParseForm([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", what)
		}
	}
}

// Links come from the saved values: settings, then each row with its {field}s filled; an empty
// object field links nothing; a home path is checked on save.
func TestFormLinks(t *testing.T) {
	form, err := ParseForm([]byte(linkForm))
	if err != nil {
		t.Fatal(err)
	}
	v, err := form.Check(map[string]any{"mirror": "vclu:temp", "from": "CLU1.DIM1"}, []map[string]any{
		{"id": "a", "lamp": "CLU1.DOU0012"},
		{"id": "b", "relay": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(v.Links)
	want := `[{"field":"from","object":"level","target":"CLU1.DIM1","preset":"percent","direction":"to-plugin"},` +
		`{"field":"mirror","object":"temp","target":"vclu:temp"},` +
		`{"field":"lamp","row":1,"object":"relay_a_1","target":"CLU1.DOU0012","preset":"onoff"}]`
	if string(got) != want {
		t.Errorf("links\n got  %s\n want %s", got, want)
	}
	if v.Links[2].Where() != "device 1: lamp" || v.Links[0].Where() != "from" {
		t.Errorf("where: %s, %s", v.Links[2].Where(), v.Links[0].Where())
	}
	for what, row := range map[string]map[string]any{
		"a plugin's path":       {"id": "a", "lamp": "@jan/x:relay"},
		"a space":               {"id": "a", "lamp": "CLU1.DOU 1"},
		"an id that is not one": {"id": "a b", "lamp": "CLU1.DOU1"},
	} {
		if _, err := form.Check(nil, []map[string]any{row}); err == nil {
			t.Errorf("%s: accepted", what)
		}
	}
	// an object field without bind keeps any text, as before
	plain, _ := ParseForm([]byte(`{"settings": {"a": {"type": "object"}}}`))
	if v, err := plain.Check(map[string]any{"a": "any text here"}, nil); err != nil || len(v.Links) != 0 {
		t.Errorf("plain object field: %v %v", v.Links, err)
	}
}

// The loader hands the links to the core after init; a plugin without them gets none.
func TestLoaderSetsLinks(t *testing.T) {
	exec := &recordingExecutor{}
	l := &Loader{luaExecutor: exec}
	dir := t.TempDir()
	writeFile(t, dir, "plugin.json", `{"id": "x", "version": "1.0.0", "form": "form.json"}`)
	writeFile(t, dir, "form.json", linkForm)
	l.setLinks("@jan/x", dir, map[string]any{"mirror": "vclu:temp"})
	if len(exec.scripts) != 1 || !strings.Contains(exec.scripts[0], `PluginBindings:set("@jan/x"`) ||
		!strings.Contains(exec.scripts[0], `\"object\":\"temp\"`) {
		t.Fatalf("scripts: %q", exec.scripts)
	}
	exec.scripts = nil
	l.setLinks("@jan/x", dir, map[string]any{"devices": []any{map[string]any{"id": "a b", "lamp": "CLU1.DOU1"}}})
	if len(exec.scripts) != 1 || !strings.Contains(exec.scripts[0], `JSON:decode("[]")`) {
		t.Fatalf("a config whose links do not check out applies none: %q", exec.scripts)
	}
}

type recordingExecutor struct{ scripts []string }

func (e *recordingExecutor) Execute(script string) (string, error) {
	e.scripts = append(e.scripts, script)
	return "", nil
}

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
