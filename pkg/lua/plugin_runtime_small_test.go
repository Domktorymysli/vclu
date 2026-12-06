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
