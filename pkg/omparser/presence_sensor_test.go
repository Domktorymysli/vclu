package omparser

import (
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

const presenceOM = `CLU212345678 = OBJECT:new(0, 0xC0A80004)
-- NAME_CLU DOM=CLU212345678

PRE0001 = OBJECT:new(40, "PRE0001")
-- NAME_PERIPHERY ruch_salon=PRE0001
TIM0001 = OBJECT:new(6, "TIM0001")
STA0001 = OBJECT:new(47, "STA0001")
ABC0001 = OBJECT:new(99, "ABC0001")
`

// A CLU's PresenceSensor (class 40) is registered as a RemotePresenceSensor, shown as occupancy.
func TestPresenceSensorProxy(t *testing.T) {
	parsed, err := Parse(presenceOM)
	if err != nil {
		t.Fatal(err)
	}
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(GenerateProxy(parsed, DefaultConfig())); err != nil {
		t.Fatal(err)
	}
	out, err := engine.Execute(`local o = _:get("CLU212345678.PRE0001") return o._type .. " " .. o:_getExposeType() .. " " .. o._name`)
	if err != nil || out != "PRESENCE_SENSOR occupancy ruch_salon" {
		t.Errorf("registry: %q %v", out, err)
	}
}

// CLU objects vCLU has no proxy for are named in one warning, not dropped silently.
func TestUnsupportedPeripheralsWarn(t *testing.T) {
	parsed, err := Parse(presenceOM)
	if err != nil {
		t.Fatal(err)
	}
	want := "not registered, vCLU does not support these objects: Timer (TIM0001); Statistics (STA0001); class 99 (ABC0001)"
	if len(parsed.Warnings) != 1 || parsed.Warnings[0] != want {
		t.Errorf("warnings %q", parsed.Warnings)
	}
	many := "CLU212345678 = OBJECT:new(0, 0xC0A80004)\n" + strings.Repeat("TIM1 = OBJECT:new(6, \"TIM1\")\n", 7)
	if parsed, err = Parse(many); err != nil || len(parsed.Warnings) != 1 || !strings.HasSuffix(parsed.Warnings[0], " and 2 more)") {
		t.Errorf("%v %q", err, parsed.Warnings)
	}
	if parsed, err = Parse(eventSchedulerOM[:strings.Index(eventSchedulerOM, "TIM0001")]); err != nil || len(parsed.Warnings) != 0 {
		t.Errorf("supported objects warn: %v %q", err, parsed.Warnings)
	}
}
