// Package cc encodes and decodes Z-Wave command class frames. It does no I/O.
//
// A command is []byte{cc, cmd, payload...}. Decode returns a typed Report for the classes
// listed by Supported and Unknown for everything else. Following the specification's
// forward compatibility rule, bytes appended by later class versions are ignored.
package cc

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Command class identifiers.
const (
	NoOperation              byte = 0x00
	Basic                    byte = 0x20
	ApplicationStatus        byte = 0x22
	BinarySwitch             byte = 0x25
	MultilevelSwitch         byte = 0x26
	AllSwitch                byte = 0x27
	SceneActivation          byte = 0x2B
	SceneActuatorConf        byte = 0x2C
	BinarySensor             byte = 0x30
	MultilevelSensor         byte = 0x31
	Meter                    byte = 0x32
	ColorSwitch              byte = 0x33
	ThermostatMode           byte = 0x40
	ThermostatOperatingState byte = 0x42
	ThermostatSetpoint       byte = 0x43
	ThermostatFanMode        byte = 0x44
	DoorLockLogging          byte = 0x4C
	BarrierOperator          byte = 0x66
	WindowCovering           byte = 0x6A
	TransportService         byte = 0x55
	CRC16Encap               byte = 0x56
	AssociationGroupInfo     byte = 0x59
	DeviceResetLocally       byte = 0x5A
	CentralScene             byte = 0x5B
	ZWavePlusInfo            byte = 0x5E
	MultiChannel             byte = 0x60
	DoorLock                 byte = 0x62
	UserCode                 byte = 0x63
	Supervision              byte = 0x6C
	Configuration            byte = 0x70
	Notification             byte = 0x71
	ManufacturerSpecific     byte = 0x72
	Powerlevel               byte = 0x73
	Inclusion                byte = 0x74
	Protection               byte = 0x75
	NodeNaming               byte = 0x77
	FirmwareUpdateMD         byte = 0x7A
	Battery                  byte = 0x80
	Clock                    byte = 0x81
	WakeUp                   byte = 0x84
	Association              byte = 0x85
	Version                  byte = 0x86
	Indicator                byte = 0x87
	Time                     byte = 0x8A
	MultiChannelAssociation  byte = 0x8E
	MultiCmd                 byte = 0x8F
	Security0                byte = 0x98
	Security2                byte = 0x9F
	SoundSwitch              byte = 0x79
	TimeParameters           byte = 0x8B
	Mark                     byte = 0xEF // separates supported from controlled classes in a list
)

var names = map[byte]string{
	NoOperation: "No Operation", Basic: "Basic", ApplicationStatus: "Application Status",
	BinarySwitch: "Binary Switch", MultilevelSwitch: "Multilevel Switch", AllSwitch: "All Switch",
	SceneActivation: "Scene Activation", SceneActuatorConf: "Scene Actuator Configuration",
	BinarySensor: "Binary Sensor", MultilevelSensor: "Multilevel Sensor", Meter: "Meter",
	ColorSwitch: "Color Switch", ThermostatMode: "Thermostat Mode",
	ThermostatOperatingState: "Thermostat Operating State", ThermostatSetpoint: "Thermostat Setpoint",
	ThermostatFanMode: "Thermostat Fan Mode", DoorLockLogging: "Door Lock Logging",
	BarrierOperator: "Barrier Operator", WindowCovering: "Window Covering",
	TransportService: "Transport Service", CRC16Encap: "CRC-16 Encapsulation",
	AssociationGroupInfo: "Association Group Information", DeviceResetLocally: "Device Reset Locally",
	CentralScene: "Central Scene", ZWavePlusInfo: "Z-Wave Plus Info", MultiChannel: "Multi Channel",
	DoorLock: "Door Lock", UserCode: "User Code", Supervision: "Supervision",
	Configuration: "Configuration", Notification: "Notification",
	ManufacturerSpecific: "Manufacturer Specific", Powerlevel: "Powerlevel", Inclusion: "Inclusion Controller",
	Protection: "Protection", NodeNaming: "Node Naming and Location",
	FirmwareUpdateMD: "Firmware Update Meta Data", Battery: "Battery", Clock: "Clock", WakeUp: "Wake Up",
	Association: "Association", Version: "Version", Indicator: "Indicator", Time: "Time",
	MultiChannelAssociation: "Multi Channel Association", MultiCmd: "Multi Command",
	Security0: "Security 0", Security2: "Security 2", SoundSwitch: "Sound Switch",
	TimeParameters: "Time Parameters",
}

// Name returns a human readable class name for logs, "0xNN" when unknown.
func Name(cc byte) string {
	if n, ok := names[cc]; ok {
		return n
	}
	return fmt.Sprintf("0x%02X", cc)
}

// Report is a decoded command.
type Report interface {
	CC() byte
	Cmd() byte
}

// Unknown is a command this package does not decode. Payload is a copy.
type Unknown struct {
	Class   byte
	Command byte
	Payload []byte
}

func (u Unknown) CC() byte  { return u.Class }
func (u Unknown) Cmd() byte { return u.Command }

// ErrTruncated is wrapped by every error for a frame shorter than its fixed fields.
var ErrTruncated = errors.New("zwave cc: truncated frame")

// ErrInvalid is wrapped for a frame whose fields contradict each other (e.g. a bad size).
var ErrInvalid = errors.New("zwave cc: invalid frame")

type decoder func(p []byte) (Report, error)

// decoders is filled by each class file in init.
var decoders = map[byte]map[byte]decoder{}

func register(cc byte, m map[byte]decoder) { decoders[cc] = m }

// Supports reports whether Decode knows the class.
func Supports(cc byte) bool { _, ok := decoders[cc]; return ok }

// Supported lists the classes Decode knows, sorted.
func Supported() []byte {
	out := make([]byte, 0, len(decoders))
	for k := range decoders {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Unsupported returns the classes of list that Decode does not know.
func Unsupported(list []byte) []byte {
	var out []byte
	for _, c := range list {
		if !Supports(c) {
			out = append(out, c)
		}
	}
	return out
}

// Decode decodes one command. Unknown classes and commands decode to Unknown; an error
// means a known command is too short or malformed.
func Decode(b []byte) (Report, error) {
	if len(b) == 0 {
		return nil, fmt.Errorf("%w: empty", ErrTruncated)
	}
	if len(b) == 1 {
		if Supports(b[0]) {
			return nil, fmt.Errorf("%w: %s without command", ErrTruncated, Name(b[0]))
		}
		return Unknown{Class: b[0]}, nil
	}
	if d, ok := decoders[b[0]][b[1]]; ok {
		r, err := d(b[2:])
		if err != nil {
			return nil, fmt.Errorf("%s 0x%02X: %w", Name(b[0]), b[1], err)
		}
		return r, nil
	}
	return Unknown{Class: b[0], Command: b[1], Payload: clone(b[2:])}, nil
}

// ParseCCList splits a class list (NIF, Multi Channel capability) at the Mark into supported
// and controlled classes. Extended two-byte classes (0xF1..0xFF first byte) are skipped.
func ParseCCList(b []byte) (supported, controlled []byte) {
	dst := &supported
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c == Mark:
			dst = &controlled
		case c >= 0xF1:
			i++
		default:
			*dst = append(*dst, c)
		}
	}
	return supported, controlled
}

func need(p []byte, n int) error {
	if len(p) < n {
		return fmt.Errorf("%w: %d bytes, need %d", ErrTruncated, len(p), n)
	}
	return nil
}

func clone(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return slices.Clone(b)
}

func cmd(cc, c byte, payload ...byte) []byte { return append([]byte{cc, c}, payload...) }

func boolBit(v bool, bit uint) byte {
	if v {
		return 1 << bit
	}
	return 0
}

// parseBitmask returns the numbers of set bits, bit 0 of the first byte being start.
func parseBitmask(b []byte, start int) []byte {
	var out []byte
	for i, v := range b {
		for bit := range 8 {
			if v&(1<<bit) != 0 {
				out = append(out, byte(start+i*8+bit))
			}
		}
	}
	return out
}

func be16(b []byte) uint16 { return uint16(b[0])<<8 | uint16(b[1]) }
func be24(b []byte) uint32 { return uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2]) }

// decodeInt reads a signed big-endian integer of 1, 2 or 4 bytes.
func decodeInt(b []byte) int64 {
	switch len(b) {
	case 1:
		return int64(int8(b[0]))
	case 2:
		return int64(int16(be16(b)))
	case 4:
		return int64(int32(uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])))
	}
	return 0
}

// decodeUint reads an unsigned big-endian integer.
func decodeUint(b []byte) int64 {
	var v int64
	for _, x := range b {
		v = v<<8 | int64(x)
	}
	return v
}

// encodeInt writes v in size bytes (1, 2 or 4). Both the signed and the unsigned range
// of the size are accepted; the bytes are the same two's complement form.
func encodeInt(v int64, size int) ([]byte, error) {
	if size != 1 && size != 2 && size != 4 {
		return nil, fmt.Errorf("%w: size %d, want 1, 2 or 4", ErrInvalid, size)
	}
	bits := uint(size * 8)
	if v < -(1<<(bits-1)) || v > (1<<bits)-1 {
		return nil, fmt.Errorf("%w: value %d does not fit in %d bytes", ErrInvalid, v, size)
	}
	out := make([]byte, size)
	for i := size - 1; i >= 0; i-- {
		out[i] = byte(v)
		v >>= 8
	}
	return out, nil
}

func validSize(s int) bool { return s == 1 || s == 2 || s == 4 }

// scaled divides a raw value by 10^precision.
func scaled(raw int64, precision int) float64 {
	return float64(raw) / math.Pow10(precision)
}
