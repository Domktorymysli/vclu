package lua

import (
	"strings"
	"testing"
	"time"
)

// A plugin's button (boneIO's event entity) a module exposes as click: the module holds a
// handle, which has no CLICK_KINDS, so all kinds are the button's.
const clickPlugin = `
	p = Plugin:new("btn", {name = "B", version = "1.0.0"})
	local EVENTS = { OnClick = "single", OnDoubleClick = "double", OnLongPress = "long" }
	local b = { _cbs = {} }
	function b:get() return nil end
	function b:onEvent(name, fn)
		if fn == nil then fn = name; name = nil end
		local want = name and EVENTS[name]
		table.insert(self._cbs, function(kind) if not want or kind == want then fn(kind) end end)
	end
	function b:press(kind) for _, f in ipairs(self._cbs) do f(kind) end end
	function p:button() return b end
	function p:press(kind) b:press(kind) end
`

func clickPluginEngine(t *testing.T) *LuaEngine {
	t.Helper()
	engine := sandboxEngine(t, "@t/btn", "")
	if _, e := runPlugin(t, engine, "@t/btn", clickPlugin); e != "nil" {
		t.Fatal(e)
	}
	if _, err := engine.Execute(`
		_pub = {}
		HAStatePublisher.setup({
			publish = function(self, topic, payload, qos, retain)
				table.insert(_pub, { topic = topic, payload = payload, retain = retain })
			end,
			subscribe = function() end, unsubscribe = function() end,
		})`); err != nil {
		t.Fatal(err)
	}
	engine.StartTimers()
	return engine
}

func TestClickFromPluginHandle(t *testing.T) {
	engine := clickPluginEngine(t)
	mustLua(t, engine, `
		__pl = Plugin.getPlugin("@t/btn")
		__h = expose(__pl:button(), "click", { path = "t:pb" })
		local ok, e = pcall(function() return ExposedObjects:toJSON({ homekit = true }) end)
		return tostring(ok) .. " " .. tostring(tostring(e):match('"kinds":%b[]'))`,
		`true "kinds":["single","double","long"]`)
	mustLua(t, engine, `__pl:press("double"); _pub = {}; return "ok"`, "ok")
	pumpTimers(engine, 200*time.Millisecond)
	mustLua(t, engine, `(function()
		local out = {}
		for _, p in ipairs(_pub) do
			if p.topic:find("/event/", 1, true) then table.insert(out, p.payload) end
		end
		return table.concat(out, " ") end)()`, `{"event_type":"double"}`)

	// the plugin stopped while the module's click stays exposed: its kinds and HA discovery still work
	if _, err := engine.Execute(`PluginSandbox:cleanup("@t/btn")`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `return table.concat(ExposedObjects.clickKinds(__h), ",")`, "single,double,long")
	var out string
	var err error
	out, err = engine.Execute(`local ok, e = pcall(function() StateBus:getShared():emit("object_updated", { path = "t:pb" }) end)
		return tostring(ok) .. " " .. tostring(e)`)
	if err != nil || !strings.HasPrefix(out, "true") {
		t.Errorf("HA discovery after the plugin stopped: %q %v", out, err)
	}
}
