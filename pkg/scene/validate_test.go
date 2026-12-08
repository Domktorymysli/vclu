package scene

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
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

type validateCase struct {
	name string
	sc   map[string]any
	path string // "" = valid
	msg  string
	code string // "" = the client skips the problem and draws the rest
}

// nest wraps node in groups n deep.
func nest(node string, n int) string {
	for range n {
		node = `{"kind": "group", "children": [` + node + `]}`
	}
	return node
}

func validateCases() []validateCase {
	tooDeep := "nodes[0]" + strings.Repeat(".children[0]", MaxDepth)
	return []validateCase{
		{"valid", scene(`[{"kind": "rect", "w": 10, "h": 10, "fill": "$accent/55", "tap": {"action": "go", "label": "Go", "state": {"bind": "on"}}}]`), "", "", ""},
		{"valid media picture", scene(`[{"kind": "image", "href": "/media/` + strings.Repeat("ab", 32) + `.jpg", "w": 10, "h": 10}]`), "", "", ""},
		{"valid data URI", scene(`[{"kind": "image", "href": "data:image/png;base64,iVBORw0KGgo=", "w": 10, "h": 10}]`), "", "", ""},
		{"valid text with maxW", scene(`[{"kind": "text", "text": "Salon", "maxW": 60}]`), "", "", ""},
		{"valid drag with a value format", scene(`[{"kind": "group", "drag": {"bind": "t", "action": "set", "axis": "angle", "range": [16, 26], "label": "T", "value": "%.1f °C", "area": [0, 0, 1, 1]}}]`), "", "", ""},
		{"tapped shape without fill", scene(`[{"kind": "path", "d": "M0 0 L10 10", "stroke": "#fff", "tap": {"action": "go", "label": "L"}}]`), "nodes[0]", "needs a fill", ""},
		{"tapped arc", scene(`[{"kind": "ellipse", "rx": 5, "fill": "#fff", "arc": [0, 90], "tap": {"action": "go", "label": "L"}}]`), "nodes[0]", "an arc is no region", ""},
		{"broken path data", scene(`[{"kind": "path", "d": "M0 0 L10"}]`), "nodes[0].d", "a number expected", ""},
		{"path without M", scene(`[{"kind": "path", "d": "L10 10"}]`), "nodes[0].d", "starts with M", ""},
		{"bad arc flag", scene(`[{"kind": "path", "d": "M0 0 a1 1 0 2 1 5 5"}]`), "nodes[0].d", "arc flag", ""},
		{"SVG data URI", scene(`[{"kind": "image", "href": "data:image/svg+xml;base64,PHN2Zz4="}]`), "nodes[0].href", "media library", ""},
		{"maxW of zero", scene(`[{"kind": "text", "text": "a", "maxW": 0}]`), "nodes[0].maxW", "above 0", ""},
		{"drag value not a format", scene(`[{"kind": "group", "drag": {"bind": "t", "action": "set", "axis": "angle", "range": [0, 1], "label": "T", "value": 5, "area": [0, 0, 1, 1]}}]`), "nodes[0].drag.value", "format", ""},
		{"unknown key names the valid ones", scene(`[{"kind": "rect", "fil": "#fff"}]`), "nodes[0]", `unknown key "fil" (valid: cap, dash, drag, fill,`, ""},
		{"unknown kind", scene(`[{"kind": "caustics"}]`), "nodes[0].kind", `unknown kind "caustics"`, ""},
		{"tap without a label", scene(`[{"kind": "rect", "fill": "#fff", "tap": {"action": "go"}}]`), "nodes[0].tap.label", "screen readers", ""},
		{"tap with action and layer", scene(`[{"kind": "rect", "fill": "#fff", "tap": {"action": "go", "layer": "x", "label": "L"}}]`), "nodes[0].tap", "either action or layer", ""},
		{"tap on a text", scene(`[{"kind": "text", "text": "a", "tap": {"action": "go", "label": "L"}}]`), "nodes[0]", `unknown key "tap"`, ""},
		{"group region without area", scene(`[{"kind": "group", "tap": {"action": "go", "label": "L"}}]`), "nodes[0].tap.area", "x, y, w, h", ""},
		{"drag needs a track on x", scene(`[{"kind": "rect", "fill": "#fff", "drag": {"bind": "v", "action": "set", "axis": "x", "range": [0, 1], "label": "L"}}]`), "nodes[0].drag.track", "two numbers", ""},
		{"drag axis", scene(`[{"kind": "rect", "fill": "#fff", "drag": {"bind": "v", "action": "set", "axis": "z", "range": [0, 1], "label": "L"}}]`), "nodes[0].drag.axis", "angle, x or y", ""},
		{"tap inside a school", scene(`[{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}, "children": [{"kind": "rect", "fill": "#fff", "tap": {"action": "a", "label": "L"}}]}]`), "nodes[0].children[0].tap", "inside a school", ""},
		{"school too large", scene(`[{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 61}}]`), "nodes[0].behave[0].count", "1 to 60", CodeSchoolTooBig},
		{"school with rotate", scene(`[{"kind": "group", "rotate": 10, "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}}]`), "nodes[0].rotate", "places its members", ""},
		{"school with spin", scene(`[{"kind": "group", "behave": [{"type": "school", "bounds": [0,0,1,1], "count": 3}, {"type": "spin", "speed": 1}]}]`), "nodes[0].behave[1]", "does not turn", ""},
		{"school with sway", scene(`[{"kind": "group", "behave": [{"type": "sway"}, {"type": "school", "bounds": [0,0,1,1], "count": 3}]}]`), "nodes[0].behave[0]", "does not turn", ""},
		{"school with x", scene(`[{"kind": "group", "x": 3, "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}}]`), "nodes[0].x", "places its members", ""},
		{"school with y", scene(`[{"kind": "group", "y": 3, "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}}]`), "nodes[0].y", "places its members", ""},
		{"school with clip", scene(`[{"kind": "group", "clip": {"kind": "rect", "w": 1, "h": 1}, "behave": {"type": "school", "bounds": [0,0,1,1], "count": 3}}]`), "nodes[0].clip", "places its members", ""},
		{"school with wander", scene(`[{"kind": "group", "behave": [{"type": "school", "bounds": [0,0,1,1], "count": 3}, {"type": "wander", "bounds": [0,0,1,1]}]}]`), "nodes[0].behave[1]", "moves and draws", ""},
		{"school with emit", scene(`[{"kind": "group", "behave": [{"type": "school", "bounds": [0,0,1,1], "count": 3}, {"type": "emit", "from": [0,0,1], "rate": 1}]}]`), "nodes[0].behave[1]", "moves and draws", ""},
		{"school with pulse is fine", scene(`[{"kind": "group", "behave": [{"type": "school", "bounds": [0,0,1,1], "count": 3}, {"type": "pulse", "scale": [1, 1.2]}]}]`), "", "", ""},
		{"wander with rotate and sway is fine", scene(`[{"kind": "group", "rotate": 10, "behave": [{"type": "wander", "bounds": [0,0,1,1]}, {"type": "sway"}]}]`), "", "", ""},
		{"wander with x", scene(`[{"kind": "group", "x": 5, "behave": {"type": "wander", "bounds": [0,0,1,1]}}]`), "nodes[0].x", "from wander", ""},
		{"unknown behaviour", scene(`[{"kind": "group", "behave": [{"type": "spin", "speed": 1}, {"type": "orbit"}]}]`), "nodes[0].behave[1].type", `unknown behaviour "orbit"`, ""},
		{"unknown token", scene(`[{"kind": "rect", "fill": "$primary"}]`), "nodes[0].fill", `unknown theme token "primary"`, ""},
		{"no colour", scene(`[{"kind": "rect", "fill": "red"}]`), "nodes[0].fill", "no colour", ""},
		{"gradient stop", scene(`[{"kind": "rect", "fill": {"linear": [0,0,0,1], "stops": [[0, "#fff"], [1, "blue"]]}}]`), "nodes[0].fill.stops[1]", "no colour", ""},
		{"unknown icon", scene(`[{"kind": "icon", "name": "rocket"}]`), "nodes[0].name", `unknown icon "rocket"`, ""},
		{"unknown icon in a binding", scene(`[{"kind": "icon", "name": {"bind": "l", "map": {"true": "lock", "false": "rocket"}}}]`), "nodes[0].name", `unknown icon "rocket"`, ""},
		{"binding with map and range", scene(`[{"kind": "rect", "x": {"bind": "v", "map": {}, "range": [0, 1]}}]`), "nodes[0].x", "one of map, range and format", ""},
		{"to without range", scene(`[{"kind": "rect", "x": {"bind": "v", "to": [0, 1]}}]`), "nodes[0].x.to", "only with range", ""},
		{"parameter outside a symbol", scene(`[{"kind": "text", "text": {"p": "label"}}]`), "nodes[0].text", "only inside a symbol", ""},
		{"parameter variable outside a symbol", scene(`[{"kind": "rect", "x": {"bind": "$state"}}]`), "nodes[0].x.bind", "only inside a symbol", ""},
		{"unknown symbol", scene(`[{"kind": "use", "symbol": "mcb"}]`), "nodes[0].symbol", `unknown symbol "mcb"`, ""},
		{"symbol inside a symbol", sceneWith(`"symbols": {"a": {"nodes": [{"kind": "use", "symbol": "a"}]}}, "nodes": []`), "symbols.a.nodes[0]", "cannot use another symbol", CodeSymbolNested},
		{"image from elsewhere", scene(`[{"kind": "image", "href": "https://example.com/a.png"}]`), "nodes[0].href", "media library", ""},
		{"image path up", scene(`[{"kind": "image", "href": "/media/../etc"}]`), "nodes[0].href", "media library", ""},
		{"bare %f", scene(`[{"kind": "text", "text": {"bind": "t", "format": "%f °C"}}]`), "nodes[0].text.format", "precision", ""},
		{"newer draw", sceneWith(`"draw": 2, "nodes": []`), "draw", "from 1 to 1", CodeDrawNewer},
		{"clip kind", scene(`[{"kind": "group", "clip": {"kind": "text"}}]`), "nodes[0].clip", "rect, an ellipse or a path", ""},
		{"no size", sceneWith(`"w": 0, "nodes": []`), "w", "above 0", CodeMissingSize},
		{"no height", map[string]any{"draw": 1.0, "w": 100.0, "nodes": []any{}}, "h", "above 0", CodeMissingSize},
		{"draw not whole", sceneWith(`"draw": 1.5, "nodes": []`), "draw", "whole number", CodeBadDraw},
		{"no draw", map[string]any{"w": 1.0, "h": 1.0, "nodes": []any{}}, "draw", "whole number", CodeBadDraw},
		{"no nodes", map[string]any{"draw": 1.0, "w": 1.0, "h": 1.0}, "nodes", "list of nodes", CodeNoNodes},
		{"too many nodes", scene(`[` + strings.Repeat(`{"kind": "rect"}, `, MaxNodes) + `{"kind": "rect"}]`), "nodes", "at most 2000", CodeTooManyNodes},
		{"too many nodes with symbols", sceneWith(`"symbols": {"a": {"nodes": [` + strings.Repeat(`{"kind": "rect"}, `, MaxNodes-1) + `{"kind": "rect"}]}}, "nodes": [{"kind": "use", "symbol": "a"}]`), "nodes", "at most 2000", CodeTooManyNodes},
		{"deepest allowed", scene(`[` + nest(`{"kind": "rect"}`, MaxDepth) + `]`), "", "", ""},
		{"too deep", scene(`[` + nest(`{"kind": "rect"}`, MaxDepth+1) + `]`), tooDeep, "deeper than 24", CodeTooDeep},
		// A school of 50 using a symbol of 98 rects draws 1 + 50 × (1 + 98) = 4951 nodes; of 99, 5001.
		{"most drawn", sceneWith(`"symbols": {"s": {"nodes": [` + strings.Repeat(`{"kind": "rect"}, `, 97) + `{"kind": "rect"}]}}, "nodes": [{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 50}, "children": [{"kind": "use", "symbol": "s"}]}]`), "", "", ""},
		{"too many drawn", sceneWith(`"symbols": {"s": {"nodes": [` + strings.Repeat(`{"kind": "rect"}, `, 98) + `{"kind": "rect"}]}}, "nodes": [{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 50}, "children": [{"kind": "use", "symbol": "s"}]}]`), "nodes", "more than 5000", CodeTooManyDrawn},
		{"school in a school", scene(`[{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 60}, "children": [{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 60}, "children": [{"kind": "rect"}, {"kind": "rect"}]}]}]`), "nodes", "more than 5000", CodeTooManyDrawn},
		{"too many particles", scene(`[{"kind": "group", "behave": {"type": "emit", "from": [0,0,1], "rate": 1, "max": 81}}]`), "nodes[0].behave[0].max", "1 to 80", CodeTooManyParticles},
		{"no particles", scene(`[{"kind": "group", "behave": {"type": "emit", "from": [0,0,1], "rate": 1, "max": 0}}]`), "nodes[0].behave[0].max", "1 to 80", ""},
		{"school of none", scene(`[{"kind": "group", "behave": {"type": "school", "bounds": [0,0,1,1], "count": 0}}]`), "nodes[0].behave[0].count", "1 to 60", ""},
		{"longest text", scene(`[{"kind": "text", "text": "` + strings.Repeat("ż", MaxText) + `"}]`), "", "", ""},
		{"text too long", scene(`[{"kind": "text", "text": "` + strings.Repeat("ż", MaxText+1) + `"}]`), "nodes[0].text", "longer than 200", CodeTextTooLong},
		{"image too big", scene(`[{"kind": "image", "href": "data:image/png;base64,` + strings.Repeat("A", MaxImageDataURI) + `", "w": 1, "h": 1}]`), "nodes[0].href", "at most 262144", CodeImageTooBig},
	}
}

func TestContract_Scene_Validate(t *testing.T) {
	for _, c := range validateCases() {
		t.Run(c.name, func(t *testing.T) {
			errs := Validate(c.sc)
			if c.path == "" {
				for _, e := range errs {
					t.Error(e)
				}
				return
			}
			found := false
			for _, e := range errs {
				e := e.(Error)
				if e.Code != c.code && e.Code != "" {
					t.Errorf("%s: code %q, want %q", e.Path, e.Code, c.code)
				}
				if e.Path == c.path && e.Code == c.code && strings.Contains(e.Msg, c.msg) {
					found = true
				}
			}
			if !found {
				t.Errorf("want %s (%q): ...%s..., got %v", c.path, c.code, c.msg, errs)
			}
		})
	}
}

// invalid is what testdata/invalid.json holds: scenes and whether a client refuses them whole
// (code), skips the problem at path and draws the rest (path, no code) or draws them whole (neither).
type invalid struct {
	Name  string         `json:"name"`
	Scene map[string]any `json:"scene,omitempty"`
	Bytes int            `json:"bytes,omitempty"` // instead of scene: a scene's JSON this long
	Path  string         `json:"path,omitempty"`
	Code  string         `json:"code,omitempty"`
}

func TestContract_Scene_Invalid(t *testing.T) {
	cases := []invalid{{Name: "scene too big", Bytes: MaxSceneJSON + 1, Path: "scene", Code: CodeSceneTooBig}}
	for _, c := range validateCases() {
		cases = append(cases, invalid{Name: c.name, Scene: c.sc, Path: c.path, Code: c.code})
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"cases": cases}); err != nil {
		t.Fatal(err)
	}
	// One case per line keeps the long ones from swamping the diff.
	got := bytes.ReplaceAll(buf.Bytes(), []byte(`{"cases":[{`), []byte("{\"cases\": [\n{"))
	got = bytes.ReplaceAll(got, []byte(`},{"name"`), []byte("},\n{\"name\""))
	got = bytes.ReplaceAll(got, []byte("}]}\n"), []byte("}\n]}\n"))
	if *update {
		if err := os.WriteFile("testdata/invalid.json", got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/invalid.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("cases differ from testdata/invalid.json: a contract change? run with -update and say so in the PR")
	}
	if _, err := Parse(make([]byte, MaxSceneJSON+1)); fmt.Sprint(err.(Error).Code) != CodeSceneTooBig {
		t.Errorf("over the size: %v", err)
	}
	for _, data := range []string{`[1]`, `null`, `{`} {
		if _, err := Parse([]byte(data)); err == nil || err.(Error).Code != CodeBadJSON {
			t.Errorf("Parse(%s): %v", data, err)
		}
	}
}

// A colour given as text (a widget's option) is checked as a scene's: known tokens only.
func TestCheckColor(t *testing.T) {
	for s, want := range map[string]string{
		"#fff": "", "#11223344": "", "$accent": "", "$text/80": "",
		"$acccent": `unknown theme token "acccent"`, "blue": `"blue" is no colour`, "#ff": `"#ff" is no colour`,
	} {
		err := CheckColor(s)
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("CheckColor(%q) = %v, want %q", s, err, want)
		}
	}
}
