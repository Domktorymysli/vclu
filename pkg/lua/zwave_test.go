package lua

import (
	"strings"
	"testing"
)

// Z-Wave devices of a CLU Z-Wave (#440) as the OM import generates their proxy
// (omparser.GenerateProxy; TestGenerateProxyZWave there checks the same lines). The numbers
// are from Object Manager's device-interfaces, not checked on hardware.
const zwaveProxy = `
CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80005, system:getEventBus())
local _clu = CLU212345678
zwave = {}
zwave.own_roller = RemoteCover:new(_clu, "ROL0001", "own_roller")
zwave.own_roller._hasPosition = true
zwave.zw_relay = RemoteSwitch:new(_clu, "ZWA0001", "zw_relay")
zwave.zw_input = RemoteSensor:new(_clu, "ZWA0002", "zw_input")
zwave.zw_dimmer = RemoteZWaveDimmer:new(_clu, "ZWA0003", "zw_dimmer")
zwave.zw_led = RemoteLedChannel:new(_clu, "ZWA0006", "zw_led")
zwave.zw_roller = RemoteZWaveRoller:new(_clu, "ZWA0004", "zw_roller")
zwave.zw_roller.FEATURE_STATE = 0
zwave.zw_roller_v2 = RemoteZWaveCover:new(_clu, "ZWA0005", "zw_roller_v2")
registerObject("CLU212345678.ROL0001", zwave.own_roller)
registerObject("CLU212345678.ZWA0001", zwave.zw_relay)
registerObject("CLU212345678.ZWA0002", zwave.zw_input)
registerObject("CLU212345678.ZWA0003", zwave.zw_dimmer)
registerObject("CLU212345678.ZWA0004", zwave.zw_roller)
registerObject("CLU212345678.ZWA0005", zwave.zw_roller_v2)
registerObject("CLU212345678.ZWA0006", zwave.zw_led)

-- a report of the CLU for the listed features
function report(list, ...)
	local objects = {}
	for i, e in ipairs(list) do objects[i] = { objId = e[1], featureIndex = e[2] } end
	RemoteSubscription.activeSubscriptions = { ["192.168.0.5:9"] = { cluSerial = "CLU212345678", objects = objects } }
	RemoteSubscription.updateRegistry("192.168.0.5", 9, {...})
end
`

func zwaveEngine(t *testing.T) (*LuaEngine, *sentCommands) {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	sent := &sentCommands{}
	engine.SetCommandNoReplySender(sent.send)
	mustExec(t, engine, zwaveProxy)
	return engine, sent
}

// Each class sends the method numbers of its own device interface: the roller v2 and the
// dimmer differ from TF-Bus, the LED is numbered as an LED RGBW channel.
func TestZWaveMethodIndexes(t *testing.T) {
	engine, sent := zwaveEngine(t)
	// the dimmer learns its scale from MaxValue (feature 2): 0..100 here
	mustExec(t, engine, `report({{"ZWA0003", 2}, {"ZWA0003", 0}}, 100, 0)`)
	for _, c := range []struct{ stmt, want string }{
		{`zwave.zw_relay:switchOn()`, "ZWA0001:execute(1, 0)"},
		{`zwave.zw_relay:switchOff()`, "ZWA0001:execute(2, 0)"},
		{`zwave.zw_relay:switch()`, "ZWA0001:execute(0, 0)"},
		{`zwave.zw_relay:setValue(1)`, "ZWA0001:set(0, 1)"},
		{`zwave.zw_dimmer:toggle()`, "ZWA0003:execute(0, 0)"},
		{`zwave.zw_dimmer:switchOff()`, "ZWA0003:execute(2, 0)"},
		{`zwave.zw_dimmer:switchOn(0, 500)`, "ZWA0003:execute(1, 0, 500)"},
		{`zwave.zw_dimmer:dim(500)`, "ZWA0003:execute(3, 500)"},
		{`zwave.zw_dimmer:setBrightness(30)`, "ZWA0003:set(0, 30)"},
		{`zwave.zw_led:toggle()`, "ZWA0006:execute(3, 0)"},
		{`zwave.zw_led:switchOff()`, "ZWA0006:execute(2, 0)"},
		{`zwave.zw_led:setBrightness(50)`, "ZWA0006:execute(0, 128)"},
		{`zwave.zw_roller_v2:setPosition(40)`, "ZWA0005:execute(7, 40)"},
		{`zwave.zw_roller_v2:setTilt(30)`, "ZWA0005:execute(9, 30)"},
		{`zwave.zw_roller_v2:stop()`, "ZWA0005:execute(3)"},
		{`zwave.zw_roller_v2:open()`, "ZWA0005:execute(7, 100)"},
		{`zwave.zw_roller:open()`, "ZWA0004:execute(0, 0)"},
		{`zwave.zw_roller:close()`, "ZWA0004:execute(1, 0)"},
		{`zwave.zw_roller:stop()`, "ZWA0004:execute(3)"},
		// TF-Bus as before
		{`zwave.own_roller:setPosition(40)`, "ROL0001:execute(10, 40, 91)"},
		{`zwave.own_roller:setTilt(30)`, "ROL0001:execute(9, 30)"},
	} {
		if got := try(t, engine, c.stmt); got != "ok" {
			t.Errorf("%s: %s", c.stmt, got)
		}
		if got := sent.take(); got != c.want {
			t.Errorf("%s sent %q, want %q", c.stmt, got, c.want)
		}
	}
	if got := mustExec(t, engine, `return tostring(zwave.zw_dimmer:getValue())`); got != "0.3" {
		t.Errorf("dimmer value after setBrightness(30) = %s, want 0.3", got)
	}
}

// Reads come from each class's own features.
func TestZWaveFeatureIndexes(t *testing.T) {
	engine, _ := zwaveEngine(t)
	got := mustExec(t, engine, `
		local function list(o) return table.concat(o:subscribeFeatures(), ",") end
		local s = list(zwave.zw_roller_v2) .. "|" .. list(zwave.zw_roller) .. "|" .. list(zwave.zw_dimmer) .. "|" .. list(zwave.own_roller)
		zwave.zw_roller_v2._hasTilt = true
		return s .. "|" .. list(zwave.zw_roller_v2)`)
	if got != "2,4|0|2,0|0,7|2,4,6" {
		t.Errorf("subscribed features %s, want 2,4|0|2,0|0,7|2,4,6", got)
	}

	mustExec(t, engine, `report({{"ZWA0005", 2}, {"ZWA0005", 4}, {"ZWA0005", 6}, {"ZWA0001", 0}, {"ZWA0002", 0}, {"ZWA0006", 0}}, 2, 35, 45, 1, 1, 255)`)
	got = mustExec(t, engine, `local r = zwave.zw_roller_v2
		return r:getPosition() .. " " .. r:getState() .. " " .. r:getTilt() .. " " ..
			zwave.zw_relay:getValue() .. " " .. zwave.zw_input:getValue() .. " " .. zwave.zw_led:getBrightness()`)
	if got != "35 2 45 1 1 100" {
		t.Errorf("reported values %s, want 35 2 45 1 1 100", got)
	}

	// The dimmer's value waits for MaxValue; then 0..100 and 0..1 both read as 0..1.
	got = mustExec(t, engine, `local d = zwave.zw_dimmer
		report({{"ZWA0003", 0}}, 40)
		local before = tostring(d:getValue())
		report({{"ZWA0003", 2}, {"ZWA0003", 0}}, 100, 40)
		local hundred = tostring(d:getBrightness())
		report({{"ZWA0003", 2}, {"ZWA0003", 0}}, 1, 0.25)
		return before .. " " .. hundred .. " " .. tostring(d:getBrightness())`)
	if got != "nil 40 25" {
		t.Errorf("dimmer values %s, want nil 40 25", got)
	}
}

// A dimmer that has not told its scale takes no brightness: 0.5 could be 0.5 %.
func TestZWaveDimmerWaitsForItsScale(t *testing.T) {
	engine, sent := zwaveEngine(t)
	if got := try(t, engine, `zwave.zw_dimmer:setValue(0.5)`); !strings.Contains(got, "MaxValue") {
		t.Errorf("setValue before MaxValue: %s", got)
	}
	if got := sent.take(); got != "" {
		t.Errorf("sent %q", got)
	}
	mustExec(t, engine, `report({{"ZWA0003", 2}}, 1)`)
	if got := try(t, engine, `zwave.zw_dimmer:setValue(0.5, 300)`); got != "ok" {
		t.Fatal(got)
	}
	if got := sent.take(); got != "ZWA0003:set(0, 0.5)" {
		t.Errorf("sent %q, want ZWA0003:set(0, 0.5) (no ramp feature on every device)", got)
	}
}

// Types as their TF-Bus equivalents: Home Assistant gets switch, binary_sensor, light, cover.
func TestZWaveTypes(t *testing.T) {
	engine, _ := zwaveEngine(t)
	got := mustExec(t, engine, `local TM = require("TypeMap")
		local out = {}
		for _, n in ipairs({"zw_relay", "zw_input", "zw_dimmer", "zw_led", "zw_roller", "zw_roller_v2"}) do
			local e = TM.getExposeType(zwave[n]._type)
			table.insert(out, n .. "=" .. TM.getHAComponent(e))
		end
		return table.concat(out, " ")`)
	want := "zw_relay=switch zw_input=binary_sensor zw_dimmer=light zw_led=light zw_roller=cover zw_roller_v2=cover"
	if got != want {
		t.Errorf("types\n%s\nwant\n%s", got, want)
	}
}

// An older roller (class 59) reads its State at feature 2 unless the import says 0 (Grenton's
// roller on firmware API 0); it moves to a position only on a device that has one, and never
// sends the TF-Bus SetPosition (execute 10) or slats (execute 9) it lacks.
func TestZWaveRoller59(t *testing.T) {
	engine, sent := zwaveEngine(t)
	mustExec(t, engine, `common = RemoteZWaveRoller:new(CLU212345678, "ZWA0011", "common")
		fakro = RemoteZWaveRoller:new(CLU212345678, "ZWA0012", "fakro")
		fakro._hasPosition = true
		registerObject("CLU212345678.ZWA0011", common)
		registerObject("CLU212345678.ZWA0012", fakro)`)
	got := mustExec(t, engine, `report({{"ZWA0011", 2}, {"ZWA0004", 0}, {"ZWA0012", 2}, {"ZWA0012", 4}}, 2, 1, 0, 35)
		return table.concat(common:subscribeFeatures(), ",") .. "|" .. table.concat(fakro:subscribeFeatures(), ",") ..
			" " .. common:getState() .. " " .. zwave.zw_roller:getState() .. " " .. fakro:getState() .. " " .. fakro:getPosition()`)
	if got != "2|2,4 2 1 0 35" {
		t.Errorf("features and values %s, want 2|2,4 2 1 0 35", got)
	}
	for _, c := range []struct{ stmt, res, want string }{
		{`common:setPosition(40)`, "has no position", ""},
		{`zwave.zw_roller:setPosition(40)`, "has no position", ""},
		{`common:setTilt(30)`, "has no slats", ""},
		{`fakro:setTilt(30)`, "has no slats", ""},
		{`fakro:setPosition(40)`, "ok", "ZWA0012:execute(7, 40)"},
		{`fakro:close()`, "ok", "ZWA0012:execute(7, 0)"},
		{`common:open()`, "ok", "ZWA0011:execute(0, 0)"},
	} {
		if got := try(t, engine, c.stmt); !strings.Contains(got, c.res) {
			t.Errorf("%s: %s, want %s", c.stmt, got, c.res)
		}
		if got := sent.take(); got != c.want {
			t.Errorf("%s sent %q, want %q", c.stmt, got, c.want)
		}
	}
}
