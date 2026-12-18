package cc

import (
	"bytes"
	"reflect"
	"testing"
)

// Byte examples from Z-Wave JS (MIT, Copyright (c) 2018-2024 AlCalzone),
// packages/zwave-js/src/lib/test/cc/<Class>CC.test.ts at commit
// a4e95585024b56ec7e3d7b342e204f6cb88b2519. Only the bytes and expected values were taken.

func TestZJSEncode(t *testing.T) {
	for _, c := range []struct {
		src  string // test file, the "<Class>CC" part
		got  []byte
		want []byte
	}{
		{"Basic", BasicGet(), []byte{0x20, 0x02}},
		{"Basic", BasicSet(55), []byte{0x20, 0x01, 55}},
		{"BinarySwitch", BinarySwitchGet(), []byte{0x25, 0x02}},
		{"BinarySwitch", BinarySwitchSet(false, DurationDefault), []byte{0x25, 0x01, 0x00, 0xFF}},
		{"MultilevelSwitch", MultilevelSwitchGet(), []byte{0x26, 0x02}},
		{"MultilevelSwitch", MultilevelSwitchSet(55, DurationDefault), []byte{0x26, 0x01, 55, 0xFF}},
		{"MultilevelSwitch", MultilevelSwitchStopLevelChange(), []byte{0x26, 0x05}},
		{"MultilevelSwitch", MultilevelSwitchStartLevelChange(true, true, 50, Seconds(3)), []byte{0x26, 0x04, 0x60, 50, 3}},
		{"Association", AssociationGroupingsGet(), []byte{0x85, 0x05}},
		{"Association", AssociationSet(5, 1, 2, 5), []byte{0x85, 0x01, 5, 1, 2, 5}},
		{"Association", AssociationGet(9), []byte{0x85, 0x02, 9}},
		{"Association", AssociationRemove(5, 1, 2, 5), []byte{0x85, 0x04, 5, 1, 2, 5}},
		{"Association", AssociationRemove(5), []byte{0x85, 0x04, 5}},
		{"MultiChannelAssociation", MultiChannelAssociationGroupingsGet(), []byte{0x8E, 0x05}},
		{"MultiChannelAssociation", MultiChannelAssociationSet(5, []byte{1, 2, 5}, nil), []byte{0x8E, 0x01, 5, 1, 2, 5}},
		{"MultiChannelAssociation", MultiChannelAssociationSet(5, nil, zjsEndpoints), []byte{0x8E, 0x01, 5, 0, 5, 1, 7, 0xD7}},
		{"MultiChannelAssociation", MultiChannelAssociationSet(5, []byte{1, 2, 3}, zjsEndpoints), []byte{0x8E, 0x01, 5, 1, 2, 3, 0, 5, 1, 7, 0xD7}},
		{"MultiChannelAssociation", MultiChannelAssociationGet(9), []byte{0x8E, 0x02, 9}},
		{"MultiChannelAssociation", MultiChannelAssociationRemove(5, []byte{1, 2, 5}, nil), []byte{0x8E, 0x04, 5, 1, 2, 5}},
		{"MultiChannelAssociation", MultiChannelAssociationRemove(5, nil, zjsEndpoints), []byte{0x8E, 0x04, 5, 0, 5, 1, 7, 0xD7}},
		{"MultiChannelAssociation", MultiChannelAssociationRemove(5, []byte{1, 2, 3}, zjsEndpoints), []byte{0x8E, 0x04, 5, 1, 2, 3, 0, 5, 1, 7, 0xD7}},
		{"MultiChannelAssociation", MultiChannelAssociationRemove(5, nil, nil), []byte{0x8E, 0x04, 5}},
		{"Battery", BatteryGet(), []byte{0x80, 0x02}},
		{"CentralScene", CentralSceneConfigurationGet(), []byte{0x5B, 0x05}},
		{"CentralScene", CentralSceneConfigurationSet(true), []byte{0x5B, 0x04, 0x80}},
		{"CentralScene", CentralSceneConfigurationSet(false), []byte{0x5B, 0x04, 0x00}},
		{"CentralScene", CentralSceneSupportedGet(), []byte{0x5B, 0x01}},
		{"Meter", MeterGetDefault(), []byte{0x32, 0x01}},
		{"Meter", MeterGet(3, RateUnspecified), []byte{0x32, 0x01, 0x18}},
		{"Meter", MeterGet(6, RateUnspecified), []byte{0x32, 0x01, 0x30}},
		{"Meter", MeterSupportedGet(), []byte{0x32, 0x03}},
		{"Meter", MeterReset(), []byte{0x32, 0x05}},
		{"MultiChannel", MultiChannelEndPointGet(), []byte{0x60, 0x07}},
		{"MultiChannel", MultiChannelCapabilityGet(7), []byte{0x60, 0x09, 7}},
		{"MultiChannel", MultiChannelEncap(0, 7, BasicSet(5)), []byte{0x60, 0x0D, 0, 7, 0x20, 0x01, 5}},
	} {
		if !bytes.Equal(c.got, c.want) {
			t.Errorf("%sCC.test.ts: % x, want % x", c.src, c.got, c.want)
		}
	}
}

// node 5 end point 1; node 7 end points 1, 2, 3, 5, 7 by bit address
var zjsEndpoints = []EndpointDest{{Node: 5, Endpoint: 1}, {Node: 7, Endpoint: 0x57, BitAddress: true}}

func TestZJSDecode(t *testing.T) {
	for _, c := range []struct {
		src  string
		in   []byte
		want Report
	}{
		{"Basic", []byte{0x20, 0x03, 55}, BasicReport{LevelReport{Current: 55}}},
		{"Basic", []byte{0x20, 0x03, 55, 66, 1}, BasicReport{LevelReport{Current: 55, HasTarget: true, Target: 66, Duration: Seconds(1)}}},
		{"BinarySwitch", []byte{0x25, 0x03, 0xFF}, BinarySwitchReport{LevelReport{Current: 0xFF}}},
		{"BinarySwitch", []byte{0x25, 0x03, 0xFF, 0x00, 1}, BinarySwitchReport{LevelReport{Current: 0xFF, HasTarget: true, Target: 0, Duration: Seconds(1)}}},
		{"MultilevelSwitch", []byte{0x26, 0x03, 55}, MultilevelSwitchReport{LevelReport{Current: 55}}},
		{"MultilevelSwitch", []byte{0x26, 0x03, 55, 66, 1}, MultilevelSwitchReport{LevelReport{Current: 55, HasTarget: true, Target: 66, Duration: Seconds(1)}}},
		{"Association", []byte{0x85, 0x06, 7}, AssociationGroupingsReport{Groups: 7}},
		{"Association", []byte{0x85, 0x03, 5, 9, 0, 1, 2, 5}, AssociationReport{Group: 5, MaxNodes: 9, Nodes: []byte{1, 2, 5}}},
		{"MultiChannelAssociation", []byte{0x8E, 0x06, 7}, MultiChannelAssociationGroupingsReport{Groups: 7}},
		{"MultiChannelAssociation", []byte{0x8E, 0x03, 5, 9, 0, 1, 2, 5}, MultiChannelAssociationReport{Group: 5, MaxNodes: 9, Nodes: []byte{1, 2, 5}}},
		{"MultiChannelAssociation", []byte{0x8E, 0x03, 5, 9, 0, 0, 5, 1, 7, 0xD7}, MultiChannelAssociationReport{Group: 5, MaxNodes: 9, Endpoints: zjsEndpoints}},
		{"MultiChannelAssociation", []byte{0x8E, 0x03, 5, 9, 0, 1, 5, 9, 0, 5, 1, 7, 0xD7}, MultiChannelAssociationReport{Group: 5, MaxNodes: 9, Nodes: []byte{1, 5, 9}, Endpoints: zjsEndpoints}},
		{"Battery", []byte{0x80, 0x03, 55}, BatteryReport{Level: 55}},
		{"Battery", []byte{0x80, 0x03, 0xFF}, BatteryReport{Level: BatteryLow}},
		{"Battery", []byte{0x80, 0x03, 55, 0x3C, 1}, BatteryReport{Level: 55, HasV2: true, Rechargeable: true, Backup: true, Overheating: true, LowFluid: true, Disconnected: true}},
		{"Battery", []byte{0x80, 0x03, 55, 0x80, 0}, BatteryReport{Level: 55, HasV2: true, ChargingStatus: 2}},
		// Z-Wave JS reads 0b11 as "replace now" (bit 1); Replace keeps the raw field
		{"Battery", []byte{0x80, 0x03, 55, 0x03, 0}, BatteryReport{Level: 55, HasV2: true, Replace: 3}},
		{"CentralScene", []byte{0x5B, 0x06, 0x80}, CentralSceneConfigurationReport{SlowRefresh: true}},
		{"CentralScene", []byte{0x5B, 0x02, 2, 0x84, 0x01, 0x03, 0x15, 0x00}, CentralSceneSupportedReport{Scenes: 2, SlowRefresh: true, KeyAttributes: [][]byte{{0, 8, 9}, {0, 2, 4}}}},
		{"CentralScene", []byte{0x5B, 0x03, 7, 0x80 | KeyHeldDown, 8}, CentralSceneNotification{Sequence: 7, KeyAttribute: KeyHeldDown, SlowRefresh: true, Scene: 8}},
		{"Meter", []byte{0x32, 0x02, 0x03, 0x31, 55}, MeterReport{Type: 3, Scale: 2, Precision: 1, Size: 1, Raw: 55, Value: 5.5}},
		{"Meter", []byte{0x32, 0x02, 0x43, 0x31, 55, 0, 0}, MeterReport{Type: 3, RateType: RateExport, Scale: 2, Precision: 1, Size: 1, Raw: 55, Value: 5.5}},
		{"Meter", []byte{0x32, 0x02, 0x43, 0x31, 55, 0, 5, 54}, MeterReport{Type: 3, RateType: RateExport, Scale: 2, Precision: 1, Size: 1, Raw: 55, Value: 5.5,
			DeltaTime: 5, HasPrevious: true, PreviousRaw: 54, PreviousValue: 5.4}},
		{"Meter", []byte{0x32, 0x02, 0x43, 0x32, 0, 50, 0, 5, 0x30, 0x39}, MeterReport{Type: 3, RateType: RateExport, Scale: 2, Precision: 1, Size: 2, Raw: 50, Value: 5,
			DeltaTime: 5, HasPrevious: true, PreviousRaw: 12345, PreviousValue: 1234.5}},
		{"Meter", []byte{0x32, 0x04, 0x95, 0x6E}, MeterSupportedReport{Type: 21, Reset: true, Scales: []int{1, 2, 3, 5, 6}}},
		{"Meter", []byte{0x32, 0x04, 0xD5, 0x81, 2, 1, 1}, MeterSupportedReport{Type: 21, Reset: true, RateType: RateExport, Scales: []int{0, 7, 15}}},
	} {
		got, err := Decode(c.in)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%sCC.test.ts % x:\n got %#v (%v)\nwant %#v", c.src, c.in, got, err, c.want)
		}
	}
}

// Fields the Z-Wave JS tests check on reports whose other fields we derive differently.
func TestZJSDecodeFields(t *testing.T) {
	// Binary/MultilevelSwitchCC.test.ts: Set with "2 minutes" sends 0x81. We encode 120 s as
	// 0x78 (seconds up to 127), which is the same duration, so only the decoding is compared.
	if d := DecodeDuration(0x81); d != Seconds(120) {
		t.Errorf("0x81 = %+v", d)
	}

	// MeterCC.test.ts v3 and v4: scale bit 2 in the first byte, Scale2 after the previous value
	for _, c := range []struct {
		in    []byte
		scale int
	}{
		{[]byte{0x32, 0x02, 0xC1, 0x31, 55, 0, 5, 54}, 6},
		{[]byte{0x32, 0x02, 0xC1, 0x39, 55, 0, 5, 54, 0x01}, 8},
	} {
		r, err := Decode(c.in)
		if m, ok := r.(MeterReport); err != nil || !ok || m.Scale != c.scale {
			t.Errorf("% x: %#v %v, want scale %d", c.in, r, err, c.scale)
		}
	}

	// CentralSceneCC.test.ts: sequence, attribute (Key Pressed 4x = 5) and scene
	r, err := Decode([]byte{0x5B, 0x03, 7, 0x80 | 0x05, 8})
	if n, ok := r.(CentralSceneNotification); err != nil || !ok || n.Sequence != 7 || n.KeyAttribute != 5 || n.Scene != 8 {
		t.Errorf("notification %#v %v", r, err)
	}
}
