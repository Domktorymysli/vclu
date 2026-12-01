package lua

import (
	"encoding/json"
	"strings"
	"testing"
)

// clickSetup starts a Lua engine whose HA publisher records what it publishes (with the
// retain flag) and whose HomeKit notifications are recorded in _hk.
func clickSetup(t *testing.T, script string) *LuaEngine {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	setup := `
		_pub = {}
		_hk = {}
		__go_homekit_notify = function(path, value, typ)
			table.insert(_hk, path .. "=" .. tostring(value) .. ":" .. tostring(typ))
		end
		HAStatePublisher.setup({
			publish = function(self, topic, payload, qos, retain)
				table.insert(_pub, { topic = topic, payload = payload, retain = retain })
			end,
			subscribe = function() end, unsubscribe = function() end,
		})
		-- what reached HA's event topics since the last call, and HomeKit's notifications
		function _events()
			local out = {}
			for _, p in ipairs(_pub) do
				if p.topic:find("/event/", 1, true) and p.topic:find("/state$") then
					table.insert(out, p.topic:match("/event/([%w_]+)/") .. "=" .. p.payload .. ":" .. tostring(p.retain))
				end
			end
			_pub = {}
			local hk = table.concat(_hk, " ")
			_hk = {}
			return table.concat(out, " ") .. " | " .. hk
		end
	` + script
	if _, err := engine.Execute(setup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	return engine
}

// A click is an HA event entity: event_types are its kinds, device_class button unless the
// option says otherwise, no command_topic, and nothing on its state topic at discovery.
func TestHADiscoveryClick(t *testing.T) {
	engine := clickSetup(t, `
		local clu = { executeNoReply = function() end }
		expose(VirtualClick:new("a"), "click", { path = "t:all" })
		expose(VirtualClick:new("b"), "click", { path = "t:two", kinds = { "single", "long" } })
		expose(RemoteSensor:new(clu, "DIN1", "wejscie"), "click", { path = "t:din" })
		expose(VirtualClick:new("c"), "click", { path = "t:bell", device_class = "doorbell" })
		expose(VirtualClick:new("d"), "click", { path = "t:odd", device_class = "temperature" })
	`)
	cases := []struct {
		id, class string
		kinds     []any
	}{
		{"t_all", "button", []any{"single", "double", "long"}},
		{"t_two", "button", []any{"single", "long"}},
		{"t_din", "button", []any{"single", "long"}}, // a Grenton input has no double click
		{"t_bell", "doorbell", []any{"single", "double", "long"}},
		{"t_odd", "button", []any{"single", "double", "long"}}, // HA refuses an event of another class
	}
	for _, c := range cases {
		topic, p := discovery(t, engine, c.id)
		if !strings.HasPrefix(topic, "homeassistant/event/") {
			t.Errorf("%s: announced as %s, want an event", c.id, topic)
		}
		got, _ := json.Marshal(p["event_types"])
		want, _ := json.Marshal(c.kinds)
		if string(got) != string(want) || p["device_class"] != c.class {
			t.Errorf("%s: event_types %s device_class %v, want %s %s", c.id, got, p["device_class"], want, c.class)
		}
		if _, ok := p["command_topic"]; ok {
			t.Errorf("%s: a click takes no commands: %v", c.id, p)
		}
		if st, _ := p["state_topic"].(string); st != "vclu/exposed/t/event/"+strings.TrimPrefix(c.id, "t_")+"/state" {
			t.Errorf("%s: state_topic %q", c.id, st)
		}
	}
	if got := mustExec(t, engine, `_events()`); got != " | " {
		t.Errorf("published at discovery: %q, want nothing", got)
	}
}

// Each click publishes {"event_type": kind}, not retained, also the same kind twice in a row,
// and reaches HomeKit as 0 single, 1 double, 2 long.
func TestHAClickPublishesEvent(t *testing.T) {
	engine := clickSetup(t, `
		_b = VirtualClick:new("b")
		_h = expose(_b, "click", { path = "t:b" })
	`)
	mustExec(t, engine, `_events()`)
	got := mustExec(t, engine, `(function()
		_b:click()
		_b:click("double")
		_b:click("long")
		_b:click("long")
		return _events()
	end)()`)
	want := `b={"event_type":"single"}:false b={"event_type":"double"}:false b={"event_type":"long"}:false ` +
		`b={"event_type":"long"}:false | t:b=0:click t:b=1:click t:b=2:click t:b=2:click`
	if got != want {
		t.Errorf("clicks:\n got  %s\n want %s", got, want)
	}
	if got := mustExec(t, engine, `tostring(_b:getValue()) .. " " .. tostring(_h:getLastChanged() ~= nil)`); got != "long true" {
		t.Errorf("value and last change after the clicks: %s", got)
	}
	// no state change, so no history entry and no state_changed
	if got := mustExec(t, engine, `(function()
		local n = 0
		StateBus:getShared():on("state_changed", function() n = n + 1 end)
		_b:click()
		return tostring(n)
	end)()`); got != "0" {
		t.Errorf("a click made %s state changes, want none", got)
	}
}

// A kind the button does not have, a click kept off MQTT, HomeKit or hidden goes nowhere there.
func TestClickKindNotListedGoesNowhere(t *testing.T) {
	engine := clickSetup(t, `
		_two = VirtualClick:new("two")
		expose(_two, "click", { path = "t:two", kinds = { "single", "long" } })
		_nomqtt = VirtualClick:new("m")
		expose(_nomqtt, "click", { path = "t:nomqtt", mqtt = false })
		_nohk = VirtualClick:new("h")
		expose(_nohk, "click", { path = "t:nohk", homekit = false })
		_hid = VirtualClick:new("x")
		expose(_hid, "click", { path = "t:hidden" })
		MqttAccess.isHidden = function(path) return path == "t:hidden" end
	`)
	mustExec(t, engine, `_events()`)
	got := mustExec(t, engine, `(function()
		_two:click("double")
		_nomqtt:click()
		_nohk:click()
		_hid:click()
		return _events()
	end)()`)
	if want := `nohk={"event_type":"single"}:false | t:nomqtt=0:click t:hidden=0:click`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// After unexpose a click goes nowhere; exposed again, each click is published once.
func TestClickAfterUnexpose(t *testing.T) {
	engine := clickSetup(t, `
		_b = VirtualClick:new("b")
		_h = expose(_b, "click", { path = "t:b" })
	`)
	got := mustExec(t, engine, `(function()
		_h:unexpose()
		_events()
		_b:click()
		local gone = _events()
		expose(_b, "click", { path = "t:b" })
		_events()
		_b:click()
		return gone .. " / " .. _events()
	end)()`)
	if want := ` |  / b={"event_type":"single"}:false | t:b=0:click`; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A command to a click's topic and setValue on its handle are refused: it only reports.
func TestHAClickRefusesCommand(t *testing.T) {
	engine := clickSetup(t, `
		_b = VirtualClick:new("b")
		_h = expose(_b, "click", { path = "t:b" })
		_ok, _err = HACommands.handleExposedMessage("vclu/exposed/t/event/b/set", "single")
	`)
	got := mustExec(t, engine, `tostring(_ok) .. " " .. tostring(_err) .. " " .. tostring(_h:setValue(1))
		.. " " .. tostring(_b:getValue())`)
	if got != "false object is readonly false nil" {
		t.Errorf("command to a click: %s", got)
	}
	if got := mustExec(t, engine, `_events()`); got != " | " {
		t.Errorf("a refused command published %q", got)
	}
}

// A Grenton input exposed as a click: its value changes are no clicks; OnClick and OnLongPress
// forwarded from the CLU with _:event are; OnHold is not.
func TestClickFromGrentonInput(t *testing.T) {
	engine := clickSetup(t, `
		local clu = { executeNoReply = function() end }
		_din = RemoteSensor:new(clu, "DIN1", "wejscie")
		_registry["CLU1.DIN1"] = _din
		expose(_din, "click", { name = "Przycisk" })
	`)
	mustExec(t, engine, `_events()`)
	got := mustExec(t, engine, `(function()
		_din:updateState(1)
		_din:updateState(0)
		_din:updateState(1)
		local value = _events()
		_:event("CLU1.DIN1.OnClick")
		_:event("CLU1.DIN1.OnLongPress")
		_:event("CLU1.DIN1.OnHold")
		_:event("CLU1.DIN1.OnShortPress")
		return value .. " / " .. _events()
	end)()`)
	want := ` |  / clu1_din1={"event_type":"single"}:false clu1_din1={"event_type":"long"}:false | ` +
		`CLU1.DIN1=0:click CLU1.DIN1=2:click`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A wrong kinds, kinds on another type, a source without onEvent and a wrong kind of
// VirtualClick:click raise at the caller's line.
func TestExposeClickRefused(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	for _, c := range []struct{ script, msg string }{
		{`expose(VirtualClick:new("x"), "click", { path = "t:x", kinds = { "triple" } })`, "is not a kind"},
		{`expose(VirtualClick:new("x"), "click", { path = "t:x", kinds = { "single", "single" } })`, "is repeated"},
		{`expose(VirtualClick:new("x"), "click", { path = "t:x", kinds = "single" })`, "kinds must be a list"},
		{`expose(VirtualClick:new("x"), "click", { path = "t:x", kinds = {} })`, "kinds must be a list"},
		{`expose(VirtualSwitch:new("x"), "switch", { path = "t:x", kinds = { "single" } })`, "kinds is for a click"},
		{`expose({ get = function() return 0 end }, "click", { path = "t:x" })`, "needs an object with onEvent"},
		{`VirtualClick:new("x"):click("triple")`, "kind must be single, double, long"},
	} {
		_, err := engine.Execute("local q = 1\nq = q + 1\n" + c.script)
		if err == nil || !strings.Contains(err.Error(), c.msg) || !strings.Contains(err.Error(), ":3:") {
			t.Errorf("%s: err = %v, want %q at line 3", c.script, err, c.msg)
		}
	}
	if got := mustExec(t, engine, `tostring(ExposedObjects:get("t:x") ~= nil)`); got != "false" {
		t.Error("a refused click was exposed")
	}
}

// The type is in the type map, read-only, and HomeKit's list carries its kinds.
func TestExposeClickRegistry(t *testing.T) {
	engine := clickSetup(t, `
		_b = VirtualClick:new("b")
		_b:expose({ path = "t:b", kinds = { "single", "double" } })
	`)
	got := mustExec(t, engine, `(function()
		local TypeMap = require("TypeMap")
		local caps = ExposedObjects:getCapabilities("click")
		return TypeMap.getHAComponent("click") .. " " .. tostring(caps.write) .. " " .. ExposedObjects:get("t:b").type
	end)()`)
	if got != "event false click" {
		t.Errorf("got %s", got)
	}
	var objs []struct {
		Path  string   `json:"path"`
		Kinds []string `json:"kinds"`
	}
	if err := json.Unmarshal([]byte(mustExec(t, engine, `ExposedObjects:toJSON({ homekit = true })`)), &objs); err != nil {
		t.Fatal(err)
	}
	if len(objs) != 1 || strings.Join(objs[0].Kinds, ",") != "single,double" {
		t.Errorf("HomeKit list: %+v", objs)
	}
}

// button keeps its discovery: a button to press, with no event_types.
func TestHADiscoveryButtonUnchanged(t *testing.T) {
	engine := clickSetup(t, `
		expose(VirtualSwitch:new("dzwonek"), "button", { path = "t:btn" })
	`)
	topic, p := discovery(t, engine, "t_btn")
	if !strings.HasPrefix(topic, "homeassistant/button/") {
		t.Errorf("button announced as %s", topic)
	}
	for _, k := range []string{"event_types", "device_class"} {
		if _, ok := p[k]; ok {
			t.Errorf("a button got %s: %v", k, p)
		}
	}
}
