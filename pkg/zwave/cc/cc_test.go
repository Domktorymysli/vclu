package cc

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func b(v ...byte) []byte { return v }

func TestDecode(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want Report
	}{
		// Basic
		{"basic set", b(0x20, 0x01, 0x63), BasicSetCommand{Value: 99}},
		{"basic report v1", b(0x20, 0x03, 0xFF), BasicReport{LevelReport{Current: 0xFF}}},
		{"basic report v2", b(0x20, 0x03, 0x00, 0x63, 0x05),
			BasicReport{LevelReport{Current: 0, HasTarget: true, Target: 99, Duration: Seconds(5)}}},
		{"basic report v1 + one extra byte", b(0x20, 0x03, 0x10, 0x20), BasicReport{LevelReport{Current: 0x10}}},
		// Binary Switch
		{"binary report v1", b(0x25, 0x03, 0x00), BinarySwitchReport{LevelReport{Current: 0}}},
		{"binary report v2 unknown duration", b(0x25, 0x03, 0x00, 0xFF, 0xFE),
			BinarySwitchReport{LevelReport{Current: 0, HasTarget: true, Target: 0xFF, Duration: DurationUnknown}}},
		{"binary report future field", b(0x25, 0x03, 0xFF, 0xFF, 0x00, 0x42),
			BinarySwitchReport{LevelReport{Current: 0xFF, HasTarget: true, Target: 0xFF}}},
		{"binary set", b(0x25, 0x01, 0xFF, 0x81), BinarySwitchSetCommand{0xFF, true, Duration{Seconds: 120}}},
		// Multilevel Switch
		{"multilevel report v4", b(0x26, 0x03, 0x20, 0x63, 0x80+2),
			MultilevelSwitchReport{LevelReport{Current: 0x20, HasTarget: true, Target: 99, Duration: Duration{Seconds: 180}}}},
		{"multilevel report v1", b(0x26, 0x03, 0x32), MultilevelSwitchReport{LevelReport{Current: 50}}},
		{"multilevel set v1", b(0x26, 0x01, 0xFF), MultilevelSwitchSetCommand{Value: 0xFF}},
		{"multilevel start down", b(0x26, 0x04, 0x60, 0x00, 0x03),
			MultilevelSwitchStartLevelChangeCommand{Down: true, IgnoreStartLevel: true, HasDuration: true, Duration: Seconds(3)}},
		{"multilevel start v1", b(0x26, 0x04, 0x00, 0x10), MultilevelSwitchStartLevelChangeCommand{StartLevel: 0x10}},
		{"multilevel stop", b(0x26, 0x05), MultilevelSwitchStopLevelChangeCommand{}},
		// Multilevel Sensor
		{"sensor 21.5 °C 2 bytes", b(0x31, 0x05, 0x01, 0x22, 0x00, 0xD7),
			SensorReport{Type: 1, Scale: 0, Precision: 1, Size: 2, Raw: 215, Value: 21.5}},
		{"sensor -5.5 °F", b(0x31, 0x05, 0x01, 0x2A, 0xFF, 0xC9),
			SensorReport{Type: 1, Scale: 1, Precision: 1, Size: 2, Raw: -55, Value: -5.5}},
		{"sensor lux 1 byte", b(0x31, 0x05, 0x03, 0x09, 0x64),
			SensorReport{Type: 3, Scale: 1, Precision: 0, Size: 1, Raw: 100, Value: 100}},
		{"sensor 1 byte negative", b(0x31, 0x05, 0x01, 0x01, 0xF6),
			SensorReport{Type: 1, Precision: 0, Size: 1, Raw: -10, Value: -10}},
		{"sensor power 4 bytes 3 decimals", b(0x31, 0x05, 0x04, 0x64, 0x00, 0x01, 0xE2, 0x40),
			SensorReport{Type: 4, Precision: 3, Size: 4, Raw: 123456, Value: 123.456}},
		{"sensor 4 bytes negative", b(0x31, 0x05, 0x0F, 0x24, 0xFF, 0xFF, 0xFF, 0x9C),
			SensorReport{Type: 0x0F, Precision: 1, Size: 4, Raw: -100, Value: -10}},
		{"sensor extra bytes", b(0x31, 0x05, 0x05, 0x01, 0x2D, 0x99, 0x99),
			SensorReport{Type: 5, Size: 1, Raw: 45, Value: 45}},
		{"sensor supported", b(0x31, 0x02, 0x11, 0x00, 0x01),
			SensorSupportedReport{Types: b(1, 5, 0x11)}},
		{"sensor supported scale", b(0x31, 0x06, 0x01, 0xF3),
			SensorSupportedScaleReport{Type: 1, Scales: b(0, 1)}},
		// Meter
		{"meter v1 kWh", b(0x32, 0x02, 0x01, 0x44, 0x00, 0x00, 0x30, 0x39),
			MeterReport{Type: 1, Scale: ScaleKWh, Precision: 2, Size: 4, Raw: 12345, Value: 123.45}},
		{"meter v3 W import with previous", b(0x32, 0x02, 0x21, 0x52, 0x03, 0xE8, 0x00, 0x3C, 0x01, 0xF4),
			MeterReport{Type: 1, RateType: RateImport, Scale: ScaleW, Precision: 2, Size: 2, Raw: 1000,
				Value: 10, DeltaTime: 60, HasPrevious: true, PreviousRaw: 500, PreviousValue: 5}},
		{"meter v3 delta 0 no previous", b(0x32, 0x02, 0x81, 0x21, 0xEA, 0x00, 0x00),
			MeterReport{Type: 1, Scale: ScaleV, Precision: 1, Size: 1, Raw: -22, Value: -2.2}},
		{"meter v3 scale bit 2 (A)", b(0x32, 0x02, 0x81, 0x09, 0x05, 0x00, 0x00),
			MeterReport{Type: 1, Scale: ScaleA, Size: 1, Raw: 5, Value: 5}},
		{"meter v4 kVarh via scale2", b(0x32, 0x02, 0x81, 0x19, 0x07, 0x00, 0x00, 0x01),
			MeterReport{Type: 1, Scale: ScaleKVarh, Size: 1, Raw: 7, Value: 7}},
		{"meter v4 kVar prev + scale2", b(0x32, 0x02, 0x81, 0x19, 0x07, 0x00, 0x0A, 0x06, 0x00),
			MeterReport{Type: 1, Scale: ScaleKVar, Size: 1, Raw: 7, Value: 7, DeltaTime: 10, HasPrevious: true, PreviousRaw: 6, PreviousValue: 6}},
		{"meter water export", b(0x32, 0x02, 0x43, 0x61, 0x0C, 0x00, 0x00),
			MeterReport{Type: MeterWater, RateType: RateExport, Scale: 0, Precision: 3, Size: 1, Raw: 12, Value: 0.012}},
		{"meter supported v3", b(0x32, 0x04, 0x81, 0x45),
			MeterSupportedReport{Type: 1, Reset: true, Scales: []int{0, 2, 6}}},
		{"meter supported v4 more scales", b(0x32, 0x04, 0xA1, 0x84, 0x01, 0x03),
			MeterSupportedReport{Type: 1, Reset: true, RateType: 1, Scales: []int{2, 7, 8}}},
		// Notification
		{"alarm v1", b(0x71, 0x05, 0x15, 0x01), NotificationReport{AlarmType: 0x15, AlarmLevel: 1, V1Only: true}},
		{"door open", b(0x71, 0x05, 0x00, 0x00, 0x00, 0xFF, 0x06, 0x16, 0x00),
			NotificationReport{Status: 0xFF, Type: NotifyAccessControl, Event: EventDoorOpen}},
		{"motion with sequence", b(0x71, 0x05, 0x00, 0x00, 0x00, 0xFF, 0x07, 0x08, 0x80, 0x2A),
			NotificationReport{Status: 0xFF, Type: NotifyHomeSecurity, Event: EventMotion, HasSequence: true, Sequence: 0x2A}},
		{"idle with event parameter", b(0x71, 0x05, 0x00, 0x00, 0x00, 0xFF, 0x07, 0x00, 0x01, 0x08),
			NotificationReport{Status: 0xFF, Type: NotifyHomeSecurity, Event: 0, Params: b(0x08)}},
		{"params and sequence", b(0x71, 0x05, 0x00, 0x00, 0x00, 0xFF, 0x06, 0x05, 0x82, 0x63, 0x03, 0x07),
			NotificationReport{Status: 0xFF, Type: 6, Event: 5, Params: b(0x63, 0x03), HasSequence: true, Sequence: 7}},
		{"notification v2 no properties", b(0x71, 0x05, 0x00, 0x00, 0x00, 0xFF, 0x05, 0x02),
			NotificationReport{Status: 0xFF, Type: NotifyWater, Event: EventWaterLeak}},
		{"notification supported", b(0x71, 0x08, 0x82, 0xC0, 0x00),
			NotificationSupportedReport{V1Alarm: true, Types: b(6, 7)}},
		{"event supported", b(0x71, 0x02, 0x06, 0x03, 0x00, 0x00, 0xC0),
			NotificationEventSupportedReport{Type: 6, Events: b(0x16, 0x17)}},
		// Battery
		{"battery v1", b(0x80, 0x03, 0x55), BatteryReport{Level: 85}},
		{"battery low", b(0x80, 0x03, 0xFF), BatteryReport{Level: BatteryLow}},
		{"battery v3", b(0x80, 0x03, 0x32, 0x61, 0x03),
			BatteryReport{Level: 50, HasV2: true, ChargingStatus: 1, Rechargeable: true, Replace: 1, LowTemperature: true, Disconnected: true}},
		// Wake Up
		{"wake up interval", b(0x84, 0x06, 0x00, 0x0E, 0x10, 0x01), WakeUpIntervalReport{Seconds: 3600, NodeID: 1}},
		{"wake up notification", b(0x84, 0x07), WakeUpNotification{}},
		{"wake up capabilities v2", b(0x84, 0x0A, 0, 0, 60, 0x01, 0x51, 0x80, 0, 0x0E, 0x10, 0, 0, 60),
			WakeUpIntervalCapabilitiesReport{Min: 60, Max: 86400, Default: 3600, Step: 60}},
		{"wake up capabilities v3", b(0x84, 0x0A, 0, 0, 60, 0x01, 0x51, 0x80, 0, 0x0E, 0x10, 0, 0, 60, 0x01),
			WakeUpIntervalCapabilitiesReport{Min: 60, Max: 86400, Default: 3600, Step: 60, HasOnDemand: true, OnDemand: true}},
		// Configuration
		{"config 1 byte negative", b(0x70, 0x06, 0x03, 0x01, 0xFE), ConfigurationReport{Param: 3, Size: 1, Value: -2}},
		{"config 2 bytes", b(0x70, 0x06, 0x0A, 0x02, 0x01, 0x2C), ConfigurationReport{Param: 10, Size: 2, Value: 300}},
		{"config 2 bytes negative", b(0x70, 0x06, 0x0A, 0x02, 0xFF, 0x38), ConfigurationReport{Param: 10, Size: 2, Value: -200}},
		{"config 4 bytes", b(0x70, 0x06, 0x0B, 0x04, 0x80, 0x00, 0x00, 0x00), ConfigurationReport{Param: 11, Size: 4, Value: -2147483648}},
		{"config name", b(0x70, 0x0B, 0x00, 0x03, 0x01, 'L', 'E', 'D'),
			ConfigurationTextReport{Command: ConfigurationCmdNameReport, Param: 3, ReportsToFollow: 1, Text: "LED"}},
		{"config info", b(0x70, 0x0D, 0x01, 0x00, 0x00, 'o', 'k'),
			ConfigurationTextReport{Command: ConfigurationCmdInfoReport, Param: 256, Text: "ok"}},
		{"config properties v3 signed", b(0x70, 0x0F, 0x00, 0x05, 0x02, 0xFF, 0x9C, 0x00, 0x64, 0x00, 0x00, 0x00, 0x06),
			ConfigurationPropertiesReport{Param: 5, Format: FormatSigned, Size: 2, Min: -100, Max: 100, Default: 0, Next: 6}},
		{"config properties v4 unsigned", b(0x70, 0x0F, 0x00, 0x05, 0xC9, 0x00, 0xFF, 0x80, 0x00, 0x00, 0x03),
			ConfigurationPropertiesReport{Param: 5, Format: FormatUnsigned, Size: 1, Min: 0, Max: 255, Default: 128,
				HasV4: true, AlteringCapabilities: true, ReadOnly: true, Advanced: true, NoBulkSupport: true}},
		{"config properties unassigned", b(0x70, 0x0F, 0x00, 0x00, 0x00, 0x00, 0x01),
			ConfigurationPropertiesReport{Next: 1}},
		{"config properties unassigned no next", b(0x70, 0x0F, 0x00, 0x07, 0x00),
			ConfigurationPropertiesReport{Param: 7}},
		// Association
		{"association report", b(0x85, 0x03, 0x01, 0x05, 0x00, 0x01, 0x07),
			AssociationReport{Group: 1, MaxNodes: 5, Nodes: b(1, 7)}},
		{"association report empty", b(0x85, 0x03, 0x02, 0x05, 0x00), AssociationReport{Group: 2, MaxNodes: 5}},
		{"association groupings", b(0x85, 0x06, 0x03), AssociationGroupingsReport{Groups: 3}},
		{"mc association report", b(0x8E, 0x03, 0x01, 0x0A, 0x00, 0x02, 0x00, 0x01, 0x01, 0x05, 0x83),
			MultiChannelAssociationReport{Group: 1, MaxNodes: 10, Nodes: b(2),
				Endpoints: []EndpointDest{{Node: 1, Endpoint: 1}, {Node: 5, Endpoint: 3, BitAddress: true}}}},
		{"mc association nodes only", b(0x8E, 0x03, 0x01, 0x0A, 0x00, 0x01),
			MultiChannelAssociationReport{Group: 1, MaxNodes: 10, Nodes: b(1)}},
		{"mc association groupings", b(0x8E, 0x06, 0x02), MultiChannelAssociationGroupingsReport{Groups: 2}},
		// Version
		{"version v1", b(0x86, 0x12, 0x03, 0x07, 0x12, 0x01, 0x02),
			VersionReport{LibraryType: 3, ProtocolVersion: FirmwareVersion{7, 0x12}, Firmwares: []FirmwareVersion{{1, 2}}}},
		{"version v2 two targets", b(0x86, 0x12, 0x03, 0x07, 0x12, 0x01, 0x02, 0x05, 0x01, 0x02, 0x00),
			VersionReport{LibraryType: 3, ProtocolVersion: FirmwareVersion{7, 0x12},
				Firmwares: []FirmwareVersion{{1, 2}, {2, 0}}, HasHardware: true, HardwareVersion: 5}},
		{"version v3 trailing", b(0x86, 0x12, 0x03, 0x07, 0x12, 0x01, 0x02, 0x05, 0x00, 0xAA),
			VersionReport{LibraryType: 3, ProtocolVersion: FirmwareVersion{7, 0x12},
				Firmwares: []FirmwareVersion{{1, 2}}, HasHardware: true, HardwareVersion: 5}},
		{"version cc report", b(0x86, 0x14, 0x25, 0x02), VersionCommandClassReport{Class: 0x25, Version: 2}},
		{"version capabilities", b(0x86, 0x16, 0x07), VersionCapabilitiesReport{true, true, true}},
		{"version get", b(0x86, 0x11), VersionGetCommand{}},
		{"version cc get", b(0x86, 0x13, 0x6C), VersionCommandClassGetCommand{Class: 0x6C}},
		// Manufacturer Specific
		{"manufacturer report", b(0x72, 0x05, 0x04, 0x60, 0x00, 0x02, 0x00, 0x88),
			ManufacturerSpecificReport{Manufacturer: 0x0460, ProductType: 2, ProductID: 0x88}},
		{"manufacturer get", b(0x72, 0x04), ManufacturerSpecificGetCommand{}},
		{"device specific", b(0x72, 0x07, 0x01, 0x03, 'A', 'B', 'C'),
			DeviceSpecificReport{Type: DeviceIDSerialNumber, Data: []byte("ABC")}},
		{"device specific binary", b(0x72, 0x07, 0x00, 0x22, 0xDE, 0xAD),
			DeviceSpecificReport{Type: 0, Format: 1, Data: b(0xDE, 0xAD)}},
		// Z-Wave Plus Info
		{"zwave plus report", b(0x5E, 0x02, 0x02, 0x05, 0x00, 0x07, 0x00, 0x07, 0x01),
			ZWavePlusInfoReport{Version: 2, RoleType: 5, InstallerIcon: 0x0700, UserIcon: 0x0701}},
		{"zwave plus get", b(0x5E, 0x01), ZWavePlusInfoGetCommand{}},
		// Multi Channel
		{"endpoint report v3", b(0x60, 0x08, 0x40, 0x02), MultiChannelEndPointReport{Identical: true, Individual: 2}},
		{"endpoint report v4", b(0x60, 0x08, 0x80, 0x03, 0x01), MultiChannelEndPointReport{Dynamic: true, Individual: 3, Aggregated: 1}},
		{"capability report", b(0x60, 0x0A, 0x02, 0x10, 0x01, 0x25, 0x32, 0x5E, 0xEF, 0x20),
			MultiChannelCapabilityReport{EndPoint: 2, Generic: 0x10, Specific: 1, Supported: b(0x25, 0x32, 0x5E), Controlled: b(0x20)}},
		{"encap", b(0x60, 0x0D, 0x02, 0x00, 0x25, 0x03, 0xFF),
			MultiChannelEncapsulation{Source: 2, Destination: 0, Command: b(0x25, 0x03, 0xFF)}},
		{"encap bit address", b(0x60, 0x0D, 0x00, 0x85, 0x25, 0x01, 0x00),
			MultiChannelEncapsulation{Source: 0, Destination: 5, BitAddress: true, Command: b(0x25, 0x01, 0x00)}},
		// Supervision
		{"supervision get", b(0x6C, 0x01, 0x85, 0x03, 0x25, 0x03, 0xFF),
			SupervisionGetCommand{StatusUpdates: true, SessionID: 5, Command: b(0x25, 0x03, 0xFF)}},
		{"supervision report success", b(0x6C, 0x02, 0x05, 0xFF, 0x00), SupervisionReport{SessionID: 5, Status: SupervisionSuccess}},
		{"supervision report working", b(0x6C, 0x02, 0xBF, 0x01, 0x0A),
			SupervisionReport{MoreStatusUpdates: true, SessionID: 0x3F, Status: SupervisionWorking, Duration: Seconds(10)}},
		{"supervision report v2 wake up", b(0x6C, 0x02, 0x41, 0x00, 0x00), SupervisionReport{WakeUpRequest: true, SessionID: 1}},
		// Central Scene
		{"scene pressed", b(0x5B, 0x03, 0x11, 0x00, 0x01), CentralSceneNotification{Sequence: 0x11, Scene: 1}},
		{"scene held slow refresh", b(0x5B, 0x03, 0x12, 0x82, 0x02), CentralSceneNotification{Sequence: 0x12, KeyAttribute: KeyHeldDown, SlowRefresh: true, Scene: 2}},
		{"scene 5x", b(0x5B, 0x03, 0x01, 0x06, 0x03), CentralSceneNotification{Sequence: 1, KeyAttribute: KeyPressed5x, Scene: 3}},
		{"scene supported v1", b(0x5B, 0x02, 0x04), CentralSceneSupportedReport{Scenes: 4}},
		{"scene supported identical", b(0x5B, 0x02, 0x04, 0x83, 0x7F),
			CentralSceneSupportedReport{Scenes: 4, SlowRefresh: true, Identical: true, KeyAttributes: [][]byte{{0, 1, 2, 3, 4, 5, 6}}}},
		{"scene supported per scene", b(0x5B, 0x02, 0x02, 0x02, 0x07, 0x01),
			CentralSceneSupportedReport{Scenes: 2, KeyAttributes: [][]byte{{0, 1, 2}, {0}}}},
		{"scene configuration", b(0x5B, 0x06, 0x80), CentralSceneConfigurationReport{SlowRefresh: true}},
		// Unknown
		{"unknown class", b(0x33, 0x03, 0x02, 0xFF), Unknown{Class: 0x33, Command: 0x03, Payload: b(0x02, 0xFF)}},
		{"unknown command of known class", b(0x25, 0x7F, 0x01), Unknown{Class: 0x25, Command: 0x7F, Payload: b(0x01)}},
		{"S2 is not decoded here", b(0x9F, 0x01, 0x22), Unknown{Class: 0x9F, Command: 0x01, Payload: b(0x22)}},
		{"no-op single byte", b(0x00), Unknown{Class: 0x00}},
		{"get without payload", b(0x25, 0x02), Unknown{Class: 0x25, Command: 0x02}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode(tt.in)
			if err != nil {
				t.Fatalf("Decode(% X): %v", tt.in, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Decode(% X)\n got %#v\nwant %#v", tt.in, got, tt.want)
			}
			if got.CC() != tt.in[0] || (len(tt.in) > 1 && got.Cmd() != tt.in[1]) {
				t.Fatalf("CC/Cmd = %02X/%02X, frame % X", got.CC(), got.Cmd(), tt.in)
			}
		})
	}
}

func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want error
	}{
		{"empty", b(), ErrTruncated},
		{"known class no command", b(0x25), ErrTruncated},
		{"basic set", b(0x20, 0x01), ErrTruncated},
		{"basic report", b(0x20, 0x03), ErrTruncated},
		{"binary report", b(0x25, 0x03), ErrTruncated},
		{"multilevel report", b(0x26, 0x03), ErrTruncated},
		{"multilevel start", b(0x26, 0x04, 0x00), ErrTruncated},
		{"sensor no level", b(0x31, 0x05, 0x01), ErrTruncated},
		{"sensor short value", b(0x31, 0x05, 0x01, 0x22, 0x00), ErrTruncated},
		{"sensor size 3", b(0x31, 0x05, 0x01, 0x23, 0x00, 0x00, 0x00), ErrInvalid},
		{"sensor size 0", b(0x31, 0x05, 0x01, 0x20), ErrInvalid},
		{"sensor supported", b(0x31, 0x02), ErrTruncated},
		{"sensor supported scale", b(0x31, 0x06, 0x01), ErrTruncated},
		{"meter short value", b(0x32, 0x02, 0x01, 0x44, 0x00), ErrTruncated},
		{"meter missing previous", b(0x32, 0x02, 0x01, 0x42, 0x00, 0x01, 0x00, 0x05, 0x00), ErrTruncated},
		{"meter supported", b(0x32, 0x04, 0x01), ErrTruncated},
		{"notification 1 byte", b(0x71, 0x05, 0x00), ErrTruncated},
		{"notification 5 bytes", b(0x71, 0x05, 0, 0, 0, 0xFF, 0x06), ErrTruncated},
		{"notification params", b(0x71, 0x05, 0, 0, 0, 0xFF, 0x06, 0x05, 0x02, 0x01), ErrTruncated},
		{"notification sequence", b(0x71, 0x05, 0, 0, 0, 0xFF, 0x06, 0x05, 0x80), ErrTruncated},
		{"notification supported mask", b(0x71, 0x08, 0x02, 0x00), ErrTruncated},
		{"event supported", b(0x71, 0x02, 0x06), ErrTruncated},
		{"battery", b(0x80, 0x03), ErrTruncated},
		{"wake up interval", b(0x84, 0x06, 0x00, 0x0E, 0x10), ErrTruncated},
		{"wake up capabilities", b(0x84, 0x0A, 0, 0, 60, 0, 0, 60, 0, 0, 60, 0, 0), ErrTruncated},
		{"config size 3", b(0x70, 0x06, 0x01, 0x03, 0, 0, 0), ErrInvalid},
		{"config short value", b(0x70, 0x06, 0x01, 0x04, 0, 0, 0), ErrTruncated},
		{"config name", b(0x70, 0x0B, 0x00, 0x01), ErrTruncated},
		{"config properties values", b(0x70, 0x0F, 0x00, 0x01, 0x02, 0x00, 0x00, 0x00), ErrTruncated},
		{"config properties next", b(0x70, 0x0F, 0x00, 0x01, 0x01, 0x00, 0x01, 0x00, 0x00), ErrTruncated},
		{"config properties size 3", b(0x70, 0x0F, 0x00, 0x01, 0x03), ErrInvalid},
		{"association report", b(0x85, 0x03, 0x01, 0x05), ErrTruncated},
		{"mc association odd endpoints", b(0x8E, 0x03, 0x01, 0x05, 0x00, 0x00, 0x02), ErrTruncated},
		{"version report", b(0x86, 0x12, 0x03, 0x07, 0x12, 0x01), ErrTruncated},
		{"version targets", b(0x86, 0x12, 0x03, 0x07, 0x12, 0x01, 0x02, 0x05, 0x02, 0x01, 0x00), ErrTruncated},
		{"version cc report", b(0x86, 0x14, 0x25), ErrTruncated},
		{"manufacturer", b(0x72, 0x05, 0x00, 0x01, 0x00, 0x02, 0x00), ErrTruncated},
		{"device specific data", b(0x72, 0x07, 0x01, 0x04, 'A'), ErrTruncated},
		{"zwave plus", b(0x5E, 0x02, 0x02, 0x05, 0x00, 0x07, 0x00, 0x07), ErrTruncated},
		{"endpoint report", b(0x60, 0x08, 0x00), ErrTruncated},
		{"capability report", b(0x60, 0x0A, 0x01, 0x10), ErrTruncated},
		{"encap without inner", b(0x60, 0x0D, 0x01, 0x00), ErrTruncated},
		{"supervision get length", b(0x6C, 0x01, 0x01, 0x03, 0x25, 0x01), ErrTruncated},
		{"supervision report", b(0x6C, 0x02, 0x01, 0xFF), ErrTruncated},
		{"scene notification", b(0x5B, 0x03, 0x01, 0x00), ErrTruncated},
		{"scene supported masks", b(0x5B, 0x02, 0x03, 0x02, 0x07, 0x07), ErrTruncated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode(tt.in)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Decode(% X) = %#v, %v; want %v", tt.in, got, err, tt.want)
			}
		})
	}
}

func TestEncoders(t *testing.T) {
	mustCfg := func(p byte, v int64, s int) []byte {
		out, err := ConfigurationSet(p, v, s)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	mustSup := func(id byte, u bool, c []byte) []byte {
		out, err := SupervisionGet(id, u, c)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	tests := []struct {
		name      string
		got, want []byte
	}{
		{"basic set", BasicSet(0x63), b(0x20, 0x01, 0x63)},
		{"basic get", BasicGet(), b(0x20, 0x02)},
		{"binary on", BinarySwitchSet(true, Duration{}), b(0x25, 0x01, 0xFF, 0x00)},
		{"binary off default", BinarySwitchSet(false, DurationDefault), b(0x25, 0x01, 0x00, 0xFF)},
		{"binary get", BinarySwitchGet(), b(0x25, 0x02)},
		{"multilevel set", MultilevelSwitchSet(50, Seconds(10)), b(0x26, 0x01, 0x32, 0x0A)},
		{"multilevel restore", MultilevelSwitchSet(LevelOn, Seconds(90*60)), b(0x26, 0x01, 0xFF, 0x7F+90)},
		{"multilevel get", MultilevelSwitchGet(), b(0x26, 0x02)},
		{"multilevel start up", MultilevelSwitchStartLevelChange(false, true, 0, Seconds(5)), b(0x26, 0x04, 0x20, 0x00, 0x05)},
		{"multilevel start down", MultilevelSwitchStartLevelChange(true, false, 0x63, DurationDefault), b(0x26, 0x04, 0x40, 0x63, 0xFF)},
		{"multilevel stop", MultilevelSwitchStopLevelChange(), b(0x26, 0x05)},
		{"sensor get", MultilevelSensorGet(SensorAirTemperature, 1), b(0x31, 0x04, 0x01, 0x08)},
		{"sensor get default", MultilevelSensorGetDefault(), b(0x31, 0x04)},
		{"sensor supported get", MultilevelSensorSupportedGet(), b(0x31, 0x01)},
		{"sensor scale get", MultilevelSensorSupportedScaleGet(0x05), b(0x31, 0x03, 0x05)},
		{"meter get W", MeterGet(ScaleW, RateUnspecified), b(0x32, 0x01, 0x10)},
		{"meter get A", MeterGet(ScaleA, RateImport), b(0x32, 0x01, 0x68)},
		{"meter get kVarh", MeterGet(ScaleKVarh, RateExport), b(0x32, 0x01, 0xB8, 0x01)},
		{"meter get default", MeterGetDefault(), b(0x32, 0x01)},
		{"meter supported get", MeterSupportedGet(), b(0x32, 0x03)},
		{"meter reset", MeterReset(), b(0x32, 0x05)},
		{"notification get", NotificationGet(NotifyAccessControl, 0), b(0x71, 0x04, 0x00, 0x06, 0x00)},
		{"notification get v1", NotificationGetV1(0x15), b(0x71, 0x04, 0x15)},
		{"notification set on", NotificationSet(NotifyHomeSecurity, true), b(0x71, 0x06, 0x07, 0xFF)},
		{"notification set off", NotificationSet(NotifySmoke, false), b(0x71, 0x06, 0x01, 0x00)},
		{"notification supported get", NotificationSupportedGet(), b(0x71, 0x07)},
		{"event supported get", NotificationEventSupportedGet(6), b(0x71, 0x01, 0x06)},
		{"battery get", BatteryGet(), b(0x80, 0x02)},
		{"wake up set", WakeUpIntervalSet(86400, 1), b(0x84, 0x04, 0x01, 0x51, 0x80, 0x01)},
		{"wake up get", WakeUpIntervalGet(), b(0x84, 0x05)},
		{"wake up nmi", WakeUpNoMoreInformation(), b(0x84, 0x08)},
		{"wake up caps get", WakeUpIntervalCapabilitiesGet(), b(0x84, 0x09)},
		{"config set 1", mustCfg(3, 10, 1), b(0x70, 0x04, 0x03, 0x01, 0x0A)},
		{"config set 1 negative", mustCfg(3, -1, 1), b(0x70, 0x04, 0x03, 0x01, 0xFF)},
		{"config set 1 unsigned 200", mustCfg(3, 200, 1), b(0x70, 0x04, 0x03, 0x01, 0xC8)},
		{"config set 2 negative", mustCfg(4, -300, 2), b(0x70, 0x04, 0x04, 0x02, 0xFE, 0xD4)},
		{"config set 4", mustCfg(5, 0x12345678, 4), b(0x70, 0x04, 0x05, 0x04, 0x12, 0x34, 0x56, 0x78)},
		{"config set 4 min", mustCfg(5, -2147483648, 4), b(0x70, 0x04, 0x05, 0x04, 0x80, 0, 0, 0)},
		{"config set 4 unsigned max", mustCfg(5, 0xFFFFFFFF, 4), b(0x70, 0x04, 0x05, 0x04, 0xFF, 0xFF, 0xFF, 0xFF)},
		{"config default", ConfigurationSetDefault(7), b(0x70, 0x04, 0x07, 0x81, 0x00)},
		{"config get", ConfigurationGet(7), b(0x70, 0x05, 0x07)},
		{"config reset all", ConfigurationDefaultReset(), b(0x70, 0x01)},
		{"config name get", ConfigurationNameGet(0x0102), b(0x70, 0x0A, 0x01, 0x02)},
		{"config info get", ConfigurationInfoGet(3), b(0x70, 0x0C, 0x00, 0x03)},
		{"config properties get", ConfigurationPropertiesGet(0), b(0x70, 0x0E, 0x00, 0x00)},
		{"association set", AssociationSet(1, 1, 5), b(0x85, 0x01, 0x01, 0x01, 0x05)},
		{"association remove all", AssociationRemove(2), b(0x85, 0x04, 0x02)},
		{"association get", AssociationGet(1), b(0x85, 0x02, 0x01)},
		{"association groupings get", AssociationGroupingsGet(), b(0x85, 0x05)},
		{"mca set nodes only", MultiChannelAssociationSet(1, b(1), nil), b(0x8E, 0x01, 0x01, 0x01)},
		{"mca set endpoints", MultiChannelAssociationSet(1, nil, []EndpointDest{{Node: 1, Endpoint: 0}, {Node: 4, Endpoint: 3, BitAddress: true}}),
			b(0x8E, 0x01, 0x01, 0x00, 0x01, 0x00, 0x04, 0x83)},
		{"mca remove", MultiChannelAssociationRemove(1, b(2), []EndpointDest{{Node: 1, Endpoint: 1}}), b(0x8E, 0x04, 0x01, 0x02, 0x00, 0x01, 0x01)},
		{"mca get", MultiChannelAssociationGet(3), b(0x8E, 0x02, 0x03)},
		{"mca groupings get", MultiChannelAssociationGroupingsGet(), b(0x8E, 0x05)},
		{"version get", VersionGet(), b(0x86, 0x11)},
		{"version cc get", VersionCommandClassGet(0x26), b(0x86, 0x13, 0x26)},
		{"version caps get", VersionCapabilitiesGet(), b(0x86, 0x15)},
		{"version cc reply", VersionCommandClassReply(0x6C, 2), b(0x86, 0x14, 0x6C, 0x02)},
		{"manufacturer get", ManufacturerSpecificGet(), b(0x72, 0x04)},
		{"device specific get", DeviceSpecificGet(DeviceIDSerialNumber), b(0x72, 0x06, 0x01)},
		{"zwave plus get", ZWavePlusInfoGet(), b(0x5E, 0x01)},
		{"endpoint get", MultiChannelEndPointGet(), b(0x60, 0x07)},
		{"capability get", MultiChannelCapabilityGet(2), b(0x60, 0x09, 0x02)},
		{"encap", MultiChannelEncap(0, 2, BinarySwitchGet()), b(0x60, 0x0D, 0x00, 0x02, 0x25, 0x02)},
		{"encap bit address", MultiChannelEncapBitAddress(0, 0x05, BinarySwitchSet(true, Duration{})), b(0x60, 0x0D, 0x00, 0x85, 0x25, 0x01, 0xFF, 0x00)},
		{"supervision get", mustSup(5, true, BasicSet(0xFF)), b(0x6C, 0x01, 0x85, 0x03, 0x20, 0x01, 0xFF)},
		{"supervision get session wraps", mustSup(0x41, false, BasicGet()), b(0x6C, 0x01, 0x01, 0x02, 0x20, 0x02)},
		{"supervision reply", SupervisionReply(5, false, SupervisionSuccess, Duration{}), b(0x6C, 0x02, 0x05, 0xFF, 0x00)},
		{"scene supported get", CentralSceneSupportedGet(), b(0x5B, 0x01)},
		{"scene config set", CentralSceneConfigurationSet(true), b(0x5B, 0x04, 0x80)},
		{"scene config set off", CentralSceneConfigurationSet(false), b(0x5B, 0x04, 0x00)},
		{"scene config get", CentralSceneConfigurationGet(), b(0x5B, 0x05)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !bytes.Equal(tt.got, tt.want) {
				t.Fatalf("got % X, want % X", tt.got, tt.want)
			}
		})
	}
}

func TestEncoderErrors(t *testing.T) {
	for _, c := range []struct {
		v    int64
		size int
	}{{256, 1}, {-129, 1}, {65536, 2}, {-32769, 2}, {1 << 32, 4}, {-(1 << 31) - 1, 4}, {1, 3}, {1, 0}, {1, 8}} {
		if _, err := ConfigurationSet(1, c.v, c.size); !errors.Is(err, ErrInvalid) {
			t.Errorf("ConfigurationSet(%d, size %d) err = %v", c.v, c.size, err)
		}
	}
	if _, err := SupervisionGet(1, false, make([]byte, 256)); !errors.Is(err, ErrInvalid) {
		t.Errorf("SupervisionGet with 256 bytes: %v", err)
	}
}

func TestRoundTrips(t *testing.T) {
	// Encapsulated commands decode through Inner.
	r, err := Decode(MultiChannelEncap(3, 0, b(0x31, 0x05, 0x01, 0x22, 0x00, 0xD7)))
	if err != nil {
		t.Fatal(err)
	}
	in, err := r.(MultiChannelEncapsulation).Inner()
	if err != nil || in.(SensorReport).Value != 21.5 {
		t.Fatalf("inner = %#v, %v", in, err)
	}
	sg, _ := SupervisionGet(9, false, b(0x71, 0x05, 0, 0, 0, 0xFF, 0x06, 0x17, 0x00))
	r, err = Decode(sg)
	if err != nil {
		t.Fatal(err)
	}
	in, err = r.(SupervisionGetCommand).Inner()
	if err != nil || in.(NotificationReport).EventName() != "window/door closed" {
		t.Fatalf("inner = %#v, %v", in, err)
	}
	// Configuration Set bytes decode back through the Report layout.
	for _, c := range []struct {
		v    int64
		size int
	}{{-1, 1}, {127, 1}, {-32768, 2}, {1234, 2}, {-123456, 4}, {2147483647, 4}} {
		set, _ := ConfigurationSet(9, c.v, c.size)
		set[1] = ConfigurationCmdReport
		r, err := Decode(set)
		if err != nil || r.(ConfigurationReport).Value != c.v {
			t.Errorf("round trip %d/%d: %#v, %v", c.v, c.size, r, err)
		}
	}
	// Decoded slices do not alias the input.
	frame := b(0x85, 0x03, 0x01, 0x05, 0x00, 0x01)
	r, _ = Decode(frame)
	frame[5] = 0x09
	if r.(AssociationReport).Nodes[0] != 1 {
		t.Fatal("Nodes aliases the input buffer")
	}
}

func TestDuration(t *testing.T) {
	enc := []struct {
		d    Duration
		want byte
	}{
		{Duration{}, 0x00}, {Seconds(-5), 0x00}, {Seconds(1), 0x01}, {Seconds(127), 0x7F},
		{Seconds(128), 0x82}, {Seconds(180), 0x82}, {Seconds(60 * 60), 0x7F + 60}, {Seconds(127 * 60), 0xFE},
		{Seconds(500 * 60), 0xFE}, {DurationDefault, 0xFF}, {DurationUnknown, 0xFE},
	}
	for _, c := range enc {
		if got := c.d.Byte(); got != c.want {
			t.Errorf("%+v.Byte() = %02X, want %02X", c.d, got, c.want)
		}
	}
	dec := []struct {
		b    byte
		want Duration
	}{
		{0x00, Duration{}}, {0x7F, Seconds(127)}, {0x80, Seconds(60)}, {0xFD, Seconds(126 * 60)},
		{0xFE, DurationUnknown}, {0xFF, DurationDefault},
	}
	for _, c := range dec {
		if got := DecodeDuration(c.b); got != c.want {
			t.Errorf("DecodeDuration(%02X) = %+v, want %+v", c.b, got, c.want)
		}
	}
}

func TestLevels(t *testing.T) {
	for p, want := range map[int]byte{-1: 0, 0: 0, 1: 1, 50: 50, 99: 99, 100: 99, 200: 99} {
		if got := PercentToLevel(p); got != want {
			t.Errorf("PercentToLevel(%d) = %d, want %d", p, got, want)
		}
	}
	for l, want := range map[byte]int{0: 0, 50: 50, 98: 98, 99: 100, 0xFF: 100, 0xFE: -1, 0x64: -1} {
		if got := LevelToPercent(l); got != want {
			t.Errorf("LevelToPercent(%d) = %d, want %d", l, got, want)
		}
	}
	if IsOn(0) || IsOn(LevelUnknown) || !IsOn(1) || !IsOn(LevelOn) {
		t.Error("IsOn")
	}
}

func TestNamesAndUnits(t *testing.T) {
	str := []struct{ got, want string }{
		{Name(BinarySwitch), "Binary Switch"},
		{Name(0xF0), "0xF0"},
		{SensorTypeName(SensorIlluminance), "illuminance"},
		{SensorTypeName(0xEE), "type_0xEE"},
		{SensorUnit(SensorAirTemperature, 0), "°C"},
		{SensorUnit(SensorAirTemperature, 1), "°F"},
		{SensorUnit(SensorIlluminance, 1), "lux"},
		{SensorUnit(SensorHumidity, 0), "%"},
		{SensorUnit(SensorPower, 0), "W"},
		{SensorUnit(SensorVoltage, 0), "V"},
		{SensorUnit(SensorCurrent, 0), "A"},
		{SensorUnit(SensorCO2, 0), "ppm"},
		{SensorUnit(SensorUltraviolet, 0), ""},
		{SensorUnit(SensorCO2, 3), ""},
		{(SensorReport{Type: 5, Scale: 0}).Unit(), "%"},
		{MeterTypeName(MeterGas), "gas"},
		{MeterUnit(MeterElectric, ScaleKWh), "kWh"},
		{MeterUnit(MeterElectric, ScaleKVAh), "kVAh"},
		{MeterUnit(MeterElectric, ScaleW), "W"},
		{MeterUnit(MeterElectric, ScalePulse), "pulse"},
		{MeterUnit(MeterElectric, ScaleV), "V"},
		{MeterUnit(MeterElectric, ScaleA), "A"},
		{MeterUnit(MeterElectric, ScalePowerFactor), "PF"},
		{MeterUnit(MeterElectric, ScaleKVar), "kVar"},
		{MeterUnit(MeterElectric, ScaleKVarh), "kVarh"},
		{MeterUnit(MeterWater, 2), "gal"},
		{MeterUnit(MeterElectric, 20), ""},
		{NotificationTypeName(NotifyAccessControl), "access_control"},
		{NotificationEventName(NotifyAccessControl, 0x16), "window/door open"},
		{NotificationEventName(NotifyHomeSecurity, 0x03), "tampering, cover removed"},
		{NotificationEventName(NotifySmoke, 0x02), "smoke detected"},
		{NotificationEventName(NotifyCO, 0x02), "carbon monoxide detected"},
		{NotificationEventName(NotifyWater, 0x02), "water leak detected"},
		{NotificationEventName(NotifyPowerManagement, 0x02), "ac mains disconnected"},
		{NotificationEventName(NotifySystem, 0x05), "heartbeat"},
		{NotificationEventName(NotifyHomeSecurity, EventIdle), "idle"},
		{NotificationEventName(NotifyHomeSecurity, 0x77), ""},
		{SupervisionStatusName(SupervisionSuccess), "success"},
		{SupervisionStatusName(0x10), "0x10"},
		{KeyAttributeName(KeyHeldDown), "held"},
		{KeyAttributeName(KeyPressed2x), "pressed_2x"},
		{KeyAttributeName(KeyPressed5x), "pressed_5x"},
	}
	for _, c := range str {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	for name, want := range map[string]byte{"temperature": 1, "luminance": 3, "illuminance": 3, "co2": 0x11, "ultraviolet": 0x1B} {
		if got, ok := SensorTypeByName(name); !ok || got != want {
			t.Errorf("SensorTypeByName(%q) = %d, %v", name, got, ok)
		}
	}
	if _, ok := SensorTypeByName("nope"); ok {
		t.Error("SensorTypeByName(nope) found")
	}
	if (BatteryReport{Level: BatteryLow}).Percent() != 0 || !(BatteryReport{Level: BatteryLow}).Low() ||
		(BatteryReport{Level: 80}).Percent() != 80 {
		t.Error("battery helpers")
	}
	if got := (ConfigurationReport{Size: 1, Value: -1}).Unsigned(); got != 255 {
		t.Errorf("Unsigned = %d", got)
	}
	if got := (ConfigurationReport{Size: 4, Value: -1}).Unsigned(); got != 0xFFFFFFFF {
		t.Errorf("Unsigned = %d", got)
	}
	cs := CentralSceneSupportedReport{Scenes: 2, KeyAttributes: [][]byte{{0}, {0, 1}}}
	if !bytes.Equal(cs.Attributes(2), b(0, 1)) || cs.Attributes(3) != nil {
		t.Error("CentralSceneSupportedReport.Attributes")
	}
}

func TestSupported(t *testing.T) {
	mvp := b(Basic, BinarySwitch, MultilevelSwitch, MultilevelSensor, Meter, Notification, Battery, WakeUp,
		Configuration, Association, MultiChannelAssociation, Version, ManufacturerSpecific, ZWavePlusInfo,
		MultiChannel, Supervision, CentralScene)
	for _, c := range mvp {
		if !Supports(c) {
			t.Errorf("Supports(%s) = false", Name(c))
		}
	}
	if len(Supported()) != len(mvp) {
		t.Errorf("Supported() = % X", Supported())
	}
	if Supports(Security2) || Supports(ColorSwitch) {
		t.Error("S2 or Color Switch reported as decoded")
	}
	if got := Unsupported(b(0x25, 0x33, 0x9F, 0x86)); !bytes.Equal(got, b(0x33, 0x9F)) {
		t.Errorf("Unsupported = % X", got)
	}
	sup, ctl := ParseCCList(b(0x5E, 0xF1, 0x00, 0x25, 0xEF, 0x20, 0x26))
	if !bytes.Equal(sup, b(0x5E, 0x25)) || !bytes.Equal(ctl, b(0x20, 0x26)) {
		t.Errorf("ParseCCList = % X / % X", sup, ctl)
	}
}
