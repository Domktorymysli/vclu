package lua

import (
	"strings"
	"testing"
)

// A CLU's PresenceSensor: the value is feature 2 (0 is its timeout, 60 by default), the features
// only v2 has are never asked for (that can reset a CLU), and nothing is written.
func TestRemotePresenceSensor(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, `
		SENT = {}
		local clu = {}
		function clu:execute(_s, script) SENT[#SENT + 1] = script return 1 end
		function clu:executeNoReply(_s, script) SENT[#SENT + 1] = script end
		PRE = RemotePresenceSensor:new(clu, "PRE0001", "ruch")
		registerObject("CLU212345678.PRE0001", PRE)`)
	for _, tc := range []struct{ code, want string }{
		{`table.concat(PRE:subscribeFeatures(), ",")`, "2"},
		{`tostring(PRE:fromFeature(0, 60))`, "nil"},
		{`tostring(PRE:fromFeature(2, "1"))`, "1"},
		{`tostring(PRE:getValue()) .. tostring(PRE:isActive())`, "nilfalse"},
	} {
		if got := mustExec(t, engine, `return `+tc.code); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.code, got, tc.want)
		}
	}
	mustExec(t, engine, `CHANGES = 0; PRE:onChange(function() CHANGES = CHANGES + 1 end); PRE:updateState(0); PRE:updateState(1)`)
	if got := mustExec(t, engine, `return PRE:getValue() .. tostring(PRE:isActive()) .. CHANGES`); got != "1true1" {
		t.Errorf("after a report: %q", got)
	}

	for _, call := range []string{`PRE:set(0, 0)`, `PRE:set(1, 0)`, `PRE:execute(0)`, `PRE:execute(2)`, `PRE:get(4)`, `PRE:get(6)`,
		`PRE:get(-1)`, `PRE:get(2.5)`, `PRE:call("set", 5, 1)`} {
		if got := mustExec(t, engine, `local ok = pcall(function() `+call+` end) return tostring(ok) .. #SENT`); got != "false0" {
			t.Errorf("%s: %q, want refused and nothing sent", call, got)
		}
	}
	if got := mustExec(t, engine, `PRE:get(2) PRE:get(3) return table.concat(SENT, ";")`); got != "PRE0001:get(2);PRE0001:get(3)" {
		t.Errorf("read sent %q", got)
	}

	got := mustExec(t, engine, `exposeRegistry()
		local h = ExposedObjects:get("CLU212345678.PRE0001")
		return h.type .. " " .. tostring(h:getValue()) .. " " .. tostring(h:setValue(0)) .. " " .. PRE:getValue() .. " " .. #SENT`)
	if !strings.HasPrefix(got, "occupancy 1 false 1 2") {
		t.Errorf("exposed: %q", got)
	}
}

// In Home Assistant a presence sensor is a binary_sensor with device_class occupancy and no
// command topic; a command sent to it anyway reaches no CLU.
func TestRemotePresenceSensorHA(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	got := mustExec(t, engine, `(function()
		SENT = {}
		local clu = {}
		function clu:execute(_s, script) SENT[#SENT + 1] = script return 1 end
		function clu:executeNoReply(_s, script) SENT[#SENT + 1] = script end
		PRE = RemotePresenceSensor:new(clu, "PRE0001", "ruch_salon")
		registerObject("CLU221099001.PRE0001", PRE)
		_pub = {}
		HAStatePublisher.setup({
			publish = function(self, topic, payload) table.insert(_pub, { topic = topic, payload = payload }); return true end,
			subscribe = function() end, unsubscribe = function() end,
		})
		exposeRegistry()
		local config
		for _, p in ipairs(_pub) do
			if p.topic:find("pre0001", 1, true) and p.topic:find("/config", 1, true) then config = p end
		end
		PRE:updateState(1)
		local state, stateTopic
		for _, p in ipairs(_pub) do
			if p.topic:find("/state$") and p.topic:find("pre0001", 1, true) then state, stateTopic = p.payload, p.topic end
		end
		HACommands.handleExposedMessage((stateTopic:gsub("/state$", "/set")), "OFF")
		ExposedObjects:get("CLU221099001.PRE0001"):setValue(0)
		return config.topic .. "|" .. config.payload .. "|" .. tostring(state) .. "|" .. #SENT .. "|" .. tostring(PRE:getValue())
	end)()`)
	parts := strings.SplitN(got, "|", 5)
	if len(parts) != 5 {
		t.Fatalf("unexpected %q", got)
	}
	if !strings.Contains(parts[0], "/binary_sensor/") || !strings.Contains(parts[1], `"device_class":"occupancy"`) || strings.Contains(parts[1], "command_topic") {
		t.Errorf("discovery %s %s", parts[0], parts[1])
	}
	if parts[2] != "ON" || parts[3] != "0" || parts[4] != "1" {
		t.Errorf("state %s, sent %s, value %s", parts[2], parts[3], parts[4])
	}
}
