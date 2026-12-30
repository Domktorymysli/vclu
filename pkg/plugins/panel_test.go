package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const panelDashboards = `"dashboards": [{"id": "lista", "name": "Zakupy"}]`

func panelManifest(panel string) string {
	return `{"id": "zakupy", "api": 2, "permissions": {}, ` + panelDashboards + `, "panel": ` + panel + `}`
}

func TestManifestPanel(t *testing.T) {
	var m PluginManifest
	if err := json.Unmarshal([]byte(panelManifest(`{"name": {"pl": "Zakupy", "en": "Shopping"}, "icon": "cart", "dashboard": "lista"}`)), &m); err != nil {
		t.Fatal(err)
	}
	if m.Panel == nil || m.Panel.Name.In("en") != "Shopping" || m.Panel.Icon != "cart" || m.Panel.Dashboard != "lista" {
		t.Fatalf("panel: %+v", m.Panel)
	}
	if len(m.UnknownKeys()) != 0 {
		t.Errorf("panel logged as unknown: %v", m.UnknownKeys())
	}

	for what, panel := range map[string]string{
		"not an object":        `"lista"`,
		"unknown key":          `{"name": "Zakupy", "icon": "cart", "dashboard": "lista", "html": "<b>x</b>"}`,
		"key in caps":          `{"Name": "Zakupy", "icon": "cart", "dashboard": "lista"}`,
		"no name":              `{"icon": "cart", "dashboard": "lista"}`,
		"empty name":           `{"name": {"pl": "", "en": "Shopping"}, "icon": "cart", "dashboard": "lista"}`,
		"long name":            `{"name": "` + strings.Repeat("ż", maxPanelName+1) + `", "icon": "cart", "dashboard": "lista"}`,
		"newline":              `{"name": "Zakupy\nlista", "icon": "cart", "dashboard": "lista"}`,
		"markup":               `{"name": "<img src=x onerror=alert(1)>", "icon": "cart", "dashboard": "lista"}`,
		"rtl override":         `{"name": "Zakupy\u202e", "icon": "cart", "dashboard": "lista"}`,
		"built-in name":        `{"name": {"pl": "Satel", "en": "Satel"}, "icon": "cart", "dashboard": "lista"}`,
		"built-in name 2":      `{"name": {"pl": "Zakupy", "en": " grenton "}, "icon": "cart", "dashboard": "lista"}`,
		"unknown icon":         `{"name": "Zakupy", "icon": "no-such-icon", "dashboard": "lista"}`,
		"prefixed icon":        `{"name": "Zakupy", "icon": "bi-cart", "dashboard": "lista"}`,
		"icon injection":       `{"name": "Zakupy", "icon": "cart\" onclick=\"x", "dashboard": "lista"}`,
		"built-in icon":        `{"name": "Zakupy", "icon": "cpu", "dashboard": "lista"}`,
		"its filled form":      `{"name": "Zakupy", "icon": "cloud-fill", "dashboard": "lista"}`,
		"filled in the middle": `{"name": "Zakupy", "icon": "shield-fill-exclamation", "dashboard": "lista"}`,
		"mixed alphabets":      `{"name": "Sat\u0435l", "icon": "cart", "dashboard": "lista"}`,
		"built-in title":       `{"name": {"pl": "Klienci API", "en": "Shopping"}, "icon": "cart", "dashboard": "lista"}`,
		"undeclared":           `{"name": "Zakupy", "icon": "cart", "dashboard": "inna"}`,
		"another's id":         `{"name": "Zakupy", "icon": "cart", "dashboard": "other_lista"}`,
		"no dashboard":         `{"name": "Zakupy", "icon": "cart"}`,
	} {
		var m PluginManifest
		err := json.Unmarshal([]byte(panelManifest(panel)), &m)
		if err == nil {
			t.Errorf("%s: accepted", what)
			continue
		}
		if what == "unknown key" && !errors.Is(err, ErrNewerVclu) {
			t.Errorf("unknown key: %v, want ErrNewerVclu", err)
		}
	}

	// without dashboards there is nothing to point at
	var none PluginManifest
	if err := json.Unmarshal([]byte(`{"id": "x", "api": 2, "permissions": {}, "panel": {"name": "X", "icon": "cart", "dashboard": "lista"}}`), &none); err == nil {
		t.Error("panel without dashboards accepted")
	}
	// plugin API 1 has no page: the key is read on API 2 only
	var api1 PluginManifest
	if err := json.Unmarshal([]byte(`{"id": "x", "panel": {"name": "X", "icon": "cpu", "dashboard": "nope"}}`), &api1); err != nil || api1.Panel != nil {
		t.Errorf("API 1: %v %+v", err, api1.Panel)
	}
	var null PluginManifest
	if err := json.Unmarshal([]byte(panelManifest(`null`)), &null); err != nil || null.Panel != nil {
		t.Errorf("null: %v %+v", err, null.Panel)
	}
}

// The icon list is the panel's vendored set: regenerate it when Bootstrap Icons is updated
// (grep -o '^\.bi-[a-z0-9-]*::before' bootstrap-icons.css | sed 's/^\.bi-//; s/::before$//' | sort -u).
func TestPanelIconsMatchVendoredSet(t *testing.T) {
	css, err := os.ReadFile("../../web/static/vendor/bootstrap-icons/font/bootstrap-icons.css")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, m := range regexp.MustCompile(`(?m)^\.bi-([a-z0-9-]+)::before`).FindAllStringSubmatch(string(css), -1) {
		want = append(want, m[1])
	}
	slices.Sort(want)
	want = slices.Compact(want)
	got := strings.Fields(bootstrapIconList)
	if !slices.Equal(got, want) {
		t.Fatalf("bootstrap_icons.txt has %d names, the vendored CSS %d", len(got), len(want))
	}
	for _, icon := range builtinIntegrationIcons {
		if !KnownIcon(icon) {
			t.Errorf("built-in icon %q is not in the set", icon)
		}
	}
}
