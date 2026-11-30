package lua

import (
	"encoding/json"
	"strings"
	"testing"
)

// meterSetup starts a Lua engine whose HA publisher records what it publishes.
func meterSetup(t *testing.T, script string) *LuaEngine {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	setup := `
		_pub = {}
		HAStatePublisher.setup({
			publish = function(self, topic, payload, qos, retain)
				table.insert(_pub, { topic = topic, payload = payload })
			end,
			subscribe = function() end, unsubscribe = function() end,
		})
	` + script
	if _, err := engine.Execute(setup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	return engine
}

// discovery returns the topic and the decoded payload of the last discovery config for id.
func discovery(t *testing.T, engine *LuaEngine, id string) (string, map[string]any) {
	t.Helper()
	topic := mustExec(t, engine, `(function()
		local found = ""
		for _, p in ipairs(_pub) do
			if p.topic:find("`+id+`/config", 1, true) and p.payload ~= "" then found = p.topic end
		end
		return found
	end)()`)
	if topic == "" {
		t.Fatalf("no discovery config for %s", id)
	}
	raw := mustExec(t, engine, `(function()
		local found = ""
		for _, p in ipairs(_pub) do
			if p.topic == "`+topic+`" and p.payload ~= "" then found = p.payload end
		end
		return found
	end)()`)
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("discovery of %s is not JSON: %v\n%s", id, err, raw)
	}
	return topic, payload
}

// power, energy, voltage and current are read-only HA sensors with the device_class,
// unit and state_class the Energy dashboard and long-term statistics need.
func TestHADiscoveryMeterTypes(t *testing.T) {
	engine := meterSetup(t, `
		local function meter(v) return VirtualNumber:new("m", { initial = v }) end
		expose(meter(230.1), "voltage", { path = "t:v" })
		expose(meter(1.5), "current", { path = "t:a" })
		expose(meter(345), "power", { path = "t:w" })
		expose(meter(1234.5), "energy", { path = "t:kwh" })
		expose(VirtualNumber:new("kw", { unit = "kW" }), "power", { path = "t:kw" })
		expose(meter(5), "energy", { path = "t:wh", unit = "Wh" })
		expose(meter(5), "energy", { path = "t:net", state_class = "total" })
	`)
	cases := []struct{ id, class, unit, state string }{
		{"t_v", "voltage", "V", "measurement"},
		{"t_a", "current", "A", "measurement"},
		{"t_w", "power", "W", "measurement"},
		{"t_kwh", "energy", "kWh", "total_increasing"},
		{"t_kw", "power", "kW", "measurement"},       // the object's unit
		{"t_wh", "energy", "Wh", "total_increasing"}, // the option's unit
		{"t_net", "energy", "kWh", "total"},          // an expose option still wins
	}
	for _, c := range cases {
		topic, p := discovery(t, engine, c.id)
		if !strings.HasPrefix(topic, "homeassistant/sensor/") {
			t.Errorf("%s: announced as %s, want a sensor", c.id, topic)
		}
		if p["device_class"] != c.class || p["unit_of_measurement"] != c.unit || p["state_class"] != c.state {
			t.Errorf("%s: device_class %v unit %v state_class %v, want %s %s %s", c.id,
				p["device_class"], p["unit_of_measurement"], p["state_class"], c.class, c.unit, c.state)
		}
		if _, ok := p["command_topic"]; ok {
			t.Errorf("%s: a meter takes no commands: %v", c.id, p)
		}
	}
	state := mustExec(t, engine, `(function()
		for _, p in ipairs(_pub) do
			if p.topic == "vclu/exposed/t/sensor/kwh/state" then return p.payload end
		end
		return ""
	end)()`)
	if state != "1234.5" {
		t.Errorf("energy state = %q, want 1234.5", state)
	}
}

// A number keeps what it published before: no device_class or state_class of its own.
func TestHADiscoveryNumberUnchanged(t *testing.T) {
	engine := meterSetup(t, `
		expose(VirtualNumber:new("p", { unit = "W" }), "number", { path = "t:p", readonly = true, unit = "W" })
	`)
	topic, p := discovery(t, engine, "t_p")
	if !strings.HasPrefix(topic, "homeassistant/sensor/") || p["unit_of_measurement"] != "W" {
		t.Errorf("readonly number: %s %v", topic, p)
	}
	for _, k := range []string{"device_class", "state_class"} {
		if _, ok := p[k]; ok {
			t.Errorf("a number got %s: %v", k, p)
		}
	}
}

// A unit Home Assistant does not take for the type is refused at expose(), from the
// option or from the object.
func TestExposeMeterUnitRefused(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	for _, script := range []string{
		`expose(VirtualNumber:new("x"), "power", { path = "t:x", unit = "kWh" })`,
		`expose(VirtualNumber:new("x", { unit = "kWh" }), "power", { path = "t:x" })`,
		`expose(VirtualNumber:new("x"), "current", { path = "t:x", unit = "amp" })`,
	} {
		_, err := engine.Execute(script)
		if err == nil || !strings.Contains(err.Error(), "is not a unit of") {
			t.Errorf("%s: err = %v, want a unit error", script, err)
		}
	}
	got := mustExec(t, engine, `(function()
		return tostring(ExposedObjects:get("t:x") ~= nil)
	end)()`)
	if got != "false" {
		t.Error("a refused meter was exposed")
	}
	got = mustExec(t, engine, `(function()
		local h = expose(VirtualNumber:new("y"), "energy", { path = "t:y" })
		local ok = pcall(h.update, h, { unit = "W" })
		return tostring(ok) .. " " .. ExposedObjects.unitOf(h)
	end)()`)
	if got != "false kWh" {
		t.Errorf("update with a wrong unit: %s, want refused and kWh kept", got)
	}
}

// The types are in the type map and the registry, read-only, and take a filter.
func TestExposeMeterTypesRegistry(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	got := mustExec(t, engine, `(function()
		local TypeMap = require("TypeMap")
		local out = {}
		for _, typ in ipairs({ "power", "energy", "voltage", "current" }) do
			local caps = ExposedObjects:getCapabilities(typ)
			local o = VirtualNumber:new(typ)
			local h = expose(o, typ, { path = "m:" .. typ, filter = { delta = 1 } })
			table.insert(out, typ .. "=" .. TypeMap.getHAComponent(typ) .. ","
				.. tostring(TypeMap.isValidExposeType(typ)) .. "," .. tostring(caps.write) .. ","
				.. tostring(_registry["m:" .. typ] == o) .. "," .. h.type)
		end
		return table.concat(out, " ")
	end)()`)
	want := "power=sensor,true,false,true,power energy=sensor,true,false,true,energy " +
		"voltage=sensor,true,false,true,voltage current=sensor,true,false,true,current"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	list := mustExec(t, engine, `ExposedObjects:toJSON()`)
	if !strings.Contains(list, `"path":"m:energy","type":"energy"`) {
		t.Errorf("toJSON lacks the energy meter: %s", list)
	}
}

// An energy total without a reading (a VirtualNumber at its default after a restart) is not
// published: 0 and then the meter's total would be a meter reset to Home Assistant.
func TestHAEnergyWaitsForReading(t *testing.T) {
	engine := meterSetup(t, `
		_m = VirtualNumber:new("m")
		expose(_m, "energy", { path = "t:e" })
		expose(VirtualNumber:new("i", { initial = 0 }), "energy", { path = "t:i" })
		expose(VirtualNumber:new("p"), "power", { path = "t:p" })
	`)
	states := `(function()
		local out = {}
		for _, p in ipairs(_pub) do
			if p.topic:find("/state$") then table.insert(out, p.topic:match("/sensor/(%w+)/") .. "=" .. p.payload) end
		end
		return table.concat(out, " ")
	end)()`
	if got := mustExec(t, engine, states); got != "i=0 p=0" {
		t.Errorf("before a reading: %q, want only the given initial and the power", got)
	}
	mustExec(t, engine, `_m:setValue(1234.5)`)
	if got := mustExec(t, engine, states); got != "i=0 p=0 e=1234.5" {
		t.Errorf("after the first reading: %q", got)
	}
}

// A command to a meter's topic is refused: it only reports.
func TestHAMeterRefusesCommand(t *testing.T) {
	engine := meterSetup(t, `
		_m = VirtualNumber:new("m", { initial = 5 })
		expose(_m, "power", { path = "t:w" })
		_ok, _err = HACommands.handleExposedMessage("vclu/exposed/t/sensor/w/set", "100")
	`)
	if got := mustExec(t, engine, `tostring(_ok) .. " " .. tostring(_err) .. " " .. _m:getValue()`); got != "false object is readonly 5" {
		t.Errorf("command to a meter: %s", got)
	}
}
