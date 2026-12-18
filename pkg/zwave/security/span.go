package security

import (
	"crypto/rand"
	"errors"
)

// EntropyInputSize is the size of a sender or receiver entropy input (SEI/REI).
const EntropyInputSize = 16

// GenerateEntropyInput returns a random entropy input for Nonce Report or the SPAN extension.
func GenerateEntropyInput() ([EntropyInputSize]byte, error) {
	var ei [EntropyInputSize]byte
	if _, err := rand.Read(ei[:]); err != nil {
		return ei, errors.New("security: no randomness for an entropy input")
	}
	return ei, nil
}

// SPAN is the Singlecast Pre-Agreed Nonce generator shared by two nodes.
// Not safe for concurrent use.
type SPAN struct{ drbg *CTRDRBG }

// NewSPAN mixes the sender's and receiver's entropy inputs (CKDF-MEI) and
// instantiates the nonce CTR_DRBG with the personalization string of the key in
// use (network or temporary). Both sides pass the EIs in the same order: the EI
// of the node sending the encrypted message first.
func NewSPAN(senderEI, receiverEI []byte, personalization PersonalizationString) (*SPAN, error) {
	if len(senderEI) != EntropyInputSize || len(receiverEI) != EntropyInputSize {
		return nil, errors.New("security: entropy inputs must be 16 bytes")
	}
	mei := mixEntropy(senderEI, receiverEI)
	d, err := NewCTRDRBG(mei[:], personalization[:])
	clear(mei[:])
	if err != nil {
		return nil, err
	}
	return &SPAN{drbg: d}, nil
}

// NextNonce returns the next 13-byte CCM nonce: the first 13 bytes of a 16-byte
// CTR_DRBG output.
func (s *SPAN) NextNonce() [NonceSize]byte {
	var buf [16]byte
	s.drbg.Generate(buf[:])
	var n [NonceSize]byte
	copy(n[:], buf[:NonceSize])
	clear(buf[:])
	return n
}
