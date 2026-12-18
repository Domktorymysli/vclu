package zwave

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	"github.com/Domktorymysli/vclu/pkg/zwave/security"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

func kexHarness(t *testing.T, tune ...func(*Options)) *harness {
	h := newHarness(t, t.TempDir(), nil, tune...)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	return h
}

// includeS2Failed includes sn, whose bootstrapping must fail; it returns the node id and the
// reason once the node is interviewed without security.
func includeS2Failed(t *testing.T, h *harness, sn *sim.SecureNode) (float64, string) {
	t.Helper()
	h.sim.QueueInclusion(sn)
	h.call("include", `{}`, "")
	failed := h.waitEvent("s2 failed", func(ev event) bool { return ev["type"] == "inclusion" && ev["state"] == "s2_failed" })
	id := h.waitEvent("included", typ("included"))["node"].(float64)
	h.waitEvent("interviewed node", func(ev event) bool {
		n, _ := ev["node"].(map[string]any)
		return ev["type"] == "node" && n["interviewed"] == true && n["id"] == id
	})
	if failed["node"] != id {
		t.Fatalf("s2_failed for node %v, included %v", failed["node"], id)
	}
	return id, failed["reason"].(string)
}

// insecure checks the node holds no S2 class, in the state file and in the engine.
func insecure(t *testing.T, h *harness, id float64) {
	t.Helper()
	if node := nodeState(t, h.dir, id); node.Security != "" || len(node.Granted) != 0 {
		t.Fatalf("node %v kept S2: %+v", id, node)
	}
	h.m.mu.Lock()
	n := h.m.nets["dom"]
	h.m.mu.Unlock()
	if g := n.engine().Granted(uint16(id)); g != 0 {
		t.Fatalf("engine grants node %v %v", id, g)
	}
}

// kexFailsSent counts the KEX Fail frames the host sent node id.
func kexFailsSent(h *harness, id float64) int {
	return len(s2Of(sentTo(h.sim, uint16(id), 0), s2.CmdKEXFail))
}

// replace scripts a node to send what f returns in place of each command it matches.
func replace[T s2.Command](match func(T) bool, f func(T) []s2.Command) func(s2.Command) []s2.Command {
	return func(c s2.Command) []s2.Command {
		if v, ok := c.(T); ok && match(v) {
			return f(v)
		}
		return []s2.Command{c}
	}
}

func every[T s2.Command](T) bool { return true }

func TestS2KEXReportRefused(t *testing.T) {
	h := kexHarness(t)
	for _, c := range []struct {
		name string
		edit func(*s2.KEXReport)
		fail byte
	}{
		{"unknown scheme", func(r *s2.KEXReport) { r.Schemes = 0x04 }, s2.FailKEXScheme},
		{"no Curve25519", func(r *s2.KEXReport) { r.Curves = 0x02 }, s2.FailKEXCurves},
		{"client-side authentication", func(r *s2.KEXReport) { r.RequestCSA = true }, s2.FailCancel},
	} {
		sn := sim.NewSecureSwitch()
		sn.ScriptKEX(replace(func(r s2.KEXReport) bool { return !r.Echo }, func(r s2.KEXReport) []s2.Command {
			c.edit(&r)
			return []s2.Command{r}
		}))
		id, reason := includeS2Failed(t, h, sn)
		if sn.KEXFail() != c.fail {
			t.Errorf("%s: KEX Fail 0x%02x, want 0x%02x (%s)", c.name, sn.KEXFail(), c.fail, reason)
		}
		insecure(t, h, id)
	}
}

func TestS2KEXViolationsRefused(t *testing.T) {
	h := kexHarness(t)
	for _, c := range []struct {
		name   string
		script func(s2.Command) []s2.Command
		temp   bool
		fail   byte
	}{
		{"echo differs", replace(func(k s2.KEXSet) bool { return k.Echo }, func(k s2.KEXSet) []s2.Command {
			k.Keys |= s2.Authenticated
			return []s2.Command{k}
		}), false, s2.FailAuth},
		{"key not granted", replace(every[s2.NetworkKeyGet], func(s2.NetworkKeyGet) []s2.Command {
			return []s2.Command{s2.NetworkKeyGet{Class: s2.Authenticated}}
		}), false, s2.FailKeyGet},
		{"two keys at once", replace(every[s2.NetworkKeyGet], func(s2.NetworkKeyGet) []s2.Command {
			return []s2.Command{s2.NetworkKeyGet{Class: s2.Unauthenticated | s2.Authenticated}}
		}), false, s2.FailKeyGet},
		{"verify under the temporary key", nil, true, s2.FailKeyVerify},
	} {
		sn := sim.NewSecureSwitch()
		if c.script != nil {
			sn.ScriptKEX(c.script)
		}
		if c.temp {
			sn.VerifyUnderTempKey()
		}
		id, reason := includeS2Failed(t, h, sn)
		if sn.KEXFail() != c.fail {
			t.Errorf("%s: KEX Fail 0x%02x, want 0x%02x (%s)", c.name, sn.KEXFail(), c.fail, reason)
		}
		insecure(t, h, id)
	}
}

// kexSteps are the node's key exchange commands, in the order it sends them.
var kexSteps = []struct {
	name  string
	match func(s2.Command) bool
}{
	{"KEX Report", func(c s2.Command) bool { r, ok := c.(s2.KEXReport); return ok && !r.Echo }},
	{"public key", func(c s2.Command) bool { _, ok := c.(s2.PublicKeyReport); return ok }},
	{"KEX Set echo", func(c s2.Command) bool { r, ok := c.(s2.KEXSet); return ok && r.Echo }},
	{"Network Key Get", func(c s2.Command) bool { _, ok := c.(s2.NetworkKeyGet); return ok }},
	{"Network Key Verify", func(c s2.Command) bool { _, ok := c.(s2.NetworkKeyVerify); return ok }},
	{"Transfer End", func(c s2.Command) bool { _, ok := c.(s2.TransferEnd); return ok }},
}

func at(match func(s2.Command) bool, f func(s2.Command) []s2.Command) func(s2.Command) []s2.Command {
	return func(c s2.Command) []s2.Command {
		if match(c) {
			return f(c)
		}
		return []s2.Command{c}
	}
}

// waitGoroutines waits until no more goroutines run than before.
func waitGoroutines(t *testing.T, before int, what string) {
	t.Helper()
	var now int
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if now = runtime.NumGoroutine(); now <= before {
			return
		}
	}
	buf := make([]byte, 1<<16)
	t.Fatalf("%s: %d goroutines, %d before:\n%s", what, now, before, buf[:runtime.Stack(buf, true)])
}

// A node silent at any step of the key exchange gets KEX Fail (cancel) after the step's
// timeout; nothing is left running and the next inclusion works.
func TestS2KEXStepTimeouts(t *testing.T) {
	h := kexHarness(t, func(o *Options) { o.S2Timeout = 200 * time.Millisecond })
	time.Sleep(100 * time.Millisecond)
	before := runtime.NumGoroutine()
	for _, step := range kexSteps {
		sn := sim.NewSecureSwitch()
		sn.ScriptKEX(at(step.match, func(s2.Command) []s2.Command { return nil }))
		id, reason := includeS2Failed(t, h, sn)
		if sn.KEXFail() != s2.FailCancel || !strings.Contains(reason, "no "+step.name) {
			t.Errorf("%s dropped: KEX Fail 0x%02x, %s", step.name, sn.KEXFail(), reason)
		}
		insecure(t, h, id)
		waitGoroutines(t, before, step.name)
	}
	sn := sim.NewSecureSwitch()
	id := includeSecure(t, h, sn, "default", "")
	secureSwitch(h, id, true)
}

// A key exchange frame received twice (a retransmission) is taken once: bootstrapping finishes.
func TestS2KEXDuplicatesIgnored(t *testing.T) {
	h := kexHarness(t)
	for _, step := range kexSteps {
		sn := sim.NewSecureSwitch()
		sn.ScriptKEX(at(step.match, func(c s2.Command) []s2.Command { return []s2.Command{c, c} }))
		id := includeSecure(t, h, sn, "default", "")
		if sn.Granted() != s2.Unauthenticated || nodeState(t, h.dir, id).Security != "s2_unauthenticated" {
			t.Fatalf("%s twice: node holds %v, state %+v", step.name, sn.Granted(), nodeState(t, h.dir, id))
		}
		secureSwitch(h, id, true)
	}
}

// A key exchange command the node sends again as a new frame either is ignored or ends
// bootstrapping with a timeout; either way both sides agree and the node works.
func TestS2KEXCommandSentTwice(t *testing.T) {
	h := kexHarness(t, func(o *Options) { o.S2Timeout = 300 * time.Millisecond })
	for _, step := range kexSteps {
		sn := sim.NewSecureSwitch()
		sn.ScriptKEX(at(step.match, func(c s2.Command) []s2.Command { return []s2.Command{c, sim.Fresh{Command: c}} }))
		h.sim.QueueInclusion(sn)
		h.call("include", `{}`, "")
		id := h.waitEvent("included", typ("included"))["node"].(float64)
		h.waitEvent("interviewed node", interviewed(id))
		if nodeState(t, h.dir, id).Security == "" {
			insecure(t, h, id)
			if sn.Granted() != 0 {
				t.Fatalf("%s sent twice: the node holds %v, the controller nothing", step.name, sn.Granted())
			}
			t.Logf("%s sent twice: bootstrapping timed out", step.name)
		} else if sn.Granted() != s2.Unauthenticated {
			t.Fatalf("%s sent twice: the node holds %v", step.name, sn.Granted())
		}
		secureSwitch(h, id, true)
	}
}

// A key exchange command out of order does not advance the exchange: no key goes out
// and the step times out.
func TestS2KEXOutOfOrderIgnored(t *testing.T) {
	h := kexHarness(t, func(o *Options) { o.S2Timeout = 200 * time.Millisecond })
	for _, c := range []struct {
		step    int
		instead s2.Command
	}{
		{2, s2.NetworkKeyGet{Class: s2.Unauthenticated}},                                           // before the echo
		{3, s2.TransferEnd{KeyRequestComplete: true}},                                              // before any key
		{4, s2.TransferEnd{KeyRequestComplete: true}},                                              // before the verify
		{2, s2.KEXReport{Schemes: s2.KEXScheme1, Curves: s2.Curve25519, Keys: s2.Unauthenticated}}, // a plain report again
	} {
		step := kexSteps[c.step]
		sn := sim.NewSecureSwitch()
		sn.ScriptKEX(at(step.match, func(s2.Command) []s2.Command { return []s2.Command{c.instead} }))
		id, reason := includeS2Failed(t, h, sn)
		if !strings.Contains(reason, "no "+step.name) || sn.KEXFail() != s2.FailCancel {
			t.Errorf("%T instead of %s: %s, KEX Fail 0x%02x", c.instead, step.name, reason, sn.KEXFail())
		}
		if c.step < 4 && sn.KeysReceived() != 0 {
			t.Errorf("%T instead of %s: the node got a key", c.instead, step.name)
		}
		insecure(t, h, id)
	}
}

// A node that cancels (KEX Fail) at any step ends bootstrapping at once, and gets no KEX
// Fail back. The timeouts are an hour: only the node's KEX Fail can end it in time.
func TestS2KEXNodeCancels(t *testing.T) {
	h := kexHarness(t, func(o *Options) { o.S2Timeout, o.DSKTimeout = time.Hour, time.Hour })
	for _, step := range kexSteps {
		sn := sim.NewSecureSwitch()
		sn.ScriptKEX(at(step.match, func(s2.Command) []s2.Command { return []s2.Command{s2.KEXFail{Type: s2.FailCancel}} }))
		id, reason := includeS2Failed(t, h, sn)
		if !strings.Contains(reason, "cancelled") || kexFailsSent(h, id) != 0 {
			t.Errorf("node cancels at %s: %s, %d KEX Fail sent back", step.name, reason, kexFailsSent(h, id))
		}
		insecure(t, h, id)
	}
	// while the user types the PIN
	sn := sim.NewSecureSwitchAuth()
	h.sim.QueueInclusion(sn)
	h.call("include", `{}`, "")
	id := h.waitEvent("dsk request", typ("dsk"))["node"].(float64)
	h.sim.InjectRaw(uint16(id), s2.KEXFail{Type: s2.FailCancel}.Encode())
	failed := h.waitEvent("s2 failed", func(ev event) bool { return ev["type"] == "inclusion" && ev["state"] == "s2_failed" })
	if !strings.Contains(failed["reason"].(string), "cancelled") || kexFailsSent(h, id) != 0 {
		t.Errorf("node cancels during the PIN: %v, %d KEX Fail sent back", failed["reason"], kexFailsSent(h, id))
	}
	if err := h.m.Call("dom", "dsk", []byte(fmt.Sprintf(`{"pin":%q}`, sn.PIN())), ""); err == nil {
		t.Error("PIN accepted after the node cancelled")
	}
}

// Our Public Key Report has the including bit set and the whole key: only the joining
// node blanks the bytes its PIN stands for.
func TestS2OwnPublicKeyReportComplete(t *testing.T) {
	h := kexHarness(t)
	sn := sim.NewSecureSwitchAuth()
	id := includeSecure(t, h, sn, "default", sn.PIN())
	keys, err := NewStore(h.dir).LoadOrCreateKeys(0xC0FFEE01)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := security.PrivateKeyFromBytes(keys.Private[:])
	if err != nil {
		t.Fatal(err)
	}
	pub := priv.PublicKey()
	reps := s2Of(sentTo(h.sim, uint16(id), 0), s2.CmdPublicKeyReport)
	if len(reps) != 1 {
		t.Fatalf("%d Public Key Reports", len(reps))
	}
	if reps[0][2]&0x01 == 0 || !bytes.Equal(reps[0][3:], pub[:]) {
		t.Fatalf("Public Key Report flags 0x%02x, key %v the controller's", reps[0][2], bytes.Equal(reps[0][3:], pub[:]))
	}
}
