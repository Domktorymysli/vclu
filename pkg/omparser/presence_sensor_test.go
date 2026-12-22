package omparser

import (
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// A made-up CLU Z-Wave's om.lua as Object Manager writes it: its own output, a thermostat,
// two presence sensors bound to events, timers and a statistic it has no proxy for.
const presenceOM = `-- FwType 00000003
-- FwVersion 00000201
-- HwType 00000013
-- HwVersion 00000001

CLU221099001 = OBJECT:new(0, 0xC0A80004, "CLU221099001")
-- NAME_CLU parter=CLU221099001

CLU221099002 = OBJECT:new(1, 0xC0A80005, "CLU221099002")

PRE0001 = OBJECT:new(40, "PRE0001")
-- NAME_PERIPHERY ruch_salon=PRE0001
PRE0002 = OBJECT:new(40, "PRE0002")
-- NAME_PERIPHERY ruch_korytarz=PRE0002
THE0001 = OBJECT:new(18, "THE0001")
-- NAME_PERIPHERY termostat_salon=THE0001
TIM0001 = OBJECT:new(6, "TIM0001")
-- NAME_PERIPHERY timer_schody=TIM0001
TIM0002 = OBJECT:new(6, "TIM0002")
-- NAME_PERIPHERY TIM0002=TIM0002
STA0001 = OBJECT:new(47, "STA0001")
-- NAME_PERIPHERY licznik=STA0001
ABC0001 = OBJECT:new(99, "ABC0001")

-- MODULES
mm_330000101 = OBJECT:new(2, 0x13ab0065, 0x1e, "13ab0065")

-- IO_MODULES
 DOU0001 = OBJECT:new(4, mm_330000101, 0, "DOU0001")
-- NAME_IO lampa_salon=DOU0001
 DIN0001 = OBJECT:new(3, mm_330000101, 0, "DIN0001")
-- NAME_IO przycisk=DIN0001

CLU221099001:add_event(0, OnInit)
PRE0001:add_event(2, EventsFor_PRE0001_2)
PRE0001:add_event(3, EventsFor_PRE0001_3)
`

// The CLU Z-Wave's PresenceSensor (class 40) is registered as a read-only RemotePresenceSensor,
// shown as occupancy; its other objects are what they were.
func TestPresenceSensorProxy(t *testing.T) {
	parsed, err := Parse(presenceOM)
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.GetObjectsByClass(ClassPresenceSensor); len(got) != 2 || got[0].Name != "ruch_salon" {
		t.Fatalf("presence sensors %+v", got)
	}
	for id, class := range map[string]ObjectClass{"DOU0001": ClassDOUT, "DIN0001": ClassDIN, "THE0001": ClassThermostat} {
		if parsed.ObjectMap[id].Class != class {
			t.Errorf("%s: %+v", id, parsed.ObjectMap[id])
		}
	}
	for _, id := range []string{"TIM0001", "STA0001", "ABC0001"} {
		if _, ok := parsed.ObjectMap[id]; ok {
			t.Errorf("%s is parsed", id)
		}
	}
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(GenerateProxy(parsed, DefaultConfig())); err != nil {
		t.Fatal(err)
	}
	out, err := engine.Execute(`local o = _:get("CLU221099001.PRE0001")
		local d, th = _:get("CLU221099001.DOU0001"), _:get("CLU221099001.THE0001")
		return table.concat({o._type, o:_getExposeType(), o._name, table.concat(o:subscribeFeatures(), ","),
			getmetatable(d) == RemoteSwitch and "switch" or "?", getmetatable(th) == RemoteThermostat and "thermostat" or "?"}, " ")`)
	if err != nil || out != "PRESENCE_SENSOR occupancy ruch_salon 2 switch thermostat" {
		t.Errorf("registry: %q %v", out, err)
	}
}

// Class 40 on a CLU that is no CLU Z-Wave (or with no header) is left out, said so.
func TestPresenceSensorOnlyOnZWave(t *testing.T) {
	for _, header := range []string{"-- FwType 00000002\n-- HwType 00000012\n", "-- FwType 00000003\n-- HwType 00000000\n", ""} {
		om := header + "CLU212345678 = OBJECT:new(0, 0xC0A80004)\nPRE0001 = OBJECT:new(40, \"PRE0001\")\n"
		parsed, err := Parse(om)
		if err != nil {
			t.Fatal(err)
		}
		if len(parsed.Objects) != 0 || len(parsed.Warnings) != 1 || !strings.HasPrefix(parsed.Warnings[0], "PRE0001: class 40 is a presence sensor only on a CLU Z-Wave") {
			t.Errorf("%q: objects %+v, warnings %q", header, parsed.Objects, parsed.Warnings)
		}
	}
	if !(CLUInfo{FwType: "00000004", HwType: "00000000"}).IsZWave() {
		t.Error("the first CLU Z-Wave")
	}
}

// CLU objects vCLU has no proxy for are named in one warning, by their names, not dropped silently.
func TestUnsupportedPeripheralsWarn(t *testing.T) {
	parsed, err := Parse(presenceOM)
	if err != nil {
		t.Fatal(err)
	}
	want := "not registered, vCLU has no proxy for these objects (Lua modules do not see them): " +
		"2 Timer: timer_schody (TIM0001), TIM0002; 1 Statistics: licznik (STA0001); 1 class 99: ABC0001"
	if len(parsed.Warnings) != 1 || parsed.Warnings[0] != want {
		t.Errorf("warnings %q", parsed.Warnings)
	}
	many := "CLU212345678 = OBJECT:new(0, 0xC0A80004)\n" + strings.Repeat("TIM1 = OBJECT:new(6, \"TIM1\")\n", 7)
	if parsed, err = Parse(many); err != nil || len(parsed.Warnings) != 1 || !strings.Contains(parsed.Warnings[0], "7 Timer: TIM1, ") || !strings.HasSuffix(parsed.Warnings[0], " and 2 more") {
		t.Errorf("%v %q", err, parsed.Warnings)
	}
	if parsed, err = Parse(eventSchedulerOM[:strings.Index(eventSchedulerOM, "TIM0001")]); err != nil || len(parsed.Warnings) != 0 {
		t.Errorf("supported objects warn: %v %q", err, parsed.Warnings)
	}
}
