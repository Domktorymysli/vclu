package omparser

import (
	"strings"
	"testing"
)

// A made-up CLU Z-Wave (#440): its own TF-Bus output and Z-Wave devices, each a module
// with a 12-digit type id. A door sensor's wake-up object has class 24, which is a roller
// on TF-Bus; class 52 on a TF-Bus module is no Z-Wave relay.
const zwaveOM = `-- FwType 00000003
-- FwVersion 00000203
-- HwType 00000013
-- HwVersion 00000001

CLU212345678 = OBJECT:new(0, 0xC0A80005, "CLU212345678")
-- NAME_CLU zwave=CLU212345678

-- MODULES
mm_330000010 = OBJECT:new(2, 0x13ab0010, 0x1e, "13ab0010")
mm_430000001 = OBJECT:new(2, 0x19a10001, 0x314227000000, "0a")
mm_430000002 = OBJECT:new(2, 0x19a10002, 0x314226000000, "0b")
mm_430000003 = OBJECT:new(2, 0x19a10003, 0x314229000000, "0c")
mm_430000004 = OBJECT:new(2, 0x19a10004, 0x314228000000, "0d")
mm_430000005 = OBJECT:new(2, 0x19a10005, 0x040100030001, "0e")
mm_430000006 = OBJECT:new(2, 0x19a10006, 0x040100020001, "0f")
mm_430000007 = OBJECT:new(2, 0x19a10007, 0xffffffffffff, "10")
mm_430000008 = OBJECT:new(2, 0x19a10008, 0x010f0700ffff, "11")

-- IO_MODULES
 DOU0001 = OBJECT:new(4, mm_330000010, 0, "DOU0001")
-- NAME_IO own_light=DOU0001
 DOU0002 = OBJECT:new(52, mm_330000010, 1, "DOU0002")
-- NAME_IO odd=DOU0002
 ZWA0001 = OBJECT:new(52, mm_430000001, 0, "ZWA0001")
-- NAME_IO zw_relay=ZWA0001
 ZWA0002 = OBJECT:new(53, mm_430000002, 0, "ZWA0002")
-- NAME_IO zw_input=ZWA0002
 ZWA0003 = OBJECT:new(60, mm_430000003, 0, "ZWA0003")
-- NAME_IO zw_dimmer=ZWA0003
 ZWA0004 = OBJECT:new(59, mm_430000004, 0, "ZWA0004")
-- NAME_IO zw_roller=ZWA0004
 ZWA0005 = OBJECT:new(69, mm_430000005, 0, "ZWA0005")
-- NAME_IO zw_roller_v2=ZWA0005
 ZWA0006 = OBJECT:new(71, mm_430000006, 0, "ZWA0006")
-- NAME_IO zw_led=ZWA0006
 ZWA0007 = OBJECT:new(61, mm_430000007, 0, "ZWA0007")
-- NAME_IO zw_unknown=ZWA0007
 ZWA0008 = OBJECT:new(24, mm_430000008, 0, "ZWA0008")
-- NAME_IO zw_wakeup=ZWA0008
 ZWA0009 = OBJECT:new(25, mm_430000008, 0, "ZWA0009")
-- NAME_IO zw_door=ZWA0009
 ZWA0010 = OBJECT:new(55, mm_430000008, 0, "ZWA0010")
-- NAME_IO zw_battery=ZWA0010

ZWA0008:set(10, 1500)
`

func TestParseZWaveClasses(t *testing.T) {
	parsed, err := Parse(zwaveOM)
	if err != nil {
		t.Fatal(err)
	}
	if m := parsed.Modules[1]; !m.ZWave || m.ModuleType != 0x314227000000 || parsed.Modules[0].ZWave {
		t.Errorf("modules %+v", parsed.Modules)
	}
	for id, want := range map[string]struct {
		class ObjectClass
		ha    string
	}{
		"DOU0001": {ClassDOUT, "switch"},
		"DOU0002": {ClassUnknown, ""},
		"ZWA0001": {ClassZWaveDOUT, "switch"},
		"ZWA0002": {ClassZWaveDIN, "binary_sensor"},
		"ZWA0003": {ClassZWaveDimmer, "light"},
		"ZWA0004": {ClassZWaveRoller, "cover"},
		"ZWA0005": {ClassZWaveRollerV2, "cover"},
		"ZWA0006": {ClassZWaveLED, "light"},
		"ZWA0007": {61, ""},
		"ZWA0008": {ClassUnknown, ""},
		"ZWA0009": {ClassZWaveBinary, "binary_sensor"},
		"ZWA0010": {55, ""},
	} {
		o := parsed.ObjectMap[id]
		if o.Class != want.class || o.Class.MQTTType() != want.ha {
			t.Errorf("%s: class %d (%q), want %d (%q)", id, o.Class, o.Class.MQTTType(), want.class, want.ha)
		}
	}
	if parsed.ObjectMap["ZWA0008"].HasTilt {
		t.Error("a Z-Wave wake-up object got a roller's slats")
	}
	w := strings.Join(parsed.Warnings, "\n")
	if !strings.Contains(w, "ZWA0008: class 24 on a Z-Wave device") || !strings.Contains(w, "DOU0002: class 52 on a module that is no Z-Wave device") || len(parsed.Warnings) != 2 {
		t.Errorf("warnings %q", parsed.Warnings)
	}
}

// Each mapped Z-Wave class gets the proxy whose numbers it shares, or its own
// (pkg/lua/zwave_test.go runs these lines).
func TestGenerateProxyZWave(t *testing.T) {
	parsed, err := Parse(zwaveOM)
	if err != nil {
		t.Fatal(err)
	}
	out := GenerateProxy(parsed, DefaultConfig())
	for _, want := range []string{
		`zwave.own_light = RemoteSwitch:new(_clu, "DOU0001", "own_light")`,
		`zwave.zw_relay = RemoteSwitch:new(_clu, "ZWA0001", "zw_relay")`,
		`zwave.zw_input = RemoteSensor:new(_clu, "ZWA0002", "zw_input")`,
		`zwave.zw_door = RemoteSensor:new(_clu, "ZWA0009", "zw_door")`,
		`zwave.zw_dimmer = RemoteZWaveDimmer:new(_clu, "ZWA0003", "zw_dimmer")`,
		`zwave.zw_led = RemoteLedChannel:new(_clu, "ZWA0006", "zw_led")`,
		`zwave.zw_roller = RemoteCover:new(_clu, "ZWA0004", "zw_roller")`,
		`zwave.zw_roller_v2 = RemoteZWaveCover:new(_clu, "ZWA0005", "zw_roller_v2")`,
		`registerObject("CLU212345678.ZWA0001", zwave.zw_relay)`,
		`registerObject("CLU212345678.ZWA0005", zwave.zw_roller_v2)`,
		`registerObject("CLU212345678.ZWA0009", zwave.zw_door)`,
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("missing line: %s", want)
		}
	}
	for _, not := range []string{"ZWA0007", "ZWA0008", "ZWA0010", "DOU0002", "zw_roller._hasPosition", "_hasTilt"} {
		if strings.Contains(out, not) {
			t.Errorf("proxy has %s:\n%s", not, out)
		}
	}
	// still readable by name, without a type
	paths := strings.Join(Paths(parsed), " ")
	if !strings.Contains(paths, "CLU212345678.ZWA0010") || !strings.Contains(paths, "CLU212345678.zw_wakeup") {
		t.Errorf("paths %s", paths)
	}
}
