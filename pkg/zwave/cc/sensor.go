package cc

import "fmt"

// Multilevel Sensor command ids.
const (
	SensorCmdSupportedSensorGet    byte = 0x01
	SensorCmdSupportedSensorReport byte = 0x02
	SensorCmdSupportedScaleGet     byte = 0x03
	SensorCmdGet                   byte = 0x04
	SensorCmdReport                byte = 0x05
	SensorCmdSupportedScaleReport  byte = 0x06
)

// Common sensor types.
const (
	SensorAirTemperature byte = 0x01
	SensorGeneralPurpose byte = 0x02
	SensorIlluminance    byte = 0x03 // "Luminance" in older specifications
	SensorPower          byte = 0x04
	SensorHumidity       byte = 0x05
	SensorVoltage        byte = 0x0F
	SensorCurrent        byte = 0x10
	SensorCO2            byte = 0x11
	SensorUltraviolet    byte = 0x1B
)

type sensorType struct {
	name   string
	scales []string // unit per scale
}

var sensorTypes = map[byte]sensorType{
	0x01: {"temperature", []string{"°C", "°F"}},
	0x02: {"general_purpose", []string{"%", ""}},
	0x03: {"illuminance", []string{"%", "lux"}},
	0x04: {"power", []string{"W", "Btu/h"}},
	0x05: {"humidity", []string{"%", "g/m³"}},
	0x06: {"velocity", []string{"m/s", "mph"}},
	0x07: {"direction", []string{"°"}},
	0x08: {"atmospheric_pressure", []string{"kPa", "inHg"}},
	0x09: {"barometric_pressure", []string{"kPa", "inHg"}},
	0x0A: {"solar_radiation", []string{"W/m²"}},
	0x0B: {"dew_point", []string{"°C", "°F"}},
	0x0C: {"rain_rate", []string{"mm/h", "in/h"}},
	0x0D: {"tide_level", []string{"m", "ft"}},
	0x0E: {"weight", []string{"kg", "lb"}},
	0x0F: {"voltage", []string{"V", "mV"}},
	0x10: {"current", []string{"A", "mA"}},
	0x11: {"co2", []string{"ppm"}},
	0x12: {"air_flow", []string{"m³/h", "cfm"}},
	0x13: {"tank_capacity", []string{"l", "m³", "gal"}},
	0x14: {"distance", []string{"m", "cm", "ft"}},
	0x17: {"water_temperature", []string{"°C", "°F"}},
	0x18: {"soil_temperature", []string{"°C", "°F"}},
	0x1B: {"ultraviolet", []string{""}}, // UV index
	0x1E: {"loudness", []string{"dB", "dBA"}},
	0x1F: {"moisture", []string{"%", "m³/m³", "kΩ", "aw"}},
	0x20: {"frequency", []string{"Hz", "kHz"}},
	0x22: {"target_temperature", []string{"°C", "°F"}},
	0x23: {"pm25", []string{"mol/m³", "µg/m³"}},
	0x24: {"formaldehyde", []string{"mol/m³"}},
	0x25: {"radon", []string{"bq/m³", "pCi/L"}},
	0x26: {"methane", []string{"mol/m³"}},
	0x27: {"voc", []string{"mol/m³", "ppm"}},
	0x28: {"co", []string{"mol/m³", "ppm"}},
	0x29: {"soil_humidity", []string{"%"}},
}

var sensorAliases = map[string]byte{"air_temperature": 0x01, "luminance": 0x03, "uv": 0x1B}

// SensorTypeName returns a short lower-case name ("temperature", "illuminance"), or "type_0xNN".
func SensorTypeName(t byte) string {
	if s, ok := sensorTypes[t]; ok {
		return s.name
	}
	return fmt.Sprintf("type_0x%02X", t)
}

// SensorTypeByName is the inverse of SensorTypeName; it also accepts "luminance",
// "air_temperature" and "uv".
func SensorTypeByName(name string) (byte, bool) {
	if t, ok := sensorAliases[name]; ok {
		return t, true
	}
	for t, s := range sensorTypes {
		if s.name == name {
			return t, true
		}
	}
	return 0, false
}

// SensorUnit returns the unit of a sensor scale, "" when unknown or dimensionless.
func SensorUnit(t, scale byte) string {
	s := sensorTypes[t].scales
	if int(scale) < len(s) {
		return s[scale]
	}
	return ""
}

// SensorReport is a Multilevel Sensor Report.
type SensorReport struct {
	Type      byte
	Scale     byte
	Precision int
	Size      int
	Raw       int64 // signed value before precision
	Value     float64
}

func (SensorReport) CC() byte       { return MultilevelSensor }
func (SensorReport) Cmd() byte      { return SensorCmdReport }
func (r SensorReport) Name() string { return SensorTypeName(r.Type) }
func (r SensorReport) Unit() string { return SensorUnit(r.Type, r.Scale) }

type SensorSupportedReport struct{ Types []byte }

func (SensorSupportedReport) CC() byte  { return MultilevelSensor }
func (SensorSupportedReport) Cmd() byte { return SensorCmdSupportedSensorReport }

type SensorSupportedScaleReport struct {
	Type   byte
	Scales []byte
}

func (SensorSupportedScaleReport) CC() byte  { return MultilevelSensor }
func (SensorSupportedScaleReport) Cmd() byte { return SensorCmdSupportedScaleReport }

// decodeLevelValue reads the precision/scale/size byte and the value that follows.
// It returns the number of bytes used.
func decodeLevelValue(p []byte) (precision, scale, size int, raw int64, n int, err error) {
	if err = need(p, 1); err != nil {
		return
	}
	precision, scale, size = int(p[0]>>5), int(p[0]>>3&0x03), int(p[0]&0x07)
	if !validSize(size) {
		err = fmt.Errorf("%w: value size %d", ErrInvalid, size)
		return
	}
	if err = need(p, 1+size); err != nil {
		return
	}
	return precision, scale, size, decodeInt(p[1 : 1+size]), 1 + size, nil
}

func init() {
	register(MultilevelSensor, map[byte]decoder{
		SensorCmdReport: func(p []byte) (Report, error) {
			if err := need(p, 2); err != nil {
				return nil, err
			}
			prec, scale, size, raw, _, err := decodeLevelValue(p[1:])
			if err != nil {
				return nil, err
			}
			return SensorReport{Type: p[0], Scale: byte(scale), Precision: prec, Size: size,
				Raw: raw, Value: scaled(raw, prec)}, nil
		},
		SensorCmdSupportedSensorReport: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			return SensorSupportedReport{Types: parseBitmask(p, 1)}, nil
		},
		SensorCmdSupportedScaleReport: func(p []byte) (Report, error) {
			if err := need(p, 2); err != nil {
				return nil, err
			}
			return SensorSupportedScaleReport{Type: p[0], Scales: parseBitmask([]byte{p[1] & 0x0F}, 0)}, nil
		},
	})
}

// MultilevelSensorGet asks for one sensor type in a scale (v5+; older devices ignore both).
func MultilevelSensorGet(t, scale byte) []byte {
	return cmd(MultilevelSensor, SensorCmdGet, t, (scale&0x03)<<3)
}

// MultilevelSensorGetDefault is the v1-v4 Get without type.
func MultilevelSensorGetDefault() []byte { return cmd(MultilevelSensor, SensorCmdGet) }

func MultilevelSensorSupportedGet() []byte {
	return cmd(MultilevelSensor, SensorCmdSupportedSensorGet)
}

func MultilevelSensorSupportedScaleGet(t byte) []byte {
	return cmd(MultilevelSensor, SensorCmdSupportedScaleGet, t)
}
