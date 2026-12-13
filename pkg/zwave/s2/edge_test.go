package s2

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

// A retransmitted Nonce Get (same sequence number) is not answered again: a second Nonce
// Report would replace the entropy input the peer already sealed its frame with.
func TestDuplicateNonceGetIgnored(t *testing.T) {
	ctrl, dev := pair(t, 5, Unauthenticated)
	get := NonceGet{Seq: 40}
	rep, err := ctrl.AnswerNonceGet(5, get)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AnswerNonceGet(5, get); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("repeated Nonce Get: %v", err)
	}
	dev.HandleNonceReport(1, mustNonce(t, rep))
	f, _ := dev.Encapsulate(1, []byte{0x25, 0x03, 0xFF})
	if m, err := ctrl.Decapsulate(5, f, false); err != nil || m.Command[2] != 0xFF {
		t.Fatalf("frame after a repeated Nonce Get: %v", err)
	}
	if _, err := ctrl.AnswerNonceGet(5, NonceGet{Seq: f[2] + 1}); err != nil {
		t.Fatalf("next Nonce Get: %v", err)
	}
}

// A repeated Nonce Report changes nothing: the SPAN opened on the first one stays.
func TestDuplicateNonceReportIgnored(t *testing.T) {
	ctrl, dev := pair(t, 5, Unauthenticated)
	rep, _ := dev.NonceReport(1)
	r := mustNonce(t, rep)
	if err := ctrl.HandleNonceReport(5, r); err != nil {
		t.Fatal(err)
	}
	f, _ := ctrl.Encapsulate(5, []byte{0x25, 0x01, 0xFF})
	if err := ctrl.HandleNonceReport(5, r); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("repeated Nonce Report: %v", err)
	}
	g, err := ctrl.Encapsulate(5, []byte{0x25, 0x02})
	if err != nil || g[3]&0x01 != 0 {
		t.Fatalf("repeated Nonce Report restarted the SPAN: % x %v", g, err)
	}
	for _, frame := range [][]byte{f, g} {
		if _, err := dev.Decapsulate(1, frame, false); err != nil {
			t.Fatal(err)
		}
	}
}

// Extension chains a peer controls end without a loop or a panic: zero-length entries
// with "more to follow" and a 255-byte non-critical extension.
func TestExtensionChainsEnd(t *testing.T) {
	long := append([]byte{255, 0x05}, bytes.Repeat([]byte{0xAB}, 253)...)
	zeros := bytes.Repeat([]byte{2, 0x85}, 100) // empty, non-critical, more to follow
	cases := map[string]struct {
		ext   []byte
		ok    bool
		count int
	}{
		"zero length, more":    {[]byte{0, 0x80, 0, 0x80}, false, 0},
		"one byte, more":       {[]byte{1, 0x80, 1, 0x80}, false, 0},
		"empty entries, more":  {zeros, false, 0}, // the chain never ends inside the frame
		"empty entries, end":   {append(append([]byte(nil), zeros...), 2, 0x05), true, 0},
		"255 bytes":            {long, true, 0},
		"255 bytes, then mgrp": {append(append([]byte{255, 0x85}, long[2:]...), 3, 0x43, 7), true, 1},
	}
	for name, c := range cases {
		done := make(chan struct{})
		var exts []Extension
		var err error
		go func() {
			defer close(done)
			exts, _, err = parseExtensions(c.ext, len(c.ext), false)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: parser did not return", name)
		}
		if (err == nil) != c.ok || len(exts) != c.count {
			t.Errorf("%s: %d extensions, %v", name, len(exts), err)
		}
	}
	// whole frames: rejected or accepted, never a panic
	ctrl, dev := pair(t, 5, Unauthenticated)
	handshake(t, dev, ctrl, 5, 1)
	for name, c := range cases {
		frame := append([]byte{CC, CmdMessageEncapsulation, 9, 0x01}, c.ext...)
		frame = append(frame, make([]byte, 8)...)
		if _, err := ctrl.Decapsulate(5, frame, false); err == nil {
			t.Errorf("%s: forged frame accepted", name)
		}
		if _, err := ctrl.Decapsulate(5, frame, true); err == nil {
			t.Errorf("%s: forged multicast accepted", name)
		}
	}
}
