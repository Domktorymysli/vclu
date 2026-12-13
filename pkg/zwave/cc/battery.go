package cc

// Battery and Wake Up command ids.
const (
	BatteryCmdGet    byte = 0x02
	BatteryCmdReport byte = 0x03

	WakeUpCmdIntervalSet                byte = 0x04
	WakeUpCmdIntervalGet                byte = 0x05
	WakeUpCmdIntervalReport             byte = 0x06
	WakeUpCmdNotification               byte = 0x07
	WakeUpCmdNoMoreInformation          byte = 0x08
	WakeUpCmdIntervalCapabilitiesGet    byte = 0x09
	WakeUpCmdIntervalCapabilitiesReport byte = 0x0A
)

// BatteryLow is the level byte of a low-battery warning.
const BatteryLow byte = 0xFF

// BatteryReport is a Battery Report; the v2+ fields are valid when HasV2.
type BatteryReport struct {
	Level          byte // 0..100, or BatteryLow
	HasV2          bool
	ChargingStatus byte // 0 discharging, 1 charging, 2 maintaining
	Rechargeable   bool
	Backup         bool
	Overheating    bool
	LowFluid       bool
	Replace        byte // 0 no, 1 soon, 2 now
	LowTemperature bool
	Disconnected   bool
}

func (BatteryReport) CC() byte  { return Battery }
func (BatteryReport) Cmd() byte { return BatteryCmdReport }

// Low reports the 0xFF warning.
func (r BatteryReport) Low() bool { return r.Level == BatteryLow }

// Percent returns 0..100; a low warning counts as 0.
func (r BatteryReport) Percent() int {
	switch {
	case r.Level == BatteryLow:
		return 0
	case r.Level > 100:
		return 100
	}
	return int(r.Level)
}

type WakeUpIntervalReport struct {
	Seconds uint32
	NodeID  byte
}

func (WakeUpIntervalReport) CC() byte  { return WakeUp }
func (WakeUpIntervalReport) Cmd() byte { return WakeUpCmdIntervalReport }

type WakeUpNotification struct{}

func (WakeUpNotification) CC() byte  { return WakeUp }
func (WakeUpNotification) Cmd() byte { return WakeUpCmdNotification }

type WakeUpIntervalCapabilitiesReport struct {
	Min, Max, Default, Step uint32
	HasOnDemand             bool
	OnDemand                bool
}

func (WakeUpIntervalCapabilitiesReport) CC() byte  { return WakeUp }
func (WakeUpIntervalCapabilitiesReport) Cmd() byte { return WakeUpCmdIntervalCapabilitiesReport }

func init() {
	register(Battery, map[byte]decoder{
		BatteryCmdReport: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			r := BatteryReport{Level: p[0]}
			if len(p) >= 3 {
				r.HasV2 = true
				r.ChargingStatus = p[1] >> 6
				r.Rechargeable = p[1]&0x20 != 0
				r.Backup = p[1]&0x10 != 0
				r.Overheating = p[1]&0x08 != 0
				r.LowFluid = p[1]&0x04 != 0
				r.Replace = p[1] & 0x03
				r.LowTemperature = p[2]&0x02 != 0
				r.Disconnected = p[2]&0x01 != 0
			}
			return r, nil
		},
	})
	register(WakeUp, map[byte]decoder{
		WakeUpCmdIntervalReport: func(p []byte) (Report, error) {
			if err := need(p, 4); err != nil {
				return nil, err
			}
			return WakeUpIntervalReport{Seconds: be24(p), NodeID: p[3]}, nil
		},
		WakeUpCmdNotification: func([]byte) (Report, error) { return WakeUpNotification{}, nil },
		WakeUpCmdIntervalCapabilitiesReport: func(p []byte) (Report, error) {
			if err := need(p, 12); err != nil {
				return nil, err
			}
			r := WakeUpIntervalCapabilitiesReport{
				Min: be24(p), Max: be24(p[3:]), Default: be24(p[6:]), Step: be24(p[9:]),
			}
			if len(p) >= 13 {
				r.HasOnDemand, r.OnDemand = true, p[12]&0x01 != 0
			}
			return r, nil
		},
	})
}

func BatteryGet() []byte { return cmd(Battery, BatteryCmdGet) }

// WakeUpIntervalSet sets the interval (24 bits, seconds) and the node that receives
// Wake Up Notifications (the controller).
func WakeUpIntervalSet(seconds uint32, nodeID byte) []byte {
	return cmd(WakeUp, WakeUpCmdIntervalSet, byte(seconds>>16), byte(seconds>>8), byte(seconds), nodeID)
}

func WakeUpIntervalGet() []byte       { return cmd(WakeUp, WakeUpCmdIntervalGet) }
func WakeUpNoMoreInformation() []byte { return cmd(WakeUp, WakeUpCmdNoMoreInformation) }
func WakeUpIntervalCapabilitiesGet() []byte {
	return cmd(WakeUp, WakeUpCmdIntervalCapabilitiesGet)
}
