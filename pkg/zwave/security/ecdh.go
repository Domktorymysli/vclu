package security

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/curve25519"
)

// PublicKey is an X25519 public key as sent in KEX Public Key Report.
type PublicKey [32]byte

// PrivateKey is an X25519 private key.
type PrivateKey struct{ k [32]byte }

var errECDH = errors.New("security: invalid X25519 public key")

// GenerateKeyPair returns a fresh X25519 key pair.
func GenerateKeyPair() (*PrivateKey, PublicKey, error) {
	var p PrivateKey
	if _, err := rand.Read(p.k[:]); err != nil {
		return nil, PublicKey{}, errors.New("security: no randomness for a key pair")
	}
	return &p, p.PublicKey(), nil
}

// PrivateKeyFromBytes builds a private key from 32 stored bytes.
func PrivateKeyFromBytes(b []byte) (*PrivateKey, error) {
	var p PrivateKey
	if len(b) != len(p.k) {
		return nil, errors.New("security: a private key must be 32 bytes")
	}
	copy(p.k[:], b)
	return &p, nil
}

// PublicKey returns the public key of p.
func (p *PrivateKey) PublicKey() PublicKey {
	var pub PublicKey
	out, err := curve25519.X25519(p.k[:], curve25519.Basepoint)
	if err != nil {
		panic(err) // unreachable: the base point is not low order
	}
	copy(pub[:], out)
	return pub
}

// SharedSecret computes X25519(p, peer). Low-order peer keys are rejected.
func (p *PrivateKey) SharedSecret(peer PublicKey) (SharedSecret, error) {
	out, err := curve25519.X25519(p.k[:], peer[:])
	if err != nil {
		return SharedSecret{}, errECDH
	}
	var s SharedSecret
	copy(s[:], out)
	clear(out)
	return s, nil
}

// DSK is the Device Specific Key: the first 16 bytes of a node's public key.
type DSK [16]byte

// DSK returns the first 16 bytes of the public key.
func (p PublicKey) DSK() DSK {
	var d DSK
	copy(d[:], p[:16])
	return d
}

// WithPIN returns p with its first two bytes set to pin, restoring a public key
// that was sent obfuscated during authenticated bootstrapping.
func (p PublicKey) WithPIN(pin uint16) PublicKey {
	p[0], p[1] = byte(pin>>8), byte(pin)
	return p
}

// String formats the DSK as eight five-digit groups, "12345-01234-...".
func (d DSK) String() string {
	var sb strings.Builder
	for i := 0; i < 16; i += 2 {
		if i > 0 {
			sb.WriteByte('-')
		}
		fmt.Fprintf(&sb, "%05d", uint16(d[i])<<8|uint16(d[i+1]))
	}
	return sb.String()
}

// PIN is the first group of the DSK, the number printed as the device PIN.
func (d DSK) PIN() uint16 { return uint16(d[0])<<8 | uint16(d[1]) }

// PINString is PIN as five digits.
func (d DSK) PINString() string { return fmt.Sprintf("%05d", d.PIN()) }

// ParsePIN parses a five-digit PIN (00000-65535).
func ParsePIN(s string) (uint16, error) {
	if len(s) != 5 {
		return 0, errors.New("security: a PIN must be five digits")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("security: a PIN must be five digits")
		}
	}
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0, errors.New("security: a PIN must be at most 65535")
	}
	return uint16(n), nil
}

// ParseDSK parses the "12345-...-12345" form of a DSK.
func ParseDSK(s string) (DSK, error) {
	parts := strings.Split(s, "-")
	if len(parts) != 8 {
		return DSK{}, errors.New("security: a DSK must be eight groups of five digits")
	}
	var d DSK
	for i, part := range parts {
		n, err := ParsePIN(part)
		if err != nil {
			return DSK{}, errors.New("security: a DSK must be eight groups of five digits, each at most 65535")
		}
		d[2*i], d[2*i+1] = byte(n>>8), byte(n)
	}
	return d, nil
}
