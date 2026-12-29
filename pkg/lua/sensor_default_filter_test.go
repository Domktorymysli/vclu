package lua

import (
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/history"
)

// Sensors that exposeRegistry() exposes get the default filter of their type (#192); a sensor
// exposed by hand keeps what the module wrote.

const sensorFilterSetup = `
	_pub = {}
	HAStatePublisher.setup({
		publish = function(self, topic, payload) table.insert(_pub, { topic = topic, payload = payload }); return true end,
		subscribe = function() end, unsubscribe = function() end,
	})
	_clu = { address = "192.168.0.5", executeNoReply = function() end }
	function sensor(id, grentonType)
		local s = RemoteValueSensor:new(_clu, id, id, grentonType)
		registerObject("CLU1." .. id, s)
		return s
	end
	function statePublishes(id)
		local n = 0
		for _, p in ipairs(_pub) do
			if p.topic == "vclu/exposed/vclu/sensor/clu1_" .. string.lower(id) .. "/state" then n = n + 1 end
		end
		return n
	end
	function filterOf(path)
		local f = ExposedObjects:get(path).options.filter
		if f == nil then return "nil" end
		if f == false then return "false" end
		return tostring(f.delta) .. "/" .. tostring(f.heartbeat)
	end
`

func newSensorFilterEngine(t *testing.T) (*LuaEngine, *history.Store, *stepClock) {
	t.Helper()
	engine, store, clk := newHistoryEngine(t)
	luaOK(t, engine, sensorFilterSetup)
	return engine, store, clk
}

func historyCount(store *history.Store, path string) int {
	return len(store.Query(history.Query{Path: path}))
}

func TestSensorDefaultFilter_ByType(t *testing.T) {
	engine, _, _ := newSensorFilterEngine(t)
	got := mustExec(t, engine, `(function()
		sensor("PAN1", "PANELSENSTEMP")
		sensor("PAN2", "PANELSENSLIGHT")
		sensor("HUM1", "HUMIDITY_SENSOR")
		registerObject("CLU1.DOU1", RemoteSwitch:new(_clu, "DOU1"))
		registerObject("CLU1.DIN1", RemoteSensor:new(_clu, "DIN1"))
		exposeRegistry()
		local out = {}
		for _, p in ipairs({ "CLU1.PAN1", "CLU1.PAN2", "CLU1.HUM1", "CLU1.DOU1", "CLU1.DIN1" }) do
			out[#out + 1] = filterOf(p)
		end
		return table.concat(out, ",")
	end)()`)
	if got != "0.2/600,5/600,1/600,nil,nil" {
		t.Errorf("filters of PANELSENSTEMP, PANELSENSLIGHT, HUMIDITY_SENSOR, DOUT, DIN = %s", got)
	}
}

// 25.5, 25.6, 25.5, 25.6 is one change in history and on MQTT; getValue() stays raw.
func TestSensorDefaultFilter_HistoryAndMQTT(t *testing.T) {
	engine, store, clk := newSensorFilterEngine(t)
	luaOK(t, engine, `
		S = sensor("PAN1", "PANELSENSTEMP")
		exposeRegistry()
		_:sync("CLU1.PAN1", 25.0)
		_pub = {}
	`)
	before := historyCount(store, "CLU1.PAN1")
	luaOK(t, engine, `
		for i, v in ipairs({ 25.5, 25.6, 25.5, 25.6 }) do _:sync("CLU1.PAN1", v) end
		assert(S:getValue() == 25.6, "getValue must be raw: " .. tostring(S:getValue()))
		assert(statePublishes("PAN1") == 1, "MQTT state publishes: " .. statePublishes("PAN1"))
	`)
	if n := historyCount(store, "CLU1.PAN1") - before; n != 1 {
		t.Fatalf("flapping 25.5/25.6 gave %d history entries, want 1", n)
	}

	luaOK(t, engine, `
		_:sync("CLU1.PAN1", 25.8)
		assert(statePublishes("PAN1") == 2, "25.5 then 25.8: " .. statePublishes("PAN1"))
		_:sync("CLU1.PAN1", 25.9)
		assert(statePublishes("PAN1") == 2, "0.1 within the heartbeat was published")
	`)
	clk.t = clk.t.Add(600 * time.Second)
	luaOK(t, engine, `
		_:sync("CLU1.PAN1", 25.7)
		assert(statePublishes("PAN1") == 3, "0.1 after the heartbeat: " .. statePublishes("PAN1"))
	`)
	got := store.Query(history.Query{Path: "CLU1.PAN1"})
	if n := len(got) - before; n != 3 || got[0].Old != 25.8 || got[0].Value != 25.7 {
		t.Fatalf("history after 25.8 and the heartbeat: %+v", got)
	}
}

// A sensor exposed by hand: no filter unless the module writes one; filter = false is none.
func TestSensorDefaultFilter_HandExposed(t *testing.T) {
	engine, store, _ := newSensorFilterEngine(t)
	luaOK(t, engine, `
		sensor("PAN1", "PANELSENSTEMP"):expose({ name = "Salon" })
		expose(sensor("PAN2", "PANELSENSTEMP"), "temperature", { filter = false })
		exposeRegistry()
		assert(filterOf("CLU1.PAN1") == "nil", "hand-exposed got " .. filterOf("CLU1.PAN1"))
		assert(filterOf("CLU1.PAN2") == "false", "filter = false got " .. filterOf("CLU1.PAN2"))
		for i, v in ipairs({ 25.0, 25.1, 25.0, 25.1 }) do
			_:sync("CLU1.PAN1", v)
			_:sync("CLU1.PAN2", v)
		end
		assert(statePublishes("PAN1") == 4 and statePublishes("PAN2") == 4,
			"publishes " .. statePublishes("PAN1") .. "/" .. statePublishes("PAN2"))
	`)
	for _, p := range []string{"CLU1.PAN1", "CLU1.PAN2"} {
		if n := historyCount(store, p); n != 3 {
			t.Errorf("%s: %d history entries, want 3 (first reading is the baseline)", p, n)
		}
	}
}

// handle:update({ filter = false }) on an imported sensor reports every change again.
func TestSensorDefaultFilter_UpdateAfterStart(t *testing.T) {
	engine, _, _ := newSensorFilterEngine(t)
	luaOK(t, engine, `
		sensor("PAN1", "PANELSENSTEMP")
		exposeRegistry()
		_:sync("CLU1.PAN1", 25.0)
		_:sync("CLU1.PAN1", 25.1)
		assert(statePublishes("PAN1") == 1, "default filter: " .. statePublishes("PAN1"))
		-- an update republishes the state: count from after it
		assert(ExposedObjects:get("CLU1.PAN1"):update({ filter = false }))
		_pub = {}
		_:sync("CLU1.PAN1", 25.0)
		_:sync("CLU1.PAN1", 25.1)
		assert(statePublishes("PAN1") == 2, "after filter = false: " .. statePublishes("PAN1"))
		ExposedObjects:get("CLU1.PAN1"):update({ filter = { delta = 1 } })
		_pub = {}
		_:sync("CLU1.PAN1", 25.6)
		assert(statePublishes("PAN1") == 0, "after delta = 1: " .. statePublishes("PAN1"))
	`)
}

// A module sets an imported sensor's options before exposeRegistry() with ExposedObjects:defaults().
func TestSensorDefaultFilter_ModuleDefaults(t *testing.T) {
	engine, _, _ := newSensorFilterEngine(t)
	luaOK(t, engine, `
		sensor("PAN1", "PANELSENSTEMP")
		sensor("PAN2", "PANELSENSLIGHT")
		registerObject("CLU1.DOU1", RemoteSwitch:new(_clu, "DOU1"))
		ExposedObjects:defaults("CLU1.PAN1", { filter = false, area = "Salon" })
		ExposedObjects:defaults("CLU1.PAN2", { filter = { delta = 20, heartbeat = 900 } })
		local function fails(label, fn, want)
			local ok, err = pcall(fn)
			assert(not ok and tostring(err):find(want, 1, true), label .. ": " .. tostring(err))
		end
		fails("unknown path", function() ExposedObjects:defaults("CLU1.NOPE", { filter = false }) end, "no object")
		fails("filter on a switch", function() ExposedObjects:defaults("CLU1.DOU1", { filter = { delta = 1 } }) end, "read-only")
		fails("path", function() ExposedObjects:defaults("CLU1.PAN1", { path = "x" }) end, "path")
		fails("hidden", function() ExposedObjects:defaults("CLU1.PAN1", { hidden = true }) end, "hidden")
		registerObject("CLU1.THE1", RemoteThermostat:new(_clu, "THE1"))
		ExposedObjects:defaults("CLU1.THE1", { name = "Salon", area = "Salon" })
		fails("filter on a climate", function() ExposedObjects:defaults("CLU1.THE1", { filter = { delta = 1 } }) end, "read-only")
		registerObject("CLU1.X1", RemoteObject:new(_clu, "X1"))
		CLU1_X1 = _:get("CLU1.X1")
		CLU1_X1._getExposeType = function() return nil end
		fails("no expose type", function() ExposedObjects:defaults("CLU1.X1", { name = "x" }) end, "does not expose")

		exposeRegistry()
		assert(filterOf("CLU1.PAN1") == "false", "PAN1: " .. filterOf("CLU1.PAN1"))
		assert(ExposedObjects:get("CLU1.PAN1").options.area == "Salon", "area lost")
		local th = ExposedObjects:get("CLU1.THE1")
		assert(th and th.type == "climate" and th.options.name == "Salon" and th.options.area == "Salon",
			"thermostat defaults: " .. tostring(th and th.type))
		assert(filterOf("CLU1.PAN2") == "20/900", "PAN2: " .. filterOf("CLU1.PAN2"))
		_:sync("CLU1.PAN1", 25.0)
		_:sync("CLU1.PAN1", 25.1)
		assert(statePublishes("PAN1") == 2, "PAN1 without a filter: " .. statePublishes("PAN1"))

		-- after start it goes to the handle
		ExposedObjects:defaults("CLU1.PAN1", { filter = { delta = 1 } })
		assert(filterOf("CLU1.PAN1") == "1/nil", "PAN1 after start: " .. filterOf("CLU1.PAN1"))
		_pub = {}
		_:sync("CLU1.PAN1", 25.5)
		assert(statePublishes("PAN1") == 0, "PAN1 filtered after start: " .. statePublishes("PAN1"))

		-- exposed again by an access change: the module's options stay
		local h = ExposedObjects:get("CLU1.PAN1")
		h._exposed = false
		ExposedObjects:_remove("CLU1.PAN1")
		ExposedObjects:exposeRegistry(nil, true)
		assert(filterOf("CLU1.PAN1") == "1/nil", "PAN1 exposed again: " .. filterOf("CLU1.PAN1"))
		assert(ExposedObjects:get("CLU1.PAN1").options.area == "Salon", "area lost when exposed again")
	`)
}

// A filtered source still counts as reporting for a VirtualThermostat: flapping 21.0/21.1 every
// 500 s is never "no reading for staleAfter", and the thermostat sees the raw reading.
func TestSensorDefaultFilter_ThermostatSourceNotStale(t *testing.T) {
	te := newVTEngine(t)
	mustExec(t, te.LuaEngine, `
		SRC = RemoteValueSensor:new({ address = "192.168.0.5", executeNoReply = function() end }, "PAN1", "Salon", "PANELSENSTEMP")
		registerObject("CLU1.PAN1", SRC)
		exposeRegistry()
		_:sync("CLU1.PAN1", 21.1)
		TH = VirtualThermostat:new("salon", { source = SRC, output = HEATER, setpoint = 21 })
		logs()`)
	// ends on 21.0, a change the filter swallows
	for i := 0; i < 11; i++ {
		te.advance(t, 500*time.Second)
		v := "21.0"
		if i%2 == 1 {
			v = "21.1"
		}
		mustExec(t, te.LuaEngine, `_:sync("CLU1.PAN1", `+v+`)`)
	}
	te.advance(t, 10*time.Second)
	got := mustExec(t, te.LuaEngine, `return tostring(TH:getFault()) .. "/" .. tostring(TH:getValue()) .. "|" .. logs()`)
	if got != "nil/21|" {
		t.Errorf("fault/temperature|logs = %q, want nil/21 and no warning", got)
	}
}

// defaults() that the exposed handle refuses records nothing.
func TestSensorDefaultFilter_DefaultsRefusedByHandle(t *testing.T) {
	engine, _, _ := newSensorFilterEngine(t)
	luaOK(t, engine, `
		expose(sensor("PAN1", "PANELSENSTEMP"), "number", { path = "CLU1.PAN1" })
		local ok, err = pcall(function() ExposedObjects:defaults("CLU1.PAN1", { filter = { delta = 1 } }) end)
		assert(not ok and tostring(err):find("read-only", 1, true), "accepted: " .. tostring(err))
		assert(ExposedObjects._defaults["CLU1.PAN1"] == nil, "refused options were recorded")
	`)
}

// A thermostat behind a filtered imported sensor: setpoint 21, hysteresis 0.1, readings
// counted by wrapping its updateState.
func newFilteredThermostat(t *testing.T, opts string) *vtEngine {
	t.Helper()
	te := newVTEngine(t)
	mustExec(t, te.LuaEngine, `
		SRC = RemoteValueSensor:new({ address = "192.168.0.5", executeNoReply = function() end }, "PAN1", "Salon", "PANELSENSTEMP")
		registerObject("CLU1.PAN1", SRC)
		exposeRegistry()
		_:sync("CLU1.PAN1", 30)
		TH = VirtualThermostat:new("salon", { source = SRC, output = HEATER, setpoint = 21, hysteresis = 0.1, `+opts+` })
		R = { n = 0 }
		local orig = TH.updateState
		TH.updateState = function(self, v) R.n = R.n + 1; return orig(self, v) end
		function state() return tostring(TH:getFault()) .. "/" .. HEATER:getValue() .. "/" .. R.n end
		_:sync("CLU1.PAN1", 22)
		logs()`)
	return te
}

func TestSensorDefaultFilter_ThermostatOneReadingPerChange(t *testing.T) {
	te := newFilteredThermostat(t, "staleAfter = 900")
	te.advance(t, 30*time.Second)
	if got := mustExec(t, te.LuaEngine, `return state()`); got != "nil/0/1" {
		t.Errorf("a reported change and ticks: fault/output/readings = %s, want nil/0/1", got)
	}
}

func TestSensorDefaultFilter_ThermostatSwallowedChangeEndsStale(t *testing.T) {
	te := newFilteredThermostat(t, "staleAfter = 60")
	te.advance(t, 60*time.Second)
	if got := mustExec(t, te.LuaEngine, `return tostring(TH:getFault())`); got != "stale" {
		t.Fatalf("fault = %s, want stale", got)
	}
	mustExec(t, te.LuaEngine, `logs(); _:sync("CLU1.PAN1", 22.1)`)
	te.advance(t, 10*time.Second)
	got := mustExec(t, te.LuaEngine, `return tostring(TH:getFault()) .. "|" .. logs()`)
	if !strings.HasPrefix(got, "nil|info ") || !strings.Contains(got, "the source reports again") {
		t.Errorf("after a swallowed change: %q, want no fault and the source reports again", got)
	}
}

func TestSensorDefaultFilter_ThermostatSwallowedChangeCrossesThreshold(t *testing.T) {
	te := newFilteredThermostat(t, "staleAfter = 900")
	mustExec(t, te.LuaEngine, `_:sync("CLU1.PAN1", 21.0)`)
	// 0.15 below the reported 21.0: under delta, but at target - hysteresis
	mustExec(t, te.LuaEngine, `_:sync("CLU1.PAN1", 20.85)`)
	if got := mustExec(t, te.LuaEngine, `return state()`); got != "nil/0/2" {
		t.Fatalf("before the tick: %s, want nil/0/2", got)
	}
	te.advance(t, 10*time.Second)
	if got := mustExec(t, te.LuaEngine, `return state()`); got != "nil/1/3" {
		t.Errorf("after the tick: fault/output/readings = %s, want nil/1/3", got)
	}
}

func TestSensorDefaultFilter_ThermostatSwallowedChangeKeepsMaxOn(t *testing.T) {
	te := newFilteredThermostat(t, "staleAfter = 7200, maxOn = 3600")
	mustExec(t, te.LuaEngine, `_:sync("CLU1.PAN1", 20.0)`)
	te.advance(t, 3600*time.Second)
	if got := mustExec(t, te.LuaEngine, `return tostring(TH:getFault()) .. "/" .. HEATER:getValue()`); got != "maxOn/0" {
		t.Fatalf("after maxOn: %s, want maxOn/0", got)
	}
	mustExec(t, te.LuaEngine, `_:sync("CLU1.PAN1", 20.1)`)
	te.advance(t, 10*time.Second)
	if got := mustExec(t, te.LuaEngine, `return tostring(TH:getFault()) .. "/" .. HEATER:getValue()`); got != "maxOn/0" {
		t.Errorf("after a swallowed change: %s, want maxOn/0", got)
	}
}

func TestSensorDefaultFilter_ThermostatNaNNoReading(t *testing.T) {
	te := newFilteredThermostat(t, "staleAfter = 60")
	mustExec(t, te.LuaEngine, `_:sync("CLU1.PAN1", "nan")`)
	te.advance(t, 10*time.Second)
	if got := mustExec(t, te.LuaEngine, `return state()`); got != "nil/0/1" {
		t.Errorf("after nan: %s, want nil/0/1", got)
	}
	te.advance(t, 60*time.Second)
	if got := mustExec(t, te.LuaEngine, `return tostring(TH:getFault())`); got != "stale" {
		t.Errorf("nan counted as a reading: fault = %s, want stale", got)
	}
}

// An AnalogIN from the import is a voltage; a module's supply voltage (POW) gets the default
// filter { delta = 0.5, heartbeat = 600 } (#463), an ANA input and a DIN none.
func TestSensorDefaultFilter_SupplyVoltage(t *testing.T) {
	engine, store, clk := newSensorFilterEngine(t)
	got := mustExec(t, engine, `(function()
		V = sensor("POW1626", "AnalogIN")
		sensor("ANA4201", "AnalogIN")
		registerObject("CLU1.DIN1", RemoteSensor:new(_clu, "DIN1"))
		exposeRegistry()
		local out = {}
		for _, p in ipairs({ "CLU1.POW1626", "CLU1.ANA4201", "CLU1.DIN1" }) do
			out[#out + 1] = ExposedObjects:get(p).type .. " " .. filterOf(p)
		end
		return table.concat(out, ", ")
	end)()`)
	if got != "voltage 0.5/600, voltage nil, sensor nil" {
		t.Fatalf("POW, ANA, DIN type and filter = %s", got)
	}

	luaOK(t, engine, `_:sync("CLU1.POW1626", 24.0); _pub = {}`)
	before := historyCount(store, "CLU1.POW1626")
	luaOK(t, engine, `
		for i, v in ipairs({ 24.1, 24.2, 24.3, 24.1, 23.9 }) do _:sync("CLU1.POW1626", v) end
		assert(V:getValue() == 23.9, "getValue must be raw: " .. tostring(V:getValue()))
		assert(statePublishes("POW1626") == 0, "0.1 V steps published: " .. statePublishes("POW1626"))
		_:sync("CLU1.POW1626", 23.4)
		assert(statePublishes("POW1626") == 1, "0.6 V drop: " .. statePublishes("POW1626"))
	`)
	clk.t = clk.t.Add(600 * time.Second)
	luaOK(t, engine, `
		_:sync("CLU1.POW1626", 23.5)
		assert(statePublishes("POW1626") == 2, "0.1 V after the heartbeat: " .. statePublishes("POW1626"))
	`)
	if n := historyCount(store, "CLU1.POW1626") - before; n != 2 {
		t.Fatalf("supply voltage gave %d history entries, want 2", n)
	}
}

// An explicit filter in a module overrides the voltage's default.
func TestSensorDefaultFilter_SupplyVoltageOverride(t *testing.T) {
	engine, _, _ := newSensorFilterEngine(t)
	luaOK(t, engine, `
		sensor("POW1", "AnalogIN")
		sensor("POW2", "AnalogIN")
		sensor("POW3", "AnalogIN")
		ExposedObjects:defaults("CLU1.POW1", { filter = { delta = 1, heartbeat = 3600 } })
		ExposedObjects:defaults("CLU1.POW2", { filter = false })
		expose(_:get("CLU1.POW3"), "voltage", { filter = { delta = 0.2 } })
		exposeRegistry()
		assert(filterOf("CLU1.POW1") == "1/3600", "defaults(): " .. filterOf("CLU1.POW1"))
		assert(filterOf("CLU1.POW2") == "false", "filter = false: " .. filterOf("CLU1.POW2"))
		assert(filterOf("CLU1.POW3") == "0.2/nil", "expose(): " .. filterOf("CLU1.POW3"))
	`)
}

// An ANA input has no default filter: its onChange sees a 0.1 V change (the filter returns
// before OnChange), while the supply voltage's 0.1 V step is filtered.
func TestSensorDefaultFilter_AnalogInputOnChange(t *testing.T) {
	engine, _, _ := newSensorFilterEngine(t)
	luaOK(t, engine, `
		A = sensor("ANA4201", "AnalogIN")
		P = sensor("POW1626", "AnalogIN")
		exposeRegistry()
		_:sync("CLU1.ANA4201", 5.0)
		_:sync("CLU1.POW1626", 24.0)
		changes = { a = {}, p = 0 }
		A:onChange(function(v) table.insert(changes.a, v) end)
		P:onChange(function() changes.p = changes.p + 1 end)
		_:sync("CLU1.ANA4201", 5.1)
		_:sync("CLU1.POW1626", 24.1)
		assert(#changes.a == 1 and changes.a[1] == 5.1, "ANA onChange: " .. #changes.a)
		assert(changes.p == 0, "POW 0.1 V reached onChange")
	`)
}

// After a re-import an ANA is a RemoteValueSensor: a DIN's handlers stay, as no-ops with one
// warning each, so a module written for the old proxy loads. Other value sensors have none.
func TestAnalogInputDINHandlersNoop(t *testing.T) {
	engine, _, _ := newSensorFilterEngine(t)
	luaOK(t, engine, `
		WARN = {}
		local logger = Logger:getShared()
		logger.warn = function(self, fmt, ...)
			local m = string.format(fmt, ...)
			if m:find("analog input", 1, true) then WARN[#WARN + 1] = m end
		end
		A = sensor("ANA4201", "AnalogIN")
		for _, m in ipairs({ "onSwitchOn", "onSwitchOff", "onClick", "onLongPress", "onHold" }) do
			assert(A[m](A, function() end) == A, m .. " is not chainable")
			A[m](A, function() end)
		end
		assert(#WARN == 5, "warnings: " .. #WARN)
		assert(WARN[1] == "ANA4201 is an analog input, onSwitchOn never fires", WARN[1])
		local ok = pcall(function() sensor("PAN1", "PANELSENSTEMP"):onClick(function() end) end)
		assert(not ok, "a panel sensor got onClick")
	`)
}
