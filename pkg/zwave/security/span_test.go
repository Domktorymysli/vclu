package security

import (
	"bytes"
	"testing"
)

func TestSPANBothSidesSameSequence(t *testing.T) {
	sei, err := GenerateEntropyInput()
	if err != nil {
		t.Fatal(err)
	}
	rei, _ := GenerateEntropyInput()
	pers := NetworkKeyExpand(Key{7}).Personalization

	a, err := NewSPAN(sei[:], rei[:], pers)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewSPAN(sei[:], rei[:], pers)
	seen := map[[NonceSize]byte]bool{}
	for i := 0; i < 20; i++ {
		na, nb := a.NextNonce(), b.NextNonce()
		if na != nb {
			t.Fatalf("nonce %d differs", i)
		}
		if seen[na] {
			t.Fatalf("nonce %d repeats", i)
		}
		seen[na] = true
	}

	other, _ := NewSPAN(sei[:], rei[:], NetworkKeyExpand(Key{8}).Personalization)
	fresh, _ := NewSPAN(sei[:], rei[:], pers)
	if other.NextNonce() == fresh.NextNonce() {
		t.Fatal("personalization string does not affect nonces")
	}
}

func TestSPANMatchesDRBG(t *testing.T) {
	sei, rei := seq(0, 15), seq(16, 31)
	pers := TempExpand(Key{3}).Personalization
	mei := mixEntropy(sei, rei)
	d, _ := NewCTRDRBG(mei[:], pers[:])
	s, _ := NewSPAN(sei, rei, pers)
	for i := 0; i < 3; i++ {
		var want [16]byte
		d.Generate(want[:])
		got := s.NextNonce()
		if !bytes.Equal(got[:], want[:NonceSize]) {
			t.Fatalf("nonce %d is not the first 13 bytes of the DRBG output", i)
		}
	}
}

func TestSPANRejectsBadEI(t *testing.T) {
	if _, err := NewSPAN(make([]byte, 15), make([]byte, 16), PersonalizationString{}); err == nil {
		t.Fatal("15-byte EI accepted")
	}
}
