package cc

import "fmt"

// Central Scene command ids.
const (
	CentralSceneCmdSupportedGet        byte = 0x01
	CentralSceneCmdSupportedReport     byte = 0x02
	CentralSceneCmdNotification        byte = 0x03
	CentralSceneCmdConfigurationSet    byte = 0x04
	CentralSceneCmdConfigurationGet    byte = 0x05
	CentralSceneCmdConfigurationReport byte = 0x06
)

// Key attributes.
const (
	KeyPressed   byte = 0x00 // pressed once
	KeyReleased  byte = 0x01
	KeyHeldDown  byte = 0x02
	KeyPressed2x byte = 0x03
	KeyPressed3x byte = 0x04
	KeyPressed4x byte = 0x05
	KeyPressed5x byte = 0x06
)

// KeyAttributeName returns "pressed", "released", "held", "pressed_2x".."pressed_5x".
func KeyAttributeName(a byte) string {
	switch a {
	case KeyPressed:
		return "pressed"
	case KeyReleased:
		return "released"
	case KeyHeldDown:
		return "held"
	case KeyPressed2x, KeyPressed3x, KeyPressed4x, KeyPressed5x:
		return fmt.Sprintf("pressed_%dx", a-1)
	}
	return fmt.Sprintf("0x%02X", a)
}

type CentralSceneNotification struct {
	Sequence     byte
	KeyAttribute byte
	SlowRefresh  bool
	Scene        byte
}

func (CentralSceneNotification) CC() byte  { return CentralScene }
func (CentralSceneNotification) Cmd() byte { return CentralSceneCmdNotification }

// CentralSceneSupportedReport: KeyAttributes[i] lists the attributes of scene i+1; with
// Identical a single entry applies to all scenes. v1 reports have no KeyAttributes.
type CentralSceneSupportedReport struct {
	Scenes        byte
	SlowRefresh   bool
	Identical     bool
	KeyAttributes [][]byte
}

func (CentralSceneSupportedReport) CC() byte  { return CentralScene }
func (CentralSceneSupportedReport) Cmd() byte { return CentralSceneCmdSupportedReport }

// Attributes returns the key attributes of a scene (1-based).
func (r CentralSceneSupportedReport) Attributes(scene byte) []byte {
	switch {
	case r.Identical && len(r.KeyAttributes) > 0:
		return r.KeyAttributes[0]
	case scene >= 1 && int(scene) <= len(r.KeyAttributes):
		return r.KeyAttributes[scene-1]
	}
	return nil
}

type CentralSceneConfigurationReport struct{ SlowRefresh bool }

func (CentralSceneConfigurationReport) CC() byte  { return CentralScene }
func (CentralSceneConfigurationReport) Cmd() byte { return CentralSceneCmdConfigurationReport }

func decodeCentralSceneSupported(p []byte) (Report, error) {
	if err := need(p, 1); err != nil {
		return nil, err
	}
	r := CentralSceneSupportedReport{Scenes: p[0]}
	if len(p) < 2 { // v1
		return r, nil
	}
	r.SlowRefresh, r.Identical = p[1]&0x80 != 0, p[1]&0x01 != 0
	width := int(p[1] >> 1 & 0x03)
	count := int(r.Scenes)
	if r.Identical {
		count = min(count, 1)
	}
	rest := p[2:]
	if err := need(rest, width*count); err != nil {
		return nil, err
	}
	for i := range count {
		r.KeyAttributes = append(r.KeyAttributes, parseBitmask(rest[i*width:(i+1)*width], 0))
	}
	return r, nil
}

func init() {
	register(CentralScene, map[byte]decoder{
		CentralSceneCmdNotification: func(p []byte) (Report, error) {
			if err := need(p, 3); err != nil {
				return nil, err
			}
			return CentralSceneNotification{Sequence: p[0], KeyAttribute: p[1] & 0x07,
				SlowRefresh: p[1]&0x80 != 0, Scene: p[2]}, nil
		},
		CentralSceneCmdSupportedReport: decodeCentralSceneSupported,
		CentralSceneCmdConfigurationReport: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			return CentralSceneConfigurationReport{SlowRefresh: p[0]&0x80 != 0}, nil
		},
	})
}

func CentralSceneSupportedGet() []byte { return cmd(CentralScene, CentralSceneCmdSupportedGet) }

// CentralSceneConfigurationSet enables Slow Refresh of held-down notifications (v3).
func CentralSceneConfigurationSet(slowRefresh bool) []byte {
	return cmd(CentralScene, CentralSceneCmdConfigurationSet, boolBit(slowRefresh, 7))
}

func CentralSceneConfigurationGet() []byte {
	return cmd(CentralScene, CentralSceneCmdConfigurationGet)
}
