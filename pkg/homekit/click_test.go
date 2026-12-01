package homekit

import (
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/brutella/hap/characteristic"
)

// A button exposed as click: a StatelessProgrammableSwitch whose presses the Home app offers
// as automation triggers.

const clickSetup = `
	local clu = { executeNoReply = function() end }
	bell = VirtualClick:new("dzwonek")
	expose(bell, "click", { name = "Dzwonek", path = "hk:bell", kinds = { "single", "long" } })
	all = VirtualClick:new("przycisk")
	expose(all, "click", { name = "Przycisk", path = "hk:all" })
	din = RemoteSensor:new(clu, "DIN1", "wejscie")
	_registry["CLU1.DIN1"] = din
	expose(din, "click", { name = "Wejście" })
`

func TestClickAccessory(t *testing.T) {
	s := &Server{}
	for _, c := range []struct {
		kinds []string
		valid []int
	}{
		{[]string{"single", "long"}, []int{0, 2}},
		{[]string{"long", "double"}, []int{1, 2}},
		{nil, []int{0, 1, 2}},
	} {
		w := s.createExposedAccessory(ExposedObject{Path: "b", Type: "click", Name: "B", Kinds: c.kinds}, false)
		if w == nil {
			t.Fatal("click has no accessory")
		}
		if len(w.Accessory.Ss) < 2 || w.Accessory.Ss[1].Type != "89" {
			t.Fatalf("no StatelessProgrammableSwitch service: %+v", w.Accessory.Ss)
		}
		ev := findChar(w.Accessory, characteristic.TypeProgrammableSwitchEvent)
		if ev == nil {
			t.Fatal("no ProgrammableSwitchEvent")
		}
		if !slices.Equal(ev.ValidVals, c.valid) {
			t.Errorf("kinds %v: valid values %v, want %v", c.kinds, ev.ValidVals, c.valid)
		}
		if hasPerm(ev, characteristic.PermissionWrite) || !hasPerm(ev, characteristic.PermissionEvents) {
			t.Errorf("permissions %v, want read and events only", ev.Permissions)
		}
		if v, _ := ev.ValueRequest(homeAppRequest()); v != nil {
			t.Errorf("a read gave %v, want null (HAP)", v)
		}
		if w.UpdateFunc != nil || w.ClickFunc == nil {
			t.Error("a click must have a click function and no state to update")
		}
	}
}

// clickRecorder collects the events sent on a ProgrammableSwitchEvent.
type clickRecorder struct {
	mu   sync.Mutex
	sent []int
}

func (r *clickRecorder) watch(c *characteristic.C) {
	c.OnCValueUpdate(func(_ *characteristic.C, v, _ any, _ *http.Request) {
		r.mu.Lock()
		r.sent = append(r.sent, v.(int))
		r.mu.Unlock()
	})
}

func (r *clickRecorder) get() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int(nil), r.sent...)
}

func waitClicks(t *testing.T, what string, r *clickRecorder, want []int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !slices.Equal(r.get(), want); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: sent %v, want %v", what, r.get(), want)
		}
	}
}

// Each click reaches the Home app in order, also the same kind twice; a kind the button does
// not have, the source's own value and a refresh send nothing.
func TestClickReachesHomeKit(t *testing.T) {
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	exec(t, engine, clickSetup)
	s := &Server{luaExecutor: engine}
	objs, err := s.fetchExposed()
	if err != nil {
		t.Fatal(err)
	}
	s.accessories = s.buildAccessories(objs)
	startNotifier(t, engine, s)

	rec := map[string]*clickRecorder{}
	for _, p := range []string{"hk:bell", "hk:all", "CLU1.DIN1"} {
		w := s.accessories[p]
		if w == nil {
			t.Fatalf("%s has no accessory", p)
		}
		rec[p] = &clickRecorder{}
		rec[p].watch(findChar(w.Accessory, characteristic.TypeProgrammableSwitchEvent))
	}
	if v := findChar(s.accessories["CLU1.DIN1"].Accessory, characteristic.TypeProgrammableSwitchEvent).ValidVals; !slices.Equal(v, []int{0, 2}) {
		t.Errorf("a Grenton input's valid values %v, want single and long", v)
	}

	exec(t, engine, `bell:click("long"); bell:click("long"); bell:click("double"); bell:click()`)
	waitClicks(t, "bell", rec["hk:bell"], []int{2, 2, 0})
	exec(t, engine, `all:click("double")`)
	waitClicks(t, "all", rec["hk:all"], []int{1})

	exec(t, engine, `din:updateState(1); din:updateState(0); _:event("CLU1.DIN1.OnLongPress")`)
	waitClicks(t, "a Grenton input", rec["CLU1.DIN1"], []int{2})

	s.refreshAllStates(t.Context())
	exec(t, engine, `all:click()`) // a marker: everything before it has been delivered
	waitClicks(t, "after a refresh", rec["hk:all"], []int{1, 0})
	if got := rec["hk:bell"].get(); !slices.Equal(got, []int{2, 2, 0}) {
		t.Errorf("bell after the refresh: %v", got)
	}
	if got := rec["CLU1.DIN1"].get(); !slices.Equal(got, []int{2}) {
		t.Errorf("the input's value or a refresh was sent as a click: %v", got)
	}
}

// Clicks are kept in order while the notifier is behind, the oldest dropped past the bound.
func TestClicksQueuedInOrder(t *testing.T) {
	s := &Server{}
	for i := 0; i < maxPendingClicks+2; i++ {
		s.NotifyStateChange("b", float64(i%3), "click")
	}
	s.NotifyStateChange("b", 1, "")
	if len(s.clicks) != maxPendingClicks || s.clicks[0].code != 2 || s.pending["b"] != 1 {
		t.Errorf("queued %d clicks, first %d, value %v", len(s.clicks), s.clicks[0].code, s.pending["b"])
	}
}

// Changing a click's kinds rebuilds the bridge: the valid values are in the accessory.
func TestSignatureFollowsClickKinds(t *testing.T) {
	s := &Server{}
	a := s.signatureOf([]ExposedObject{{Path: "b", Type: "click", Kinds: []string{"single"}}})
	b := s.signatureOf([]ExposedObject{{Path: "b", Type: "click", Kinds: []string{"single", "long"}}})
	if a == b {
		t.Error("kinds changed and the signature did not")
	}
}
