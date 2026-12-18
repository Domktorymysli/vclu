package matter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Domktorymysli/vclu-loom/client"
	fc "github.com/Domktorymysli/vclu-loom/clusters/fancontrol"
	tc "github.com/Domktorymysli/vclu-loom/clusters/thermostat"
	wc "github.com/Domktorymysli/vclu-loom/clusters/windowcovering"
	"github.com/Domktorymysli/vclu-loom/dm"
	"github.com/Domktorymysli/vclu-loom/storage"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// loaded is the end of a Lua load (main's LoadInitialData, a reload's hook).
func loaded(t *testing.T, s *Server) {
	t.Helper()
	if err := s.Loaded(); err != nil {
		t.Fatal(err)
	}
}

func luaRun(t *testing.T, e *lua.LuaEngine, code string) string {
	t.Helper()
	out, err := e.Execute(code)
	if err != nil {
		t.Fatalf("%s: %v", code, err)
	}
	return out
}

// The bridge on vclu's real Lua runtime: expose() feeds it, a controller's command runs
// lua/command.lua on the object, a change in vclu reaches Matter through the StateBus hook,
// and Matter.bridge() reports it to scripts.
func TestBridgeOnRealLua(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		lampa = VirtualSwitch:new("lampa")
		expose(lampa, "light", { name = "Sufit", area = "Salon", path = "CLU212345678.DOU0001" })
		kinkiet = VirtualDimmer:new("kinkiet")
		expose(kinkiet, "dimmer", { name = "Kinkiet", path = "CLU212345678.DIM0001" })
		syrena = VirtualSwitch:new("syrena")
		expose(syrena, "switch", { name = "Syrena", path = "CLU212345678.DOU0002", readonly = true })
	`)
	s := New(Options{Dir: enabledDir(t), Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
	e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, State: s.NotifyState, Status: s.LuaStatus, Fabrics: s.LuaFabrics})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)

	var st Status
	if err := json.Unmarshal([]byte(luaRun(t, e, `return JSON:encode(Matter.bridge():status())`)), &st); err != nil ||
		!st.Running || st.Devices != 3 {
		t.Fatalf("Matter.bridge():status() = %+v %v", st, err)
	}
	// the code is the panel's: no way to it from Lua, also with the window open
	p, err := s.Pairing()
	if err != nil || p.Manual == "" || !st.WindowOpen {
		t.Fatalf("pairing %+v %v, status %+v", p, err, st)
	}
	if got := luaRun(t, e, `return tostring(Matter.bridge().pairing) .. tostring(__go_matter_pairing) .. JSON:encode(Matter.bridge():status())`); !strings.HasPrefix(got, "nilnil") || strings.Contains(got, p.Manual) {
		t.Fatalf("the pairing code reaches Lua: %q", got)
	}

	c := newController(t, storage.NewMemory())
	n := commission(t, s, c)
	ctx := ctx10(t)
	lamp, dim, siren := s.endpointOf("CLU212345678.DOU0001"), s.endpointOf("CLU212345678.DIM0001"), s.endpointOf("CLU212345678.DOU0002")

	if err := n.On(ctx, lamp); err != nil {
		t.Fatal(err)
	}
	if v := luaRun(t, e, `return tostring(lampa:getValue())`); v != "1" {
		t.Fatalf("lampa = %s after On", v)
	}
	luaRun(t, e, `lampa:setValue(0)`) // at the wall
	eventually(t, "off from vclu", func() bool { on, err := n.OnOff(ctx, lamp); return err == nil && !on })

	// a dimmer: MoveToLevelWithOnOff from off lights it at that level
	if err := n.MoveToLevel(ctx, dim, 127, dm.NonNull[uint16](0), true); err != nil {
		t.Fatal(err)
	}
	if v := luaRun(t, e, `return tostring(kinkiet:getBrightness())`); v != "50" {
		t.Fatalf("brightness %s, want 50", v)
	}
	if err := n.MoveToLevel(ctx, dim, 254, dm.NonNull[uint16](0), false); err != nil {
		t.Fatal(err)
	}
	if v := luaRun(t, e, `return tostring(kinkiet:getBrightness())`); v != "100" {
		t.Fatalf("brightness %s, want 100", v)
	}
	if err := n.Off(ctx, dim); err != nil {
		t.Fatal(err)
	}
	if v := luaRun(t, e, `return tostring(kinkiet:getValue())`); v != "0" {
		t.Fatalf("dimmer %s after Off", v)
	}

	// read-only in vclu: refused, the object untouched
	if err := n.On(ctx, siren); err == nil {
		t.Fatal("a read-only object was switched")
	}
	if v := luaRun(t, e, `return tostring(syrena:getValue())`); v != "0" {
		t.Fatalf("syrena = %s", v)
	}

	// status() counts the commands, the refused one as a failure, and the controller's session
	if got := luaRun(t, e, `local s = Matter.bridge():status()
		return string.format("%s %s %s %s", tostring(s.sessions >= 1), tostring(s.commands >= 5), s.failures,
			tostring(s.lastCommand > 0))`); got != "true true 1 true" {
		t.Fatalf("status() counters: %q", got)
	}

	var fabrics []Fabric
	if err := json.Unmarshal([]byte(luaRun(t, e, `return JSON:encode(Matter.bridge():fabrics())`)), &fabrics); err != nil || len(fabrics) != 1 {
		t.Fatalf("Matter.bridge():fabrics() = %+v %v", fabrics, err)
	}
}

// Switched off on the Matter page, the bridge stays off after a Lua reload and a restart
// although a module calls Matter.bridge():name(); the page is told that code asks for it.
func TestPanelOffSurvivesReload(t *testing.T) {
	const module = `
		lampa = VirtualSwitch:new("lampa")
		expose(lampa, "light", { name = "Sufit", path = "CLU212345678.DOU0001" })
		Matter.bridge():name("Dom")
	`
	dir := pairedDir(t)
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	connect := func(s *Server) {
		e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, State: s.NotifyState, Enable: s.LuaEnable, Reset: s.LuaReset,
			Status: s.LuaStatus, Fabrics: s.LuaFabrics})
	}
	s := New(Options{Dir: dir, Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
	t.Cleanup(s.Stop)
	connect(s)
	luaRun(t, e, module)
	loaded(t, s)
	if st := s.Status(); !st.Running || st.Name != "Dom" || st.Devices != 1 {
		t.Fatalf("code on an untouched panel: %+v", st)
	}

	if err := s.Configure(false, "Dom", 0); err != nil {
		t.Fatal(err)
	}
	if err := e.Reinitialize("VCLU"); err != nil {
		t.Fatal(err)
	}
	if s.Status().KeptOff {
		t.Fatal("a reload forgets what the old code asked")
	}
	luaRun(t, e, module)
	loaded(t, s)
	var st Status
	if err := json.Unmarshal([]byte(luaRun(t, e, `return JSON:encode(Matter.bridge():status())`)), &st); err != nil ||
		st.Running || st.Enabled || !st.KeptOff {
		t.Fatalf("after a reload: %+v %v", st, err)
	}

	// a restart of vclu: the same
	s.Stop()
	if err := e.Reinitialize("VCLU"); err != nil {
		t.Fatal(err)
	}
	s = New(Options{Dir: dir, Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
	t.Cleanup(s.Stop)
	connect(s)
	luaRun(t, e, module)
	loaded(t, s)
	if st := s.Status(); st.Running || !st.KeptOff {
		t.Fatalf("after a restart: %+v", st)
	}

	// on on the page: running, the hint gone
	if err := s.Configure(true, "Dom", 0); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); !st.Running || st.KeptOff {
		t.Fatalf("on on the page: %+v", st)
	}
}

// A Grenton roller with slats, a virtual thermostat, a fan and a scene on vclu's real Lua:
// the hooks bring position, movement, slats, temperature, target and mode to Matter, a
// command reaches the object in Grenton's direction, and no start sends the CLU anything.
func TestNewTypesOnRealLua(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		SENT = {}
		local clu = { executeNoReply = function(self, n, s) SENT[#SENT + 1] = s end }
		ROL = RemoteCover:new(clu, "ROL0001", "roleta")
		ROL._hasPosition, ROL._hasTilt, ROL._lastState, ROL._movement, ROL._lastTilt = true, true, 40, 0, 45
		expose(ROL, "cover", { name = "Roleta", path = "CLU212345678.ROL0001" })
		TEMP = VirtualNumber:new("t_salon")
		TH = VirtualThermostat:new("salon", { source = TEMP, output = VirtualSwitch:new("grzalka"), setpoint = 21 })
		expose(TH, "climate", { name = "Salon", path = "CLU212345678.THE0001", min = 10, max = 28 })
		FAN = VirtualNumber:new("wentylator")
		expose(FAN, "fan", { name = "Wentylator", path = "CLU212345678.DOU0010" })
		RAN = 0
		expose({ execute = function() RAN = RAN + 1 end }, "scene", { name = "Wieczór", path = "scene.wieczor" })
	`)
	dir := enabledDir(t)
	start := func() *Server {
		s := New(Options{Dir: dir, Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
		e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, State: s.NotifyState, Status: s.LuaStatus,
			Fabrics: s.LuaFabrics})
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Stop)
		return s
	}
	s := start()
	if got := luaRun(t, e, `return tostring(#SENT)`); got != "0" {
		t.Fatalf("the start sent the CLU %s commands", got)
	}
	c := newController(t, storage.NewMemory())
	n := commission(t, s, c)
	ctx := ctx10(t)
	cover, therm := s.endpointOf("CLU212345678.ROL0001"), s.endpointOf("CLU212345678.THE0001")
	fan, scene := s.endpointOf("CLU212345678.DOU0010"), s.endpointOf("scene.wieczor")
	lift := func() dm.Nullable[uint16] {
		return readU16(t, ctx, n, cover, wc.ID, uint32(wc.AttributeCurrentPositionLiftPercent100ths))
	}
	if v := lift(); v != dm.NonNull[uint16](6000) {
		t.Fatalf("lift %v, want 6000 (40 %% open)", v)
	}

	// from the CLU: moving down, slats at 90°, then stopped at 20 %
	luaRun(t, e, `ROL:_setMovement(2); ROL:_setTilt(90)`)
	eventually(t, "closing and slats closed", func() bool {
		st := readU8(t, ctx, n, cover, wc.ID, uint32(wc.AttributeOperationalStatus))
		return st == dm.NonNull[uint8](0x2|0x2<<2) &&
			readU16(t, ctx, n, cover, wc.ID, uint32(wc.AttributeCurrentPositionTiltPercent100ths)) == dm.NonNull[uint16](10000)
	})
	luaRun(t, e, `ROL:updateState(20); ROL:_setMovement(0)`)
	eventually(t, "stopped at 20 %", func() bool { return lift() == dm.NonNull[uint16](8000) })

	// commands in Grenton's terms: 25 % closed is SetPosition 75, slats half closed are 45°
	if _, err := n.Invoke(ctx, client.Command{Endpoint: cover, Cluster: wc.ID, Command: uint32(wc.CommandGoToLiftPercentage),
		Fields: &wc.GoToLiftPercentageRequest{LiftPercent100thsValue: 2500}}); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Invoke(ctx, client.Command{Endpoint: cover, Cluster: wc.ID, Command: uint32(wc.CommandGoToTiltPercentage),
		Fields: &wc.GoToTiltPercentageRequest{TiltPercent100thsValue: 5000}}); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Invoke(ctx, client.Command{Endpoint: cover, Cluster: wc.ID, Command: uint32(wc.CommandStopMotion)}); err != nil {
		t.Fatal(err)
	}
	if got := luaRun(t, e, `return table.concat(SENT, " ")`); got != "ROL0001:execute(10, 75, 91) ROL0001:execute(9, 45) ROL0001:execute(3)" {
		t.Fatalf("the CLU got %q", got)
	}

	// thermostat: limits, the reading from its source, a target set in vclu
	if v := readI16(t, ctx, n, therm, tc.AttributeLocalTemperature); !v.IsNull() {
		t.Fatalf("no reading yet, LocalTemperature %v", v)
	}
	luaRun(t, e, `TEMP:setValue(22.3); TH:setSetpoint(19)`)
	eventually(t, "22.3 °C, target 19", func() bool {
		return readI16(t, ctx, n, therm, tc.AttributeLocalTemperature) == dm.NonNull[int16](2230) &&
			readI16(t, ctx, n, therm, tc.AttributeOccupiedHeatingSetpoint) == dm.NonNull[int16](1900)
	})
	if err := client.WriteAttribute(ctx, n, therm, tc.ID, uint32(tc.AttributeOccupiedHeatingSetpoint), client.IntValue(2350), 0); err != nil {
		t.Fatal(err)
	}
	eventually(t, "setpoint in vclu", func() bool { return luaRun(t, e, `return tostring(TH:getSetpoint())`) == "23.5" })
	if err := client.WriteAttribute(ctx, n, therm, tc.ID, uint32(tc.AttributeSystemMode), client.UintValue(uint64(tc.SystemModeOff)), 0); err != nil {
		t.Fatal(err)
	}
	eventually(t, "stopped in vclu", func() bool { return luaRun(t, e, `return tostring(TH:getState())`) == "0" })
	luaRun(t, e, `TH:start()`)
	eventually(t, "Heat from vclu", func() bool {
		return readU8(t, ctx, n, therm, tc.ID, uint32(tc.AttributeSystemMode)) == dm.NonNull(uint8(tc.SystemModeHeat))
	})

	// fan: speed 3 is 75 %; 25 % from Matter is speed 1
	luaRun(t, e, `FAN:setValue(3)`)
	eventually(t, "75 %", func() bool {
		return readU8(t, ctx, n, fan, fc.ID, uint32(fc.AttributePercentSetting)) == dm.NonNull[uint8](75)
	})
	if err := client.WriteAttribute(ctx, n, fan, fc.ID, uint32(fc.AttributePercentSetting), client.UintValue(25), 0); err != nil {
		t.Fatal(err)
	}
	eventually(t, "speed 1 in vclu", func() bool { return luaRun(t, e, `return tostring(FAN:getValue())`) == "1" })

	// scene: runs once, shows off
	if err := n.On(ctx, scene); err != nil {
		t.Fatal(err)
	}
	if got := luaRun(t, e, `return tostring(RAN)`); got != "1" {
		t.Fatalf("scene ran %s times", got)
	}
	eventually(t, "scene off", func() bool { on, err := n.OnOff(ctx, scene); return err == nil && !on })

	// a restart sends the CLU nothing, the endpoints stay
	luaRun(t, e, `SENT = {}`)
	s.Stop()
	s = start()
	if got := luaRun(t, e, `return tostring(#SENT)`); got != "0" {
		t.Fatalf("a restart sent the CLU %s commands", got)
	}
	if s.endpointOf("CLU212345678.ROL0001") != cover || s.endpointOf("CLU212345678.THE0001") != therm ||
		s.endpointOf("CLU212345678.DOU0010") != fan || s.endpointOf("scene.wieczor") != scene {
		t.Fatal("an endpoint moved at the restart")
	}
}

// A Grenton DIN from om.lua is a contact on vclu's real Lua; a Satel input or a DIN exposed
// as motion stays occupancy.
func TestDinIsContactOnRealLua(t *testing.T) {
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80105, system:getEventBus())
		local _clu = CLU212345678
		registerObject("CLU212345678.DIN0002", RemoteSensor:new(_clu, "DIN0002", "x180001305_DIN2_BRAMA_ZAMKNIETA"))
		registerObject("CLU212345678.SAT0003", RemoteGateSatelInput:new(_clu, "SAT0003", "pir_hall"))
		pir = RemoteSensor:new(_clu, "DIN0003", "ruch")
		registerObject("CLU212345678.DIN0003", pir)
		expose(pir, "motion", { name = "Ruch" })
		exposeRegistry()
	`)
	s := New(Options{Dir: t.TempDir(), Lua: e})
	objs, err := s.fetchExposed()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]kind{}
	for _, o := range objs {
		got[o.Path] = kindOf(o)
	}
	for path, want := range map[string]kind{
		"CLU212345678.DIN0002": kindContact,
		"CLU212345678.DIN0003": kindOccupancy,
		"CLU212345678.SAT0003": kindOccupancy,
	} {
		if got[path] != want {
			t.Errorf("%s: %q, want %q", path, got[path], want)
		}
	}
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// Matter.bridge():name() runs in the middle of a load (user.lua), before later modules and
// exposeRegistry expose the rest: the bridge starts or restarts only when the load is
// complete, so nothing exposed later is pruned and every object keeps its endpoint. The same
// at a restart of vclu and at a reload that changes the name.
func TestNameMidLoadPrunesNothing(t *testing.T) {
	dir := pairedDir(t)
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	connect := func(s *Server) {
		e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, State: s.NotifyState, Enable: s.LuaEnable, Reset: s.LuaReset,
			Status: s.LuaStatus, Fabrics: s.LuaFabrics})
	}
	const first = `
		lampa = VirtualSwitch:new("lampa")
		expose(lampa, "light", { name = "Sufit", path = "CLU212345678.DOU0001" })
		Matter.bridge():name("%s")`
	const later = `
		auto = VirtualSwitch:new("auto")
		expose(auto, "light", { name = "Auto", path = "CLU212345678.DOU0002" })`
	var buf syncBuf
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	// run 1: both objects on the bridge
	s := New(Options{Dir: dir, Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
	connect(s)
	luaRun(t, e, fmt.Sprintf(first, "Dom"))
	if s.Status().Running {
		t.Fatal("started in the middle of the load")
	}
	luaRun(t, e, later)
	loaded(t, s)
	if st := s.Status(); st.Devices != 2 || st.Name != "Dom" {
		t.Fatalf("run 1: %+v", st)
	}
	eps := []uint16{s.endpointOf("CLU212345678.DOU0001"), s.endpointOf("CLU212345678.DOU0002")}
	s.Stop()

	check := func(when, name string, s *Server) {
		t.Helper()
		if st := s.Status(); !st.Running || st.Devices != 2 || st.Name != name {
			t.Errorf("%s: %+v", when, st)
		}
		for i, p := range []string{"CLU212345678.DOU0001", "CLU212345678.DOU0002"} {
			if got := s.endpointOf(p); got != eps[i] {
				t.Errorf("%s: %s on endpoint %d, was %d", when, p, got, eps[i])
			}
		}
		if strings.Contains(buf.String(), "no longer exposed") {
			t.Errorf("%s: an object exposed later in the load was pruned", when)
		}
	}

	// a restart of vclu: user.lua with name() is one job, the later object another
	if err := e.Reinitialize("VCLU"); err != nil {
		t.Fatal(err)
	}
	s = New(Options{Dir: dir, Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
	t.Cleanup(s.Stop)
	connect(s)
	luaRun(t, e, fmt.Sprintf(first, "Dom"))
	luaRun(t, e, later)
	loaded(t, s)
	check("restart", "Dom", s)

	// a reload with another name: the restart waits for the end of the load too
	if err := e.Reinitialize("VCLU"); err != nil {
		t.Fatal(err)
	}
	luaRun(t, e, fmt.Sprintf(first, "Biuro"))
	if st := s.Status(); st.Name != "Dom" || st.Devices != 2 {
		t.Fatalf("renamed in the middle of the reload: %+v", st)
	}
	luaRun(t, e, later)
	loaded(t, s)
	check("reload with a new name", "Biuro", s)
}

// mt.level reads the dimmer's cached value: a level asked while it is off never waits for a
// get from its CLU on the Lua loop. The level kept for the next mt.on is forgotten once the
// light is switched on some other way.
func TestLevelWhileOffOnRealLua(t *testing.T) {
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		GETS = 0
		__go_send_command = function() GETS = GETS + 1 return nil, "timeout" end
		__go_send_command_noreply = function() return true end
		CLU212345678 = CLU_REMOTE:new(212345678, "192.168.0.5", EventBus:getShared())
		-- an OM dimmer whose value is not known yet: a plain get would ask the CLU
		D = setmetatable({ _clu = CLU212345678 }, { __index = {
			getBrightness = function(self) return nil end,
			setBrightness = function(self, p) self.b = p end,
			get = function(self, i) GETS = GETS + 1 return 0 end,
		} })
		expose(D, "dimmer", { name = "Kinkiet", path = "CLU212345678.DIM0001" })
		K = VirtualDimmer:new("kinkiet")
		expose(K, "dimmer", { name = "Lampka", path = "CLU212345678.DIM0002" })
	`)
	s := New(Options{Dir: t.TempDir(), Lua: e})
	e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, State: s.NotifyState})
	if err := s.command("CLU212345678.DIM0001", "mt.level(h, 40)"); err != nil {
		t.Fatal(err)
	}
	if got := luaRun(t, e, `return GETS .. " " .. tostring(ExposedObjects:get("CLU212345678.DIM0001")._mtLevel)`); got != "0 40" {
		t.Fatalf("gets from the CLU and the level kept: %q, want 0 40", got)
	}

	// off, a level asked; then on at the wall: the asked level is not used by a later mt.on
	if err := s.command("CLU212345678.DIM0002", "mt.level(h, 30)"); err != nil {
		t.Fatal(err)
	}
	luaRun(t, e, `K:setValue(0.8) K:setValue(0)`)
	if got := luaRun(t, e, `return tostring(ExposedObjects:get("CLU212345678.DIM0002")._mtLevel)`); got != "nil" {
		t.Fatalf("the level kept after an on at the wall: %s", got)
	}
	if err := s.command("CLU212345678.DIM0002", "mt.on(h)"); err != nil {
		t.Fatal(err)
	}
	if got := luaRun(t, e, `return tostring(K:getBrightness())`); got == "30" {
		t.Fatal("mt.on used a level asked before the light went on at the wall")
	}
}
