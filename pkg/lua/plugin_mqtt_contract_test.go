package lua

import (
	"strings"
	"testing"
)

// countMqttCalls replaces the Go subscribe/unsubscribe calls of the shared client with counters.
func countMqttCalls(t *testing.T, engine *LuaEngine) {
	t.Helper()
	if _, err := engine.Execute(`
		__mq = { sub = 0, unsub = 0 }
		__go_mqtt_subscribe = function() __mq.sub = __mq.sub + 1; return true end
		__go_mqtt_unsubscribe = function() __mq.unsub = __mq.unsub + 1; return true end
	`); err != nil {
		t.Fatal(err)
	}
}

// Several callbacks of a plugin on one topic each get the message; the broker sees one
// subscription, released when the last callback unsubscribes.
func TestContract_PluginMqttSubscribeSeveralCallbacks(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2, mqtt = true}`)
	countMqttCalls(t, engine)
	if _, e := runPlugin(t, engine, "@t/a", `
		p = Plugin:new("a", {})
		got = { a = 0, b = 0, last = "" }
		offA = p:mqttSubscribe("dev/+/state", function(topic, payload) got.a = got.a + 1; got.last = topic .. "=" .. payload end)
		offB = p:mqttSubscribe("dev/+/state", function() got.b = got.b + 1 end)
	`); e != "nil" {
		t.Fatal(e)
	}
	env := `PluginSandbox.sandboxes["@t/a"].environment`
	mustLua(t, engine, `__mq.sub`, "1")
	if _, err := engine.Execute(`MQTT:_dispatchMessage("dev/x/state", "on")`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, env+`.got.a .. " " .. `+env+`.got.b .. " " .. `+env+`.got.last`, "1 1 dev/x/state=on")

	mustLua(t, engine, `tostring(`+env+`.offA())`, "true")
	mustLua(t, engine, `tostring(`+env+`.offA())`, "false")
	if _, err := engine.Execute(`MQTT:_dispatchMessage("dev/x/state", "off")`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, env+`.got.a .. " " .. `+env+`.got.b`, "1 2")
	mustLua(t, engine, `__mq.unsub .. " " .. tostring(MQTT._subscriptions["dev/+/state"] ~= nil)`, "0 true")

	mustLua(t, engine, `tostring(`+env+`.offB())`, "true")
	mustLua(t, engine, `__mq.unsub .. " " .. tostring(MQTT._subscriptions["dev/+/state"])`, "1 nil")
	mustLua(t, engine, `#PluginSandbox.sandboxes["@t/a"].mqttSubscriptions`, "0")

	// subscribed again after the release: a new subscription
	if _, e := runPlugin(t, engine, "@t/a", `p:mqttSubscribe("dev/+/state", function() got.a = got.a + 10 end)`); e != "nil" {
		t.Fatal(e)
	}
	if _, err := engine.Execute(`MQTT:_dispatchMessage("dev/y/state", "on")`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `__mq.sub .. " " .. `+env+`.got.a`, "2 11")
}

// The same function subscribed twice is called once; a failing callback does not stop the
// others; a callback may unsubscribe itself or another one while a message is delivered.
func TestContract_PluginMqttSubscribeDelivery(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2, mqtt = true}`)
	countMqttCalls(t, engine)
	if _, e := runPlugin(t, engine, "@t/a", `
		p = Plugin:new("a", {})
		got = { same = 0, after = 0, once = 0, victim = 0 }
		local function same() got.same = got.same + 1 end
		p:mqttSubscribe("t/1", same)
		p:mqttSubscribe("t/1", same)
		p:mqttSubscribe("t/1", function() error("boom") end)
		p:mqttSubscribe("t/1", function() got.after = got.after + 1 end)
		local refs = {}
		refs.once = p:mqttSubscribe("t/2", function() got.once = got.once + 1; refs.once(); refs.victim() end)
		refs.victim = p:mqttSubscribe("t/2", function() got.victim = got.victim + 1 end)
	`); e != "nil" {
		t.Fatal(e)
	}
	if _, err := engine.Execute(`
		MQTT:_dispatchMessage("t/1", "x")
		MQTT:_dispatchMessage("t/2", "x")
		MQTT:_dispatchMessage("t/2", "x")
	`); err != nil {
		t.Fatal(err)
	}
	g := `PluginSandbox.sandboxes["@t/a"].environment.got`
	mustLua(t, engine, g+`.same .. " " .. `+g+`.after .. " " .. `+g+`.once .. " " .. `+g+`.victim`, "1 1 1 0")
	mustLua(t, engine, `__mq.sub .. " " .. __mq.unsub .. " " .. tostring(MQTT._subscriptions["t/2"])`, "2 1 nil")
}

// After the plugin stops, its unsubscribe functions do nothing: a module's subscription to
// the same topic since stays.
func TestContract_PluginMqttUnsubscribeAfterCleanup(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2, mqtt = true}`)
	if _, e := runPlugin(t, engine, "@t/a", `p = Plugin:new("a", {}); off = p:mqttSubscribe("t/x", function() end)`); e != "nil" {
		t.Fatal(e)
	}
	if _, err := engine.Execute(`
		__off = PluginSandbox.sandboxes["@t/a"].environment.off
		PluginSandbox:cleanup("@t/a")
		__mod = { n = 0 }
		MQTT:subscribe("t/x", function() __mod.n = __mod.n + 1 end)
		__r = __off()
		MQTT:_dispatchMessage("t/x", "1")
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `tostring(__r) .. " " .. __mod.n`, "false 1")
}

// API 1's MQTT:subscribe keeps its meaning: a second callback on a topic replaces the first.
func TestContract_PluginMqttAPI1SubscribeReplaces(t *testing.T) {
	engine := sandboxEngine(t, "@t/old", `{api = 1, mqtt = true}`)
	if _, e := runPlugin(t, engine, "@t/old", `
		got = { first = 0, second = 0 }
		MQTT:subscribe("old/t", function() got.first = got.first + 1 end)
		MQTT:subscribe("old/t", function() got.second = got.second + 1 end)
	`); e != "nil" {
		t.Fatal(e)
	}
	if _, err := engine.Execute(`MQTT:_dispatchMessage("old/t", "1")`); err != nil {
		t.Fatal(err)
	}
	g := `PluginSandbox.sandboxes["@t/old"].environment.got`
	mustLua(t, engine, g+`.first .. " " .. `+g+`.second`, "0 1")
	if _, e := runPlugin(t, engine, "@t/old", `MQTT:unsubscribe("old/t")`); e != "nil" {
		t.Fatal(e)
	}
	mustLua(t, engine, `tostring(MQTT._subscriptions["old/t"])`, "nil")
}

// plugin:mqttConnected() gives the shared client's state; onMqttConnection is called once per
// change, not at registration, and no more after the plugin stops.
func TestContract_PluginMqttConnection(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2, mqtt = true}`)
	if _, err := engine.Execute(`__link = { up = false }; __go_mqtt_is_connected = function() return __link.up end`); err != nil {
		t.Fatal(err)
	}
	r, e := runPlugin(t, engine, "@t/a", `
		p = Plugin:new("a", {})
		changes = {}
		local same = p:onMqttConnection(function(up) table.insert(changes, tostring(up)) end) == p
		return tostring(p:mqttConnected()) .. " " .. tostring(same)
	`)
	if e != "nil" || r != "false true" {
		t.Fatalf("r=%s e=%s", r, e)
	}
	if _, err := engine.Execute(`
		__link.up = true
		MQTT:_emit("resubscribed")
		MQTT:_emit("resubscribed")
		__link.up = false
		MQTT:_emit("disconnect")
		__link.up = true
		MQTT:_emit("resubscribed")
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `table.concat(PluginSandbox.sandboxes["@t/a"].environment.changes, ",")`, "true,false,true")
	r, _ = runPlugin(t, engine, "@t/a", `return tostring(p:mqttConnected())`)
	if r != "true" {
		t.Errorf("mqttConnected after connect: %s", r)
	}

	// a failing callback is logged, the next change still arrives; a later call replaces it
	if _, e := runPlugin(t, engine, "@t/a", `
		p:onMqttConnection(function(up) table.insert(changes, "new " .. tostring(up)); error("boom") end)
	`); e != "nil" {
		t.Fatal(e)
	}
	if _, err := engine.Execute(`
		MQTT:_emit("disconnect")
		MQTT:_emit("resubscribed")
		__before = #MQTT._eventHandlers.resubscribed
		__changes = PluginSandbox.sandboxes["@t/a"].environment.changes
		PluginSandbox:cleanup("@t/a")
		MQTT:_emit("disconnect")
		MQTT:_emit("resubscribed")
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `table.concat(__changes, ",")`, "true,false,true,new false,new true")
	mustLua(t, engine, `__before - #MQTT._eventHandlers.resubscribed`, "1")
}

// Without the mqtt permission the connection calls are refused like the other MQTT calls.
func TestContract_PluginMqttConnectionNeedsPermission(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2}`)
	if _, e := runPlugin(t, engine, "@t/a", `p = Plugin:new("a", {})`); e != "nil" {
		t.Fatal(e)
	}
	for what, code := range map[string]string{
		"mqttConnected":    `return p:mqttConnected()`,
		"onMqttConnection": `p:onMqttConnection(function() end)`,
	} {
		r, e := runPlugin(t, engine, "@t/a", code)
		wantRefused(t, what, r, e)
		if !strings.Contains(e, "permissions") {
			t.Errorf("%s: error should name the permission: %s", what, e)
		}
	}
}

// true reaches the plugin after the client has sent its subscriptions again on a reconnect.
func TestContract_PluginMqttConnectionAfterResubscribe(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2, mqtt = true}`)
	if _, err := engine.Execute(`
		__link = { up = false, sent = 0, events = {} }
		__go_mqtt_is_connected = function() return __link.up end
		__go_mqtt_subscribe = function() __link.sent = __link.sent + 1; return true end
	`); err != nil {
		t.Fatal(err)
	}
	if _, e := runPlugin(t, engine, "@t/a", `
		p = Plugin:new("a", {})
		seen = {}
		p:mqttSubscribe("dev/#", function() end)
		p:onMqttConnection(function(up) table.insert(seen, tostring(up) .. "@" .. tostring(__sent())) end)
	`); e != "nil" {
		t.Fatal(e)
	}
	if _, err := engine.Execute(`
		PluginSandbox.sandboxes["@t/a"].environment.__sent = function() return __link.sent end
		__link.sent = 0
		__link.up = true
		__link.events = { "connect_result" }
		__go_mqtt_poll_event = function()
			if #__link.events == 0 then return nil end
			return table.remove(__link.events, 1), "MQTT", "", ""
		end
		MQTT.pollEvents()
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `table.concat(PluginSandbox.sandboxes["@t/a"].environment.seen, ",")`, "true@1")
}

// Every callback's topic is checked against the grant: a filter inside an allowed one works,
// a topic outside it is refused also for a second callback.
func TestContract_PluginMqttSubscribeGrantPerCallback(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2, mqtt = true, limits = {mqttSubscribe = {"a/#"}, mqttPublish = {}}}`)
	r, e := runPlugin(t, engine, "@t/a", `
		p = Plugin:new("a", {})
		got = { n = 0 }
		p:mqttSubscribe("a/+", function() got.n = got.n + 1 end)
		p:mqttSubscribe("a/+", function() got.n = got.n + 10 end)
		local first = pcall(p.mqttSubscribe, p, "b/x", function() end)
		local second, err = pcall(p.mqttSubscribe, p, "b/x", function() end)
		return tostring(first) .. " " .. tostring(second) .. " " .. tostring(err)
	`)
	if e != "nil" || !strings.HasPrefix(r, "false false ") || !strings.Contains(r, "not among the topics allowed") {
		t.Fatalf("r=%s e=%s", r, e)
	}
	if _, err := engine.Execute(`MQTT:_dispatchMessage("a/1", "x")`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `PluginSandbox.sandboxes["@t/a"].environment.got.n`, "11")
}

// Another plugin's topic stays refused, as before several callbacks per topic.
func TestContract_PluginMqttTopicOfAnotherPlugin(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2, mqtt = true}`)
	if _, err := engine.Execute(`PluginSandbox:create("@t/b", {api = 2, mqtt = true})`); err != nil {
		t.Fatal(err)
	}
	if _, e := runPlugin(t, engine, "@t/a", `p = Plugin:new("a", {}); p:mqttSubscribe("shared/t", function() end)`); e != "nil" {
		t.Fatal(e)
	}
	_, e := runPlugin(t, engine, "@t/b", `p = Plugin:new("b", {}); p:mqttSubscribe("shared/t", function() end)`)
	if !strings.Contains(e, "subscribed already") {
		t.Errorf("another plugin's topic: %s", e)
	}
}

// A subscription callback gets the message's qos and retain flag, so a plugin that takes
// commands can leave a retained one alone.
func TestContract_PluginMqttSubscribeRetainFlag(t *testing.T) {
	engine := sandboxEngine(t, "@t/a", `{api = 2, mqtt = true}`)
	countMqttCalls(t, engine)
	if _, e := runPlugin(t, engine, "@t/a", `
		p = Plugin:new("a", {})
		got = {}
		p:mqttSubscribe("t/r", function(topic, payload, qos, retain)
			table.insert(got, payload .. ":" .. tostring(qos) .. ":" .. tostring(retain))
		end)
	`); e != "nil" {
		t.Fatal(e)
	}
	if _, err := engine.Execute(`
		MQTT:_dispatchMessage("t/r", "kept", 1, true)
		MQTT:_dispatchMessage("t/r", "live", 0, false)
	`); err != nil {
		t.Fatal(err)
	}
	mustLua(t, engine, `table.concat(PluginSandbox.sandboxes["@t/a"].environment.got, ",")`, "kept:1:true,live:0:false")
}
