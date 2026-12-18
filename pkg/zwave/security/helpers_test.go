package security

import (
	"encoding/hex"
	"strings"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatalf("bad hex %q: %v", s, err)
	}
	return b
}

func key(t *testing.T, s string) Key {
	t.Helper()
	k, err := KeyFromBytes(unhex(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// seq returns the bytes from, from+1, ..., to.
func seq(from, to byte) []byte {
	var b []byte
	for i := int(from); i <= int(to); i++ {
		b = append(b, byte(i))
	}
	return b
}
