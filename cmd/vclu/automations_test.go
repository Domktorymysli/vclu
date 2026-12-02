package main

import (
	"testing"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/history"
	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/web"
)

// Creating and switching an automation leaves a trace in the house history, with who did it.
func TestAutomationEventsInHistory(t *testing.T) {
	cfg := history.DefaultConfig()
	cfg.Dir = t.TempDir()
	hist := history.New(cfg, nil)
	recordAutomationEvent(hist, automation.Event{ID: "ganek", Action: "created", Actor: "user:tytus"})
	recordAutomationEvent(hist, automation.Event{ID: "ganek", Action: "enabled", Actor: "agent:bot1"})

	got := hist.Query(history.Query{Path: "automations/ganek"})
	if len(got) != 2 {
		t.Fatalf("entries %+v", got)
	}
	byValue := map[any]history.Entry{}
	for _, e := range got {
		byValue[e.Value] = e
	}
	if e := byValue["created"]; e.Actor != "user:tytus" || e.Origin != "web" {
		t.Errorf("created: %+v", e)
	}
	if e := byValue["on"]; e.Old != "off" || e.Actor != "agent:bot1" || e.Origin != "mcp" {
		t.Errorf("enabled: %+v", e)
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
	if got := memberLevel(le, la.MemberRoles, "cloud:7", "virt.salon"); got != automation.LevelHidden {
		t.Fatalf("before any list: %s", got)
	}
	if got := memberLevel(le, nil, "cloud:7", "virt.salon"); got != automation.LevelHidden {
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
		if got := memberLevel(le, la.MemberRoles, c.user, c.path); got != c.want {
			t.Errorf("%s %s = %s, want %s", c.user, c.path, got, c.want)
		}
	}
	again, _, err := web.NewLocalAccess(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := memberLevel(le, again.MemberRoles, "cloud:8", "virt.gabinet"); got != automation.LevelFull {
		t.Errorf("after a restart: %s", got)
	}
	again.SetMembers(proto.Members{Version: 3, Members: []proto.Member{{User: "cloud:8", Roles: []string{"dorosli"}}}})
	if got := memberLevel(le, again.MemberRoles, "cloud:7", "virt.salon"); got != automation.LevelHidden {
		t.Errorf("a removed member: %s", got)
	}
	again.Revoke()
	if got := memberLevel(le, again.MemberRoles, "cloud:8", "virt.gabinet"); got != automation.LevelHidden {
		t.Errorf("after unpairing: %s", got)
	}
}
