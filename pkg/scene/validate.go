package scene

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Error is one problem of a scene, at a path like nodes[3].children[0].fill. Code is set on the
// problems a client refuses the whole scene for, showing an error tile; it skips the others and
// draws the rest (sections 12 and 13 of docs/scene-contract.md).
type Error struct{ Path, Code, Msg string }

func (e Error) Error() string { return e.Path + ": " + e.Msg }

// The codes of the problems a client refuses a whole scene for. They never change.
const (
	CodeBadJSON          = "bad_json"           // not a JSON object
	CodeSceneTooBig      = "scene_too_big"      // over MaxSceneJSON
	CodeBadDraw          = "bad_draw"           // draw is not a whole number from 1
	CodeDrawNewer        = "draw_newer"         // draw above the version known: the update tile instead
	CodeMissingSize      = "missing_size"       // w or h not a number above 0
	CodeNoNodes          = "no_nodes"           // nodes is not a list
	CodeTooManyNodes     = "too_many_nodes"     // over MaxNodes
	CodeTooManyDrawn     = "too_many_drawn"     // over MaxDrawn
	CodeTooDeep          = "too_deep"           // over MaxDepth
	CodeSymbolNested     = "symbol_nested"      // a symbol uses a symbol
	CodeSchoolTooBig     = "school_too_big"     // over MaxSchool
	CodeTooManyParticles = "too_many_particles" // over MaxParticles
	CodeTextTooLong      = "text_too_long"      // over MaxText
	CodeImageTooBig      = "image_too_big"      // over MaxImageDataURI
)

// Parse reads a scene's JSON within MaxSceneJSON.
func Parse(data []byte) (map[string]any, error) {
	if len(data) > MaxSceneJSON {
		return nil, Error{"scene", CodeSceneTooBig, fmt.Sprintf("scene is %d bytes, at most %d", len(data), MaxSceneJSON)}
	}
	var sc map[string]any
	if err := json.Unmarshal(data, &sc); err != nil || sc == nil {
		msg := "must be a JSON object"
		if err != nil {
			msg = err.Error()
		}
		return nil, Error{"scene", CodeBadJSON, msg}
	}
	return sc, nil
}

// Icons every client ships: SVG path data on a 24 x 24 grid, stroked (round caps and joins) in
// the icon's colour, sw wide (default 2) in the grid's units, centred on the icon's x, y and scaled
// to its size.
var Icons = map[string]string{
	"alert":  "M12 3l10 18H2z M12 10v5 M12 18v.5",
	"bulb":   "M9 18h6 M10 21h4 M12 3a6 6 0 0 0-3.5 10.9c.6.5 1 1.2 1 2V16h5v-.1c0-.8.4-1.5 1-2A6 6 0 0 0 12 3z",
	"drop":   "M12 3c3 4 6 7.5 6 11a6 6 0 0 1-12 0c0-3.5 3-7 6-11z",
	"fan":    "M14 12a2 2 0 1 1-4 0a2 2 0 1 1 4 0 M12 10c0-4 1-7 4-7s3 4-1 6 M14 12c4 0 7 1 7 4s-4 3-6-1 M12 14c0 4-1 7-4 7s-3-4 1-6 M10 12c-4 0-7-1-7-4s4-3 6 1",
	"filter": "M3 4h18l-7 8v7l-4 2v-9z",
	"flame":  "M12 3c1 4 5 5.5 5 10a5 5 0 0 1-10 0c0-2.5 1.5-3.5 2-5 1 1 1.5 2 1.5 3 1-2 1.5-5 1.5-8z",
	"home":   "M3 11l9-8 9 8 M5 10v11h14V10 M10 21v-6h4v6",
	"lock":   "M6 11h12v10H6z M8 11V7a4 4 0 0 1 8 0v4",
	"power":  "M12 3v8 M6.3 6.3a8 8 0 1 0 11.4 0",
	"pylon":  "M12 2L7 22 M12 2l5 20 M5 8h14 M6.4 14h11.2 M9.5 8l5 6 M14.5 8l-5 6",
	"shield": "M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z",
	"sun":    "M16 12a4 4 0 1 1-8 0a4 4 0 1 1 8 0 M12 2v2 M12 20v2 M4.9 4.9l1.4 1.4 M17.7 17.7l1.4 1.4 M2 12h2 M20 12h2 M4.9 19.1l1.4-1.4 M17.7 6.3l1.4-1.4",
	"thermo": "M10 13V5a2 2 0 0 1 4 0v8a4 4 0 1 1-4 0z M12 9v7",
	"unlock": "M6 11h12v10H6z M8 11V7a4 4 0 0 1 7.5-2",
	"walk":   "M13 4.5a1.5 1.5 0 1 1-3 0a1.5 1.5 0 1 1 3 0 M9 21l2-6 3 3v3 M7 12l3-4 4 1 3 3 M11 15l1-6",
}

// The elements of the vocabulary and the version each came in.
var (
	kindVersion   = map[string]int{"rect": 1, "ellipse": 1, "path": 1, "text": 1, "icon": 1, "image": 1, "group": 1, "use": 1}
	behaveVersion = map[string]int{"sway": 1, "wander": 1, "school": 1, "emit": 1, "spin": 1, "pulse": 1}
)

var (
	sceneKeys = []string{"draw", "w", "h", "bg", "fog", "symbols", "i18n", "nodes"}
	stroke    = []string{"stroke", "sw", "cap", "dash", "flow"}
	kindKeys  = map[string][]string{
		"rect":    append([]string{"x", "y", "w", "h", "r", "fill"}, stroke...),
		"ellipse": append([]string{"cx", "cy", "rx", "ry", "arc", "fill"}, stroke...),
		"path":    append([]string{"d", "fill"}, stroke...),
		"text":    {"text", "x", "y", "size", "weight", "align", "mono", "maxW", "fill"},
		"icon":    {"name", "x", "y", "size", "sw", "fill"},
		"image":   {"href", "x", "y", "w", "h"},
		"group":   {"x", "y", "rotate", "scale", "z", "fog", "clip", "behave", "press", "children"},
		"use":     {"symbol", "x", "y", "scale", "params"},
	}
	commonKeys  = []string{"kind", "show", "opacity"}
	regionKinds = []string{"rect", "ellipse", "path", "group"}
	behaveKeys  = map[string][]string{
		"sway":   {"type", "amp", "period"},
		"wander": {"type", "bounds", "speed"},
		"school": {"type", "bounds", "speed", "count", "spread"},
		"emit":   {"type", "from", "rate", "life", "vel", "drift", "max"},
		"spin":   {"type", "speed"},
		"pulse":  {"type", "period", "phase", "mode", "scale", "opacity", "when"},
	}
	tapKeys     = []string{"action", "arg", "layer", "label", "state", "area"}
	dragKeys    = []string{"bind", "action", "axis", "center", "angles", "track", "range", "step", "area", "label", "value"}
	bindingKeys = []string{"bind", "map", "range", "to", "colors", "format", "abs", "tween"}
	numberProps = []string{"x", "y", "w", "h", "r", "cx", "cy", "rx", "ry", "sw", "size", "rotate", "scale", "z", "opacity", "weight", "press", "maxW"}
	colorProps  = []string{"fill", "stroke", "fog"}
	hexColor    = regexp.MustCompile(`^#([0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	tokenColor  = regexp.MustCompile(`^\$([A-Za-z0-9]+)(/[0-9a-fA-F]{2})?$`)
	mediaFile   = regexp.MustCompile(`^/media/[0-9a-f]{64}\.(jpg|png)$`)
	dataImage   = regexp.MustCompile(`^data:image/(png|jpeg);base64,[A-Za-z0-9+/]+=*$`)
)

type checker struct {
	sc      map[string]any
	symbols map[string]any
	errs    []error
	nodes   int
}

func (k *checker) fail(path, format string, args ...any) {
	k.refuse("", path, format, args...)
}

// refuse records a problem a client refuses the whole scene for.
func (k *checker) refuse(code, path, format string, args ...any) {
	k.errs = append(k.errs, Error{Path: path, Code: code, Msg: fmt.Sprintf(format, args...)})
}

// Validate lists what is wrong with a scene: unknown keys (naming the valid ones), wrong types,
// tap and drag regions without a label, regions inside a school or an emitter, unknown symbols,
// icons and theme tokens, and scenes over the limits. A scene without errors draws the same in
// every client that knows its version.
func Validate(sc map[string]any) []error {
	k := &checker{sc: sc}
	k.keys("scene", sc, sceneKeys)
	if d, ok := number(sc["draw"]); !ok || d != float64(int(d)) || d < 1 {
		k.refuse(CodeBadDraw, "draw", "must be a whole number from 1 to %d", Version)
	} else if d > Version {
		k.refuse(CodeDrawNewer, "draw", "must be a whole number from 1 to %d", Version)
	}
	for _, f := range []string{"w", "h"} {
		if n, ok := number(sc[f]); !ok || n <= 0 {
			k.refuse(CodeMissingSize, f, "must be a number above 0")
		}
	}
	for _, f := range []string{"bg", "fog"} {
		if v, ok := sc[f]; ok {
			k.color(f, v, false)
		}
	}
	if i, ok := sc["i18n"]; ok {
		langs, ok := i.(map[string]any)
		if !ok {
			k.fail("i18n", "must map a language to its strings")
		}
		for lang, m := range langs {
			strs, ok := m.(map[string]any)
			if !ok {
				k.fail("i18n."+lang, "must map Polish strings to translations")
				continue
			}
			for s, t := range strs {
				if _, ok := t.(string); !ok {
					k.fail("i18n."+lang, "translation of %q is not a string", s)
				}
			}
		}
	}
	if s, ok := sc["symbols"]; ok {
		if k.symbols, ok = s.(map[string]any); !ok {
			k.fail("symbols", "must map names to symbols")
		}
	}
	for _, name := range sortedKeys(k.symbols) {
		p := "symbols." + name
		sym, ok := k.symbols[name].(map[string]any)
		if !ok {
			k.fail(p, "must be an object with nodes")
			continue
		}
		k.keys(p, sym, []string{"nodes"})
		k.list(p+".nodes", sym["nodes"], 0, true, false)
	}
	nodes, ok := sc["nodes"].([]any)
	if !ok {
		k.refuse(CodeNoNodes, "nodes", "must be a list of nodes")
	}
	k.list("nodes", nodes, 0, false, false)
	if k.nodes > MaxNodes {
		k.refuse(CodeTooManyNodes, "nodes", "%d nodes, at most %d", k.nodes, MaxNodes)
	} else if Drawn(sc) > MaxDrawn {
		k.refuse(CodeTooManyDrawn, "nodes", "more than %d nodes drawn in a frame (a symbol's per use, a school's per member, an emitter's per particle)", MaxDrawn)
	}
	return k.errs
}

// Drawn is how many nodes a frame of the scene draws at most: a use counts its symbol's nodes, a
// school's children count once per member, an emitter's once per particle (max, 40 by default).
// It stops counting past MaxDrawn.
func Drawn(sc map[string]any) int {
	symbols, _ := sc["symbols"].(map[string]any)
	var list func(v any, inSym bool) int
	node := func(v any, inSym bool) int {
		n, ok := v.(map[string]any)
		if !ok {
			return 1
		}
		d := 1
		if _, ok := n["clip"]; ok {
			d++
		}
		switch n["kind"] {
		case "use":
			if sym, ok := symbols[fmt.Sprint(n["symbol"])].(map[string]any); ok && !inSym {
				d += list(sym["nodes"], true)
			}
		case "group":
			times := 1
			for _, b := range behaviours(n) {
				switch b["type"] {
				case "school":
					if c, ok := number(b["count"]); ok {
						times = max(times, int(min(c, MaxDrawn)))
					}
				case "emit":
					c, ok := number(b["max"])
					if !ok {
						c = 40
					}
					times = max(times, int(min(c, MaxDrawn)))
				}
			}
			d += times * list(n["children"], inSym)
		}
		return min(d, MaxDrawn+1)
	}
	list = func(v any, inSym bool) int {
		nodes, _ := v.([]any)
		d := 0
		for _, n := range nodes {
			d = min(d+node(n, inSym), MaxDrawn+1)
		}
		return d
	}
	return list(sc["nodes"], false)
}

func (k *checker) list(path string, v any, depth int, inSym, inGen bool) {
	list, ok := v.([]any)
	if !ok {
		if v != nil {
			k.fail(path, "must be a list of nodes")
		}
		return
	}
	for i, n := range list {
		k.node(fmt.Sprintf("%s[%d]", path, i), n, depth, inSym, inGen)
	}
}

func (k *checker) node(path string, v any, depth int, inSym, inGen bool) {
	k.nodes++
	n, ok := v.(map[string]any)
	if !ok {
		k.fail(path, "must be a node object")
		return
	}
	kind, _ := n["kind"].(string)
	own, ok := kindKeys[kind]
	if !ok {
		k.fail(path+".kind", "unknown kind %q (valid: %s)", kind, strings.Join(sortedKeys(kindKeys), ", "))
		return
	}
	valid := append(append([]string{}, commonKeys...), own...)
	if slices.Contains(regionKinds, kind) {
		valid = append(valid, "tap", "drag")
	}
	k.keys(path, n, valid)

	for _, f := range numberProps {
		if x, ok := n[f]; ok {
			k.number(path+"."+f, x, inSym)
		}
	}
	for _, f := range colorProps {
		if x, ok := n[f]; ok {
			k.color(path+"."+f, x, inSym)
		}
	}
	if s, ok := n["show"]; ok {
		k.value(path+".show", s, inSym)
	}
	if f, ok := n["flow"]; ok {
		fl, ok := f.(map[string]any)
		if !ok {
			k.fail(path+".flow", "must be an object with speed")
		} else {
			k.keys(path+".flow", fl, []string{"speed", "dash", "idle"})
			k.number(path+".flow.speed", fl["speed"], inSym)
		}
	}
	switch kind {
	case "text":
		if w, ok := n["maxW"]; ok {
			if v, ok := number(w); ok && v <= 0 {
				k.fail(path+".maxW", "must be above 0")
			}
		}
		if t, ok := n["text"].(string); ok && len([]rune(t)) > MaxText {
			k.refuse(CodeTextTooLong, path+".text", "longer than %d characters", MaxText)
		} else if !ok {
			k.value(path+".text", n["text"], inSym)
		}
		if f, ok := n["text"].(map[string]any); ok {
			if s, ok := f["format"].(string); ok && strings.Contains(strings.ReplaceAll(s, "%%", ""), "%f") {
				k.fail(path+".text.format", "%%f needs a precision: %%.1f")
			}
		}
	case "icon":
		k.icon(path+".name", n["name"], inSym)
	case "image":
		href, ok := n["href"].(string)
		switch {
		case !ok:
			k.value(path+".href", n["href"], inSym)
		case dataImage.MatchString(href):
			if len(href) > MaxImageDataURI {
				k.refuse(CodeImageTooBig, path+".href", "image is %d bytes, at most %d", len(href), MaxImageDataURI)
			}
		case !mediaFile.MatchString(href):
			k.fail(path+".href", "must be a picture of the media library (/media/<sha256>.jpg or .png, from \"media:name\") or a PNG or JPEG data URI in base64")
		}
	case "path":
		if d, ok := n["d"].(string); !ok || strings.TrimSpace(d) == "" {
			k.fail(path+".d", "must be SVG path data")
		} else if _, err := ParsePath(d); err != nil {
			k.fail(path+".d", "%v", err)
		}
	case "use":
		name, _ := n["symbol"].(string)
		if inSym {
			k.refuse(CodeSymbolNested, path, "a symbol cannot use another symbol")
		} else if _, ok := k.symbols[name]; !ok {
			k.fail(path+".symbol", "unknown symbol %q", name)
		}
		if ps, ok := n["params"].(map[string]any); ok {
			for _, p := range sortedKeys(ps) {
				k.value(path+".params."+p, ps[p], false)
			}
		}
	case "group":
		gen := inGen
		for i, b := range behaviours(n) {
			k.behave(fmt.Sprintf("%s.behave[%d]", path, i), b, inSym)
			if b["type"] == "school" || b["type"] == "emit" {
				gen = true
			}
		}
		if b, ok := n["behave"]; ok && behaviours(n) == nil {
			k.fail(path+".behave", "must be a behaviour or a list of them, not %T", b)
		}
		if c, ok := n["clip"]; ok {
			cm, ok := c.(map[string]any)
			if kind, _ := cm["kind"].(string); !ok || (kind != "rect" && kind != "ellipse" && kind != "path") {
				k.fail(path+".clip", "must be a rect, an ellipse or a path")
			} else {
				k.node(path+".clip", cm, depth, inSym, true)
			}
		}
		for _, b := range behaviours(n) {
			switch b["type"] {
			case "school":
				for _, f := range []string{"x", "y", "rotate", "clip"} {
					if _, ok := n[f]; ok {
						k.fail(path+"."+f, "a school places its members itself: no %s on its group", f)
					}
				}
				for j, o := range behaviours(n) {
					switch o["type"] {
					case "sway", "spin":
						k.fail(fmt.Sprintf("%s.behave[%d]", path, j), "a school's group does not turn: no %s with school", o["type"])
					case "wander", "emit":
						k.fail(fmt.Sprintf("%s.behave[%d]", path, j), "a school moves and draws its members itself: no %s with school", o["type"])
					}
				}
			case "wander":
				for _, f := range []string{"x", "y"} {
					if _, ok := n[f]; ok {
						k.fail(path+"."+f, "a wandering group takes its position from wander: no %s", f)
					}
				}
			}
		}
		if gen && (n["tap"] != nil || n["drag"] != nil) {
			k.fail(path, "a school or an emitter cannot be tapped or dragged")
		}
		if depth+1 > MaxDepth {
			k.refuse(CodeTooDeep, path, "groups nested deeper than %d", MaxDepth)
		} else {
			k.list(path+".children", n["children"], depth+1, inSym, gen)
		}
	}
	if (n["tap"] != nil || n["drag"] != nil) && kind != "group" {
		if n["fill"] == nil {
			k.fail(path, "a tapped or dragged shape needs a fill (it is the region; #00000000 is invisible)")
		}
		if n["arc"] != nil {
			k.fail(path, "an arc is no region: put the tap or drag on a group with an area")
		}
	}
	if t, ok := n["tap"]; ok {
		k.region(path+".tap", "tap", t, kind, inSym, inGen)
	}
	if d, ok := n["drag"]; ok {
		k.region(path+".drag", "drag", d, kind, inSym, inGen)
	}
}

func (k *checker) region(path, what string, v any, kind string, inSym, inGen bool) {
	r, ok := v.(map[string]any)
	if !ok {
		k.fail(path, "must be an object")
		return
	}
	if inGen {
		k.fail(path, "no %s inside a school or an emitter", what)
	}
	if what == "tap" {
		k.keys(path, r, tapKeys)
		_, a := r["action"].(string)
		_, l := r["layer"].(string)
		if a == l {
			k.fail(path, "needs either action or layer")
		}
		if arg, ok := r["arg"]; ok {
			k.value(path+".arg", arg, inSym)
		}
		if st, ok := r["state"]; ok {
			k.value(path+".state", st, inSym)
		}
	} else {
		k.keys(path, r, dragKeys)
		if s, _ := r["action"].(string); s == "" {
			k.fail(path+".action", "is required")
		}
		k.varName(path+".bind", r["bind"], inSym)
		axis, _ := r["axis"].(string)
		switch axis {
		case "angle":
		case "x", "y":
			k.pair(path+".track", r["track"], true)
		default:
			k.fail(path+".axis", "must be angle, x or y")
		}
		k.pair(path+".range", r["range"], true)
		if f, ok := r["value"]; ok {
			if _, ok := f.(string); !ok {
				k.fail(path+".value", "must be a format like \"%%.1f °C\"")
			}
		}
		for _, f := range []string{"center", "angles"} {
			if x, ok := r[f]; ok {
				k.pair(path+"."+f, x, true)
			}
		}
	}
	if r["label"] == nil {
		k.fail(path+".label", "is required: screen readers name the region by it")
	} else {
		k.value(path+".label", r["label"], inSym)
	}
	if kind == "group" {
		if a, ok := r["area"].([]any); !ok || len(a) != 4 {
			k.fail(path+".area", "a group's region needs area: x, y, w, h")
		}
	}
}

func (k *checker) behave(path string, b map[string]any, inSym bool) {
	typ, _ := b["type"].(string)
	keys, ok := behaveKeys[typ]
	if !ok {
		k.fail(path+".type", "unknown behaviour %q (valid: %s)", typ, strings.Join(sortedKeys(behaveKeys), ", "))
		return
	}
	k.keys(path, b, keys)
	switch typ {
	case "school":
		if c, ok := number(b["count"]); !ok || c < 1 {
			k.fail(path+".count", "must be 1 to %d", MaxSchool)
		} else if c > MaxSchool {
			k.refuse(CodeSchoolTooBig, path+".count", "must be 1 to %d", MaxSchool)
		}
		fallthrough
	case "wander":
		if a, ok := b["bounds"].([]any); !ok || len(a) != 4 {
			k.fail(path+".bounds", "must be x, y, w, h")
		}
	case "emit":
		if m, ok := b["max"]; ok {
			if c, ok := number(m); !ok || c < 1 {
				k.fail(path+".max", "must be 1 to %d", MaxParticles)
			} else if c > MaxParticles {
				k.refuse(CodeTooManyParticles, path+".max", "must be 1 to %d", MaxParticles)
			}
		}
	case "pulse":
		if m, ok := b["mode"]; ok && m != "ring" {
			k.fail(path+".mode", "can only be ring")
		}
		if w, ok := b["when"]; ok {
			k.value(path+".when", w, inSym)
		}
	}
	for _, f := range []string{"amp", "period", "speed", "rate"} {
		if x, ok := b[f]; ok {
			k.number(path+"."+f, x, inSym)
		}
	}
}

func (k *checker) keys(path string, m map[string]any, valid []string) {
	for _, key := range sortedKeys(m) {
		if !slices.Contains(valid, key) {
			v := append([]string{}, valid...)
			sort.Strings(v)
			k.fail(path, "unknown key %q (valid: %s)", key, strings.Join(v, ", "))
		}
	}
}

// value is anything a property may hold: a constant, a binding, or a symbol's parameter.
func (k *checker) value(path string, v any, inSym bool) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return true
	}
	if _, ok := m["p"]; ok {
		if !inSym {
			k.fail(path, "a parameter ({p = ...}) only inside a symbol")
		}
		if len(m) != 1 {
			k.fail(path, "a parameter has only p")
		}
		return false
	}
	if _, ok := m["bind"]; ok {
		k.binding(path, m, inSym)
		return false
	}
	return true
}

func (k *checker) binding(path string, b map[string]any, inSym bool) {
	k.keys(path, b, bindingKeys)
	k.varName(path+".bind", b["bind"], inSym)
	n := 0
	for _, f := range []string{"map", "range", "format"} {
		if _, ok := b[f]; ok {
			n++
		}
	}
	if n > 1 {
		k.fail(path, "one of map, range and format")
	}
	if _, ok := b["map"]; ok {
		if _, ok := b["map"].(map[string]any); !ok {
			k.fail(path+".map", "must map values to results")
		}
	}
	_, hasRange := b["range"]
	if hasRange {
		k.pair(path+".range", b["range"], false)
	}
	for _, f := range []string{"to", "colors"} {
		if _, ok := b[f]; ok && !hasRange {
			k.fail(path+"."+f, "only with range")
		}
	}
	if t, ok := b["to"]; ok {
		k.pair(path+".to", t, false)
	}
	if c, ok := b["colors"]; ok {
		cols, ok := c.([]any)
		if !ok || len(cols) < 2 {
			k.fail(path+".colors", "must be at least two colours")
		}
		for i, col := range cols {
			k.color(fmt.Sprintf("%s.colors[%d]", path, i), col, false)
		}
	}
	if f, ok := b["format"]; ok {
		if _, ok := f.(string); !ok {
			k.fail(path+".format", "must be a string")
		}
	}
	if t, ok := b["tween"]; ok {
		if n, ok := number(t); !ok || n <= 0 {
			k.fail(path+".tween", "must be milliseconds above 0")
		}
	}
}

func (k *checker) varName(path string, v any, inSym bool) {
	s, _ := v.(string)
	switch {
	case s == "":
		k.fail(path, "must name a variable")
	case strings.HasPrefix(s, "$") && !inSym:
		k.fail(path, "a parameter's variable ($name) only inside a symbol")
	}
}

func (k *checker) number(path string, v any, inSym bool) {
	if _, ok := number(v); ok {
		return
	}
	if _, ok := v.(map[string]any); !ok || k.value(path, v, inSym) {
		k.fail(path, "must be a number, a binding or a parameter")
	}
}

func (k *checker) color(path string, v any, inSym bool) {
	switch x := v.(type) {
	case string:
		k.colorString(path, x)
	case map[string]any:
		if !k.value(path, x, inSym) {
			return
		}
		_, lin := x["linear"]
		_, rad := x["radial"]
		if lin == rad {
			k.fail(path, "a gradient is linear or radial")
			return
		}
		stops, ok := x["stops"].([]any)
		if !ok || len(stops) < 2 {
			k.fail(path+".stops", "must be at least two [offset, colour] stops")
			return
		}
		for i, s := range stops {
			st, ok := s.([]any)
			if !ok || len(st) != 2 {
				k.fail(fmt.Sprintf("%s.stops[%d]", path, i), "must be [offset, colour]")
				continue
			}
			k.color(fmt.Sprintf("%s.stops[%d]", path, i), st[1], inSym)
		}
	default:
		k.fail(path, "must be a colour, a gradient or a binding")
	}
}

func (k *checker) colorString(path, s string) {
	if hexColor.MatchString(s) {
		return
	}
	if m := tokenColor.FindStringSubmatch(s); m != nil {
		if _, ok := Themes["dark"][m[1]]; !ok {
			k.fail(path, "unknown theme token %q (valid: %s)", m[1], strings.Join(sortedKeys(Themes["dark"]), ", "))
		}
		return
	}
	k.fail(path, "%q is no colour: #rrggbb, #rrggbbaa or a theme token ($accent, $text/80)", s)
}

// CheckColor checks a colour written as text as Validate does: hex or a known theme token.
func CheckColor(s string) error {
	k := &checker{}
	k.colorString("", s)
	if len(k.errs) > 0 {
		return errors.New(k.errs[0].(Error).Msg)
	}
	return nil
}

func (k *checker) icon(path string, v any, inSym bool) {
	check := func(s string) {
		if _, ok := Icons[s]; !ok {
			k.fail(path, "unknown icon %q (valid: %s)", s, strings.Join(sortedKeys(Icons), ", "))
		}
	}
	switch x := v.(type) {
	case string:
		check(x)
	case map[string]any:
		if k.value(path, x, inSym) {
			k.fail(path, "must be an icon's name or a binding")
		}
		if m, ok := x["map"].(map[string]any); ok {
			for _, key := range sortedKeys(m) {
				if s, ok := m[key].(string); ok {
					check(s)
				}
			}
		}
	default:
		k.fail(path, "must be an icon's name")
	}
}

func (k *checker) pair(path string, v any, numbersOnly bool) {
	a, ok := v.([]any)
	if !ok || len(a) != 2 {
		k.fail(path, "must be two numbers")
		return
	}
	for _, x := range a {
		if _, ok := number(x); !ok {
			k.fail(path, "must be two numbers")
			return
		}
	}
}

// NeededVersion is the vocabulary version a scene needs: the highest of its elements'. The core
// writes it into the scene as draw; a client that knows less shows a tile asking to update the app.
func NeededVersion(sc map[string]any) int {
	v := 1
	var walk func(any)
	walk = func(x any) {
		switch n := x.(type) {
		case []any:
			for _, c := range n {
				walk(c)
			}
		case map[string]any:
			if kind, ok := n["kind"].(string); ok {
				v = max(v, kindVersion[kind])
			}
			if typ, ok := n["type"].(string); ok {
				v = max(v, behaveVersion[typ])
			}
			for _, key := range sortedKeys(n) {
				walk(n[key])
			}
		}
	}
	walk(sc["nodes"])
	walk(sc["symbols"])
	return v
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
