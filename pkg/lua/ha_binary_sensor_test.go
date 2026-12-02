package lua

import (
	"strings"
	"testing"
)

// expose(obj, "binary_sensor") is a Home Assistant binary_sensor with ON/OFF; the sensor
// config and state an earlier version announced for it are removed.
func TestHAExposeBinarySensor(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	got := mustExec(t, engine, `(function()
		_pub = {}
		HAStatePublisher.setup({
			publish = function(self, topic, payload) table.insert(_pub, { topic = topic, payload = payload }); return true end,
			subscribe = function() end, unsubscribe = function() end,
		})
		local function last(topic)
			local v
			for i, p in ipairs(_pub) do if p.topic == topic then v = p.payload end end
			return tostring(v)
		end
		local s = VirtualSensor:new("okno")
		expose(s, "binary_sensor", { name = "Okno", path = "t:okno" })
		s:updateState(1)
		return last("homeassistant/binary_sensor/t_okno/config") .. "|"
			.. last("homeassistant/sensor/t_okno/config") .. "|"
			.. last("vclu/exposed/t/binary_sensor/okno/state") .. "|"
			.. last("vclu/exposed/t/sensor/okno/state")
	end)()`)
	parts := strings.SplitN(got, "|", 4)
	if len(parts) != 4 {
		t.Fatalf("unexpected %q", got)
	}
	if !strings.Contains(parts[0], `"state_topic":"vclu/exposed/t/binary_sensor/okno/state"`) {
		t.Errorf("binary_sensor discovery = %s", parts[0])
	}
	if strings.Contains(parts[0], "command_topic") {
		t.Errorf("a binary sensor takes no commands: %s", parts[0])
	}
	if parts[1] != "" {
		t.Errorf("stale sensor discovery = %q, want cleared", parts[1])
	}
	if parts[2] != "ON" {
		t.Errorf("state = %q, want ON", parts[2])
	}
	if parts[3] != "" {
		t.Errorf("stale sensor state = %q, want cleared", parts[3])
	}
}
