package main

import (
	"encoding/json"
	"log"
	"path/filepath"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/history"
	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
)

// startAutomations runs sandboxed automations from <clu>/automations on their own goroutine,
// fed by the main engine's state changes. It returns nil when they are switched off.
func startAutomations(cluDir string, le *vclulua.LuaEngine, access *accesscontrol.Manager, roles memberRoles, hist *history.Store, stop <-chan struct{}) *automation.Engine {
	opts := automation.Options{
		Dir:  filepath.Join(cluDir, "automations"),
		Host: vclulua.AutomationHost{Engine: le},
		Access: func(author, path string) string {
			level := automationAccess(cluDir, access, author, path)
			if !strings.HasPrefix(author, "cloud:") || level == automation.LevelHidden {
				return level
			}
			return string(lower(accesscontrol.AccessLevel(level), accesscontrol.AccessLevel(memberLevel(le, roles, author, path))))
		},
		OnPause: func(ids []string, why string) {
			log.Printf("[Automations] paused %v: %s", ids, why)
		},
		OnEvent: func(ev automation.Event) { recordAutomationEvent(hist, ev) },
	}
	if mc, _ := config.ReadMasterConfig(cluDir); mc != nil && mc.Automations != nil {
		if mc.Automations.Disabled {
			log.Println("[Automations] disabled in the configuration")
			return nil
		}
		if lat, lon := mc.Automations.Latitude, mc.Automations.Longitude; lat != nil && lon != nil {
			opts.Lat, opts.Lon, opts.HasLocation = *lat, *lon, true
		}
	}
	engine, err := automation.New(opts)
	if err != nil {
		log.Printf("[Automations] not started: %v", err)
		return nil
	}
	le.SetAutomationStateHandler(engine.StateChanged)
	go engine.Run(stop)
	return engine
}

// automationAccess is the Automations column for path; an automation an agent wrote gets no
// more than that agent may, and nothing once the agent is gone.
func automationAccess(cluDir string, access *accesscontrol.Manager, author, path string) string {
	if access == nil {
		return automation.LevelHidden
	}
	level := access.GetAccess(accesscontrol.IntegrationAutomations, path)
	botID, ok := strings.CutPrefix(author, "agent:")
	if !ok || level == accesscontrol.AccessHidden {
		return string(level)
	}
	mc, _ := config.ReadMasterConfig(cluDir)
	if mc == nil || mc.MCP == nil {
		return automation.LevelHidden
	}
	for _, bot := range mc.MCP.Bots {
		if bot.ID == botID {
			if len(bot.Profiles) == 0 {
				return automation.LevelHidden
			}
			return string(lower(level, access.ResolveAccess(bot.Profiles, path)))
		}
	}
	return automation.LevelHidden
}

func lower(a, b accesscontrol.AccessLevel) accesscontrol.AccessLevel {
	order := map[accesscontrol.AccessLevel]int{accesscontrol.AccessHidden: 0, accesscontrol.AccessReadonly: 1, accesscontrol.AccessFull: 2}
	if order[a] < order[b] {
		return a
	}
	return b
}

// recordAutomationEvent puts who created, changed, switched or deleted an automation into the
// house history, under automations/<id>.
func recordAutomationEvent(hist *history.Store, ev automation.Event) {
	if hist == nil {
		return
	}
	origin := "system"
	switch {
	case strings.HasPrefix(ev.Actor, "user:"):
		origin = "web"
	case strings.HasPrefix(ev.Actor, "agent:"):
		origin = "mcp"
	case strings.HasPrefix(ev.Actor, "cloud:"):
		origin = "remote"
	}
	path := "automations/" + ev.ID
	if ev.ID == "" { // pause and resume of all of them
		path = "automations"
	}
	// Switching reads as off -> on; the rest as what happened. Old is never nil: history drops
	// a path's first entry without one.
	old, value := "-", ev.Action
	switch ev.Action {
	case "enabled":
		old, value = "off", "on"
	case "disabled":
		old, value = "on", "off"
	case "paused":
		old, value = "running", "paused"
	case "resumed":
		old, value = "paused", "running"
	}
	hist.RecordChange(history.Entry{Path: path, Value: value, Old: old, Origin: origin, Actor: ev.Actor})
}

// memberRoles are the home's roles of a cloud user from the members list the local tokens
// keep (web.LocalAccess.MemberRoles); member is false for someone not in it.
type memberRoles func(user string) (roles []string, member, known bool)

// memberLevel is what user could do with path from the app (Cloud._memberLevel): hidden for
// someone not in the last members list, and for everyone without one.
func memberLevel(le *vclulua.LuaEngine, roles memberRoles, user, path string) string {
	if roles == nil {
		return automation.LevelHidden
	}
	rs, member, _ := roles(user)
	if !member {
		return automation.LevelHidden
	}
	if rs == nil {
		rs = []string{}
	}
	raw, _ := json.Marshal(rs)
	res, err := le.Call("Cloud._memberLevel", path, string(raw))
	if err != nil {
		return automation.LevelHidden
	}
	switch res {
	case automation.LevelFull, automation.LevelReadonly:
		return res
	}
	return automation.LevelHidden
}

// automationMembers has the automations check again what their authors may do after each
// members list; next is the local tokens' handler, which keeps the list, or nil.
func automationMembers(next func(proto.Members), engine func() *automation.Engine) func(proto.Members) {
	return func(ms proto.Members) {
		if next != nil {
			next(ms)
		}
		if e := engine(); e != nil {
			e.AccessChanged()
		}
	}
}

// automationForgotten ends what cloud members' automations may do with the pairing.
func automationForgotten(next func(), engine func() *automation.Engine) func() {
	return func() {
		if next != nil {
			next()
		}
		if e := engine(); e != nil {
			e.AccessChanged()
		}
	}
}
