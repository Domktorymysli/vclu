package omproject

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/omparser"
)

// zwaveObj is one object of the made-up CLU Z-Wave and its module.
type zwaveObj struct {
	id, name    string
	class       int
	module      int
	inner, kind string // the module's address and type
	extra       string // more elements of the object
}

// zwaveProject is a made-up CLU Z-Wave (#430, #440): its own TF-Bus output, Z-Wave devices
// with 12-digit type ids, and a device whose address om.lua cannot carry.
func zwaveProject(objs []zwaveObj) string {
	var ios, mods strings.Builder
	id := 100
	for _, o := range objs {
		id += 2
		fmt.Fprintf(&ios, `<Output id="%d"><name>%s</name><nameOnCLU>%s</nameOnCLU>
			<module id="%d"><moduleID>%d</moduleID><innerName>%s</innerName><moduleClass>%s</moduleClass><active>true</active></module>
			<classTypeId>%d</classTypeId><number>0</number>%s</Output>
`, id, o.name, o.id, id+1, o.module, o.inner, o.kind, o.class, o.extra)
		fmt.Fprintf(&mods, `<InputOutputDefinition reference="%d"/>`, id+1)
	}
	return `<object-stream><TreeObject id="1"><children id="2">
  <TreeObject id="3"><specificObject class="CLU" id="10">
    <name>zwave</name><ipAddress>192.0.2.5</ipAddress><nameOnCLU>CLU212345678</nameOnCLU>
    <eventsList id="11"/><scripts id="12"/><peripheryList id="13"/>
    <iosList id="14">` + ios.String() + `</iosList>
    <modulesList class="linked-list" id="15">` + mods.String() + `</modulesList>
    <firmwareType>00000003</firmwareType><firmwareVersion>00000203</firmwareVersion>
    <hardwareType>00000013</hardwareType><hardwareVersion>00000001</hardwareVersion>
  </specificObject></TreeObject>
</children></TreeObject></object-stream>`
}

var zwaveObjects = []zwaveObj{
	{"DOU0001", "own_light", 4, 330000010, "13ab0010", "1e", ""},
	{"ZWA0001", "zw_relay", 52, 430000001, "0a", "314227000000", ""},
	{"ZWA0002", "zw_input", 53, 430000002, "0b", "314226000000", ""},
	{"ZWA0003", "zw_dimmer", 60, 430000003, "0c", "314229000000", ""},
	{"ZWA0004", "zw_roller", 59, 430000004, "0d", "314228000000", ""},
	{"ZWA0005", "zw_roller_v2", 69, 430000005, "0e", "040100030001", ""},
	{"ZWA0006", "zw_led", 71, 430000006, "0f", "040100020001", ""},
	{"ZWA0007", "zw_unknown", 61, 430000007, "10", "ffffffffffff", ""},
	// a door sensor's wake-up object: class 24, a roller on TF-Bus, with a feature 10
	{"ZWA0008", "zw_wakeup", 24, 430000008, "11", "010f0700ffff",
		`<features id="900"><Feature id="901"><index>10</index><initValue>1500</initValue></Feature></features>`},
	{"ZWA0009", "zw_broken", 52, 430000009, "not-hex", "314227000000", ""},
}

// A Fibaro RGBW with its settings object imports as a light with no warning: every Z-Wave
// device has settings, and they are nothing a user could miss.
func TestReadZWaveSettingsNotReported(t *testing.T) {
	p, err := Read(projectZip(t, map[string]string{"system.xml": zwaveProject([]zwaveObj{
		{"ZWA0001", "zw_rgbw", 62, 430000001, "0a", "010f09001000", ""},
		{"ZWA0002", "zw_rgbw_settings", 64, 430000001, "0a", "010f09001000", ""},
	}), "properties.xml": properties}))
	if err != nil {
		t.Fatal(err)
	}
	if w := strings.Join(p.Warnings, "\n"); strings.Contains(w, "Z-Wave") {
		t.Errorf("warnings: %s", w)
	}
	om := p.OMLua(p.CLUs[0])
	for _, want := range []string{"ZWA0001 = OBJECT:new(62,", "ZWA0002 = OBJECT:new(64,"} {
		if !strings.Contains(om, want) {
			t.Errorf("om.lua lacks %q:\n%s", want, om)
		}
	}
}

func TestReadZWaveDevices(t *testing.T) {
	p, err := Read(projectZip(t, map[string]string{"system.xml": zwaveProject(zwaveObjects), "properties.xml": properties}))
	if err != nil {
		t.Fatal(err)
	}
	c := p.CLUs[0]
	if len(c.Modules) != 9 || len(c.Objects) != 9 {
		t.Errorf("modules %+v objects %d", c.Modules, len(c.Objects))
	}
	w := strings.Join(p.Warnings, "\n")
	for _, want := range []string{
		"module 430000009 has an address or type in a form vclu cannot read; left out with its 1 objects",
		"2 objects of Z-Wave devices have classes vclu does not map yet: 24 (1), 61 (1)",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("warnings lack %q:\n%s", want, w)
		}
	}

	om := p.OMLua(c)
	defined := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^(mm_\d+) = `).FindAllStringSubmatch(om, -1) {
		defined[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`OBJECT:new\(\d+, (mm_\d+),`).FindAllStringSubmatch(om, -1) {
		if !defined[m[1]] {
			t.Errorf("om.lua refers to %s, which it does not define:\n%s", m[1], om)
		}
	}
	if !strings.Contains(om, "mm_430000005 = OBJECT:new(2, 0x19a14785, 0x040100030001, \"0e\")") {
		t.Errorf("a Z-Wave device's module not as expected:\n%s", om)
	}
	if strings.Contains(om, "ZWA0008:set(10") || strings.Contains(om, "ZWA0009") {
		t.Errorf("om.lua has a wake-up's slats or the broken device:\n%s", om)
	}

	parsed, err := omparser.Parse(om)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"DOU0001": "switch", "ZWA0001": "switch", "ZWA0002": "binary_sensor", "ZWA0003": "light",
		"ZWA0004": "cover", "ZWA0005": "cover", "ZWA0006": "light", "ZWA0007": "", "ZWA0008": "",
	} {
		if got := parsed.ObjectMap[id].Class.MQTTType(); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

// A TF-Bus CLU still takes no 12-digit module type.
func TestReadZWaveTypeOnlyOnCLUZWave(t *testing.T) {
	sys := strings.Replace(zwaveProject(zwaveObjects[:2]), "<hardwareType>00000013</hardwareType>", "<hardwareType>00000002</hardwareType>", 1)
	p, err := Read(projectZip(t, map[string]string{"system.xml": sys, "properties.xml": properties}))
	if err != nil {
		t.Fatal(err)
	}
	if c := p.CLUs[0]; len(c.Modules) != 1 || len(c.Objects) != 1 || !strings.Contains(strings.Join(p.Warnings, "\n"), "module 430000001") {
		t.Errorf("modules %+v objects %+v warnings %q", c.Modules, c.Objects, p.Warnings)
	}
}

// A module listed twice, once in a form om.lua cannot carry, keeps its objects.
func TestReadModuleListedTwiceKeepsObjects(t *testing.T) {
	sys := zwaveProject(zwaveObjects[:2])
	sys = strings.Replace(sys, "</modulesList>",
		`<InputOutputDefinition id="990"><moduleID>430000001</moduleID><innerName>not-hex</innerName><moduleClass>1e</moduleClass><active>true</active></InputOutputDefinition></modulesList>`, 1)
	p, err := Read(projectZip(t, map[string]string{"system.xml": sys, "properties.xml": properties}))
	if err != nil {
		t.Fatal(err)
	}
	if c := p.CLUs[0]; len(c.Objects) != 2 || strings.Contains(strings.Join(p.Warnings, "\n"), "430000001") {
		t.Errorf("objects %+v warnings %q", c.Objects, p.Warnings)
	}
}

// A Z-Wave device's firmware goes after its module line as OM writes it, so Grenton's roller
// on firmware API ff reads its State at feature 2; a TF-Bus module's line is as before.
func TestZWaveFirmwareInOMLua(t *testing.T) {
	sys := zwaveProject([]zwaveObj{zwaveObjects[0], zwaveObjects[4]})
	sys = strings.Replace(sys, "<moduleClass>314228000000</moduleClass>",
		"<moduleClass>314228000000</moduleClass><moduleTypeFirmware>00</moduleTypeFirmware><moduleVersion>ff</moduleVersion>", 1)
	sys = strings.Replace(sys, "<moduleClass>1e</moduleClass>",
		"<moduleClass>1e</moduleClass><moduleTypeFirmware>02</moduleTypeFirmware><moduleVersion>01</moduleVersion>", 1)
	p, err := Read(projectZip(t, map[string]string{"system.xml": sys, "properties.xml": properties}))
	if err != nil {
		t.Fatal(err)
	}
	om := p.OMLua(p.CLUs[0])
	for _, want := range []string{
		`mm_430000004 = OBJECT:new(2, 0x19a14784, 0x314228000000, "0d") -- 430000004 00 ff` + "\n",
		`mm_330000010 = OBJECT:new(2, 0x13ab668a, 0x1e, "13ab0010")` + "\n",
	} {
		if !strings.Contains(om, want) {
			t.Errorf("om.lua lacks %q:\n%s", want, om)
		}
	}
	parsed, err := omparser.Parse(om)
	if err != nil {
		t.Fatal(err)
	}
	if state, _ := parsed.ZWaveRoller(parsed.ObjectMap["ZWA0004"]); state != 2 {
		t.Errorf("roller State feature %d, want 2", state)
	}

	// a firmware that is no hex number is not written
	sys = strings.Replace(sys, "<moduleVersion>ff</moduleVersion>", "<moduleVersion>f f\n--</moduleVersion>", 1)
	p, err = Read(projectZip(t, map[string]string{"system.xml": sys, "properties.xml": properties}))
	if err != nil {
		t.Fatal(err)
	}
	if om := p.OMLua(p.CLUs[0]); !strings.Contains(om, `0x314228000000, "0d")`+"\n") {
		t.Errorf("om.lua:\n%s", om)
	}
}

// Colour lights of Z-Wave devices (#524) are read as lights, with no warning.
func TestReadZWaveColorLights(t *testing.T) {
	p, err := Read(projectZip(t, map[string]string{"system.xml": zwaveProject([]zwaveObj{
		{"ZWA0020", "zw_rgbw", 62, 430000020, "20", "010f09001000", ""},
		{"ZWA0021", "zw_rgb", 70, 430000021, "21", "040100020001", ""},
	}), "properties.xml": properties}))
	if err != nil {
		t.Fatal(err)
	}
	if w := strings.Join(p.Warnings, "\n"); strings.Contains(w, "does not map") {
		t.Errorf("warnings %s", w)
	}
	parsed, err := omparser.Parse(p.OMLua(p.CLUs[0]))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ZWA0020", "ZWA0021"} {
		if got := parsed.ObjectMap[id].Class.MQTTType(); got != "light" {
			t.Errorf("%s: %q, want light", id, got)
		}
	}
}
