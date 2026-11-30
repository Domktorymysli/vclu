package plugins

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/luastr"
)

// ActionsKey: where the wizard keeps its actions step in a plugin's config, only to fill the
// step again; what runs is the code it writes (Plugin.getPlugin(id):action(...):remote()).
const ActionsKey = "_actions"

// AllActions is the step's "every action" switch, :action("*") in the module.
const AllActions = "*"

// Actions: the actions the installed plugin declares.
func (l *Loader) Actions(pluginID string) (ManifestActions, error) {
	m, err := l.diskManifest(pluginID)
	if err != nil {
		return nil, err
	}
	return m.Actions, nil
}

// ActionAccess is the wizard's actions step for one action, or for "*" (no roles).
type ActionAccess struct {
	Remote bool     `json:"remote"`
	Roles  []string `json:"roles"`
}

// SavedActionAccess: the step as saved in the config ("*" and each declared action), nothing
// reachable from the cloud for the rest.
func SavedActionAccess(declared ManifestActions, cfg map[string]any) map[string]ActionAccess {
	var saved map[string]json.RawMessage
	if raw, err := json.Marshal(cfg[ActionsKey]); err == nil {
		_ = json.Unmarshal(raw, &saved)
	}
	out := map[string]ActionAccess{}
	for _, name := range append([]string{AllActions}, declared.Names()...) {
		a := ActionAccess{Roles: []string{}}
		if raw, ok := saved[name]; ok {
			var s ActionAccess
			if json.Unmarshal(raw, &s) == nil {
				a = s
				if a.Roles == nil || name == AllActions {
					a.Roles = []string{}
				}
			}
		}
		out[name] = a
	}
	return out
}

// CheckActionAccess checks the step against the declared actions; errors by field
// ("add.roles"), nil when it is fine.
func CheckActionAccess(declared ManifestActions, in map[string]json.RawMessage) (map[string]ActionAccess, map[string]string) {
	out := map[string]ActionAccess{}
	bad := map[string]string{}
	names := declared.Names()
	for name := range in {
		if name != AllActions && !slices.Contains(names, name) {
			bad[name] = "not an action of this plugin"
		}
	}
	for _, name := range append([]string{AllActions}, names...) {
		raw, given := in[name]
		if !given {
			continue
		}
		var req struct {
			Remote bool `json:"remote"`
			Roles  any  `json:"roles"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			bad[name] = "invalid: " + err.Error()
			continue
		}
		a := ActionAccess{Remote: req.Remote, Roles: []string{}}
		if name == AllActions {
			if req.Roles != nil {
				bad[name+".roles"] = "roles are set per action"
			}
			out[name] = a
			continue
		}
		roles, err := roleList(req.Roles)
		if err != "" {
			bad[name+".roles"] = err
		}
		if a.Remote { // staying home needs no roles
			a.Roles = roles
		}
		out[name] = a
	}
	if len(bad) > 0 {
		return nil, bad
	}
	return out, nil
}

// ActionAccessCode: the module lines that grant the step's actions to the cloud, "" when none
// is reachable. Every value goes in quoted; names and roles are checked again here.
func ActionAccessCode(pluginID string, declared ManifestActions, access map[string]ActionAccess) string {
	v := accessVar(pluginID)
	all := access[AllActions].Remote
	var lines []string
	if all {
		lines = append(lines, "    "+v+`:action("*"):remote()`)
	}
	reachable := false
	for _, m := range declared { // in the manifest's order
		if !ValidActionName(m.Name) {
			continue
		}
		a := access[m.Name]
		roles := make([]string, 0, len(a.Roles))
		for _, r := range a.Roles {
			if dashRole.MatchString(r) {
				roles = append(roles, luastr.Quote(r))
			}
		}
		line := "    " + v + ":action(" + luastr.Quote(m.Name) + ")"
		// refused roles close the action, as in Lua: without them it would open to everyone
		open := a.Remote && (len(a.Roles) == 0 || len(roles) > 0)
		switch {
		case all && !open:
			lines = append(lines, line+":remote(false)")
			continue
		case !open:
			continue
		case len(roles) > 0:
			lines = append(lines, line+":remote():roles("+strings.Join(roles, ", ")+")")
		case !all:
			lines = append(lines, line+":remote()")
		}
		reachable = true
	}
	// "*" stands for actions a new version adds too: kept even when every listed one stays home
	if !reachable && !all {
		return ""
	}
	return "-- Akcje pluginu z chmury (kreator pluginu): \"*\" to wszystkie akcje, nazwa wygrywa z \"*\";\n" +
		"-- :remote(false) zostawia akcję w domu, :roles z chmury (bez :roles: wszyscy domownicy). Zmieniaj śmiało.\n" +
		fmt.Sprintf("local %s = Plugin.getPlugin(%s)\n", v, luastr.Quote(pluginID)) +
		"if " + v + " then\n" + strings.Join(lines, "\n") + "\nend\n"
}
