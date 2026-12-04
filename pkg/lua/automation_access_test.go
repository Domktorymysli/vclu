package lua_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/web"
)

// An agent's automation gets the Automations column, no more than its bot's profiles, and
// nothing once the bot is gone, has no profile or may not write automations.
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
		{"id": "bot3", "profiles": []string{"salon_only"}, "automations": "off"},
		{"id": "bot4", "profiles": []string{"salon_only"}, "automations": "only"},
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
		{"agent:bot3", "virt.salon", automation.LevelHidden},
		{"agent:bot4", "virt.salon", automation.LevelFull},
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

// Lua's :automations() decides before the Access page: it opens, makes a trigger only, or
// closes a device whatever the page says; the page decides the rest.
func TestAutomationAccessFromLua(t *testing.T) {
	le := vclulua.NewLuaEngine()
	t.Cleanup(le.Close)
	res, err := le.Execute(`local ok, err = pcall(function()
		local function sw(path, f)
			local o = VirtualSwitch:new(path)
			registerObject(path, o)
			return f(expose(o, "switch", { name = path, path = path }))
		end
		sw("virt.salon", function(h) return h:automations() end)
		sw("virt.czujnik", function(h) return h:automations({ readonly = true }) end)
		sw("virt.sejf", function(h) return h:automations(false) end)
		sw("virt.strona", function(h) return h end)
	end)
	return ok and "ok" or tostring(err)`)
	if err != nil || res != "ok" {
		t.Fatal(res, err)
	}
	access := accesscontrol.NewManager(t.TempDir())
	access.SetAccess(accesscontrol.IntegrationAutomations, "virt.sejf", accesscontrol.AccessFull)
	access.SetAccess(accesscontrol.IntegrationAutomations, "virt.strona", accesscontrol.AccessReadonly)
	a := vclulua.AutomationAccess{Access: access, Engine: le}
	for path, want := range map[string]string{
		"virt.salon": automation.LevelFull, "virt.czujnik": automation.LevelReadonly,
		"virt.sejf": automation.LevelHidden, "virt.strona": automation.LevelReadonly, "virt.brak": automation.LevelHidden,
	} {
		if got := a.Level("user:admin", path); got != want {
			t.Errorf("%s = %s, want %s", path, got, want)
		}
	}

	for i, bad := range []string{`{ readonly = 1 }`, `{ pin = true }`, `"tak"`} {
		res, _ := le.Execute(fmt.Sprintf(`local ok, err = pcall(function()
			expose(VirtualSwitch:new("virt.x%d"), "switch", { path = "virt.x%d" }):automations(%s)
		end)
		return ok and "ok" or tostring(err)`, i, i, bad))
		if !strings.HasPrefix(res, "<string>:2: expose:automations") {
			t.Errorf(":automations(%s) = %q", bad, res)
		}
	}
}

// Lua's :automations() opens no more for a cloud member than the app gives them, and when Lua
// cannot be asked the device is closed, whatever the page says.
func TestAutomationAccessFromLuaCapped(t *testing.T) {
	le := vclulua.NewLuaEngine()
	res, err := le.Execute(`local ok, err = pcall(function()
		local function sw(path, f)
			local o = VirtualSwitch:new(path)
			registerObject(path, o)
			return f(expose(o, "switch", { name = path, path = path }))
		end
		sw("virt.dom", function(h) return h:remote(false):automations() end)
		sw("virt.dorosli", function(h) return h:remote():roles("dorosli"):automations() end)
		sw("virt.zamkniete", function(h) return h:remote():automations(false) end)
	end)
	return ok and "ok" or tostring(err)`)
	if err != nil || res != "ok" {
		t.Fatal(res, err)
	}
	la, _, err := web.NewLocalAccess(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	la.SetMembers(proto.Members{Version: 2, Members: []proto.Member{{User: "cloud:7", Role: "member"}, {User: "cloud:8", Role: "member", Roles: []string{"dorosli"}}}})
	access := accesscontrol.NewManager(t.TempDir())
	access.SetAccess(accesscontrol.IntegrationAutomations, "virt.zamkniete", accesscontrol.AccessFull)
	dir := t.TempDir()
	if err := config.SetAutomations(dir, true, true); err != nil {
		t.Fatal(err)
	}
	a := vclulua.AutomationAccess{CluDir: dir, Access: access, Engine: le, Members: la.MemberRoles}
	for _, c := range []struct{ author, path, want string }{
		{"cloud:7", "virt.dom", automation.LevelHidden},     // kept out of the cloud
		{"user:admin", "virt.dom", automation.LevelFull},    // a local author is not a member
		{"cloud:7", "virt.dorosli", automation.LevelHidden}, // without the role
		{"cloud:8", "virt.dorosli", automation.LevelFull},
		{"user:admin", "virt.zamkniete", automation.LevelHidden},
	} {
		if got := a.Level(c.author, c.path); got != c.want {
			t.Errorf("%s %s = %s, want %s", c.author, c.path, got, c.want)
		}
	}
	// the owner turns the app off: members' automations reach nothing, a local author's stay
	if err := config.SetAutomations(dir, true, false); err != nil {
		t.Fatal(err)
	}
	if got := a.Level("cloud:8", "virt.dorosli"); got != automation.LevelHidden {
		t.Errorf("app off: cloud:8 = %s", got)
	}
	if got := a.Level("user:admin", "virt.dom"); got != automation.LevelFull {
		t.Errorf("app off: user:admin = %s", got)
	}
	le.Close()
	access.SetAccess(accesscontrol.IntegrationAutomations, "virt.dom", accesscontrol.AccessFull)
	if got := a.Level("user:admin", "virt.zamkniete"); got != automation.LevelHidden {
		t.Errorf("Lua gone, the page full: %s", got)
	}
	if got := a.Level("user:admin", "virt.dom"); got != automation.LevelHidden {
		t.Errorf("Lua gone: %s", got)
	}
}
