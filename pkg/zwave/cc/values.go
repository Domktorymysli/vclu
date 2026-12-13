package cc

// Duration is the one-byte duration of Set and Report commands.
// The zero value is "instantly" (Set) or "already at target" (Report).
type Duration struct {
	Seconds int
	Unknown bool // 0xFE in a Report
	Default bool // 0xFF: the device's factory default (Set)
}

var (
	DurationDefault = Duration{Default: true}
	DurationUnknown = Duration{Unknown: true}
)

// Seconds returns a Duration of s seconds.
func Seconds(s int) Duration { return Duration{Seconds: s} }

// Byte encodes d: 0..127 s as is, longer as whole minutes (rounded up, at most 127),
// 0xFF for Default. In a Set, 0xFE means 127 minutes; Unknown also encodes as 0xFE.
func (d Duration) Byte() byte {
	switch {
	case d.Default:
		return 0xFF
	case d.Unknown:
		return 0xFE
	case d.Seconds <= 0:
		return 0
	case d.Seconds <= 127:
		return byte(d.Seconds)
	}
	m := (d.Seconds + 59) / 60
	if m > 127 {
		m = 127
	}
	return byte(0x7F + m)
}

// DecodeDuration decodes a Report duration: 0xFE is Unknown, 0xFF Default.
func DecodeDuration(b byte) Duration {
	switch {
	case b == 0xFF:
		return DurationDefault
	case b == 0xFE:
		return DurationUnknown
	case b <= 0x7F:
		return Duration{Seconds: int(b)}
	}
	return Duration{Seconds: int(b-0x7F) * 60}
}

// Levels of Basic, Binary Switch and Multilevel Switch.
const (
	LevelOff     byte = 0x00
	LevelMax     byte = 0x63 // 99, the highest multilevel value (100 %)
	LevelUnknown byte = 0xFE // Report: current value unknown
	LevelOn      byte = 0xFF // Set: on, or restore the last non-zero level
)

// PercentToLevel maps 0..100 % to a multilevel value 0..99, clamping.
func PercentToLevel(p int) byte {
	switch {
	case p <= 0:
		return 0
	case p >= 99:
		return LevelMax
	}
	return byte(p)
}

// LevelToPercent maps a reported level to 0..100 %; -1 for unknown or reserved values.
func LevelToPercent(l byte) int {
	switch {
	case l == LevelOn, l == LevelMax:
		return 100
	case l < LevelMax:
		return int(l)
	}
	return -1
}

// IsOn reports whether a binary or multilevel value means on.
func IsOn(l byte) bool { return l != LevelOff && l != LevelUnknown }
