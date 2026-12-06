package plugins

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/luastr"
)

// DirectionToPlugin: a link that only carries the home object's value to the plugin.
const DirectionToPlugin = "to-plugin"

// linkPresets convert values between a plugin's object and a home object (PluginBindings.lua).
var linkPresets = map[string]bool{"onoff": true, "percent": true, "fraction": true, "percent_inv": true}

var (
	linkObjectID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)
	linkTemplate = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_]{0,63})\}`)
	// a home object's path: registry or expose path, never a plugin's ("@ns/id")
	homePath = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:/-]{0,199}$`)
)

// Link: the user's choice in the wizard that the core keeps a plugin's object and a home
// object in step. The plugin never gets it.
type Link struct {
	Field     string `json:"field"`
	Row       int    `json:"row,omitempty"` // 1-based device row; 0 for a setting
	Object    string `json:"object"`        // the plugin's control or sensor
	Target    string `json:"target"`        // the home object's path
	Preset    string `json:"preset,omitempty"`
	Direction string `json:"direction,omitempty"`
}

func checkLinkField(at string, f FormField, fields map[string]FormField, rows bool) error {
	if f.Bind == "" {
		if f.Preset != "" || f.Direction != "" {
			return fmt.Errorf("form: %s: preset and direction go with bind", at)
		}
		return nil
	}
	if f.Type != "object" {
		return fmt.Errorf("form: %s: bind is for an object field", at)
	}
	if f.Preset != "" && !linkPresets[f.Preset] {
		return fmt.Errorf("form: %s: preset %q unknown to this vclu (onoff, percent, fraction, percent_inv): %w", at, f.Preset, ErrNewerVclu)
	}
	if f.Direction != "" && f.Direction != DirectionToPlugin {
		return fmt.Errorf("form: %s: direction %q unknown to this vclu (to-plugin): %w", at, f.Direction, ErrNewerVclu)
	}
	for _, m := range linkTemplate.FindAllStringSubmatch(f.Bind, -1) {
		if !rows {
			return fmt.Errorf("form: %s: bind {%s}: a setting binds one fixed id", at, m[1])
		}
		other, ok := fields[m[1]]
		if !ok || other.Type == "secret" || other.Type == "object" {
			return fmt.Errorf("form: %s: bind {%s}: not a text, number or option field of the row", at, m[1])
		}
	}
	if !linkObjectID.MatchString(linkTemplate.ReplaceAllString(f.Bind, "x")) {
		return fmt.Errorf("form: %s: bind: letters, digits, _ . : - and {field}", at)
	}
	return nil
}

// Links: the links a saved config makes, settings first, then the device rows in order. A
// row whose values do not make the plugin's object id refuses the config.
func (f *Form) Links(cfg map[string]any) ([]Link, error) {
	var out []Link
	for _, name := range sortedFields(f.Settings) {
		if l, ok := link(name, 0, f.Settings[name], cfg); ok {
			if err := checkHomePath(l.Target); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			out = append(out, l)
		}
	}
	if f.Devices == nil {
		return out, nil
	}
	rows, _ := cfg[DevicesKey].([]any)
	names := sortedFields(f.Devices.Fields)
	for i, r := range rows {
		row, _ := r.(map[string]any)
		for _, name := range names {
			l, ok := link(name, i+1, f.Devices.Fields[name], row)
			if !ok {
				continue
			}
			if !linkObjectID.MatchString(l.Object) {
				return nil, fmt.Errorf("device %d: %s: %q is not an id of the plugin's object", i+1, name, l.Object)
			}
			if err := checkHomePath(l.Target); err != nil {
				return nil, fmt.Errorf("device %d: %s: %w", i+1, name, err)
			}
			out = append(out, l)
		}
	}
	return out, nil
}

func link(name string, row int, f FormField, values map[string]any) (Link, bool) {
	target, _ := values[name].(string)
	if f.Bind == "" || target == "" {
		return Link{}, false
	}
	object := linkTemplate.ReplaceAllStringFunc(f.Bind, func(m string) string {
		v := values[m[1:len(m)-1]]
		if n, ok := v.(float64); ok && n == float64(int64(n)) {
			return fmt.Sprint(int64(n))
		}
		if v == nil {
			return ""
		}
		return fmt.Sprint(v)
	})
	return Link{Field: name, Row: row, Object: object, Target: target, Preset: f.Preset, Direction: f.Direction}, true
}

func sortedFields(fields map[string]FormField) []string {
	names := make([]string, 0, len(fields))
	for n := range fields {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Where: the link's field as the wizard names it ("lamp", "device 2: lamp").
func (l Link) Where() string {
	if l.Row == 0 {
		return l.Field
	}
	return fmt.Sprintf("device %d: %s", l.Row, l.Field)
}

func checkHomePath(s string) error {
	if !homePath.MatchString(s) || strings.Contains(s, "..") {
		return fmt.Errorf("%q is not a path of a home object", s)
	}
	return nil
}

// setLinks hands the plugin's links to the core (PluginBindings.lua), which applies them once
// the house is loaded; a config whose links do not check out applies none.
func (l *Loader) setLinks(pluginID, localDir string, cfg map[string]any) {
	var links []Link
	if form, _, err := ReadForm(localDir); err == nil && form != nil {
		if links, err = form.Links(cfg); err != nil {
			log.Printf("[PLUGINS] %s: links not applied: %v", pluginID, err)
			links = nil
		}
	}
	if links == nil {
		links = []Link{}
	}
	data, _ := json.Marshal(links)
	if _, err := l.luaExecutor.Execute(fmt.Sprintf(`PluginBindings:set(%s, JSON:decode(%s))`,
		luastr.Quote(pluginID), luastr.Quote(string(data)))); err != nil {
		log.Printf("[PLUGINS] %s: links: %v", pluginID, err)
	}
}

// CheckLinkTargets asks the core why a target of links cannot be linked now (read-only, hidden
// from integrations, not found), by the link's field (Where).
func CheckLinkTargets(exec LuaExecutor, links []Link) (map[string]string, error) {
	if exec == nil || len(links) == 0 {
		return nil, nil
	}
	data, _ := json.Marshal(links)
	out, err := exec.Execute(fmt.Sprintf(`return PluginBindings:check(JSON:decode(%s))`, luastr.Quote(string(data))))
	if err != nil {
		return nil, err
	}
	var byIndex map[string]string
	if err := json.Unmarshal([]byte(out), &byIndex); err != nil {
		return nil, fmt.Errorf("links: %w", err)
	}
	bad := map[string]string{}
	for i, l := range links {
		if why := byIndex[fmt.Sprint(i+1)]; why != "" {
			bad[l.Where()] = l.Target + ": " + why
		}
	}
	return bad, nil
}

// LinkView: a link as the plugins page shows it, with the target's name and whether the core
// keeps it now (on, skipped, waiting, off) and why not.
type LinkView struct {
	Link
	Name   string `json:"name,omitempty"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// DescribeLinks: the links of plugins with what the core knows of them; without Lua only the
// links ("off").
func DescribeLinks(exec LuaExecutor, byPlugin map[string][]Link) map[string][]LinkView {
	out := map[string][]LinkView{}
	for id, links := range byPlugin {
		for _, l := range links {
			out[id] = append(out[id], LinkView{Link: l, State: "off"})
		}
	}
	if exec == nil || len(out) == 0 {
		return out
	}
	data, _ := json.Marshal(byPlugin)
	res, err := exec.Execute(fmt.Sprintf(`return PluginBindings:describe(JSON:decode(%s))`, luastr.Quote(string(data))))
	if err != nil {
		return out
	}
	var known map[string][]struct{ Name, State, Reason string }
	if json.Unmarshal([]byte(res), &known) != nil {
		return out
	}
	for id, views := range out {
		for i := range views {
			if k := known[id]; i < len(k) {
				views[i].Name, views[i].State, views[i].Reason = k[i].Name, k[i].State, k[i].Reason
			}
		}
	}
	return out
}

// InstalledLinks: the links an installed plugin's saved config makes with its form now.
func (l *Loader) InstalledLinks(p config.InstalledPlugin) []Link {
	form, _, err := l.Form(p.ID)
	if err != nil || form == nil {
		return nil
	}
	links, _ := form.Links(p.Config)
	return links
}
