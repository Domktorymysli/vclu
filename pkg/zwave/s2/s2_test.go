package s2

import (
	"bytes"
	"crypto/aes"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/zwave/security"
)

func TestCodecRoundTrip(t *testing.T) {
	var rei [16]byte
	for i := range rei {
		rei[i] = byte(i + 1)
	}
	var pub security.PublicKey
	pub[0], pub[31] = 0xAB, 0xCD
	key := security.Key{1, 2, 3}
	for _, c := range []Command{
		NonceGet{Seq: 7},
		NonceReport{Seq: 8, SOS: true, REI: rei},
		NonceReport{Seq: 9, MOS: true},
		KEXGet{},
		KEXReport{Echo: true, RequestCSA: true, Schemes: KEXScheme1, Curves: Curve25519, Keys: Unauthenticated | AccessControl},
		KEXSet{PermitCSA: true, Reserved: 0x10, Scheme: KEXScheme1, Curve: Curve25519, Keys: Authenticated},
		KEXFail{Type: FailDecrypt},
		PublicKeyReport{Including: true, Key: pub},
		NetworkKeyGet{Class: Authenticated},
		NetworkKeyReport{Class: AccessControl, Key: key},
		NetworkKeyVerify{},
		TransferEnd{KeyVerified: true},
		TransferEnd{KeyRequestComplete: true},
		CommandsSupportedGet{},
		CommandsSupportedReport{Classes: []byte{0x25, 0x86}},
	} {
		got, err := Decode(c.Encode())
		if err != nil || !reflect.DeepEqual(got, c) {
			t.Errorf("%T: decoded %+v, %v", c, got, err)
		}
	}
	// layouts the specification fixes
	if b := (KEXSet{Echo: true, Scheme: KEXScheme1, Curve: Curve25519, Keys: S2}).Encode(); !bytes.Equal(b, []byte{0x9F, 0x06, 0x01, 0x02, 0x01, 0x07}) {
		t.Errorf("KEX Set = % x", b)
	}
	if b := (TransferEnd{KeyVerified: true}).Encode(); !bytes.Equal(b, []byte{0x9F, 0x0C, 0x02}) {
		t.Errorf("Transfer End = % x", b)
	}
	r, _ := Decode([]byte{0x9F, 0x0E, 0x25, 0xEF, 0x20})
	if !reflect.DeepEqual(r, CommandsSupportedReport{Classes: []byte{0x25}}) {
		t.Errorf("controlled classes kept: %+v", r)
	}
	for _, bad := range [][]byte{{0x9F}, {0x9F, 0x02, 1, 0x01, 1}, {0x9F, 0x02, 1, 0x00}, {0x9F, 0x08, 1}, {0x9F, 0x0A, 1, 2}, {0x9F, 0x77}} {
		if _, err := Decode(bad); err == nil {
			t.Errorf("% x decoded", bad)
		}
	}
}

func TestNetworkKeyReportRedacts(t *testing.T) {
	r := NetworkKeyReport{Class: Authenticated, Key: security.Key{0xDE, 0xAD, 0xBE, 0xEF}}
	for _, s := range []string{fmt.Sprintf("%v", r), fmt.Sprintf("%+v", r), fmt.Sprintf("%#v", r)} {
		if bytes.Contains([]byte(s), []byte("222")) || bytes.Contains([]byte(s), []byte("dead")) {
			t.Errorf("key printed: %s", s)
		}
	}
}

func TestExtensions(t *testing.T) {
	exts := []Extension{{Type: ExtSPAN, Critical: true, Data: make([]byte, 16)}, {Type: ExtMGRP, Critical: true, Data: []byte{4}}}
	b := appendExtensions(nil, exts)
	if b[0] != 18 || b[1] != 0xC1 || b[18] != 3 || b[19] != 0x43 {
		t.Fatalf("layout % x", b)
	}
	got, n, err := parseExtensions(b, len(b), false)
	if err != nil || n != len(b) || !reflect.DeepEqual(got, exts) {
		t.Fatalf("parsed %+v %d %v", got, n, err)
	}
	// an unknown critical extension rejects the frame, an unknown other one is skipped
	if _, _, err := parseExtensions([]byte{2, 0x41}, 2, false); err == nil {
		t.Error("unknown critical extension accepted")
	}
	if got, _, err := parseExtensions([]byte{3, 0x21, 0}, 3, false); err != nil || len(got) != 0 {
		t.Errorf("unknown extension: %v %v", got, err)
	}
	// SPAN inside the encrypted part is dropped; a length past the room is malformed
	if got, _, err := parseExtensions(appendExtensions(nil, exts[:1]), 18, true); err != nil || len(got) != 0 {
		t.Errorf("encrypted SPAN kept: %v %v", got, err)
	}
	if _, _, err := parseExtensions(b, 10, false); err == nil {
		t.Error("extension longer than the frame accepted")
	}
}

const home = 0xC0FFEE01

// pair returns a controller (node 1) and a node engine sharing granted keys.
func pair(t *testing.T, node uint16, granted Class) (ctrl, dev *Engine) {
	t.Helper()
	ctrl, dev = NewEngine(home, 1), NewEngine(home, node)
	for _, c := range granted.List() {
		k, _ := security.GenerateNetworkKey()
		ctrl.SetNetworkKey(c, isLR(node), k)
		dev.SetNetworkKey(c, isLR(node), k)
	}
	ctrl.SetGranted(node, granted)
	dev.SetGranted(1, granted)
	return
}

// handshake runs Nonce Get / Nonce Report from sender to receiver.
func handshake(t *testing.T, from *Engine, to *Engine, fromID, toID uint16) {
	t.Helper()
	from.NonceGet(toID)
	rep, err := to.NonceReport(fromID)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Decode(rep)
	if err != nil {
		t.Fatal(err)
	}
	from.HandleNonceReport(toID, r.(NonceReport))
}

func TestEncapsulationBothWays(t *testing.T) {
	for _, node := range []uint16{5, 300} {
		ctrl, dev := pair(t, node, Unauthenticated|Authenticated)
		if _, err := ctrl.Encapsulate(node, []byte{0x25, 0x01, 0xFF}); !errors.Is(err, ErrNoSPAN) {
			t.Fatalf("no SPAN: %v", err)
		}
		handshake(t, ctrl, dev, 1, node)
		f, err := ctrl.Encapsulate(node, []byte{0x25, 0x01, 0xFF})
		if err != nil {
			t.Fatal(err)
		}
		if f[3]&0x01 == 0 || f[4] != 18 {
			t.Fatalf("first frame has no SPAN extension: % x", f)
		}
		m, err := dev.Decapsulate(1, f, false)
		if err != nil || !bytes.Equal(m.Command, []byte{0x25, 0x01, 0xFF}) || m.Class != Authenticated {
			t.Fatalf("node %d: %+v %v", node, m, err)
		}
		// the SPAN is shared: the answer needs no new nonce, then traffic continues both ways
		for i := 0; i < 3; i++ {
			r, err := dev.Encapsulate(1, []byte{0x25, 0x03, byte(i)})
			if err != nil || r[3] != 0 {
				t.Fatalf("answer: % x %v", r, err)
			}
			if m, err := ctrl.Decapsulate(node, r, false); err != nil || m.Command[2] != byte(i) {
				t.Fatalf("answer %d: %v", i, err)
			}
			f, _ := ctrl.Encapsulate(node, []byte{0x25, 0x02})
			if _, err := dev.Decapsulate(1, f, false); err != nil {
				t.Fatalf("get %d: %v", i, err)
			}
		}
	}
}

func TestTamperReplayAndResync(t *testing.T) {
	// every byte after the command header is authenticated (header bytes are in the auth data)
	for i := 2; ; i++ {
		ctrl, dev := pair(t, 5, Unauthenticated)
		handshake(t, dev, ctrl, 5, 1)
		f, _ := dev.Encapsulate(1, []byte{0x25, 0x03, 0xFF})
		if i >= len(f) {
			break
		}
		f[i] ^= 0x01
		if m, err := ctrl.Decapsulate(5, f, false); err == nil {
			t.Fatalf("byte %d tampered and accepted: %x", i, m.Command)
		}
	}
	ctrl, dev := pair(t, 5, Unauthenticated)
	handshake(t, dev, ctrl, 5, 1)
	f, _ := dev.Encapsulate(1, []byte{0x25, 0x03, 0xFF})
	if _, err := ctrl.Decapsulate(5, f, false); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.Decapsulate(5, f, false); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("replay: %v", err)
	}
	// a node that forgot the SPAN fails; a Nonce Report SOS and a new SPAN extension recover
	dev.Reset(1)
	g, _ := ctrl.Encapsulate(5, []byte{0x25, 0x01, 0x00})
	if _, err := dev.Decapsulate(1, g, false); !errors.Is(err, ErrNoSPAN) {
		t.Fatalf("forgotten SPAN: %v", err)
	}
	rep, _ := dev.NonceReport(1)
	r, _ := Decode(rep)
	ctrl.HandleNonceReport(5, r.(NonceReport))
	g, _ = ctrl.Encapsulate(5, []byte{0x25, 0x01, 0x00})
	if m, err := dev.Decapsulate(1, g, false); err != nil || m.Command[2] != 0 {
		t.Fatalf("after resync: %v", err)
	}
	// a lost frame: the receiver looks a few nonces ahead
	ctrl.Encapsulate(5, []byte{0x25, 0x02})
	g, _ = ctrl.Encapsulate(5, []byte{0x25, 0x02})
	if _, err := dev.Decapsulate(1, g, false); err != nil {
		t.Fatalf("after a lost frame: %v", err)
	}
}

func TestWrongKeyFails(t *testing.T) {
	ctrl, _ := pair(t, 5, Authenticated)
	_, other := pair(t, 5, Authenticated)
	handshake(t, ctrl, other, 1, 5)
	f, _ := ctrl.Encapsulate(5, []byte{0x25, 0x01, 0xFF})
	if _, err := other.Decapsulate(1, f, false); !errors.Is(err, ErrAuth) {
		t.Fatalf("other network's key: %v", err)
	}
	// an ungranted class is never used, even with its key installed
	ctrl.SetGranted(5, 0)
	handshake(t, ctrl, other, 1, 5)
	if _, err := ctrl.Encapsulate(5, []byte{0x25}); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no granted class: %v", err)
	}
}

func TestTempKeyThenNetworkKey(t *testing.T) {
	ctrl, dev := NewEngine(home, 1), NewEngine(home, 7)
	prk := security.Key{9, 9, 9}
	ctrl.SetTempKey(7, prk)
	dev.SetTempKey(1, prk)
	handshake(t, dev, ctrl, 7, 1)
	f, _ := dev.Encapsulate(1, KEXSet{Echo: true}.Encode())
	m, err := ctrl.Decapsulate(7, f, false)
	if err != nil || !m.Temp {
		t.Fatalf("temp: %+v %v", m, err)
	}
	// the node switches to the network key it got; the controller tries temp first, then it
	k, _ := security.GenerateNetworkKey()
	ctrl.SetNetworkKey(Authenticated, false, k)
	dev.SetNetworkKey(Authenticated, false, k)
	ctrl.SetGranted(7, Authenticated)
	dev.ClearTempKey(1)
	dev.SetGranted(1, Authenticated)
	handshake(t, dev, ctrl, 7, 1)
	f, _ = dev.Encapsulate(1, NetworkKeyVerify{}.Encode())
	m, err = ctrl.Decapsulate(7, f, false)
	if err != nil || m.Temp || m.Class != Authenticated {
		t.Fatalf("verify: %+v %v", m, err)
	}
}

func TestMulticastMPAN(t *testing.T) {
	ctrl, dev := pair(t, 5, Unauthenticated)
	handshake(t, dev, ctrl, 5, 1)
	// the node sends a multicast to group 3, unknown to us: out of sync, MOS on the next nonce
	mc := func(cmd []byte, state *[16]byte) []byte {
		frame := appendExtensions([]byte{CC, CmdMessageEncapsulation, 0x40, 0x01}, []Extension{{Type: ExtMGRP, Critical: true, Data: []byte{3}}})
		dk := dev.keys[slot{false, Unauthenticated}]
		var block [16]byte
		b, _ := aes.NewCipher(dk.MPAN[:])
		b.Encrypt(block[:], state[:])
		incr(state)
		aad := dev.aad(5, 3, len(frame)+len(cmd)+8, frame[2:])
		return security.NewCCM(dk.CCM).Seal(frame, block[:13], cmd, aad)
	}
	state := [16]byte{0xAA}
	if _, err := ctrl.Decapsulate(5, mc([]byte{0x20, 0x01, 0xFF}, &state), true); !errors.Is(err, ErrNoMPAN) {
		t.Fatalf("unknown group: %v", err)
	}
	rep, _ := ctrl.NonceReport(5)
	if r, _ := Decode(rep); !r.(NonceReport).MOS {
		t.Fatal("no MOS after a lost group")
	}
	// the node hands over the MPAN in an encrypted extension; then multicasts decrypt
	ext := appendExtensions(nil, []Extension{{Type: ExtMPAN, Critical: true, Data: append([]byte{3}, state[:]...)}})
	dev.HandleNonceReport(1, mustNonce(t, rep))
	f := sealFlags(t, dev, 1, 0x02, append(ext, 0x20, 0x02))
	if m, err := ctrl.Decapsulate(5, f, false); err != nil || !bytes.Equal(m.Command, []byte{0x20, 0x02}) {
		t.Fatalf("MPAN handover: %+v %v", m, err)
	}
	if m, err := ctrl.Decapsulate(5, mc([]byte{0x20, 0x01, 0x00}, &state), true); err != nil || m.Command[2] != 0 {
		t.Fatalf("multicast: %+v %v", m, err)
	}
}

func mustNonce(t *testing.T, b []byte) NonceReport {
	r, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return r.(NonceReport)
}

func sealFlags(t *testing.T, e *Engine, to uint16, extra byte, plain []byte) []byte {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peers[to]
	sei, _ := security.GenerateEntropyInput()
	dk, _ := e.keysFor(to, p, p.granted.Highest(), false)
	span, _ := security.NewSPAN(sei[:], p.ei[:], dk.Personalization)
	p.state, p.span, p.spanClass = spanReady, span, p.granted.Highest()
	p.seq++
	frame := appendExtensions([]byte{CC, CmdMessageEncapsulation, p.seq, 0x01 | extra}, []Extension{{Type: ExtSPAN, Critical: true, Data: sei[:]}})
	aad := e.aad(e.own, to, len(frame)+len(plain)+8, frame[2:])
	nonce := span.NextNonce()
	return security.NewCCM(dk.CCM).Seal(frame, nonce[:], plain, aad)
}

func TestParsersNeverPanic(t *testing.T) {
	ctrl, dev := pair(t, 5, Unauthenticated)
	handshake(t, dev, ctrl, 5, 1)
	good, _ := dev.Encapsulate(1, []byte{0x25, 0x03, 0xFF})
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 20000; i++ {
		var f []byte
		if i%2 == 0 {
			f = bytes.Clone(good)
			for j := r.IntN(4); j >= 0; j-- {
				f[r.IntN(len(f))] = byte(r.IntN(256))
			}
			f = f[:r.IntN(len(f)+1)]
		} else {
			f = make([]byte, r.IntN(40))
			for j := range f {
				f[j] = byte(r.IntN(256))
			}
			if len(f) > 1 {
				f[0] = CC
			}
		}
		Decode(f)
		if len(f) > 1 {
			f[1] = CmdMessageEncapsulation
		}
		ctrl.Decapsulate(5, f, i%3 == 0)
	}
}

func TestCrossingFramesShareANonce(t *testing.T) {
	ctrl, dev := pair(t, 5, Unauthenticated)
	handshake(t, ctrl, dev, 1, 5)
	a, _ := ctrl.Encapsulate(5, []byte{0x25, 0x02})
	if _, err := dev.Decapsulate(1, a, false); err != nil {
		t.Fatal(err)
	}
	// the node answers while the controller already sends its next frame: same nonce
	r, _ := dev.Encapsulate(1, []byte{0x25, 0x03, 0xFF})
	b, _ := ctrl.Encapsulate(5, []byte{0x25, 0x01, 0x00})
	if m, err := ctrl.Decapsulate(5, r, false); err != nil || m.Command[2] != 0xFF {
		t.Fatalf("report: %v", err)
	}
	if m, err := dev.Decapsulate(1, b, false); err != nil || m.Command[2] != 0x00 {
		t.Fatalf("set: %v", err)
	}
	// and they stay in step
	c, _ := ctrl.Encapsulate(5, []byte{0x25, 0x02})
	if _, err := dev.Decapsulate(1, c, false); err != nil {
		t.Fatalf("after crossing: %v", err)
	}
	r, _ = dev.Encapsulate(1, []byte{0x25, 0x03, 0x00})
	if _, err := ctrl.Decapsulate(5, r, false); err != nil {
		t.Fatalf("answer after crossing: %v", err)
	}
}
