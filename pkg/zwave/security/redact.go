package security

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
)

const redacted = "[redacted]"

var errNoJSON = errors.New("security: key material is not JSON-encodable; persist it explicitly")

// Key is a 16-byte AES-128 key (network key, CCM key, MPAN key, PRK).
type Key [16]byte

// SharedSecret is an X25519 shared secret.
type SharedSecret [32]byte

// PersonalizationString is the 32-byte CTR_DRBG personalization string derived from a key.
type PersonalizationString [32]byte

func (Key) Format(f fmt.State, _ rune)                   { io.WriteString(f, redacted) }
func (SharedSecret) Format(f fmt.State, _ rune)          { io.WriteString(f, redacted) }
func (PersonalizationString) Format(f fmt.State, _ rune) { io.WriteString(f, redacted) }
func (*PrivateKey) Format(f fmt.State, _ rune)           { io.WriteString(f, redacted) }
func (*CTRDRBG) Format(f fmt.State, _ rune)              { io.WriteString(f, redacted) }
func (*SPAN) Format(f fmt.State, _ rune)                 { io.WriteString(f, redacted) }

func (Key) LogValue() slog.Value                   { return slog.StringValue(redacted) }
func (SharedSecret) LogValue() slog.Value          { return slog.StringValue(redacted) }
func (PersonalizationString) LogValue() slog.Value { return slog.StringValue(redacted) }
func (*PrivateKey) LogValue() slog.Value           { return slog.StringValue(redacted) }

func (Key) MarshalJSON() ([]byte, error)                   { return nil, errNoJSON }
func (SharedSecret) MarshalJSON() ([]byte, error)          { return nil, errNoJSON }
func (PersonalizationString) MarshalJSON() ([]byte, error) { return nil, errNoJSON }
func (*PrivateKey) MarshalJSON() ([]byte, error)           { return nil, errNoJSON }
