package omparser

import "strconv"

// Object classes of the Z-Wave devices behind a CLU Z-Wave (#440), from Object Manager's
// device-interfaces (module_*zwave*, module_fakro_*, ...). Checked against those
// definitions only, not on hardware. A device's module type id is 12 hex digits
// (manufacturer and product) where a TF-Bus module's has at most 8.
const (
	ClassZWaveBinary   ObjectClass = 25 // binary sensor: feature 0 Value (0/1), read only
	ClassZWaveDOUT     ObjectClass = 52 // relay: as a DOUT (set 0, execute 0 Switch, 1 SwitchOn, 2 SwitchOff)
	ClassZWaveDIN      ObjectClass = 53 // input: as a DIN (feature 0, the same events)
	ClassZWaveRoller   ObjectClass = 59 // older roller: execute 0 Up, 1 Down, 3 Stop; State and Position by device (ZWaveRoller)
	ClassZWaveDimmer   ObjectClass = 60 // dimmer: execute 0 Switch, 1 SwitchOn, 2 SwitchOff, 3 Hold
	ClassZWaveRGBW     ObjectClass = 62 // RGBW controller (Fibaro): features 0..3 R, G, B, W by set, no methods
	ClassZWaveConfig   ObjectClass = 64 // a device's settings (registers, node id): not mapped, nothing to control
	ClassZWaveRollerV2 ObjectClass = 69 // roller v2: feature 4 Position, execute 7 SetPosition
	ClassZWaveRGB      ObjectClass = 70 // colour of Grenton's LED v2: LEDRGB's functions, other numbers
	ClassZWaveLED      ObjectClass = 71 // LED: as an LED RGBW channel (execute 0 SetValue 0..255, 3 Switch)

	// ClassUnknown is an object vclu gives no type: a TF-Bus class number on a Z-Wave
	// device (a door sensor's wake-up object is class 24, a roller on TF-Bus) or a Z-Wave
	// class on a TF-Bus module.
	ClassUnknown ObjectClass = -1
)

// zwaveClasses are the Z-Wave classes vclu maps to a proxy.
var zwaveClasses = map[ObjectClass]bool{
	ClassZWaveBinary: true, ClassZWaveDOUT: true, ClassZWaveDIN: true, ClassZWaveRoller: true,
	ClassZWaveDimmer: true, ClassZWaveRollerV2: true, ClassZWaveLED: true,
	ClassZWaveRGBW: true, ClassZWaveRGB: true,
}

// IsZWave tells whether a class is a Z-Wave device's object vclu maps.
func (c ObjectClass) IsZWave() bool {
	return zwaveClasses[c]
}

// isZWaveType tells whether a module's type id, as om.lua writes it (0x...), is a Z-Wave
// device's: more than 8 hex digits.
func isZWaveType(hex string) bool {
	if len(hex) > 2 && (hex[:2] == "0x" || hex[:2] == "0X") {
		hex = hex[2:]
	}
	return len(hex) > 8
}

// A class-59 roller's State is feature 2 on every device of OM's definitions but Grenton's
// own roller on firmware API 0, where it is feature 0 (on API ff feature 0 is the up relay).
const zwaveGrentonRoller int64 = 0x314228000000

// zwaveRollerPosition are the class-59 devices with feature 4 Position and execute 7
// SetPosition (0 = closed .. 100 = open, the position only).
var zwaveRollerPosition = map[int64]bool{
	0x008500070006: true, // Fakro ZWMR24
	0x03710003008d: true, // Aeotec Nano Shutter (Aeotec Ltd)
}

// ZWaveRoller tells a class-59 roller's State feature and whether it has a position, by
// its device. Grenton's roller without its firmware API in om.lua reads feature 0, which
// both of its firmwares have.
func (p *ParsedOM) ZWaveRoller(obj GrentonObject) (state int, position bool) {
	for _, m := range p.Modules {
		if m.ID != obj.ModuleID {
			continue
		}
		if m.ModuleType == zwaveGrentonRoller {
			if api, err := strconv.ParseUint(m.FwAPI, 16, 8); err != nil || api != 0xff {
				return 0, false
			}
		}
		return 2, zwaveRollerPosition[m.ModuleType]
	}
	return 2, false
}

// zwaveDimmerNoRamp are the class-60 devices without feature 3 RampTime and with no ramp
// argument to their methods.
var zwaveDimmerNoRamp = map[int64]bool{
	0x011800030004: true, // TKB Home TZ35D
}

// ZWaveDimmerRamp tells whether a class-60 dimmer's device has a ramp.
func (p *ParsedOM) ZWaveDimmerRamp(obj GrentonObject) bool {
	for _, m := range p.Modules {
		if m.ID == obj.ModuleID {
			return !zwaveDimmerNoRamp[m.ModuleType]
		}
	}
	return true
}
