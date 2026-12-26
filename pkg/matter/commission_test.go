package matter

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu-loom/client"
	"github.com/Domktorymysli/vclu-loom/clusters/descriptor"
	tm "github.com/Domktorymysli/vclu-loom/clusters/temperaturemeasurement"
	"github.com/Domktorymysli/vclu-loom/controller"
	"github.com/Domktorymysli/vclu-loom/dm"
	"github.com/Domktorymysli/vclu-loom/storage"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
)

// A controller (the library's, as Home Assistant or Apple Home would) on loopback.
func newController(t *testing.T, store storage.Store) *controller.Controller {
	t.Helper()
	c, err := controller.New(controller.Config{Store: store, NoDiscovery: true,
		Listen:      netip.MustParseAddrPort("[::1]:0"),
		Attestation: controller.AttestationConfig{AllowTestDevices: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func commission(t *testing.T, s *Server, c *controller.Controller) *client.Node {
	t.Helper()
	p, err := s.Pairing()
	if err != nil {
		t.Fatal(err)
	}
	if !p.WindowOpen {
		t.Fatal("a bridge without a fabric has its window open")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	info, err := c.Commission(ctx, controller.CommissionRequest{Code: p.Manual, Address: s.addr(t), Label: "test"})
	if err != nil {
		t.Fatalf("commission: %v", err)
	}
	n, err := c.Node(info.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// ctx10 bounds a whole test, not one step: under -race on a loaded runner a long test took 20 s.
func ctx10(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// eventually waits for cond, polling (the library reports from its own loop).
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The strongest test: a controller commissions the vclu bridge, switches an exposed light
// on (vclu runs it before Matter hears SUCCESS), sees a failed command reverted, sees a
// change made in vclu, sees the Matter access profile (hidden, read-only, changed live), and
// keeps working after vclu restarts with the same endpoint.
func TestCommissionAndToggleExposedLight(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	const lamp = "CLU212345678.DOU0001"
	lua := &fakeLua{objs: []ExposedObject{
		{Path: lamp, Type: "light", Name: "Sufit", Area: "Salon", Value: 0.0},
		{Path: "CLU212345678.DIM0001", Type: "light", Name: "Kinkiet", Dimmable: true, Value: 0.5},
		{Path: "CLU212345678.ANA0001", Type: "temperature", Name: "Temperatura", Value: 21.4},
		{Path: "satel.output.1", Type: "switch", Name: "Syrena", Satel: true, Value: 0.0},
		{Path: "CLU212345678.DOU0003", Type: "switch", Name: "Brama", Value: 0.0},
		{Path: "CLU212345678.DOU0004", Type: "light", Name: "Garaż", Value: 0.0},
	}}
	dir := enabledDir(t)
	acc := accesscontrol.NewManager(t.TempDir())
	if err := acc.Load(); err != nil {
		t.Fatal(err)
	}
	acc.SetAccess(accesscontrol.IntegrationMatter, "CLU212345678.DOU0003", accesscontrol.AccessReadonly)
	acc.SetAccess(accesscontrol.IntegrationMatter, "CLU212345678.DOU0004", accesscontrol.AccessHidden)
	s := startServer(t, Options{Dir: dir, Lua: lua, Access: acc})
	ctrlStore := storage.NewMemory()
	c := newController(t, ctrlStore)
	n := commission(t, s, c)
	ep := s.endpointOf(lamp)
	if ep == 0 {
		t.Fatal("the light is not on the bridge")
	}
	ctx := ctx10(t)

	if err := n.On(ctx, ep); err != nil {
		t.Fatalf("On: %v", err)
	}
	if got := lua.took(); !slices.Contains(got, lamp+" mt.set(h, 1)") {
		t.Fatalf("vclu ran %q", got)
	}
	if on, err := n.OnOff(ctx, ep); err != nil || !on {
		t.Fatalf("OnOff after On: %v %v", on, err)
	}

	// vclu fails the command: the controller hears a failure and the light shows off again
	lua.setFail(errors.New("CLU busy"))
	if err := n.Off(ctx, ep); err == nil {
		t.Fatal("a failed command answered success")
	}
	if on, err := n.OnOff(ctx, ep); err != nil || !on {
		t.Fatalf("failed Off not reverted: %v %v", on, err)
	}
	lua.setFail(nil)

	// a change at the wall reaches Matter
	s.NotifyStateChange(lamp, 0, "light")
	eventually(t, "off reported", func() bool { on, err := n.OnOff(ctx, ep); return err == nil && !on })

	// a dimmer: level commands go as percent
	dim := s.endpointOf("CLU212345678.DIM0001")
	if lvl, err := n.CurrentLevel(ctx, dim); err != nil || lvl != dm.NonNull[uint8](127) {
		t.Fatalf("dimmer level %v %v", lvl, err)
	}
	if err := n.MoveToLevel(ctx, dim, 254, dm.NonNull[uint16](0), false); err != nil {
		t.Fatalf("MoveToLevel: %v", err)
	}
	if got := lua.took(); !slices.Contains(got, "CLU212345678.DIM0001 mt.level(h, 100)") {
		t.Fatalf("vclu ran %q", got)
	}

	// a reading, and one from vclu later
	temp := s.endpointOf("CLU212345678.ANA0001")
	readTemp := func() int16 {
		v, err := client.ReadAttribute(ctx, n, temp, tm.ID, uint32(tm.AttributeMeasuredValue), client.Nullable(client.DecodeInt16))
		c, ok := v.Get()
		if err != nil || !ok {
			t.Fatalf("temperature %v %v", v, err)
		}
		return c
	}
	if v := readTemp(); v != 2140 {
		t.Fatalf("temperature %d", v)
	}
	s.NotifyStateChange("CLU212345678.ANA0001", 22.5, "temperature")
	eventually(t, "22.5 °C reported", func() bool { return readTemp() == 2250 })

	// Satel stays read-only: refused without reaching vclu
	siren := s.endpointOf("satel.output.1")
	before := len(lua.took())
	if err := n.On(ctx, siren); err == nil {
		t.Fatal("a read-only object was switched")
	}
	if len(lua.took()) != before {
		t.Fatal("a command to a read-only object reached vclu")
	}

	// read-only in the Matter access profile: refused without reaching vclu
	gate := s.endpointOf("CLU212345678.DOU0003")
	before = len(lua.took())
	if gate == 0 {
		t.Fatal("a read-only object is not on the bridge")
	}
	if err := n.On(ctx, gate); err == nil {
		t.Fatal("an object read-only for Matter was switched")
	}
	if len(lua.took()) != before {
		t.Fatal("a command to an object read-only for Matter reached vclu")
	}

	// hidden in the profile: not in the Aggregator's PartsList; opened and hidden again on
	// the access page (applyAccessChange runs Sync), it comes and goes on the same endpoint
	parts := func() []uint16 {
		s.use.RLock()
		agg := s.run.br.AggregatorEndpoint()
		s.use.RUnlock()
		p, err := client.ReadAttribute(ctx, n, agg, descriptor.ID, uint32(descriptor.AttributePartsList), client.List(client.DecodeUint16))
		if err != nil {
			t.Fatalf("PartsList: %v", err)
		}
		return p
	}
	if p := parts(); !slices.Contains(p, ep) || !slices.Contains(p, gate) || len(p) != s.Status().Devices {
		t.Fatalf("PartsList %v: the light %d, the gate %d, %d devices", p, ep, gate, s.Status().Devices)
	}
	acc.SetAccess(accesscontrol.IntegrationMatter, "CLU212345678.DOU0004", accesscontrol.AccessFull)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	garage := s.endpointOf("CLU212345678.DOU0004")
	if garage == 0 || !slices.Contains(parts(), garage) {
		t.Fatalf("opened but not in PartsList %v (%d)", parts(), garage)
	}
	if err := n.On(ctx, garage); err != nil {
		t.Fatalf("On an opened light: %v", err)
	}
	acc.SetAccess(accesscontrol.IntegrationMatter, "CLU212345678.DOU0004", accesscontrol.AccessHidden)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(parts(), garage) || s.endpointOf("CLU212345678.DOU0004") != 0 {
		t.Fatalf("hidden but still in PartsList %v", parts())
	}
	acc.SetAccess(accesscontrol.IntegrationMatter, "CLU212345678.DOU0004", accesscontrol.AccessFull)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := s.endpointOf("CLU212345678.DOU0004"); got != garage {
		t.Fatalf("back on endpoint %d, was %d", got, garage)
	}

	// monitoring: the controller's CASE session, the commands and the three refused or failed
	if st := s.Status(); st.Sessions < 1 || st.Commands < 6 || st.Failures != 3 || st.LastCommand == 0 {
		t.Fatalf("status counts %+v", st)
	}

	f, err := s.Fabrics()
	if err != nil || len(f) != 1 || f[0].Added.IsZero() {
		t.Fatalf("fabrics %+v %v", f, err)
	}

	// restart: the same endpoint, the controller reaches it again
	s.Stop()
	s2 := New(Options{Dir: dir, Lua: lua, Access: acc, Listen: s.addrAfter(t), NoMDNS: true})
	if err := s2.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Stop)
	if got := s2.endpointOf(lamp); got != ep {
		t.Fatalf("endpoint %d after restart, was %d", got, ep)
	}
	if st := s2.Status(); st.Fabrics != 1 || st.WindowOpen {
		t.Fatalf("after restart: %+v", st)
	}
	// Stop sent CloseSession: the first command makes a new session at once, no timeout
	t0 := time.Now()
	if err := n.On(ctx, ep); err != nil || time.Since(t0) > 5*time.Second {
		t.Fatalf("On after restart: %v after %v", err, time.Since(t0))
	}

	// removing the ecosystem on the panel
	if err := s2.RemoveFabric(f[0].Index); err != nil {
		t.Fatal(err)
	}
	if st := s2.Status(); st.Fabrics != 0 || st.WindowOpen {
		t.Fatalf("after removing the last ecosystem: %+v", st)
	}
	// the window stays closed; the panel's button opens it and a new ecosystem pairs
	if err := s2.OpenWindow(); err != nil {
		t.Fatal(err)
	}
	if n2 := commission(t, s2, newController(t, storage.NewMemory())); n2 == nil {
		t.Fatal("no node")
	}
	if st := s2.Status(); st.Fabrics != 1 {
		t.Fatalf("paired again: %+v", st)
	}
}

// addrAfter is the address s listened on, for a restart on the same port.
func (s *Server) addrAfter(t *testing.T) netip.AddrPort {
	t.Helper()
	if !s.lastAddr.IsValid() {
		t.Fatal("no address")
	}
	return s.lastAddr
}

// Pairing secrets never reach what the panel, MCP and Lua get: the status carries no code,
// and nothing they get carries keys or the verifier.
func TestStatusHasNoSecrets(t *testing.T) {
	lua := &fakeLua{objs: []ExposedObject{{Path: "CLU212345678.DOU0001", Type: "switch", Name: "Gniazdko", Value: 1.0}}}
	s := newTestServer(t, enabledDir(t), lua)
	p, err := s.Pairing()
	if err != nil {
		t.Fatal(err)
	}
	s.use.RLock()
	pass := s.run.code.Passcode
	s.use.RUnlock()
	digits := strings.TrimLeft(strings.ReplaceAll(strings.ReplaceAll(p.Manual, "-", ""), " ", ""), "0")
	for name, out := range map[string]string{"status": s.LuaStatus(), "fabrics": mustLua(s.LuaFabrics())} {
		if strings.Contains(out, p.QR) || strings.Contains(out, p.Manual) || strings.Contains(out, digits) ||
			strings.Contains(out, itoa(pass)) || strings.Contains(strings.ToLower(out), "verifier") {
			t.Errorf("%s carries a secret: %s", name, out)
		}
	}
}

func itoa(n uint32) string { return strconv.FormatUint(uint64(n), 10) }

func mustLua(s string, err error) string {
	if err != nil {
		panic(err)
	}
	return s
}
