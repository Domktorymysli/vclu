package plugins

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// plugin.json on plugin API 2 may give the plugin a page under Integracje in the panel (#409):
//
//	"panel": {"name": {"pl": "Zakupy", "en": "Shopping"}, "icon": "cart", "dashboard": "lista"}
//
// The panel draws the page: its header and the declared dashboard, nothing of the plugin's own.

const maxPanelName = 32

//go:embed bootstrap_icons.txt
var bootstrapIconList string

// bootstrapIcons: the names of the panel's icon set (web/static/vendor/bootstrap-icons).
var bootstrapIcons = func() map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Fields(bootstrapIconList) {
		out[n] = true
	}
	return out
}()

// builtinIntegrations: the icons and names of the panel's own Integracje entries, which a
// plugin's entry may not take, so it never looks like one of them.
var (
	builtinIntegrationIcons = []string{"cpu", "shield-exclamation", "broadcast", "apple", "diagram-3", "robot", "key", "cloud", "stack"}
	builtinIntegrationNames = []string{"grenton", "satel", "mqtt", "homekit", "matter", "mcp", "klienci", "klienci api", "clients",
		"api clients", "chmura", "cloud", "vclu", "integracje", "integrations"}
)

// KnownIcon: name is an icon of the panel's set.
func KnownIcon(name string) bool { return bootstrapIcons[name] }

// ManifestPanel is plugin.json's "panel": the plugin's entry under Integracje.
type ManifestPanel struct {
	Name      LocalText `json:"name"`
	Icon      string    `json:"icon"`
	Dashboard string    `json:"dashboard"` // one of the plugin's declared dashboards
}

// readPanel checks "panel" against the manifest's own dashboards.
func readPanel(v json.RawMessage, dashboards ManifestDashboards) (*ManifestPanel, error) {
	var p ManifestPanel
	if err := decodeStrict("panel", v, &p); err != nil {
		return nil, err
	}
	if p.Name.Text == "" && (p.Name.PL == "" || p.Name.EN == "") {
		return nil, fmt.Errorf(`panel.name: a text or {"pl", "en"}, both given`)
	}
	for _, s := range p.Name.each() {
		if !plainText(s, maxPanelName) || strings.ContainsAny(s, "<>") {
			return nil, fmt.Errorf("panel.name: up to %d characters on one line, without < or >", maxPanelName)
		}
		if mixedScripts(s) {
			return nil, fmt.Errorf("panel.name: %q mixes Latin letters with another alphabet's", s)
		}
		if slices.Contains(builtinIntegrationNames, strings.ToLower(strings.TrimSpace(s))) {
			return nil, fmt.Errorf("panel.name: %q is the name of one of the panel's own integrations", s)
		}
	}
	if !KnownIcon(p.Icon) {
		return nil, fmt.Errorf("panel.icon: %q is not an icon of the panel's set (Bootstrap Icons, without \"bi-\")", p.Icon)
	}
	if slices.Contains(builtinIntegrationIcons, strings.ReplaceAll(p.Icon, "-fill", "")) {
		return nil, fmt.Errorf("panel.icon: %q is the icon of one of the panel's own integrations", p.Icon)
	}
	if !slices.ContainsFunc(dashboards, func(d ManifestDashboard) bool { return d.ID == p.Dashboard }) {
		return nil, fmt.Errorf(`panel.dashboard: %q is not among the plugin's "dashboards"`, p.Dashboard)
	}
	return &p, nil
}

// mixedScripts: Latin letters next to Cyrillic or Greek ones, which look the same ("Satеl").
func mixedScripts(s string) bool {
	latin := strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Latin, r) })
	return latin && strings.ContainsFunc(s, func(r rune) bool { return unicode.In(r, unicode.Cyrillic, unicode.Greek) })
}

// Manifest: the installed plugin's plugin.json as its files on disk give it.
func (l *Loader) Manifest(pluginID string) (PluginManifest, error) { return l.diskManifest(pluginID) }
