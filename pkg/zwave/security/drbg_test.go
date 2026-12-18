package security

import (
	"bytes"
	"testing"
)

// NIST CAVP drbgvectors_no_reseed.zip, CTR_DRBG.rsp, [AES-128 no df],
// PredictionResistance = False, AdditionalInputLen = 0, ReturnedBitsLen = 512:
// instantiate, generate 64 bytes, generate 64 bytes; the second output is returned.
var cavpNoDF = []struct {
	name, entropy, pers, returned string
}{
	{
		"no personalization, COUNT 0",
		"ce50f33da5d4c1d3d4004eb35244b7f2cd7f2e5076fbf6780a7ff634b249a5fc",
		"",
		"6545c0529d372443b392ceb3ae3a99a30f963eaf313280f1d1a1e87f9db373d361e75d18018266499cccd64d9bbb8de0185f213383080faddec46bae1f784e5a",
	},
	{
		"no personalization, COUNT 1",
		"a385f70a4d450321dfd18d8379ef8e7736fee5fbf0a0aea53b76696094e8aa93",
		"",
		"1a062553ab60457ed1f1c52f5aca5a3be564a27545358c112ed92c6eae2cb7597cfcc2e0a5dd81c5bfecc941da5e8152a9010d4845170734676c8c1b6b3073a5",
	},
	{
		"personalization 256 bits, COUNT 0",
		"cee23de86a69c7ef57f6e1e12bd16e35e51624226fa19597bf93ec476a44b0f2",
		"a2ef16f226ea324f23abd59d5e3c660561c25e73638fe21c87566e86a9e04c3e",
		"2a76d71b329f449c98dc08fff1d205a2fbd9e4ade120c7611c225c984eac8531288dd3049f3dc3bb3671501ab8fbf9ad49c86cce307653bd8caf29cb0cf07764",
	},
	{
		"personalization 256 bits, COUNT 1",
		"b09eb4a82a39066ec945bb7c6aef6a0682a62c3e674bd900297d4271a5f25b49",
		"a3b768adcfe76d61c972d900da8dffeeb2a42e740247aa719ed1c924d2d10bd4",
		"5a1c26803f3ffd4daf32042fdcc32c3812bb5ef13bc208cef82ea047d2890a6f5dcecf32bcc32a2585775ac5e1ffaa8de00664c54fe00a7674b985619e953c3a",
	},
}

func TestCTRDRBGCAVP(t *testing.T) {
	for _, v := range cavpNoDF {
		d, err := NewCTRDRBG(unhex(t, v.entropy), unhex(t, v.pers))
		if err != nil {
			t.Fatal(err)
		}
		out := make([]byte, 64)
		d.Generate(out)
		d.Generate(out)
		if want := unhex(t, v.returned); !bytes.Equal(out, want) {
			t.Errorf("%s: got %x, want %x", v.name, out, want)
		}
	}
}

func TestCTRDRBGInputs(t *testing.T) {
	if _, err := NewCTRDRBG(make([]byte, 31), nil); err == nil {
		t.Error("31-byte entropy accepted")
	}
	if _, err := NewCTRDRBG(make([]byte, 32), make([]byte, 33)); err == nil {
		t.Error("33-byte personalization string accepted")
	}
	// A short personalization string is zero-padded.
	a, _ := NewCTRDRBG(make([]byte, 32), []byte{1, 2})
	b, _ := NewCTRDRBG(append([]byte{1, 2}, make([]byte, 30)...), nil)
	x, y := make([]byte, 20), make([]byte, 20)
	a.Generate(x)
	b.Generate(y)
	if !bytes.Equal(x, y) {
		t.Error("short personalization string not zero-padded")
	}
}

func TestIncrCarries(t *testing.T) {
	v := [16]byte{0: 0x01, 14: 0xff, 15: 0xff}
	incr(&v)
	if v != [16]byte{0: 0x01, 13: 0x01} {
		t.Errorf("incr = %x", v)
	}
	all := [16]byte{}
	for i := range all {
		all[i] = 0xff
	}
	incr(&all)
	if all != [16]byte{} {
		t.Errorf("incr did not wrap: %x", all)
	}
}
