package lua

import "testing"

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
