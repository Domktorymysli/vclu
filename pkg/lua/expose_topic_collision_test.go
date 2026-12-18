package lua

import (
	"testing"
	"time"
)

// Two user paths alike after the MQTT/HA normalization warn; once both are unexposed a third
// one alike exposes without a warning.
func TestExposeTopicCollisionFollowsUnexpose(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	got := mustExec(t, engine, `(function()
		local warns = {}
		local log = Logger:getShared()
		local warn = log.warn
		log.warn = function(self, fmt, ...) warns[#warns + 1] = string.format(fmt, ...) end
		local function sw() return VirtualSwitch:new("v" .. tostring(#warns) .. tostring(math.random())) end
		local a = expose(sw(), "switch", { path = "salon.lampa" })
		expose(sw(), "switch", { path = "Salon.Lampa" })
		local n1 = #warns
		a:unexpose()
		ExposedObjects:get("Salon.Lampa"):unexpose()
		expose(sw(), "switch", { path = "salon_lampa" })
		local n2 = #warns
		log.warn = warn
		return n1 .. "|" .. n2
	end)()`)
	if want := "1|1"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// expose() checks a new path against the exposed ones by key, not by walking all of them:
// exposing a house's objects stays linear (it was quadratic, 0.6 s for 470 objects).
func TestExposeManyObjectsIsLinear(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	timeIt := func(n int) time.Duration {
		start := time.Now()
		mustExec(t, engine, `(function(n, tag)
			for i = 1, n do expose(VirtualSwitch:new(tag .. i), "switch", { path = tag .. ".o" .. i }) end
		end)(`+itoa(n)+`, "t`+itoa(n)+`")`)
		return time.Since(start)
	}
	small, big := timeIt(250), timeIt(2000)
	t.Logf("250 objects %v, 2000 objects %v", small, big)
	if big > 40*small {
		t.Errorf("8x the objects took %v vs %v: quadratic", big, small)
	}
}
