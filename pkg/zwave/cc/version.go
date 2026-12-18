package cc

// Version, Manufacturer Specific and Z-Wave Plus Info command ids.
const (
	VersionCmdGet                byte = 0x11
	VersionCmdReport             byte = 0x12
	VersionCmdCommandClassGet    byte = 0x13
	VersionCmdCommandClassReport byte = 0x14
	VersionCmdCapabilitiesGet    byte = 0x15
	VersionCmdCapabilitiesReport byte = 0x16

	ManufacturerSpecificCmdGet          byte = 0x04
	ManufacturerSpecificCmdReport       byte = 0x05
	ManufacturerSpecificCmdDeviceGet    byte = 0x06
	ManufacturerSpecificCmdDeviceReport byte = 0x07

	ZWavePlusInfoCmdGet    byte = 0x01
	ZWavePlusInfoCmdReport byte = 0x02
)

// Device ID types of Device Specific Get/Report.
const (
	DeviceIDFactoryDefault byte = 0
	DeviceIDSerialNumber   byte = 1
	DeviceIDPseudoRandom   byte = 2
)

// FirmwareVersion is a major.minor pair.
type FirmwareVersion struct{ Major, Minor byte }

// VersionReport lists firmware 0 first; HasHardware marks the v2+ fields.
type VersionReport struct {
	LibraryType     byte
	ProtocolVersion FirmwareVersion
	Firmwares       []FirmwareVersion
	HasHardware     bool
	HardwareVersion byte
}

func (VersionReport) CC() byte  { return Version }
func (VersionReport) Cmd() byte { return VersionCmdReport }

type VersionCommandClassReport struct {
	Class   byte
	Version byte // 0: not supported
}

func (VersionCommandClassReport) CC() byte  { return Version }
func (VersionCommandClassReport) Cmd() byte { return VersionCmdCommandClassReport }

type VersionCapabilitiesReport struct {
	Version, CommandClass, ZWaveSoftware bool
}

func (VersionCapabilitiesReport) CC() byte  { return Version }
func (VersionCapabilitiesReport) Cmd() byte { return VersionCmdCapabilitiesReport }

// VersionGetCommand, VersionCommandClassGetCommand and ManufacturerSpecificGetCommand
// arrive when a node interviews the controller.
type VersionGetCommand struct{}

func (VersionGetCommand) CC() byte  { return Version }
func (VersionGetCommand) Cmd() byte { return VersionCmdGet }

type VersionCommandClassGetCommand struct{ Class byte }

func (VersionCommandClassGetCommand) CC() byte  { return Version }
func (VersionCommandClassGetCommand) Cmd() byte { return VersionCmdCommandClassGet }

type ManufacturerSpecificGetCommand struct{}

func (ManufacturerSpecificGetCommand) CC() byte  { return ManufacturerSpecific }
func (ManufacturerSpecificGetCommand) Cmd() byte { return ManufacturerSpecificCmdGet }

type ManufacturerSpecificReport struct {
	Manufacturer, ProductType, ProductID uint16
}

func (ManufacturerSpecificReport) CC() byte  { return ManufacturerSpecific }
func (ManufacturerSpecificReport) Cmd() byte { return ManufacturerSpecificCmdReport }

// DeviceSpecificReport carries a device ID; Format 0 is UTF-8, 1 binary.
type DeviceSpecificReport struct {
	Type   byte
	Format byte
	Data   []byte
}

func (DeviceSpecificReport) CC() byte  { return ManufacturerSpecific }
func (DeviceSpecificReport) Cmd() byte { return ManufacturerSpecificCmdDeviceReport }

type ZWavePlusInfoReport struct {
	Version       byte
	RoleType      byte
	NodeType      byte
	InstallerIcon uint16
	UserIcon      uint16
}

func (ZWavePlusInfoReport) CC() byte  { return ZWavePlusInfo }
func (ZWavePlusInfoReport) Cmd() byte { return ZWavePlusInfoCmdReport }

type ZWavePlusInfoGetCommand struct{}

func (ZWavePlusInfoGetCommand) CC() byte  { return ZWavePlusInfo }
func (ZWavePlusInfoGetCommand) Cmd() byte { return ZWavePlusInfoCmdGet }

func decodeVersionReport(p []byte) (Report, error) {
	if err := need(p, 5); err != nil {
		return nil, err
	}
	r := VersionReport{
		LibraryType:     p[0],
		ProtocolVersion: FirmwareVersion{p[1], p[2]},
		Firmwares:       []FirmwareVersion{{p[3], p[4]}},
	}
	if len(p) < 7 {
		return r, nil
	}
	r.HasHardware, r.HardwareVersion = true, p[5]
	n := int(p[6])
	if err := need(p[7:], 2*n); err != nil {
		return nil, err
	}
	for i := range n {
		r.Firmwares = append(r.Firmwares, FirmwareVersion{p[7+2*i], p[8+2*i]})
	}
	return r, nil
}

func init() {
	register(Version, map[byte]decoder{
		VersionCmdGet:    func([]byte) (Report, error) { return VersionGetCommand{}, nil },
		VersionCmdReport: decodeVersionReport,
		VersionCmdCommandClassGet: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			return VersionCommandClassGetCommand{Class: p[0]}, nil
		},
		VersionCmdCommandClassReport: func(p []byte) (Report, error) {
			if err := need(p, 2); err != nil {
				return nil, err
			}
			return VersionCommandClassReport{Class: p[0], Version: p[1]}, nil
		},
		VersionCmdCapabilitiesReport: func(p []byte) (Report, error) {
			if err := need(p, 1); err != nil {
				return nil, err
			}
			return VersionCapabilitiesReport{Version: p[0]&0x01 != 0, CommandClass: p[0]&0x02 != 0,
				ZWaveSoftware: p[0]&0x04 != 0}, nil
		},
	})
	register(ManufacturerSpecific, map[byte]decoder{
		ManufacturerSpecificCmdGet: func([]byte) (Report, error) { return ManufacturerSpecificGetCommand{}, nil },
		ManufacturerSpecificCmdReport: func(p []byte) (Report, error) {
			if err := need(p, 6); err != nil {
				return nil, err
			}
			return ManufacturerSpecificReport{be16(p), be16(p[2:]), be16(p[4:])}, nil
		},
		ManufacturerSpecificCmdDeviceReport: func(p []byte) (Report, error) {
			if err := need(p, 2); err != nil {
				return nil, err
			}
			n := int(p[1] & 0x1F)
			if err := need(p[2:], n); err != nil {
				return nil, err
			}
			return DeviceSpecificReport{Type: p[0] & 0x07, Format: p[1] >> 5, Data: clone(p[2 : 2+n])}, nil
		},
	})
	register(ZWavePlusInfo, map[byte]decoder{
		ZWavePlusInfoCmdGet: func([]byte) (Report, error) { return ZWavePlusInfoGetCommand{}, nil },
		ZWavePlusInfoCmdReport: func(p []byte) (Report, error) {
			if err := need(p, 7); err != nil {
				return nil, err
			}
			return ZWavePlusInfoReport{p[0], p[1], p[2], be16(p[3:]), be16(p[5:])}, nil
		},
	})
}

func VersionGet() []byte                       { return cmd(Version, VersionCmdGet) }
func VersionCommandClassGet(class byte) []byte { return cmd(Version, VersionCmdCommandClassGet, class) }
func VersionCapabilitiesGet() []byte           { return cmd(Version, VersionCmdCapabilitiesGet) }

// VersionCommandClassReply answers a node's Version Command Class Get.
func VersionCommandClassReply(class, version byte) []byte {
	return cmd(Version, VersionCmdCommandClassReport, class, version)
}

func ManufacturerSpecificGet() []byte { return cmd(ManufacturerSpecific, ManufacturerSpecificCmdGet) }

func DeviceSpecificGet(idType byte) []byte {
	return cmd(ManufacturerSpecific, ManufacturerSpecificCmdDeviceGet, idType&0x07)
}

func ZWavePlusInfoGet() []byte { return cmd(ZWavePlusInfo, ZWavePlusInfoCmdGet) }
