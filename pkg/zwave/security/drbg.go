package security

import (
	"crypto/cipher"
	"errors"
)

// Sizes of CTR_DRBG AES-128 without a derivation function (SP 800-90A, 10.2.1).
const (
	SeedSize        = 32
	maxGenerateSize = 1 << 16 // 2^19 bits per request
)

// CTRDRBG is CTR_DRBG with AES-128, no derivation function, no prediction
// resistance and no additional input, as S2 uses it. Not safe for concurrent use.
// The reseed counter is not tracked: S2 re-instantiates long before 2^48 requests.
type CTRDRBG struct {
	key Key
	v   [16]byte
	b   cipher.Block
}

// NewCTRDRBG instantiates the DRBG from 32 bytes of entropy and an optional
// personalization string of at most 32 bytes (SP 800-90A, 10.2.1.3.1).
func NewCTRDRBG(entropy, personalization []byte) (*CTRDRBG, error) {
	if len(entropy) != SeedSize {
		return nil, errors.New("security: CTR_DRBG entropy must be 32 bytes")
	}
	if len(personalization) > SeedSize {
		return nil, errors.New("security: CTR_DRBG personalization string longer than 32 bytes")
	}
	var seed [SeedSize]byte
	copy(seed[:], entropy)
	for i, p := range personalization {
		seed[i] ^= p
	}
	d := &CTRDRBG{}
	d.b = newBlock(d.key)
	d.Update(seed[:])
	clear(seed[:])
	return d, nil
}

// Update runs CTR_DRBG_Update with provided data of 32 bytes, or zeros when nil.
// It panics on any other length.
func (d *CTRDRBG) Update(provided []byte) {
	if provided != nil && len(provided) != SeedSize {
		panic("security: CTR_DRBG update data must be 32 bytes")
	}
	var temp [SeedSize]byte
	for i := 0; i < SeedSize; i += 16 {
		incr(&d.v)
		d.b.Encrypt(temp[i:i+16], d.v[:])
	}
	for i, p := range provided {
		temp[i] ^= p
	}
	copy(d.key[:], temp[:16])
	copy(d.v[:], temp[16:])
	clear(temp[:])
	d.b = newBlock(d.key)
}

// Generate fills out with pseudorandom bytes (SP 800-90A, 10.2.1.5.1, no additional
// input). It panics when out is longer than 65536 bytes.
func (d *CTRDRBG) Generate(out []byte) {
	if len(out) > maxGenerateSize {
		panic("security: CTR_DRBG request too long")
	}
	var blk [16]byte
	for i := 0; i < len(out); i += 16 {
		incr(&d.v)
		d.b.Encrypt(blk[:], d.v[:])
		copy(out[i:], blk[:])
	}
	clear(blk[:])
	d.Update(nil)
}

// incr adds 1 to v as a 128-bit big-endian integer.
func incr(v *[16]byte) {
	for i := 15; i >= 0; i-- {
		v[i]++
		if v[i] != 0 {
			return
		}
	}
}
