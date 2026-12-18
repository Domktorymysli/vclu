package matter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Domktorymysli/vclu-loom/storage"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
)

var paired struct {
	once sync.Once
	dir  string // data/matter of a bridge one controller paired with
	err  error
}

// pairedDir is a vclu directory whose bridge was paired once and is untouched on the panel
// (no Matter section): code may turn it on. The pairing is made once per test binary.
func pairedDir(t *testing.T) string {
	t.Helper()
	paired.once.Do(func() {
		dir, err := os.MkdirTemp("", "vclu-matter-paired-")
		if err != nil {
			paired.err = err
			return
		}
		if err := config.UpdateMasterConfig(dir, func(mc *config.VCLUConfig) error {
			mc.Matter = &config.VCLUMatterConfig{Enabled: true}
			return nil
		}); err != nil {
			paired.err = err
			return
		}
		s := New(Options{Dir: dir, Lua: &fakeLua{}, Listen: mustAddr("[::1]:0"), NoMDNS: true})
		if err := s.Start(); err != nil {
			paired.err = err
			return
		}
		commission(t, s, newController(t, storage.NewMemory()))
		s.Stop()
		paired.dir = filepath.Join(dir, "matter")
	})
	if paired.err != nil {
		t.Fatal(paired.err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, "matter"), os.DirFS(paired.dir)); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A bridge never paired is not turned on by code (Matter.bridge():name()): its first start
// opens pairing, which is the panel's. Once paired, code turns it on as before.
func TestCodeDoesNotStartUnpaired(t *testing.T) {
	dir := t.TempDir()
	fl := &fakeLua{objs: []ExposedObject{{Path: "CLU212345678.DOU0001", Type: "switch"}}}
	s := New(Options{Dir: dir, Lua: fl, Listen: mustAddr("[::1]:0"), NoMDNS: true})
	t.Cleanup(s.Stop)
	s.LuaEnable("Dom")
	if err := s.Loaded(); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Running || st.Enabled || !st.KeptOff {
		t.Fatalf("code on a bridge never paired: %+v", st)
	}
	if err := s.Enable("Dom"); err != nil || s.Status().Running {
		t.Fatalf("Enable on a bridge never paired: %v %+v", err, s.Status())
	}
	if mc, _ := config.ReadMasterConfig(dir); mc != nil && mc.Matter != nil && mc.Matter.Enabled {
		t.Fatalf("code saved the bridge on: %+v", mc.Matter)
	}
	if p, err := s.Paired(); p || err != nil {
		t.Fatalf("Paired %v %v", p, err)
	}
	// the panel switches it on: the window opens with a code
	if err := s.Configure(true, "Dom", 0); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); !st.Running || !st.WindowOpen || st.KeptOff {
		t.Fatalf("on on the panel: %+v", st)
	}

	// paired before and off: code turns it on, Paired says so without a running node
	dir = pairedDir(t)
	s2 := New(Options{Dir: dir, Lua: fl, Listen: mustAddr("[::1]:0"), NoMDNS: true})
	t.Cleanup(s2.Stop)
	if p, err := s2.Paired(); !p || err != nil {
		t.Fatalf("Paired while off: %v %v", p, err)
	}
	s2.LuaEnable("Dom")
	if err := s2.Loaded(); err != nil {
		t.Fatal(err)
	}
	if st := s2.Status(); !st.Running || st.Fabrics != 1 || st.WindowOpen || st.KeptOff {
		t.Fatalf("code on a paired bridge: %+v", st)
	}
}

// Every pairing window has a new code: the window at the first start, one opened on the panel
// while the run's code is unused (no restart), and one after a window that offered it (a
// restart with another code). A closed window shows no code, and paired ecosystems stay.
func TestNewCodeEveryWindow(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	dir := enabledDir(t)
	fl := &fakeLua{objs: []ExposedObject{{Path: "CLU212345678.DOU0001", Type: "light", Value: 0.0}}}
	s := startServer(t, Options{Dir: dir, Lua: fl})
	p1, err := s.Pairing()
	if err != nil || p1.Manual == "" || !p1.WindowOpen {
		t.Fatalf("first window: %+v %v", p1, err)
	}
	s.Stop() // a restart before pairing: another code; on a fixed port from now on, as in a house
	s = New(Options{Dir: dir, Lua: fl, Listen: s.addrAfter(t), NoMDNS: true})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	p2, _ := s.Pairing()
	if p2.Manual == "" || p2.Manual == p1.Manual {
		t.Fatalf("the same code after a restart: %q %q", p1.Manual, p2.Manual)
	}

	n := commission(t, s, newController(t, storage.NewMemory()))
	ep := s.endpointOf("CLU212345678.DOU0001")
	if p, _ := s.Pairing(); p.WindowOpen || p.Manual != "" || p.QR != "" {
		t.Fatalf("a closed window shows a code: %+v", p)
	}
	// this run's code was offered: the next window restarts the node with a new one
	if err := s.OpenWindow(); err != nil {
		t.Fatal(err)
	}
	p3, _ := s.Pairing()
	if !p3.WindowOpen || p3.Manual == "" || p3.Manual == p2.Manual {
		t.Fatalf("second window: %+v (was %q)", p3, p2.Manual)
	}
	if err := s.OpenWindow(); err != nil { // already open: the same window, the same code
		t.Fatal(err)
	}
	if p, _ := s.Pairing(); p.Manual != p3.Manual {
		t.Fatalf("an open window changed its code: %q %q", p.Manual, p3.Manual)
	}
	if err := n.On(ctx10(t), ep); err != nil {
		t.Fatalf("the first ecosystem after the restart: %v", err)
	}
	commission(t, s, newController(t, storage.NewMemory()))
	if st := s.Status(); st.Fabrics != 2 {
		t.Fatalf("fabrics %+v", st)
	}

	// a restart while paired opens no window: the panel's first one needs no restart
	s.Stop()
	s = startServer(t, Options{Dir: dir, Lua: fl})
	s.use.RLock()
	before := s.run
	s.use.RUnlock()
	if err := s.OpenWindow(); err != nil {
		t.Fatal(err)
	}
	s.use.RLock()
	same := s.run == before
	s.use.RUnlock()
	p4, _ := s.Pairing()
	if !same || !p4.WindowOpen || p4.Manual == "" || p4.Manual == p3.Manual {
		t.Fatalf("window on a fresh run: restarted %v, %+v", !same, p4)
	}
}

// The code is drawn in memory for each run: an earlier version's stored passcode is dropped
// from disk, the bridge's identity kept.
func TestStoredPasscodeDropped(t *testing.T) {
	st := storage.NewMemory()
	if err := st.Set(keySetup, []byte(`{"passcode":20202021,"discriminator":3840,"uniqueId":"abc","hostName":"0a0b0c"}`)); err != nil {
		t.Fatal(err)
	}
	s, err := loadSetup(st)
	if err != nil || s.UniqueID != "abc" || s.HostName != "0a0b0c" {
		t.Fatalf("setup %+v %v", s, err)
	}
	b, _ := st.Get(keySetup)
	if strings.Contains(string(b), "passcode") || strings.Contains(string(b), "20202021") || strings.Contains(string(b), "discriminator") {
		t.Fatalf("stored %s", b)
	}
	s2, err := loadSetup(storage.NewMemory())
	if err != nil || s2.UniqueID == "" || s2.HostName == "" {
		t.Fatalf("new setup %+v %v", s2, err)
	}
	if _, err := loadSetup(storeWith(t, `{}`)); err == nil {
		t.Fatal("a setup without an identity accepted")
	}
}

func storeWith(t *testing.T, v string) storage.Store {
	t.Helper()
	st := storage.NewMemory()
	if err := st.Set(keySetup, []byte(v)); err != nil {
		t.Fatal(err)
	}
	return st
}

// A device guarded by a PIN or a confirmation (:pin(), :confirm(), remote{pin, confirm}) is
// read-only in Matter: no controller can give either. The guard is checked again in Lua.
func TestGuardedIsReadOnly(t *testing.T) {
	gate := ExposedObject{Path: "CLU212345678.DOU0001", Type: "switch", Value: 0.0, Guarded: true}
	lamp := ExposedObject{Path: "CLU212345678.DOU0002", Type: "light", Value: 0.0}
	s := startServer(t, Options{Dir: enabledDir(t), Lua: &fakeLua{objs: []ExposedObject{gate, lamp}}})
	if d := s.device(gate.Path); d == nil || !d.obj.readonly() || d.obj.readonlyBy() != "guard" {
		t.Fatal("a guarded object is not on the bridge as read-only")
	}
	if d := s.device(lamp.Path); d == nil || d.obj.readonly() {
		t.Fatal("an unguarded object is read-only")
	}
	list, err := s.Devices()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if d.Path == gate.Path && (!d.Readonly || d.ReadonlyBy != "guard") {
			t.Errorf("guarded in the list: %+v", d)
		}
	}
}

// On vclu's real Lua: a gate with a PIN and one with a confirmation reach Matter read-only,
// and command.lua refuses them too (a device built before the guard was set reaches it).
func TestGuardedOnRealLua(t *testing.T) {
	e := lua.NewLuaEngine()
	t.Cleanup(e.Close)
	luaRun(t, e, `
		brama = VirtualSwitch:new("brama")
		expose(brama, "switch", { name = "Brama", path = "CLU212345678.DOU0001", pulse = 500 }):pin("4321")
		furtka = VirtualSwitch:new("furtka")
		expose(furtka, "switch", { name = "Furtka", path = "CLU212345678.DOU0002" }):confirm()
		garaz = VirtualSwitch:new("garaz")
		expose(garaz, "switch", { name = "Garaż", path = "CLU212345678.DOU0003" }):remote({ confirm = true })
		lampa = VirtualSwitch:new("lampa")
		expose(lampa, "light", { name = "Lampa", path = "CLU212345678.DOU0004" })
	`)
	s := startServer(t, Options{Dir: enabledDir(t), Lua: e})
	var objs []ExposedObject
	js := luaRun(t, e, `return ExposedObjects:toJSON({})`)
	if err := json.Unmarshal([]byte(js), &objs); err != nil || strings.Contains(js, "4321") {
		t.Fatalf("toJSON: %v, the PIN in it: %v", err, strings.Contains(js, "4321"))
	}
	values := `return tostring(brama:getValue()) .. tostring(furtka:getValue()) .. tostring(garaz:getValue())`
	before := luaRun(t, e, values)
	for _, p := range []string{"CLU212345678.DOU0001", "CLU212345678.DOU0002", "CLU212345678.DOU0003"} {
		if d := s.device(p); d == nil || d.obj.readonlyBy() != "guard" {
			t.Errorf("%s not read-only for its guard", p)
		}
		// command skips the device's own check: command.lua refuses it
		if err := s.command(p, "mt.on(h)"); err == nil || !strings.Contains(err.Error(), "PIN or a confirmation") {
			t.Errorf("%s switched from Matter: %v", p, err)
		}
	}
	if after := luaRun(t, e, values); after != before {
		t.Errorf("guarded switched: %s, was %s", after, before)
	}
	if err := s.command("CLU212345678.DOU0004", "mt.on(h)"); err != nil {
		t.Errorf("an unguarded light: %v", err)
	}
	if d := s.device("CLU212345678.DOU0004"); d == nil || d.obj.readonly() {
		t.Error("an unguarded light is read-only")
	}
}
