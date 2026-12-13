// Package s2 is the Security 2 protocol layer: the Security 2 command codec and Engine, the
// per-peer state (SPAN table, sequence numbers, MPAN) that encapsulates and decapsulates
// frames. Crypto primitives live in pkg/zwave/security; bootstrapping flows live with their
// callers (the controller in pkg/zwave, the joining node in pkg/zwave/sim).
//
// Byte layouts follow the Z-Wave Transport-Encapsulation Command Class Specification and were
// confirmed against Z-Wave JS (MIT), packages/cc/src/cc/Security2CC.ts and
// packages/cc/src/lib/Security2/Extension.ts; no code was taken over.
package s2

import (
	"errors"

	"github.com/Domktorymysli/vclu/pkg/zwave/security"
)

// CC is the Security 2 command class.
const CC byte = 0x9F

// Command ids.
const (
	CmdNonceGet                byte = 0x01
	CmdNonceReport             byte = 0x02
	CmdMessageEncapsulation    byte = 0x03
	CmdKEXGet                  byte = 0x04
	CmdKEXReport               byte = 0x05
	CmdKEXSet                  byte = 0x06
	CmdKEXFail                 byte = 0x07
	CmdPublicKeyReport         byte = 0x08
	CmdNetworkKeyGet           byte = 0x09
	CmdNetworkKeyReport        byte = 0x0A
	CmdNetworkKeyVerify        byte = 0x0B
	CmdTransferEnd             byte = 0x0C
	CmdCommandsSupportedGet    byte = 0x0D
	CmdCommandsSupportedReport byte = 0x0E
)

// KEX parameters: scheme 1 is bit 1, Curve25519 is bit 0 (bit masks starting at 0).
const (
	KEXScheme1 byte = 0x02
	Curve25519 byte = 0x01
)

// KEX Fail types.
const (
	FailKEXKey    byte = 0x01 // no matching key
	FailKEXScheme byte = 0x02
	FailKEXCurves byte = 0x03
	FailDecrypt   byte = 0x05
	FailCancel    byte = 0x06
	FailAuth      byte = 0x07 // echo does not match
	FailKeyGet    byte = 0x08 // key requested that was not granted
	FailKeyVerify byte = 0x09
	FailKeyReport byte = 0x0A
)

// Class is a set of security classes as in the KEX key bit mask.
type Class byte

const (
	Unauthenticated Class = 0x01
	Authenticated   Class = 0x02
	AccessControl   Class = 0x04
	S0              Class = 0x80 // only seen in requests; never granted here

	// S2 is every S2 class.
	S2 = Unauthenticated | Authenticated | AccessControl
)

// order is the decryption and preference order, highest first.
var order = []Class{AccessControl, Authenticated, Unauthenticated}

// Has reports whether every class of o is in c.
func (c Class) Has(o Class) bool { return o != 0 && c&o == o }

// Highest returns the highest S2 class in c, or 0.
func (c Class) Highest() Class {
	for _, o := range order {
		if c&o != 0 {
			return o
		}
	}
	return 0
}

// List returns the S2 classes of c, highest first.
func (c Class) List() []Class {
	var out []Class
	for _, o := range order {
		if c&o != 0 {
			out = append(out, o)
		}
	}
	return out
}

// Name is the class name used in node state and Lua: "s2_access", ...; "" for none.
func (c Class) Name() string {
	switch c {
	case AccessControl:
		return "s2_access"
	case Authenticated:
		return "s2_authenticated"
	case Unauthenticated:
		return "s2_unauthenticated"
	}
	return ""
}

// Names lists the names of the S2 classes in c, highest first.
func (c Class) Names() []string {
	out := []string{}
	for _, o := range c.List() {
		out = append(out, o.Name())
	}
	return out
}

// ClassFromName parses Name's output.
func ClassFromName(s string) Class {
	for _, o := range order {
		if o.Name() == s {
			return o
		}
	}
	return 0
}

var errShort = errors.New("s2: truncated command")

// Command is one Security 2 command other than Message Encapsulation.
type Command interface {
	Encode() []byte
}

type (
	NonceGet struct{ Seq byte }
	// NonceReport carries the receiver's entropy input when SOS is set.
	NonceReport struct {
		Seq      byte
		SOS, MOS bool
		REI      [security.EntropyInputSize]byte
	}
	KEXGet    struct{}
	KEXReport struct {
		Echo, RequestCSA bool
		Reserved         byte // flag bits 2-7, echoed back unchanged
		Schemes, Curves  byte
		Keys             Class
	}
	KEXSet struct {
		Echo, PermitCSA bool
		Reserved        byte
		Scheme, Curve   byte
		Keys            Class
	}
	KEXFail         struct{ Type byte }
	PublicKeyReport struct {
		Including bool
		Key       security.PublicKey
	}
	NetworkKeyGet    struct{ Class Class }
	NetworkKeyReport struct {
		Class Class
		Key   security.Key // redacts itself
	}
	NetworkKeyVerify        struct{}
	TransferEnd             struct{ KeyVerified, KeyRequestComplete bool }
	CommandsSupportedGet    struct{}
	CommandsSupportedReport struct{ Classes []byte }
)

func flag(b bool, bit byte) byte {
	if b {
		return bit
	}
	return 0
}

func (c NonceGet) Encode() []byte { return []byte{CC, CmdNonceGet, c.Seq} }
func (c NonceReport) Encode() []byte {
	b := []byte{CC, CmdNonceReport, c.Seq, flag(c.SOS, 0x01) | flag(c.MOS, 0x02)}
	if c.SOS {
		b = append(b, c.REI[:]...)
	}
	return b
}
func (KEXGet) Encode() []byte { return []byte{CC, CmdKEXGet} }
func (c KEXReport) Encode() []byte {
	return []byte{CC, CmdKEXReport, c.Reserved&0xFC | flag(c.RequestCSA, 0x02) | flag(c.Echo, 0x01),
		c.Schemes, c.Curves, byte(c.Keys)}
}
func (c KEXSet) Encode() []byte {
	return []byte{CC, CmdKEXSet, c.Reserved&0xFC | flag(c.PermitCSA, 0x02) | flag(c.Echo, 0x01),
		c.Scheme, c.Curve, byte(c.Keys)}
}
func (c KEXFail) Encode() []byte { return []byte{CC, CmdKEXFail, c.Type} }
func (c PublicKeyReport) Encode() []byte {
	return append([]byte{CC, CmdPublicKeyReport, flag(c.Including, 0x01)}, c.Key[:]...)
}
func (c NetworkKeyGet) Encode() []byte { return []byte{CC, CmdNetworkKeyGet, byte(c.Class)} }
func (c NetworkKeyReport) Encode() []byte {
	return append([]byte{CC, CmdNetworkKeyReport, byte(c.Class)}, c.Key[:]...)
}
func (NetworkKeyVerify) Encode() []byte { return []byte{CC, CmdNetworkKeyVerify} }
func (c TransferEnd) Encode() []byte {
	return []byte{CC, CmdTransferEnd, flag(c.KeyVerified, 0x02) | flag(c.KeyRequestComplete, 0x01)}
}
func (CommandsSupportedGet) Encode() []byte { return []byte{CC, CmdCommandsSupportedGet} }
func (c CommandsSupportedReport) Encode() []byte {
	return append([]byte{CC, CmdCommandsSupportedReport}, c.Classes...)
}

// Decode parses a Security 2 command; Message Encapsulation is parsed by Engine.Decapsulate.
func Decode(cmd []byte) (Command, error) {
	if len(cmd) < 2 || cmd[0] != CC {
		return nil, errShort
	}
	p := cmd[2:]
	need := func(n int) error {
		if len(p) < n {
			return errShort
		}
		return nil
	}
	switch cmd[1] {
	case CmdNonceGet:
		if err := need(1); err != nil {
			return nil, err
		}
		return NonceGet{Seq: p[0]}, nil
	case CmdNonceReport:
		if err := need(2); err != nil {
			return nil, err
		}
		r := NonceReport{Seq: p[0], SOS: p[1]&0x01 != 0, MOS: p[1]&0x02 != 0}
		if !r.SOS && !r.MOS {
			return nil, errors.New("s2: nonce report without SOS or MOS")
		}
		if r.SOS {
			if err := need(2 + security.EntropyInputSize); err != nil {
				return nil, err
			}
			copy(r.REI[:], p[2:])
		}
		return r, nil
	case CmdKEXGet:
		return KEXGet{}, nil
	case CmdKEXReport:
		if err := need(4); err != nil {
			return nil, err
		}
		return KEXReport{Echo: p[0]&0x01 != 0, RequestCSA: p[0]&0x02 != 0, Reserved: p[0] & 0xFC,
			Schemes: p[1], Curves: p[2], Keys: Class(p[3])}, nil
	case CmdKEXSet:
		if err := need(4); err != nil {
			return nil, err
		}
		return KEXSet{Echo: p[0]&0x01 != 0, PermitCSA: p[0]&0x02 != 0, Reserved: p[0] & 0xFC,
			Scheme: p[1], Curve: p[2], Keys: Class(p[3])}, nil
	case CmdKEXFail:
		if err := need(1); err != nil {
			return nil, err
		}
		return KEXFail{Type: p[0]}, nil
	case CmdPublicKeyReport:
		if err := need(1 + len(security.PublicKey{})); err != nil {
			return nil, err
		}
		r := PublicKeyReport{Including: p[0]&0x01 != 0}
		copy(r.Key[:], p[1:])
		return r, nil
	case CmdNetworkKeyGet:
		if err := need(1); err != nil {
			return nil, err
		}
		return NetworkKeyGet{Class: Class(p[0])}, nil
	case CmdNetworkKeyReport:
		if err := need(1 + len(security.Key{})); err != nil {
			return nil, err
		}
		r := NetworkKeyReport{Class: Class(p[0])}
		copy(r.Key[:], p[1:])
		return r, nil
	case CmdNetworkKeyVerify:
		return NetworkKeyVerify{}, nil
	case CmdTransferEnd:
		if err := need(1); err != nil {
			return nil, err
		}
		return TransferEnd{KeyVerified: p[0]&0x02 != 0, KeyRequestComplete: p[0]&0x01 != 0}, nil
	case CmdCommandsSupportedGet:
		return CommandsSupportedGet{}, nil
	case CmdCommandsSupportedReport:
		var classes []byte
		for _, c := range p {
			if c == 0xEF { // supported/controlled mark
				break
			}
			classes = append(classes, c)
		}
		return CommandsSupportedReport{Classes: classes}, nil
	}
	return nil, errors.New("s2: unknown command")
}

// MustBePlain reports whether cmd is sent without encapsulation: nonces and the
// unencrypted steps of key exchange.
func MustBePlain(cmd []byte) bool {
	if len(cmd) < 2 || cmd[0] != CC {
		return false
	}
	switch cmd[1] {
	case CmdNonceGet, CmdNonceReport, CmdMessageEncapsulation, CmdKEXGet, CmdKEXReport, CmdKEXSet,
		CmdKEXFail, CmdPublicKeyReport:
		return true
	}
	return false
}

// Extension types.
const (
	ExtSPAN byte = 0x01 // sender's entropy input, unencrypted, critical
	ExtMPAN byte = 0x02 // group id + inner MPAN state, encrypted, critical
	ExtMGRP byte = 0x03 // multicast group id, unencrypted, critical
	ExtMOS  byte = 0x04 // multicast out of sync, unencrypted, not critical
)

// Extension is one Message Encapsulation extension: [length, more|critical|type, data...].
type Extension struct {
	Type     byte
	Critical bool
	Data     []byte
}

// expectedLen is the whole extension length of known types.
var expectedLen = map[byte]int{ExtSPAN: 18, ExtMPAN: 19, ExtMGRP: 3, ExtMOS: 2}

func appendExtensions(b []byte, exts []Extension) []byte {
	for i, e := range exts {
		t := e.Type & 0x3F
		if e.Critical {
			t |= 0x40
		}
		if i < len(exts)-1 {
			t |= 0x80
		}
		b = append(b, byte(2+len(e.Data)), t)
		b = append(b, e.Data...)
	}
	return b
}

// parseExtensions reads a chain of extensions; room is how many bytes it may use.
// Misplaced extensions (encrypted where they must not be, or the reverse) are dropped;
// a malformed chain or an unknown critical extension rejects the frame.
func parseExtensions(b []byte, room int, encrypted bool) ([]Extension, int, error) {
	var out []Extension
	off := 0
	for {
		if room-off < 2 || len(b)-off < 2 {
			return nil, 0, errMalformed
		}
		l := int(b[off])
		if l < 2 || l > room-off {
			return nil, 0, errMalformed
		}
		t := b[off+1]
		e := Extension{Type: t & 0x3F, Critical: t&0x40 != 0, Data: append([]byte(nil), b[off+2:off+l]...)}
		off += l
		want, known := expectedLen[e.Type]
		switch {
		case !known && e.Critical:
			return nil, 0, errMalformed
		case known && l != want:
			return nil, 0, errMalformed
		case !known:
		case (e.Type == ExtMPAN) != encrypted:
		default:
			out = append(out, e)
		}
		if t&0x80 == 0 {
			return out, off, nil
		}
	}
}

func find(exts []Extension, t byte) *Extension {
	for i := range exts {
		if exts[i].Type == t {
			return &exts[i]
		}
	}
	return nil
}
