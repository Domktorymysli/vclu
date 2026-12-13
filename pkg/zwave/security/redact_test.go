package security

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestKeyMaterialRedacted(t *testing.T) {
	k := Key{0xab, 0xcd, 0xef, 0x12}
	p := priv(t, alicePriv)
	s, _ := p.SharedSecret(priv(t, bobPriv).PublicKey())
	dk := NetworkKeyExpand(k)
	d, _ := NewCTRDRBG(bytes.Repeat([]byte{0xab}, 32), nil)
	span, _ := NewSPAN(make([]byte, 16), make([]byte, 16), dk.Personalization)

	values := []any{k, &k, s, dk.Personalization, dk, &dk, p, d, span}
	leaks := []string{"ab", "171", "cd", "4a5d", "74"} // 0xab=171, shared secret starts 4a5d
	for _, v := range values {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%X", "%d", "%q"} {
			out := fmt.Sprintf(verb, v)
			if !strings.Contains(out, redacted) {
				t.Errorf("%T with %s printed %q", v, verb, out)
			}
			for _, l := range leaks {
				if strings.Contains(strings.ToLower(out), l) {
					t.Errorf("%T with %s leaks %q: %q", v, verb, l, out)
				}
			}
		}
	}

	var buf bytes.Buffer
	// without the time: a timestamp such as 14:17:17.1 contains "171"
	noTime := &slog.HandlerOptions{ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey && len(groups) == 0 {
			return slog.Attr{}
		}
		return a
	}}
	for _, h := range []slog.Handler{slog.NewTextHandler(&buf, noTime), slog.NewJSONHandler(&buf, noTime)} {
		slog.New(h).Info("x", "key", k, "secret", s, "priv", p, "pers", dk.Personalization, "derived", dk)
	}
	if out := buf.String(); strings.Contains(out, "171") || strings.Contains(out, "ab,") || strings.Contains(strings.ToLower(out), "abcdef") {
		t.Errorf("slog leaks key material: %s", out)
	}

	for _, v := range []any{k, s, dk.Personalization, dk, p} {
		if out, err := json.Marshal(v); err == nil {
			t.Errorf("json.Marshal(%T) = %s, want an error", v, out)
		}
	}
}

func TestKeyBytesRoundTrip(t *testing.T) {
	k, err := GenerateNetworkKey()
	if err != nil {
		t.Fatal(err)
	}
	if k == (Key{}) {
		t.Fatal("generated an all-zero key")
	}
	k2, err := KeyFromBytes(k.Bytes())
	if err != nil || k2 != k {
		t.Fatal("Bytes/KeyFromBytes round trip failed")
	}
	if _, err := KeyFromBytes(make([]byte, 15)); err == nil {
		t.Fatal("15-byte key accepted")
	}
	b := k.Bytes()
	b[0] ^= 1
	if b[0] == k[0] {
		t.Fatal("Bytes does not copy")
	}
}
