package security

import (
	"bytes"
	"testing"
)

// RFC 7748, section 6.1.
const (
	alicePriv = "77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a"
	alicePub  = "8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a"
	bobPriv   = "5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb"
	bobPub    = "de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f"
	shared    = "4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742"
)

func priv(t *testing.T, s string) *PrivateKey {
	t.Helper()
	p, err := PrivateKeyFromBytes(unhex(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestX25519RFC7748(t *testing.T) {
	a, b := priv(t, alicePriv), priv(t, bobPriv)
	pa, pb := a.PublicKey(), b.PublicKey()
	if !bytes.Equal(pa[:], unhex(t, alicePub)) || !bytes.Equal(pb[:], unhex(t, bobPub)) {
		t.Fatalf("public keys %x %x", pa, pb)
	}
	s1, err := a.SharedSecret(pb)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := b.SharedSecret(pa)
	if err != nil {
		t.Fatal(err)
	}
	if s1 != s2 || !bytes.Equal(s1[:], unhex(t, shared)) {
		t.Fatal("shared secret does not match RFC 7748")
	}
}

func TestX25519RejectsLowOrder(t *testing.T) {
	p, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SharedSecret(PublicKey{}); err == nil {
		t.Fatal("all-zero public key accepted")
	}
}

func TestDSKAndPIN(t *testing.T) {
	var pub PublicKey
	copy(pub[:], unhex(t, alicePub))
	dsk := pub.DSK()
	if got, want := dsk.String(), "34080-61449-35120-42836-29835-32220-46142-63322"; got != want {
		t.Errorf("DSK = %s, want %s", got, want)
	}
	if dsk.PIN() != 34080 || dsk.PINString() != "34080" {
		t.Errorf("PIN = %d %s", dsk.PIN(), dsk.PINString())
	}
	parsed, err := ParseDSK(dsk.String())
	if err != nil || parsed != dsk {
		t.Errorf("ParseDSK round trip: %v %v", parsed, err)
	}

	small := DSK{0x00, 0x01, 0xff, 0xff}
	if got, want := small.String(), "00001-65535-00000-00000-00000-00000-00000-00000"; got != want {
		t.Errorf("DSK = %s, want %s", got, want)
	}
	if small.PINString() != "00001" {
		t.Errorf("PIN = %s", small.PINString())
	}

	obfuscated := pub
	obfuscated[0], obfuscated[1] = 0, 0
	if obfuscated.WithPIN(34080) != pub {
		t.Error("WithPIN did not restore the public key")
	}
}

func TestParseDSKRejects(t *testing.T) {
	for _, s := range []string{
		"",
		"34080-61449-35120-42836-29835-32220-46142",
		"34080-61449-35120-42836-29835-32220-46142-65536",
		"34080-61449-35120-42836-29835-32220-46142-6332",
		"34080-61449-35120-42836-29835-32220-46142-+6332",
		"34080-61449-35120-42836-29835-32220-46142-63322-",
	} {
		if _, err := ParseDSK(s); err == nil {
			t.Errorf("ParseDSK(%q) accepted", s)
		}
	}
	for _, s := range []string{"6553", "65536", "-1234", "1234a"} {
		if _, err := ParsePIN(s); err == nil {
			t.Errorf("ParsePIN(%q) accepted", s)
		}
	}
}
