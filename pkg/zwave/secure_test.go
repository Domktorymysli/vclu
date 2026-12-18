package zwave

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

// includeSecure includes sn with the given mode; pin answers the DSK request ("" = none
// expected). It returns the node id once the interview finished.
func includeSecure(t *testing.T, h *harness, sn *sim.SecureNode, mode, pin string) float64 {
	t.Helper()
	h.sim.QueueInclusion(sn)
	h.call("include", fmt.Sprintf(`{"mode":%q}`, mode), "")
	if pin != "" {
		ev := h.waitEvent("dsk request", typ("dsk"))
		if want := "?????" + sn.DSK()[5:]; ev["dsk"] != want {
			t.Fatalf("dsk = %v, want %s", ev["dsk"], want)
		}
		h.call("dsk", fmt.Sprintf(`{"req":%q,"pin":%q}`, ev["req"], pin), "")
	}
	id := h.waitEvent("included", typ("included"))["node"].(float64)
	h.waitEvent("interviewed node", func(ev event) bool {
		n, _ := ev["node"].(map[string]any)
		return ev["type"] == "node" && n["interviewed"] == true
	})
	return id
}

func secureSwitch(h *harness, id float64, on bool) {
	h.t.Helper()
	v := 0
	if on {
		v = 1
	}
	h.call("command", fmt.Sprintf(`{"node":%d,"fn":"switch","value":%d}`, int(id), v), "")
	h.waitEvent("switch value", func(ev event) bool { return value(id, "switch")(ev) && ev["value"] == float64(v) })
}

// plainToNode reports whether the host sent node id any command other than Security 2.
func plainToNode(t *testing.T, s *sim.Sim, id uint16) bool {
	for _, f := range s.Received() {
		if f.Func != sa.FuncSendData {
			continue
		}
		r, err := sa.DecodeSendData(f.Payload, s.NodeIDType())
		if err == nil && r.Node == id && len(r.Command) > 0 && r.Command[0] != s2.CC {
			t.Logf("plain command to node %d: % x", id, r.Command)
			return true
		}
	}
	return false
}

func nodeState(t *testing.T, dir string, id float64) *NodeState {
	t.Helper()
	st, err := NewStore(dir).LoadState(0xC0FFEE01)
	if err != nil || st.Nodes[uint16(id)] == nil {
		t.Fatalf("node %v not in the state file: %v", id, err)
	}
	return st.Nodes[uint16(id)]
}

func TestS2UnauthenticatedInclusionAndTraffic(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))

	sn := sim.NewSecureSwitch()
	id := includeSecure(t, h, sn, "default", "")
	if sn.Granted() != s2.Unauthenticated {
		t.Fatalf("node holds %v", sn.Granted())
	}
	node := nodeState(t, dir, id)
	if node.Security != "s2_unauthenticated" || len(node.SecureClasses) == 0 {
		t.Fatalf("state = %+v", node)
	}
	secureSwitch(h, id, true)
	if !sn.Inner().(*sim.Switch).On() {
		t.Fatal("switch not on")
	}
	h.sim.Inject(uint16(id), sn.Inner().(*sim.Switch).Toggle())
	h.waitEvent("encrypted report", func(ev event) bool { return value(id, "switch")(ev) && ev["value"] == 0.0 })
	if plainToNode(t, h.sim, uint16(id)) {
		t.Fatal("an application command went to the secure node unencrypted")
	}

	// raw access is S2 encapsulated too; raw Security 2 frames are refused
	h.call("send", fmt.Sprintf(`{"node":%d,"cc":37,"cmd":1,"payload":[255]}`, int(id)), "raw")
	h.waitEvent("raw result", func(ev event) bool { return ev["type"] == "result" && ev["req"] == "raw" && ev["ok"] == true })
	waitFor(t, "raw switch on", sn.Inner().(*sim.Switch).On)
	if err := h.m.Call("dom", "send", []byte(fmt.Sprintf(`{"node":%d,"cc":159,"cmd":3}`, int(id))), ""); err == nil {
		t.Fatal("a raw Security 2 frame was accepted")
	}
}

func TestS2AuthenticatedWithPIN(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))

	sn := sim.NewSecureSwitchAuth()
	id := includeSecure(t, h, sn, "default", sn.PIN())
	if sn.Granted() != s2.Authenticated|s2.Unauthenticated {
		t.Fatalf("node holds %v", sn.Granted())
	}
	if node := nodeState(t, dir, id); node.Security != "s2_authenticated" || len(node.Granted) != 2 {
		t.Fatalf("state = %+v", node)
	}
	secureSwitch(h, id, true)
	h.sim.Inject(uint16(id), sn.Inner().(*sim.Switch).Toggle())
	h.waitEvent("encrypted report", func(ev event) bool { return value(id, "switch")(ev) && ev["value"] == 0.0 })

	// state and keys survive a restart: the node is still driven under S2
	h.m.Close()
	h2 := newHarness(t, dir, func(s *sim.Sim) { s.AddNode(uint16(id), sn) })
	h2.m.Open("dom", "serial", "/dev/sim", "eu")
	h2.waitEvent("connected", typ("connected"))
	secureSwitch(h2, id, true)
	if plainToNode(t, h2.sim, uint16(id)) {
		t.Fatal("plain command after restart")
	}
}

func TestS2WrongPINFailsCleanly(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))

	sn := sim.NewSecureSwitchAuth()
	pin, _ := strconv.Atoi(sn.PIN())
	wrong := fmt.Sprintf("%05d", (pin+1)%65536)
	h.sim.QueueInclusion(sn)
	h.call("include", `{}`, "")
	ev := h.waitEvent("dsk request", typ("dsk"))
	if err := h.m.Call("dom", "dsk", []byte(`{"pin":"12a45"}`), ""); err == nil {
		t.Fatal("malformed PIN accepted")
	}
	h.call("dsk", fmt.Sprintf(`{"req":%q,"pin":%q}`, ev["req"], wrong), "")
	failed := h.waitEvent("s2 failed", func(ev event) bool { return ev["type"] == "inclusion" && ev["state"] == "s2_failed" })
	if !strings.Contains(failed["reason"].(string), "PIN") {
		t.Fatalf("reason = %v", failed["reason"])
	}
	id := h.waitEvent("included", typ("included"))["node"].(float64)
	if sn.KEXFail() != s2.FailDecrypt || sn.Granted() != 0 {
		t.Fatalf("node: KEX Fail 0x%02x, holds %v", sn.KEXFail(), sn.Granted())
	}
	h.waitEvent("interviewed node", func(ev event) bool {
		n, _ := ev["node"].(map[string]any)
		return ev["type"] == "node" && n["interviewed"] == true
	})
	if node := nodeState(t, dir, id); node.Security != "" || len(node.Granted) != 0 {
		t.Fatalf("wrong PIN granted %+v", node)
	}
}

func TestS2PINTimeout(t *testing.T) {
	h := newHarness(t, t.TempDir(), nil, func(o *Options) { o.DSKTimeout = 200 * time.Millisecond })
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))

	sn := sim.NewSecureSwitchAuth()
	h.sim.QueueInclusion(sn)
	h.call("include", `{}`, "")
	h.waitEvent("dsk request", typ("dsk"))
	failed := h.waitEvent("s2 failed", func(ev event) bool { return ev["type"] == "inclusion" && ev["state"] == "s2_failed" })
	if !strings.Contains(failed["reason"].(string), "no PIN") {
		t.Fatalf("reason = %v", failed["reason"])
	}
	h.waitEvent("included", typ("included"))
	if sn.KEXFail() != s2.FailCancel || sn.Granted() != 0 {
		t.Fatalf("node: KEX Fail 0x%02x, holds %v", sn.KEXFail(), sn.Granted())
	}
	if err := h.m.Call("dom", "dsk", []byte(`{"pin":"12345"}`), ""); err == nil {
		t.Fatal("PIN accepted with no request waiting")
	}
}

// secureHarness has an S2 Unauthenticated switch included and switched on.
func secureHarness(t *testing.T, tune ...func(*Options)) (*harness, *sim.SecureNode, float64) {
	h := newHarness(t, t.TempDir(), nil, tune...)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	sn := sim.NewSecureSwitch()
	id := includeSecure(t, h, sn, "default", "")
	secureSwitch(h, id, true)
	return h, sn, id
}

func (h *harness) logged(s string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.logs {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

func TestS2TamperedFrameDropped(t *testing.T) {
	h, sn, id := secureHarness(t)
	// the report says "on"; tampered, an unauthenticated decryption would read "off"
	sn.TamperNext()
	h.sim.Inject(uint16(id), []byte{sim.CCSwitchBinary, 0x03, 0xFF})
	ev := h.waitEvent("report after resync", value(id, "switch"))
	if ev["value"] != 1.0 {
		t.Fatalf("tampered frame delivered: %v", ev)
	}
	if !h.logged("did not authenticate") {
		t.Fatal("tampered frame not logged")
	}
}

func TestS2ReplayDropped(t *testing.T) {
	h, sn, id := secureHarness(t)
	h.sim.Inject(uint16(id), []byte{sim.CCSwitchBinary, 0x03, 0x00})
	h.waitEvent("off", func(ev event) bool { return value(id, "switch")(ev) && ev["value"] == 0.0 })
	h.sim.InjectRaw(uint16(id), sn.LastFrame())
	h.sim.Inject(uint16(id), []byte{sim.CCSwitchBinary, 0x03, 0xFF})
	if ev := h.waitEvent("next report", value(id, "switch")); ev["value"] != 1.0 {
		t.Fatalf("replayed frame delivered: %v", ev)
	}
}

func TestS2NonceResync(t *testing.T) {
	h, sn, id := secureHarness(t)
	sn.ForgetSPAN()
	h.call("command", fmt.Sprintf(`{"node":%d,"fn":"switch","value":0}`, int(id)), "")
	waitFor(t, "switch off after resync", func() bool { return !sn.Inner().(*sim.Switch).On() })
	if !h.logged("sending it with a new nonce") {
		t.Fatal("no resync")
	}
}

func TestS2PlainReportFromSecureNodeIgnored(t *testing.T) {
	h, sn, id := secureHarness(t)
	h.sim.InjectRaw(uint16(id), []byte{sim.CCSwitchBinary, 0x03, 0x00})
	h.sim.Inject(uint16(id), []byte{sim.CCSwitchBinary, 0x03, 0xFF})
	if ev := h.waitEvent("next report", value(id, "switch")); ev["value"] != 1.0 {
		t.Fatalf("plain report accepted: %v", ev)
	}
	if !h.logged("unencrypted Binary Switch frame from a secure node dropped") {
		t.Fatal("plain frame not logged")
	}
	_ = sn
}

func TestS2LongRangeAuthenticated(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu_lr")
	h.waitEvent("connected", typ("connected"))

	sn := sim.NewSecureSwitchAuth()
	id := includeSecure(t, h, sn, "lr", sn.PIN())
	if id < 256 || sn.Granted() != s2.Authenticated {
		t.Fatalf("node %v holds %v (Long Range has no Unauthenticated)", id, sn.Granted())
	}
	secureSwitch(h, id, true)
}

func TestS2KeysNeverLeak(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir, nil)
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	sn := sim.NewSecureSwitchAuth()
	id := includeSecure(t, h, sn, "default", sn.PIN())
	secureSwitch(h, id, true)
	h.sim.Inject(uint16(id), []byte{0x91, 0x02, 7})
	h.waitEvent("raw frame", func(ev event) bool { return ev["type"] == "frame" && ev["cc"] == 145.0 })
	for b := h.m.PollEvent(); b != nil; b = h.m.PollEvent() {
		h.mu.Lock()
		h.events = append(h.events, b)
		h.mu.Unlock()
	}

	keys, err := NewStore(dir).LoadOrCreateKeys(0xC0FFEE01)
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	all := strings.Join(h.logs, "\n")
	for _, ev := range h.events {
		all += "\n" + string(ev)
		if bytes.Contains(ev, []byte(`"cc":159`)) {
			t.Errorf("Security 2 frame reached Lua: %s", ev)
		}
	}
	h.mu.Unlock()
	for i, k := range keys.secrets() {
		for _, form := range []string{string(k), hex.EncodeToString(k), strings.ToUpper(hex.EncodeToString(k)),
			base64.StdEncoding.EncodeToString(k), fmt.Sprint(k), fmt.Sprintf("% x", k)} {
			if strings.Contains(all, form) {
				t.Fatalf("secret %d found in logs or events", i)
			}
		}
	}
}

func TestS2CommandsNotSpacedByResendWindow(t *testing.T) {
	// with an hour-long resend window, back-to-back commands still go out at once
	h := newHarness(t, t.TempDir(), nil, func(o *Options) { o.S2Verify = time.Hour })
	h.m.Open("dom", "serial", "/dev/sim", "eu")
	h.waitEvent("connected", typ("connected"))
	sn := sim.NewSecureSwitch()
	id := includeSecure(t, h, sn, "default", "")
	const n = 10
	for i := 0; i < n; i++ {
		h.call("send", fmt.Sprintf(`{"node":%d,"cc":37,"cmd":1,"payload":[%d]}`, int(id), 255*((i+1)%2)), fmt.Sprintf("s%d", i))
	}
	for i := 0; i < n; i++ {
		req := fmt.Sprintf("s%d", i)
		ev := h.waitEvent(req, func(ev event) bool { return ev["type"] == "result" && ev["req"] != nil })
		if ev["req"] != req || ev["ok"] != true {
			t.Fatalf("result %d = %v", i, ev)
		}
	}
	if sn.Inner().(*sim.Switch).On() {
		t.Fatal("last command (off) not applied last")
	}
	if h.logged("could not decrypt") {
		t.Fatal("unexpected resend")
	}
}
