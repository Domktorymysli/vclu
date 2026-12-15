package lua

import (
	"net"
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
	__link = { up = true, events = {}, pub = {}, logs = {} }
	__go_mqtt_is_connected = function() return __link.up end
	__go_mqtt_subscribe = function() return true end
	__go_mqtt_publish = function(id, topic, payload)
		table.insert(__link.pub, { topic = topic, payload = payload })
	end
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

	// the first connect is still retrying when the integration starts
	connected := make(chan error, 1)
	go func() { connected <- mm.Reconnect("MQTT", "127.0.0.1", port, "vclu_late", "", "") }()
	deadline := time.Now().Add(5 * time.Second)
	for mm.GetClientCredentials("MQTT") == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := engine.Execute(`HAIntegration.setup(MQTT)`); err != nil {
		t.Fatal(err)
	}

	b := broker.New(&broker.Config{Enabled: true, Port: port})
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Stop() })
	select {
	case err := <-connected:
		if err != nil {
			t.Fatalf("late connect: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no connect within 30 s")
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
