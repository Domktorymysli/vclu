package cc

import "fmt"

// Configuration command ids.
const (
	ConfigurationCmdDefaultReset     byte = 0x01
	ConfigurationCmdSet              byte = 0x04
	ConfigurationCmdGet              byte = 0x05
	ConfigurationCmdReport           byte = 0x06
	ConfigurationCmdNameGet          byte = 0x0A
	ConfigurationCmdNameReport       byte = 0x0B
	ConfigurationCmdInfoGet          byte = 0x0C
	ConfigurationCmdInfoReport       byte = 0x0D
	ConfigurationCmdPropertiesGet    byte = 0x0E
	ConfigurationCmdPropertiesReport byte = 0x0F
)

// Parameter formats (Properties Report).
const (
	FormatSigned     byte = 0
	FormatUnsigned   byte = 1
	FormatEnumerated byte = 2
	FormatBitField   byte = 3
)

// ConfigurationReport is a parameter value; Value is signed, Unsigned gives the raw form.
type ConfigurationReport struct {
	Param byte
	Size  int
	Value int64
}

func (ConfigurationReport) CC() byte  { return Configuration }
func (ConfigurationReport) Cmd() byte { return ConfigurationCmdReport }

// Unsigned returns the value read as unsigned (for FormatUnsigned and bit fields).
func (r ConfigurationReport) Unsigned() int64 {
	return r.Value & (1<<(uint(r.Size)*8) - 1)
}

// ConfigurationTextReport is a Name or Info Report. A long text comes in several reports;
// ReportsToFollow counts down to 0 on the last.
type ConfigurationTextReport struct {
	Command         byte // ConfigurationCmdNameReport or ConfigurationCmdInfoReport
	Param           uint16
	ReportsToFollow byte
	Text            string
}

func (ConfigurationTextReport) CC() byte    { return Configuration }
func (r ConfigurationTextReport) Cmd() byte { return r.Command }

// ConfigurationPropertiesReport describes a parameter (v3+, v4 flags when HasV4).
// Size 0 means the parameter does not exist; Next is the next parameter, 0 at the end.
type ConfigurationPropertiesReport struct {
	Param                uint16
	Format               byte
	Size                 int
	Min, Max, Default    int64
	Next                 uint16
	HasV4                bool
	NoBulkSupport        bool
	AlteringCapabilities bool
	ReadOnly             bool
	Advanced             bool
}

func (ConfigurationPropertiesReport) CC() byte  { return Configuration }
func (ConfigurationPropertiesReport) Cmd() byte { return ConfigurationCmdPropertiesReport }

func decodeConfigurationReport(p []byte) (Report, error) {
	if err := need(p, 2); err != nil {
		return nil, err
	}
	size := int(p[1] & 0x07)
	if !validSize(size) {
		return nil, fmt.Errorf("%w: size %d", ErrInvalid, size)
	}
	if err := need(p[2:], size); err != nil {
		return nil, err
	}
	return ConfigurationReport{Param: p[0], Size: size, Value: decodeInt(p[2 : 2+size])}, nil
}

func decodeConfigurationText(c byte) decoder {
	return func(p []byte) (Report, error) {
		if err := need(p, 3); err != nil {
			return nil, err
		}
		return ConfigurationTextReport{Command: c, Param: be16(p), ReportsToFollow: p[2],
			Text: string(p[3:])}, nil
	}
}

func decodeConfigurationProperties(p []byte) (Report, error) {
	if err := need(p, 3); err != nil {
		return nil, err
	}
	r := ConfigurationPropertiesReport{
		Param:  be16(p),
		Format: p[2] >> 3 & 0x07,
		Size:   int(p[2] & 0x07),
	}
	rest := p[3:]
	if r.Size != 0 {
		if !validSize(r.Size) {
			return nil, fmt.Errorf("%w: size %d", ErrInvalid, r.Size)
		}
		if err := need(rest, 3*r.Size); err != nil {
			return nil, err
		}
		read := decodeInt
		if r.Format != FormatSigned {
			read = decodeUint
		}
		r.Min, r.Max, r.Default = read(rest[:r.Size]), read(rest[r.Size:2*r.Size]), read(rest[2*r.Size:3*r.Size])
		rest = rest[3*r.Size:]
	}
	if r.Size == 0 && len(rest) < 2 {
		return r, nil // some devices omit Next for an unassigned parameter
	}
	if err := need(rest, 2); err != nil {
		return nil, fmt.Errorf("next parameter: %w", err)
	}
	r.Next = be16(rest)
	if len(rest) >= 3 {
		r.HasV4 = true
		r.AlteringCapabilities = p[2]&0x80 != 0
		r.ReadOnly = p[2]&0x40 != 0
		r.Advanced = rest[2]&0x01 != 0
		r.NoBulkSupport = rest[2]&0x02 != 0
	}
	return r, nil
}

func init() {
	register(Configuration, map[byte]decoder{
		ConfigurationCmdReport:           decodeConfigurationReport,
		ConfigurationCmdNameReport:       decodeConfigurationText(ConfigurationCmdNameReport),
		ConfigurationCmdInfoReport:       decodeConfigurationText(ConfigurationCmdInfoReport),
		ConfigurationCmdPropertiesReport: decodeConfigurationProperties,
	})
}

// ConfigurationSet sets a parameter of size 1, 2 or 4 bytes. Values in the signed or
// the unsigned range of the size are accepted.
func ConfigurationSet(param byte, value int64, size int) ([]byte, error) {
	v, err := encodeInt(value, size)
	if err != nil {
		return nil, err
	}
	return append(cmd(Configuration, ConfigurationCmdSet, param, byte(size)), v...), nil
}

// ConfigurationSetDefault resets one parameter to its default.
func ConfigurationSetDefault(param byte) []byte {
	return cmd(Configuration, ConfigurationCmdSet, param, 0x80|1, 0x00)
}

func ConfigurationGet(param byte) []byte {
	return cmd(Configuration, ConfigurationCmdGet, param)
}

// ConfigurationDefaultReset resets every parameter (v4+).
func ConfigurationDefaultReset() []byte { return cmd(Configuration, ConfigurationCmdDefaultReset) }

func ConfigurationNameGet(param uint16) []byte {
	return cmd(Configuration, ConfigurationCmdNameGet, byte(param>>8), byte(param))
}

func ConfigurationInfoGet(param uint16) []byte {
	return cmd(Configuration, ConfigurationCmdInfoGet, byte(param>>8), byte(param))
}

func ConfigurationPropertiesGet(param uint16) []byte {
	return cmd(Configuration, ConfigurationCmdPropertiesGet, byte(param>>8), byte(param))
}
