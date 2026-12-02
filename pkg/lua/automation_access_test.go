package lua_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/web"
)

// An agent's automation gets the Automations column, no more than its bot's profiles, and
// nothing once the bot is gone or has no profile.
func TestAutomationAccessOfAgents(t *testing.T) {
	dir := t.TempDir()
	access := accesscontrol.NewManager(dir)
	access.SetAccess(accesscontrol.IntegrationAutomations, "virt.salon", accesscontrol.AccessFull)
	access.SetAccess(accesscontrol.IntegrationAutomations, "virt.czujnik", accesscontrol.AccessFull)
	if err := access.SaveProfile("salon_only", accesscontrol.Profile{Default: accesscontrol.AccessHidden,
		Objects: map[string]accesscontrol.AccessLevel{"virt.salon": accesscontrol.AccessFull, "virt.czujnik": accesscontrol.AccessReadonly}}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(map[string]any{"mcp": map[string]any{"bots": []map[string]any{
		{"id": "bot1", "profiles": []string{"salon_only"}},
		{"id": "bot2", "profiles": []string{}},
	}}})
	if err := os.WriteFile(filepath.Join(dir, ".vclu.json"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	a := vclulua.AutomationAccess{CluDir: dir, Access: access}
	for _, c := range []struct{ author, path, want string }{
		{"user:admin", "virt.salon", automation.LevelFull},
		{"user:admin", "virt.inna", automation.LevelHidden},
		{"agent:bot1", "virt.salon", automation.LevelFull},
		{"agent:bot1", "virt.czujnik", automation.LevelReadonly},
		{"agent:bot2", "virt.salon", automation.LevelHidden},
		{"agent:gone", "virt.salon", automation.LevelHidden},
		{"cloud:7", "virt.salon", automation.LevelHidden}, // no members list
	} {
		if got := a.Level(c.author, c.path); got != c.want {
			t.Errorf("%s %s = %s, want %s", c.author, c.path, got, c.want)
		}
	}
	if got := (vclulua.AutomationAccess{}).Level("user:admin", "virt.salon"); got != automation.LevelHidden {
		t.Errorf("without access control: %s", got)
	}
}

// An automation written in the app gets no more than its author could do from the app, from
// the last members list, which survives a restart; a removed person reaches nothing.
func TestMemberLevels(t *testing.T) {
	le := vclulua.NewLuaEngine()
	t.Cleanup(le.Close)
	res, err := le.Execute(`local ok, err = pcall(function()
		local function sw(path, f)
			local o = VirtualSwitch:new(path)
			registerObject(path, o)
			return f(expose(o, "switch", { name = path, path = path }))
		end
		sw("virt.salon", function(h) return h:remote() end)
		sw("virt.gabinet", function(h) return h:remote():roles("dorosli") end)
		sw("virt.czujnik", function(h) return h:remote({ readonly = true }) end)
		sw("virt.sejf", function(h) return h:remote({ confirm = true }) end)
		sw("virt.lokalna", function(h) return h:remote(false) end)
	end)
	return ok and "ok" or tostring(err)`)
	if err != nil || res != "ok" {
		t.Fatal(res, err)
	}
	dir := t.TempDir()
	la, _, err := web.NewLocalAccess(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := (vclulua.AutomationAccess{Engine: le, Members: la.MemberRoles}).MemberLevel("cloud:7", "virt.salon"); got != automation.LevelHidden {
		t.Fatalf("before any list: %s", got)
	}
	if got := (vclulua.AutomationAccess{Engine: le}).MemberLevel("cloud:7", "virt.salon"); got != automation.LevelHidden {
		t.Fatalf("without local access: %s", got)
	}
	la.SetMembers(proto.Members{Version: 2, Members: []proto.Member{
		{User: "cloud:7", Role: "member"},
		{User: "cloud:8", Role: "member", Roles: []string{"dorosli"}},
	}})
	for _, c := range []struct{ user, path, want string }{
		{"cloud:7", "virt.salon", automation.LevelFull},
		{"cloud:7", "virt.gabinet", automation.LevelHidden},
		{"cloud:8", "virt.gabinet", automation.LevelFull},
		{"cloud:7", "virt.czujnik", automation.LevelReadonly},
		{"cloud:7", "virt.sejf", automation.LevelReadonly},
		{"cloud:7", "virt.lokalna", automation.LevelHidden},
		{"cloud:9", "virt.salon", automation.LevelHidden},
	} {
		if got := (vclulua.AutomationAccess{Engine: le, Members: la.MemberRoles}).MemberLevel(c.user, c.path); got != c.want {
			t.Errorf("%s %s = %s, want %s", c.user, c.path, got, c.want)
		}
	}
	again, _, err := web.NewLocalAccess(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := (vclulua.AutomationAccess{Engine: le, Members: again.MemberRoles}).MemberLevel("cloud:8", "virt.gabinet"); got != automation.LevelFull {
		t.Errorf("after a restart: %s", got)
	}
	again.SetMembers(proto.Members{Version: 3, Members: []proto.Member{{User: "cloud:8", Roles: []string{"dorosli"}}}})
	if got := (vclulua.AutomationAccess{Engine: le, Members: again.MemberRoles}).MemberLevel("cloud:7", "virt.salon"); got != automation.LevelHidden {
		t.Errorf("a removed member: %s", got)
	}
	again.Revoke()
	if got := (vclulua.AutomationAccess{Engine: le, Members: again.MemberRoles}).MemberLevel("cloud:8", "virt.gabinet"); got != automation.LevelHidden {
		t.Errorf("after unpairing: %s", got)
	}
}
