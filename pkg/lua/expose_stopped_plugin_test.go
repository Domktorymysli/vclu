package lua

import (
	"strings"
	"testing"
)

// A module exposes a plugin's object; the plugin stops (disabled, updated) while the
// module's expose stays until the next reload: reading its handle raises "stopped".
const stoppedPlugin = `
	p = Plugin:new("lamp", {name = "L", version = "1.0.0"})
	local l = { v = 1 }
	function l:get() return self.v end
	function l:getValue() return self.v end
	function l:onChange(fn) return function() end end
	function p:lamp() return l end
`

func TestExposedPluginObjectAfterThePluginStopped(t *testing.T) {
	engine := sandboxEngine(t, "@t/lamp", "")
	if _, e := runPlugin(t, engine, "@t/lamp", stoppedPlugin); e != "nil" {
		t.Fatal(e)
	}
	mustLua(t, engine, `
		expose(Plugin.getPlugin("@t/lamp"):lamp(), "switch", { path = "t:lamp" })
		expose(VirtualSwitch:new("other"), "switch", { path = "t:other" })
		return "ok"`, "ok")
	if _, err := engine.Execute(`PluginSandbox:cleanup("@t/lamp")`); err != nil {
		t.Fatal(err)
	}

	// HomeKit's list of objects: one stopped plugin must not take the others away
	out, err := engine.Execute(`local ok, e = pcall(function() return ExposedObjects:toJSON({ homekit = true }) end)
		return tostring(ok) .. " " .. tostring(e)`)
	if err != nil || !strings.HasPrefix(out, "true ") || !strings.Contains(out, `"t:other"`) {
		t.Errorf("HomeKit list after the plugin stopped: %q %v", out, err)
	}
	out, err = engine.Execute(`local ok, e = pcall(function() return ExposedObjects:toJSON() end)
		return tostring(ok) .. " " .. tostring(e)`)
	if err != nil || !strings.HasPrefix(out, "true ") || !strings.Contains(out, `"t:other"`) {
		t.Errorf("registry list after the plugin stopped: %q %v", out, err)
	}
	mustLua(t, engine, `local h = ExposedObjects:get("t:lamp") return tostring(h:getValue())`, "nil")
	// a field reads as nil, a method still refuses
	mustLua(t, engine, `local o = ExposedObjects:get("t:lamp").object
		local ok, e = pcall(o.getValue, o)
		return tostring(o.v) .. " " .. tostring(ok) .. " " .. tostring(e):match("stopped")`, "nil false stopped")
}
