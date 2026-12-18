package sim

import (
	"encoding/binary"
	"sync"
)

// Command classes the ready nodes speak (minimal Set/Get/Report only).
const (
	CCBasic          = 0x20
	CCSwitchBinary   = 0x25
	CCSwitchMulti    = 0x26
	CCSensorBinary   = 0x30
	CCMeter          = 0x32
	CCNotification   = 0x71
	CCBattery        = 0x80
	CCWakeUp         = 0x84
	CCZWavePlusInfo  = 0x5E
	CCVersion        = 0x86
	CCManufacturerSp = 0x72
)

const (
	cmdSet    = 0x01
	cmdGet    = 0x02
	cmdReport = 0x03
)

// identify answers Version Command Class Get (version 2 for the node's classes) and
// Manufacturer Specific Get; ok is false for any other command.
func identify(classes []byte, cmd []byte) (replies [][]byte, ok bool) {
	switch {
	case cmd[0] == CCVersion && cmd[1] == 0x13 && len(cmd) > 2:
		var v byte
		for _, c := range classes {
			if c == cmd[2] {
				v = 2
			}
		}
		return [][]byte{{CCVersion, 0x14, cmd[2], v}}, true
	case cmd[0] == CCManufacturerSp && cmd[1] == 0x04:
		return [][]byte{{CCManufacturerSp, 0x05, 0x00, 0x86, 0x00, 0x03, 0x00, 0x01}}, true
	}
	return nil, false
}

func onOff(on bool) byte {
	if on {
		return 0xFF
	}
	return 0x00
}

// Switch is a binary switch; with a meter it is a plug reporting power.
type Switch struct {
	mu    sync.Mutex
	on    bool
	meter bool
	watts float64
}

// NewSwitch returns a binary switch (Basic, Binary Switch).
func NewSwitch() *Switch { return &Switch{} }

// NewPlug returns a binary switch with an electric meter.
func NewPlug() *Switch { return &Switch{meter: true} }

func (s *Switch) NIF() NodeInfo {
	ccs := []byte{CCZWavePlusInfo, CCVersion, CCManufacturerSp, CCSwitchBinary}
	if s.meter {
		ccs = append(ccs, CCMeter)
	}
	return NodeInfo{Basic: 0x04, Generic: 0x10, Specific: 0x01, CommandClasses: ccs, Listening: true}
}

// On reports the relay state.
func (s *Switch) On() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.on
}

// SetPower sets the power the meter reports.
func (s *Switch) SetPower(watts float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watts = watts
}

// Toggle flips the relay locally (button press) and returns the report to Inject.
func (s *Switch) Toggle() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on = !s.on
	return []byte{CCSwitchBinary, cmdReport, onOff(s.on)}
}

func (s *Switch) Handle(cmd []byte) [][]byte {
	if len(cmd) < 2 {
		return nil
	}
	if r, ok := identify(s.NIF().CommandClasses, cmd); ok {
		return r
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch cc, c := cmd[0], cmd[1]; {
	case (cc == CCBasic || cc == CCSwitchBinary) && c == cmdSet && len(cmd) > 2:
		s.on = cmd[2] != 0
	case (cc == CCBasic || cc == CCSwitchBinary) && c == cmdGet:
		return [][]byte{{cc, cmdReport, onOff(s.on)}}
	case cc == CCMeter && c == 0x01 && s.meter:
		return [][]byte{meterReport(s.watts)}
	}
	return nil
}

// meterReport is an electric meter report in W, precision 1, 4-byte value.
func meterReport(watts float64) []byte {
	b := []byte{CCMeter, 0x02, 0x21, 1<<5 | 2<<3 | 4}
	return binary.BigEndian.AppendUint32(b, uint32(int32(watts*10)))
}

// Dimmer is a multilevel switch, level 0..99.
type Dimmer struct {
	mu    sync.Mutex
	level byte
	last  byte
}

// NewDimmer returns a dimmer (Basic, Multilevel Switch).
func NewDimmer() *Dimmer { return &Dimmer{last: 99} }

func (d *Dimmer) NIF() NodeInfo {
	return NodeInfo{Basic: 0x04, Generic: 0x11, Specific: 0x01, Listening: true,
		CommandClasses: []byte{CCZWavePlusInfo, CCVersion, CCManufacturerSp, CCSwitchMulti}}
}

// Level returns the current level.
func (d *Dimmer) Level() byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.level
}

func (d *Dimmer) Handle(cmd []byte) [][]byte {
	if len(cmd) < 2 {
		return nil
	}
	if r, ok := identify(d.NIF().CommandClasses, cmd); ok {
		return r
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch cc, c := cmd[0], cmd[1]; {
	case (cc == CCBasic || cc == CCSwitchMulti) && c == cmdSet && len(cmd) > 2:
		v := cmd[2]
		switch {
		case v == 0xFF:
			v = d.last
		case v > 99:
			v = 99
		}
		d.level = v
		if v > 0 {
			d.last = v
		}
	case (cc == CCBasic || cc == CCSwitchMulti) && c == cmdGet:
		return [][]byte{{cc, cmdReport, d.level}}
	}
	return nil
}

// DoorSensor is a battery door/window sensor with Wake Up: asleep until woken,
// back to sleep on Wake Up No More Information.
type DoorSensor struct {
	mu      sync.Mutex
	awake   bool
	left    int // commands it takes before falling asleep; <0: no limit
	open    bool
	battery byte
	handled [][]byte
}

// NewDoorSensor returns a sleeping sensor with a full battery.
func NewDoorSensor() *DoorSensor { return &DoorSensor{battery: 100, left: -1} }

// SleepAfter makes the sensor fall asleep after taking n more commands; -1 never.
func (d *DoorSensor) SleepAfter(n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.left = n
}

func (d *DoorSensor) NIF() NodeInfo {
	return NodeInfo{Basic: 0x04, Generic: 0x07, Specific: 0x01,
		CommandClasses: []byte{CCZWavePlusInfo, CCVersion, CCManufacturerSp, CCBattery, CCWakeUp, CCNotification, CCSensorBinary}}
}

func (d *DoorSensor) Asleep() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.awake
}

// WakeUp marks the node awake and returns the Wake Up Notification.
func (d *DoorSensor) WakeUp() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.awake = true
	return []byte{CCWakeUp, 0x07}
}

// SetOpen changes the contact and returns the Notification Report (access control) to Inject.
func (d *DoorSensor) SetOpen(open bool) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.open = open
	return d.notification()
}

// SetBattery sets the battery level in percent.
func (d *DoorSensor) SetBattery(level byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.battery = level
}

// Handled returns the commands the sensor received while awake.
func (d *DoorSensor) Handled() [][]byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([][]byte(nil), d.handled...)
}

func (d *DoorSensor) notification() []byte {
	event := byte(0x17) // window/door closed
	if d.open {
		event = 0x16
	}
	return []byte{CCNotification, 0x05, 0, 0, 0, 0xFF, 0x06, event, 0x00}
}

func (d *DoorSensor) Handle(cmd []byte) [][]byte {
	if len(cmd) < 2 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.handled = append(d.handled, append([]byte(nil), cmd...))
	if d.left > 0 {
		if d.left--; d.left == 0 {
			d.awake, d.left = false, -1
		}
	}
	if r, ok := identify(d.NIF().CommandClasses, cmd); ok {
		return r
	}
	switch cc, c := cmd[0], cmd[1]; {
	case cc == CCWakeUp && c == 0x08: // No More Information
		d.awake = false
	case cc == CCWakeUp && c == 0x05: // Interval Get: 1 h, to node 1
		return [][]byte{{CCWakeUp, 0x06, 0x00, 0x0E, 0x10, ControllerID}}
	case cc == CCBattery && c == cmdGet:
		return [][]byte{{CCBattery, cmdReport, d.battery}}
	case cc == CCSensorBinary && c == cmdGet:
		return [][]byte{{CCSensorBinary, cmdReport, onOff(d.open)}}
	case cc == CCNotification && c == 0x04:
		return [][]byte{d.notification()}
	}
	return nil
}
