package lua

import (
	"fmt"
	"slices"
	"testing"
)

// retainedSetup: a switch, a dimmer, a blind with tilt and a VirtualThermostat, all exposed.
const retainedSetup = thermostatsSetup + `
	DIM = RemoteLight:new(clu, "DIM1", "kinkiet")
	registerObject("CLU1.DIM1", DIM)
	ROL = RemoteCover:new(clu, "ROL1", "salon")
	ROL._hasPosition = true
	ROL._hasTilt = true
	registerObject("CLU1.ROL1", ROL)
	expose(DOU, "switch", { name = "Lampa" })
	expose(DIM, "light", { name = "Kinkiet" })
	expose(ROL, "cover", { name = "Roleta" })
	expose(VT, "climate", { name = "Salon" })
`

// A command left retained on the broker is resent on every subscribe: it runs nothing.
// The same message without retain runs.
func TestHA_RetainedCommandIgnored(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(retainedSetup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	defer mustExec(t, engine, `VT:stop()`)

	cases := []struct{ topic, payload string }{
		{"vclu/exposed/vclu/switch/clu1_dou1/set", "ON"},
		{"vclu/exposed/vclu/light/clu1_dim1/brightness/set", "128"},
		{"vclu/exposed/vclu/cover/clu1_rol1/position/set", "50"},
		{"vclu/exposed/vclu/cover/clu1_rol1/tilt/set", "100"},
		{"vclu/exposed/vclu/climate/clu1_vt1/target_temp/set", "25"},
	}
	for _, c := range cases {
		got := mustExec(t, engine, fmt.Sprintf(`(function()
			_calls = {}
			local sp = VT:getSetpoint()
			local n = deliver(%q, %q, 0, true)
			local retained = #_calls .. "/" .. tostring(VT:getSetpoint() ~= sp)
			deliver(%q, %q, 0, false)
			local live = tostring(#_calls > 0 or VT:getSetpoint() ~= sp)
			return n .. "|" .. retained .. "|" .. live
		end)()`, c.topic, c.payload, c.topic, c.payload))
		if got != "1|0/false|true" {
			t.Errorf("%s: handlers|retained calls/setpoint changed|live ran = %s, want 1|0/false|true", c.topic, got)
		}
	}
}

// Contract: a retained ON on an exposed switch's /set, left on the broker, does not switch
// it on when vclu subscribes, nor when it subscribes again; a live ON does.
func TestContract_HA_RetainedCommandIgnoredOnResubscribe(t *testing.T) {
	b, port := startTestBroker(t)
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(retainedSetup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	defer mustExec(t, engine, `VT:stop()`)

	const topic = "vclu/exposed/vclu/switch/clu1_dou1/set"
	if err := b.Publish(topic, []byte("ON"), true); err != nil {
		t.Fatal(err)
	}
	// Count the warnings, so the test knows the retained message did arrive.
	mustExec(t, engine, `(function()
		_ignored = 0
		local log = Logger:getShared()
		local warn = log.warn
		log.warn = function(self, fmt, ...)
			if tostring(fmt):find("Retained command ignored", 1, true) then _ignored = _ignored + 1 end
			return warn(self, fmt, ...)
		end
		return ""
	end)()`)
	calls := func() string { got, _ := engine.Execute(`return tostring(#_calls)`); return got }
	ignored := func() string { got, _ := engine.Execute(`return tostring(_ignored)`); return got }
	connect := func(id, wantIgnored string) {
		t.Helper()
		if _, err := engine.Execute(fmt.Sprintf(`
			_calls = {}
			cli = MQTT:new(%q)
			cli:setHost("127.0.0.1"):setPort(%d)
			HACommands.setup(cli)
			cli:connect()
		`, id, port)); err != nil {
			t.Fatalf("lua: %v", err)
		}
		waitMQTT(t, engine, "subscription", func() bool {
			return slices.Contains(brokerSubs(b, "vclu_"+id), "vclu/exposed/+/+/+/set")
		})
		// The broker sends the retained message right after the subscription.
		waitMQTT(t, engine, "retained message", func() bool { return ignored() == wantIgnored })
	}

	connect("retained_a", "1")
	if got := calls(); got != "0" {
		t.Fatalf("retained ON on subscribe: %s CLU calls, want 0", got)
	}
	if err := b.Publish(topic, []byte("ON"), false); err != nil {
		t.Fatal(err)
	}
	waitMQTT(t, engine, "live ON", func() bool { return calls() == "1" })

	mustExec(t, engine, `cli:destroy()`)
	connect("retained_b", "2")
	if got := calls(); got != "0" {
		t.Errorf("retained ON on a second subscribe: %s CLU calls, want 0", got)
	}
}
