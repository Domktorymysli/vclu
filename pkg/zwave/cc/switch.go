package cc

// Basic, Binary Switch and Multilevel Switch command ids.
const (
	BasicCmdSet    byte = 0x01
	BasicCmdGet    byte = 0x02
	BasicCmdReport byte = 0x03

	BinarySwitchCmdSet    byte = 0x01
	BinarySwitchCmdGet    byte = 0x02
	BinarySwitchCmdReport byte = 0x03

	MultilevelSwitchCmdSet              byte = 0x01
	MultilevelSwitchCmdGet              byte = 0x02
	MultilevelSwitchCmdReport           byte = 0x03
	MultilevelSwitchCmdStartLevelChange byte = 0x04
	MultilevelSwitchCmdStopLevelChange  byte = 0x05
)

// LevelReport is the shape of Basic, Binary Switch and Multilevel Switch reports.
// A v1 report has only Current; then HasTarget is false.
type LevelReport struct {
	Current   byte
	HasTarget bool
	Target    byte
	Duration  Duration
}

func decodeLevelReport(p []byte) (LevelReport, error) {
	if err := need(p, 1); err != nil {
		return LevelReport{}, err
	}
	r := LevelReport{Current: p[0]}
	if len(p) >= 3 {
		r.HasTarget, r.Target, r.Duration = true, p[1], DecodeDuration(p[2])
	}
	return r, nil
}

type BasicReport struct{ LevelReport }

func (BasicReport) CC() byte  { return Basic }
func (BasicReport) Cmd() byte { return BasicCmdReport }

type BinarySwitchReport struct{ LevelReport }

func (BinarySwitchReport) CC() byte  { return BinarySwitch }
func (BinarySwitchReport) Cmd() byte { return BinarySwitchCmdReport }

type MultilevelSwitchReport struct{ LevelReport }

func (MultilevelSwitchReport) CC() byte  { return MultilevelSwitch }
func (MultilevelSwitchReport) Cmd() byte { return MultilevelSwitchCmdReport }

// BasicSetCommand is a Basic Set a node sends to the controller (lifeline).
type BasicSetCommand struct{ Value byte }

func (BasicSetCommand) CC() byte  { return Basic }
func (BasicSetCommand) Cmd() byte { return BasicCmdSet }

// BinarySwitchSetCommand is a Binary Switch Set received from a node.
type BinarySwitchSetCommand struct {
	Value       byte
	HasDuration bool
	Duration    Duration
}

func (BinarySwitchSetCommand) CC() byte  { return BinarySwitch }
func (BinarySwitchSetCommand) Cmd() byte { return BinarySwitchCmdSet }

// MultilevelSwitchSetCommand is a Multilevel Switch Set received from a node.
type MultilevelSwitchSetCommand struct {
	Value       byte
	HasDuration bool
	Duration    Duration
}

func (MultilevelSwitchSetCommand) CC() byte  { return MultilevelSwitch }
func (MultilevelSwitchSetCommand) Cmd() byte { return MultilevelSwitchCmdSet }

// MultilevelSwitchStartLevelChangeCommand is received from remotes associated to the controller.
type MultilevelSwitchStartLevelChangeCommand struct {
	Down             bool
	IgnoreStartLevel bool
	StartLevel       byte
	HasDuration      bool
	Duration         Duration
}

func (MultilevelSwitchStartLevelChangeCommand) CC() byte { return MultilevelSwitch }
func (MultilevelSwitchStartLevelChangeCommand) Cmd() byte {
	return MultilevelSwitchCmdStartLevelChange
}

type MultilevelSwitchStopLevelChangeCommand struct{}

func (MultilevelSwitchStopLevelChangeCommand) CC() byte { return MultilevelSwitch }
func (MultilevelSwitchStopLevelChangeCommand) Cmd() byte {
	return MultilevelSwitchCmdStopLevelChange
}

func decodeSetWithDuration(p []byte) (v byte, has bool, d Duration, err error) {
	if err = need(p, 1); err != nil {
		return
	}
	v = p[0]
	if len(p) >= 2 {
		has, d = true, DecodeDuration(p[1])
	}
	return
}

func init() {
	register(Basic, map[byte]decoder{
		BasicCmdSet: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			return BasicSetCommand{Value: p[0]}, nil
		},
		BasicCmdReport: func(p []byte) (Report, error) {
			r, err := decodeLevelReport(p)
			return BasicReport{r}, err
		},
	})
	register(BinarySwitch, map[byte]decoder{
		BinarySwitchCmdSet: func(p []byte) (Report, error) {
			v, has, d, err := decodeSetWithDuration(p)
			return BinarySwitchSetCommand{v, has, d}, err
		},
		BinarySwitchCmdReport: func(p []byte) (Report, error) {
			r, err := decodeLevelReport(p)
			return BinarySwitchReport{r}, err
		},
	})
	register(MultilevelSwitch, map[byte]decoder{
		MultilevelSwitchCmdSet: func(p []byte) (Report, error) {
			v, has, d, err := decodeSetWithDuration(p)
			return MultilevelSwitchSetCommand{v, has, d}, err
		},
		MultilevelSwitchCmdReport: func(p []byte) (Report, error) {
			r, err := decodeLevelReport(p)
			return MultilevelSwitchReport{r}, err
		},
		MultilevelSwitchCmdStartLevelChange: func(p []byte) (Report, error) {
			if err := need(p, 2); err != nil {
				return nil, err
			}
			r := MultilevelSwitchStartLevelChangeCommand{
				Down:             p[0]&0x40 != 0,
				IgnoreStartLevel: p[0]&0x20 != 0,
				StartLevel:       p[1],
			}
			if len(p) >= 3 {
				r.HasDuration, r.Duration = true, DecodeDuration(p[2])
			}
			return r, nil
		},
		MultilevelSwitchCmdStopLevelChange: func([]byte) (Report, error) {
			return MultilevelSwitchStopLevelChangeCommand{}, nil
		},
	})
}

// BasicSet sets a value: 0 off, 1..99 level, 0xFF on.
func BasicSet(value byte) []byte { return cmd(Basic, BasicCmdSet, value) }
func BasicGet() []byte           { return cmd(Basic, BasicCmdGet) }

// BinarySwitchSet sets 0x00 (off) or 0xFF (on); the duration is ignored by v1 devices.
func BinarySwitchSet(on bool, d Duration) []byte {
	v := LevelOff
	if on {
		v = LevelOn
	}
	return cmd(BinarySwitch, BinarySwitchCmdSet, v, d.Byte())
}

func BinarySwitchGet() []byte { return cmd(BinarySwitch, BinarySwitchCmdGet) }

// MultilevelSwitchSet sets a level 0..99, or 0xFF to restore the last non-zero level.
func MultilevelSwitchSet(level byte, d Duration) []byte {
	return cmd(MultilevelSwitch, MultilevelSwitchCmdSet, level, d.Byte())
}

func MultilevelSwitchGet() []byte { return cmd(MultilevelSwitch, MultilevelSwitchCmdGet) }

// MultilevelSwitchStartLevelChange starts dimming up or down, from startLevel unless ignoreStart.
func MultilevelSwitchStartLevelChange(down, ignoreStart bool, startLevel byte, d Duration) []byte {
	return cmd(MultilevelSwitch, MultilevelSwitchCmdStartLevelChange,
		boolBit(down, 6)|boolBit(ignoreStart, 5), startLevel, d.Byte())
}

func MultilevelSwitchStopLevelChange() []byte {
	return cmd(MultilevelSwitch, MultilevelSwitchCmdStopLevelChange)
}
