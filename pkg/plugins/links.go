package plugins

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/luastr"
)

// DirectionToPlugin: a link that only carries the home object's value to the plugin.
const DirectionToPlugin = "to-plugin"

// linkPresets convert values between a plugin's object and a home object (PluginBindings.lua).
var linkPresets = map[string]bool{"onoff": true, "percent": true, "fraction": true}

// invertible: presets of a scale the user may invert per link (0 <-> 100)
var invertible = map[string]bool{"percent": true, "fraction": true}

var (
	linkObjectID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)
	linkTemplate = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_]{0,63})\}`)
	// a home object's path: registry or expose path, never a plugin's ("@ns/id")
	homePath = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:/-]{0,199}$`)
)

// Link: the user's choice in the wizard that the core keeps a plugin's object and a home
// object in step. The plugin never gets it.
type Link = config.PluginLink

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
	// the target is the user's pick, never a value the plugin fills
	if f.Readonly {
		return fmt.Errorf("form: %s: a field with bind cannot be readonly", at)
	}
	if f.Preset != "" && !linkPresets[f.Preset] {
		return fmt.Errorf("form: %s: preset %q unknown to this vclu (onoff, percent, fraction): %w", at, f.Preset, ErrNewerVclu)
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

func checkHomePath(s string) error {
	if !homePath.MatchString(s) || strings.Contains(s, "..") {
		return fmt.Errorf("%q is not a path of a home object", s)
	}
	return nil
}

// setLinks hands the links the user confirmed to the core (PluginBindings.lua), which applies
// them once the house is loaded; one the current form or config no longer makes is left out.
func (l *Loader) setLinks(pluginID, localDir string, cfg map[string]any, stored []Link) {
	links := []coreLink{}
	if len(stored) > 0 {
		form, _, err := ReadForm(localDir)
		if err != nil {
			log.Printf("[PLUGINS] %s: links not applied: %v", pluginID, err)
		}
		apply, waiting, dropped := ConfirmedLinks(form, cfg, stored)
		for _, a := range apply {
			links = append(links, coreLink{Link: a, ObjectTypes: form.fieldOf(a).ObjectTypes})
		}
		for _, d := range dropped {
			log.Printf("[PLUGINS] %s: link %s (%s -> %s) not applied: the form or settings changed; confirm it in the wizard", pluginID, d.Where(), d.Object, d.Target)
		}
		if len(waiting) > 0 {
			log.Printf("[PLUGINS] %s: %d link(s) wait for the wizard", pluginID, len(waiting))
		}
	}
	data, _ := json.Marshal(links)
	if _, err := l.luaExecutor.Execute(fmt.Sprintf(`PluginBindings:set(%s, JSON:decode(%s))`,
		luastr.Quote(pluginID), luastr.Quote(string(data)))); err != nil {
		log.Printf("[PLUGINS] %s: links: %v", pluginID, err)
	}
}

// coreLink: a link as the core gets it, with the object types its field takes, so a home
// object replaced by one of another type is not linked
type coreLink struct {
	Link
	ObjectTypes []string `json:"objectTypes,omitempty"`
}

func (f *Form) fieldOf(l Link) FormField {
	if l.Row == 0 {
		return f.Settings[l.Field]
	}
	if f.Devices == nil {
		return FormField{}
	}
	return f.Devices.Fields[l.Field]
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

func sameLink(a, b Link) bool {
	return a.Where() == b.Where() && a.Object == b.Object && a.Target == b.Target &&
		a.Preset == b.Preset && a.Direction == b.Direction
}

// ConfirmedLinks splits what the form makes of a config against the links the user confirmed:
// apply (confirmed and still made the same way, with the user's invert), waiting (made, not
// confirmed: a field that got bind in an update, a changed object id, preset or direction) and
// dropped (confirmed, no longer made so).
func ConfirmedLinks(form *Form, cfg map[string]any, stored []Link) (apply, waiting, dropped []Link) {
	var current []Link
	if form != nil {
		current, _ = form.Links(cfg)
	}
	used := make([]bool, len(stored))
	for _, c := range current {
		found := false
		for i, s := range stored {
			if !used[i] && sameLink(c, s) {
				used[i], found = true, true
				c.Invert = s.Invert && invertible[c.Preset]
				apply = append(apply, c)
				break
			}
		}
		if !found {
			waiting = append(waiting, c)
		}
	}
	for i, s := range stored {
		if !used[i] {
			dropped = append(dropped, s)
		}
	}
	return apply, waiting, dropped
}

// LinksToStore: the links a wizard save confirms. A step saved (settings: row 0, devices: rows
// above 0) confirms what it makes now, with invert for the fields named in invert (nil: as
// stored); a step not saved keeps what was confirmed and is still made.
func LinksToStore(form *Form, cfg map[string]any, stored []Link, settingsStep, devicesStep bool, invert []string) ([]Link, error) {
	saved := func(l Link) bool { return (l.Row > 0 && devicesStep) || (l.Row == 0 && settingsStep) }
	current, err := form.Links(cfg)
	if err != nil {
		return nil, err
	}
	keep, _, _ := ConfirmedLinks(form, cfg, stored)
	out := []Link{}
	for _, k := range keep {
		if !saved(k) {
			out = append(out, k)
		}
	}
	for _, c := range current {
		if !saved(c) {
			continue
		}
		if invert != nil {
			c.Invert = slices.Contains(invert, c.Where())
		} else {
			for _, k := range keep {
				if sameLink(c, k) {
					c.Invert = k.Invert
				}
			}
		}
		if c.Invert && !invertible[c.Preset] {
			return nil, fmt.Errorf("%s: invert is for a percent or fraction link", c.Where())
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Row < out[j].Row })
	return out, nil
}

// InstalledLinks: an installed plugin's links with its form now.
func (l *Loader) InstalledLinks(p config.InstalledPlugin) LinkSets {
	form, _, err := l.Form(p.ID)
	if err != nil {
		form = nil
	}
	return LinkSetsOf(form, p)
}

// LinkSetsOf: the installed plugin's links with form (its own or an update's).
func LinkSetsOf(form *Form, p config.InstalledPlugin) LinkSets {
	apply, waiting, dropped := ConfirmedLinks(form, p.Config, p.Links)
	return LinkSets{Apply: apply, Waiting: waiting, Dropped: dropped}
}

// LinkSets: a plugin's links by what the user confirmed (ConfirmedLinks).
type LinkSets struct{ Apply, Waiting, Dropped []Link }

// ViewLinks: the links applied as the core knows them, then those waiting for the wizard
// ("unconfirmed") and those no longer made ("dropped").
func ViewLinks(exec LuaExecutor, byPlugin map[string]LinkSets) map[string][]LinkView {
	apply := map[string][]Link{}
	for id, s := range byPlugin {
		if len(s.Apply) > 0 {
			apply[id] = s.Apply
		}
	}
	out := DescribeLinks(exec, apply)
	for id, s := range byPlugin {
		for _, l := range s.Waiting {
			out[id] = append(out[id], LinkView{Link: l, State: "unconfirmed"})
		}
		for _, l := range s.Dropped {
			out[id] = append(out[id], LinkView{Link: l, State: "dropped"})
		}
	}
	return out
}
