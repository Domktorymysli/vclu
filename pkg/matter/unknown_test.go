package matter

import (
	"math"
	"net/netip"
	"testing"

	"github.com/Domktorymysli/vclu-loom/client"
	brbinfo "github.com/Domktorymysli/vclu-loom/clusters/bridgeddevicebasicinformation"
	"github.com/Domktorymysli/vclu-loom/storage"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// reachable is the device's Reachable attribute as the library holds it.
func (s *Server) reachable(t *testing.T, path string) bool {
	t.Helper()
	d := s.device(path)
	if d == nil {
		t.Fatalf("%s not on the bridge", path)
	}
	var ok bool
	if err := s.with(func(r *running) error {
		return r.n.Do(func() error { ok = d.bd.Info.Reachable(); return nil })
	}); err != nil {
		t.Fatal(err)
	}
	return ok
}

// reachableAll waits until each path's device is reachable or not, in vclu and in the library.
func (s *Server) reachableAll(t *testing.T, want bool, paths ...string) {
	t.Helper()
	for _, p := range paths {
		eventually(t, p+" reachable "+map[bool]string{true: "true", false: "false"}[want], func() bool {
			var mine bool
			_ = s.with(func(r *running) error {
				r.mu.Lock()
				defer r.mu.Unlock()
				mine = r.devices[p].reachable
				return nil
			})
			return mine == want && s.reachable(t, p) == want
		})
	}
}

const (
	pathUnkLight = "CLU212345678.DOU0001"
	pathUnkPlug  = "CLU212345678.DOU0002"
	pathUnkPIR   = "CLU212345678.DIN0001"
	pathUnkDoor  = "CLU212345678.DIN0002"
	pathUnkTherm = "CLU212345678.THE0001"
	pathOffLight = "CLU212345679.DOU0001"
	pathOffPlug  = "CLU212345679.DOU0002"
	pathOffPIR   = "CLU212345679.DIN0001"
	pathOffDoor  = "CLU212345679.DIN0002"
	pathOffTherm = "CLU212345679.THE0001"
)

// Unknown is not off: a light, a plug, an occupancy and a contact sensor without a value and a
// thermostat without a mode, and the same on a CLU that does not answer, are unreachable (the
// ecosystems show no response, a command fails without reaching vclu), not Off, clear, open or
// Heat. A value makes them reachable; the CLU going offline and back is followed.
func TestUnknownIsUnreachable(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	no := false
	lua := &fakeLua{objs: []ExposedObject{
		{Path: pathUnkLight, Type: "light"},
		{Path: pathUnkPlug, Type: "switch"},
		{Path: pathUnkPIR, Type: "motion"},
		{Path: pathUnkDoor, Type: "binary_sensor"},
		{Path: pathUnkTherm, Type: "climate", Climate: &Climate{Min: 10, Max: 28, Active: "heat"}},
		{Path: pathOffLight, Type: "light", Value: 1.0, Available: &no},
		{Path: pathOffPlug, Type: "switch", Value: 0.0, Available: &no},
		{Path: pathOffPIR, Type: "motion", Value: 0.0, Available: &no},
		{Path: pathOffDoor, Type: "binary_sensor", Value: 1.0, Available: &no},
		{Path: pathOffTherm, Type: "climate", Available: &no,
			Climate: &Climate{Min: 10, Max: 28, Active: "heat", Mode: "heat", Current: ptr(21.0), Target: ptr(21.0)}},
	}}
	s := newTestServer(t, enabledDir(t), lua)
	all := []string{pathUnkLight, pathUnkPlug, pathUnkPIR, pathUnkDoor, pathUnkTherm,
		pathOffLight, pathOffPlug, pathOffPIR, pathOffDoor, pathOffTherm}
	s.reachableAll(t, false, all...)
	devs, err := s.Devices()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range devs {
		if d.Reachable {
			t.Errorf("the Matter page shows %s reachable", d.Path)
		}
	}

	// a controller sees no response and its command never reaches vclu
	n := commission(t, s, newController(t, storage.NewMemory()))
	ctx := ctx10(t)
	ep := s.endpointOf(pathUnkLight)
	if v, err := client.ReadAttribute(ctx, n, ep, brbinfo.ID, uint32(brbinfo.AttributeReachable), client.DecodeBool); err != nil || v {
		t.Fatalf("Reachable of an unknown light: %v %v", v, err)
	}
	if err := n.On(ctx, ep); err == nil {
		t.Fatal("a command to an unknown light succeeded")
	}
	if got := lua.took(); len(got) != 0 {
		t.Fatalf("a command to an unknown light reached vclu: %q", got)
	}

	// values come: reachable
	s.NotifyStateChange(pathUnkLight, 1, "light")
	s.NotifyStateChange(pathUnkPlug, 0, "switch")
	s.NotifyStateChange(pathUnkPIR, 1, "motion")
	s.NotifyStateChange(pathUnkDoor, 0, "binary_sensor")
	s.NotifyState(pathUnkTherm, `{"climate":{"min":10,"max":28,"active":"heat","mode":"off","current":20.5,"target":19}}`)
	s.reachableAll(t, true, pathUnkLight, pathUnkPlug, pathUnkPIR, pathUnkDoor, pathUnkTherm)
	if on, err := n.OnOff(ctx, ep); err != nil || !on {
		t.Fatalf("the light reported on: %v %v", on, err)
	}

	// the CLU stops answering: unknown again (bootstrap_go.lua's availability_changed hook)
	s.NotifyStateChange(pathUnkLight, math.NaN(), "light")
	s.NotifyStateChange(pathUnkPlug, math.NaN(), "switch")
	s.NotifyStateChange(pathUnkPIR, math.NaN(), "motion")
	s.NotifyStateChange(pathUnkDoor, math.NaN(), "binary_sensor")
	s.NotifyState(pathUnkTherm, `{"climate":{"min":10,"max":28,"active":"heat","mode":"off","current":null,"target":19},"available":false}`)
	s.reachableAll(t, false, pathUnkLight, pathUnkPlug, pathUnkPIR, pathUnkDoor, pathUnkTherm)
	if err := n.On(ctx, ep); err == nil {
		t.Fatal("a command to a light on an offline CLU succeeded")
	}

	// and back
	s.NotifyStateChange(pathOffLight, 1, "light")
	s.NotifyStateChange(pathOffPlug, 0, "switch")
	s.NotifyStateChange(pathOffPIR, 0, "motion")
	s.NotifyStateChange(pathOffDoor, 1, "binary_sensor")
	s.NotifyState(pathOffTherm, `{"climate":{"min":10,"max":28,"active":"heat","mode":"heat","current":21,"target":21}}`)
	s.reachableAll(t, true, pathOffLight, pathOffPlug, pathOffPIR, pathOffDoor, pathOffTherm)
}

// On vclu's real Lua: objects of a CLU never synced are unreachable from the start; the CLU
// going offline makes every one unreachable (availability_changed), and back they are
// reachable with their values.
func TestCluOfflineOnRealLua(t *testing.T) {
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		__go_send_command = function() return nil, "timeout" end
		__go_send_command_noreply = function() return true end
		CLU212345678 = CLU_REMOTE:new(212345678, "192.168.0.5", EventBus:getShared())
		local c = CLU212345678
		L = RemoteSwitch:new(c, "DOU0001", "lampa")
		expose(L, "light", { name = "Lampa", path = "CLU212345678.DOU0001" })
		P = RemoteSwitch:new(c, "DOU0002", "gniazdko")
		expose(P, "switch", { name = "Gniazdko", path = "CLU212345678.DOU0002" })
		M = RemoteSensor:new(c, "DIN0001", "ruch")
		expose(M, "motion", { name = "Ruch", path = "CLU212345678.DIN0001" })
		K = RemoteSensor:new(c, "DIN0002", "okno")
		expose(K, "binary_sensor", { name = "Okno", path = "CLU212345678.DIN0002" })
		TEMP = VirtualNumber:new("t_salon")
		TH = VirtualThermostat:new("salon", { source = TEMP, output = VirtualSwitch:new("grzalka"), setpoint = 21 })
		rawset(TH, "_clu", c)
		expose(TH, "climate", { name = "Salon", path = "CLU212345678.THE0001", min = 10, max = 28 })
	`)
	s := New(Options{Dir: enabledDir(t), Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
	e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, State: s.NotifyState, Enable: s.LuaEnable, Reset: s.LuaReset,
		Status: s.LuaStatus, Fabrics: s.LuaFabrics})
	loaded(t, s)
	t.Cleanup(s.Stop)
	values := []string{pathUnkLight, pathUnkPlug, pathUnkPIR, pathUnkDoor}
	s.reachableAll(t, false, values...)
	s.reachableAll(t, true, pathUnkTherm)

	luaRun(t, e, `L:updateState(1) P:updateState(0) M:updateState(1) K:updateState(0)`)
	s.reachableAll(t, true, values...)

	luaRun(t, e, `CLU212345678:_setAvailable(false)`)
	s.reachableAll(t, false, append(values, pathUnkTherm)...)
	// a write meanwhile is no reading
	luaRun(t, e, `L:updateState(0)`)
	s.reachableAll(t, false, pathUnkLight)

	luaRun(t, e, `CLU212345678:_setAvailable(true)`)
	s.reachableAll(t, true, append(values, pathUnkTherm)...)
	if d := s.device(pathUnkPIR); d == nil {
		t.Fatal("no occupancy sensor")
	}
	var last float64
	_ = s.with(func(r *running) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		last = r.devices[pathUnkPIR].last
		return nil
	})
	if last != 1 {
		t.Errorf("the occupancy sensor back at %v, want 1", last)
	}
}

// Unknown is not off for a colour light, an air conditioner and a light sensor too: no value
// (or no mode) is unreachable, a value makes them reachable, available false unreachable again.
func TestColorCoolingLightSensorUnknown(t *testing.T) {
	const pLED, pAC, pLux = "CLU212345678.LED0001", "CLU212345678.THE0003", "CLU212345678.ANA0010"
	lua := &fakeLua{objs: []ExposedObject{
		{Path: pLED, Type: "light", Dimmable: true, HasColor: true},
		{Path: pAC, Type: "climate", Climate: &Climate{Min: 16, Max: 30, Active: "cool"}},
		{Path: pLux, Type: "illuminance"},
	}}
	s := newTestServer(t, enabledDir(t), lua)
	s.reachableAll(t, false, pLED, pAC, pLux)
	s.NotifyState(pLED, `{"value":0,"color":{"r":255,"g":0,"b":0}}`)
	s.NotifyState(pAC, `{"climate":{"min":16,"max":30,"active":"cool","mode":"cool","current":26,"target":24}}`)
	s.NotifyStateChange(pLux, 120, "illuminance")
	s.reachableAll(t, true, pLED, pAC, pLux)
	s.NotifyState(pLED, `{"value":null,"color":{"r":255,"g":0,"b":0},"available":false}`)
	s.NotifyState(pAC, `{"climate":{"min":16,"max":30,"active":"cool","mode":"cool","current":null,"target":24},"available":false}`)
	s.NotifyStateChange(pLux, math.NaN(), "illuminance")
	s.reachableAll(t, false, pLED, pAC, pLux)
	if d := s.device(pLED); d == nil || d.known {
		t.Fatalf("the colour light's value is known: %+v", d)
	}
}
