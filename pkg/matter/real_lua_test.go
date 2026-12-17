package matter

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/Domktorymysli/vclu-loom/dm"
	"github.com/Domktorymysli/vclu-loom/storage"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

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
	e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, Status: s.LuaStatus, Pairing: s.LuaPairing, Fabrics: s.LuaFabrics})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)

	var st Status
	if err := json.Unmarshal([]byte(luaRun(t, e, `return JSON:encode(Matter.bridge():status())`)), &st); err != nil ||
		!st.Running || st.Devices != 3 {
		t.Fatalf("Matter.bridge():status() = %+v %v", st, err)
	}
	if got := luaRun(t, e, `local p = Matter.bridge():pairing(); return p.qr:sub(1, 3) .. tostring(p.windowOpen)`); got != "MT:true" {
		t.Fatalf("Matter.bridge():pairing() = %q", got)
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
	dir := t.TempDir()
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	connect := func(s *Server) {
		e.SetMatter(lua.MatterBridge{Notify: s.NotifyStateChange, Enable: s.LuaEnable, Reset: s.LuaReset,
			Status: s.LuaStatus, Pairing: s.LuaPairing, Fabrics: s.LuaFabrics})
	}
	s := New(Options{Dir: dir, Lua: e, Listen: netip.MustParseAddrPort("[::1]:0"), NoMDNS: true})
	t.Cleanup(s.Stop)
	connect(s)
	luaRun(t, e, module)
	s.enabling.Wait()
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
	s.enabling.Wait()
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
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	luaRun(t, e, module)
	s.enabling.Wait()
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
