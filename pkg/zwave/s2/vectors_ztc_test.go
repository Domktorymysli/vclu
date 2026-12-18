package s2

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/zwave/security"
)

// Over-the-air S2 frames from Z-Wave Alliance z-wave-tools-core (BSD-3-Clause, Silicon
// Laboratories), Tests/ZnifferApplicationTests/S2DecodingTest.cs at commit
// 2bcd24c886b9a7e40c1ccb0f24b202c01f546ee7 (SyncTest..SyncTest3). Only the byte values
// were taken. Our Engine plays the receiving node; only its random entropy input is
// replaced by the captured one, so these check the engine against another implementation.
// SyncTest4 (Long Range, temporary key) is left out: its assertion is disabled upstream and
// the frame authenticates under no auth data layout we tried.

func ztcHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func ztcKey(t *testing.T, s string) security.Key {
	t.Helper()
	k, err := security.KeyFromBytes(ztcHex(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// ztcMAC splits a singlecast MAC frame: home id, source, frame control (2), length,
// destination, payload, CRC-16.
func ztcMAC(t *testing.T, s string) (home uint32, src, dst uint16, payload []byte) {
	t.Helper()
	b := ztcHex(t, s)
	if len(b) < 12 || int(b[7]) != len(b) {
		t.Fatalf("not a singlecast MAC frame: % x", b)
	}
	return binary.BigEndian.Uint32(b), uint16(b[4]), uint16(b[8]), b[9 : len(b)-2]
}

// ztcReceiver is node own that answered peer's Nonce Get with a Nonce Report carrying rei.
func ztcReceiver(t *testing.T, home uint32, own, peer uint16, rei []byte, setup func(*Engine)) *Engine {
	t.Helper()
	e := NewEngine(home, own)
	setup(e)
	if _, err := e.NonceReport(peer); err != nil {
		t.Fatal(err)
	}
	copy(e.peers[peer].ei[:], rei)
	return e
}

func ztcOpen(t *testing.T, e *Engine, from uint16, frame []byte, want string) Message {
	t.Helper()
	m, err := e.Decapsulate(from, frame, false)
	if err != nil {
		t.Fatalf("decapsulate % x: %v", frame, err)
	}
	if want != "" && !bytes.Equal(m.Command, ztcHex(t, want)) {
		t.Fatalf("plaintext % x, want %s", m.Command, want)
	}
	return m
}

// SyncTest: a sniffed Version Get / Version Report exchange between nodes 1 and 2,
// network key 4486...4e76. Node 2's Nonce Report gives the REI; node 1's frame has the SPAN
// extension; node 2 answers on the same SPAN.
func TestZTCSyncTest1Frames(t *testing.T) {
	const (
		nonceGet = "E5 0E 8C 6C 01 41 09 0E 02 9F 01 EA D0 AE"
		nonceRpt = "E5 0E 8C 6C 02 41 0C 1F 01 9F 02 FE 01 AE 01 28 B0 33 8D AE 49 22 B6 F7 6D A8 6F 25 A3 D4 D0"
		msgWSpan = "E5 0E 8C 6C 01 41 0A 2B 02 9F 03 EB 01 12 41 AF 86 B0 22 77 70 F5 3A B7 4D B2 78 D0 BD DF C0 46 A0 BB 1F 87 6F EC DE 8A 0E A2 10"
		msgNSpan = "E5 0E 8C 6C 02 41 0D 20 01 9F 03 FF 00 AA F4 A0 1B 7B CE 10 2A 60 3A 9C 88 E6 EB ED F8 7B 09 B9"
		netKey   = "44 86 26 01 56 5E 15 A7 02 AC 7A 13 21 B2 4E 76"
	)
	home, _, _, get := ztcMAC(t, nonceGet)
	if c, err := Decode(get); err != nil || c != (NonceGet{Seq: 0xEA}) {
		t.Fatalf("Nonce Get: %+v %v", c, err)
	}
	_, src, dst, rpt := ztcMAC(t, nonceRpt)
	c, err := Decode(rpt)
	if err != nil || src != 2 || dst != 1 {
		t.Fatalf("Nonce Report: %v", err)
	}
	nr := c.(NonceReport)
	if nr.Seq != 0xFE || !nr.SOS || nr.MOS {
		t.Fatalf("Nonce Report %+v", nr)
	}
	if !bytes.Equal(NonceReport{Seq: 0xFE, SOS: true, REI: nr.REI}.Encode(), rpt) {
		t.Error("Nonce Report does not re-encode to the sniffed bytes")
	}

	node2 := ztcReceiver(t, home, 2, 1, nr.REI[:], func(e *Engine) {
		e.SetNetworkKey(Authenticated, false, ztcKey(t, netKey))
		e.SetGranted(1, Authenticated)
	})
	_, _, _, frame := ztcMAC(t, msgWSpan)
	ztcOpen(t, node2, 1, frame, "86 11")

	// node 2's reply uses the next nonce of the same SPAN: re-encrypting it must give the
	// sniffed bytes (sequence number, flags, AAD for 2 -> 1, nonce, ciphertext, tag)
	_, _, _, reply := ztcMAC(t, msgNSpan)
	node2.peers[1].seq = reply[2] - 1
	got, err := node2.Encapsulate(1, ztcHex(t, "86 12 01 05 01 05 0E FF 00"))
	if err != nil || !bytes.Equal(got, reply) {
		t.Fatalf("reply % x (%v), sniffed % x", got, err, reply)
	}
}

// SyncTest2: home E8EAAB12, node 1 -> 2, Basic Set on/off; the second frame skips a nonce
// (sequence 0x64 then 0x66), which the receiver must catch up with.
func TestZTCSyncTest2SkippedNonce(t *testing.T) {
	e := ztcReceiver(t, 0xE8EAAB12, 2, 1, ztcHex(t, "52 5B 5A 65 18 6E 42 6A 0A 23 2B F2 9C 62 08 DD"), func(e *Engine) {
		e.SetNetworkKey(AccessControl, false, ztcKey(t, "C2 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00"))
		e.SetGranted(1, AccessControl)
	})
	ztcOpen(t, e, 1, ztcHex(t, "9F 03 64 01 12 41 74 BE D5 AB 72 05 0F C0 87 99 D2 60 47 ED 07 2F 6D 54 8D 46 99 7B EC E6 6F 5C 0D"), "20 01 FF")
	ztcOpen(t, e, 1, ztcHex(t, "9F 03 66 00 51 14 F9 F9 08 D7 27 4F AE AD F7"), "20 01 00")
}

// SyncTest3: home F936C2FE, node 1 -> 4 Version Get, node 4 -> 1 Version Report on the
// same SPAN.
func TestZTCSyncTest3Reply(t *testing.T) {
	e := ztcReceiver(t, 0xF936C2FE, 4, 1, ztcHex(t, "74 26 F3 F4 32 32 B7 FA AB 0B 0B A2 E4 6C 50 B5"), func(e *Engine) {
		e.SetNetworkKey(Unauthenticated, false, ztcKey(t, "C0 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00"))
		e.SetGranted(1, Unauthenticated)
	})
	ztcOpen(t, e, 1, ztcHex(t, "9F 03 69 01 12 41 75 0B C7 D6 C5 28 F7 D6 01 82 E3 87 FD C0 B9 57 5B F0 CF EF 06 0D FB 30 80 AB"), "86 11")
	reply := ztcHex(t, "9F 03 EA 00 2C 6E 6C F6 64 ED 14 76 E4 CA E6 7E 59 24 51 19 02")
	e.peers[1].seq = reply[2] - 1
	got, err := e.Encapsulate(1, ztcHex(t, "86 12 03 07 0E 0A 0E 01 00"))
	if err != nil || !bytes.Equal(got, reply) {
		t.Fatalf("reply % x (%v), sniffed % x", got, err, reply)
	}
}
