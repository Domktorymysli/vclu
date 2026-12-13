package cc

import "fmt"

// Supervision command ids.
const (
	SupervisionCmdGet    byte = 0x01
	SupervisionCmdReport byte = 0x02
)

// Supervision statuses.
const (
	SupervisionNoSupport byte = 0x00
	SupervisionWorking   byte = 0x01
	SupervisionFail      byte = 0x02
	SupervisionSuccess   byte = 0xFF
)

// SupervisionGetCommand is a supervised command received from a node; the controller
// answers with SupervisionReply. Command is a copy of the inner command.
type SupervisionGetCommand struct {
	StatusUpdates bool
	SessionID     byte
	Command       []byte
}

func (SupervisionGetCommand) CC() byte  { return Supervision }
func (SupervisionGetCommand) Cmd() byte { return SupervisionCmdGet }

// Inner decodes the encapsulated command.
func (g SupervisionGetCommand) Inner() (Report, error) { return Decode(g.Command) }

type SupervisionReport struct {
	MoreStatusUpdates bool
	WakeUpRequest     bool // v2
	SessionID         byte
	Status            byte
	Duration          Duration
}

func (SupervisionReport) CC() byte  { return Supervision }
func (SupervisionReport) Cmd() byte { return SupervisionCmdReport }

// SupervisionStatusName returns "no_support", "working", "fail", "success" or "0xNN".
func SupervisionStatusName(s byte) string {
	switch s {
	case SupervisionNoSupport:
		return "no_support"
	case SupervisionWorking:
		return "working"
	case SupervisionFail:
		return "fail"
	case SupervisionSuccess:
		return "success"
	}
	return fmt.Sprintf("0x%02X", s)
}

func init() {
	register(Supervision, map[byte]decoder{
		SupervisionCmdGet: func(p []byte) (Report, error) {
			if err := need(p, 2); err != nil {
				return nil, err
			}
			n := int(p[1])
			if err := need(p[2:], n); err != nil {
				return nil, err
			}
			return SupervisionGetCommand{StatusUpdates: p[0]&0x80 != 0, SessionID: p[0] & 0x3F,
				Command: clone(p[2 : 2+n])}, nil
		},
		SupervisionCmdReport: func(p []byte) (Report, error) {
			if err := need(p, 3); err != nil {
				return nil, err
			}
			return SupervisionReport{MoreStatusUpdates: p[0]&0x80 != 0, WakeUpRequest: p[0]&0x40 != 0,
				SessionID: p[0] & 0x3F, Status: p[1], Duration: DecodeDuration(p[2])}, nil
		},
	})
}

// SupervisionGet wraps command in a Supervision Get with a 6-bit session id.
func SupervisionGet(sessionID byte, statusUpdates bool, command []byte) ([]byte, error) {
	if len(command) > 0xFF {
		return nil, fmt.Errorf("%w: encapsulated command of %d bytes", ErrInvalid, len(command))
	}
	b := cmd(Supervision, SupervisionCmdGet, boolBit(statusUpdates, 7)|sessionID&0x3F, byte(len(command)))
	return append(b, command...), nil
}

// SupervisionReply is the controller's Supervision Report for a node's Supervision Get.
func SupervisionReply(sessionID byte, more bool, status byte, d Duration) []byte {
	return cmd(Supervision, SupervisionCmdReport, boolBit(more, 7)|sessionID&0x3F, status, d.Byte())
}
