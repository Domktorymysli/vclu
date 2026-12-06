package scene

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// A fixture is a widget as a client gets it: the scene from the definition, the values of one
// poll, and what a client must make of them. The panel, Android and iOS test against the same
// files; the scenes were drawn by the prototype renderer, which gave the regions below.
type fixture struct {
	Widget  string              `json:"widget"`
	Title   string              `json:"title"`
	Scene   map[string]any      `json:"scene"`
	Values  map[string]any      `json:"values"`
	Regions map[string][]Region `json:"regions"`
	Errors  []string            `json:"errors,omitempty"` // paths Validate reports; a client still draws the rest
}

func loadFixtures(t *testing.T) map[string]fixture {
	t.Helper()
	files, err := filepath.Glob("testdata/fixtures/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	out := map[string]fixture{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var fx fixture
		if err := json.Unmarshal(data, &fx); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out[strings.TrimSuffix(filepath.Base(f), ".json")] = fx
	}
	return out
}

func TestContract_Scene_FixturesValidate(t *testing.T) {
	for name, fx := range loadFixtures(t) {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, err := range Validate(fx.Scene) {
				got = append(got, err.(Error).Path)
				if !slices.Contains(fx.Errors, err.(Error).Path) {
					t.Errorf("unexpected: %v", err)
				}
			}
			for _, want := range fx.Errors {
				if !slices.Contains(got, want) {
					t.Errorf("Validate did not report %s", want)
				}
			}
			if v, _ := number(fx.Scene["draw"]); int(v) != NeededVersion(fx.Scene) {
				t.Errorf("draw = %v, the scene needs %d", fx.Scene["draw"], NeededVersion(fx.Scene))
			}
		})
	}
}

// The regions are where the two implementations meet: the prototype renderer drew them, this
// package walks the scene. Same ids, order, labels in both languages, actions and arguments.
func TestContract_Scene_FixturesRegions(t *testing.T) {
	for name, fx := range loadFixtures(t) {
		for _, lang := range []string{"pl", "en"} {
			t.Run(name+"/"+lang, func(t *testing.T) {
				i18n := map[string]map[string]string{}
				if m, ok := fx.Scene["i18n"].(map[string]any); ok {
					for l, strs := range m {
						i18n[l] = map[string]string{}
						for k, v := range strs.(map[string]any) {
							i18n[l][k] = v.(string)
						}
					}
				}
				got := Regions(fx.Scene, &Ctx{Values: fx.Values, Lang: lang, I18n: i18n, Theme: Themes["dark"]})
				if len(got) == 0 {
					t.Fatal("no regions")
				}
				if !reflect.DeepEqual(roundTrip(t, got), roundTrip(t, fx.Regions[lang])) {
					g, _ := json.MarshalIndent(got, "", " ")
					w, _ := json.MarshalIndent(fx.Regions[lang], "", " ")
					t.Errorf("regions differ\ngot:  %s\nwant: %s", g, w)
				}
				for _, r := range got {
					if r.Label == "" {
						t.Errorf("%s has no label", r.ID)
					}
				}
			})
		}
	}
}

// Every Polish string a viewer reads in a region has its English in the scene.
func TestContract_Scene_FixturesTranslated(t *testing.T) {
	for name, fx := range loadFixtures(t) {
		pl, en := fx.Regions["pl"], fx.Regions["en"]
		for i := range pl {
			if strings.ContainsAny(pl[i].Label, "ąćęłńóśźżĄĆĘŁŃÓŚŹŻ") && pl[i].Label == en[i].Label {
				t.Errorf("%s: %s %q has no English", name, pl[i].ID, pl[i].Label)
			}
		}
	}
}

func roundTrip(t *testing.T, v any) any {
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
