package cc

import "fmt"

// Meter command ids.
const (
	MeterCmdGet             byte = 0x01
	MeterCmdReport          byte = 0x02
	MeterCmdSupportedGet    byte = 0x03
	MeterCmdSupportedReport byte = 0x04
	MeterCmdReset           byte = 0x05
)

// Meter types.
const (
	MeterElectric byte = 0x01
	MeterGas      byte = 0x02
	MeterWater    byte = 0x03
	MeterHeating  byte = 0x04
	MeterCooling  byte = 0x05
)

// Rate types.
const (
	RateUnspecified byte = 0x00
	RateImport      byte = 0x01 // consumed
	RateExport      byte = 0x02 // produced
)

// Meter scales are one number here: 0..6 as sent, 7+n for Scale2 n of v4
// (electric: 7 kVar, 8 kVarh).
const (
	ScaleKWh         = 0
	ScaleKVAh        = 1
	ScaleW           = 2
	ScalePulse       = 3
	ScaleV           = 4
	ScaleA           = 5
	ScalePowerFactor = 6
	ScaleKVar        = 7
	ScaleKVarh       = 8
)

var meterTypeNames = map[byte]string{
	MeterElectric: "electric", MeterGas: "gas", MeterWater: "water",
	MeterHeating: "heating", MeterCooling: "cooling",
}

var meterUnits = map[byte][]string{
	MeterElectric: {"kWh", "kVAh", "W", "pulse", "V", "A", "PF", "kVar", "kVarh"},
	MeterGas:      {"m³", "ft³", "", "pulse"},
	MeterWater:    {"m³", "ft³", "gal", "pulse"},
	MeterHeating:  {"kWh"},
	MeterCooling:  {"kWh"},
}

// MeterTypeName returns "electric", "gas", "water", "heating", "cooling" or "type_0xNN".
func MeterTypeName(t byte) string {
	if n, ok := meterTypeNames[t]; ok {
		return n
	}
	return fmt.Sprintf("type_0x%02X", t)
}

// MeterUnit returns the unit of a meter scale, "" when unknown.
func MeterUnit(t byte, scale int) string {
	u := meterUnits[t]
	if scale >= 0 && scale < len(u) {
		return u[scale]
	}
	return ""
}

// MeterReport is a Meter Report; v1 reports have no rate, delta time or previous value.
type MeterReport struct {
	Type          byte
	RateType      byte
	Scale         int
	Precision     int
	Size          int
	Raw           int64
	Value         float64
	DeltaTime     uint16 // seconds since PreviousValue; 0 when absent
	HasPrevious   bool
	PreviousRaw   int64
	PreviousValue float64
}

func (MeterReport) CC() byte       { return Meter }
func (MeterReport) Cmd() byte      { return MeterCmdReport }
func (r MeterReport) Unit() string { return MeterUnit(r.Type, r.Scale) }

type MeterSupportedReport struct {
	Type     byte
	Reset    bool
	RateType byte
	Scales   []int
}

func (MeterSupportedReport) CC() byte  { return Meter }
func (MeterSupportedReport) Cmd() byte { return MeterCmdSupportedReport }

func decodeMeterReport(p []byte) (Report, error) {
	if err := need(p, 2); err != nil {
		return nil, err
	}
	r := MeterReport{Type: p[0] & 0x1F, RateType: p[0] >> 5 & 0x03}
	prec, scale, size, raw, n, err := decodeLevelValue(p[1:])
	if err != nil {
		return nil, err
	}
	r.Precision, r.Size, r.Raw, r.Value = prec, size, raw, scaled(raw, prec)
	r.Scale = scale | int(p[0]>>7)<<2
	rest := p[1+n:]
	if len(rest) < 2 { // v1
		return r, nil
	}
	r.DeltaTime, rest = be16(rest), rest[2:]
	if r.DeltaTime != 0 {
		if err := need(rest, size); err != nil {
			return nil, fmt.Errorf("previous value: %w", err)
		}
		r.HasPrevious, r.PreviousRaw = true, decodeInt(rest[:size])
		r.PreviousValue = scaled(r.PreviousRaw, prec)
		rest = rest[size:]
	}
	if r.Scale == 7 && len(rest) >= 1 {
		r.Scale += int(rest[0])
	}
	return r, nil
}

func decodeMeterSupported(p []byte) (Report, error) {
	if err := need(p, 2); err != nil {
		return nil, err
	}
	r := MeterSupportedReport{Type: p[0] & 0x1F, RateType: p[0] >> 5 & 0x03, Reset: p[0]&0x80 != 0}
	for _, s := range parseBitmask([]byte{p[1] & 0x7F}, 0) {
		r.Scales = append(r.Scales, int(s))
	}
	if p[1]&0x80 != 0 && len(p) >= 3 { // v4: more scale types
		extra := p[3:]
		if int(p[2]) < len(extra) {
			extra = extra[:p[2]]
		}
		for _, s := range parseBitmask(extra, 0) {
			r.Scales = append(r.Scales, 7+int(s))
		}
	}
	return r, nil
}

func init() {
	register(Meter, map[byte]decoder{
		MeterCmdReport:          decodeMeterReport,
		MeterCmdSupportedReport: decodeMeterSupported,
	})
}

// MeterGet asks for a scale (combined numbering, see ScaleKVar) and rate type (v4+;
// RateUnspecified for any). Older devices ignore the fields they do not know.
func MeterGet(scale int, rate byte) []byte {
	if scale >= 7 {
		return cmd(Meter, MeterCmdGet, rate<<6|7<<3, byte(scale-7))
	}
	return cmd(Meter, MeterCmdGet, rate<<6|byte(scale&0x07)<<3)
}

// MeterGetDefault is the v1 Get without scale.
func MeterGetDefault() []byte   { return cmd(Meter, MeterCmdGet) }
func MeterSupportedGet() []byte { return cmd(Meter, MeterCmdSupportedGet) }

// MeterReset resets all accumulated values (v2+).
func MeterReset() []byte { return cmd(Meter, MeterCmdReset) }
