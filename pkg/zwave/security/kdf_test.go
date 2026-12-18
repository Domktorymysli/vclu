package security

import (
	"bytes"
	"testing"
)

// No published test vector for the CKDF functions was found; these tests check
// the construction step by step and that both bootstrapping sides agree.

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func rep(b byte, n int) []byte { return bytes.Repeat([]byte{b}, n) }

func TestNetworkKeyExpandStructure(t *testing.T) {
	nk := key(t, "000102030405060708090a0b0c0d0e0f")
	dk := NetworkKeyExpand(nk)
	t1 := CMAC(nk, cat(rep(0x55, 15), []byte{1}))
	t2 := CMAC(nk, cat(t1[:], rep(0x55, 15), []byte{2}))
	t3 := CMAC(nk, cat(t2[:], rep(0x55, 15), []byte{3}))
	t4 := CMAC(nk, cat(t3[:], rep(0x55, 15), []byte{4}))
	if dk.CCM != Key(t1) || dk.MPAN != Key(t4) {
		t.Error("CCM or MPAN key differs from T1/T4")
	}
	if !bytes.Equal(dk.Personalization[:], cat(t2[:], t3[:])) {
		t.Error("personalization string differs from T2|T3")
	}
	if NetworkKeyExpand(Key{1}) == dk {
		t.Error("different network keys expand to the same keys")
	}
}

func TestTempKeysBothSidesAgree(t *testing.T) {
	including, joining := priv(t, alicePriv), priv(t, bobPriv)
	incPub, joinPub := including.PublicKey(), joining.PublicKey()

	s1, _ := including.SharedSecret(joinPub)
	s2, _ := joining.SharedSecret(incPub)
	prk1 := TempExtract(s1, incPub, joinPub)
	prk2 := TempExtract(s2, incPub, joinPub)
	if prk1 != prk2 {
		t.Fatal("sides derive different PRKs")
	}
	want := CMAC(Key(rep(0x33, 16)), cat(s1[:], incPub[:], joinPub[:]))
	if prk1 != Key(want) {
		t.Fatal("PRK is not CMAC(ConstantPRK, secret | pubA | pubB)")
	}
	if TempExtract(s1, joinPub, incPub) == prk1 {
		t.Fatal("public key order does not matter")
	}

	tk := TempExpand(prk1)
	t1 := CMAC(prk1, cat(rep(0x88, 15), []byte{1}))
	t2 := CMAC(prk1, cat(t1[:], rep(0x88, 15), []byte{2}))
	t3 := CMAC(prk1, cat(t2[:], rep(0x88, 15), []byte{3}))
	if tk.CCM != Key(t1) || !bytes.Equal(tk.Personalization[:], cat(t2[:], t3[:])) || tk.MPAN != (Key{}) {
		t.Fatal("TempExpand does not follow T1, T2|T3")
	}

	// The temporary keys carry a KEX frame from one side to the other.
	nonce := make([]byte, NonceSize)
	ct := NewCCM(tk.CCM).Seal(nil, nonce, []byte{0x9f, 0x05}, []byte{1})
	if _, err := NewCCM(TempExpand(prk2).CCM).Open(nil, nonce, ct, []byte{1}); err != nil {
		t.Fatal(err)
	}
}

func TestMixEntropyStructure(t *testing.T) {
	sei, rei := seq(0, 15), seq(16, 31)
	prk := CMAC(Key(rep(0x26, 16)), cat(sei, rei))
	t1 := CMAC(prk, cat(rep(0x88, 15), []byte{0}, rep(0x88, 15), []byte{1}))
	t2 := CMAC(prk, cat(t1[:], rep(0x88, 15), []byte{2}))
	mei := mixEntropy(sei, rei)
	if !bytes.Equal(mei[:], cat(t1[:], t2[:])) {
		t.Fatal("MEI is not T1|T2")
	}
	if mixEntropy(rei, sei) == mei {
		t.Fatal("EI order does not matter")
	}
}
