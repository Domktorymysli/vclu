package lua

import (
	"strings"
	"sync"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/automation"
)

// The host reaches exposed devices only, acts as the automation and feeds changes back.
func TestAutomationHost(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	var mu sync.Mutex
	seen := map[string]any{}
	engine.SetAutomationStateHandler(func(path string, v any) {
		mu.Lock()
		seen[path] = v
		mu.Unlock()
	})
	luaOK(t, engine, `
		local sw = VirtualSwitch:new("lampa")
		registerObject("virt.lampa", sw)
		expose(sw, "switch", { name = "Lampa", path = "virt.lampa" })
		local ro = VirtualSwitch:new("czujnik")
		registerObject("virt.czujnik", ro)
		expose(ro, "switch", { name = "Czujnik", path = "virt.czujnik", readonly = true })
		registerObject("virt.ukryta", VirtualSwitch:new("ukryta"))
		local brama = VirtualSwitch:new("brama")
		registerObject("virt.brama", brama)
		expose(brama, "switch", { name = "Brama", path = "virt.brama", pulse = 500 })
		local piec = VirtualSwitch:new("piec")
		registerObject("virt.piec", piec)
		expose(piec, "switch", { name = "Piec", path = "virt.piec", device_class = "Boiler" })
		local dim = VirtualDimmer:new("salon")
		registerObject("virt.salon", dim)
		expose(dim, "dimmer", { name = "Salon", path = "virt.salon" })
		_actors = {}
		StateBus:getShared():on("state_changed", function(d) _actors[d.path] = d.actor end)`)

	host := AutomationHost{Engine: engine}
	infos := host.Describe([]string{"virt.lampa", "virt.czujnik", "virt.ukryta", "nie.ma", "virt.brama", "virt.piec"})
	if len(infos) != 4 {
		t.Fatalf("described %v", infos)
	}
	if len(infos["virt.lampa"].Methods) == 0 || len(infos["virt.czujnik"].Methods) != 0 || infos["virt.lampa"].Name != "Lampa" {
		t.Fatalf("methods %+v", infos)
	}
	// A cloud member's automation gets the app's switch actions, not every method.
	if app := infos["virt.lampa"].AppMethods; len(app) == 0 || len(app) >= len(infos["virt.lampa"].Methods) {
		t.Fatalf("app methods %v of %v", app, infos["virt.lampa"].Methods)
	}
	for _, m := range infos["virt.lampa"].AppMethods {
		if m != "on" && m != "off" && m != "switchOn" && m != "switchOff" {
			t.Fatalf("app method %s", m)
		}
	}
	if l := infos["virt.lampa"]; !l.AppSwitch || l.AppSetMax != 0 {
		t.Fatalf("a switch's app values: %+v", l)
	}
	// The app's level of a dimmer is its own 0..1, as the automation reads it.
	if d := host.Describe([]string{"virt.salon"})["virt.salon"]; d.AppSetMax != 1 {
		t.Fatalf("a dimmer's app values: %+v", d)
	}

	if err := host.Apply("automation:ganek", automation.Intent{Kind: "set", Path: "virt.lampa", Value: true}); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `_actors["virt.lampa"]`); got != "automation:ganek" {
		t.Fatalf("actor %q", got)
	}
	mu.Lock()
	v := seen["virt.lampa"]
	mu.Unlock()
	if v != true && v != 1.0 {
		t.Fatalf("change not fed back: %v", seen)
	}

	if err := host.Apply("automation:ganek", automation.Intent{Kind: "set", Path: "virt.czujnik", Value: true}); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("readonly set: %v", err)
	}
	if err := host.Apply("automation:ganek", automation.Intent{Kind: "set", Path: "virt.ukryta", Value: true}); err == nil {
		t.Fatal("set an unexposed device")
	}
	if err := host.Apply("automation:ganek", automation.Intent{Kind: "execute", Path: "virt.lampa", Method: "switchOff"}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"set", "_sync", "updateState"} {
		if err := host.Apply("automation:ganek", automation.Intent{Kind: "execute", Path: "virt.lampa", Method: m}); err == nil {
			t.Fatalf("internal method %s ran", m)
		}
	}
	// A gate (pulse) and a boiler (class) are blocked whatever the Automations column says:
	// readable, never controlled, by set or execute.
	for _, p := range []string{"virt.brama", "virt.piec"} {
		if !infos[p].Blocked || len(infos[p].Methods) != 0 {
			t.Fatalf("%s not blocked: %+v", p, infos[p])
		}
		for _, in := range []automation.Intent{{Kind: "set", Path: p, Value: true}, {Kind: "execute", Path: p, Method: "switchOn"}} {
			if err := host.Apply("automation:ganek", in); err == nil || !strings.Contains(err.Error(), "may not control") {
				t.Fatalf("%s %s: %v", in.Kind, p, err)
			}
		}
	}
	if infos["virt.lampa"].Blocked {
		t.Fatal("a lamp is blocked")
	}

	if err := host.Apply("automation:ganek", automation.Intent{Kind: "notify", Text: "hej"}); err != nil {
		t.Fatal(err)
	}
}
