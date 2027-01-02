package lua

import (
	"encoding/json"
	"strings"
	"testing"
)

// A thermostat exposed as climate is switched from Home Assistant: off/heat by stop/start, a
// preset by setMode (none = set point, away = holiday, schedule = auto) or heatUp (boost). A
// Grenton thermostat does it with the methods of Object Manager's Thermostat (execute 0 Start,
// 1 Stop, 4 HeatUp, 5/6 HolidayModeStart/Stop, 7/8 AutoModeStart/Stop), alike in v1 and v2.

// RemoteThermostat sends the CLU's own methods and shows the state and the mode at once; the
// CLU's next report has the last word.
func TestRemoteThermostatModeCommands(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(haClimateSetup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	// timers held: the first command goes at once, the others SEND_SPACING_MS apart; the CLU is
	// busy that long after the last one too
	got := mustExec(t, engine, `(function()
		_timers = {}
		RemoteThermostat._timer = function(ms, fn) table.insert(_timers, { ms = ms, fn = fn }); return #_timers end
		report(1, 0, 21, 21, 20.4)
		local out = {}
		local function step(name, fn)
			_calls = {}
			fn()
			local now, later = #_calls, {}
			while #_timers > 0 do
				local x = table.remove(_timers, 1)
				table.insert(later, x.ms)
				x.fn()
			end
			table.insert(out, name .. "=" .. table.concat(_calls, ";") .. "@" .. tostring(TH:getState()) .. "/" ..
				tostring(TH:getMode()) .. "[" .. now .. (#later > 0 and "+" .. table.concat(later, "+") or "") .. "]")
		end
		step("stop", function() TH:stop() end)
		step("start", function() TH:start() end)
		step("holiday", function() TH:setMode(1) end)
		step("auto", function() TH:setMode(2) end)
		step("manual", function() TH:setMode(0) end)
		step("heatUp", function() TH:heatUp(2.5, 45) end)
		-- from a heat-up: +0 °C for a minute ends it, then the mode
		step("heatUpEnd", function() TH:setMode(0) end)
		-- a newer mode change replaces the commands still waiting
		step("replaced", function() TH:setMode(2); TH:setMode(0) end)
		return table.concat(out, ",")
	end)()`)
	want := "stop=THE1:execute(1)@0/0[1+100],start=THE1:execute(0)@1/0[1+100],holiday=THE1:execute(5)@1/1[1+100]," +
		"auto=THE1:execute(6);THE1:execute(7)@1/2[1+100+100],manual=THE1:execute(6);THE1:execute(8)@1/0[1+100+100]," +
		"heatUp=THE1:execute(4, 2.5, 45)@1/3[1+100]," +
		"heatUpEnd=THE1:execute(4, 0, 1);THE1:execute(6);THE1:execute(8)@1/0[1+100+100+100]," +
		"replaced=THE1:execute(6);THE1:execute(6);THE1:execute(8)@1/0[1+100+100+100]"
	if got != want {
		t.Errorf("commands@state/mode[sent at once+timer ms]\n got: %s\nwant: %s", got, want)
	}

	// the CLU's report puts back what it says
	if got := mustExec(t, engine, `(function() report(1, 0, 21, 21, 20.4); return TH:getMode() end)()`); got != "0" {
		t.Errorf("mode after the report = %s, want 0", got)
	}

	// refused before anything is sent: a mode setMode does not take, a bad rise or time
	for _, c := range []struct{ code, err string }{
		{`TH:setMode(3)`, "mode must be 0 (set point), 1 (holiday) or 2 (auto)"},
		{`TH:setMode("1")`, "mode must be 0"},
		{`TH:heatUp(0, 30)`, "delta must be above 0"},
		{`TH:heatUp(16, 30)`, "delta must be above 0"},
		{`TH:heatUp(2, 0)`, "minutes must be a whole number"},
		{`TH:heatUp(2, 1.5)`, "minutes must be a whole number"},
	} {
		got := mustExec(t, engine, `(function()
			_calls = {}
			local ok, err = pcall(function() `+c.code+` end)
			return tostring(ok) .. "|" .. tostring(err) .. "|" .. #_calls
		end)()`)
		if !strings.HasPrefix(got, "false|") || !strings.Contains(got, c.err) || !strings.HasSuffix(got, "|0") {
			t.Errorf("%s = %s, want an error with %q and nothing sent", c.code, got, c.err)
		}
	}
}

// One HA scene for the whole house (away, off, boost on 14 thermostats) is no burst: a CLU gets
// one command per SEND_SPACING_MS, each thermostat its own; another CLU does not wait for it.
func TestRemoteThermostatWholeHouseIsSpaced(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	got := mustExec(t, engine, `(function()
		local timers, sent = {}, {}
		RemoteThermostat._timer = function(ms, fn) table.insert(timers, fn); return #timers end
		local function clu(name)
			return { execute = function() end, executeNoReply = function(s, i, cmd) table.insert(sent, name .. cmd) end }
		end
		local one, two = clu("a."), clu("b.")
		local list = {}
		for i = 1, 14 do list[i] = RemoteThermostat:new(one, "THE" .. i, "t" .. i) end
		local other = RemoteThermostat:new(two, "THE1", "other")
		local out = {}
		for i, f in ipairs({ function(x) x:setMode(1) end, function(x) x:stop() end, function(x) x:heatUp(2, 60) end }) do
			sent = {}
			for j, th in ipairs(list) do f(th) end
			local atOnce, most = #sent, 0
			f(other)
			local otherAtOnce = #sent - atOnce
			while #timers > 0 do
				local due = timers
				timers = {}
				local before = #sent
				for j, fn in ipairs(due) do fn() end
				most = math.max(most, #sent - before)
			end
			local seen, distinct = {}, 0
			for j, c in ipairs(sent) do if not seen[c] then seen[c] = true; distinct = distinct + 1 end end
			table.insert(out, atOnce .. "/" .. otherAtOnce .. "/" .. most .. "/" .. #sent .. "/" .. distinct)
		end
		return table.concat(out, ",")
	end)()`)
	if want := "1/1/1/15/15,1/1/1/15/15,1/1/1/15/15"; got != want {
		t.Errorf("at once/other CLU at once/most per tick/sent/distinct = %s, want %s", got, want)
	}
}

// With the engine's timers used up (setTimeout gives -1) the commands go out at once, and a later
// Stop still reaches the CLU: a queue left busy showed "off" while the heating ran.
func TestRemoteThermostatNoTimersLeft(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	got := mustExec(t, engine, `(function()
		local sent, real = {}, setTimeout
		local th = RemoteThermostat:new({ execute = function() end,
			executeNoReply = function(s, i, cmd) table.insert(sent, cmd) end }, "THE1", "t")
		setTimeout = function() return -1 end
		th:start()
		th:setMode(2)
		setTimeout = real
		th:stop()
		return table.concat(sent, ";")
	end)()`)
	if want := "THE1:execute(0);THE1:execute(6);THE1:execute(7);THE1:execute(1)"; got != want {
		t.Errorf("sent %s, want %s", got, want)
	}
}

// Off/heat and the presets from HA reach the thermostat; the preset is published from the mode.
func TestHAClimateModeAndPresetCommands(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(haClimateSetup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	mustExec(t, engine, `expose(TH, "climate", { name = "Salon", boost = { delta = 3, minutes = 30 } })`)

	got := mustExec(t, engine, `(function()
		RemoteThermostat.SEND_SPACING_MS = 0 -- what is sent, not when
		report(1, 0, 21, 21, 20.4)
		local out = {}
		for i, c in ipairs({
			{ "mode", "off" }, { "mode", "heat" },
			{ "preset_mode", "away" }, { "preset_mode", "schedule" }, { "preset_mode", "boost" },
			{ "preset_mode", "none" },
		}) do
			_calls = {}
			local ok, err = HACommands.handleExposedMessage(BASE .. "/" .. c[1] .. "/set", c[2])
			table.insert(out, c[2] .. ":" .. tostring(ok) .. (err and ("/" .. err) or "") .. "=" .. table.concat(_calls, ";") ..
				"@" .. _last(BASE .. "/mode") .. "/" .. _last(BASE .. "/preset_mode"))
		end
		return table.concat(out, ",")
	end)()`)
	want := "off:true=THE1:execute(1)@off/none,heat:true=THE1:execute(0)@heat/none," +
		"away:true=THE1:execute(5)@heat/away,schedule:true=THE1:execute(6);THE1:execute(7)@heat/schedule," +
		"boost:true=THE1:execute(4, 3, 30)@heat/boost,none:true=THE1:execute(4, 0, 1);THE1:execute(6);THE1:execute(8)@heat/none"
	if got != want {
		t.Errorf("mode/preset commands\n got: %s\nwant: %s", got, want)
	}

	// the CLU's mode is published as the preset
	got = mustExec(t, engine, `(function()
		local out = {}
		for m = 0, 3 do
			report(1, m, 21, 21, 20.4)
			table.insert(out, _last(BASE .. "/preset_mode"))
		end
		return table.concat(out, ",")
	end)()`)
	if got != "none,away,schedule,boost" {
		t.Errorf("preset of modes 0..3 = %s, want none,away,schedule,boost", got)
	}

	// refused, nothing sent: a mode it does not have, a preset it does not have, not a preset
	got = mustExec(t, engine, `(function()
		_calls = {}
		local out = {}
		for _, c in ipairs({
			{ "mode", "cool" }, { "mode", "auto" }, { "preset_mode", "eco" }, { "preset_mode", "" },
		}) do
			local ok, err = HACommands.handleExposedMessage(BASE .. "/" .. c[1] .. "/set", c[2])
			table.insert(out, tostring(ok) .. ":" .. tostring(err))
		end
		return table.concat(out, ",") .. "|" .. #_calls
	end)()`)
	if want := "false:invalid mode,false:invalid mode,false:invalid preset,false:invalid preset|0"; got != want {
		t.Errorf("refused\n got: %s\nwant: %s", got, want)
	}

	// another type does not take a climate's mode or preset
	got = mustExec(t, engine, `(function()
		local clu = { execute = function() end, executeNoReply = function(s, i, cmd) table.insert(_calls, cmd) end }
		local sw = RemoteSwitch:new(clu, "DOU1", "lampa")
		registerObject("CLU1.DOU1", sw)
		expose(sw, "switch", { name = "Lampa" })
		_calls = {}
		local a, ea = HACommands.handleExposedMessage("vclu/exposed/vclu/switch/clu1_dou1/mode/set", "off")
		local b, eb = HACommands.handleExposedMessage("vclu/exposed/vclu/switch/clu1_dou1/preset_mode/set", "away")
		return tostring(a) .. ":" .. tostring(ea) .. "," .. tostring(b) .. ":" .. tostring(eb) .. "|" .. #_calls
	end)()`)
	if want := "false:only a climate takes mode,false:only a climate takes preset_mode|0"; got != want {
		t.Errorf("switch\n got: %s\nwant: %s", got, want)
	}
}

// Without the default boost (2 °C for 60 min) a boost option changes it; boost = false drops the
// preset, and a heat-up the CLU reports is then no preset HA knows: none is published.
func TestHAClimateBoostOption(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(haClimateSetup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	got := mustExec(t, engine, `(function()
		expose(TH, "climate", { name = "Salon" })
		_calls = {}
		HACommands.handleExposedMessage(BASE .. "/preset_mode/set", "boost")
		return table.concat(_calls, ";")
	end)()`)
	if got != "THE1:execute(4, 2, 60)" {
		t.Errorf("default boost = %s, want THE1:execute(4, 2, 60)", got)
	}

	mustExec(t, engine, `ExposedObjects:get("CLU1.THE1"):unexpose(); _pub = {}; expose(TH, "climate", { name = "Salon", boost = false })`)
	d := climateDiscovery(t, engine)
	if presets, _ := json.Marshal(d["preset_modes"]); string(presets) != `["away","schedule"]` {
		t.Errorf("preset_modes with boost = false: %s, want [\"away\",\"schedule\"]", presets)
	}
	got = mustExec(t, engine, `(function()
		_calls = {}
		report(1, 0, 21, 21, 20.4)
		local ok, err = HACommands.handleExposedMessage(BASE .. "/preset_mode/set", "boost")
		_pub = {}
		report(1, 3, 21, 23, 20.4)
		return tostring(ok) .. ":" .. tostring(err) .. "|" .. #_calls .. "|" .. _count(BASE .. "/preset_mode")
	end)()`)
	if got != "false:invalid preset|0|0" {
		t.Errorf("boost = false: command|sent|preset published = %s, want false:invalid preset|0|0", got)
	}

	// the option is checked when exposed
	for _, c := range []struct{ code, err string }{
		{`expose(TH, "climate", { name = "S", path = "b1", boost = 2 })`, "boost must be false or"},
		{`expose(TH, "climate", { name = "S", path = "b2", boost = { delta = 20 } })`, "boost.delta must be above 0"},
		{`expose(TH, "climate", { name = "S", path = "b3", boost = { minutes = 0 } })`, "boost.minutes must be a whole number"},
		{`expose(TH, "climate", { name = "S", path = "b4", boost = { time = 5 } })`, "boost: unknown key 'time'"},
		{`expose(VirtualSwitch:new("x"), "switch", { name = "X", boost = { delta = 1 } })`, "boost is for a climate"},
	} {
		got := mustExec(t, engine, `(function()
			local ok, err = pcall(function() `+c.code+` end)
			return tostring(ok) .. "|" .. tostring(err)
		end)()`)
		if !strings.HasPrefix(got, "false|") || !strings.Contains(got, c.err) {
			t.Errorf("%s = %s, want an error with %q", c.code, got, c.err)
		}
	}
}

// A VirtualThermostat has set point and holiday (its MODES) and no heatUp: only away is a preset.
func TestHAClimateVirtualThermostatPresets(t *testing.T) {
	te := newVTEngine(t)
	if _, err := te.Execute(haClimateSetup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	mustExec(t, te.LuaEngine, `
		VT = VirtualThermostat:new("salon", { source = VirtualNumber:new("t"), output = VirtualSwitch:new("o"), setpoint = 21, holiday = 16 })
		expose(VT, "climate", { name = "Salon", path = "virt.salon" })`)
	payload := mustExec(t, te.LuaEngine, `(function()
		for _, p in ipairs(_pub) do
			if p.topic == "homeassistant/climate/vclu_virt_salon/config" and p.payload ~= "" then return p.payload end
		end
		return ""
	end)()`)
	var d map[string]any
	if err := json.Unmarshal([]byte(payload), &d); err != nil {
		t.Fatalf("discovery: %v\n%s", err, payload)
	}
	if presets, _ := json.Marshal(d["preset_modes"]); string(presets) != `["away"]` {
		t.Errorf("preset_modes = %s, want [\"away\"]", presets)
	}
	modeTopic, _ := d["mode_command_topic"].(string)
	if !strings.HasSuffix(modeTopic, "/mode/set") {
		t.Fatalf("mode_command_topic = %v", d["mode_command_topic"])
	}
	got := mustExec(t, te.LuaEngine, `(function()
		local base = "`+strings.TrimSuffix(modeTopic, "/mode/set")+`"
		local out = {}
		for _, c in ipairs({ { "preset_mode", "away" }, { "mode", "off" }, { "preset_mode", "schedule" },
			{ "preset_mode", "none" }, { "mode", "heat" } }) do
			local ok = HACommands.handleExposedMessage(base .. "/" .. c[1] .. "/set", c[2])
			table.insert(out, tostring(ok) .. ":" .. VT:getMode() .. "/" .. VT:getState())
		end
		return table.concat(out, ",")
	end)()`)
	if got != "true:1/1,true:1/0,false:1/0,true:0/0,true:0/1" {
		t.Errorf("ok:mode/state = %s, want true:1/1,true:1/0,false:1/0,true:0/0,true:0/1", got)
	}
}
