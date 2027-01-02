package lua

import (
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/broker"
)

// After the default MQTT client reconnects, or Home Assistant sends "online" on
// homeassistant/status, discovery and states go out again once, after 1-5 s, by the
// current access rules (#434). Without a drop there is one discovery, at setup.

// The real MQTT client on a fake link; timers are held until _fire().
const haRediscoverySetup = `
	__link = { up = true, events = {}, pub = {}, logs = {}, subs = {}, unsubs = {}, upAt = nil }
	__go_mqtt_is_connected = function() return __link.up end
	__go_mqtt_subscribe = function(id, topic) table.insert(__link.subs, topic); return true end
	__go_mqtt_unsubscribe = function(id, topic) table.insert(__link.unsubs, topic); return true end
	__go_mqtt_publish = function(id, topic, payload)
		table.insert(__link.pub, { topic = topic, payload = payload })
		-- the link opens on this publish
		if __link.upAt and #__link.pub >= __link.upAt then __link.up = true end
	end
	__clock = { now = 0 }
	HAStatePublisher.clock = function() return __clock.now end
	__go_mqtt_poll_event = function()
		if #__link.events == 0 then return nil end
		return table.remove(__link.events, 1), "MQTT", "", ""
	end
	_timers = {}
	HAStatePublisher.timer = function(ms, fn) table.insert(_timers, { ms = ms, fn = fn }) end

	local lg = Logger:getShared()
	local info = lg.info
	lg.info = function(self, fmt, ...)
		if type(fmt) == "string" and fmt:find("republished discovery", 1, true) then
			table.insert(__link.logs, string.format(fmt, ...))
		end
		return info(self, fmt, ...)
	end

	local function mk()
		return {
			_type = "DOUT", _lastState = 0,
			get = function(s) return s._lastState end,
			set = function(s, i, v) s._lastState = v end,
			onChange = function(s, cb) return function() end end,
		}
	end
	AccessControl.set("mqtt", "t:hidden", "hidden")
	AccessControl.set("mqtt", "t:ro", "readonly")
	expose(mk(), "switch", { name = "Shown", path = "t:shown" })
	expose(mk(), "switch", { name = "Hidden", path = "t:hidden" })
	expose(mk(), "switch", { name = "Ro", path = "t:ro" })
	-- in the registry, not exposed: the panel's refresh clears its discovery
	registerObject("CLU212345678.DIN0001", mk())

	-- non-empty configs published to a topic
	function _configs(topic)
		local n = 0
		for i, p in ipairs(__link.pub) do
			if p.topic == topic and p.payload ~= "" then n = n + 1 end
		end
		return n
	end
	function _last(topic)
		local v = ""
		for i, p in ipairs(__link.pub) do if p.topic == topic then v = p.payload end end
		return v
	end
	function _count(sub)
		local n = 0
		for i, p in ipairs(__link.pub) do if p.topic:find(sub, 1, true) then n = n + 1 end end
		return n
	end
	function _has(list, v)
		for i, x in ipairs(list) do if x == v then return true end end
		return false
	end
	function _events(...)
		for i, e in ipairs({ ... }) do table.insert(__link.events, e) end
		MQTT.pollEvents()
	end
	function _fire()
		local t = _timers
		_timers = {}
		for i, x in ipairs(t) do x.fn() end
		return #t
	end
`

const shownTopic = "homeassistant/switch/t_shown/config"

func newRediscoveryEngine(t *testing.T) *LuaEngine {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	setupRediscovery(t, engine)
	return engine
}

// setupRediscovery: modules have exposed their objects, then the HA integration starts
// on a connected client and the connect event of that connection arrives.
func setupRediscovery(t *testing.T, engine *LuaEngine) {
	t.Helper()
	if _, err := engine.Execute(haRediscoverySetup); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := engine.Execute(`HAIntegration.setup(MQTT); _events("connect_result")`); err != nil {
		t.Fatalf("HA setup: %v", err)
	}
}

func reconnect(t *testing.T, engine *LuaEngine) {
	t.Helper()
	if _, err := engine.Execute(`_events("connection_lost", "connect_result")`); err != nil {
		t.Fatal(err)
	}
}

func TestHARediscovery_NoDropOneDiscovery(t *testing.T) {
	engine := newRediscoveryEngine(t)
	mustLua(t, engine, `#_timers`, "0")
	mustLua(t, engine, `_fire()`, "0")
	mustLua(t, engine, `_configs("`+shownTopic+`")`, "1")
	mustLua(t, engine, `#__link.logs`, "0")
}

func TestHARediscovery_ReconnectRefreshesOnce(t *testing.T) {
	engine := newRediscoveryEngine(t)
	reconnect(t, engine)

	mustLua(t, engine, `#_timers`, "1")
	mustLua(t, engine, `tostring(_timers[1].ms >= 1000 and _timers[1].ms <= 5000)`, "true")
	mustLua(t, engine, `_configs("`+shownTopic+`")`, "1") // not before the delay
	mustLua(t, engine, `_fire()`, "1")

	mustLua(t, engine, `_configs("`+shownTopic+`")`, "2")
	mustLua(t, engine, `_configs("vclu/exposed/t/switch/shown/state")`, "2") // the state too
	mustLua(t, engine, `_last("vclu/status")`, "online")
	mustLua(t, engine, `_configs("homeassistant/switch/t_hidden/config")`, "0")
	ro := mustExec(t, engine, `_last("homeassistant/binary_sensor/t_ro/config")`)
	if ro == "" || strings.Contains(ro, "command_topic") {
		t.Errorf("readonly object after reconnect: %q", ro)
	}
	mustLua(t, engine, `_configs("homeassistant/switch/t_ro/config")`, "0")
	mustLua(t, engine, `table.concat(__link.logs, "|")`, "[HA] republished discovery for 2 objects after reconnect")
}

func TestHARediscovery_TwoReconnectsOneRefresh(t *testing.T) {
	engine := newRediscoveryEngine(t)
	reconnect(t, engine)
	reconnect(t, engine)
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `_configs("`+shownTopic+`")`, "2")
	mustLua(t, engine, `#__link.logs`, "1")
}

// The integration set up again in the same state (a save in the MQTT settings) or in a
// new state (a reload, a reset from Object Manager) keeps one listener.
func TestHARediscovery_ReloadsKeepOneListener(t *testing.T) {
	t.Run("same state", func(t *testing.T) {
		engine := newRediscoveryEngine(t)
		for i := 0; i < 3; i++ {
			if _, err := engine.Execute(`HAIntegration.setup(MQTT)`); err != nil {
				t.Fatal(err)
			}
		}
		mustLua(t, engine, `_configs("`+shownTopic+`")`, "4")
		// the connect event of the live connection is still no reconnect
		if _, err := engine.Execute(`_events("connect_result")`); err != nil {
			t.Fatal(err)
		}
		mustLua(t, engine, `#_timers`, "0")
		reconnect(t, engine)
		mustLua(t, engine, `_fire()`, "1")
		mustLua(t, engine, `_configs("`+shownTopic+`")`, "5")
		mustLua(t, engine, `#__link.logs`, "1")
	})
	t.Run("reinitialized state", func(t *testing.T) {
		engine := newRediscoveryEngine(t)
		for i := 0; i < 3; i++ {
			if err := engine.Reinitialize("VCLU"); err != nil {
				t.Fatal(err)
			}
			// the Go connection survives: setup runs with no connect event
			if _, err := engine.Execute(haRediscoverySetup + `HAIntegration.setup(MQTT)`); err != nil {
				t.Fatal(err)
			}
		}
		mustLua(t, engine, `_configs("`+shownTopic+`")`, "1")
		reconnect(t, engine)
		mustLua(t, engine, `_fire()`, "1")
		mustLua(t, engine, `_configs("`+shownTopic+`")`, "2")
		mustLua(t, engine, `#__link.logs`, "1")
	})
}

// Unreachable at start: setup published into nothing, so the first connect is a republish.
func TestHARediscovery_FirstConnectAfterOfflineSetup(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(haRediscoverySetup + `__link.up = false; HAIntegration.setup(MQTT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Execute(`__link.up = true; _events("connect_result")`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `#__link.logs`, "1")
}

// A refresh due while the link is down again waits for the next connect.
func TestHARediscovery_DueWhileDisconnected(t *testing.T) {
	engine := newRediscoveryEngine(t)
	reconnect(t, engine)
	if _, err := engine.Execute(`__link.up = false; _events("connection_lost")`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `#__link.logs`, "0")
	if _, err := engine.Execute(`__link.up = true; _events("connect_result")`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `#__link.logs`, "1")
}

func TestHARediscovery_HomeAssistantStatus(t *testing.T) {
	cases := []struct {
		name, payload string
		retained      bool
		refreshes     string
	}{
		{"online", "online", false, "1"},
		{"offline", "offline", false, "0"},
		{"retained online", "online", true, "0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			engine := newRediscoveryEngine(t)
			retain := "false"
			if c.retained {
				retain = "true"
			}
			if _, err := engine.Execute(`MQTT:_handleMessage("homeassistant/status", "` + c.payload + `", 0, ` + retain + `)`); err != nil {
				t.Fatal(err)
			}
			mustLua(t, engine, `_fire()`, c.refreshes)
			mustLua(t, engine, `#__link.logs`, c.refreshes)
			if c.refreshes == "1" {
				mustLua(t, engine, `tostring(__link.logs[1]:find("after Home Assistant came online", 1, true) ~= nil)`, "true")
				mustLua(t, engine, `_configs("homeassistant/switch/t_hidden/config")`, "0")
			}
		})
	}
}

// HA coming online while vclu reconnects gives one refresh.
func TestHARediscovery_StatusDuringReconnectOneRefresh(t *testing.T) {
	engine := newRediscoveryEngine(t)
	reconnect(t, engine)
	if _, err := engine.Execute(`MQTT:_handleMessage("homeassistant/status", "online", 0, false)`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `_configs("`+shownTopic+`")`, "2")
}

// The link opens while setup publishes: its first publishes were lost, so its connect
// event is a republish.
func TestHARediscovery_LinkOpensDuringSetup(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(haRediscoverySetup + `
		__link.up = false
		__link.upAt = #__link.pub + 2
		HAIntegration.setup(MQTT)
		_events("connect_result")
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `tostring(__link.up)`, "true")
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `#__link.logs`, "1")
}

// A republish sends the exposed objects only; clearing the others is the panel's refresh.
func TestHARediscovery_NoReconcileOnRepublish(t *testing.T) {
	engine := newRediscoveryEngine(t)
	before := mustExec(t, engine, `_count("clu212345678_din0001")`)
	if before == "0" {
		t.Fatal("setup did not reconcile the registry object")
	}
	reconnect(t, engine)
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `_count("clu212345678_din0001")`, before)
	mustLua(t, engine, `_configs("`+shownTopic+`")`, "2")
	// the panel's refresh still reconciles
	if _, err := engine.Execute(`HAStatePublisher.refresh()`); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `_count("clu212345678_din0001")`); got == before {
		t.Error("refresh() did not reconcile")
	}
}

// A flapping broker: a reconnect inside the interval after a republish waits for its end,
// joined with the others.
func TestHARediscovery_MinimumInterval(t *testing.T) {
	engine := newRediscoveryEngine(t)
	reconnect(t, engine)
	mustLua(t, engine, `_fire()`, "1")

	if _, err := engine.Execute(`__clock.now = 10000`); err != nil {
		t.Fatal(err)
	}
	reconnect(t, engine)
	reconnect(t, engine)
	if _, err := engine.Execute(`MQTT:_handleMessage("homeassistant/status", "online", 0, false)`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `#_timers`, "1")
	mustLua(t, engine, `tostring(_timers[1].ms >= 50000)`, "true")
	if _, err := engine.Execute(`__clock.now = 70000`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `#__link.logs`, "2")

	// past the interval: the usual 1-5 s
	if _, err := engine.Execute(`__clock.now = 200000`); err != nil {
		t.Fatal(err)
	}
	reconnect(t, engine)
	mustLua(t, engine, `tostring(_timers[1].ms >= 1000 and _timers[1].ms <= 5000)`, "true")
}

// A connect event long after setup is a reconnect, also when its connection_lost was lost.
func TestHARediscovery_LateConnectEventIsReconnect(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(haRediscoverySetup + `
		HAIntegration.setup(MQTT)
		__clock.now = 30000
		_events("connect_result")
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_fire()`, "1")
}

// A module's or plugin's callback on homeassistant/status and HA's both work, and their
// unsubscribe leaves HA's subscription on the broker.
func TestHARediscovery_StatusTopicShared(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(haRediscoverySetup + `
		_mine = { n = 0 }
		MQTT:subscribe("homeassistant/status", function() _mine.n = _mine.n + 1 end)
		HAIntegration.setup(MQTT)
		_events("connect_result")
		MQTT:_handleMessage("homeassistant/status", "online", 0, false)
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_mine.n`, "1")
	mustLua(t, engine, `_fire()`, "1")

	// subscribed after HA: both still
	if _, err := engine.Execute(`
		MQTT:subscribe("homeassistant/status", function() _mine.n = _mine.n + 10 end)
		__clock.now = 100000
		MQTT:_handleMessage("homeassistant/status", "online", 0, false)
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_mine.n`, "11")
	mustLua(t, engine, `_fire()`, "1")

	// their unsubscribe: the broker subscription stays, sent again on a reconnect
	if _, err := engine.Execute(`
		MQTT:unsubscribe("homeassistant/status")
		__link.subs = {}
		__clock.now = 200000
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `tostring(_has(__link.unsubs, "homeassistant/status"))`, "false")
	reconnect(t, engine)
	mustLua(t, engine, `tostring(_has(__link.subs, "homeassistant/status"))`, "true")
	mustLua(t, engine, `_fire()`, "1")
	if _, err := engine.Execute(`
		__clock.now = 300000
		MQTT:_handleMessage("homeassistant/status", "online", 0, false)
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `_mine.n`, "11")
	mustLua(t, engine, `#__link.logs`, "4")
}

// The embedded broker (pkg/server/lua/connect_broker.lua) sets HA up inside the first
// onConnect: no republish for it, one after a drop.
func TestHARediscovery_EmbeddedBrokerPath(t *testing.T) {
	src, err := os.ReadFile("pkg/server/lua/connect_broker.lua") // tests run from the repo root
	if err != nil {
		t.Fatal(err)
	}
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(haRediscoverySetup + string(src) + `
		__go_mqtt_connect = function() end
		connectBroker(1883, "", "")
		_events("connect_result")
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `_configs("`+shownTopic+`")`, "1")
	mustLua(t, engine, `#_timers`, "0")
	reconnect(t, engine)
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `_configs("`+shownTopic+`")`, "2")
}

// The broker comes up after vclu: the first connect fails, the HA integration starts while
// the client is still retrying, and the late connect republishes once and subscribes to
// homeassistant/status. A real client and broker, as at a start with an external broker.
func TestHARediscovery_BrokerUpAfterStart(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mm := engine.GetMQTTManager()
	if _, err := engine.Execute(`
		_timers = {}
		HAStatePublisher.timer = function(ms, fn) table.insert(_timers, { ms = ms, fn = fn }) end
		_logs = {}
		local lg = Logger:getShared()
		local info = lg.info
		lg.info = function(self, fmt, ...)
			if type(fmt) == "string" and fmt:find("republished discovery", 1, true) then
				table.insert(_logs, string.format(fmt, ...))
			end
			return info(self, fmt, ...)
		end
		function _fire()
			local t = _timers
			_timers = {}
			for i, x in ipairs(t) do x.fn() end
			return #t
		end
		expose(VirtualSwitch:new("late"), "switch", { name = "Late", path = "t:late" })
	`); err != nil {
		t.Fatal(err)
	}

	// the first connect is still retrying when the integration starts; Reconnect's own
	// 10 s wait does not matter, the test waits for the open connection
	go func() { _ = mm.Reconnect("MQTT", "127.0.0.1", port, "vclu_late", "", "") }()
	deadline := time.Now().Add(5 * time.Second)
	for mm.GetClientCredentials("MQTT") == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := engine.Execute(`HAIntegration.setup(MQTT)`); err != nil {
		t.Fatal(err)
	}
	// retrying is not connected, for Lua and for the panel's status alike
	if mm.IsConnected("MQTT") || mm.Stats().ConnectedClients != 0 {
		t.Errorf("connected while retrying: IsConnected %v, Stats %d", mm.IsConnected("MQTT"), mm.Stats().ConnectedClients)
	}

	b := broker.New(&broker.Config{Enabled: true, Port: port})
	if err := b.Start(); err != nil {
		t.Skipf("the free port was taken meanwhile: %v", err)
	}
	t.Cleanup(func() { _ = b.Stop() })
	for end := time.Now().Add(30 * time.Second); !mm.IsConnected("MQTT"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no connect within 30 s")
		}
	}
	if mm.Stats().ConnectedClients != 1 {
		t.Errorf("Stats after the connect: %d connected", mm.Stats().ConnectedClients)
	}

	// poll: the connect event, then one refresh
	waitLua := func(expr, want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			got = mustExec(t, engine, `MQTT.pollEvents(); MQTT.pollMessages(); return `+expr)
			if got == want {
				return
			}
		}
		t.Fatalf("%s = %q, want %q", expr, got, want)
	}
	waitLua(`#_timers`, "1")
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `table.concat(_logs, "|")`, "[HA] republished discovery for 1 objects after reconnect")
	for end := time.Now().Add(5 * time.Second); len(b.GetRetainedByFilter("homeassistant/switch/t_late/config")) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("discovery config not on the broker")
		}
	}

	// homeassistant/status is subscribed: HA's birth message gives one more refresh
	waitLua(`tostring(__go_mqtt_is_connected("MQTT"))`, "true")
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if err := b.Publish("homeassistant/status", []byte("online"), false); err != nil {
			t.Fatal(err)
		}
		if mustExec(t, engine, `MQTT.pollMessages(); return #_timers`) == "1" {
			break
		}
		if time.Now().After(end) {
			t.Fatal("homeassistant/status online not received")
		}
	}
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `_logs[2]`, "[HA] republished discovery for 1 objects after Home Assistant came online")
}

// A republish of many objects goes out REPUBLISH_BATCH at a time, REPUBLISH_BATCH_MS apart:
// a thousand configs at once kept HA from answering its broker, so it reconnected and asked
// again. A reconnect meanwhile joins it; every object is published once.
func TestHARediscovery_ManyObjectsInBatches(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(haRediscoverySetup + `
		for i = 1, 60 do
			expose({ _type = "DOUT", _lastState = 0, get = function(s) return s._lastState end,
				set = function(s, k, v) s._lastState = v end, onChange = function(s, cb) return function() end end },
				"switch", { name = "B" .. i, path = string.format("t:b%02d", i) })
		end
	`); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := engine.Execute(`HAIntegration.setup(MQTT); _events("connect_result")`); err != nil {
		t.Fatalf("HA setup: %v", err)
	}
	mustLua(t, engine, `_fire()`, "0")
	mustLua(t, engine, `return HAStatePublisher.REPUBLISH_BATCH .. "/" .. HAStatePublisher.REPUBLISH_BATCH_MS`, "25/100")
	const b60 = "homeassistant/switch/t_b60/config"
	before := mustExec(t, engine, `return tostring(_configs("`+b60+`"))`)

	reconnect(t, engine)
	// the delay, then the first batch: 62 objects (one hidden) in 25 + 25 + 12
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `return tostring(#_timers) .. "/" .. _timers[1].ms`, "1/100")
	mustLua(t, engine, `return tostring(_configs("`+b60+`"))`, before)
	// a reconnect while it runs joins it
	reconnect(t, engine)
	mustLua(t, engine, `return tostring(#_timers)`, "1")
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `_fire()`, "0")
	mustLua(t, engine, `return tostring(_configs("`+b60+`") - `+before+`) .. "|" .. #__link.logs .. "|" .. (__link.logs[1] or "")`,
		"1|1|[HA] republished discovery for 62 objects after reconnect")
}

// One object whose discovery fails (a plugin's getColor raising an error) is logged and left
// out: the rest go out, and the next reconnect republishes again.
func TestHARediscovery_FailingObjectDoesNotBlockTheNext(t *testing.T) {
	engine := newRediscoveryEngine(t)
	if _, err := engine.Execute(`
		_bad = false
		expose({ _type = "LEDRGB", _lastState = 1, get = function() return 1 end, set = function() end,
			getValue = function() return 1 end, setColor = function() end,
			getColor = function() if _bad then error("no colour") end return 1, 2, 3 end,
			onChange = function() return function() end end }, "light", { name = "Bad", path = "t:bad" })
		_fire() -- the light's own schema change
		_errors = {}
		local lg = Logger:getShared()
		lg.error = function(self, fmt, ...) table.insert(_errors, string.format(fmt, ...)) end
		_bad = true
	`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		before := mustExec(t, engine, `return tostring(_configs("`+shownTopic+`"))`)
		mustExec(t, engine, `__clock.now = __clock.now + 61000; __link.logs = {}; _errors = {}`)
		reconnect(t, engine)
		mustLua(t, engine, `_fire()`, "1")
		mustLua(t, engine, `return tostring(_configs("`+shownTopic+`") - `+before+`)`, "1")
		mustLua(t, engine, `return #__link.logs .. "|" .. #_errors .. "|" .. tostring((_errors[1] or ""):find("t:bad not republished", 1, true) ~= nil)`, "1|1|true")
	}
}

// With the engine's timers used up (-1) a republish under way sends the rest at once, and one that
// could not start does not stand in the way of the next.
func TestHARediscovery_NoTimersLeft(t *testing.T) {
	engine := newRediscoveryEngine(t)
	mustExec(t, engine, `HAStatePublisher.REPUBLISH_BATCH = 1; _real = HAStatePublisher.timer`)
	count := `return tostring(_configs("` + shownTopic + `"))`
	before := mustExec(t, engine, count)

	mustExec(t, engine, `HAStatePublisher.timer = function() return -1 end`)
	reconnect(t, engine)
	mustLua(t, engine, count, before)

	mustExec(t, engine, `HAStatePublisher.timer = _real`)
	reconnect(t, engine)
	mustLua(t, engine, `return tostring(#_timers)`, "1")
	mustExec(t, engine, `HAStatePublisher.timer = function() return -1 end`)
	mustLua(t, engine, `_fire()`, "1")
	mustLua(t, engine, `return tostring(_configs("`+shownTopic+`") - `+before+`) .. "/" .. tostring(HAStatePublisher._republish.pending)`, "1/false")
}
