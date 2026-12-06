package scene

import (
	"bytes"
	"encoding/json"
	"flag"
	"math"
	"os"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/vectors.json")

// vectors are inputs and the results this package gives for them: what a client's own
// implementation must give too (floats within 1e-9, colours within 1 per channel). Regenerate
// with go test ./pkg/scene -run Vectors -update; a change of a result is a contract change.
type vectors struct {
	Hash   []vHash   `json:"hash"`
	Rand   []vRand   `json:"rand"`
	Format []vFormat `json:"format"`
	Token  []vToken  `json:"token"`
	Mix    []vMix    `json:"mix"`
	Eval   []vEval   `json:"eval"`
	Tween  []vTween  `json:"tween"`
	Drag   []vDrag   `json:"drag"`
	Wander []vWander `json:"wander"`
	School []vSchool `json:"school"`
	Sway   []vSway   `json:"sway"`
	Emit   []vEmit   `json:"emit"`
	Pulse  []vPulse  `json:"pulse"`
	Alpha  []vAlpha  `json:"particleAlpha"`
	Depth  []vDepth  `json:"depth"`
}

type (
	vHash struct {
		In  string `json:"in"`
		Out uint32 `json:"out"`
	}
	vRand struct {
		Seed string    `json:"seed"` // hashed first
		Out  []float64 `json:"out"`
	}
	vFormat struct {
		Format string `json:"format"`
		Value  any    `json:"value"`
		Lang   string `json:"lang"`
		Out    string `json:"out"`
	}
	vToken struct {
		In    string `json:"in"`
		Theme string `json:"theme"`
		Out   string `json:"out"`
	}
	vMix struct {
		A   string  `json:"a"`
		B   string  `json:"b"`
		K   float64 `json:"k"`
		Out string  `json:"out"`
	}
	vEval struct {
		Note    string                       `json:"note"`
		Binding map[string]any               `json:"binding"`
		Values  map[string]any               `json:"values"`
		Params  map[string]any               `json:"params,omitempty"`
		Lang    string                       `json:"lang"`
		Theme   string                       `json:"theme"`
		I18n    map[string]map[string]string `json:"i18n,omitempty"`
		Out     any                          `json:"out"`
	}
	vTween struct {
		From   float64 `json:"from"`
		Target float64 `json:"target"`
		Dt     float64 `json:"dt"`
		Ms     float64 `json:"ms"`
		Out    float64 `json:"out"`
	}
	vDrag struct {
		Drag Drag    `json:"drag"`
		X    float64 `json:"x"`
		Y    float64 `json:"y"`
		Out  float64 `json:"out"`
	}
	vWander struct {
		Seed   string     `json:"seed"`
		Bounds [4]float64 `json:"bounds"`
		T      float64    `json:"t"`
		X      float64    `json:"x"`
		Y      float64    `json:"y"`
		VX     float64    `json:"vx"`
	}
	vSchool struct {
		Seed    string       `json:"seed"`
		Count   int          `json:"count"`
		Members []Member     `json:"members"`
		W       float64      `json:"w"`
		Spread  [2]float64   `json:"spread"`
		Offsets [][2]float64 `json:"offsets"`
	}
	vSway struct {
		Seed  string  `json:"seed"`
		Phase float64 `json:"phase"`
	}
	vEmit struct {
		Seed string     `json:"seed"`
		From [3]float64 `json:"from"`
		Out  []Particle `json:"out"`
	}
	vPulse struct {
		Phase float64 `json:"phase"`
		Ring  bool    `json:"ring"`
		Out   float64 `json:"out"`
	}
	vAlpha struct {
		K   float64 `json:"k"`
		Out float64 `json:"out"`
	}
	vDepth struct {
		Z     float64 `json:"z"`
		Scale float64 `json:"scale"`
		Fog   float64 `json:"fog"`
	}
)

func buildVectors() vectors {
	var v vectors
	for _, s := range []string{"", "a", "aquarium", "aquariumn/9", "aquariumn/9~3", "zażółć"} {
		v.Hash = append(v.Hash, vHash{s, Hash(s)})
	}
	for _, s := range []string{"aquariumn/9", "switchboardn/31"} {
		r, out := NewRand(Hash(s)), []float64{}
		for range 6 {
			out = append(out, r.Float())
		}
		v.Rand = append(v.Rand, vRand{s, out})
	}
	for _, c := range []struct {
		f    string
		v    any
		lang string
	}{
		{"%.1f °C", 21.5, "pl"}, {"%.1f °C", 21.5, "en"}, {"%d%%", 64.0, "pl"}, {"%d", 2.5, "en"}, {"%d", -2.5, "en"},
		{"%d", 3.5, "en"}, {"%d", -0.4, "en"}, {"%.2f", 0.125, "en"}, {"%.2f", 1.005, "en"}, {"%.3f", 18342.6, "pl"},
		{"%.1f kW", -1.8000000000000007, "pl"}, {"%d", true, "pl"}, {"%d", "21", "pl"}, {"%d", nil, "pl"},
		{"%s", "pobór", "pl"}, {"%s", 5.0, "pl"}, {"%f", 1.0, "en"}, {"Filtr %d%%", 19.6, "pl"}, {"%.0f", 0.5, "en"},
		{"%.6f", 1.0 / 3, "en"}, {"%d%%", 99.5, "en"},
	} {
		v.Format = append(v.Format, vFormat{c.f, c.v, c.lang, Format(c.f, c.v, c.lang)})
	}
	for _, c := range [][2]string{{"$accent", "dark"}, {"$accent", "light"}, {"$accent/55", "dark"}, {"$surface/c0", "light"}, {"$nope", "dark"}, {"#123456", "dark"}} {
		v.Token = append(v.Token, vToken{c[0], c[1], Token(c[0], Themes[c[1]])})
	}
	for _, c := range []struct {
		a, b string
		k    float64
	}{{"#000000", "#ffffff", .5}, {"#3fa9f540", "#3fa9f500", .25}, {"#f00", "#00f8", 1}, {"#27c2a8", "#ff7a45", 0}} {
		a, _ := ParseColor(c.a)
		b, _ := ParseColor(c.b)
		v.Mix = append(v.Mix, vMix{c.a, c.b, c.k, Mix(a, b, c.k).String()})
	}
	en := map[string]map[string]string{"en": {"Filtr %d%%": "Filter %d%%", "pobór": "import"}}
	for _, c := range []vEval{
		{Note: "map bool", Binding: m("bind", "light", "map", m("true", 1, "false", 0)), Values: m("light", true)},
		{Note: "map number key", Binding: m("bind", "bieg", "map", m("2", "Bieg 2", "else", "Inny")), Values: m("bieg", 2)},
		{Note: "map fraction key", Binding: m("bind", "v", "map", m("2.5", "a")), Values: m("v", 2.5)},
		{Note: "map missing value uses else", Binding: m("bind", "x", "map", m("true", "a", "else", "b")), Values: m()},
		{Note: "map without else", Binding: m("bind", "x", "map", m("true", "a")), Values: m("x", false)},
		{Note: "map string", Binding: m("bind", "gate", "map", m("open", "Otwarta")), Values: m("gate", "open")},
		{Note: "map to a token", Binding: m("bind", "on", "map", m("true", "$accent", "false", "$border")), Values: m("on", true), Theme: "light"},
		{Note: "range to", Binding: m("bind", "t", "range", []any{18, 30}, "to", []any{.35, 1.5}), Values: m("t", 25.5)},
		{Note: "range clamps", Binding: m("bind", "t", "range", []any{0, 10}, "to", []any{-150, 150}), Values: m("t", -12)},
		{Note: "range reversed", Binding: m("bind", "f", "range", []any{19, 20}, "to", []any{1, 0}), Values: m("f", 19.25)},
		{Note: "range default to", Binding: m("bind", "x", "range", []any{0, 4}), Values: m("x", 1)},
		{Note: "range of no number", Binding: m("bind", "x", "range", []any{0, 1}, "to", []any{5, 6}), Values: m("x", true)},
		{Note: "range colours", Binding: m("bind", "t", "range", []any{-10, 30}, "colors", []any{"#3fa9f5", "#27c2a8", "#f2b544", "#f2545b"}), Values: m("t", 4)},
		{Note: "range colours with tokens", Binding: m("bind", "s", "range", []any{0, 100}, "colors", []any{"$danger", "#f2b544", "$accent/80"}), Values: m("s", 75)},
		{Note: "format", Binding: m("bind", "t", "format", "%.1f °C"), Values: m("t", 20.75)},
		{Note: "format translated", Binding: m("bind", "f", "format", "Filtr %d%%"), Values: m("f", 64), Lang: "en", I18n: en},
		{Note: "abs", Binding: m("bind", "grid", "abs", true, "format", "%.1f kW"), Values: m("grid", -1.84)},
		{Note: "plain value", Binding: m("bind", "dir"), Values: m("dir", "pobór")},
		{Note: "parameter's variable", Binding: m("bind", "$state", "map", m("true", -9, "false", 4)), Values: m("mcb5", false), Params: m("state", "mcb5")},
	} {
		if c.Lang == "" {
			c.Lang = "pl"
		}
		if c.Theme == "" {
			c.Theme = "dark"
		}
		ctx := &Ctx{Values: c.Values, Params: c.Params, Lang: c.Lang, I18n: c.I18n, Theme: Themes[c.Theme]}
		c.Out = ctx.Resolve(c.Binding)
		v.Eval = append(v.Eval, c)
	}
	for _, c := range [][3]float64{{0, 1, .016}, {20, 26, .05}, {255, 0, .1}} {
		v.Tween = append(v.Tween, vTween{c[0], c[1], c[2], 800, Tween(c[0], c[1], c[2], 800)})
	}
	dial := Drag{Axis: "angle", Range: [2]float64{16, 26}, Step: .5}
	blind := Drag{Axis: "y", Track: [2]float64{-68, 68}, Range: [2]float64{0, 100}, Step: 1}
	for _, c := range []struct {
		d    Drag
		x, y float64
	}{
		{dial, 0, -74}, {dial, 74, 0}, {dial, -50, 50}, {dial, 50, 50.5}, {dial, 0, 80}, {dial, -1, 80},
		{Drag{Axis: "angle", Center: [2]float64{10, 10}, Angles: [2]float64{-90, 90}, Range: [2]float64{0, 1}}, 20, 10},
		{blind, 0, -68}, {blind, 0, 0}, {blind, 0, 33.3}, {blind, 0, 200},
		{Drag{Axis: "x", Track: [2]float64{0, 100}, Range: [2]float64{100, 0}, Step: 5}, 12, 0},
		{Drag{Axis: "x", Track: [2]float64{0, 3}, Range: [2]float64{0, 1}}, 1, 0},
	} {
		v.Drag = append(v.Drag, vDrag{c.d, c.x, c.y, c.d.Value(c.x, c.y)})
	}
	for _, t := range []float64{0, 1.5, 60, 3600} {
		x, y, vx := Wander("aquarium"+"n/12", [4]float64{50, 60, 290, 100}, t)
		v.Wander = append(v.Wander, vWander{"aquariumn/12", [4]float64{50, 60, 290, 100}, t, x, y, vx})
	}
	ms := School("aquariumn/10m", 4)
	sc := vSchool{Seed: "aquariumn/10m", Count: 4, Members: ms, W: 2.5, Spread: [2]float64{42, 20}}
	for _, mb := range ms {
		dx, dy := mb.Offset(sc.W, sc.Spread)
		sc.Offsets = append(sc.Offsets, [2]float64{dx, dy})
	}
	v.School = append(v.School, sc)
	for _, s := range []string{"aquariumn/2", "animatedn/2/4"} {
		v.Sway = append(v.Sway, vSway{s, SwayPhase(s)})
	}
	v.Emit = append(v.Emit, vEmit{"aquariumn/17", [3]float64{352, 212, 16}, Emit("aquariumn/17", [3]float64{352, 212, 16}, 3)})
	for _, c := range []struct {
		p    float64
		ring bool
	}{{0, false}, {.25, false}, {.5, false}, {.5, true}, {.9, true}} {
		v.Pulse = append(v.Pulse, vPulse{c.p, c.ring, Pulse(c.p, c.ring)})
	}
	for _, k := range []float64{0, .05, .5, .85, 1} {
		v.Alpha = append(v.Alpha, vAlpha{k, ParticleAlpha(k)})
	}
	for _, z := range []float64{0, .1, .65, 1} {
		s, f := Depth(z)
		v.Depth = append(v.Depth, vDepth{z, s, f})
	}
	return v
}

func m(kv ...any) map[string]any {
	out := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func TestContract_Scene_Vectors(t *testing.T) {
	got, err := json.MarshalIndent(buildVectors(), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile("testdata/vectors.json", got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("results differ from testdata/vectors.json: a contract change? run with -update and say so in the PR")
	}
}

// The values clients rely on, spelled out: a change here is a contract change.
func TestContract_Scene_Rules(t *testing.T) {
	for _, c := range []struct {
		f, lang, want string
		v             any
	}{
		{"%.1f °C", "pl", "21,5 °C", 21.5},
		{"%.1f °C", "en", "21.5 °C", 21.5},
		{"%d", "en", "3", 2.5},   // half away from zero
		{"%d", "en", "-3", -2.5}, // in both directions
		{"%d", "en", "0", -0.4},  // no "-0"
		{"%.2f", "en", "1.00", 1.005},
		{"%d", "pl", "–", true}, // booleans are no numbers
		{"%s", "pl", "–", 5.0},
		{"%f", "en", "%f", 1.0}, // a bare %f is text
	} {
		if got := Format(c.f, c.v, c.lang); got != c.want {
			t.Errorf("Format(%q, %v, %s) = %q, want %q", c.f, c.v, c.lang, got, c.want)
		}
	}
	if Hash("a") != 0xe40c292c {
		t.Errorf(`Hash("a") = %#x, FNV-1a gives 0xe40c292c`, Hash("a"))
	}
	if got := Token("$accent/55", Themes["dark"]); got != "#27C2A855" {
		t.Errorf("token with alpha = %s", got)
	}
	d := Drag{Axis: "angle", Range: [2]float64{16, 26}, Step: .5}
	if v := d.Value(0, -10); v != 21 {
		t.Errorf("dial at the top = %v, want the middle 21", v)
	}
	if v := d.Value(-1, 80); v != 16 {
		t.Errorf("dial below, left = %v, want the start", v)
	}
	if v := d.Value(1, 80); v != 26 {
		t.Errorf("dial below, right = %v, want the end", v)
	}
	if k := Pulse(.5, false); math.Abs(k-1) > 1e-12 {
		t.Errorf("a breathing pulse peaks halfway, got %v", k)
	}
}

func TestContract_Scene_NeededVersion(t *testing.T) {
	sc := map[string]any{"draw": 1.0, "w": 10.0, "h": 10.0, "nodes": []any{m("kind", "group", "behave", m("type", "spin", "speed", 1))}}
	if v := NeededVersion(sc); v != 1 {
		t.Errorf("NeededVersion = %d", v)
	}
	kindVersion["future"] = 2
	defer delete(kindVersion, "future")
	sc["nodes"] = append(sc["nodes"].([]any), m("kind", "future"))
	if v := NeededVersion(sc); v != 2 {
		t.Errorf("a scene with a version 2 node needs %d", v)
	}
}
