package security

import (
	"bytes"
	"testing"
)

// Known answers from Z-Wave Alliance z-wave-tools-core (BSD-3-Clause, Silicon Laboratories),
// Tests/ZWaveTests/Security/SecurityS2UtilsTests.cs at commit
// 2bcd24c886b9a7e40c1ccb0f24b202c01f546ee7. Only the byte values were taken.

const ztcKey = "6dde2cdb6cb2274b8bb4ffeb3f1eb394"

// LoadKeys_CorrectNetworkKey_* (NetworkKeyExpand).
func TestZTCNetworkKeyExpand(t *testing.T) {
	dk := NetworkKeyExpand(key(t, ztcKey))
	if want := unhex(t, "9d6748df1d182fd2e015f4da72ea9061"); !bytes.Equal(dk.CCM[:], want) {
		t.Errorf("CCM key % x, want % x", dk.CCM[:], want)
	}
	want := unhex(t, "240c4cabab584af8fddeddff5378ec05b6cc224ad39f1a3ba34fb1af38972632")
	if !bytes.Equal(dk.Personalization[:], want) {
		t.Errorf("personalization % x, want % x", dk.Personalization[:], want)
	}
	if want := unhex(t, "26f4b89b11f4b3d88ce53b92778b2886"); !bytes.Equal(dk.MPAN[:], want) {
		t.Errorf("MPAN key % x, want % x", dk.MPAN[:], want)
	}
}

// LoadTempKeys_CorrectNetworkKey_* (TempKeyExpand of the same 16 bytes as a PRK).
func TestZTCTempExpand(t *testing.T) {
	dk := TempExpand(key(t, ztcKey))
	if want := unhex(t, "ee8bbc87e01da3b4ca4c60e59b045dc7"); !bytes.Equal(dk.CCM[:], want) {
		t.Errorf("CCM key % x, want % x", dk.CCM[:], want)
	}
	want := unhex(t, "98cc370f0af2aa256688a9331604b423e6be120a3223d398692d5a022527805b")
	if !bytes.Equal(dk.Personalization[:], want) {
		t.Errorf("personalization % x, want % x", dk.Personalization[:], want)
	}
	// TempExpand leaves MPAN zero (unused while bootstrapping); z-wave-tools-core also
	// derives T4, which checks that the chain continues the same way.
	if t4 := expand(key(t, ztcKey), constantTE, 4)[3]; !bytes.Equal(t4[:], unhex(t, "178c576039c87280f37b2bef3e8c6091")) {
		t.Errorf("T4 % x", t4[:])
	}
}

// GenerateNextNonceWithPredefinedState_GeneratedNonceAlwaysTheSame: one CTR_DRBG
// generate from a fixed K and V.
func TestZTCNextNonceFixedState(t *testing.T) {
	k := key(t, "a37e83985c4ffe0b1390dca4dc2965c6")
	for range 2 { // the state is not shared between instances
		d := &CTRDRBG{key: k, b: newBlock(k)}
		copy(d.v[:], unhex(t, "7448663c5500b6375a6be5c9ea430828"))
		var out [16]byte
		d.Generate(out[:])
		if want := unhex(t, "2816f5c0be91224fea11c5d373671df9"); !bytes.Equal(out[:], want) {
			t.Fatalf("nonce % x, want % x", out, want)
		}
	}
}
