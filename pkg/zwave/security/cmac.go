package security

import (
	"crypto/aes"
	"crypto/cipher"
)

// CMAC computes AES-128-CMAC (RFC 4493) of msg under key.
func CMAC(key Key, msg []byte) [16]byte {
	return cmac(newBlock(key), msg)
}

func newBlock(key Key) cipher.Block {
	b, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err) // unreachable: the key is always 16 bytes
	}
	return b
}

// cmacSubkeys derives K1 and K2 (RFC 4493, 2.3).
func cmacSubkeys(b cipher.Block) (k1, k2 [16]byte) {
	var l [16]byte
	b.Encrypt(l[:], l[:])
	k1 = dbl(l)
	k2 = dbl(k1)
	return
}

// dbl multiplies by x in GF(2^128), constant time.
func dbl(in [16]byte) [16]byte {
	var out [16]byte
	msb := in[0] >> 7
	for i := 0; i < 15; i++ {
		out[i] = in[i]<<1 | in[i+1]>>7
	}
	out[15] = in[15]<<1 ^ (0x87 & -msb)
	return out
}

func cmac(b cipher.Block, msg []byte) [16]byte {
	k1, k2 := cmacSubkeys(b)
	n := (len(msg) + 15) / 16
	complete := n > 0 && len(msg)%16 == 0
	if n == 0 {
		n = 1
	}
	var x [16]byte
	for i := 0; i < n-1; i++ {
		for j := 0; j < 16; j++ {
			x[j] ^= msg[i*16+j]
		}
		b.Encrypt(x[:], x[:])
	}
	var last [16]byte
	rest := msg[(n-1)*16:]
	copy(last[:], rest)
	if complete {
		for j := range last {
			last[j] ^= k1[j]
		}
	} else {
		last[len(rest)] = 0x80
		for j := range last {
			last[j] ^= k2[j]
		}
	}
	for j := range x {
		x[j] ^= last[j]
	}
	b.Encrypt(x[:], x[:])
	return x
}
