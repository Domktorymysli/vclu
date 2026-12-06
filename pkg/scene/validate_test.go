package scene

import (
	"encoding/json"
	"strings"
	"testing"
)

func scene(nodes string) map[string]any {
	return sceneWith(`"nodes": ` + nodes)
}

func sceneWith(extra string) map[string]any {
	sc, err := Parse([]byte(`{"draw": 1, "w": 100, "h": 50, ` + extra + `}`))
	if err != nil {
		panic(err)
	}
	return sc
}

func TestContract_Scene_Validate(t *testing.T) {
	for _, c := range []struct {
		name string
		sc   map[string]any
		path string // "" = valid
		msg  string
	}{
		{"valid", scene(`[{"kind": "rect", "w": 10, "h": 10, "fill": "$accent/55", "tap": {"action": "go", "label": "Go", "state": {"bind": "on"}}}]`), "", ""},
		{"valid media picture", scene(`[{"kind": "image", "href": "/media/` + strings.Repeat("ab", 32) + `.jpg", "w": 10, "h": 10}]`), "", ""},
		{"valid data URI", scene(`[{"kind": "image", "href": "data:image/png;base64,iVBORw0KGgo=", "w": 10, "h": 10}]`), "", ""},
		{"valid text with maxW", scene(`[{"kind": "text", "text": "Salon", "maxW": 60}]`), "", ""},
		{"valid drag with a value format", scene(`[{"kind": "group", "drag": {"bind": "t", "action": "set", "axis": "angle", "range": [16, 26], "label": "T", "value": "%.1f °C", "area": [0, 0, 1, 1]}}]`), "", ""},
		{"tapped shape without fill", scene(`[{"kind": "path", "d": "M0 0 L10 10", "stroke": "#fff", "tap": {"action": "go", "label": "L"}}]`), "nodes[0]", "needs a fill"},
		{"tapped arc", scene(`[{"kind": "ellipse", "rx": 5, "fill": "#fff", "arc": [0, 90], "tap": {"action": "go", "label": "L"}}]`), "nodes[0]", "an arc is no region"},
		{"broken path data", scene(`[{"kind": "path", "d": "M0 0 L10"}]`), "nodes[0].d", "a number expected"},
		{"path without M", scene(`[{"kind": "path", "d": "L10 10"}]`), "nodes[0].d", "starts with M"},
		{"bad arc flag", scene(`[{"kind": "path", "d": "M0 0 a1 1 0 2 1 5 5"}]`), "nodes[0].d", "arc flag"},
		{"SVG data URI", scene(`[{"kind": "image", "href": "data:image/svg+xml;base64,PHN2Zz4="}]`), "nodes[0].href", "media library"},
		{"maxW of zero", scene(`[{"kind": "text", "text": "a", "maxW": 0}]`), "nodes[0].maxW", "above 0"},
		{"drag value not a format", scene(`[{"kind": "group", "drag": {"bind": "t", "action": "set", "axis": "angle", "range": [0, 1], "label": "T", "value": 5, "area": [0, 0, 1, 1]}}]`), "nodes[0].drag.value", "format"},
		{"unknown key names the valid ones", scene(`[{"kind": "rect", "fil": "#fff"}]`), "nodes[0]", `unknown key "fil" (valid: cap, dash, drag, fill,`},
		{"unknown kind", scene(`[{"kind": "caustics"}]`), "nodes[0].kind", `unknown kind "caustics"`},
		{"tap without a label", scene(`[{"kind": "rect", "fill": "#fff", "tap": {"action": "go"}}]`), "nodes[0].tap.label", "screen readers"},
		{"tap with action and layer", scene(`[{"kind": "rect", "fill": "#fff", "tap": {"action": "go", "layer": "x", "label": "L"}}]`), "nodes[0].tap", "either action or layer"},
		{"tap on a text", scene(`[{"kind": "text", "text": "a", "tap": {"action": "go", "label": "L"}}]`), "nodes[0]", `unknown key "tap"`},
		{"group region without area", scene(`[{"kind": "group", "tap": {"action": "go", "label": "L"}}]`), "nodes[0].tap.area", "x, y, w, h"},
		{"drag needs a track on x", scene(`[{"kind": "rect", "fill": "#fff", "drag": {"bind": "v", "action": "set", "axis": "x", "range": [0, 1], "label": "L"}}]`), "nodes[0].drag.track", "two numbers"},
		{"drag axis", scene(`[{"kind": "rect", "fill": "#fff", "drag": {"bind": "v", "action": "set", "axis": "z", "range": [0, 1], "label": "L"}}]`), "nodes[0].drag.axis", "angle, x or y"},
		{"tap inside a school", scene(`[{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}, "children": [{"kind": "rect", "fill": "#fff", "tap": {"action": "a", "label": "L"}}]}]`), "nodes[0].children[0].tap", "inside a school"},
		{"school too large", scene(`[{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 61}}]`), "nodes[0].behave[0].count", "1 to 60"},
		{"school with rotate", scene(`[{"kind": "group", "rotate": 10, "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}}]`), "nodes[0].rotate", "places its members"},
		{"school with spin", scene(`[{"kind": "group", "behave": [{"type": "school", "bounds": [0,0,1,1], "count": 3}, {"type": "spin", "speed": 1}]}]`), "nodes[0].behave[1]", "does not turn"},
		{"school with sway", scene(`[{"kind": "group", "behave": [{"type": "sway"}, {"type": "school", "bounds": [0,0,1,1], "count": 3}]}]`), "nodes[0].behave[0]", "does not turn"},
		{"school with x", scene(`[{"kind": "group", "x": 3, "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}}]`), "nodes[0].x", "places its members"},
		{"school with y", scene(`[{"kind": "group", "y": 3, "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}}]`), "nodes[0].y", "places its members"},
		{"school with clip", scene(`[{"kind": "group", "clip": {"kind": "rect", "w": 1, "h": 1}, "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}}]`), "nodes[0].clip", "places its members"},
		{"school with wander", scene(`[{"kind": "group", "behave": [{"type": "school", "bounds": [0,0,1,1], "count": 3}, {"type": "wander", "bounds": [0,0,1,1]}]}]`), "nodes[0].behave[1]", "moves and draws"},
		{"school with emit", scene(`[{"kind": "group", "behave": [{"type": "school", "bounds": [0,0,1,1], "count": 3}, {"type": "emit", "from": [0,0,1], "rate": 1}]}]`), "nodes[0].behave[1]", "moves and draws"},
		{"school with pulse is fine", scene(`[{"kind": "group", "behave": [{"type": "school", "bounds": [0,0,1,1], "count": 3}, {"type": "pulse", "scale": [1, 1.2]}]}]`), "", ""},
		{"wander with rotate and sway is fine", scene(`[{"kind": "group", "rotate": 10, "behave": [{"type": "wander", "bounds": [0,0,1,1]}, {"type": "sway"}]}]`), "", ""},
		{"wander with x", scene(`[{"kind": "group", "x": 5, "behave": {"type": "wander", "bounds": [0,0,1,1]}}]`), "nodes[0].x", "from wander"},
		{"unknown behaviour", scene(`[{"kind": "group", "behave": [{"type": "spin", "speed": 1}, {"type": "orbit"}]}]`), "nodes[0].behave[1].type", `unknown behaviour "orbit"`},
		{"unknown token", scene(`[{"kind": "rect", "fill": "$primary"}]`), "nodes[0].fill", `unknown theme token "primary"`},
		{"no colour", scene(`[{"kind": "rect", "fill": "red"}]`), "nodes[0].fill", "no colour"},
		{"gradient stop", scene(`[{"kind": "rect", "fill": {"linear": [0,0,0,1], "stops": [[0, "#fff"], [1, "blue"]]}}]`), "nodes[0].fill.stops[1]", "no colour"},
		{"unknown icon", scene(`[{"kind": "icon", "name": "rocket"}]`), "nodes[0].name", `unknown icon "rocket"`},
		{"unknown icon in a binding", scene(`[{"kind": "icon", "name": {"bind": "l", "map": {"true": "lock", "false": "rocket"}}}]`), "nodes[0].name", `unknown icon "rocket"`},
		{"binding with map and range", scene(`[{"kind": "rect", "x": {"bind": "v", "map": {}, "range": [0, 1]}}]`), "nodes[0].x", "one of map, range and format"},
		{"to without range", scene(`[{"kind": "rect", "x": {"bind": "v", "to": [0, 1]}}]`), "nodes[0].x.to", "only with range"},
		{"parameter outside a symbol", scene(`[{"kind": "text", "text": {"p": "label"}}]`), "nodes[0].text", "only inside a symbol"},
		{"parameter variable outside a symbol", scene(`[{"kind": "rect", "x": {"bind": "$state"}}]`), "nodes[0].x.bind", "only inside a symbol"},
		{"unknown symbol", scene(`[{"kind": "use", "symbol": "mcb"}]`), "nodes[0].symbol", `unknown symbol "mcb"`},
		{"symbol inside a symbol", sceneWith(`"symbols": {"a": {"nodes": [{"kind": "use", "symbol": "a"}]}}, "nodes": []`), "symbols.a.nodes[0]", "cannot use another symbol"},
		{"image from elsewhere", scene(`[{"kind": "image", "href": "https://example.com/a.png"}]`), "nodes[0].href", "media library"},
		{"image path up", scene(`[{"kind": "image", "href": "/media/../etc"}]`), "nodes[0].href", "media library"},
		{"bare %f", scene(`[{"kind": "text", "text": {"bind": "t", "format": "%f °C"}}]`), "nodes[0].text.format", "precision"},
		{"newer draw", sceneWith(`"draw": 2, "nodes": []`), "draw", "from 1 to 1"},
		{"clip kind", scene(`[{"kind": "group", "clip": {"kind": "text"}}]`), "nodes[0].clip", "rect, an ellipse or a path"},
		{"no size", sceneWith(`"w": 0, "nodes": []`), "w", "above 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			errs := Validate(c.sc)
			if c.path == "" {
				for _, e := range errs {
					t.Error(e)
				}
				return
			}
			for _, e := range errs {
				if e.(Error).Path == c.path && strings.Contains(e.Error(), c.msg) {
					return
				}
			}
			t.Errorf("want %s: ...%s..., got %v", c.path, c.msg, errs)
		})
	}
}

func TestContract_Scene_Limits(t *testing.T) {
	nodes := make([]map[string]any, MaxNodes+1)
	for i := range nodes {
		nodes[i] = map[string]any{"kind": "rect"}
	}
	data, _ := json.Marshal(map[string]any{"draw": 1, "w": 1, "h": 1, "nodes": nodes})
	sc, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if errs := Validate(sc); len(errs) != 1 || !strings.Contains(errs[0].Error(), "at most 2000") {
		t.Errorf("too many nodes: %v", errs)
	}
	deep := `{"kind": "rect"}`
	for range MaxDepth + 1 {
		deep = `{"kind": "group", "children": [` + deep + `]}`
	}
	if errs := Validate(scene(`[` + deep + `]`)); len(errs) == 0 || !strings.Contains(errs[0].Error(), "deeper") {
		t.Errorf("too deep: %v", errs)
	}
	if _, err := Parse(make([]byte, MaxSceneJSON+1)); err == nil {
		t.Error("Parse took a scene over the size limit")
	}
}
