package zwave

import (
	"fmt"
	"io"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/cc"
	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	"github.com/Domktorymysli/vclu/pkg/zwave/security"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

// When the node never answers S2 Commands Supported Get, vclu does not know which classes the
// node only accepts securely. A plain report from it (anyone can forge one over the air) must
// then be dropped, not accepted for every class of the NIF.
func TestReviewS2SecureClassListMissingFailsClosed(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))

	sn := sim.NewSecureSwitch()
	sn.IgnoreCommandsSupportedGet()
	id := includeSecure(t, h, sn, "default", "")
	secureSwitch(h, id, true)
	if node := nodeState(t, dir, id); node.Security == "" {
		t.Fatalf("node not secure: %+v", node)
	}

	h.sim.InjectRaw(uint16(id), []byte{sim.CCSwitchBinary, 0x03, 0x00})                // forged, plain: off
	h.call("command", fmt.Sprintf(`{"node":%d,"fn":"switch","value":1}`, int(id)), "") // the node, under S2: on
	if ev := h.waitEvent("next report", value(id, "switch")); ev["value"] != 1.0 {
		t.Fatalf("plain report from a secure node accepted: %v", ev)
	}
}

// lastNonceReport returns the REI of the last Nonce Report SOS the host sent node id.
func lastNonceReport(s *sim.Sim, id uint16) (s2.NonceReport, bool) {
	var out s2.NonceReport
	found := false
	for _, f := range s.Received() {
		if f.Func != sa.FuncSendData {
			continue
		}
		r, err := sa.DecodeSendData(f.Payload, s.NodeIDType())
		if err != nil || r.Node != id || len(r.Command) < 2 || r.Command[0] != s2.CC || r.Command[1] != s2.CmdNonceReport {
			continue
		}
		if c, err := s2.Decode(r.Command); err == nil && c.(s2.NonceReport).SOS {
			out, found = c.(s2.NonceReport), true
		}
	}
	return out, found
}

// A node granted S2 Authenticated (with the PIN) cannot be impersonated with the S2
// Unauthenticated key, which every unauthenticated node of the network holds.
func TestReviewS2UnauthenticatedKeyCannotSpoofAuthenticatedNode(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	sn := sim.NewSecureSwitchAuth()
	id := includeSecure(t, h, sn, "default", sn.PIN())
	secureSwitch(h, id, true)

	keys, err := NewStore(dir).LoadOrCreateKeys(0xC0FFEE01)
	if err != nil {
		t.Fatal(err)
	}
	// the real node is out of range; the attacker speaks as it
	h.sim.SetAbsent(uint16(id), true)
	before, _ := lastNonceReport(h.sim, uint16(id))
	h.sim.InjectRaw(uint16(id), s2.NonceGet{Seq: 200}.Encode())
	var rep s2.NonceReport
	waitFor(t, "nonce report", func() bool {
		r, ok := lastNonceReport(h.sim, uint16(id))
		rep = r
		return ok && r.REI != before.REI
	})
	attacker := s2.NewEngine(0xC0FFEE01, uint16(id))
	attacker.SetNetworkKey(s2.Unauthenticated, false, security.Key(keys.S2Unauthenticated))
	attacker.SetGranted(sim.ControllerID, s2.Unauthenticated)
	attacker.HandleNonceReport(sim.ControllerID, rep)
	frame, err := attacker.Encapsulate(sim.ControllerID, []byte{sim.CCSwitchBinary, 0x03, 0x00})
	if err != nil {
		t.Fatal(err)
	}
	h.sim.InjectRaw(uint16(id), frame)
	// the Nonce Report answering the rejected frame must be gone before the node is back:
	// one crossing the node's own Nonce Report breaks the resync (see the review notes)
	waitFor(t, "nonce reports to the absent node", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		n := 0
		for _, l := range h.logs {
			if strings.Contains(l, "S2 frame dropped") {
				n++
			}
		}
		return n >= 2 // bootstrapping's dropped KEX Set echo, then the forged frame
	})
	waitFor(t, "nonce report sent", func() bool {
		r, ok := lastNonceReport(h.sim, uint16(id))
		return ok && r.REI != rep.REI
	})

	// the real node is back and reports "on" when asked: that must be the next value
	h.sim.SetAbsent(uint16(id), false)
	h.call("command", fmt.Sprintf(`{"node":%d,"fn":"switch","value":1}`, int(id)), "")
	if ev := h.waitEvent("next report", value(id, "switch")); ev["value"] != 1.0 {
		t.Fatalf("frame under the Unauthenticated key accepted from an Authenticated node: %v", ev)
	}
}

// reviewNetwork is a connected network without a worker: a plain node 2, an S2 node 5
// (Authenticated and Unauthenticated) and node 6 in the middle of bootstrapping. Its context
// is cancelled, so whatever the reader would transmit fails at once.
func reviewNetwork(t testing.TB) *network {
	m := NewManager(t.TempDir(), Options{Logf: func(string, ...any) {}})
	n := newNetwork(m, "fz", "serial", "x", "eu")
	n.cancel()
	host, stick := net.Pipe()
	go io.Copy(io.Discard, stick)
	n.conn = sa.NewConn(host, sa.Config{Logf: func(string, ...any) {}})
	t.Cleanup(func() { n.conn.Close(); stick.Close() })
	n.st = &NetworkState{HomeID: 0xC0FFEE01, OwnID: 1, Nodes: map[uint16]*NodeState{
		2: {ID: 2, Listening: true, Classes: map[byte]byte{cc.BinarySwitch: 1, cc.MultilevelSwitch: 1}},
		5: {ID: 5, Listening: true, Security: "s2_authenticated", Granted: []string{"s2_authenticated", "s2_unauthenticated"},
			Classes: map[byte]byte{cc.BinarySwitch: 1}, InsecureClasses: []byte{0x5E}, SecureClasses: []byte{cc.BinarySwitch}},
		6: {ID: 6, Listening: true},
	}}
	keys := Keys{S2Unauthenticated: [16]byte{1}, S2Authenticated: [16]byte{2}, S2AccessControl: [16]byte{3}}
	n.s2 = newEngine(0xC0FFEE01, 1, &keys)
	n.s2.SetGranted(5, s2.Authenticated|s2.Unauthenticated)
	n.boots[6] = &boot{in: make(chan s2in, 16), tempSet: true}
	return n
}

func appCmd(src uint16, rx byte, cmd ...byte) []byte {
	return sa.EncodeAppCommand(sa.AppCommand{RxStatus: rx, Source: src, Command: cmd}, sa.NodeID8)
}

// FuzzHandleFrame feeds the reader hostile frames from the stick: any function, any payload,
// from plain, secure and bootstrapping nodes. handleFrame is called without its recover, so a
// panic fails the fuzz run.
func FuzzHandleFrame(f *testing.F) {
	seeds := [][]byte{
		appCmd(2, 0, 0x25, 0x03, 0xFF),
		appCmd(2, 0, 0x60, 0x0D, 0x01, 0x00, 0x25, 0x03, 0x00),
		appCmd(2, 0, 0x6C, 0x01, 0x05, 0x03, 0x25, 0x03, 0xFF),
		appCmd(2, 0, 0x5B, 0x03, 0x07, 0x00, 0x01),
		appCmd(2, 0, 0x71, 0x05, 0, 0, 0, 0xFF, 0x06, 0x16, 0x00),
		appCmd(2, 0, 0x32, 0x02, 0x21, 0x64, 0x00, 0x00, 0x01, 0x00),
		appCmd(2, 0, 0x84, 0x07),
		appCmd(5, 0, 0x25, 0x03, 0x00),
		appCmd(5, 0, 0x9F, 0x01, 0x01),
		appCmd(5, 0, 0x9F, 0x02, 0x01, 0x01, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16),
		appCmd(5, 0, 0x9F, 0x03, 0x01, 0x01, 18, 0xC1, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 0, 0, 0, 0, 0, 0, 0, 0),
		appCmd(5, sa.RxMulticast, 0x9F, 0x03, 0x01, 0x01, 3, 0x43, 7, 0, 0, 0, 0, 0, 0, 0, 0),
		appCmd(6, 0, 0x9F, 0x05, 0x00, 0x02, 0x01, 0x01),
		appCmd(6, 0, 0x9F, 0x07, 0x05),
		appCmd(6, 0, 0x9F, 0x03, 0x02, 0x00, 1, 2, 3, 4, 5, 6, 7, 8),
		sa.EncodeAppUpdate(sa.AppUpdate{Status: sa.UpdateNodeInfoReceived, NodeID: 2, Info: sa.NodeInfo{Generic: 0x10, Supported: []byte{0x25}}}, sa.NodeID8),
		sa.EncodeLearnStatus(sa.LearnStatus{CallbackID: 1, Status: sa.LearnAddingEndDev, NodeID: 7, Info: &sa.NodeInfo{Generic: 0x10, Supported: []byte{0x9F}}}, sa.NodeID8),
		sa.EncodeLearnStatus(sa.LearnStatus{CallbackID: 1, Status: sa.LearnProtocolDone, NodeID: 7}, sa.NodeID8),
	}
	funcs := []byte{sa.FuncApplicationCommandHandler, sa.FuncApplicationCommandHandlerBridge,
		sa.FuncApplicationUpdate, sa.FuncAddNodeToNetwork, sa.FuncRemoveNodeFromNetwork, sa.FuncSerialAPIStarted}
	for i, s := range seeds {
		fn := byte(sa.FuncApplicationCommandHandler)
		switch {
		case i == len(seeds)-3:
			fn = sa.FuncApplicationUpdate
		case i >= len(seeds)-2:
			fn = sa.FuncAddNodeToNetwork
		}
		f.Add(fn, s, false)
		f.Add(funcs[i%len(funcs)], s, true)
	}
	n := reviewNetwork(f)
	f.Fuzz(func(t *testing.T, fn byte, payload []byte, inLearn bool) {
		n.mu.Lock()
		if inLearn && n.learn == nil {
			n.learn = &learning{mode: "default"}
		} else if !inLearn {
			n.learn = nil
		}
		n.mu.Unlock()
		n.handleFrame(sa.Frame{Type: sa.TypeRequest, Func: fn, Payload: payload})
		// drain what the reader queued so the queues stay small
		for len(n.work) > 0 {
			<-n.work
		}
		for n.m.PollEvent() != nil {
		}
	})
}

// Nested encapsulations and S2 inside other classes reach the reader without a panic.
func TestReviewHandleFrameSeedsDoNotPanic(t *testing.T) {
	n := reviewNetwork(t)
	for i, p := range [][]byte{
		appCmd(2, 0, 0x60, 0x0D, 0x01, 0x00, 0x60, 0x0D, 0x01, 0x00, 0x25, 0x03, 0xFF),
		appCmd(5, 0, 0x6C, 0x01, 0x05, 0x02, 0x9F, 0x01),
		appCmd(5, 0, 0x60, 0x0D, 0x01, 0x00, 0x9F, 0x01, 0x01),
		appCmd(6, 0, 0x9F, 0x02, 0x01, 0x02),
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			n.handleFrame(sa.Frame{Type: sa.TypeRequest, Func: sa.FuncApplicationCommandHandler, Payload: p})
		})
	}
}

// Stopping an inclusion nobody joined clears it: a new inclusion can start.
func TestReviewStopInclusionThenIncludeAgain(t *testing.T) {
	h := newHarness(t, t.TempDir(), nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	h.call("include", `{}`, "i1")
	h.waitEvent("including", func(ev event) bool { return ev["type"] == "inclusion" && ev["state"] == "including" })
	h.call("include", `{}`, "i2")
	h.waitEvent("second include refused", func(ev event) bool { return ev["type"] == "result" && ev["req"] == "i2" && ev["ok"] == false })
	h.call("stop", `{}`, "s1")
	h.waitEvent("stopped", func(ev event) bool { return ev["type"] == "inclusion" && ev["state"] == "stopped" })

	plug := sim.NewPlug()
	h.sim.QueueInclusion(plug)
	h.call("include", `{}`, "i3")
	h.waitEvent("include result", func(ev event) bool { return ev["type"] == "result" && ev["req"] == "i3" && ev["ok"] == true })
	h.waitEvent("included", typ("included"))
}

// Remove Failed Node: refused while the node answers, done once it is gone.
func TestReviewRemoveFailedNode(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, func(s *sim.Sim) { s.AddNode(4, sim.NewPlug()) })
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	h.call("removeFailed", `{"node":4}`, "r1")
	h.waitEvent("refused", func(ev event) bool { return ev["type"] == "result" && ev["req"] == "r1" && ev["ok"] == false })

	h.sim.SetAbsent(4, true)
	h.call("removeFailed", `{"node":4}`, "r2")
	h.waitEvent("excluded", func(ev event) bool { return ev["type"] == "excluded" && ev["node"] == 4.0 })
	h.waitEvent("removed", func(ev event) bool { return ev["type"] == "result" && ev["req"] == "r2" && ev["ok"] == true })
	if st, _ := NewStore(dir).LoadState(0xC0FFEE01); st.Nodes[4] != nil {
		t.Fatal("removed node still in the state file")
	}
}

// Close after S2 traffic leaves no goroutine behind (reader, worker, nonce senders).
func TestReviewCloseLeavesNoGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()
	h, _, id := secureHarness(t)
	h.call("command", fmt.Sprintf(`{"node":%d,"fn":"switch","value":0}`, int(id)), "")
	h.waitEvent("off", func(ev event) bool { return value(id, "switch")(ev) && ev["value"] == 0.0 })
	h.m.Close()
	h.sim.Close()
	var after int
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if after = runtime.NumGoroutine(); after <= before {
			return
		}
	}
	buf := make([]byte, 1<<16)
	t.Fatalf("%d goroutines before, %d after Close:\n%s", before, after, buf[:runtime.Stack(buf, true)])
}

// Nonce Gets cost a forger one short frame each; every one made the reader start a goroutine
// queueing a Nonce Report on the stick. The pending reports stay bounded.
func TestReviewNonceGetFloodBounded(t *testing.T) {
	m := NewManager(t.TempDir(), Options{Logf: func(string, ...any) {}})
	n := newNetwork(m, "fz", "serial", "x", "eu")
	t.Cleanup(n.cancel)
	host, stick := net.Pipe()
	go io.Copy(io.Discard, stick) // a stick that never acknowledges
	n.conn = sa.NewConn(host, sa.Config{Logf: func(string, ...any) {}})
	t.Cleanup(func() { n.cancel(); n.conn.Close(); stick.Close() })
	n.st = &NetworkState{HomeID: 1, OwnID: 1, Nodes: map[uint16]*NodeState{}}
	n.s2 = newEngine(1, 1, &Keys{})

	before := runtime.NumGoroutine()
	for i := 0; i < 500; i++ {
		n.handleFrame(sa.Frame{Type: sa.TypeRequest, Func: sa.FuncApplicationCommandHandler,
			Payload: appCmd(uint16(2+i%200), 0, s2.CC, s2.CmdNonceGet, byte(i))})
	}
	time.Sleep(50 * time.Millisecond)
	if grown := runtime.NumGoroutine() - before; grown > 32 {
		t.Fatalf("%d goroutines waiting to send Nonce Reports after 500 Nonce Gets", grown)
	}
}
