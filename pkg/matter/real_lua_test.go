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

	"github.com/Domktorymysli/vclu-loom/behaviors/colorcontrol"
	"github.com/Domktorymysli/vclu-loom/behaviors/measurement"
	"github.com/Domktorymysli/vclu-loom/client"
	cc "github.com/Domktorymysli/vclu-loom/clusters/colorcontrol"
	fc "github.com/Domktorymysli/vclu-loom/clusters/fancontrol"
	il "github.com/Domktorymysli/vclu-loom/clusters/illuminancemeasurement"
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
	// not 254: the on above may show 100 % for a moment (mt.on, then mt.level), and a level
	// Matter shows already is no command
	if err := n.MoveToLevel(ctx, dim, 203, dm.NonNull[uint16](0), false); err != nil {
		t.Fatal(err)
	}
	if v := luaRun(t, e, `return tostring(kinkiet:getBrightness())`); v != "80" {
		t.Fatalf("brightness %s, want 80", v)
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

// Off and Heat from Matter stop and start a Grenton thermostat on the CLU; a read-only one
// goes back to Heat and sends nothing.
func TestGrentonThermostatModeOnRealLua(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		SENT = {}
		RemoteThermostat.SEND_SPACING_MS = 0
		local clu = { executeNoReply = function(self, n, s) SENT[#SENT + 1] = s end }
		local function th(id, opts)
			local o = RemoteThermostat:new(clu, id, id)
			o:fromFeature(6, 1); o:fromFeature(8, 0); o:fromFeature(3, 21); o:fromFeature(12, 21)
			o._lastState = 20.5
			opts.name, opts.path = id, "CLU212345678." .. id
			expose(o, "climate", opts)
		end
		th("THE0001", {})
		th("THE0002", { readonly = true })
	`)
	s := New(Options{Dir: enabledDir(t), Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
	e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, State: s.NotifyState, Status: s.LuaStatus,
		Fabrics: s.LuaFabrics})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	n := commission(t, s, newController(t, storage.NewMemory()))
	ctx := ctx10(t)
	set := func(id string, mode uint64) error {
		return client.WriteAttribute(ctx, n, s.endpointOf("CLU212345678."+id), tc.ID,
			uint32(tc.AttributeSystemMode), client.UintValue(mode), 0)
	}
	sent := func() string { return luaRun(t, e, `return table.concat(SENT, ";")`) }

	if err := set("THE0001", uint64(tc.SystemModeOff)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Stop on the CLU", func() bool { return sent() == "THE0001:execute(1)" })
	if err := set("THE0001", uint64(tc.SystemModeHeat)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Start on the CLU", func() bool { return sent() == "THE0001:execute(1);THE0001:execute(0)" })
	// as with its set point: the write is answered, the mode comes back
	_ = set("THE0002", uint64(tc.SystemModeOff))
	eventually(t, "Heat back on the read-only one", func() bool {
		return readU8(t, ctx, n, s.endpointOf("CLU212345678.THE0002"), tc.ID, uint32(tc.AttributeSystemMode)) ==
			dm.NonNull(uint8(tc.SystemModeHeat))
	})
	if got := sent(); got != "THE0001:execute(1);THE0001:execute(0)" {
		t.Errorf("a refused Off reached the CLU: %s", got)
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

// A Grenton RGB light, a cooling virtual thermostat and a light sensor on vclu's real Lua:
// a colour from the CLU (OnColorChange) reaches Matter, a colour from Matter goes to the CLU
// scaled by the brightness, one asked while off waits for the next on and is forgotten when
// the light goes on at the wall; Cool and Off start and stop the air conditioner; no start
// sends the CLU anything.
func TestColorCoolingLightSensorOnRealLua(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		SENT = {}
		local clu = { executeNoReply = function(self, n, s) SENT[#SENT + 1] = s end }
		LED = RemoteRGBLight:new(clu, "LED0001", "tasma")
		LED:updateState(0.5)
		LED:_setColor(0, 255, 0)
		expose(LED, "light", { name = "Taśma", path = "CLU212345678.LED0001" })
		LEDRO = RemoteRGBLight:new(clu, "LED0002", "taras")
		LEDRO:updateState(1)
		expose(LEDRO, "light", { name = "Taras", path = "CLU212345678.LED0002", readonly = true })
		TEMP = VirtualNumber:new("t_biuro")
		AC = VirtualThermostat:new("klima", { source = TEMP, output = VirtualSwitch:new("sprezarka"), setpoint = 24,
			direction = "cool" })
		expose(AC, "climate", { name = "Klima", path = "CLU212345678.THE0003", min = 16, max = 30 })
		LUX = VirtualNumber:new("jasnosc")
		LUX:setValue(300)
		expose(LUX, "illuminance", { name = "Jasność", path = "CLU212345678.ANA0010" })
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
	n := commission(t, s, newController(t, storage.NewMemory()))
	ctx := ctx10(t)
	const pLED, pRO, pAC, pLux = "CLU212345678.LED0001", "CLU212345678.LED0002", "CLU212345678.THE0003", "CLU212345678.ANA0010"
	led, ro, ac, lux := s.endpointOf(pLED), s.endpointOf(pRO), s.endpointOf(pAC), s.endpointOf(pLux)
	if d := s.device(pLED); d == nil || d.kind != kindColor || ac == 0 || lux == 0 || ro == 0 {
		t.Fatalf("not on the bridge: %+v %d %d %d", d, ac, lux, ro)
	}
	hue := func() uint8 {
		v := readU8(t, ctx, n, led, cc.ID, uint32(cc.AttributeCurrentHue))
		x, _ := v.Get()
		return x
	}
	color := func() string { return luaRun(t, e, `return table.concat({ LED:getColor() }, ",")`) }
	hs := func(hue, sat uint8) error {
		_, err := n.Invoke(ctx, client.Command{Endpoint: led, Cluster: cc.ID, Command: uint32(cc.CommandMoveToHueAndSaturation),
			Fields: &cc.MoveToHueAndSaturationRequest{Hue: hue, Saturation: sat, OptionsMask: cc.OptionsExecuteIfOff,
				OptionsOverride: cc.OptionsExecuteIfOff}})
		return err
	}
	rgb := func(hue, sat uint8) string {
		r, g, b := colorcontrol.HSToRGB(hue, sat)
		return fmt.Sprintf("%d,%d,%d", r, g, b)
	}
	if h := hue(); h != 85 {
		t.Fatalf("hue %d at start, want 85 (green)", h)
	}
	// from the CLU: red at half brightness (#800000) is red
	luaRun(t, e, `LED:fromFeature(6, "#800000")`)
	eventually(t, "red from the CLU", func() bool { return hue() == 0 })

	// a colour from Matter: the CLU gets it at the light's brightness
	luaRun(t, e, `SENT = {}`)
	if err := hs(170, 254); err != nil {
		t.Fatal(err)
	}
	if got, want := color(), rgb(170, 254); got != want {
		t.Fatalf("colour %s, want %s", got, want)
	}
	if got := luaRun(t, e, `return table.concat(SENT, " ")`); !strings.HasPrefix(got, `LED0001:execute(6, "#`) {
		t.Fatalf("the CLU got %q", got)
	}
	// off, a colour asked: nothing to the CLU until On, then the colour at the old brightness
	if err := n.Off(ctx, led); err != nil {
		t.Fatal(err)
	}
	luaRun(t, e, `SENT = {}`)
	if err := hs(42, 254); err != nil {
		t.Fatal(err)
	}
	if got := luaRun(t, e, `return #SENT .. " " .. tostring(LED:getValue())`); got != "0 0" {
		t.Fatalf("a colour while off reached the CLU or lit the light: %s", got)
	}
	// the Off's state may still be on its way: the asked hue follows it
	eventually(t, "the asked hue 42 while off", func() bool { return hue() == 42 })
	if err := n.On(ctx, led); err != nil {
		t.Fatal(err)
	}
	eventually(t, "on in the asked colour", func() bool {
		return color() == rgb(42, 254) && luaRun(t, e, `return tostring(LED:getValue() > 0)`) == "true"
	})
	// a colour asked while off, then on at the wall: forgotten
	luaRun(t, e, `LED:updateState(0)`)
	eventually(t, "off from the CLU", func() bool { on, err := n.OnOff(ctx, led); return err == nil && !on })
	if err := s.command(pLED, "mt.color(h, 0, 0, 255)"); err != nil {
		t.Fatal(err)
	}
	luaRun(t, e, `LED:updateState(0.8)`)
	if got := luaRun(t, e, `return tostring(ExposedObjects:get("CLU212345678.LED0001")._mtColor)`); got != "nil" {
		t.Fatalf("the colour kept after an on at the wall: %s", got)
	}
	// read-only: refused before Lua, and by command.lua
	luaRun(t, e, `SENT = {}`)
	if _, err := n.Invoke(ctx, client.Command{Endpoint: ro, Cluster: cc.ID, Command: uint32(cc.CommandMoveToHueAndSaturation),
		Fields: &cc.MoveToHueAndSaturationRequest{Hue: 10, Saturation: 254}}); err == nil {
		t.Fatal("a read-only colour light took a colour")
	}
	if err := s.command(pRO, "mt.color(h, 255, 0, 0)"); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("command.lua let a read-only colour through: %v", err)
	}
	if got := luaRun(t, e, `return tostring(#SENT)`); got != "0" {
		t.Fatalf("a read-only colour light sent the CLU %s commands", got)
	}

	// air conditioner: cooling limits, the reading, a target from vclu and from Matter, Off and Cool
	if lo, hi := readI16(t, ctx, n, ac, tc.AttributeAbsMinCoolSetpointLimit), readI16(t, ctx, n, ac, tc.AttributeAbsMaxCoolSetpointLimit); lo != dm.NonNull[int16](1600) || hi != dm.NonNull[int16](3000) {
		t.Fatalf("cooling limits %v %v", lo, hi)
	}
	luaRun(t, e, `TEMP:setValue(27.5); AC:setSetpoint(23)`)
	eventually(t, "27.5 °C, target 23", func() bool {
		return readI16(t, ctx, n, ac, tc.AttributeLocalTemperature) == dm.NonNull[int16](2750) &&
			readI16(t, ctx, n, ac, tc.AttributeOccupiedCoolingSetpoint) == dm.NonNull[int16](2300)
	})
	if err := client.WriteAttribute(ctx, n, ac, tc.ID, uint32(tc.AttributeOccupiedCoolingSetpoint), client.IntValue(2150), 0); err != nil {
		t.Fatal(err)
	}
	eventually(t, "setpoint in vclu", func() bool { return luaRun(t, e, `return tostring(AC:getSetpoint())`) == "21.5" })
	if err := client.WriteAttribute(ctx, n, ac, tc.ID, uint32(tc.AttributeSystemMode), client.UintValue(uint64(tc.SystemModeOff)), 0); err != nil {
		t.Fatal(err)
	}
	eventually(t, "stopped in vclu", func() bool { return luaRun(t, e, `return tostring(AC:getState())`) == "0" })
	if err := client.WriteAttribute(ctx, n, ac, tc.ID, uint32(tc.AttributeSystemMode), client.UintValue(uint64(tc.SystemModeCool)), 0); err != nil {
		t.Fatal(err)
	}
	eventually(t, "started in vclu", func() bool { return luaRun(t, e, `return tostring(AC:getState() ~= 0)`) == "true" })
	luaRun(t, e, `AC:stop()`)
	eventually(t, "Off from vclu", func() bool {
		return readU8(t, ctx, n, ac, tc.ID, uint32(tc.AttributeSystemMode)) == dm.NonNull(uint8(tc.SystemModeOff))
	})

	// light sensor: lux on Matter's log scale
	measured := func() dm.Nullable[uint16] { return readU16(t, ctx, n, lux, il.ID, uint32(il.AttributeMeasuredValue)) }
	want, _ := measurement.LuxValue(300)
	if v := measured(); v != dm.NonNull(want) {
		t.Fatalf("300 lx is %v, want %d", v, want)
	}
	luaRun(t, e, `LUX:setValue(1500)`)
	want, _ = measurement.LuxValue(1500)
	eventually(t, "1500 lx", func() bool { return measured() == dm.NonNull(want) })

	// a restart sends the CLU nothing, the endpoints stay
	luaRun(t, e, `SENT = {}`)
	s.Stop()
	s = start()
	if got := luaRun(t, e, `return tostring(#SENT)`); got != "0" {
		t.Fatalf("a restart sent the CLU %s commands", got)
	}
	if s.endpointOf(pLED) != led || s.endpointOf(pAC) != ac || s.endpointOf(pLux) != lux || s.endpointOf(pRO) != ro {
		t.Fatal("an endpoint moved at the restart")
	}
}

// A command's whole state is queued on the Lua loop (__go_matter_state), in order with the
// changes made in vclu after it: queued by Go after the run, it could hide a later change
// (a TH:start() right after Off from Matter left Matter showing Off).
func TestCommandStateQueuedOnLuaLoop(t *testing.T) {
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		local clu = { executeNoReply = function() end }
		LED = RemoteRGBLight:new(clu, "LED0001", "tasma")
		LED:updateState(0)
		expose(LED, "light", { name = "Taśma", path = "CLU212345678.LED0001" })
	`)
	s := New(Options{Dir: t.TempDir(), Lua: e})
	var mu sync.Mutex
	var queued []string
	e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, State: func(_, st string) {
		mu.Lock()
		queued = append(queued, st)
		mu.Unlock()
	}})
	// a colour asked while off changes nothing in vclu: only the command reports it
	if err := s.command("CLU212345678.LED0001", "mt.color(h, 0, 0, 255)"); err != nil {
		t.Fatal(err)
	}
	luaRun(t, e, `LED:updateState(0.5)`)
	mu.Lock()
	defer mu.Unlock()
	if len(queued) < 2 || !strings.Contains(queued[0], `"b":255`) || !strings.Contains(queued[len(queued)-1], `"value":0.5`) {
		t.Fatalf("states queued from Lua: %q, want the asked colour, then the change at the wall", queued)
	}
}
