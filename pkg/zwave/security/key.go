package security

import (
	"crypto/rand"
	"errors"
)

// GenerateNetworkKey returns a fresh random S2 network key.
func GenerateNetworkKey() (Key, error) {
	var k Key
	if _, err := rand.Read(k[:]); err != nil {
		return Key{}, errors.New("security: no randomness for a network key")
	}
	return k, nil
}

// KeyFromBytes builds a Key from 16 stored bytes.
func KeyFromBytes(b []byte) (Key, error) {
	var k Key
	if len(b) != len(k) {
		return Key{}, errors.New("security: a key must be 16 bytes")
	}
	copy(k[:], b)
	return k, nil
}

// Bytes returns a copy of the key for persistence.
func (k Key) Bytes() []byte { return append([]byte(nil), k[:]...) }
