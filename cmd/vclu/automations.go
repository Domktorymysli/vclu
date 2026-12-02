package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/history"
	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
)

// startAutomations runs sandboxed automations from <clu>/automations on their own goroutine,
// fed by the main engine's state changes. It returns nil when they are switched off.
func startAutomations(cluDir string, le *vclulua.LuaEngine, access *accesscontrol.Manager, people *cloudPeople, hist *history.Store, stop <-chan struct{}) *automation.Engine {
	opts := automation.Options{
		Dir:  filepath.Join(cluDir, "automations"),
		Host: vclulua.AutomationHost{Engine: le},
		Access: func(author, path string) string {
			level := automationAccess(cluDir, access, author, path)
			if !strings.HasPrefix(author, "cloud:") || level == automation.LevelHidden {
				return level
			}
			return string(lower(accesscontrol.AccessLevel(level), accesscontrol.AccessLevel(people.level(le, author, path))))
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

// cloudPeople is the cloud's last members list, for automations written in the app: one by
// cloud:<id> gets no more than that person could do from the app (Cloud._memberLevel), and
// nothing once they are not in the list. Kept in cloud-members.json, so the automations go on
// while the cloud is away.
type cloudPeople struct {
	file    string
	mu      sync.RWMutex
	saving  sync.Mutex // one set at a time, so an older list is never written last
	version int64
	roles   map[string][]string // user → the home's roles; absent: not a member
}

func loadCloudPeople(cluDir string) *cloudPeople {
	p := &cloudPeople{file: filepath.Join(cluDir, "cloud-members.json")}
	if raw, err := os.ReadFile(p.file); err == nil {
		var ms proto.Members
		if json.Unmarshal(raw, &ms) == nil {
			p.apply(ms)
		}
	}
	return p
}

// set takes a members list from the cloud; an older one than the last is ignored.
func (p *cloudPeople) set(ms proto.Members) bool {
	p.saving.Lock()
	defer p.saving.Unlock()
	p.mu.RLock()
	stale := p.roles != nil && ms.Version < p.version
	p.mu.RUnlock()
	if stale {
		return false
	}
	p.apply(ms)
	if raw, err := json.Marshal(ms); err == nil {
		if err := automation.WriteFile(p.file, raw, 0o600); err != nil {
			log.Printf("[Automations] members: %v", err)
		}
	}
	return true
}

func (p *cloudPeople) apply(ms proto.Members) {
	roles := make(map[string][]string, len(ms.Members))
	for _, m := range ms.Members {
		r := m.Roles
		if r == nil {
			r = []string{}
		}
		roles[m.User] = r
	}
	p.mu.Lock()
	p.roles, p.version = roles, ms.Version
	p.mu.Unlock()
}

// forget drops the list with the pairing: no cloud member reaches anything.
func (p *cloudPeople) forget() {
	p.mu.Lock()
	p.roles, p.version = nil, 0
	p.mu.Unlock()
	_ = os.Remove(p.file)
}

func (p *cloudPeople) level(le *vclulua.LuaEngine, user, path string) string {
	p.mu.RLock()
	roles, ok := p.roles[user]
	p.mu.RUnlock()
	if !ok {
		return automation.LevelHidden
	}
	raw, _ := json.Marshal(roles)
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

// automationMembers also gives each members list to the automations, which check again what
// their authors may do; next is the local tokens' handler, or nil.
func automationMembers(next func(proto.Members), people *cloudPeople, engine func() *automation.Engine) func(proto.Members) {
	return func(ms proto.Members) {
		if next != nil {
			next(ms)
		}
		if people.set(ms) {
			if e := engine(); e != nil {
				go e.AccessChanged() // not on the cloud's read loop: it waits for the engine
			}
		}
	}
}

// automationForgotten ends what cloud members' automations may do with the pairing.
func automationForgotten(next func(), people *cloudPeople, engine func() *automation.Engine) func() {
	return func() {
		if next != nil {
			next()
		}
		people.forget()
		if e := engine(); e != nil {
			go e.AccessChanged()
		}
	}
}
