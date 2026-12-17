package lua

import "testing"

// A Grenton DIN is a contact sensor in HomeKit and Matter only: Home Assistant gets the same
// entity, topics and payloads as before (no device_class), byte for byte.
func TestDinHADiscoveryUnchanged(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	got := mustExec(t, engine, `return (function()
		_pub = {}
		HAStatePublisher.setup({
			publish = function(self, topic, payload) table.insert(_pub, { topic = topic, payload = payload }); return true end,
			subscribe = function() end, unsubscribe = function() end,
		})
		CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80105, system:getEventBus())
		gate = RemoteSensor:new(CLU212345678, "DIN0002", "x180001305_DIN2_BRAMA_ZAMKNIETA")
		registerObject("CLU212345678.DIN0002", gate)
		exposeRegistry()
		gate:updateState(1)
		local out = {}
		for _, p in ipairs(_pub) do table.insert(out, p.topic .. " " .. tostring(p.payload)) end
		return table.concat(out, "\n")
	end)()`)
	want := `vclu/status online
vclu/clu/CLU212345678/availability online
homeassistant/binary_sensor/vclu_clu212345678_din0002/config {"name":"x180001305_DIN2_BRAMA_ZAMKNIETA","unique_id":"vclu_clu212345678_din0002","object_id":"vclu_clu212345678_din0002","state_topic":"vclu/exposed/vclu/binary_sensor/clu212345678_din0002/state","device":{"identifiers":["vclu"],"name":"Virtual CLU","model":"Virtual CLU","manufacturer":"Grenton"},"availability":[{"topic":"vclu/status"},{"topic":"vclu/clu/CLU212345678/availability"}],"availability_mode":"all"}
vclu/exposed/vclu/binary_sensor/clu212345678_din0002/state ON`
	if got != want {
		t.Errorf("HA publications changed:\n%s\nwant:\n%s", got, want)
	}
}
