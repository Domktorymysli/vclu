package lua

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// Links from a plugin's wizard (#362): the core keeps the plugin's own control or sensor and a
// home object in step; the plugin never gets the home object or the links.

const linksForm = `{
  "settings": {
    "mirror": { "type": "object", "bind": "temp" },
    "levelFrom": { "type": "object", "bind": "level", "direction": "to-plugin", "preset": "percent" }
  },
  "devices": {
    "fields": {
      "id":   { "type": "string", "required": true, "readonly": true },
      "lamp": { "type": "object", "bind": "relay_{id}", "preset": "onoff" }
    }
  }
}`

// A relay plugin: one control per device row, a temperature sensor, a level control fed from
// the home. report(id, v) is the device's own report; FAIL makes its commands fail.
const linksInit = `
local plugin = Plugin:new("relay", { name = "Relay" })
local st = { relay = {}, temp = 21, level = nil, sent = {} }
SENT = st.sent
plugin:onInit(function(cfg)
    for _, d in ipairs(cfg.devices or {}) do
        local id = d.id
        st.relay[id] = 0
        plugin:control("relay_" .. id, function() return st.relay[id] end, function(v)
            if FAIL then error("offline") end
            st.sent[#st.sent + 1] = id .. "=" .. tostring(v)
        end)
    end
    plugin:sensor("temp", function() return st.temp end)
    plugin:control("level", function() return st.level end, function(v)
        st.level = v
        st.sent[#st.sent + 1] = "level=" .. tostring(v)
    end)
end)
plugin:onCleanup(function()
    -- a report while stopping reaches nothing
    st.relay.a = 1
    local c = plugin:get("relay_a")
    if c then c:_notify() end
end)
function report(id, v)
    st.relay[id] = v
    plugin:get("relay_" .. id):_notify()
end
function setTemp(v)
    st.temp = v
    plugin:get("temp"):_notify()
end
return plugin
`

var linksConfig = map[string]any{
	"mirror":    "vclu:temp_mirror",
	"levelFrom": "CLU1.DIM1",
	"devices":   []any{map[string]any{"id": "a", "lamp": "CLU1.DOU1"}},
}

// linksEngine loads the plugin with its links, then the house (as om.lua and modules load
// after plugins) and starts the links.
func linksEngine(t *testing.T) (*LuaEngine, *plugins.Loader) {
	t.Helper()
	dir := t.TempDir()
	loader := installTestPlugin(t, dir, "@jan/relay", map[string]interface{}{"api": 2, "form": "form.json"}, linksInit, false)
	mustWrite(t, filepath.Join(dir, "plugins", "jan--relay", "1.0.0", "form.json"), []byte(linksForm))
	engine := apiEngine(t, loader, dir)
	if err := loader.LoadPlugin("@jan/relay", linksConfig); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `
DOUT = VirtualSwitch:new("Lampa salon")
_registry["CLU1.DOU1"] = DOUT
DIM = VirtualDimmer:new("Kinkiet", { initial = 0.4 })
_registry["CLU1.DIM1"] = DIM
MIRROR = VirtualNumber:new("Temperatura")
expose(MIRROR, "temperature", { path = "vclu:temp_mirror", name = "Temperatura" })
WARN = {}
local logger = Logger:getShared()
local warn = logger.warn
logger.warn = function(self, fmt, ...) WARN[#WARN + 1] = string.format(fmt, ...) return warn(self, fmt, ...) end
PluginBindings:start()
function env() return PluginSandbox.sandboxes["@jan/relay"].environment end
function sent() return table.concat(env().SENT, ",") end`)
	return engine, loader
}

// A link from the form is applied after start: the device's state reaches the home object at
// start and on a report, a change of the home object reaches the device, each once, no echo.
func TestPluginBindApplied(t *testing.T) {
	engine, _ := linksEngine(t)
	got := mustExec(t, engine, `
local out = { "start " .. tostring(DOUT:getValue()) .. " [" .. sent() .. "]" }
DOUT:switchOn()
env().report("a", 1)
out[#out + 1] = "home " .. tostring(DOUT:getValue()) .. " [" .. sent() .. "]"
env().report("a", 0)
out[#out + 1] = "device " .. tostring(DOUT:getValue()) .. " [" .. sent() .. "]"
return table.concat(out, " | ")`)
	if got != "start 0 [level=40] | home 1 [level=40,a=1] | device 0 [level=40,a=1]" {
		t.Errorf("got %s", got)
	}
}

// A sensor link goes one way, to the home; a to-plugin link only from the home.
func TestPluginBindDirections(t *testing.T) {
	engine, _ := linksEngine(t)
	got := mustExec(t, engine, `
local out = { "mirror " .. tostring(MIRROR:getValue()) }
env().setTemp(22.5)
MIRROR:setValue(30)
out[#out + 1] = "sensor " .. tostring(MIRROR:getValue())
env().setTemp(23)
out[#out + 1] = "again " .. tostring(MIRROR:getValue())
DIM:setValue(0.75)
local level = PluginSandbox.sandboxes["@jan/relay"].instance:get("level")
level._getter = function() return 10 end
level:_notify()
out[#out + 1] = "to-plugin [" .. sent() .. "] " .. tostring(DIM:getValue())
return table.concat(out, " | ")`)
	if got != "mirror 21 | sensor 30 | again 23 | to-plugin [level=40,level=75] 0.75" {
		t.Errorf("got %s", got)
	}
}

// Each preset converts both ways; values it cannot read are not written.
func TestPluginBindPresets(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	got := mustExec(t, engine, `
local P = PluginBindings.PRESETS
local out = {}
local function both(name, v, h)
    out[#out + 1] = name .. " " .. tostring(P[name].map(v)) .. " " .. tostring(P[name].unmap(h))
end
both("onoff", true, 1)
both("onoff", "OFF", 0)
both("onoff", "maybe", "x")
both("percent", 50, 0.25)
both("fraction", 0.5, 25)
both("percent_inv", 30, 100)
both("percent", "x", nil)
return table.concat(out, " | ")`)
	want := "onoff 1 true | onoff 0 false | onoff nil nil | percent 0.5 25 | fraction 50 0.25 | percent_inv 70 0 | percent nil nil"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Stop, turn-off (the same unload), suspension and a reload take the links away; nothing is
// written after, also what the plugin's cleanup reports; a reload applies them once again.
func TestPluginBindRemoved(t *testing.T) {
	engine, loader := linksEngine(t)
	if err := loader.UnloadPlugin("@jan/relay"); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `tostring(DOUT:getValue())`, "0")
	mustLua(t, engine, `tostring(PluginBindings._links["@jan/relay"])`, "nil")

	// loaded again (the wizard's save, turning it on): one link, one write per change
	if err := loader.LoadPlugin("@jan/relay", linksConfig); err != nil {
		t.Fatal(err)
	}
	if err := loader.LoadPlugin("@jan/relay", linksConfig); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `(function() DOUT:switchOn() return sent() end)()`, "level=40,a=1")

	keep := mustExec(t, engine, `KEPT = env() return "ok"`)
	if keep != "ok" {
		t.Fatal(keep)
	}
	loader.Suspend("@jan/relay")
	mustLua(t, engine, `(function()
		DOUT:switchOff()
		DIM:setValue(0.1)
		return table.concat(KEPT.SENT, ",") .. " " .. tostring(DOUT:getValue())
	end)()`, "level=40,a=1 0")
	// the plugin's code still reachable reports: the house hears nothing
	mustLua(t, engine, `(function()
		local ok = pcall(KEPT.report, "a", 1)
		return tostring(DOUT:getValue())
	end)()`, "0")
}

// A read-only or hidden target is refused when the wizard saves; one that becomes so later
// is skipped with a log line, and the link goes on once it is allowed again.
func TestPluginBindRefusedTargets(t *testing.T) {
	engine, _ := linksEngine(t)
	got := mustExec(t, engine, `
local ro = VirtualSwitch:new("ro")
expose(ro, "switch", { path = "vclu:ro", readonly = true })
local hid = VirtualSwitch:new("hid")
_registry["CLU1.DOU7"] = hid
expose(hid, "switch", { hidden = true })
_registry["CLU1.DOU9"] = VirtualSwitch:new("acl")
AccessControl.set("mqtt", "CLU1.DOU9", "readonly")
_registry["CLU1.DOU8"] = VirtualSwitch:new("acl2")
AccessControl.set("homekit", "CLU1.DOU8", "hidden")
return PluginBindings:check({
    { object = "relay_a", target = "vclu:ro" },
    { object = "relay_a", target = "CLU1.DOU7" },
    { object = "relay_a", target = "CLU1.DOU9" },
    { object = "relay_a", target = "CLU1.DOU8" },
    { object = "relay_a", target = "CLU1.DOU1" },
    { object = "level", target = "CLU1.DOU9", direction = "to-plugin" },
    { object = "relay_a", target = "@jan/relay:relay_a" },
    { object = "relay_a", target = "CLU1.NOPE" },
})`)
	for _, want := range []string{`"1":"read-only (expose)"`, `"2":"hidden from integrations (expose)"`,
		`"3":"read-only in MQTT (Access page)"`, `"4":"hidden from HomeKit (Access page)"`, `"7":"not found"`, `"8":"not found"`} {
		if !strings.Contains(got, want) {
			t.Errorf("check %s: no %s", got, want)
		}
	}
	if strings.Contains(got, `"5"`) || strings.Contains(got, `"6"`) {
		t.Errorf("check %s: a writable target or a read-only one only read was refused", got)
	}

	got = mustExec(t, engine, `
AccessControl.set("mqtt", "CLU1.DOU1", "readonly")
env().report("a", 1)
local out = { tostring(DOUT:getValue()) .. " " .. tostring(WARN[#WARN]) }
AccessControl.set("mqtt", "CLU1.DOU1", "full")
env().report("a", 0)
env().report("a", 1)
out[#out + 1] = tostring(DOUT:getValue())
return table.concat(out, " | ")`)
	if got != "0 [PLUGIN LINK] @jan/relay: relay_a -> CLU1.DOU1 skipped: read-only in MQTT (Access page) | 1" {
		t.Errorf("got %s", got)
	}
}

// A control the plugin makes after start is linked when it appears.
func TestPluginBindLateControl(t *testing.T) {
	engine, _ := linksEngine(t)
	got := mustExec(t, engine, `
PluginBindings:set("@jan/relay", { { object = "late", target = "CLU1.DOU1" } })
local before = PluginBindings._links["@jan/relay"][1].state
local ok, err = PluginSandbox:execute("@jan/relay", [[
    LATE = 1
    Plugin.getPlugin("@jan/relay"):control("late", function() return LATE end, function(v) LATE = v end)
]])
return before .. " " .. PluginBindings._links["@jan/relay"][1].state .. " " .. tostring(DOUT:getValue())`)
	if got != "skipped on 1" {
		t.Errorf("got %s", got)
	}
}

// From plugin code there is no way to list, add or change a link, nor a write handle to the
// target: each path the sandbox offers is tried.
func TestPluginBindNotReachableFromPlugin(t *testing.T) {
	engine, _ := linksEngine(t)
	for what, code := range map[string]string{
		"PluginBindings":       `return PluginBindings:set("@jan/relay", {})`,
		"bind":                 `return bind(plugin:get("relay_a"), _:get("CLU1.DOU1"))`,
		"Bind":                 `return Bind.accessors(_:get("CLU1.DOU1"))`,
		"_G":                   `return _G.PluginBindings`,
		"Plugin class":         `return Plugin.PluginBindings`,
		"registry key":         `return _registry.PluginBindings:set("@jan/relay", {})`,
		"registry method":      `return _:links()`,
		"target setValue":      `return _:get("CLU1.DOU1"):setValue(1)`,
		"target switchOn":      `return _:get("CLU1.DOU1"):switchOn()`,
		"target raw":           `return _registry["CLU1.DOU1"]:switchOn()`,
		"instance links":       `return plugin._links.x`,
		"sandbox":              `return plugin._sandbox.instance`,
		"getmetatable":         `return getmetatable(_:get("CLU1.DOU1")).__index`,
		"rawget":               `return rawget(_registry, "CLU1.DOU1")`,
		"debug":                `return debug.getupvalue(plugin:get("relay_a").onChange, 1)`,
		"getfenv":              `return getfenv(plugin:get("relay_a")._getter).PluginBindings`,
		"other plugin api":     `return plugin:link("relay_a", "CLU1.DOU2")`,
		"set links by actions": `return PluginSandbox:cleanup("@jan/relay")`,
	} {
		_, e := runPlugin(t, engine, "@jan/relay", "local plugin = Plugin.getPlugin('@jan/relay')\n"+code)
		if e == "nil" {
			t.Errorf("%s: not refused", what)
		}
	}
	// a changed config or a control made again does not move the link elsewhere
	_, e := runPlugin(t, engine, "@jan/relay", `
		local plugin = Plugin.getPlugin('@jan/relay')
		plugin.config.devices[1].lamp = "CLU1.DOU2"
		__plugin_config.devices = { { id = "a", lamp = "CLU1.DOU2" } }
		report("a", 1)`)
	if e != "nil" {
		t.Fatalf("report: %s", e)
	}
	mustLua(t, engine, `tostring(DOUT:getValue())`, "1")
	mustLua(t, engine, `tostring(_registry["CLU1.DOU2"])`, "nil")
	// what the link writes is still the plugin's own value, converted by the preset
	mustLua(t, engine, `(function()
		for _, l in ipairs(PluginBindings._links["@jan/relay"]) do
			if l.object == "relay_a" then return l.target .. " " .. l.state end
		end
	end)()`, "CLU1.DOU1 on")
}

// A command the device does not take puts the home object back (revert on control links).
func TestPluginBindRevert(t *testing.T) {
	engine, _ := linksEngine(t)
	mustLua(t, engine, `(function()
		env().FAIL = true
		DOUT:switchOn()
		return tostring(DOUT:getValue()) .. " [" .. sent() .. "]"
	end)()`, "0 [level=40]")
}
