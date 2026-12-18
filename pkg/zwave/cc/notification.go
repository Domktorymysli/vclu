package cc

import "fmt"

// Notification command ids.
const (
	NotificationCmdEventSupportedGet    byte = 0x01
	NotificationCmdEventSupportedReport byte = 0x02
	NotificationCmdGet                  byte = 0x04
	NotificationCmdReport               byte = 0x05
	NotificationCmdSet                  byte = 0x06
	NotificationCmdSupportedGet         byte = 0x07
	NotificationCmdSupportedReport      byte = 0x08
)

// Notification types.
const (
	NotifySmoke           byte = 0x01
	NotifyCO              byte = 0x02
	NotifyCO2             byte = 0x03
	NotifyHeat            byte = 0x04
	NotifyWater           byte = 0x05
	NotifyAccessControl   byte = 0x06
	NotifyHomeSecurity    byte = 0x07
	NotifyPowerManagement byte = 0x08
	NotifySystem          byte = 0x09
	NotifyEmergency       byte = 0x0A
	NotifyClock           byte = 0x0B
	NotifyAppliance       byte = 0x0C
	NotifyHomeHealth      byte = 0x0D
	NotifySiren           byte = 0x0E
	NotifyWaterValve      byte = 0x0F
	NotifyWeather         byte = 0x10
	NotifyIrrigation      byte = 0x11
	NotifyGas             byte = 0x12
	NotifyPending         byte = 0xFF // Get: first pending notification
)

// Frequently used events. Event 0 is idle for every type.
const (
	EventIdle          byte = 0x00
	EventDoorOpen      byte = 0x16 // access control
	EventDoorClosed    byte = 0x17
	EventIntrusion     byte = 0x02 // home security
	EventTamperCover   byte = 0x03
	EventMotion        byte = 0x08
	EventSmoke         byte = 0x02
	EventCO            byte = 0x02
	EventWaterLeak     byte = 0x02
	EventUnknownStatus byte = 0xFE
)

var notificationTypeNames = map[byte]string{
	0x01: "smoke", 0x02: "co", 0x03: "co2", 0x04: "heat", 0x05: "water",
	0x06: "access_control", 0x07: "home_security", 0x08: "power_management", 0x09: "system",
	0x0A: "emergency", 0x0B: "clock", 0x0C: "appliance", 0x0D: "home_health", 0x0E: "siren",
	0x0F: "water_valve", 0x10: "weather", 0x11: "irrigation", 0x12: "gas",
}

var notificationEvents = map[byte]map[byte]string{
	NotifySmoke: {
		0x01: "smoke detected (location)", 0x02: "smoke detected", 0x03: "smoke alarm test",
		0x04: "replacement required", 0x05: "replacement required, end of life",
		0x06: "alarm silenced", 0x07: "maintenance required, periodic inspection",
		0x08: "maintenance required, dust in device",
	},
	NotifyCO: {
		0x01: "carbon monoxide detected (location)", 0x02: "carbon monoxide detected",
		0x03: "carbon monoxide test", 0x04: "replacement required",
		0x05: "replacement required, end of life", 0x06: "alarm silenced",
		0x07: "maintenance required, periodic inspection",
	},
	NotifyWater: {
		0x01: "water leak detected (location)", 0x02: "water leak detected",
		0x03: "water level dropped (location)", 0x04: "water level dropped",
		0x05: "replace water filter", 0x06: "water flow alarm", 0x07: "water pressure alarm",
		0x08: "water temperature alarm", 0x09: "water level alarm", 0x0A: "sump pump active",
		0x0B: "sump pump failure",
	},
	NotifyAccessControl: {
		0x01: "manual lock", 0x02: "manual unlock", 0x03: "rf lock", 0x04: "rf unlock",
		0x05: "keypad lock", 0x06: "keypad unlock", 0x07: "manual not fully locked",
		0x08: "rf not fully locked", 0x09: "auto lock locked", 0x0A: "auto lock not fully locked",
		0x0B: "lock jammed", 0x0C: "all user codes deleted", 0x0D: "single user code deleted",
		0x0E: "new user code added", 0x0F: "new user code not added, duplicate",
		0x10: "keypad temporarily disabled", 0x11: "keypad busy", 0x12: "new program code entered",
		0x13: "user code limit exceeded", 0x14: "unlock by rf with invalid user code",
		0x15: "locked by rf with invalid user code", 0x16: "window/door open",
		0x17: "window/door closed", 0x18: "window/door handle open",
		0x19: "window/door handle closed", 0x20: "messaging user code entered",
		0x21: "lock with user code", 0x22: "unlock with user code",
	},
	NotifyHomeSecurity: {
		0x01: "intrusion (location)", 0x02: "intrusion", 0x03: "tampering, cover removed",
		0x04: "tampering, invalid code", 0x05: "glass breakage (location)", 0x06: "glass breakage",
		0x07: "motion detected (location)", 0x08: "motion detected", 0x09: "tampering, product moved",
		0x0A: "impact detected", 0x0B: "magnetic field interference", 0x0C: "rf jamming detected",
	},
	NotifyPowerManagement: {
		0x01: "power applied", 0x02: "ac mains disconnected", 0x03: "ac mains reconnected",
		0x04: "surge detected", 0x05: "voltage drop/drift", 0x06: "over-current detected",
		0x07: "over-voltage detected", 0x08: "over-load detected", 0x09: "load error",
		0x0A: "replace battery soon", 0x0B: "replace battery now", 0x0C: "battery charging",
		0x0D: "battery fully charged", 0x0E: "charge battery soon", 0x0F: "charge battery now",
		0x10: "backup battery low", 0x11: "battery fluid low", 0x12: "backup battery disconnected",
	},
	NotifySystem: {
		0x01: "hardware failure", 0x02: "software failure",
		0x03: "hardware failure with code", 0x04: "software failure with code",
		0x05: "heartbeat", 0x06: "tampering, cover removed", 0x07: "emergency shutoff",
	},
}

// NotificationTypeName returns "smoke", "access_control", ... or "type_0xNN".
func NotificationTypeName(t byte) string {
	if n, ok := notificationTypeNames[t]; ok {
		return n
	}
	return fmt.Sprintf("type_0x%02X", t)
}

// NotificationEventName returns the event's name, "idle" for 0, "" when not in the table.
func NotificationEventName(t, event byte) string {
	switch event {
	case EventIdle:
		return "idle"
	case EventUnknownStatus:
		return "unknown"
	}
	return notificationEvents[t][event]
}

// NotificationReport is a Notification Report (v1 Alarm Report when V1Only).
type NotificationReport struct {
	AlarmType   byte // v1 fields, 0 when the device does not use them
	AlarmLevel  byte
	V1Only      bool
	Status      byte // 0x00 notifications off, 0xFF on, 0xFE no pending (pull mode)
	Type        byte
	Event       byte
	Params      []byte
	HasSequence bool
	Sequence    byte
}

func (NotificationReport) CC() byte            { return Notification }
func (NotificationReport) Cmd() byte           { return NotificationCmdReport }
func (r NotificationReport) TypeName() string  { return NotificationTypeName(r.Type) }
func (r NotificationReport) EventName() string { return NotificationEventName(r.Type, r.Event) }

type NotificationSupportedReport struct {
	V1Alarm bool
	Types   []byte
}

func (NotificationSupportedReport) CC() byte  { return Notification }
func (NotificationSupportedReport) Cmd() byte { return NotificationCmdSupportedReport }

type NotificationEventSupportedReport struct {
	Type   byte
	Events []byte
}

func (NotificationEventSupportedReport) CC() byte  { return Notification }
func (NotificationEventSupportedReport) Cmd() byte { return NotificationCmdEventSupportedReport }

func decodeNotificationReport(p []byte) (Report, error) {
	if err := need(p, 2); err != nil {
		return nil, err
	}
	r := NotificationReport{AlarmType: p[0], AlarmLevel: p[1]}
	if len(p) == 2 {
		r.V1Only = true
		return r, nil
	}
	if err := need(p, 6); err != nil {
		return nil, err
	}
	r.Status, r.Type, r.Event = p[3], p[4], p[5]
	if len(p) < 7 {
		return r, nil
	}
	n := int(p[6] & 0x1F)
	rest := p[7:]
	if err := need(rest, n); err != nil {
		return nil, fmt.Errorf("event parameters: %w", err)
	}
	r.Params = clone(rest[:n])
	if p[6]&0x80 != 0 {
		if err := need(rest, n+1); err != nil {
			return nil, fmt.Errorf("sequence: %w", err)
		}
		r.HasSequence, r.Sequence = true, rest[n]
	}
	return r, nil
}

// bitmaskWithLength decodes "length in bits 4-0, then that many mask bytes".
func bitmaskWithLength(p []byte) ([]byte, error) {
	n := int(p[0] & 0x1F)
	if err := need(p[1:], n); err != nil {
		return nil, err
	}
	return parseBitmask(p[1:1+n], 0), nil
}

func init() {
	register(Notification, map[byte]decoder{
		NotificationCmdReport: decodeNotificationReport,
		NotificationCmdSupportedReport: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			types, err := bitmaskWithLength(p)
			return NotificationSupportedReport{V1Alarm: p[0]&0x80 != 0, Types: types}, err
		},
		NotificationCmdEventSupportedReport: func(p []byte) (Report, error) {
			if err := need(p, 2); err != nil {
				return nil, err
			}
			ev, err := bitmaskWithLength(p[1:])
			return NotificationEventSupportedReport{Type: p[0], Events: ev}, err
		},
	})
}

// NotificationGet asks for the state of a type (v3+ event filter; 0 for any event).
func NotificationGet(t, event byte) []byte {
	return cmd(Notification, NotificationCmdGet, 0x00, t, event)
}

// NotificationGetV1 asks for a v1 alarm type.
func NotificationGetV1(alarmType byte) []byte {
	return cmd(Notification, NotificationCmdGet, alarmType)
}

// NotificationSet enables or disables unsolicited reports of a type.
func NotificationSet(t byte, enabled bool) []byte {
	s := byte(0x00)
	if enabled {
		s = 0xFF
	}
	return cmd(Notification, NotificationCmdSet, t, s)
}

func NotificationSupportedGet() []byte { return cmd(Notification, NotificationCmdSupportedGet) }

func NotificationEventSupportedGet(t byte) []byte {
	return cmd(Notification, NotificationCmdEventSupportedGet, t)
}
