package zwave

import (
	"testing"

	"github.com/Domktorymysli/vclu/pkg/zwave/cc"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

func interviewed(id float64) func(event) bool {
	return func(ev event) bool {
		n, _ := ev["node"].(map[string]any)
		return ev["type"] == "node" && n["id"] == id && n["interviewed"] == true
	}
}

// A sensor that falls asleep in the middle of its interview is not marked interviewed; the
// interview finishes at its next wake-up.
func TestSleepingNodeAsleepMidInterview(t *testing.T) {
	dir := t.TempDir()
	door := sim.NewDoorSensor()
	h := newHarness(t, dir, func(s *sim.Sim) { s.AddNode(3, door) })
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	waitFor(t, "sensor known asleep", func() bool { return h.logged("node 3 sleeps") })

	door.SleepAfter(2)
	h.sim.WakeUp(3)
	waitFor(t, "interview cut short", func() bool { return h.logged("interview of node 3") })
	if nodeState(t, dir, 3).Interviewed {
		t.Fatal("node marked interviewed though it fell asleep")
	}

	h.sim.WakeUp(3)
	ev := h.waitEvent("interviewed at the next wake-up", interviewed(3))
	if !hasFunction(ev, "battery") {
		t.Fatalf("sensor has no battery: %v", ev)
	}
}

// A node that never answers Version Get is still interviewed and usable; the versions are
// asked again on the next start.
func TestInterviewWithoutVersionRetried(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, func(s *sim.Sim) {
		s.AddNode(2, sim.NewSwitch())
		s.Mute(2, sim.CCVersion)
	})
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	if ev := h.waitEvent("interviewed", interviewed(2)); !hasFunction(ev, "switch") {
		t.Fatalf("switch missing: %v", ev)
	}
	h.call("command", `{"node":2,"fn":"switch","value":1}`, "")
	h.waitEvent("switch on", func(ev event) bool { return value(2, "switch")(ev) && ev["value"] == 1.0 })
	if v := nodeState(t, dir, 2).Classes[cc.BinarySwitch]; v != 0 {
		t.Fatalf("version %d without an answer", v)
	}
	h.m.Close()

	h2 := newHarness(t, dir, func(s *sim.Sim) { s.AddNode(2, sim.NewSwitch()) })
	h2.m.Open("dom", "serial", "/dev/sim", "eu")
	h2.waitEvent("interviewed again", interviewed(2))
	waitFor(t, "version learned", func() bool { return nodeState(t, dir, 2).Classes[cc.BinarySwitch] == 2 })
}
