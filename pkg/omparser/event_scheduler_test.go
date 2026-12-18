package omparser

import (
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// A CLU's event scheduler (class 43, #438): a peripheral of any name, registered as a
// RemoteEventScheduler and never exposed. Another peripheral class stays left out.
const eventSchedulerOM = `CLU212345678 = OBJECT:new(0, 0xC0A80004)
-- NAME_CLU DOM=CLU212345678

SCH0001 = OBJECT:new(43, "SCH0001")
-- NAME_PERIPHERY harmonogram=SCH0001
TIM0001 = OBJECT:new(6, "TIM0001")
-- NAME_PERIPHERY timer=TIM0001
`

func TestEventSchedulerProxy(t *testing.T) {
	parsed, err := Parse(eventSchedulerOM)
	if err != nil {
		t.Fatal(err)
	}
	got := parsed.GetObjectsByClass(ClassEventScheduler)
	if len(got) != 1 || got[0].ID != "SCH0001" || got[0].Name != "harmonogram" {
		t.Fatalf("schedulers %+v", got)
	}
	if _, ok := parsed.ObjectMap["TIM0001"]; ok {
		t.Error("a timer peripheral is parsed")
	}
	if ClassEventScheduler.IsExposable() {
		t.Error("an event scheduler is exposable")
	}
	code := GenerateProxy(parsed, DefaultConfig())
	for _, want := range []string{
		`.harmonogram = RemoteEventScheduler:new(_clu, "SCH0001", "harmonogram")`,
		`registerObject("CLU212345678.SCH0001", `,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("proxy missing %s:\n%s", want, code)
		}
	}
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(code); err != nil {
		t.Fatal(err)
	}
	if out, err := engine.Execute(`local o = _:get("CLU212345678.SCH0001") return o._type .. " " .. tostring(o:_getExposeType())`); err != nil || out != "EVENT_SCHEDULER nil" {
		t.Errorf("registry: %q %v", out, err)
	}
}
