//go:build ignore

// Writes the Lua drawings of pkg/scene's fixtures: go run ./pkg/lua/testdata/scenes/gen.go
// dashboard_scene_fixtures_test.go builds them with Draw and compares the scenes with the fixtures.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/luastr"
)

var order = []string{"kind", "type", "symbol", "x", "y", "cx", "cy", "w", "h", "r", "rx", "ry", "arc", "d", "text", "name", "href", "size",
	"weight", "align", "mono", "maxW", "fill", "stroke", "sw", "cap", "dash", "flow", "opacity", "show", "rotate", "scale",
	"z", "fog", "clip", "behave", "press", "tap", "drag", "params",
	"bind", "action", "arg", "layer", "label", "state", "axis", "center", "angles", "track", "range", "to", "colors", "step",
	"area", "value", "map", "format", "abs", "tween"}

var ident = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var luaWords = map[string]bool{"and": true, "end": true, "in": true, "repeat": true, "break": true, "false": true,
	"local": true, "return": true, "do": true, "for": true, "nil": true, "then": true, "else": true, "function": true,
	"not": true, "true": true, "elseif": true, "if": true, "or": true, "until": true, "while": true, "goto": true}

func keys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		a, b := slices.Index(order, ks[i]), slices.Index(order, ks[j])
		if a < 0 {
			a = 1000
		}
		if b < 0 {
			b = 1000
		}
		if a != b {
			return a < b
		}
		return ks[i] < ks[j]
	})
	return ks
}

func key(k string) string {
	if ident.MatchString(k) && !luaWords[k] {
		return k
	}
	return "[" + luastr.Quote(k) + "]"
}

// mapKey: a binding's map as a Lua author writes it, [true], [2]
func mapKey(k string) string {
	if k == "true" || k == "false" {
		return "[" + k + "]"
	}
	if _, err := strconv.ParseFloat(k, 64); err == nil {
		return "[" + k + "]"
	}
	return key(k)
}

func value(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		return luastr.Quote(x)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = value(e)
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	case map[string]any:
		if b, ok := x["bind"].(string); ok {
			rest := map[string]any{}
			for k, e := range x {
				if k != "bind" {
					rest[k] = e
				}
			}
			if len(rest) == 0 {
				return "Draw.bind(" + luastr.Quote(b) + ")"
			}
			return "Draw.bind(" + luastr.Quote(b) + ", " + table(rest, false) + ")"
		}
		return table(x, false)
	}
	panic(fmt.Sprintf("%T", v))
}

func table(m map[string]any, isMap bool) string {
	var parts []string
	for _, k := range keys(m) {
		kk := key(k)
		if isMap {
			kk = mapKey(k)
		}
		if (k == "tap" || k == "drag") && !isMap {
			parts = append(parts, kk+" = "+table(m[k].(map[string]any), false)) // a region, not a binding
			continue
		}
		if k == "map" && !isMap {
			parts = append(parts, kk+" = "+table(m[k].(map[string]any), true))
			continue
		}
		parts = append(parts, kk+" = "+value(m[k]))
	}
	if len(parts) == 0 {
		return "{}"
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

type gen struct {
	b       strings.Builder
	unknown map[string]bool
}

var kinds = map[string]bool{"rect": true, "ellipse": true, "path": true, "text": true, "icon": true, "image": true, "group": true, "use": true}

func (g *gen) line(depth int, s string) {
	g.b.WriteString(strings.Repeat("    ", depth) + s + "\n")
}

func props(n map[string]any) string {
	rest := map[string]any{}
	for k, v := range n {
		if k != "kind" && k != "children" {
			rest[k] = v
		}
	}
	return table(rest, false)
}

func leafOnly(children []any) bool {
	for _, c := range children {
		if c.(map[string]any)["kind"] == "group" {
			return false
		}
	}
	return true
}

func (g *gen) nodes(depth int, parent string, list []any, level int) {
	for _, v := range list {
		n := v.(map[string]any)
		kind, _ := n["kind"].(string)
		if !kinds[kind] {
			g.line(depth, "-- a node of a kind vclu does not have ("+kind+"): the fixture keeps it for clients to skip")
			continue
		}
		children, _ := n["children"].([]any)
		if kind != "group" || len(children) == 0 {
			g.line(depth, parent+":"+kind+props(n))
			continue
		}
		if leafOnly(children) {
			g.line(depth, parent+":group"+props(n))
			for _, c := range children {
				cm := c.(map[string]any)
				ck, _ := cm["kind"].(string)
				if !kinds[ck] {
					g.line(depth+1, "-- a node of a kind vclu does not have ("+ck+")")
					continue
				}
				g.line(depth+1, ":"+ck+props(cm))
			}
			continue
		}
		name := "g"
		if level > 0 {
			name = "g" + strconv.Itoa(level+1)
		}
		g.line(depth, "do")
		g.line(depth+1, "local "+name+" = "+parent+":group"+props(n))
		g.nodes(depth+1, name, children, level+1)
		g.line(depth, "end")
	}
}

func main() {
	files, _ := filepath.Glob("pkg/scene/testdata/fixtures/*.json")
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		var fx struct {
			Title string         `json:"title"`
			Scene map[string]any `json:"scene"`
		}
		if err := json.Unmarshal(data, &fx); err != nil {
			panic(err)
		}
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		g := &gen{}
		g.line(0, "-- "+fx.Title+": pkg/scene/testdata/fixtures/"+name+".json drawn with Draw.")
		g.line(0, "-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.")
		g.line(0, "return function(s)")
		sc := fx.Scene
		g.line(1, fmt.Sprintf("s:size(%s, %s)", value(sc["w"]), value(sc["h"])))
		if bg, ok := sc["bg"]; ok {
			g.line(1, "s:bg("+value(bg)+")")
		}
		if fog, ok := sc["fog"]; ok {
			g.line(1, "s:fog("+value(fog)+")")
		}
		if i, ok := sc["i18n"].(map[string]any); ok {
			for _, lang := range keys(i) {
				g.line(1, "s:i18n{ "+key(lang)+" = {")
				strs := i[lang].(map[string]any)
				ks := make([]string, 0, len(strs))
				for k := range strs {
					ks = append(ks, k)
				}
				sort.Strings(ks)
				for _, k := range ks {
					g.line(2, "["+luastr.Quote(k)+"] = "+value(strs[k])+",")
				}
				g.line(1, "} }")
			}
		}
		if syms, ok := sc["symbols"].(map[string]any); ok {
			names := make([]string, 0, len(syms))
			for k := range syms {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, sn := range names {
				g.line(1, "do")
				g.line(2, "local sym = s:symbol("+luastr.Quote(sn)+")")
				g.nodes(2, "sym", syms[sn].(map[string]any)["nodes"].([]any), 1)
				g.line(1, "end")
			}
		}
		g.nodes(1, "s", sc["nodes"].([]any), 0)
		g.line(0, "end")
		if err := os.WriteFile("pkg/lua/testdata/scenes/"+name+".lua", []byte(g.b.String()), 0o644); err != nil {
			panic(err)
		}
	}
}
