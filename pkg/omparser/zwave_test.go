package omparser

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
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
		`zwave.zw_roller = RemoteZWaveRoller:new(_clu, "ZWA0004", "zw_roller")`,
		`zwave.zw_roller.FEATURE_STATE = 0`,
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

// A Z-Wave device's line as OM 1.14 writes it: the serial in hex as its address and
// "-- <serial> <fwType> <fwApi>" after it.
func TestParseZWaveModuleAsOMWritesIt(t *testing.T) {
	om := strings.Replace(zwaveOM, `0x314227000000, "0a")`, `0x314227000000, "19a10001") -- 430000001 00 ff`, 1)
	parsed, err := Parse(om)
	if err != nil {
		t.Fatal(err)
	}
	if m := parsed.Modules[1]; !m.ZWave || m.ModuleType != 0x314227000000 || m.Serial != "19a10001" {
		t.Errorf("module %+v", m)
	}
	if o := parsed.ObjectMap["ZWA0001"]; o.Class != ClassZWaveDOUT {
		t.Errorf("ZWA0001: class %d", o.Class)
	}
}

// The class-59 definitions of Object Manager 1.14.1 (the same in 1.7 to 1.13), as numbers: a
// device's type id and firmware API, its features and its execute methods (0..methods-1).
// Grenton's roller without the firmware API in om.lua has only what both firmwares have.
var zwaveRollers59 = []struct {
	typeID, fwAPI string
	features      []int
	methods       int
	state         int
	position      bool
}{
	{"03710003008d", "ff", []int{0, 1, 2, 4, 5}, 9, 2, true}, // Aeotec Nano Shutter (Aeotec Ltd)
	{"00860003008d", "ff", []int{0, 1, 2, 3}, 7, 2, false},   // Aeotec Nano Shutter
	{"008500050112", "ff", []int{0, 1, 2, 3}, 7, 2, false},   // Fakro AMZ Solar
	{"008500040011", "ff", []int{0, 1, 2, 3}, 7, 2, false},   // Fakro ARF
	{"008500020011", "ff", []int{0, 1, 2, 3}, 7, 2, false},   // Fakro FTP-V
	{"008500070006", "ff", []int{0, 1, 2, 4}, 8, 2, true},    // Fakro ZWMR24
	{"314228000000", "00", []int{0, 1}, 7, 0, false},         // Grenton roller, firmware API 0
	{"314228000000", "ff", []int{0, 1, 2, 3}, 7, 2, false},   // Grenton roller, firmware API ff
	{"314228000000", "", []int{0, 1}, 7, 0, false},           // Grenton roller, firmware not written
}

// commands collects what a proxy sends to its CLU.
type commands struct {
	mu   sync.Mutex
	list []string
}

func (c *commands) send(_, script string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.list = append(c.list, script)
	return nil
}

func (c *commands) take() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.list
	c.list = nil
	return out
}

// runProxy parses om, runs its proxy and returns the engine and what it sends.
func runProxy(t *testing.T, om string) (*lua.LuaEngine, *commands) {
	t.Helper()
	parsed, err := Parse(om)
	if err != nil {
		t.Fatal(err)
	}
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	sent := &commands{}
	engine.SetCommandNoReplySender(sent.send)
	if _, err := engine.Execute(GenerateProxy(parsed, DefaultConfig())); err != nil {
		t.Fatal(err)
	}
	return engine, sent
}

var reExecute = regexp.MustCompile(`^ZWA0001:execute\((\d+)`)

// refused checks that obj reads no feature outside its definition's: the read is refused
// before anything goes to the CLU.
func refused(t *testing.T, engine *lua.LuaEngine, label, obj string, features []int) {
	t.Helper()
	for n := 0; n <= 16; n++ {
		if slices.Contains(features, n) {
			continue
		}
		res, err := engine.Execute(fmt.Sprintf(`local ok, err = pcall(function() return %s:get(%d) end)
			return ok and "ok" or tostring(err)`, obj, n))
		if err != nil || !strings.Contains(res, "has no feature") {
			t.Errorf("%s: get(%d) %s %v, want refused", label, n, res, err)
		}
	}
}

// A class-59 roller subscribes only to features its device has (reading one a CLU lacks
// resets it), State first, and sends only the methods it has.
func TestZWaveRoller59ByDevice(t *testing.T) {
	for _, d := range zwaveRollers59 {
		comment := ""
		if d.fwAPI != "" {
			comment = " -- 430000001 00 " + d.fwAPI
		}
		om := "CLU212345678 = OBJECT:new(0, 0xC0A80005)\n-- NAME_CLU zwave=CLU212345678\n" +
			"mm_430000001 = OBJECT:new(2, 0x19a10001, 0x" + d.typeID + `, "19a10001")` + comment + "\n" +
			` ZWA0001 = OBJECT:new(59, mm_430000001, 0, "ZWA0001")` + "\n-- NAME_IO roller=ZWA0001\n"
		label := d.typeID + "/" + d.fwAPI
		engine, sent := runProxy(t, om)
		got, err := engine.Execute(`return table.concat(zwave.roller:subscribeFeatures(), ",")`)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		want := strconv.Itoa(d.state)
		if d.position {
			want += ",4"
		}
		if got != want {
			t.Errorf("%s: subscribed %s, want %s", label, got, want)
		}
		for _, f := range strings.Split(got, ",") {
			if n, _ := strconv.Atoi(f); !slices.Contains(d.features, n) {
				t.Errorf("%s: feature %d is not in its definition", label, n)
			}
		}
		refused(t, engine, label, "zwave.roller", d.features)
		for _, stmt := range []string{"open()", "close()", "stop()", "setPosition(40)", "setTilt(10)", "open(5000)", "close(5000)"} {
			res, err := engine.Execute(`local ok, err = pcall(function() zwave.roller:` + stmt + ` end)
				return ok and "ok" or tostring(err)`)
			if err != nil {
				t.Fatalf("%s %s: %v", label, stmt, err)
			}
			cmds := sent.take()
			// Up and Down take a time only on the devices without a position
			refuse := stmt == "setTilt(10)" || stmt == "setPosition(40)" && !d.position ||
				strings.Contains(stmt, "5000") && d.position
			if refuse != (res != "ok") || refuse && len(cmds) > 0 {
				t.Errorf("%s %s: %s, sent %q", label, stmt, res, cmds)
			}
			for _, c := range cmds {
				m := reExecute.FindStringSubmatch(c)
				if m == nil {
					t.Errorf("%s %s sent %q", label, stmt, c)
				} else if n, _ := strconv.Atoi(m[1]); n >= d.methods {
					t.Errorf("%s %s sent %q, a method its definition lacks", label, stmt, c)
				}
			}
		}
	}
}

// TF-Bus rollers (ROLLER_SH 11, ROLLER_SHUTTER 24) are generated and numbered as before,
// whatever their module line carries.
func TestTFBusRollersUnchangedByZWave(t *testing.T) {
	om := `CLU212345678 = OBJECT:new(0, 0xC0A80005)
-- NAME_CLU zwave=CLU212345678
mm_400000001 = OBJECT:new(2, 0x17d78401, 0x28, "17d78401") -- 400000001 02 ff
 ROL0001 = OBJECT:new(24, mm_400000001, 0, "ROL0001")
-- NAME_IO blind=ROL0001
 ROL0002 = OBJECT:new(11, mm_400000001, 1, "ROL0002")
-- NAME_IO shutter=ROL0002
`
	parsed, err := Parse(om)
	if err != nil {
		t.Fatal(err)
	}
	out := GenerateProxy(parsed, DefaultConfig())
	for _, want := range []string{
		`zwave.blind = RemoteCover:new(_clu, "ROL0001", "blind")` + "\nzwave.blind._hasPosition = true\n",
		`zwave.shutter = RemoteCover:new(_clu, "ROL0002", "shutter")` + "\n\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "FEATURE_") || strings.Contains(out, "ZWave") {
		t.Errorf("Z-Wave lines on TF-Bus rollers:\n%s", out)
	}
	engine, sent := runProxy(t, om)
	got, err := engine.Execute(`local s = table.concat(zwave.blind:subscribeFeatures(), ",") .. "|" ..
			table.concat(zwave.shutter:subscribeFeatures(), ",")
		zwave.blind:setPosition(40)
		zwave.blind:setTilt(30)
		zwave.shutter:open()
		zwave.shutter:stop()
		return s`)
	if err != nil {
		t.Fatal(err)
	}
	if got != "0,7|0" {
		t.Errorf("subscribed %s, want 0,7|0", got)
	}
	want := []string{"ROL0001:execute(10, 40, 91)", "ROL0001:execute(9, 30)", "ROL0002:execute(0, 0)", "ROL0002:execute(3)"}
	if cmds := sent.take(); !slices.Equal(cmds, want) {
		t.Errorf("sent %q, want %q", cmds, want)
	}
}

// The class-60 and class-69 definitions of Object Manager 1.14.1 as numbers: features, the
// execute methods and whether they take a ramp.
var zwaveDimmers60 = []struct {
	typeID, fwAPI string
	features      []int
	ramp          bool
}{
	{"00860003006f", "ff", []int{0, 1, 2, 3}, true}, // Aeotec Nano Dimmer
	{"010f01021000", "00", []int{0, 1, 2, 3}, true}, // Fibaro Dimmer 2
	{"010f01021000", "ff", []int{0, 1, 2, 3}, true}, // Fibaro Dimmer 2
	{"010f0100100a", "ff", []int{0, 1, 2, 3}, true}, // Fibaro Dimmer
	{"314229000000", "00", []int{0, 1, 2, 3}, true}, // Grenton dimmer
	{"314229000000", "ff", []int{0, 1, 2, 3}, true}, // Grenton dimmer
	{"011800030004", "ff", []int{0, 1, 2}, false},   // TKB Home TZ35D
	{"011800030004", "00", []int{0, 1, 2}, false},   // TKB Home TZ35D
}

// A dimmer reads only its device's features and sends a ramp only where its methods take one
// (execute 0..5 on every class-60 device).
func TestZWaveDimmer60ByDevice(t *testing.T) {
	reDim := regexp.MustCompile(`^ZWA0001:(execute|set)\((\d+)((?:, [^,)]+)*)\)$`)
	for _, d := range zwaveDimmers60 {
		om := "CLU212345678 = OBJECT:new(0, 0xC0A80005)\n-- NAME_CLU zwave=CLU212345678\n" +
			"mm_430000001 = OBJECT:new(2, 0x19a10001, 0x" + d.typeID + `, "19a10001") -- 430000001 00 ` + d.fwAPI + "\n" +
			` ZWA0001 = OBJECT:new(60, mm_430000001, 0, "ZWA0001")` + "\n-- NAME_IO dimmer=ZWA0001\n"
		label := d.typeID + "/" + d.fwAPI
		engine, sent := runProxy(t, om)
		refused(t, engine, label, "zwave.dimmer", d.features)
		for _, stmt := range []string{"switchOn()", "switchOff()", "toggle()", "dim()", "switchOn(0, 500)", "toggle(0, 500)", "dim(500)", "switchOff(0, 500)"} {
			res, err := engine.Execute(`local ok, err = pcall(function() zwave.dimmer:` + stmt + ` end)
				return ok and "ok" or tostring(err)`)
			if err != nil {
				t.Fatalf("%s %s: %v", label, stmt, err)
			}
			cmds := sent.take()
			refuse := strings.Contains(stmt, "500") && !d.ramp
			if refuse != (res != "ok") || refuse && len(cmds) > 0 {
				t.Errorf("%s %s: %s, sent %q", label, stmt, res, cmds)
			}
			for _, c := range cmds {
				m := reDim.FindStringSubmatch(c)
				if m == nil || m[1] != "execute" {
					t.Errorf("%s %s sent %q", label, stmt, c)
					continue
				}
				// Switch, SwitchOn, SwitchOff take a time and a ramp, Hold a ramp; TKB no ramp
				args := strings.Count(m[3], ",")
				max := 2
				if m[2] == "3" {
					max = 1
				}
				if !d.ramp {
					max--
				}
				if n, _ := strconv.Atoi(m[2]); n > 5 || args > max {
					t.Errorf("%s %s sent %q, more than its definition takes", label, stmt, c)
				}
			}
		}
	}
}

// The roller v2 (class 69, Grenton 040100030001) reads only features 2, 4, 6..11; Up and Down
// take no time.
func TestZWaveRollerV2Features(t *testing.T) {
	om := "CLU212345678 = OBJECT:new(0, 0xC0A80005)\n-- NAME_CLU zwave=CLU212345678\n" +
		`mm_430000001 = OBJECT:new(2, 0x19a10001, 0x040100030001, "19a10001") -- 430000001 00 ff` + "\n" +
		` ZWA0001 = OBJECT:new(69, mm_430000001, 0, "ZWA0001")` + "\n-- NAME_IO roller=ZWA0001\n"
	engine, sent := runProxy(t, om)
	refused(t, engine, "roller v2", "zwave.roller", []int{2, 4, 6, 7, 8, 9, 10, 11})
	for _, stmt := range []string{"open(5000)", "close(5000)"} {
		res, err := engine.Execute(`local ok, err = pcall(function() zwave.roller:` + stmt + ` end)
			return ok and "ok" or tostring(err)`)
		if err != nil || !strings.Contains(res, "takes no time") {
			t.Errorf("%s: %s %v", stmt, res, err)
		}
	}
	if cmds := sent.take(); len(cmds) > 0 {
		t.Errorf("sent %q", cmds)
	}
}

// The colour lights (#524): Fibaro RGBW (class 62) and Grenton's LED v2 (class 70) are lights
// on a Z-Wave device only.
func TestZWaveColorLights(t *testing.T) {
	om := zwaveOM + `
mm_430000020 = OBJECT:new(2, 0x19a14794, 0x010f09001000, "20")
mm_430000021 = OBJECT:new(2, 0x19a14795, 0x040100020001, "21")
ZWA0020 = OBJECT:new(62, mm_430000020, 0, "ZWA0020")
-- NAME_IO zw_rgbw=ZWA0020
ZWA0021 = OBJECT:new(70, mm_430000021, 0, "ZWA0021")
-- NAME_IO zw_rgb=ZWA0021
DOU0020 = OBJECT:new(62, mm_330000010, 0, "DOU0020")
`
	parsed, err := Parse(om)
	if err != nil {
		t.Fatal(err)
	}
	for id, class := range map[string]ObjectClass{"ZWA0020": ClassZWaveRGBW, "ZWA0021": ClassZWaveRGB} {
		if o := parsed.ObjectMap[id]; o.Class != class || o.Class.MQTTType() != "light" {
			t.Errorf("%s: class %d (%q)", id, o.Class, o.Class.MQTTType())
		}
	}
	if o := parsed.ObjectMap["DOU0020"]; o.Class != ClassUnknown {
		t.Errorf("class 62 on a TF-Bus module read as %d", o.Class)
	}
	out := GenerateProxy(parsed, DefaultConfig())
	for _, want := range []string{
		`zwave.zw_rgbw = RemoteZWaveRGBW:new(_clu, "ZWA0020", "zw_rgbw")`,
		`zwave.zw_rgb = RemoteZWaveRGB:new(_clu, "ZWA0021", "zw_rgb")`,
		`registerObject("CLU212345678.ZWA0020", zwave.zw_rgbw)`,
		`registerObject("CLU212345678.ZWA0021", zwave.zw_rgb)`,
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("missing line: %s", want)
		}
	}
}
