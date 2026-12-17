package homekit

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/brutella/hap"
	"github.com/brutella/hap/characteristic"
)

// A DOUT exposed as "light" is switched with 1/0 (it used to get 100).
func TestOnOffLightWritesOne(t *testing.T) {
	rec := &recLua{state: "0"}
	s := &Server{luaExecutor: rec}
	w := s.createExposedAccessory(ExposedObject{Path: "CLU1.DOU1", Type: "light", Name: "Kanapa", Value: float64(0)}, false)
	if findChar(w.Accessory, characteristic.TypeBrightness) != nil {
		t.Error("on/off light got a brightness slider")
	}
	findChar(w.Accessory, characteristic.TypeOn).SetValueRequest(true, homeAppRequest())
	got := rec.writes()
	if len(got) != 1 || !strings.Contains(got[0], "h:setValue(1)") {
		t.Fatalf("ON wrote %v, want setValue(1)", got)
	}
}

// Dimmers, on the real runtime: value 0..1 shown as 0..100 %, the slider and
// ON/OFF use the dimmer's own methods (ON keeps the last brightness).
func TestDimmerOnRealLua(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		dim = VirtualDimmer:new("dim")
		expose(dim, "dimmer", { name = "Kinkiet", path = "hk:dim" })
	`); err != nil {
		t.Fatal(err)
	}
	s := &Server{luaExecutor: engine}
	objs, err := s.fetchExposed()
	if err != nil || len(objs) != 1 || !objs[0].Dimmable {
		t.Fatalf("dimmer not marked dimmable: %+v %v", objs, err)
	}
	w := s.createExposedAccessory(objs[0], false)
	on := findChar(w.Accessory, characteristic.TypeOn)
	bri := findChar(w.Accessory, characteristic.TypeBrightness)
	if bri == nil {
		t.Fatal("dimmer has no brightness")
	}

	bri.SetValueRequest(40, homeAppRequest())
	if v, _ := engine.Execute(`return tostring(dim:getValue())`); v != "0.4" {
		t.Fatalf("slider 40%% gave value %s", v)
	}
	on.SetValueRequest(false, homeAppRequest())
	if v, _ := engine.Execute(`return tostring(dim:getValue())`); v != "0" {
		t.Fatalf("OFF gave %s", v)
	}
	on.SetValueRequest(true, homeAppRequest())
	if v, _ := engine.Execute(`return tostring(dim:getValue())`); v != "0.4" {
		t.Fatalf("ON did not restore the last brightness: %s", v)
	}

	w.UpdateFunc(0.73)
	if bri.Value().(int) != 73 || !on.Value().(bool) {
		t.Errorf("value 0.73 shown as %v %%, on=%v", bri.Value(), on.Value())
	}
}

// Covers: vCLU and HomeKit both count 100 = open; the position, not the value, is shown.
func TestCoverOnRealLua(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		cov = VirtualCover:new("cov")
		cov:setPosition(30)
		expose(cov, "cover", { name = "Roleta", path = "hk:cov" })
	`); err != nil {
		t.Fatal(err)
	}
	s := &Server{luaExecutor: engine}
	objs, err := s.fetchExposed()
	if err != nil || objs[0].Position == nil || *objs[0].Position != 30 {
		t.Fatalf("cover position not exported: %+v %v", objs, err)
	}
	w := s.createExposedAccessory(objs[0], false)
	if !w.Refetch {
		t.Error("cover must re-read its position on state events")
	}
	cur := findChar(w.Accessory, characteristic.TypeCurrentPosition)
	if cur.Value().(int) != 30 {
		t.Fatalf("vCLU 30 shown as %v, want 30", cur.Value())
	}
	findChar(w.Accessory, characteristic.TypeTargetPosition).SetValueRequest(100, homeAppRequest())
	if v, _ := engine.Execute(`return tostring(cov:getPosition())`); v != "100" {
		t.Fatalf("'open fully' gave vCLU position %s, want 100", v)
	}
	if v, ok := s.GetCurrentState("hk:cov"); !ok || v != 100 {
		t.Errorf("state read %v %v, want the position", v, ok)
	}
}

// The Lua loop only queues; a slow Home app connection does not block it,
// and only the latest value per object is sent.
func TestNotifyDoesNotBlockLuaLoop(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	var got []float64
	s := &Server{accessories: map[string]*AccessoryWrapper{
		"p": {UpdateFunc: func(v float64) {
			<-release
			mu.Lock()
			got = append(got, v)
			mu.Unlock()
		}},
	}}
	wake := make(chan struct{}, 1)
	s.wake = wake
	done := make(chan struct{})
	go func() { s.runNotifier(t.Context(), wake); close(done) }()

	start := time.Now()
	s.NotifyStateChange("p", 1, "switch") // worker blocks in UpdateFunc
	time.Sleep(20 * time.Millisecond)
	for i := 2; i <= 50; i++ {
		s.NotifyStateChange("p", float64(i), "switch")
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("NotifyStateChange blocked for %v", d)
	}
	close(release)
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) < 1 || got[len(got)-1] != 50 || len(got) > 3 {
		t.Errorf("delivered %v, want the first and then only the latest (50)", got)
	}
}

func TestValidatePin(t *testing.T) {
	for pin, ok := range map[string]bool{
		"00102003": true, "73519284": true,
		"1234567": false, "123456789": false, "1234abcd": false, "12345678": false, "00000000": false,
	} {
		if err := ValidatePin(pin); (err == nil) != ok {
			t.Errorf("ValidatePin(%q) = %v", pin, err)
		}
	}
}

// An object that has not reported yet is not shown as off.
func TestUnknownStateIsNotZero(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		local o = VirtualObject:new("x")
		o._state = nil
		expose(o, "switch", { path = "hk:unknown" })
	`); err != nil {
		t.Fatal(err)
	}
	s := &Server{luaExecutor: engine}
	if v, ok := s.GetCurrentState("hk:unknown"); ok {
		t.Errorf("unknown state read as %v", v)
	}
}

// Older configs have no PIN or name: the bridge still starts, with hap's defaults.
func TestEmptyPinAndNameGetDefaults(t *testing.T) {
	pin, name := bridgeIdentity(&config.VCLUHomeKitConfig{})
	if pin != "00102003" || name != "vCLU Bridge" || ValidatePin(pin) != nil {
		t.Errorf("defaults: %q %q", pin, name)
	}
}

// A Grenton roller has not reported a position: its movement value must not
// be shown as one.
func TestCoverWithoutPositionIgnoresValue(t *testing.T) {
	s := &Server{}
	w := s.createExposedAccessory(ExposedObject{Path: "r", Type: "cover", Name: "R", Value: float64(2), HasPos: true}, false)
	if v := findChar(w.Accessory, characteristic.TypeCurrentPosition).Value().(int); v == 98 {
		t.Error("movement state 2 shown as position 98")
	}
}

// Changes queued while no bridge ran are delivered when it starts.
func TestQueuedChangesDeliveredOnStart(t *testing.T) {
	got := make(chan float64, 1)
	s := &Server{accessories: map[string]*AccessoryWrapper{"p": {UpdateFunc: func(v float64) { got <- v }}}}
	s.NotifyStateChange("p", 7, "switch") // no notifier yet
	wake := make(chan struct{}, 1)
	wake <- struct{}{} // what start() does
	go s.runNotifier(t.Context(), wake)
	select {
	case v := <-got:
		if v != 7 {
			t.Errorf("delivered %v", v)
		}
	case <-time.After(time.Second):
		t.Fatal("queued change not delivered")
	}
}

// A Grenton roller without a reported position shows the target after a
// write instead of "opening..." forever.
func TestCoverWithoutPositionShowsTarget(t *testing.T) {
	s := &Server{luaExecutor: &missingPosLua{}}
	w := s.createExposedAccessory(ExposedObject{Path: "r", Type: "cover", Name: "R", HasPos: true}, false)
	findChar(w.Accessory, characteristic.TypeTargetPosition).SetValueRequest(60, homeAppRequest())
	if v := findChar(w.Accessory, characteristic.TypeCurrentPosition).Value().(int); v != 60 {
		t.Errorf("current position %d after a write, want the target 60", v)
	}
}

// A Grenton roller from the Home app, on the real runtime: with a position the target
// goes to SetPosition (HomeKit 100 = open, Grenton 100 % = open); without one (class 11)
// there is no SetPosition, so the target opens or closes it.
func TestGrentonRollerFromHomeApp(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		_sent = {}
		local clu = { executeNoReply = function(s, i, cmd) table.insert(_sent, cmd) end }
		local r = RemoteCover:new(clu, "ROL1", "salon")
		r._hasPosition = true
		expose(r, "cover", { name = "Salon", path = "hk:salon" })
		expose(RemoteCover:new(clu, "ROL2", "strych"), "cover", { name = "Strych", path = "hk:strych" })
	`); err != nil {
		t.Fatal(err)
	}
	s := &Server{luaExecutor: engine}
	objs, err := s.fetchExposed()
	if err != nil {
		t.Fatal(err)
	}
	// one accessory per roller, as in the Home app: a target equal to the last one is no change
	acc := map[string]*AccessoryWrapper{}
	for _, o := range objs {
		acc[o.Path] = s.createExposedAccessory(o, false)
	}
	for _, c := range []struct {
		path   string
		target int
		want   string
	}{
		{"hk:salon", 60, "ROL1:execute(10, 60, 91)"},
		{"hk:salon", 0, "ROL1:execute(10, 0, 91)"},
		{"hk:strych", 100, "ROL2:execute(0, 0)"},
		{"hk:strych", 40, "ROL2:execute(1, 0)"},
		{"hk:strych", 60, "ROL2:execute(0, 0)"},
		{"hk:strych", 0, "ROL2:execute(1, 0)"},
		{"hk:strych", 50, "ROL2:execute(0, 0)"},
	} {
		w := acc[c.path]
		if _, err := engine.Execute(`_sent = {}`); err != nil {
			t.Fatal(err)
		}
		findChar(w.Accessory, characteristic.TypeTargetPosition).SetValueRequest(c.target, homeAppRequest())
		if got, _ := engine.Execute(`return table.concat(_sent, ";")`); got != c.want {
			t.Errorf("%s target %d sent %q, want %q", c.path, c.target, got, c.want)
		}
	}
}

// missingPosLua: writes succeed, the position stays unknown.
type missingPosLua struct{}

func (missingPosLua) Execute(script string) (string, error) {
	if isStateRead(script) {
		return "nil", nil
	}
	return "ok", nil
}

func TestInvalidPinIsNotRetried(t *testing.T) {
	if err := ValidatePin("12345678"); !errors.Is(err, ErrInvalidPin) {
		t.Fatalf("%v", err)
	}
}

type jsonLua struct{ out string }

func (j *jsonLua) Execute(string) (string, error) { return j.out, nil }

// Satel names come from the panel after the bridge started: a changed name
// must rebuild the bridge, an unchanged set must not.
func TestNameChangeRebuildsBridge(t *testing.T) {
	lua := &jsonLua{out: `[{"path":"satel.zone.1","type":"sensor","name":"satel.zone.1","satel":true}]`}
	s := &Server{luaExecutor: lua}
	objs, err := s.fetchExposed()
	if err != nil {
		t.Fatal(err)
	}
	s.built = objs
	s.signature = s.signatureOf(objs)
	if s.exposedChanged() {
		t.Fatal("unchanged set reported as changed")
	}
	lua.out = `[{"path":"satel.zone.1","type":"sensor","name":"PIR HOL","satel":true}]`
	if !s.exposedChanged() {
		t.Fatal("a new name did not trigger a rebuild")
	}
	lua.out = `[]` // a read mid-reload keeps the built set
	if s.exposedChanged() {
		t.Fatal("an empty read triggered a rebuild")
	}
}

// On the real runtime: a CLU that stops answering makes its accessories "not responding"
// (the hook sends nil, read as NaN), and its next answer shows the value again; nil from
// __go_homekit_notify is never 0.
func TestCluOfflineNotResponding(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	var mu sync.Mutex
	got := map[string]float64{}
	engine.SetHomeKitStateHandler(func(path string, v float64, _ string) {
		mu.Lock()
		got[path] = v
		mu.Unlock()
	})
	if _, err := engine.Execute(`
		CLU221000999 = CLU_REMOTE:new(221000999, "192.168.0.7", EventBus:getShared())
		SW = RemoteSwitch:new(CLU221000999, "DOU0001", "sw")
		expose(SW, "switch", { path = "hk:sw" })
		SW:updateState(1)`); err != nil {
		t.Fatal(err)
	}
	s := &Server{luaExecutor: engine}
	w := s.createExposedAccessory(ExposedObject{Path: "hk:sw", Type: "switch", Name: "S", Value: float64(1)}, false)
	s.accessories = map[string]*AccessoryWrapper{"hk:sw": w}
	on := findChar(w.Accessory, characteristic.TypeOn)
	req := homeAppRequest()

	last := func() float64 {
		mu.Lock()
		defer mu.Unlock()
		return got["hk:sw"]
	}
	if _, err := engine.Execute(`CLU221000999:_unreachable(true)`); err != nil {
		t.Fatal(err)
	}
	if v := last(); !math.IsNaN(v) {
		t.Errorf("CLU down notified %v, want NaN", v)
	}
	s.deliver("hk:sw", last())
	if _, code := on.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
		t.Errorf("CLU down: On answers %d", code)
	}
	if _, st := s.readState("hk:sw"); st != stateUnknown {
		t.Errorf("CLU down: read %d, want unknown", st)
	}
	s.refreshAllStates(context.TODO())
	if _, code := on.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
		t.Errorf("CLU down after a refresh: On answers %d", code)
	}
	// a local (optimistic) write while the CLU does not answer stays unknown
	if _, err := engine.Execute(`SW:updateState(0)`); err != nil {
		t.Fatal(err)
	}
	if v := last(); !math.IsNaN(v) {
		t.Errorf("write with the CLU down notified %v, want NaN", v)
	}

	if _, err := engine.Execute(`SW:updateState(1) CLU221000999:_answered()`); err != nil {
		t.Fatal(err)
	}
	if v := last(); v != 1 {
		t.Errorf("CLU back notified %v, want 1", v)
	}
	s.deliver("hk:sw", last())
	if v, code := on.ValueRequest(req); code != 0 || v != true {
		t.Errorf("CLU back: %v, code %d", v, code)
	}
}

// Reading what HomeKit shows of a cover never reported, or announcing its CLU back, asks the
// CLU nothing: a get would block the Lua loop for its timeout against a dead CLU.
func TestUnknownCoverAsksCLUNothing(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	var mu sync.Mutex
	var asked []string
	engine.SetCommandSender(func(ip, script string) (string, error) {
		mu.Lock()
		asked = append(asked, script)
		mu.Unlock()
		return "", errors.New("timeout")
	})
	engine.SetHomeKitStateHandler(func(string, float64, string) {})
	if _, err := engine.Execute(`
		CLU221000998 = CLU_REMOTE:new(221000998, "192.168.0.8", EventBus:getShared())
		ROL = RemoteCover:new(CLU221000998, "ROL0001", "rol")
		ROL._hasPosition = true
		OLD = RemoteCover:new(CLU221000998, "ROL0002", "old")
		expose(ROL, "cover", { path = "hk:rol" })
		expose(OLD, "cover", { path = "hk:old" })`); err != nil {
		t.Fatal(err)
	}
	s := &Server{luaExecutor: engine}
	for _, p := range []string{"hk:rol", "hk:old"} {
		if _, st := s.readState(p); st != stateUnknown {
			t.Errorf("%s: read %d, want unknown", p, st)
		}
	}
	if _, err := engine.Execute(`CLU221000998:_unreachable(true) CLU221000998:_answered()`); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 0 {
		t.Errorf("asked the CLU %v", asked)
	}
}
