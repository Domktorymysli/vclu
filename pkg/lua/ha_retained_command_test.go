package lua

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/broker"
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

// Contract: after a reconnect of the same client the broker sends the retained command again on
// the new subscriptions; it runs nothing. A command HA publishes with retain while vclu is
// subscribed comes as live (the broker clears the flag) and runs.
func TestContract_HA_RetainedCommandIgnoredAfterReconnect(t *testing.T) {
	b, port := startTestBroker(t)
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(retainedSetup); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	defer mustExec(t, engine, `VT:stop()`)

	const topic = "vclu/exposed/vclu/switch/clu1_dou1/set"
	mustExec(t, engine, `(function()
		_ignored = 0
		local log = Logger:getShared()
		local warn = log.warn
		log.warn = function(self, fmt, ...)
			if tostring(fmt):find("Retained command ignored", 1, true) then _ignored = _ignored + 1 end
			return warn(self, fmt, ...)
		end
		_calls = {}
		cli = MQTT:new("retained_r")
		cli:setHost("127.0.0.1"):setPort(`+fmt.Sprint(port)+`)
		HACommands.setup(cli)
		cli:connect()
		return ""
	end)()`)
	calls := func() string { got, _ := engine.Execute(`return tostring(#_calls)`); return got }
	ignored := func() int { got, _ := engine.Execute(`return _ignored`); n := 0; _, _ = fmt.Sscan(got, &n); return n }
	subscribed := func(b *broker.Broker) func() bool {
		return func() bool { return slices.Contains(brokerSubs(b, "vclu_retained_r"), "vclu/exposed/+/+/+/set") }
	}
	waitMQTT(t, engine, "subscription", subscribed(b))

	// published with retain while subscribed: delivered live, runs
	if err := b.Publish(topic, []byte("ON"), true); err != nil {
		t.Fatal(err)
	}
	waitMQTT(t, engine, "live ON with retain", func() bool { return calls() == "1" })
	if n := ignored(); n != 0 {
		t.Fatalf("live ON published with retain was ignored (%d)", n)
	}

	// the broker goes away and comes back with the command still retained
	if err := b.Stop(); err != nil {
		t.Fatal(err)
	}
	b2 := broker.New(&broker.Config{Enabled: true, Port: port})
	if err := b2.Start(); err != nil {
		t.Skipf("port taken meanwhile: %v", err)
	}
	t.Cleanup(func() { _ = b2.Stop() })
	if err := b2.Publish(topic, []byte("ON"), true); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `_calls = {}; return ""`)
	deadline := time.Now().Add(30 * time.Second)
	for ignored() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no retained command after the reconnect within 30 s")
		}
		_, _ = engine.Execute(`MQTT.pollEvents(); MQTT.pollMessages()`)
		time.Sleep(20 * time.Millisecond)
	}
	if got := calls(); got != "0" {
		t.Fatalf("retained ON after a reconnect: %s CLU calls, want 0", got)
	}

	if err := b2.Publish(topic, []byte("OFF"), false); err != nil {
		t.Fatal(err)
	}
	waitMQTT(t, engine, "live OFF after the reconnect", func() bool { return calls() == "1" })
}

// Contract: a climate's off/heat and preset left retained on the broker run nothing (a retained
// "off" would stop the heating at every reconnect); the same message live runs.
func TestContract_HA_RetainedClimateCommandIgnored(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(retainedSetup + `
		RemoteThermostat.SEND_SPACING_MS = 0 -- what is sent, not when
		expose(TH, "climate", { name = "Termostat" })
	`); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	defer mustExec(t, engine, `VT:stop()`)

	// A Grenton thermostat: a command sends an execute to the CLU.
	for _, c := range []struct{ topic, payload string }{
		{"vclu/exposed/vclu/climate/clu1_the1/mode/set", "off"},
		{"vclu/exposed/vclu/climate/clu1_the1/mode/set", "heat"},
		{"vclu/exposed/vclu/climate/clu1_the1/preset_mode/set", "away"},
		{"vclu/exposed/vclu/climate/clu1_the1/preset_mode/set", "boost"},
	} {
		got := mustExec(t, engine, fmt.Sprintf(`(function()
			_calls = {}
			local n = deliver(%q, %q, 0, true)
			local retained = #_calls
			deliver(%q, %q, 0, false)
			return n .. "|" .. retained .. "|" .. tostring(#_calls > 0)
		end)()`, c.topic, c.payload, c.topic, c.payload))
		if got != "1|0|true" {
			t.Errorf("%s %s: handlers|retained CLU calls|live ran = %s, want 1|0|true", c.topic, c.payload, got)
		}
	}

	// A VirtualThermostat: a retained off leaves it heating, a retained preset leaves its mode.
	got := mustExec(t, engine, `(function()
		local mode, preset = "vclu/exposed/vclu/climate/clu1_vt1/mode/set", "vclu/exposed/vclu/climate/clu1_vt1/preset_mode/set"
		deliver(mode, "off", 0, true)
		deliver(preset, "away", 0, true)
		local retained = VT:getState() .. "/" .. VT:getMode()
		deliver(preset, "away", 0, false)
		deliver(mode, "off", 0, false)
		return retained .. "|" .. VT:getState() .. "/" .. VT:getMode()
	end)()`)
	if got != "1/0|0/1" {
		t.Errorf("VirtualThermostat state/mode after retained|live = %s, want 1/0|0/1", got)
	}
}
