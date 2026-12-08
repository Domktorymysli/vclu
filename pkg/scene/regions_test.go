package scene

import (
	"reflect"
	"testing"
)

func TestContract_Scene_RegionsHidden(t *testing.T) {
	tap := func(label string) string {
		return `"tap": {"action": "a", "label": "` + label + `", "area": [0, 0, 10, 10]}`
	}
	sc := sceneWith(`"symbols": {"btn": {"nodes": [{"kind": "rect", "fill": "#00000000", "tap": {"action": "press", "arg": {"p": "out"}, "label": {"p": "name"}, "state": {"bind": "$out"}}}]}},
	"nodes": [
		{"kind": "group", ` + tap("shown") + `},
		{"kind": "group", "show": {"bind": "on"}, ` + tap("hidden by show") + `},
		{"kind": "group", "opacity": {"bind": "on", "map": {"true": 1, "false": 0}}, "children": [{"kind": "rect", "fill": "#fff", ` + tap("inside a transparent group") + `}]},
		{"kind": "group", "behave": {"type": "pulse", "mode": "ring", "when": {"bind": "on"}}, ` + tap("a ring that is off") + `},
		{"kind": "rect", "fill": "#fff", "opacity": 0, ` + tap("transparent") + `},
		{"kind": "use", "symbol": "btn", "params": {"out": "q1", "name": "Wyjście Q1"}},
		{"kind": "rect", "fill": "#fff", "drag": {"bind": "set", "action": "set", "axis": "x", "track": [0, 1], "range": [0, 1], "step": 0.05, "label": {"bind": "set", "format": "Nastawa %.1f"}}}
	]`)
	if errs := Validate(sc); len(errs) > 0 {
		t.Fatal(errs)
	}
	got := Regions(sc, &Ctx{Values: map[string]any{"on": false, "set": 0.25, "q1": true}, Lang: "pl", Theme: Themes["dark"]})
	on := true
	want := []Region{
		{ID: "n/0", Kind: "tap", Label: "shown", Action: "a"},
		{ID: "n/5/0", Kind: "tap", Label: "Wyjście Q1", Action: "press", Arg: "q1", State: &on},
		{ID: "n/6", Kind: "drag", Label: "Nastawa 0,3", Action: "set", Bind: "set", Value: "0,25"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	got = Regions(sc, &Ctx{Values: map[string]any{"on": true}, Lang: "pl", Theme: Themes["dark"]})
	if len(got) != 6 {
		t.Errorf("with on = true, %d regions, want 6 (all but the transparent rect): %+v", len(got), got)
	}
}
