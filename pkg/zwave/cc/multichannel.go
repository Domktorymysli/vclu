package cc

// Multi Channel command ids.
const (
	MultiChannelCmdEndPointGet      byte = 0x07
	MultiChannelCmdEndPointReport   byte = 0x08
	MultiChannelCmdCapabilityGet    byte = 0x09
	MultiChannelCmdCapabilityReport byte = 0x0A
	MultiChannelCmdEncap            byte = 0x0D
)

// MultiChannelEndPointReport: Individual end points are numbered 1..Individual,
// aggregated ones (v4) follow them.
type MultiChannelEndPointReport struct {
	Dynamic    bool
	Identical  bool
	Individual byte
	Aggregated byte
}

func (MultiChannelEndPointReport) CC() byte  { return MultiChannel }
func (MultiChannelEndPointReport) Cmd() byte { return MultiChannelCmdEndPointReport }

type MultiChannelCapabilityReport struct {
	EndPoint   byte
	Dynamic    bool // dynamic end point, removed when Generic is 0xFF
	Generic    byte
	Specific   byte
	Supported  []byte
	Controlled []byte
}

func (MultiChannelCapabilityReport) CC() byte  { return MultiChannel }
func (MultiChannelCapabilityReport) Cmd() byte { return MultiChannelCmdCapabilityReport }

// MultiChannelEncapsulation is an encapsulated command. With BitAddress, Destination is a
// mask of end points 1..7. Command is a copy of the inner command; Decode it in turn.
type MultiChannelEncapsulation struct {
	Source      byte
	Destination byte
	BitAddress  bool
	Command     []byte
}

func (MultiChannelEncapsulation) CC() byte  { return MultiChannel }
func (MultiChannelEncapsulation) Cmd() byte { return MultiChannelCmdEncap }

// Inner decodes the encapsulated command.
func (e MultiChannelEncapsulation) Inner() (Report, error) { return Decode(e.Command) }

func init() {
	register(MultiChannel, map[byte]decoder{
		MultiChannelCmdEndPointReport: func(p []byte) (Report, error) {
			if err := need(p, 2); err != nil {
				return nil, err
			}
			r := MultiChannelEndPointReport{Dynamic: p[0]&0x80 != 0, Identical: p[0]&0x40 != 0, Individual: p[1] & 0x7F}
			if len(p) >= 3 {
				r.Aggregated = p[2] & 0x7F
			}
			return r, nil
		},
		MultiChannelCmdCapabilityReport: func(p []byte) (Report, error) {
			if err := need(p, 3); err != nil {
				return nil, err
			}
			sup, ctl := ParseCCList(p[3:])
			return MultiChannelCapabilityReport{EndPoint: p[0] & 0x7F, Dynamic: p[0]&0x80 != 0,
				Generic: p[1], Specific: p[2], Supported: sup, Controlled: ctl}, nil
		},
		MultiChannelCmdEncap: func(p []byte) (Report, error) {
			if err := need(p, 3); err != nil { // the inner command needs at least its class
				return nil, err
			}
			return MultiChannelEncapsulation{Source: p[0] & 0x7F, Destination: p[1] & 0x7F,
				BitAddress: p[1]&0x80 != 0, Command: clone(p[2:])}, nil
		},
	})
}

func MultiChannelEndPointGet() []byte { return cmd(MultiChannel, MultiChannelCmdEndPointGet) }

func MultiChannelCapabilityGet(endPoint byte) []byte {
	return cmd(MultiChannel, MultiChannelCmdCapabilityGet, endPoint&0x7F)
}

// MultiChannelEncap wraps command for end point dst, sent from end point src (0 = root).
func MultiChannelEncap(src, dst byte, command []byte) []byte {
	return append(cmd(MultiChannel, MultiChannelCmdEncap, src&0x7F, dst&0x7F), command...)
}

// MultiChannelEncapBitAddress sends command to every end point set in mask (bit 0 = end point 1).
func MultiChannelEncapBitAddress(src, mask byte, command []byte) []byte {
	return append(cmd(MultiChannel, MultiChannelCmdEncap, src&0x7F, 0x80|mask&0x7F), command...)
}
