package zwave

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

type harness struct {
	t   *testing.T
	m   *Manager
	sim *sim.Sim
	dir string

	mu     sync.Mutex
	logs   []string
	events [][]byte
}

// newHarness starts a manager whose controller is a simulator; the dir keeps state across harnesses.
// It records every log line and every event it drains.
func newHarness(t *testing.T, dir string, setup func(*sim.Sim), tune ...func(*Options)) *harness {
	t.Helper()
	h := &harness{t: t, dir: dir}
	host, stick := net.Pipe()
	h.sim = sim.New(stick, sim.Config{HomeID: 0xC0FFEE01, Region: sa.RegionEU})
	if setup != nil {
		setup(h.sim)
	}
	dialed := false
	opts := Options{
		Dial: func(ctx context.Context, kind, addr string) (io.ReadWriteCloser, error) {
			if dialed {
				return nil, fmt.Errorf("simulator already used")
			}
			dialed = true
			return host, nil
		},
		ReportTimeout: 300 * time.Millisecond,
		Logf: func(format string, args ...any) {
			line := fmt.Sprintf(format, args...)
			h.mu.Lock()
			h.logs = append(h.logs, line)
			h.mu.Unlock()
			t.Log(line)
		},
	}
	for _, f := range tune {
		f(&opts)
	}
	h.m = NewManager(dir, opts)
	t.Cleanup(func() {
		h.m.Close()
		h.sim.Close()
	})
	return h
}

type event map[string]any

// waitEvent drains events until one matches; it fails the test after 10 s.
func (h *harness) waitEvent(desc string, match func(event) bool) event {
	h.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		b := h.m.PollEvent()
		if b == nil {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		h.mu.Lock()
		h.events = append(h.events, b)
		h.mu.Unlock()
		var ev event
		if err := json.Unmarshal(b, &ev); err != nil {
			h.t.Fatalf("bad event %s: %v", b, err)
		}
		if match(ev) {
			return ev
		}
	}
	h.t.Fatalf("no %s event", desc)
	return nil
}

func typ(t string) func(event) bool { return func(ev event) bool { return ev["type"] == t } }

func value(node float64, fn string) func(event) bool {
	return func(ev event) bool { return ev["type"] == "value" && ev["node"] == node && ev["fn"] == fn }
}

func (h *harness) call(op, args, req string) {
	h.t.Helper()
	if err := h.m.Call("dom", op, []byte(args), req); err != nil {
		h.t.Fatalf("%s: %v", op, err)
	}
}

func hasFunction(ev event, fn string) bool {
	node, _ := ev["node"].(map[string]any)
	fns, _ := node["functions"].([]any)
	for _, f := range fns {
		if f.(map[string]any)["fn"] == fn {
			return true
		}
	}
	return false
}

func TestControllerStartSetsRegionAnd16BitIDs(t *testing.T) {
	h := newHarness(t, t.TempDir(), nil)
	if err := h.m.Open("dom", "serial", "/dev/sim", "eu_lr"); err != nil {
		t.Fatal(err)
	}
	ev := h.waitEvent("connected", typ("connected"))
	if ev["homeId"] != "c0ffee01" {
		t.Fatalf("connected = %v", ev)
	}
	if h.sim.Region() != sa.RegionEULR || h.sim.NodeIDType() != sa.NodeID16 {
		t.Fatalf("region %#x, node id type %d", h.sim.Region(), h.sim.NodeIDType())
	}
	if err := h.m.Open("dom", "serial", "/dev/sim", "mars"); err == nil {
		t.Fatal("unknown region accepted")
	}
}

func TestIncludeCommandAndExclude(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))

	plug := sim.NewPlug()
	plug.SetPower(42)
	h.sim.QueueInclusion(plug)
	h.call("include", `{"mode":"default"}`, "r1")
	h.waitEvent("include result", func(ev event) bool { return ev["type"] == "result" && ev["req"] == "r1" && ev["ok"] == true })
	inc := h.waitEvent("included", typ("included"))
	id := inc["node"].(float64)
	nodeEv := h.waitEvent("interviewed node", func(ev event) bool {
		n, _ := ev["node"].(map[string]any)
		return ev["type"] == "node" && n["interviewed"] == true
	})
	if !hasFunction(nodeEv, "switch") {
		t.Fatalf("plug has no switch: %v", nodeEv)
	}
	h.waitEvent("first switch value", value(id, "switch"))

	h.call("command", fmt.Sprintf(`{"node":%d,"ep":0,"fn":"switch","value":1}`, int(id)), "r2")
	h.waitEvent("switch on", func(ev event) bool { return value(id, "switch")(ev) && ev["value"] == 1.0 })
	if !plug.On() {
		t.Fatal("plug not switched on")
	}

	// a node's report arrives unsolicited, also from a class vclu does not decode
	h.sim.Inject(uint16(id), []byte{0x91, 0x02, 7, 8})
	h.waitEvent("raw frame", func(ev event) bool {
		return ev["type"] == "frame" && ev["cc"] == 145.0 && len(ev["payload"].([]any)) == 2
	})

	h.sim.QueueExclusion(uint16(id))
	h.call("exclude", `{}`, "")
	h.waitEvent("excluded", func(ev event) bool { return ev["type"] == "excluded" && ev["node"] == id })
	st, _ := NewStore(dir).LoadState(0xC0FFEE01)
	if st.Nodes[uint16(id)] != nil {
		t.Fatal("excluded node still in the state file")
	}
}

func TestSleepingNodeInterviewedAtWakeUp(t *testing.T) {
	door := sim.NewDoorSensor()
	h := newHarness(t, t.TempDir(), func(s *sim.Sim) { s.AddNode(3, door) })
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	waitFor(t, "sensor known asleep", func() bool { return h.logged("node 3 sleeps") })

	// nothing reaches a sleeping node until it wakes up
	h.call("getParam", `{"node":3,"param":1}`, "p1")
	// queued before the wake-up; otherwise it runs at once and its result precedes the interview
	waitFor(t, "getParam queued", func() bool {
		h.m.mu.Lock()
		n := h.m.nets["dom"]
		h.m.mu.Unlock()
		n.mu.Lock()
		defer n.mu.Unlock()
		return len(n.asleep[3]) == 1
	})
	h.sim.WakeUp(3)
	nodeEv := h.waitEvent("interviewed sensor", func(ev event) bool {
		n, _ := ev["node"].(map[string]any)
		return ev["type"] == "node" && n["interviewed"] == true
	})
	if !hasFunction(nodeEv, "battery") {
		t.Fatalf("sensor has no battery: %v", nodeEv)
	}
	h.waitEvent("battery", func(ev event) bool { return value(3, "battery")(ev) && ev["value"] == 100.0 })
	// the queued Get ran during the wake-up; the sim's sensor has no Configuration
	h.waitEvent("param result", func(ev event) bool {
		return ev["type"] == "result" && ev["req"] == "p1" && ev["ok"] == false && strings.Contains(ev["err"].(string), "did not report")
	})
	waitFor(t, "back to sleep", func() bool {
		for _, c := range door.Handled() {
			if len(c) == 2 && c[0] == 0x84 && c[1] == 0x08 {
				return true
			}
		}
		return false
	})

	h.sim.Inject(3, door.SetOpen(true))
	h.waitEvent("door open", func(ev event) bool {
		return value(3, "notification.access_control")(ev) && ev["value"] == 1.0
	})
}

func TestStateSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, func(s *sim.Sim) { s.AddNode(4, sim.NewDimmer()) })
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("interviewed dimmer", func(ev event) bool {
		n, _ := ev["node"].(map[string]any)
		return ev["type"] == "node" && n["interviewed"] == true && hasFunction(ev, "dimmer")
	})
	h.call("command", `{"node":4,"fn":"dimmer","value":0.5}`, "")
	h.waitEvent("dimmer 50%", func(ev event) bool { return value(4, "dimmer")(ev) && ev["value"] == 0.5 })
	h.m.Close()

	h2 := newHarness(t, dir, func(s *sim.Sim) { s.AddNode(4, sim.NewDimmer()) })
	h2.m.Open("dom", "serial", "/dev/sim", "eu")
	ev := h2.waitEvent("known node", typ("node"))
	if n := ev["node"].(map[string]any); n["interviewed"] != true || !hasFunction(ev, "dimmer") {
		t.Fatalf("restart lost the interview: %v", ev)
	}
}

func TestCallErrors(t *testing.T) {
	h := newHarness(t, t.TempDir(), nil)
	if err := h.m.Call("nope", "include", []byte(`{}`), ""); err == nil {
		t.Fatal("call on a network never opened")
	}
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	for _, c := range []struct{ op, args string }{
		{"warp", `{}`}, {"command", `{"node":0,"fn":"switch","value":1}`},
		{"setParam", `{"node":2,"param":0,"value":1}`}, {"send", `{"node":2,"cc":0,"cmd":1}`},
		{"send", `{"node":2,"cc":37,"cmd":1,"payload":[300]}`}, {"command", `not json`},
		{"send", `{"node":2,"cc":159,"cmd":3,"payload":[1]}`}, // raw Security 2 frames
		{"dsk", `{"pin":"12345"}`},                            // no PIN request waiting
	} {
		if err := h.m.Call("dom", c.op, []byte(c.args), ""); err == nil {
			t.Errorf("%s %s accepted", c.op, c.args)
		}
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestOperationsBeforeConnectFail(t *testing.T) {
	h := &harness{t: t}
	h.m = NewManager(t.TempDir(), Options{
		Dial: func(ctx context.Context, kind, addr string) (io.ReadWriteCloser, error) {
			return nil, fmt.Errorf("stick unplugged")
		},
		Reconnect: time.Hour,
		Logf:      t.Logf,
	})
	t.Cleanup(h.m.Close)
	h.m.Open("dom", "serial", "/dev/none", "eu")
	h.waitEvent("disconnected", typ("disconnected"))
	for i, c := range []struct{ op, args string }{
		{"refresh", `{"node":5}`}, {"command", `{"node":5,"fn":"switch","value":1}`},
		{"setParam", `{"node":5,"param":3,"value":1}`}, {"getParam", `{"node":5,"param":3}`},
		{"send", `{"node":5,"cc":37,"cmd":2}`}, {"include", `{}`},
	} {
		req := fmt.Sprintf("r%d", i)
		h.call(c.op, c.args, req)
		ev := h.waitEvent(c.op+" result", func(ev event) bool { return ev["type"] == "result" && ev["req"] == req })
		if ev["ok"] != false || !strings.Contains(ev["err"].(string), "not connected") {
			t.Errorf("%s before connect: %v", c.op, ev)
		}
	}
}

func TestSleepingNodeQueueBounded(t *testing.T) {
	h := newHarness(t, t.TempDir(), func(s *sim.Sim) { s.AddNode(3, sim.NewDoorSensor()) })
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	waitFor(t, "sensor known asleep", func() bool { return h.logged("node 3 sleeps") })
	for i := 0; i <= maxAsleep; i++ {
		h.call("getParam", `{"node":3,"param":1}`, fmt.Sprintf("p%d", i))
	}
	ev := h.waitEvent("refused", func(ev event) bool { return ev["type"] == "result" && ev["ok"] == false })
	if ev["req"] != fmt.Sprintf("p%d", maxAsleep) || !strings.Contains(ev["err"].(string), "asleep, queue full") {
		t.Fatalf("result = %v", ev)
	}
}
