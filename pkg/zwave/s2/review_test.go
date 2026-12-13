package s2

import (
	"errors"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/zwave/security"
)

// reviewPair returns a controller (1) and a node (5) engine sharing every S2 key, the node
// granted granted on both sides.
func reviewPair(granted Class) (ctrl, node *Engine, keys map[Class]security.Key) {
	ctrl, node = NewEngine(0xC0FFEE01, 1), NewEngine(0xC0FFEE01, 5)
	keys = map[Class]security.Key{}
	for i, c := range []Class{Unauthenticated, Authenticated, AccessControl} {
		k := security.Key{byte(i + 1), 0x11, 0x22}
		keys[c] = k
		ctrl.SetNetworkKey(c, false, k)
		node.SetNetworkKey(c, false, k)
	}
	ctrl.SetGranted(5, granted)
	node.SetGranted(1, granted)
	return ctrl, node, keys
}

// A node granted Authenticated and Unauthenticated always sends under Authenticated. Anyone
// holding only the Unauthenticated key (every S2 Unauthenticated node of the network, or whoever
// sat in the middle of such an unauthenticated inclusion) must not be able to speak for it.
func TestReviewS2LowerClassFrameFromHigherNodeRejected(t *testing.T) {
	ctrl, _, keys := reviewPair(Authenticated | Unauthenticated)

	// the attacker spoofs node 5 and knows only the Unauthenticated key
	attacker := NewEngine(0xC0FFEE01, 5)
	attacker.SetNetworkKey(Unauthenticated, false, keys[Unauthenticated])
	attacker.SetGranted(1, Unauthenticated)

	// a Nonce Get from "node 5" makes the controller hand out a receiver entropy input
	rep, err := ctrl.NonceReport(5)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Decode(rep)
	if err != nil {
		t.Fatal(err)
	}
	attacker.HandleNonceReport(1, c.(NonceReport))
	frame, err := attacker.Encapsulate(1, []byte{0x25, 0x03, 0x00}) // Binary Switch Report: off
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ctrl.Decapsulate(5, frame, false)
	if err == nil {
		t.Fatalf("frame under the Unauthenticated key accepted from a node granted %v: % x (class %v)",
			Authenticated|Unauthenticated, msg.Command, msg.Class)
	}
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("err = %v, want ErrAuth", err)
	}
}

// The legitimate node, sending under its highest class, still gets through after the fix.
func TestReviewS2HighestClassFrameAccepted(t *testing.T) {
	ctrl, node, _ := reviewPair(Authenticated | Unauthenticated)
	rep, _ := ctrl.NonceReport(5)
	c, _ := Decode(rep)
	node.HandleNonceReport(1, c.(NonceReport))
	frame, err := node.Encapsulate(1, []byte{0x25, 0x03, 0xFF})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ctrl.Decapsulate(5, frame, false)
	if err != nil || msg.Class != Authenticated {
		t.Fatalf("msg %+v, %v", msg, err)
	}
}

// FuzzS2Decode feeds hostile bytes to the command codec, the extension parser and
// Decapsulate in each SPAN state, singlecast and multicast; none may panic.
func FuzzS2Decode(f *testing.F) {
	ctrl, node, _ := reviewPair(S2)
	rep, _ := ctrl.NonceReport(5)
	c, _ := Decode(rep)
	node.HandleNonceReport(1, c.(NonceReport))
	first, _ := node.Encapsulate(1, []byte{0x25, 0x03, 0xFF})
	second, _ := node.Encapsulate(1, []byte{0x25, 0x03, 0x00})
	for _, seed := range [][]byte{
		first, second, rep,
		NonceGet{Seq: 1}.Encode(),
		KEXReport{Schemes: KEXScheme1, Curves: Curve25519, Keys: S2}.Encode(),
		KEXSet{Echo: true, Scheme: KEXScheme1, Curve: Curve25519, Keys: S2}.Encode(),
		PublicKeyReport{Including: true}.Encode(),
		NetworkKeyReport{Class: Authenticated}.Encode(),
		CommandsSupportedReport{Classes: []byte{0x25, 0xEF, 0x26}}.Encode(),
		{CC, CmdMessageEncapsulation, 1, 0x01, 18, 0xC1},
		{CC, CmdMessageEncapsulation, 1, 0x01, 3, 0x83, 7, 2, 0x04},
		{CC, CmdMessageEncapsulation, 1, 0x03, 3, 0x43, 7},
	} {
		f.Add(seed, byte(0))
		f.Add(seed, byte(1))
		f.Add(seed, byte(2))
	}
	f.Fuzz(func(t *testing.T, b []byte, mode byte) {
		_, _ = Decode(b)
		_, _, _ = parseExtensions(b, len(b), mode&1 != 0)
		_ = MustBePlain(b)

		ctrl, node, _ := reviewPair(S2)
		switch mode % 3 {
		case 1: // we sent our entropy input
			ctrl.NonceReport(5)
		case 2: // a SPAN is established
			rep, _ := ctrl.NonceReport(5)
			c, _ := Decode(rep)
			node.HandleNonceReport(1, c.(NonceReport))
			fr, _ := node.Encapsulate(1, []byte{0x20, 0x01, 0xFF})
			ctrl.Decapsulate(5, fr, false)
		}
		if len(b) >= 2 {
			b = append([]byte{CC, CmdMessageEncapsulation}, b[2:]...)
		}
		ctrl.Decapsulate(5, b, mode&0x80 != 0)
		ctrl.Decapsulate(5, b, false)
		ctrl.Encapsulate(5, []byte{0x25, 0x01, 0xFF})
	})
}

// A node that lost its state (battery change, reset) starts a new SPAN with a random sequence
// number; one time in 256 it equals the last one vclu saw from it. That frame carries a fresh
// SPAN under vclu's new entropy input, so it is no replay and must not be dropped as a duplicate.
func TestReviewS2FreshSPANFrameNotDuplicate(t *testing.T) {
	ctrl, node, _ := reviewPair(Authenticated)
	rep, _ := ctrl.NonceReport(5)
	c, _ := Decode(rep)
	node.HandleNonceReport(1, c.(NonceReport))
	frame, _ := node.Encapsulate(1, []byte{0x25, 0x03, 0xFF})
	if _, err := ctrl.Decapsulate(5, frame, false); err != nil {
		t.Fatal(err)
	}
	last := frame[2]

	// the node reboots; its first frame happens to reuse the sequence number
	_, rebooted, _ := reviewPair(Authenticated)
	rebooted.peer(1).seq = last - 1
	rep, _ = ctrl.NonceReport(5) // answering the rebooted node's Nonce Get
	c, _ = Decode(rep)
	rebooted.HandleNonceReport(1, c.(NonceReport))
	frame, err := rebooted.Encapsulate(1, []byte{0x71, 0x05, 0, 0, 0, 0xFF, 0x06, 0x16, 0})
	if err != nil || frame[2] != last {
		t.Fatalf("setup: seq %d, want %d, %v", frame[2], last, err)
	}
	if _, err := ctrl.Decapsulate(5, frame, false); err != nil {
		t.Fatalf("first frame of a new SPAN dropped: %v", err)
	}
	// a true retransmission of that frame is still a duplicate
	if _, err := ctrl.Decapsulate(5, frame, false); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("retransmission: %v", err)
	}
}
