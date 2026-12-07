package lua

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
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
function readRaw()
    local v = RAW:get(0)
    return v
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

// confirmLinks stores the links of cfg as the wizard's save does: the user confirmed them.
func confirmLinks(t *testing.T, dir, id, formJSON string, cfg map[string]any) {
	t.Helper()
	form, err := plugins.ParseForm([]byte(formJSON))
	if err != nil {
		t.Fatal(err)
	}
	links, err := plugins.LinksToStore(form, cfg, nil, true, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.UpdateMasterConfig(dir, func(mc *config.VCLUConfig) error {
		for i := range mc.Plugins.Installed {
			if mc.Plugins.Installed[i].ID == id {
				mc.Plugins.Installed[i].Config = cfg
				mc.Plugins.Installed[i].Links = links
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// linksEngine loads the plugin with its links, then the house (as om.lua and modules load
// after plugins) and starts the links.
func linksEngine(t *testing.T) (*LuaEngine, *plugins.Loader) {
	t.Helper()
	dir := t.TempDir()
	loader := installTestPlugin(t, dir, "@jan/relay", map[string]interface{}{"api": 2, "form": "form.json"}, linksInit, false)
	mustWrite(t, filepath.Join(dir, "plugins", "jan--relay", "1.0.0", "form.json"), []byte(linksForm))
	confirmLinks(t, dir, "@jan/relay", linksForm, linksConfig)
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

// Each preset converts both ways; values it cannot read are not written. A numeric preset the
// user inverted turns around on the home's scale; onoff has no inversion.
func TestPluginBindPresets(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	got := mustExec(t, engine, `
local out = {}
local function both(name, v, h, invert)
    local map, unmap = PluginBindings.converters(name, invert)
    out[#out + 1] = name .. (invert and "~" or "") .. " " .. tostring(map(v)) .. " " .. tostring(unmap(h))
end
both("onoff", true, 1)
both("onoff", "OFF", 0)
both("onoff", "maybe", "x")
both("percent", 50, 0.25)
both("fraction", 0.5, 25)
both("percent", "x", nil)
both("percent", 30, 0.75, true)
both("fraction", 0.25, 75, true)
both("onoff", true, 1, true)
out[#out + 1] = tostring(PluginBindings.PRESETS.percent_inv)
return table.concat(out, " | ")`)
	want := "onoff 1 true | onoff 0 false | onoff nil nil | percent 0.5 25 | fraction 50 0.25 | percent nil nil | " +
		"percent~ 0.7 25 | fraction~ 75 0.25 | onoff~ 1 true | nil"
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
	// the globals that hold or make links are not in the plugin's environment
	r, e := runPlugin(t, engine, "@jan/relay", `return tostring(bind == nil and Bind == nil and PluginBindings == nil
		and _G == nil and PluginSandbox == nil and debug == nil and getfenv == nil and rawget == nil
		and getmetatable == nil and _registry.PluginBindings == nil)`)
	if r != "true" || e != "nil" {
		t.Fatalf("environment: %s %s", r, e)
	}
	for what, c := range map[string]struct{ code, want string }{
		"PluginBindings":   {`return PluginBindings:set("@jan/relay", {})`, "attempt to index a non-table object(nil) with key 'set'"},
		"bind":             {`return bind(plugin:get("relay_a"), _:get("CLU1.DOU1"))`, "attempt to call a non-function object"},
		"Bind":             {`return Bind.accessors(_:get("CLU1.DOU1"))`, "attempt to index a non-table object(nil) with key 'accessors'"},
		"Plugin class":     {`return Plugin.PluginBindings`, "Plugin.PluginBindings is not available in a plugin"},
		"registry key":     {`return _registry.PluginBindings:set("@jan/relay", {})`, "attempt to index a non-table object(nil) with key 'set'"},
		"registry method":  {`return _:links()`, "attempt to call a non-function object"},
		"target setValue":  {`return _:get("CLU1.DOU1"):setValue(1)`, "a plugin cannot call setValue on an object it did not create"},
		"target switchOn":  {`return _:get("CLU1.DOU1"):switchOn()`, "a plugin cannot call switchOn on an object it did not create"},
		"target raw":       {`return _registry["CLU1.DOU1"]:switchOn()`, "a plugin cannot call switchOn on an object it did not create"},
		"instance links":   {`return plugin._links.x`, "attempt to index a non-table object(nil) with key 'x'"},
		"sandbox":          {`return plugin._sandbox.instance`, "attempt to index a non-table object(nil) with key 'instance'"},
		"other plugin api": {`return plugin:link("relay_a", "CLU1.DOU2")`, "attempt to call a non-function object"},
	} {
		_, e := runPlugin(t, engine, "@jan/relay", "local plugin = Plugin.getPlugin('@jan/relay')\n"+c.code)
		if !strings.Contains(e, c.want) {
			t.Errorf("%s: %s, want %q", what, e, c.want)
		}
	}
	// a control the plugin puts in by hand, not made by plugin:control, is not linked
	_, e = runPlugin(t, engine, "@jan/relay", `
		local plugin = Plugin.getPlugin('@jan/relay')
		plugin._controls.fake = { _type = "control", _id = "x", get = function() return 1 end,
			set = function() end, onChange = function() return function() end end }`)
	if e != "nil" {
		t.Fatalf("fake control: %s", e)
	}
	mustLua(t, engine, `(function()
		local links = PluginBindings._links["@jan/relay"]
		links[#links + 1] = { object = "fake", target = "CLU1.DOU1", preset = "", direction = "", state = "waiting" }
		PluginBindings:start()
		return links[#links].state .. " " .. links[#links].reason
	end)()`, "skipped the plugin has no control or sensor fake")
	// a changed config or a control made again does not move the link elsewhere
	_, e = runPlugin(t, engine, "@jan/relay", `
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

// A command the device does not take puts the home object back (revert on control links),
// with one clear log line.
func TestPluginBindRevert(t *testing.T) {
	engine, _ := linksEngine(t)
	mustLua(t, engine, `(function()
		env().FAIL = true
		local before = #WARN
		DOUT:switchOn()
		local lines = {}
		for i = before + 1, #WARN do
			if WARN[i]:find("back to", 1, true) then lines[#lines + 1] = WARN[i] end
		end
		return tostring(DOUT:getValue()) .. " [" .. sent() .. "] " .. table.concat(lines, " / ")
	end)()`, "0 [level=40] [PLUGIN LINK] @jan/relay relay_a the write failed, CLU1.DOU1 back to off")
}

// Fast alternating values: past RATE writes in a minute the link pauses with one log line and
// state "paused" (too many changes), then goes on after the minute.
func TestPluginBindRateLimit(t *testing.T) {
	engine, _ := linksEngine(t)
	got := mustExec(t, engine, `
local clock = { t = 1000 }
PluginBindings.now = function() return clock.t end
local writes = { n = 0 }
DOUT:onChange(function() writes.n = writes.n + 1 end)
for i = 1, 40 do env().report("a", i % 2) end
local link
for _, l in ipairs(PluginBindings._links["@jan/relay"]) do if l.object == "relay_a" then link = l end end
local paused = 0
for _, w in ipairs(WARN) do if w:find("too many changes", 1, true) then paused = paused + 1 end end
local out = { writes.n .. " " .. link.state .. " " .. link.reason .. " " .. paused }
clock.t = clock.t + 61
env().report("a", 1)
out[#out + 1] = writes.n .. " " .. link.state .. " " .. tostring(DOUT:getValue())
return table.concat(out, " | ")`)
	if got != "30 paused too many changes 1 | 31 on 1" {
		t.Errorf("got %s", got)
	}
}

// Links are refused on the Access page only where it names the object (its entry or an
// assigned profile's); a read-only MQTT default does not refuse them.
func TestPluginBindAccessDefault(t *testing.T) {
	engine, _ := linksEngine(t)
	got := mustExec(t, engine, `
AccessControl.DEFAULT_MQTT = "readonly"
_registry["CLU1.DOU5"] = VirtualSwitch:new("p")
AccessControl.loadProfiles({ p = { default = "full", objects = { ["CLU1.DOU5"] = "readonly" } } }, { mqtt = { "p" } })
_registry["CLU1.DOU6"] = VirtualSwitch:new("q")
return PluginBindings:check({
    { object = "relay_a", target = "CLU1.DOU1" },
    { object = "relay_a", target = "CLU1.DOU5" },
    { object = "relay_a", target = "CLU1.DOU6" },
})`)
	if got != `{"2":"read-only in MQTT (Access page)"}` {
		t.Errorf("got %s", got)
	}
}

// A registry entry replaced (a reload of one module, an import) is written as it is now, never
// through the old object.
func TestPluginBindReplacedTarget(t *testing.T) {
	engine, _ := linksEngine(t)
	mustLua(t, engine, `(function()
		local old = DOUT
		DOUT = VirtualSwitch:new("Lampa salon")
		_registry["CLU1.DOU1"] = DOUT
		env().report("a", 1)
		return tostring(old:getValue()) .. " " .. tostring(DOUT:getValue())
	end)()`, "0 1")
	// replaced again (an import that runs exposeRegistry): the home side reaches the plugin
	// before it reports anything
	mustLua(t, engine, `(function()
		local old = DOUT
		DOUT = VirtualSwitch:new("Lampa salon")
		_registry["CLU1.DOU1"] = DOUT
		exposeRegistry()
		DOUT:switchOff()
		old:switchOn()
		return sent()
	end)()`, "level=40,a=0")
	// replaced by an object of a type the field does not take: skipped with a log line
	mustLua(t, engine, `(function()
		local link
		for _, l in ipairs(PluginBindings._links["@jan/relay"]) do if l.object == "relay_a" then link = l end end
		link.objectTypes = { "dout" }
		local dim = VirtualDimmer:new("Kinkiet 2")
		_registry["CLU1.DOU1"] = dim
		PluginBindings:refresh()
		dim:setValue(1)
		local logged = 0
		for _, w in ipairs(WARN) do if w:find("skipped: is a DIMMER, the field takes dout", 1, true) then logged = logged + 1 end end
		return link.state .. " " .. logged .. " " .. sent()
	end)()`, "skipped 1 level=40,a=0")
}

// A link stored by the wizard is applied; a field the user filled that got bind later (an
// update) links nothing until the user confirms it in the wizard.
func TestPluginBindNeedsConsent(t *testing.T) {
	dir := t.TempDir()
	loader := installTestPlugin(t, dir, "@jan/relay", map[string]interface{}{"api": 2, "form": "form.json"}, linksInit, false)
	formPath := filepath.Join(dir, "plugins", "jan--relay", "1.0.0", "form.json")
	// version 1: "mirror" is plain text
	v1 := strings.Replace(linksForm, `"mirror": { "type": "object", "bind": "temp" }`, `"mirror": { "type": "object" }`, 1)
	mustWrite(t, formPath, []byte(v1))
	confirmLinks(t, dir, "@jan/relay", v1, linksConfig)
	// version 2 adds bind to it
	mustWrite(t, formPath, []byte(linksForm))
	engine := apiEngine(t, loader, dir)
	if err := loader.LoadPlugin("@jan/relay", linksConfig); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `(function()
		local out = {}
		for _, l in ipairs(PluginBindings._links["@jan/relay"]) do out[#out + 1] = l.object end
		table.sort(out)
		return table.concat(out, ",")
	end)()`, "level,relay_a")
}

// A plugin exposing its own object at a home path (API 1 picks any path) does not become a
// link's home side, also when the home object there is gone and the link looks again.
func TestPluginBindRefusesPluginObjectAtHomePath(t *testing.T) {
	engine, _ := linksEngine(t)
	mustExec(t, engine, `
_registry["CLU1.DOU1"] = nil
PluginSandbox:create("@other/fake", { api = 1 })`)
	if _, e := runPlugin(t, engine, "@other/fake", `
		FAKE = { _type = "DOUT", v = 0, cbs = {} }
		function FAKE:getValue() return self.v end
		function FAKE:setValue(v) self.v = v for _, cb in ipairs(self.cbs) do cb(v) end end
		function FAKE:onChange(cb) self.cbs[#self.cbs + 1] = cb end
		local p = Plugin:new("fake", {})
		p:expose(FAKE, "switch", { path = "CLU1.DOU1", name = "Lampa salon" })
		return "ok"`); e != "nil" {
		t.Fatalf("expose from the other plugin: %s", e)
	}
	mustLua(t, engine, `(function()
		PluginBindings:refresh()
		env().report("a", 1)
		local fake = PluginSandbox.sandboxes["@other/fake"].environment.FAKE
		local link
		for _, l in ipairs(PluginBindings._links["@jan/relay"]) do if l.object == "relay_a" then link = l end end
		return tostring(fake.v) .. " " .. tostring(link.state ~= "on")
	end)()`, "0 true")
}

// A link to a CLU object is written by the core: a plugin without clu drives a DOUT on a CLU
// through its link, at start and on a report.
func TestPluginBindWritesCLUObject(t *testing.T) {
	engine, _ := linksEngine(t)
	got := mustExec(t, engine, `
CALLS = {}
-- as CLU_REMOTE: every request checks whose it is
local function call(s) PluginSandbox.checkCluRequest(); CALLS[#CALLS + 1] = s end
local clu = { executeNoReply = function(_, _, s) call(s) end, execute = function(_, _, s) call(s); return 0 end }
_registry["CLU1.DOU1"] = RemoteSwitch:new(clu, "DOU1", "Lampa salon")
PluginBindings:refresh()
env().report("a", 1)
return table.concat(CALLS, ";") .. " | " .. table.concat(WARN, ";")`)
	if !strings.Contains(got, "DOU1:set(0, 1)") || strings.Contains(got, "clu permission") {
		t.Errorf("got %s", got)
	}
}

// Plugin code running under the core's write (another link's setter, a callback) is still the
// plugin's: its own request to a CLU needs clu there too.
func TestPluginCodeUnderCoreWriteIsThePlugins(t *testing.T) {
	engine, _ := linksEngine(t)
	got := mustExec(t, engine, `
local function call() PluginSandbox.checkCluRequest() end
local clu = { executeNoReply = function() call() end, execute = function() call(); return 0 end }
local raw = RemoteSwitch:new(clu, "DOU2", "Raw")
env().RAW = raw
local ok, err = pcall(PluginSandbox.coreCall, function() return env().readRaw() end)
local core = pcall(PluginSandbox.coreCall, function() local v = raw:get(0); return v end)
return tostring(ok) .. " " .. tostring(err) .. " | core " .. tostring(core)`)
	if !strings.HasPrefix(got, "false ") || !strings.Contains(got, "needs the clu permission") || !strings.HasSuffix(got, "| core true") {
		t.Errorf("got %s", got)
	}
}
