package lua

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/luastr"
	"github.com/Domktorymysli/vclu/pkg/scene"
)

// The nine widgets of pkg/scene/testdata/fixtures, drawn in Lua with Draw
// (testdata/scenes/*.lua) and added with section:scene: the definition carries the fixture's
// scene, the poll its values, and a client lists the fixture's regions from them. The fixtures are
// what the panel and the apps are tested against, so this is where the Lua side meets them.

type sceneFixture struct {
	Title   string                    `json:"title"`
	Scene   map[string]any            `json:"scene"`
	Values  map[string]any            `json:"values"`
	Regions map[string][]scene.Region `json:"regions"`
	Errors  []string                  `json:"errors"`
}

func loadSceneFixture(t *testing.T, name string) sceneFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("pkg", "scene", "testdata", "fixtures", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx sceneFixture
	if err := json.Unmarshal(data, &fx); err != nil {
		t.Fatal(err)
	}
	return fx
}

// luaLiteral writes a JSON value as a Lua table constructor.
func luaLiteral(v any) string {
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
			parts[i] = luaLiteral(e)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = "[" + luastr.Quote(k) + "] = " + luaLiteral(x[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	panic(fmt.Sprintf("%T", v))
}

// sceneActions lists the actions of a scene's taps and drags, its symbols' included.
func sceneActions(v any, out map[string]bool) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			sceneActions(e, out)
		}
	case map[string]any:
		for _, k := range []string{"tap", "drag"} {
			if r, ok := x[k].(map[string]any); ok {
				if a, ok := r["action"].(string); ok {
					out[a] = true
				}
			}
		}
		for _, e := range x {
			sceneActions(e, out)
		}
	}
}

var fixturePath = regexp.MustCompile(`^(.*)\[(\d+)\]\.kind$`)

// withoutNode removes the node at path (as Validate names it, "nodes[0].children[24].kind"):
// vclu never sends a kind it does not have, the fixtures carry one for clients to skip.
func withoutNode(t *testing.T, sc map[string]any, path string) {
	t.Helper()
	m := fixturePath.FindStringSubmatch(path)
	if m == nil {
		t.Fatalf("not a node's kind: %s", path)
	}
	segs := strings.Split(m[1], ".")
	var holder map[string]any = sc
	for _, seg := range segs[:len(segs)-1] {
		name, rest, _ := strings.Cut(seg, "[")
		next := holder[name]
		if rest != "" {
			i, _ := strconv.Atoi(strings.TrimSuffix(rest, "]"))
			next = next.([]any)[i]
		}
		holder = next.(map[string]any)
	}
	last := segs[len(segs)-1]
	list := holder[last].([]any)
	i, _ := strconv.Atoi(m[2])
	holder[last] = append(append([]any{}, list[:i]...), list[i+1:]...)
}

// sameJSON compares two decoded JSON values and names the first difference.
func sameJSON(a, b any, path string) string {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			return fmt.Sprintf("%s: %T, want an object", path, b)
		}
		keys := map[string]bool{}
		for k := range x {
			keys[k] = true
		}
		for k := range y {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			if d := sameJSON(x[k], y[k], path+"."+k); d != "" {
				return d
			}
		}
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return fmt.Sprintf("%s: %v, want %v", path, a, b)
		}
		for i := range x {
			if d := sameJSON(x[i], y[i], fmt.Sprintf("%s[%d]", path, i)); d != "" {
				return d
			}
		}
	case float64:
		y, ok := b.(float64)
		if !ok || x != y {
			return fmt.Sprintf("%s: %v, want %v", path, a, b)
		}
	default:
		if !reflect.DeepEqual(a, b) {
			return fmt.Sprintf("%s: %v, want %v", path, a, b)
		}
	}
	return ""
}

// buildFixture adds testdata/scenes/<name>.lua as a scene with the fixture's values and an
// action per region that records its calls in CALLS.
func buildFixture(t *testing.T, name string, fx sceneFixture) *LuaEngine {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("pkg", "lua", "testdata", "scenes", name+".lua"))
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	sceneActions(fx.Scene, actions)
	names := make([]string, 0, len(actions))
	for a := range actions {
		names = append(names, a)
	}
	sort.Strings(names)
	var fns []string
	for _, a := range names {
		fns = append(fns, fmt.Sprintf("[%s] = function(v) CALLS[#CALLS + 1] = { %s, v } end", luastr.Quote(a), luastr.Quote(a)))
	}
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, fmt.Sprintf(`
		_dashboards = {}; _dashboardOrder = {}; CALLS = {}
		V = %s
		local draw = (function() %s end)()
		Dashboard.new('fx'):section('Sceny', 'easel')
			:scene('w', %s, draw, { values = function() return V end, actions = { %s } })
		:build()`, luaLiteral(fx.Values), src, luastr.Quote(fx.Title), strings.Join(fns, ", ")))
	return engine
}

func sceneWidget(t *testing.T, engine *LuaEngine, dash, id string) map[string]any {
	t.Helper()
	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("`+dash+`")`, &def)
	w := def.widget(id)
	if w == nil {
		t.Fatalf("no widget %s", id)
	}
	return w
}

func i18nOf(sc map[string]any) map[string]map[string]string {
	out := map[string]map[string]string{}
	if m, ok := sc["i18n"].(map[string]any); ok {
		for l, strs := range m {
			out[l] = map[string]string{}
			for k, v := range strs.(map[string]any) {
				out[l][k] = v.(string)
			}
		}
	}
	return out
}

func TestContract_DashboardScene_Fixtures(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("pkg", "scene", "testdata", "fixtures", "*.json"))
	if len(files) != 9 {
		t.Fatalf("%d fixtures, want 9", len(files))
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		t.Run(name, func(t *testing.T) {
			fx := loadSceneFixture(t, name)
			engine := buildFixture(t, name, fx)
			w := sceneWidget(t, engine, "fx", "w")
			if w["type"] != "scene" || w["label"] != fx.Title || w["error"] != nil {
				t.Fatalf("widget = %v", w)
			}
			got, _ := w["scene"].(map[string]any)

			// the scene as the fixture has it, without the nodes of a kind vclu does not have
			want := fx.Scene
			for _, p := range fx.Errors {
				withoutNode(t, want, p)
			}
			if m, ok := want["symbols"].(map[string]any); ok && len(m) == 0 {
				delete(want, "symbols") // none is no symbols: a drawing without s:symbol has no key
			}
			if d := sameJSON(got, want, "scene"); d != "" {
				t.Fatalf("the scene differs from the fixture: %s", d)
			}
			if got["draw"] != float64(1) || scene.NeededVersion(got) != 1 {
				t.Errorf("draw = %v", got["draw"])
			}

			// the poll gives the variables, and nothing else
			var vals map[string]map[string]any
			dashJSON(t, engine, `Dashboard.API.getValues("fx")`, &vals)
			if !reflect.DeepEqual(vals["w"], fx.Values) {
				t.Errorf("values = %v, want %v", vals["w"], fx.Values)
			}

			// a client lists the fixture's regions from the definition and the poll
			for _, lang := range []string{"pl", "en"} {
				regions := scene.Regions(got, &scene.Ctx{Values: vals["w"], Lang: lang, I18n: i18nOf(got), Theme: scene.Themes["dark"]})
				wantR := fx.Regions[lang]
				if len(fx.Errors) > 0 {
					// a removed node moves the ids after it; the rest must hold
					for i := range regions {
						regions[i].ID = ""
					}
					wantR = append([]scene.Region{}, wantR...)
					for i := range wantR {
						wantR[i].ID = ""
					}
				}
				if d := sameJSON(roundTripJSON(t, regions), roundTripJSON(t, wantR), lang); d != "" {
					t.Errorf("regions: %s", d)
				}
			}
		})
	}
}

// Every region's action runs through the dashboard's action path with the value the region sends.
func TestContract_DashboardScene_FixtureActions(t *testing.T) {
	for _, name := range []string{"thermostat", "switchboard", "aquarium", "composite"} {
		t.Run(name, func(t *testing.T) {
			fx := loadSceneFixture(t, name)
			engine := buildFixture(t, name, fx)
			n := 0
			for _, r := range fx.Regions["pl"] {
				if r.Action == "" {
					continue
				}
				value := "nil"
				switch {
				case r.Kind == "drag":
					// the dragged value: the variable's own, inside the range
					value = luaLiteral(fx.Values[r.Bind])
				case r.Arg != nil:
					value = luaLiteral(r.Arg)
				}
				var res map[string]any
				dashJSON(t, engine, fmt.Sprintf(`Dashboard.API.executeAction("fx", "w", %s, %s, {})`, luastr.Quote(r.Action), value), &res)
				if res["success"] != true {
					t.Errorf("%s %s(%s): %v", r.ID, r.Action, value, res)
				}
				n++
			}
			if out := mustExec(t, engine, `return #CALLS`); out != strconv.Itoa(n) || n == 0 {
				t.Errorf("%s calls, want %d", out, n)
			}
		})
	}
}

func roundTripJSON(t *testing.T, v any) any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
