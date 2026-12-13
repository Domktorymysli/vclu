package security

import (
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
	"errors"
)

// CCM parameters used by S2: 13-byte nonce (L = 2), 8-byte tag (M = 8).
const (
	NonceSize = 13
	TagSize   = 8
	maxCCMLen = 1<<16 - 1
)

var errOpen = errors.New("security: message authentication failed")

type ccm struct{ b cipher.Block }

// NewCCM returns AES-128-CCM with S2 parameters. Seal and Open panic on a nonce
// that is not 13 bytes, like the standard library AEADs; Seal also panics on a
// plaintext longer than 65535 bytes.
func NewCCM(key Key) cipher.AEAD { return &ccm{b: newBlock(key)} }

func (*ccm) NonceSize() int { return NonceSize }
func (*ccm) Overhead() int  { return TagSize }

func (c *ccm) Seal(dst, nonce, plaintext, aad []byte) []byte {
	if len(nonce) != NonceSize {
		panic("security: CCM nonce must be 13 bytes")
	}
	if len(plaintext) > maxCCMLen {
		panic("security: CCM plaintext too long")
	}
	tag := c.mac(nonce, plaintext, aad)
	out := make([]byte, len(plaintext)+TagSize)
	c.ctr(out, plaintext, nonce, &tag)
	return append(dst, out...)
}

func (c *ccm) Open(dst, nonce, ciphertext, aad []byte) ([]byte, error) {
	if len(nonce) != NonceSize {
		panic("security: CCM nonce must be 13 bytes")
	}
	if len(ciphertext) < TagSize || len(ciphertext)-TagSize > maxCCMLen {
		return nil, errOpen
	}
	n := len(ciphertext) - TagSize
	var tag [16]byte
	copy(tag[:TagSize], ciphertext[n:])
	plain := make([]byte, n)
	c.ctr(plain, ciphertext[:n], nonce, &tag)
	want := c.mac(nonce, plain, aad)
	if subtle.ConstantTimeCompare(want[:TagSize], tag[:TagSize]) != 1 {
		clear(plain)
		return nil, errOpen
	}
	return append(dst, plain...), nil
}

// ctr encrypts src into dst[:len(src)] with counters A1.. and XORs tag[:8] with S0,
// writing the result to dst[len(src):] when dst has room for it.
func (c *ccm) ctr(dst, src, nonce []byte, tag *[16]byte) {
	var a, s0 [16]byte
	a[0] = 2 - 1 // L - 1
	copy(a[1:14], nonce)
	c.b.Encrypt(s0[:], a[:])
	for i := 0; i < TagSize; i++ {
		tag[i] ^= s0[i]
	}
	if len(dst) >= len(src)+TagSize {
		copy(dst[len(src):], tag[:TagSize])
	}
	a[15] = 1
	cipher.NewCTR(c.b, a[:]).XORKeyStream(dst[:len(src)], src)
}

// mac computes the CBC-MAC tag T (RFC 3610, 2.2).
func (c *ccm) mac(nonce, plaintext, aad []byte) [16]byte {
	var x [16]byte
	flags := byte((TagSize-2)/2<<3 | (2 - 1))
	if len(aad) > 0 {
		flags |= 0x40
	}
	x[0] = flags
	copy(x[1:14], nonce)
	binary.BigEndian.PutUint16(x[14:], uint16(len(plaintext)))
	c.b.Encrypt(x[:], x[:])

	if len(aad) > 0 {
		var hdr []byte
		if uint64(len(aad)) > 0xFFFFFFFF {
			panic("security: CCM additional data too long")
		}
		if len(aad) < 0xFF00 {
			hdr = binary.BigEndian.AppendUint16(nil, uint16(len(aad)))
		} else {
			hdr = binary.BigEndian.AppendUint32([]byte{0xFF, 0xFE}, uint32(len(aad)))
		}
		c.cbc(&x, append(hdr, aad...))
	}
	c.cbc(&x, plaintext)
	return x
}

// cbc absorbs data into x, zero-padding the last block.
func (c *ccm) cbc(x *[16]byte, data []byte) {
	for len(data) > 0 {
		n := min(16, len(data))
		for i := 0; i < n; i++ {
			x[i] ^= data[i]
		}
		c.b.Encrypt(x[:], x[:])
		data = data[n:]
	}
}
