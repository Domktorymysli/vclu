package omparser

import (
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// Class 12 (AnalogIN: ANA inputs and a module's PowerSupplyVoltage, a value in V in OM's
// definition) is a voltage end to end: proxy, Lua type, HA sensor (#463). A DIN stays as it was.
const analogOM = `CLU212345678 = OBJECT:new(0, 0xC0A80003)
-- NAME_CLU DOM=CLU212345678

-- MODULES
mm_330000027 = OBJECT:new(2, 0x13ab669b, 0x1e, "13ab669b") -- 330000027 02 01

-- IO_MODULES
 DIN0001 = OBJECT:new(3, mm_330000027, 0)
-- NAME_IO wejscie=DIN0001
 ANA0001 = OBJECT:new(12, mm_330000027, 0)
-- NAME_IO cisnienie=ANA0001
 POW0001 = OBJECT:new(12, mm_330000027, 1)
-- NAME_IO zasilanie=POW0001
`

// haSetup records HA publishes; discovery(component, id) is that config's payload or "".
const haSetup = `
	_pub = {}
	HAStatePublisher.setup({
		publish = function(self, topic, payload) table.insert(_pub, { topic = topic, payload = payload }); return true end,
		subscribe = function() end, unsubscribe = function() end,
	})
	function discovery(component, id)
		local last = ""
		for _, p in ipairs(_pub) do
			if p.topic == "homeassistant/" .. component .. "/vclu_clu212345678_" .. id .. "/config" then last = p.payload end
		end
		return last
	end
`

func analogEngine(t *testing.T, code string) *lua.LuaEngine {
	t.Helper()
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	if _, err := e.Execute(haSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Execute(code); err != nil {
		t.Fatalf("%v\n%s", err, code)
	}
	return e
}

func run(t *testing.T, e *lua.LuaEngine, code string) string {
	t.Helper()
	out, err := e.Execute(code)
	if err != nil {
		t.Fatalf("%s: %v", code, err)
	}
	return out
}

func TestAnalogInputProxy(t *testing.T) {
	parsed, err := Parse(analogOM)
	if err != nil {
		t.Fatal(err)
	}
	code := GenerateProxy(parsed, DefaultConfig())
	for _, want := range []string{
		`.cisnienie = RemoteValueSensor:new(_clu, "ANA0001", "cisnienie", "AnalogIN")`,
		`.zasilanie = RemoteValueSensor:new(_clu, "POW0001", "zasilanie", "AnalogIN")`,
		`.wejscie = RemoteSensor:new(_clu, "DIN0001", "wejscie")`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("proxy missing %s", want)
		}
	}

	e := analogEngine(t, code)
	run(t, e, `exposeRegistry()`)
	types := run(t, e, `(function()
		local out = {}
		for _, id in ipairs({ "ANA0001", "POW0001", "DIN0001" }) do
			local h = ExposedObjects:get("CLU212345678." .. id)
			local f = h.options.filter
			out[#out + 1] = h.type .. ":" .. (f and (f.delta .. "/" .. f.heartbeat) or "nil")
		end
		return table.concat(out, " ")
	end)()`)
	if types != "voltage:0.5/600 voltage:0.5/600 sensor:nil" {
		t.Errorf("ANA, POW, DIN types and filters = %s", types)
	}

	for _, id := range []string{"ana0001", "pow0001"} {
		cfg := run(t, e, `discovery("sensor", "`+id+`")`)
		for _, want := range []string{`"device_class":"voltage"`, `"unit_of_measurement":"V"`, `"state_class":"measurement"`} {
			if !strings.Contains(cfg, want) {
				t.Errorf("%s HA sensor config lacks %s: %s", id, want, cfg)
			}
		}
		if got := run(t, e, `discovery("binary_sensor", "`+id+`")`); got != "" {
			t.Errorf("%s is still a binary_sensor: %s", id, got)
		}
	}
	// a DIN is a binary_sensor without a device class, as before
	din := run(t, e, `discovery("binary_sensor", "din0001")`)
	if din == "" || strings.Contains(din, "device_class") || run(t, e, `discovery("sensor", "din0001")`) != "" {
		t.Errorf("DIN discovery changed: binary_sensor %q", din)
	}
}

// An installation upgrading from a binary_sensor: reconcile clears the retained
// binary_sensor config of ANA and POW and keeps the DIN's.
func TestAnalogInputReconcileClearsBinarySensor(t *testing.T) {
	parsed, err := Parse(analogOM)
	if err != nil {
		t.Fatal(err)
	}
	e := analogEngine(t, GenerateProxy(parsed, DefaultConfig()))
	run(t, e, `exposeRegistry(); _pub = {}; HAStatePublisher.reconcile()`)
	got := run(t, e, `(function()
		local cleared = {}
		for _, p in ipairs(_pub) do
			if p.payload == "" then cleared[p.topic] = true end
		end
		local function c(component, id) return tostring(cleared["homeassistant/" .. component .. "/vclu_clu212345678_" .. id .. "/config"] == true) end
		return c("binary_sensor", "ana0001") .. c("binary_sensor", "pow0001") .. c("sensor", "ana0001") .. c("binary_sensor", "din0001")
	end)()`)
	if got != "truetruefalsefalse" {
		t.Errorf("cleared binary_sensor ANA, POW; sensor ANA; binary_sensor DIN = %s", got)
	}
}

// A proxy imported before (class 12 as a RemoteSensor) is a voltage too, without a re-import.
func TestAnalogInputOldProxy(t *testing.T) {
	e := analogEngine(t, `
		_clu = { address = "192.168.0.3", executeNoReply = function() end }
		registerObject("CLU212345678.ANA0001", RemoteSensor:new(_clu, "ANA0001", "cisnienie"))
		registerObject("CLU212345678.POW0001", RemoteSensor:new(_clu, "POW0001", "zasilanie"))
		registerObject("CLU212345678.DIN0001", RemoteSensor:new(_clu, "DIN0001", "wejscie"))
		exposeRegistry()
	`)
	got := run(t, e, `ExposedObjects:get("CLU212345678.ANA0001").type .. " " .. ExposedObjects:get("CLU212345678.POW0001").type .. " " .. ExposedObjects:get("CLU212345678.DIN0001").type`)
	if got != "voltage voltage sensor" {
		t.Errorf("old proxy ANA, POW, DIN = %s", got)
	}
}

// Go and Lua agree on class 12 (and a DIN): the type the local proxy and omchange write maps in
// Lua to the HA component MQTTType() says.
func TestAnalogInputGoLuaAgree(t *testing.T) {
	parsed, err := Parse(analogOM)
	if err != nil {
		t.Fatal(err)
	}
	local := GenerateLocalProxy(parsed)
	if !strings.Contains(local, `ANA0001._type = "AnalogIN"`) || !strings.Contains(local, `POW0001._type = "AnalogIN"`) {
		t.Errorf("local proxy types:\n%s", local)
	}
	e := analogEngine(t, ``)
	for _, c := range []ObjectClass{ClassAnalogIN, ClassDIN} {
		got := run(t, e, `(function() local T = require("TypeMap"); return T.getHAComponent(T.getExposeType("`+c.String()+`")) end)()`)
		if got != c.MQTTType() {
			t.Errorf("%s: Lua HA component %q, Go MQTTType %q", c, got, c.MQTTType())
		}
	}
	if got := run(t, e, `require("TypeMap").getExposeType("AnalogIN")`); got != "voltage" {
		t.Errorf("Lua AnalogIN = %s, want voltage", got)
	}
}
