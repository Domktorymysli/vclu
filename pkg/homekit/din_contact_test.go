package homekit

import (
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/brutella/hap/characteristic"
	"github.com/brutella/hap/service"
)

// A Grenton digital input (a gate, a float switch) is a contact sensor in HomeKit; other
// "sensor" sources (Satel, Jablotron, Modbus, a VirtualSensor) and an explicit motion stay motion.
const dinSetup = `
	CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80105, system:getEventBus())
	local _clu = CLU212345678
	gate = RemoteSensor:new(_clu, "DIN0002", "x180001305_DIN2_BRAMA_ZAMKNIETA")
	registerObject("CLU212345678.DIN0002", gate)
	pir = RemoteSensor:new(_clu, "DIN0003", "ruch")
	registerObject("CLU212345678.DIN0003", pir)
	analog = RemoteSensor:new(_clu, "ANA0001", "analog")
	registerObject("CLU212345678.ANA0001", analog)
	satel = RemoteGateSatelInput:new(_clu, "SAT0003", "pir_hall")
	registerObject("CLU212345678.SAT0003", satel)
	local own = DIN:new("DIN0009", { address = "1" }, 9, system:getEventBus())
	own._type = "DIN"
	registerObject("CLU212345678.DIN0009", own)
	virt = VirtualSensor:new("czujka")
	expose(virt, "sensor", { name = "Czujka", path = "hk:virt" })
	expose(pir, "motion", { name = "Ruch" })
	exposeRegistry()
`

func TestDinIsContactSensor(t *testing.T) {
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	exec(t, engine, dinSetup)
	s := &Server{}
	s.luaExecutor = engine
	// ids handed out before this change (as motion sensors) stay
	before := s.aidStore().id("CLU212345678.DIN0002")
	objs, err := s.fetchExposed()
	if err != nil {
		t.Fatal(err)
	}
	s.accessories = s.buildAccessories(objs)

	for path, want := range map[string]string{
		"CLU212345678.DIN0002": service.TypeContactSensor,
		"CLU212345678.DIN0009": service.TypeContactSensor,
		"CLU212345678.DIN0003": service.TypeMotionSensor, // expose(obj, "motion")
		"CLU212345678.ANA0001": service.TypeMotionSensor, // an analog input is no contact
		"CLU212345678.SAT0003": service.TypeMotionSensor,
		"hk:virt":              service.TypeMotionSensor,
	} {
		w := s.accessories[path]
		if w == nil {
			t.Errorf("%s has no accessory", path)
			continue
		}
		if got := w.Accessory.Ss[1].Type; got != want {
			t.Errorf("%s: service %s, want %s", path, got, want)
		}
	}
	if w := s.accessories["CLU212345678.DIN0002"]; w != nil && w.Accessory.Id != before {
		t.Errorf("accessory id %d, want %d kept", w.Accessory.Id, before)
	}

	// 1 (input active) is open, as for binary_sensor; 0 is closed
	state := findChar(s.accessories["CLU212345678.DIN0002"].Accessory, characteristic.TypeContactSensorState)
	if state == nil {
		t.Fatal("no ContactSensorState")
	}
	for _, c := range []struct {
		v    float64
		want int
	}{{1, characteristic.ContactSensorStateContactNotDetected}, {0, characteristic.ContactSensorStateContactDetected}} {
		s.accessories["CLU212345678.DIN0002"].UpdateFunc(c.v)
		if got := state.Value(); got != c.want {
			t.Errorf("value %g: contact state %v, want %d", c.v, got, c.want)
		}
	}
}
