package security

// CKDF constants of the S2 specification (SDS13783). Values confirmed against
// Z-Wave JS, packages/core/src/crypto/operations.ts (MIT).
var (
	constantPRK   = Key{0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33, 0x33}
	constantNonce = Key{0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26, 0x26}
	constantTE    = fill15(0x88) // CKDF-TempExpand
	constantNK    = fill15(0x55) // CKDF-NetworkKeyExpand
	constantEI    = fill15(0x88) // CKDF-MEI-Expand
)

func fill15(b byte) []byte {
	out := make([]byte, 15)
	for i := range out {
		out[i] = b
	}
	return out
}

// DerivedKeys are the keys expanded from a network key or a temporary PRK.
// MPAN is zero for temporary keys.
type DerivedKeys struct {
	CCM             Key
	Personalization PersonalizationString
	MPAN            Key
}

// NetworkKeyExpand is CKDF-NetworkKeyExpand: network key -> CCM key,
// nonce personalization string and MPAN key.
func NetworkKeyExpand(networkKey Key) DerivedKeys {
	t := expand(networkKey, constantNK, 4)
	var dk DerivedKeys
	dk.CCM = t[0]
	copy(dk.Personalization[:16], t[1][:])
	copy(dk.Personalization[16:], t[2][:])
	dk.MPAN = t[3]
	clear(t)
	return dk
}

// TempExtract is CKDF-TempExtract: PRK = CMAC(ConstantPRK, secret | pubA | pubB),
// where pubA is the including node's public key and pubB the joining node's.
func TempExtract(secret SharedSecret, including, joining PublicKey) Key {
	msg := make([]byte, 0, 96)
	msg = append(msg, secret[:]...)
	msg = append(msg, including[:]...)
	msg = append(msg, joining[:]...)
	prk := Key(CMAC(constantPRK, msg))
	clear(msg)
	return prk
}

// TempExpand is CKDF-TempExpand: PRK -> temporary CCM key and personalization string.
func TempExpand(prk Key) DerivedKeys {
	t := expand(prk, constantTE, 3)
	var dk DerivedKeys
	dk.CCM = t[0]
	copy(dk.Personalization[:16], t[1][:])
	copy(dk.Personalization[16:], t[2][:])
	clear(t)
	return dk
}

// expand computes T(i) = CMAC(key, T(i-1) | constant | i) for i = 1..n, T(0) empty.
func expand(key Key, constant []byte, n int) []Key {
	b := newBlock(key)
	out := make([]Key, n)
	msg := make([]byte, 0, 32)
	for i := 1; i <= n; i++ {
		msg = msg[:0]
		if i > 1 {
			msg = append(msg, out[i-2][:]...)
		}
		msg = append(msg, constant...)
		msg = append(msg, byte(i))
		out[i-1] = cmac(b, msg)
	}
	clear(msg)
	return out
}

// mixEntropy is CKDF-MEI-Extract and CKDF-MEI-Expand: sender and receiver entropy
// inputs -> 32-byte mixed entropy input for the SPAN CTR_DRBG.
func mixEntropy(senderEI, receiverEI []byte) [SeedSize]byte {
	ei := make([]byte, 0, 32)
	ei = append(ei, senderEI...)
	ei = append(ei, receiverEI...)
	prk := Key(CMAC(constantNonce, ei))
	clear(ei)

	b := newBlock(prk)
	msg := make([]byte, 0, 32)
	msg = append(msg, constantEI...)
	msg = append(msg, 0x00)
	msg = append(msg, constantEI...)
	msg = append(msg, 0x01)
	t1 := cmac(b, msg)
	msg = append(append(append(msg[:0], t1[:]...), constantEI...), 0x02)
	t2 := cmac(b, msg)
	clear(msg)

	var mei [SeedSize]byte
	copy(mei[:16], t1[:])
	copy(mei[16:], t2[:])
	return mei
}
