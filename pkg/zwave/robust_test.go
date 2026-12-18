package zwave

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/zwave/cc"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

// switchHarness has a plain switch as node 2, interviewed, its first value read.
func switchHarness(t *testing.T, tune ...func(*Options)) *harness {
	h := newHarness(t, t.TempDir(), func(s *sim.Sim) { s.AddNode(2, sim.NewSwitch()) }, tune...)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("first value", value(2, "switch"))
	return h
}

// switchValuesUntilOff collects node 2's switch values up to the first "off".
func switchValuesUntilOff(h *harness) []any {
	h.t.Helper()
	var out []any
	for {
		v := h.waitEvent("switch value", value(2, "switch"))["value"]
		if v == 0.0 {
			return out
		}
		out = append(out, v)
	}
}

// sync waits until the worker ran everything queued before it.
func (h *harness) sync(req string) {
	h.t.Helper()
	h.call("send", `{"node":2,"cc":145,"cmd":0}`, req) // no answer, no value
	h.waitEvent(req, func(ev event) bool { return ev["type"] == "result" && ev["req"] == req })
}

func supervised(t *testing.T, session byte, cmd ...byte) []byte {
	t.Helper()
	b, err := cc.SupervisionGet(session, false, cmd)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func supervisionReports(s *sim.Sim, id uint16, from int) [][]byte {
	var out [][]byte
	for _, c := range sentTo(s, id, from) {
		if len(c) >= 2 && c[0] == cc.Supervision && c[1] == cc.SupervisionCmdReport {
			out = append(out, c)
		}
	}
	return out
}

// A Supervision Get received by broadcast or multicast is not answered (a report per
// receiver would flood the mesh); its command is applied once.
func TestSupervisionGetByMulticastNotAnswered(t *testing.T) {
	for _, rx := range []byte{sa.RxBroadcast, sa.RxMulticast} {
		t.Run(fmt.Sprintf("rx%02x", rx), func(t *testing.T) {
			h := switchHarness(t)
			mark := len(h.sim.Received())
			h.sim.InjectRx(2, rx, supervised(t, 3, sim.CCSwitchBinary, 0x03, 0xFF))
			h.sim.Inject(2, []byte{sim.CCSwitchBinary, 0x03, 0x00})
			if got := switchValuesUntilOff(h); len(got) != 1 {
				t.Fatalf("values before the marker: %v", got)
			}
			h.sync("sync")
			if r := supervisionReports(h.sim, 2, mark); len(r) != 0 {
				t.Fatalf("Supervision Report sent to a multicast Get: % x", r)
			}
		})
	}
}

// A Supervision Get repeated with the same session id (the node missed our report) is
// handled once and answered again with the same report.
func TestSupervisionGetDuplicateHandledOnce(t *testing.T) {
	h := switchHarness(t)
	mark := len(h.sim.Received())
	get := supervised(t, 9, sim.CCSwitchBinary, 0x03, 0xFF)
	h.sim.Inject(2, get)
	h.sim.Inject(2, get)
	h.sim.Inject(2, []byte{sim.CCSwitchBinary, 0x03, 0x00})
	if got := switchValuesUntilOff(h); len(got) != 1 {
		t.Fatalf("values before the marker: %v", got)
	}
	h.sync("sync")
	r := supervisionReports(h.sim, 2, mark)
	if len(r) != 2 || !bytes.Equal(r[0], r[1]) || r[0][2]&0x3F != 9 || r[0][3] != cc.SupervisionSuccess {
		t.Fatalf("Supervision Reports: % x", r)
	}
	// a new session is a new command
	h.sim.Inject(2, supervised(t, 10, sim.CCSwitchBinary, 0x03, 0xFF))
	h.sim.Inject(2, []byte{sim.CCSwitchBinary, 0x03, 0x00})
	if got := switchValuesUntilOff(h); len(got) != 1 {
		t.Fatalf("values of the next session: %v", got)
	}
}

// A stick that restarts mid-session (SerialAPIStarted) loses the transmission in progress,
// the inclusion mode and 16-bit node ids: the call fails at once, inclusion is reported
// stopped and can start again, and commands work after the controller is set up again.
func TestControllerRestartMidSession(t *testing.T) {
	plug := sim.NewSwitch()
	h := newHarness(t, t.TempDir(), func(s *sim.Sim) { s.AddNode(300, plug) })
	h.m.Open("dom", "serial", "/dev/sim", "eu_lr")
	h.waitEvent("first value", value(300, "switch"))

	h.call("include", `{}`, "inc")
	h.waitEvent("including", func(ev event) bool { return ev["type"] == "inclusion" && ev["state"] == "including" })
	mark := len(h.sim.Received())
	h.sim.HoldCallbacks(true)
	h.call("command", `{"node":300,"fn":"switch","value":1}`, "held")
	waitFor(t, "command in flight", func() bool { return len(sentTo(h.sim, 300, mark)) > 0 })
	h.sim.Restart()
	// the reader and the worker report these in either order
	var held, stopped bool
	for !held || !stopped {
		ev := h.waitEvent("held result, inclusion stopped", func(ev event) bool {
			return ev["type"] == "result" && ev["req"] == "held" || ev["type"] == "inclusion" && ev["state"] == "stopped"
		})
		if ev["type"] == "result" {
			held = true
			if ev["ok"] != false {
				t.Fatalf("command during the restart: %v", ev)
			}
		} else {
			stopped = true
		}
	}
	h.sim.HoldCallbacks(false)
	waitFor(t, "16-bit node ids again", func() bool { return h.sim.NodeIDType() == sa.NodeID16 })

	h.call("command", `{"node":300,"fn":"switch","value":1}`, "")
	h.waitEvent("switch on", func(ev event) bool { return value(300, "switch")(ev) && ev["value"] == 1.0 })
	h.call("include", `{}`, "inc2")
	if ev := h.waitEvent("include again", func(ev event) bool { return ev["type"] == "result" && ev["req"] == "inc2" }); ev["ok"] != true {
		t.Fatalf("include after the restart: %v", ev)
	}
}

// sendRaw sends cc 0x70 cmd 0x04 with n payload bytes and returns the result event.
func sendRaw(h *harness, id, ep, n int, req string) event {
	h.t.Helper()
	payload := strings.TrimSuffix(strings.Repeat("1,", n), ",")
	h.call("send", fmt.Sprintf(`{"node":%d,"ep":%d,"cc":112,"cmd":4,"payload":[%s]}`, id, ep, payload), req)
	return h.waitEvent(req, func(ev event) bool { return ev["type"] == "result" && ev["req"] == req })
}

// The stick's maximum payload is read at start; a command that would not fit once
// encapsulated (Multi Channel, S2) is refused before it reaches the stick.
func TestOversizeCommandRefused(t *testing.T) {
	t.Run("plain", func(t *testing.T) {
		h := switchHarness(t)
		mark := len(h.sim.Received())
		if ev := sendRaw(h, 2, 0, sim.DefaultMaxPayload-2, "fits"); ev["ok"] != true {
			t.Fatalf("command of the maximum size: %v", ev)
		}
		ev := sendRaw(h, 2, 1, sim.DefaultMaxPayload-2, "long")
		if ev["ok"] != false || !strings.Contains(ev["err"].(string), "too long") {
			t.Fatalf("oversize command: %v", ev)
		}
		if n := len(sentTo(h.sim, 2, mark)); n != 1 {
			t.Fatalf("%d frames reached the stick, want only the one that fits", n)
		}
	})
	t.Run("s2", func(t *testing.T) {
		h, _, fid := secureHarness(t)
		mark := len(h.sim.Received())
		// fits plain, not with S2 and Multi Channel around it
		ev := sendRaw(h, int(fid), 1, sim.DefaultMaxPayload-10, "long")
		if ev["ok"] != false || !strings.Contains(ev["err"].(string), "too long") {
			t.Fatalf("oversize command: %v", ev)
		}
		if n := len(sentTo(h.sim, uint16(fid), mark)); n != 0 {
			t.Fatalf("%d frames reached the stick", n)
		}
		secureSwitch(h, fid, false) // S2 still in step
	})
	t.Run("long range", func(t *testing.T) {
		h := newHarness(t, t.TempDir(), func(s *sim.Sim) { s.AddNode(300, sim.NewSwitch()) })
		h.m.Open("dom", "serial", "/dev/sim", "eu_lr")
		h.waitEvent("first value", value(300, "switch"))
		if ev := sendRaw(h, 300, 0, sim.DefaultMaxPayload+10, "lr"); ev["ok"] != true {
			t.Fatalf("Long Range command over the mesh maximum: %v", ev)
		}
		if ev := sendRaw(h, 300, 0, sim.DefaultMaxLRPayload, "lr long"); ev["ok"] != false || !strings.Contains(ev["err"].(string), "too long") {
			t.Fatalf("oversize Long Range command: %v", ev)
		}
	})
}
