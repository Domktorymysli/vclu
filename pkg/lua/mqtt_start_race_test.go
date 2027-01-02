package lua

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// At start a module subscribes before the built-in client exists, the server then connects it
// (Reconnect) and the HA setup asks isConnected() before the queued events are polled: the
// subscription is made on the broker, its messages arrive and nothing warns.
func TestMQTTModuleSubscribeBeforeBuiltInClient(t *testing.T) {
	b, port := startTestBroker(t)
	engine := NewLuaEngine()
	defer engine.Close()
	mm := engine.GetMQTTManager()

	mustExec(t, engine, `(function()
		_warns, _got = {}, ""
		local warn = Logger.warn
		Logger.warn = function(self, f, ...)
			_warns[#_warns + 1] = string.format(f, ...)
			return warn(self, f, ...)
		end
		MQTT:subscribe("e2e/sub/+", function(topic, payload) _got = topic .. "=" .. payload end)
		return ""
	end)()`)
	waitFor(t, "the subscribe result", func() bool { return len(mm.events) == 1 })

	if err := mm.Reconnect("MQTT", "127.0.0.1", port, "vclu_race", "", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the connect result", func() bool { return len(mm.events) == 2 })
	mustExec(t, engine, `MQTT:isConnected(); return ""`) // as HAIntegration.setup does

	waitMQTT(t, engine, "the subscription on the broker", func() bool {
		return slices.Contains(brokerSubs(b, "vclu_race"), "e2e/sub/+")
	})
	if err := b.Publish("e2e/sub/live", []byte("x"), false); err != nil {
		t.Fatal(err)
	}
	waitMQTT(t, engine, "the message", func() bool { return mustExec(t, engine, `return _got`) == "e2e/sub/live=x" })
	if w := mustExec(t, engine, `return table.concat(_warns, "\n")`); strings.Contains(w, "subscribe") {
		t.Errorf("warned at start:\n%s", w)
	}
}

// A connect result is not dropped while the event queue is full (many subscribe results at
// start): Lua subscribes again what it keeps only on it.
func TestMQTTConnectResultNotDroppedWhenQueueFull(t *testing.T) {
	_, port := startTestBroker(t)
	mm := NewMQTTManager()
	defer mm.Close()
	for i := 0; i < cap(mm.events); i++ {
		mm.events <- &mqttEvent{Type: "subscribe_result", InstanceID: "MQTT", Topic: fmt.Sprint(i)}
	}
	if err := mm.Reconnect("MQTT", "127.0.0.1", port, "vclu_full", "", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-mm.events:
			if ev.Type == "connect_result" {
				return
			}
		case <-deadline:
			t.Fatal("connect_result was dropped")
		}
	}
}
