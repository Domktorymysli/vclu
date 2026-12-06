package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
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
		"inversion preset":  `{"settings": {"a": {"type": "object", "bind": "x", "preset": "percent_inv"}}}`,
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
		"readonly with bind": `{"settings": {}, "devices": {"fields": {"a": {"type": "object", "bind": "x", "readonly": true}}}}`,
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

// The loader hands the core only the links the user confirmed and the form still makes so.
func TestLoaderSetsLinks(t *testing.T) {
	exec := &recordingExecutor{}
	l := &Loader{luaExecutor: exec}
	dir := t.TempDir()
	writeFile(t, dir, "plugin.json", `{"id": "x", "version": "1.0.0", "form": "form.json"}`)
	writeFile(t, dir, "form.json", linkForm)
	cfg := map[string]any{"mirror": "vclu:temp", "from": "CLU1.DIM1",
		"devices": []any{map[string]any{"id": "a", "relay": 1.0, "lamp": "CLU1.DOU1"}}}
	stored := []Link{{Field: "mirror", Object: "temp", Target: "vclu:temp"},
		{Field: "lamp", Row: 1, Object: "relay_a_1", Target: "CLU1.DOU1", Preset: "onoff"}}
	l.setLinks("@jan/x", dir, cfg, stored)
	// the core gets the field's object types to check a replaced home object against
	if len(exec.scripts) != 1 || !strings.Contains(exec.scripts[0], `PluginBindings:set("@jan/x"`) ||
		!strings.Contains(exec.scripts[0], `\"object\":\"temp\"`) || strings.Contains(exec.scripts[0], "CLU1.DIM1") ||
		!strings.Contains(exec.scripts[0], `\"preset\":\"onoff\",\"objectTypes\":[\"DOUT\"]`) {
		t.Fatalf("scripts: %q", exec.scripts)
	}
	exec.scripts = nil
	l.setLinks("@jan/x", dir, cfg, nil)
	if len(exec.scripts) != 1 || !strings.Contains(exec.scripts[0], `JSON:decode("[]")`) {
		t.Fatalf("nothing confirmed applies none: %q", exec.scripts)
	}
}

// What a form makes of a config against what the user confirmed: a field that got bind, a
// changed object id, preset or direction, or another target waits for the wizard; a confirmed
// link the form no longer makes is dropped; invert stays only on a numeric preset.
func TestConfirmedLinks(t *testing.T) {
	form, _ := ParseForm([]byte(linkForm))
	cfg := map[string]any{"mirror": "vclu:temp", "from": "CLU1.DIM1",
		"devices": []any{map[string]any{"id": "a", "relay": 1.0, "lamp": "CLU1.DOU1"}}}
	stored := []Link{
		{Field: "from", Object: "level", Target: "CLU1.DIM1", Preset: "percent", Direction: "to-plugin", Invert: true},
		{Field: "lamp", Row: 1, Object: "relay_a_1", Target: "CLU1.DOU1", Preset: "onoff", Invert: true},
		{Field: "gone", Object: "x", Target: "CLU1.X"},
	}
	apply, waiting, dropped := ConfirmedLinks(form, cfg, stored)
	got := func(ls []Link) string {
		var out []string
		for _, l := range ls {
			out = append(out, l.Where()+"="+l.Object+fmt.Sprint(l.Invert))
		}
		return strings.Join(out, ",")
	}
	if got(apply) != "from=leveltrue,device 1: lamp=relay_a_1false" || got(waiting) != "mirror=tempfalse" || got(dropped) != "gone=xfalse" {
		t.Fatalf("apply %s | waiting %s | dropped %s", got(apply), got(waiting), got(dropped))
	}
	// the new version changes the preset: the link waits
	changed, _ := ParseForm([]byte(strings.Replace(linkForm, `"preset": "percent"`, `"preset": "fraction"`, 1)))
	if apply, waiting, _ := ConfirmedLinks(changed, cfg, stored); len(apply) != 1 || len(waiting) != 2 {
		t.Fatalf("changed preset: %v / %v", apply, waiting)
	}
}

// A save confirms the links of the steps it saves, with the user's invert; the other step
// keeps its confirmed ones; invert on onoff is refused.
func TestLinksToStore(t *testing.T) {
	form, _ := ParseForm([]byte(linkForm))
	cfg := map[string]any{"mirror": "vclu:temp", "from": "CLU1.DIM1",
		"devices": []any{map[string]any{"id": "a", "relay": 1.0, "lamp": "CLU1.DOU1"}}}
	links, err := LinksToStore(form, cfg, nil, false, true, nil)
	if err != nil || len(links) != 1 || links[0].Object != "relay_a_1" {
		t.Fatalf("devices step: %v %v", links, err)
	}
	links, err = LinksToStore(form, cfg, links, true, false, []string{"from"})
	if err != nil || len(links) != 3 || !links[0].Invert || links[0].Field != "from" || links[2].Row != 1 {
		t.Fatalf("settings step: %+v %v", links, err)
	}
	if _, err := LinksToStore(form, cfg, nil, true, true, []string{"device 1: lamp"}); err == nil {
		t.Fatal("invert on onoff accepted")
	}
}

// Discovery never fills a link's target: the user picks it.
func TestDiscoveredRowsLeaveLinksEmpty(t *testing.T) {
	form, _ := ParseForm([]byte(linkForm))
	rows, dropped := form.Devices.DiscoveredRows([]map[string]any{{"id": "a", "lamp": "CLU1.DOU1"}})
	if len(rows) != 1 || len(dropped) != 0 || rows[0]["lamp"] != nil || rows[0]["id"] != "a" {
		t.Fatalf("rows %v dropped %v", rows, dropped)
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

// The update dialog reads the new version's form: a link it makes that the user has not
// confirmed (a field that got bind) is "unconfirmed", one it no longer makes "dropped".
func TestPreviewLinksOfTheNewVersion(t *testing.T) {
	forgetHeads(t)
	newForm := `{"settings": {"mirror": {"type": "object", "bind": "temp"}, "lamp": {"type": "object", "bind": "relay"}}}`
	files := map[string]string{
		"/jan/plugins/main/plugins.json":    `{"version":1,"name":"Jan","namespace":"jan","plugins":[{"id":"foo","name":"Foo","version":"1.1.0","path":"foo"}]}`,
		"/jan/plugins/main/foo/plugin.json": `{"id":"foo","version":"1.1.0","form":"form.json","files":["init.lua","form.json"]}`,
		"/jan/plugins/main/foo/form.json":   newForm,
	}
	loader, _ := newTestLoader(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content, ok := files[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(content))
	}))
	defer ts.Close()
	loader.httpClient = &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}
	pv, err := loader.PreviewPermissions(configRepo("jan", "https://github.com/jan/plugins"), "@jan/foo")
	if err != nil || pv.Form == nil {
		t.Fatalf("preview: %+v %v", pv, err)
	}
	installed := config.InstalledPlugin{ID: "@jan/foo",
		Config: map[string]any{"mirror": "vclu:temp", "lamp": "CLU1.DOU1"},
		Links:  []Link{{Field: "mirror", Object: "temp", Target: "vclu:temp"}, {Field: "old", Object: "x", Target: "CLU1.X"}}}
	views := ViewLinks(nil, map[string]LinkSets{"@jan/foo": LinkSetsOf(pv.Form, installed)})["@jan/foo"]
	var got []string
	for _, v := range views {
		got = append(got, v.Field+"="+v.State)
	}
	if strings.Join(got, ",") != "mirror=off,lamp=unconfirmed,old=dropped" {
		t.Fatalf("views: %v", got)
	}
}
