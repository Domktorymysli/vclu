package security

import (
	"bytes"
	"testing"
)

// RFC 4493, section 4.
const rfc4493Key = "2b7e151628aed2a6abf7158809cf4f3c"

func TestCMACSubkeysRFC4493(t *testing.T) {
	k1, k2 := cmacSubkeys(newBlock(key(t, rfc4493Key)))
	if want := unhex(t, "fbeed618357133667c85e08f7236a8de"); !bytes.Equal(k1[:], want) {
		t.Errorf("K1 = %x, want %x", k1, want)
	}
	if want := unhex(t, "f7ddac306ae266ccf90bc11ee46d513b"); !bytes.Equal(k2[:], want) {
		t.Errorf("K2 = %x, want %x", k2, want)
	}
}

func TestCMACRFC4493(t *testing.T) {
	m := "6bc1bee22e409f96e93d7e117393172aae2d8a571e03ac9c9eb76fac45af8e5130c81c46a35ce411e5fbc1191a0a52eff69f2445df4f9b17ad2b417be66c3710"
	cases := []struct {
		name, msg, mac string
	}{
		{"len 0", "", "bb1d6929e95937287fa37d129b756746"},
		{"len 16", m[:32], "070a16b46b4d4144f79bdd9dd04a287c"},
		{"len 40", m[:80], "dfa66747de9ae63030ca32611497c827"},
		{"len 64", m, "51f0bebf7e3b9d92fc49741779363cfe"},
	}
	k := key(t, rfc4493Key)
	for _, c := range cases {
		got := CMAC(k, unhex(t, c.msg))
		if want := unhex(t, c.mac); !bytes.Equal(got[:], want) {
			t.Errorf("%s: CMAC = %x, want %x", c.name, got, want)
		}
	}
}
