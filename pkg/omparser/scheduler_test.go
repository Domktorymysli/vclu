package omparser

import (
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// A CLU's week scheduler (class 16, #445): registered as a RemoteScheduler, never exposed.
const weekSchedulerOM = `CLU212345678 = OBJECT:new(0, 0xC0A80004)
-- NAME_CLU DOM=CLU212345678

SCH0001 = OBJECT:new(16, "SCH0001")
-- NAME_PERIPHERY tydzien=SCH0001
`

func TestSchedulerProxy(t *testing.T) {
	parsed, err := Parse(weekSchedulerOM)
	if err != nil {
		t.Fatal(err)
	}
	got := parsed.GetObjectsByClass(ClassScheduler)
	if len(got) != 1 || got[0].ID != "SCH0001" || got[0].Name != "tydzien" {
		t.Fatalf("schedulers %+v", got)
	}
	if ClassScheduler.IsExposable() {
		t.Error("a scheduler is exposable")
	}
	code := GenerateProxy(parsed, DefaultConfig())
	for _, want := range []string{
		`.tydzien = RemoteScheduler:new(_clu, "SCH0001", "tydzien")`,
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
	if out, err := engine.Execute(`local o = _:get("CLU212345678.SCH0001") return o._type .. " " .. tostring(o:_getExposeType()) .. " " .. table.concat(o:subscribeFeatures(), ",")`); err != nil || out != "SCHEDULER nil 2,1" {
		t.Errorf("registry: %q %v", out, err)
	}
}
