package main

import (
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
// fed by the main engine's state changes. With the home's switch off the engine runs empty, so
// the panel can turn it on; nil only when it could not start.
func startAutomations(cluDir string, le *vclulua.LuaEngine, access *accesscontrol.Manager, roles vclulua.MemberRoles, hist *history.Store, stop <-chan struct{}) *automation.Engine {
	opts := automation.Options{
		Dir:    filepath.Join(cluDir, "automations"),
		Host:   vclulua.AutomationHost{Engine: le},
		Access: vclulua.AutomationAccess{CluDir: cluDir, Access: access, Engine: le, Members: roles}.Level,
		OnPause: func(ids []string, why string) {
			log.Printf("[Automations] paused %v: %s", ids, why)
		},
		OnEvent: func(ev automation.Event) { recordAutomationEvent(hist, ev) },
	}
	on, err := config.DecideAutomations(cluDir)
	if err != nil {
		log.Printf("[Automations] switch not read: %v", err)
	}
	if opts.Off = !on; opts.Off {
		log.Println("[Automations] switched off for this home")
	}
	if mc, _ := config.ReadMasterConfig(cluDir); mc != nil && mc.Automations != nil {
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

// automationViewer is whether a home member may see path in the app: through the tunnel they
// see another's automation only on devices they all see.
func automationViewer(le *vclulua.LuaEngine, roles vclulua.MemberRoles) func(actor, path string) bool {
	a := vclulua.AutomationAccess{Engine: le, Members: roles}
	return func(actor, path string) bool { return a.MemberLevel(actor, path) != automation.LevelHidden }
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
