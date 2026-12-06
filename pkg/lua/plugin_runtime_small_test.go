package lua

import (
	"net"
	"strings"
	"testing"
)

// A plugin without a sandbox (a module's Plugin:new) gets its timers from the global helpers,
// which take the callback first.
func TestPluginTimersWithoutSandbox(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, `
_fired = { once = 0, every = 0 }
local plugin = Plugin:new("@test/timers", {})
plugin:setTimeout(1, function() _fired.once = _fired.once + 1 end)
_every = plugin:setInterval(1, function() _fired.every = _fired.every + 1 end)`)
	engine.StartTimers()
	defer engine.StopTimers()
	waitFor(t, "both timers", func() bool {
		engine.ProcessTimers()
		return mustExec(t, engine, `return tostring(_fired.once == 1 and _fired.every >= 2)`) == "true"
	})
}

// A path copied from Object Manager (CLU1->DOU0012) finds the object, in a module and a plugin.
func TestRegistryGetAcceptsOMPath(t *testing.T) {
	engine := sandboxEngine(t, "@t/om", "")
	mustLua(t, engine, `
		local s = VirtualSwitch:new("om_dout", { initial = 1 })
		registerObject("CLU1.DOU0012", s)
		return tostring(_:get("CLU1->DOU0012") == s) .. " " .. tostring(_:value("CLU1->DOU0012"))`, "true 1")
	if r, e := runPlugin(t, engine, "@t/om", `return _:get("CLU1->DOU0012"):getValue()`); r != "1" {
		t.Errorf("plugin: %s %s", r, e)
	}
}

// vclu's networks for a plugin: private IPv4 on interfaces that are up; no loopback, containers,
// VPNs, interfaces that are down, public, shared (100.64/10), link-local or IPv6 addresses.
func TestLANSubnetsFilter(t *testing.T) {
	ifaces := []net.Interface{
		{Name: "eth0", Flags: net.FlagUp},
		{Name: "lo", Flags: net.FlagUp | net.FlagLoopback},
		{Name: "docker0", Flags: net.FlagUp},
		{Name: "br-1a2b", Flags: net.FlagUp},
		{Name: "wlan0"},
		{Name: "wg0", Flags: net.FlagUp},
		{Name: "nb0", Flags: net.FlagUp | net.FlagPointToPoint},
		{Name: "eth1", Flags: net.FlagUp},
	}
	cidr := func(s string) net.Addr {
		ip, n, _ := net.ParseCIDR(s)
		n.IP = ip
		return n
	}
	addrs := map[string][]net.Addr{
		"eth0":    {cidr("192.168.1.10/24"), cidr("fd00::10/64"), cidr("203.0.113.5/24")},
		"lo":      {cidr("127.0.0.1/8")},
		"docker0": {cidr("172.17.0.1/16")},
		"br-1a2b": {cidr("172.18.0.1/16")},
		"wlan0":   {cidr("10.0.0.5/24")},
		"wg0":     {cidr("10.8.0.2/24")},
		"nb0":     {cidr("10.9.0.2/24")},
		"eth1":    {cidr("100.64.0.5/10"), cidr("169.254.1.2/16")},
	}
	got := lanSubnets(ifaces, func(i net.Interface) ([]net.Addr, error) { return addrs[i.Name], nil })
	if len(got) != 1 || got[0].String() != "192.168.1.10/24" {
		t.Errorf("lanSubnets = %v, want [192.168.1.10/24]", got)
	}
}

// plugin:lanSubnets needs the lan permission and gives a list of {address, prefix}.
func TestPluginLANSubnets(t *testing.T) {
	engine := sandboxEngine(t, "@t/nolan", "")
	if _, e := runPlugin(t, engine, "@t/nolan", `local p = Plugin:new("nolan", {}) return p:lanSubnets()`); !strings.Contains(e, `needs "lan"`) {
		t.Errorf("without lan: %s", e)
	}
	engine = sandboxEngine(t, "@t/lan", "{lan = true}")
	r, e := runPlugin(t, engine, "@t/lan", `
		local p = Plugin:new("lan", {})
		local ok = true
		for _, n in ipairs(p:lanSubnets()) do
			ok = ok and type(n.address) == "string" and type(n.prefix) == "number"
		end
		return tostring(ok) .. " " .. tostring(p:has("lanSubnets"))`)
	if r != "true true" {
		t.Errorf("with lan: %s %s", r, e)
	}
}
