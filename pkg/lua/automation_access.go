package lua

import (
	"encoding/json"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/config"
)

// MemberRoles are the home's roles of a cloud user from the members list the local tokens
// keep (web.LocalAccess.MemberRoles); member is false for someone not in it.
type MemberRoles func(user string) (roles []string, member, known bool)

// AutomationAccess is what an automation may do with a device: the Automations column,
// lowered to what its author may do. An agent's gets no more than the bot's profiles, a
// cloud member's no more than the app gives them; nothing when its source may not write them.
type AutomationAccess struct {
	CluDir  string // for the bots in .vclu.json
	Access  *accesscontrol.Manager
	Engine  *LuaEngine
	Members MemberRoles // nil without local access: members' automations reach nothing
}

// Level is the access of author's automation to path: full, readonly or hidden.
func (a AutomationAccess) Level(author, path string) string {
	level := a.column(author, path)
	if !strings.HasPrefix(author, "cloud:") || level == accesscontrol.AccessHidden {
		return string(level)
	}
	if !config.AutomationsAppOn(a.CluDir) {
		return string(accesscontrol.AccessHidden)
	}
	return string(lowerAccess(level, accesscontrol.AccessLevel(a.MemberLevel(author, path))))
}

// column is the Automations column for path; an automation an agent wrote gets no more than
// that agent may, and nothing once the agent is gone.
func (a AutomationAccess) column(author, path string) accesscontrol.AccessLevel {
	level := a.Column(path)
	botID, ok := strings.CutPrefix(author, "agent:")
	if !ok || level == accesscontrol.AccessHidden {
		return level
	}
	mc, _ := config.ReadMasterConfig(a.CluDir)
	if mc == nil || mc.MCP == nil {
		return accesscontrol.AccessHidden
	}
	for _, bot := range mc.MCP.Bots {
		if bot.ID == botID {
			if len(bot.Profiles) == 0 || bot.AutomationsMode() == config.BotAutomationsOff {
				return accesscontrol.AccessHidden
			}
			return lowerAccess(level, a.Access.ResolveAccess(bot.Profiles, path))
		}
	}
	return accesscontrol.AccessHidden
}

// Column is path's level for automations: what Lua's expose(...):automations() says, else the
// Automations column of the Access page (hidden without one). Hidden when Lua cannot be asked: it
// may be closing what the page opens.
func (a AutomationAccess) Column(path string) accesscontrol.AccessLevel {
	if a.Engine != nil {
		res, err := a.Engine.Call("Automations.luaLevel", path)
		if err != nil {
			return accesscontrol.AccessHidden
		}
		switch l := accesscontrol.AccessLevel(res); l {
		case accesscontrol.AccessFull, accesscontrol.AccessReadonly, accesscontrol.AccessHidden:
			return l
		}
	}
	if a.Access == nil {
		return accesscontrol.AccessHidden
	}
	return a.Access.GetAccess(accesscontrol.IntegrationAutomations, path)
}

// MemberLevel is what user could do with path from the app (Cloud._memberLevel): hidden for
// someone not in the last members list, and for everyone without one.
func (a AutomationAccess) MemberLevel(user, path string) string {
	if a.Members == nil || a.Engine == nil {
		return automation.LevelHidden
	}
	rs, member, _ := a.Members(user)
	if !member {
		return automation.LevelHidden
	}
	if rs == nil {
		rs = []string{}
	}
	raw, _ := json.Marshal(rs)
	res, err := a.Engine.Call("Cloud._memberLevel", path, string(raw))
	if err != nil {
		return automation.LevelHidden
	}
	switch res {
	case automation.LevelFull, automation.LevelReadonly:
		return res
	}
	return automation.LevelHidden
}

func lowerAccess(a, b accesscontrol.AccessLevel) accesscontrol.AccessLevel {
	order := map[accesscontrol.AccessLevel]int{accesscontrol.AccessHidden: 0, accesscontrol.AccessReadonly: 1, accesscontrol.AccessFull: 2}
	if order[a] < order[b] {
		return a
	}
	return b
}
