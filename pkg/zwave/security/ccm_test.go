package security

import (
	"bytes"
	"testing"
)

// RFC 3610, section 8, packet vectors #1-#4: 13-byte nonce, M = 8, as S2 uses.
var rfc3610 = []struct {
	nonce    string
	aadLen   int
	inputEnd byte
	output   string // ciphertext | tag, after the cleartext header
}{
	{"00000003020100a0a1a2a3a4a5", 8, 0x1e, "588c979a61c663d2f066d0c2c0f989806d5f6b61dac38417e8d12cfdf926e0"},
	{"00000004030201a0a1a2a3a4a5", 8, 0x1f, "72c91a36e135f8cf291ca894085c87e3cc15c439c9e43a3ba091d56e10400916"},
	{"00000005040302a0a1a2a3a4a5", 8, 0x20, "51b1e5f44a197d1da46b0f8e2d282ae871e838bb64da8596574adaa76fbd9fb0c5"},
	{"00000006050403a0a1a2a3a4a5", 12, 0x1e, "a28c6865939a9a79faaa5c4c2a9d4a91cdac8c96c861b9c9e61ef1"},
}

func TestCCMRFC3610(t *testing.T) {
	aead := NewCCM(key(t, "c0c1c2c3c4c5c6c7c8c9cacbcccdcecf"))
	for i, v := range rfc3610 {
		packet := seq(0, v.inputEnd)
		aad, pt := packet[:v.aadLen], packet[v.aadLen:]
		nonce := unhex(t, v.nonce)
		want := unhex(t, v.output)

		got := aead.Seal(nil, nonce, pt, aad)
		if !bytes.Equal(got, want) {
			t.Errorf("vector #%d: Seal = %x, want %x", i+1, got, want)
		}
		plain, err := aead.Open(nil, nonce, want, aad)
		if err != nil || !bytes.Equal(plain, pt) {
			t.Errorf("vector #%d: Open = %x, %v", i+1, plain, err)
		}
	}
}

func TestCCMRoundTripAndTamper(t *testing.T) {
	k, err := GenerateNetworkKey()
	if err != nil {
		t.Fatal(err)
	}
	aead := NewCCM(k)
	nonce := seq(1, 13)
	aad := []byte{0x01, 0x02, 0xde, 0xad, 0xbe, 0xef, 0x00, 0x10, 0x9f, 0x03}
	pt := []byte{0x25, 0x01, 0xff}

	ct := aead.Seal([]byte("prefix"), nonce, pt, aad)
	if string(ct[:6]) != "prefix" || len(ct) != 6+len(pt)+TagSize {
		t.Fatalf("Seal did not append to dst: %x", ct)
	}
	ct = ct[6:]
	got, err := aead.Open(nil, nonce, ct, aad)
	if err != nil || !bytes.Equal(got, pt) {
		t.Fatalf("Open = %x, %v", got, err)
	}

	for i := range len(ct) * 8 {
		bad := bytes.Clone(ct)
		bad[i/8] ^= 1 << (i % 8)
		if p, err := aead.Open(nil, nonce, bad, aad); err == nil || p != nil {
			t.Fatalf("Open accepted ciphertext with bit %d flipped", i)
		}
	}
	for i := range len(aad) * 8 {
		bad := bytes.Clone(aad)
		bad[i/8] ^= 1 << (i % 8)
		if _, err := aead.Open(nil, nonce, ct, bad); err == nil {
			t.Fatalf("Open accepted AAD with bit %d flipped", i)
		}
	}
	badNonce := bytes.Clone(nonce)
	badNonce[12] ^= 1
	if _, err := aead.Open(nil, badNonce, ct, aad); err == nil {
		t.Fatal("Open accepted a different nonce")
	}
	if _, err := aead.Open(nil, nonce, ct[:TagSize-1], aad); err == nil {
		t.Fatal("Open accepted a message shorter than the tag")
	}
	if _, err := aead.Open(nil, nonce, ct, nil); err == nil {
		t.Fatal("Open accepted a missing AAD")
	}
}

func TestCCMEmptyInputs(t *testing.T) {
	aead := NewCCM(Key{1})
	nonce := make([]byte, NonceSize)
	for _, c := range []struct{ pt, aad []byte }{{nil, nil}, {nil, []byte{1}}, {[]byte{1}, nil}} {
		ct := aead.Seal(nil, nonce, c.pt, c.aad)
		got, err := aead.Open(nil, nonce, ct, c.aad)
		if err != nil || !bytes.Equal(got, c.pt) {
			t.Fatalf("round trip %x/%x: %x, %v", c.pt, c.aad, got, err)
		}
	}
}

func TestCCMLongAAD(t *testing.T) {
	aead := NewCCM(Key{2})
	nonce := make([]byte, NonceSize)
	aad := make([]byte, 0xFF00) // needs the 6-byte length encoding
	ct := aead.Seal(nil, nonce, []byte("x"), aad)
	if _, err := aead.Open(nil, nonce, ct, aad); err != nil {
		t.Fatal(err)
	}
	if _, err := aead.Open(nil, nonce, ct, aad[1:]); err == nil {
		t.Fatal("Open accepted a shorter AAD")
	}
}

func TestCCMWrongNoncePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Seal with a 12-byte nonce did not panic")
		}
	}()
	NewCCM(Key{}).Seal(nil, make([]byte, 12), nil, nil)
}
