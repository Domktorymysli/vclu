package matter

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu-loom/bridge"
	"github.com/Domktorymysli/vclu-loom/devices"
	"github.com/Domktorymysli/vclu-loom/endpoint"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/config"
)

// Each exposed type HomeKit knows gets the Matter device type the library has, or none.
func TestKindOf(t *testing.T) {
	cases := map[string]kind{
		"switch": kindPlug, "light": kindOnOffLight, "dimmer": kindOnOffLight, "temperature": kindTemperature,
		"humidity": kindHumidity, "binary_sensor": kindContact, "sensor": kindOccupancy, "motion": kindOccupancy,
		"occupancy": kindOccupancy, "click": kindButton,
		"cover": kindCover, "fan": kindFan, "scene": kindScene, "illuminance": kindIlluminance,
		"climate": kindNone, "lock": kindNone, "number": kindNone, // a climate without getTarget/setSetpoint
		"voltage": kindNone, // an analog input (AnalogIN), no occupancy sensor (#463)
	}
	for typ, want := range cases {
		if got := kindOf(ExposedObject{Type: typ}); got != want {
			t.Errorf("%s: %q, want %q", typ, got, want)
		}
	}
	if kindOf(ExposedObject{Type: "light", Dimmable: true}) != kindDimmable {
		t.Error("a light with brightness is not dimmable")
	}
	if kindOf(ExposedObject{Type: "climate", Climate: &Climate{Active: "heat"}}) != kindThermostat {
		t.Error("a heating thermostat is not a thermostat")
	}
	if kindOf(ExposedObject{Type: "climate", Climate: &Climate{Active: "cool"}}) != kindThermostat {
		t.Error("a cooling thermostat is not a thermostat")
	}
	if kindOf(ExposedObject{Type: "light", Dimmable: true, HasColor: true}) != kindColor {
		t.Error("an RGB light is not a colour light")
	}
	heat := ExposedObject{Type: "climate", Climate: &Climate{Min: 10, Max: 28, Active: "heat"}}
	cool := ExposedObject{Type: "climate", Climate: &Climate{Min: 10, Max: 28, Active: "cool"}}
	if heat.variant() != "1000..2800" || cool.variant() == heat.variant() {
		t.Errorf("variants %q %q: heating unchanged, cooling another device", heat.variant(), cool.variant())
	}
}

func TestNamesAndKeys(t *testing.T) {
	if got := (ExposedObject{Path: "CLU212345678.DOU0001", Name: "Sufit", Area: "Salon"}).displayName(); got != "Salon Sufit" {
		t.Errorf("name %q", got)
	}
	long := (ExposedObject{Name: strings.Repeat("ż", 20)}).displayName() // 40 bytes
	if len(long) > 32 || !strings.HasPrefix(strings.Repeat("ż", 20), long) {
		t.Errorf("not cut at a rune: %q", long)
	}
	if uniqueID("CLU212345678.DOU0001") != "CLU212345678.DOU0001" {
		t.Error("a short path is its own key")
	}
	k := uniqueID(strings.Repeat("a", 100))
	if len(k) > bridge.MaxUniqueID || k != uniqueID(strings.Repeat("a", 100)) {
		t.Errorf("long path key %q", k)
	}
	if toLevel(1) != 254 || toLevel(0.001) != 1 || toPercent(254) != 100 || toPercent(1) != 1 || toPercent(127) != 50 {
		t.Error("level conversion")
	}
}

// Each mapped object becomes its device type on the library's node and takes a state.
func TestEveryKindOnTheNode(t *testing.T) {
	lua := &fakeLua{objs: []ExposedObject{
		{Path: "CLU212345678.DOU0001", Type: "switch", Value: 1.0},
		{Path: "CLU212345678.DOU0002", Type: "light", Value: 0.0},
		{Path: "CLU212345678.DIM0001", Type: "dimmer", Dimmable: true, Value: 0.4},
		{Path: "CLU212345678.ANA0001", Type: "temperature", Value: 21.5},
		{Path: "CLU212345678.ANA0002", Type: "humidity", Value: 45.0},
		{Path: "CLU212345678.DIN0001", Type: "binary_sensor", Value: 1.0},
		{Path: "CLU212345678.DIN0002", Type: "motion", Value: 0.0},
		{Path: "CLU212345678.DIN0003", Type: "click"},
		{Path: "CLU212345678.ROL0001", Type: "cover", HasPos: true, Position: ptr(50.0)},
		{Path: "CLU212345678.THE0001", Type: "climate", Climate: &Climate{Min: 5, Max: 30, Active: "heat"}},
		{Path: "CLU212345678.DOU0010", Type: "fan", Value: 2.0},
		{Path: "scene.wieczor", Type: "scene"},
		{Path: "CLU212345678.DOU0011", Type: "lock", Value: 0.0},
		{Path: "CLU212345678.LED0001", Type: "light", Dimmable: true, HasColor: true, Value: 0.5, Color: &RGB{255, 0, 0}},
		{Path: "CLU212345678.ANA0003", Type: "illuminance", Value: 300.0},
		{Path: "CLU212345678.THE0002", Type: "climate", Climate: &Climate{Min: 16, Max: 30, Active: "cool"}},
	}}
	s := newTestServer(t, enabledDir(t), lua)
	want := map[string]uint32{
		"CLU212345678.DOU0001": devices.TypeOnOffPlugInUnit.ID, "CLU212345678.DOU0002": endpoint.OnOffLight.ID,
		"CLU212345678.DIM0001": endpoint.DimmableLight.ID, "CLU212345678.ANA0001": devices.TypeTemperatureSensor.ID,
		"CLU212345678.ANA0002": devices.TypeHumiditySensor.ID, "CLU212345678.DIN0001": devices.TypeContactSensor.ID,
		"CLU212345678.DIN0002": devices.TypeOccupancySensor.ID, "CLU212345678.DIN0003": devices.TypeGenericSwitch.ID,
		"CLU212345678.ROL0001": devices.TypeWindowCovering.ID, "CLU212345678.THE0001": devices.TypeThermostat.ID,
		"CLU212345678.DOU0010": devices.TypeFan.ID, "scene.wieczor": devices.TypeOnOffPlugInUnit.ID,
		"CLU212345678.LED0001": devices.TypeExtendedColorLight.ID, "CLU212345678.ANA0003": devices.TypeLightSensor.ID,
		"CLU212345678.THE0002": devices.TypeThermostat.ID,
	}
	s.use.RLock()
	r := s.run
	s.use.RUnlock()
	r.mu.Lock()
	n := len(r.devices)
	for path, dt := range want {
		d := r.devices[path]
		if d == nil || !d.e.HasDeviceType(dt) || !d.e.HasDeviceType(bridge.BridgedNode.ID) {
			t.Errorf("%s: not a 0x%04X bridged device", path, dt)
		}
	}
	r.mu.Unlock()
	if n != len(want) {
		t.Errorf("%d devices, want %d (a lock has no Matter device)", n, len(want))
	}
	for path := range want {
		s.NotifyStateChange(path, 1, "")
	}
	s.NotifyStateChange("CLU212345678.DIN0003", 1, "click")
	if st := s.Status(); !st.Running || st.Devices != len(want) || st.Fabrics != 0 || !st.WindowOpen {
		t.Errorf("status %+v", st)
	}
}

// Endpoint numbers stay with the path across restarts and removals, and are never reused.
func TestEndpointsForever(t *testing.T) {
	a := ExposedObject{Path: "CLU212345678.DOU0001", Type: "switch"}
	b := ExposedObject{Path: "CLU212345678.DOU0002", Type: "switch"}
	c := ExposedObject{Path: "CLU212345678.DOU0003", Type: "switch"}
	dir := enabledDir(t)
	lua := &fakeLua{objs: []ExposedObject{a, b}}
	s := newTestServer(t, dir, lua)
	epA, epB := s.endpointOf(a.Path), s.endpointOf(b.Path)
	if epA == 0 || epB == 0 || epA == epB {
		t.Fatalf("endpoints %d %d", epA, epB)
	}
	s.Stop()

	lua.set(b, c) // a is gone at this start
	s = newTestServer(t, dir, lua)
	if s.endpointOf(b.Path) != epB {
		t.Fatalf("b moved to %d", s.endpointOf(b.Path))
	}
	epC := s.endpointOf(c.Path)
	if epC == epA || epC <= max(epA, epB) {
		t.Fatalf("c got %d (a had %d, b %d)", epC, epA, epB)
	}
	s.Stop()

	lua.set(a, b, c)
	s = newTestServer(t, dir, lua)
	if s.endpointOf(a.Path) != epA || s.endpointOf(c.Path) != epC {
		t.Fatalf("a back on %d (was %d), c %d (was %d)", s.endpointOf(a.Path), epA, s.endpointOf(c.Path), epC)
	}
}

// After a reload an object that is missing stays (a module that failed to load must not
// drop its room in the apps); one hidden for Matter goes, and comes back, also while missing.
func TestSyncKeepsMissingAndHidden(t *testing.T) {
	a := ExposedObject{Path: "CLU212345678.DOU0001", Type: "light", Name: "Sufit"}
	b := ExposedObject{Path: "CLU212345678.DOU0002", Type: "light"}
	dir := enabledDir(t)
	lua := &fakeLua{objs: []ExposedObject{a, b}}
	acc := &fakeAccess{}
	s := startServer(t, Options{Dir: dir, Lua: lua, Access: acc})
	epB := s.endpointOf(b.Path)

	lua.set(b)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if s.endpointOf(a.Path) == 0 {
		t.Fatal("a missing object left the bridge")
	}

	lua.set(a, b)
	acc.set(b.Path, accesscontrol.AccessHidden)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if s.endpointOf(b.Path) != 0 {
		t.Fatal("hidden but still on the bridge")
	}
	list, err := s.Devices()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if d.Path == b.Path && (!d.Hidden || d.Endpoint != 0) {
			t.Errorf("device list: %+v", d)
		}
		if d.Path == a.Path && (d.Hidden || d.Endpoint == 0 || d.MatterType != string(kindOnOffLight)) {
			t.Errorf("device list: %+v", d)
		}
	}
	acc.set(b.Path, accesscontrol.AccessFull)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if s.endpointOf(b.Path) != epB {
		t.Fatalf("back on %d, was %d", s.endpointOf(b.Path), epB)
	}

	// missing and then hidden: it goes; back on its endpoint
	epA := s.endpointOf(a.Path)
	lua.set(b)
	acc.set(a.Path, accesscontrol.AccessHidden)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if s.endpointOf(a.Path) != 0 {
		t.Fatal("a missing hidden object stayed on the bridge")
	}
	acc.set(a.Path, accesscontrol.AccessFull)
	lua.set(a, b)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if s.endpointOf(a.Path) != epA {
		t.Fatalf("a back on %d, was %d", s.endpointOf(a.Path), epA)
	}

	// a rename reaches the device without moving it
	a.Name = "Kinkiet"
	lua.set(a, b)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if s.endpointOf(a.Path) != epA {
		t.Fatal("a rename moved the device")
	}
}

// A bridge whose objects cannot be read does not start empty.
func TestStartWaitsForLua(t *testing.T) {
	lua := &fakeLua{busy: errors.New("lua busy")}
	s := New(Options{Dir: enabledDir(t), Lua: lua, NoMDNS: true})
	if err := s.Start(); err == nil {
		t.Fatal("started without the exposed objects")
	}
	t.Cleanup(s.Stop)
	if st := s.Status(); st.Running || !st.Enabled || st.Error == "" {
		t.Fatalf("status %+v", st)
	}
}

// Off by default: nothing starts and nothing is written.
func TestOffByDefault(t *testing.T) {
	dir := t.TempDir()
	s := New(Options{Dir: dir, Lua: &fakeLua{}, NoMDNS: true})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Running || st.Enabled || st.Name != DefaultName || st.Port != DefaultPort {
		t.Fatalf("status %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "matter")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("state written while off")
	}
	if _, err := s.Pairing(); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("pairing while off: %v", err)
	}
}

// Configure and Enable save the section and start or stop the bridge; pairing state stays,
// every start without a fabric opens a window with a new code.
func TestConfigureAndEnable(t *testing.T) {
	dir := t.TempDir()
	lua := &fakeLua{objs: []ExposedObject{{Path: "CLU212345678.DOU0001", Type: "switch"}}}
	s := New(Options{Dir: dir, Lua: lua, Listen: mustAddr("[::1]:0"), NoMDNS: true})
	t.Cleanup(s.Stop)
	if err := s.Enable("Dom"); err != nil || s.Status().Running { // not paired: the panel's
		t.Fatalf("Enable before pairing: %v %+v", err, s.Status())
	}
	if err := s.Configure(true, "Dom", 0); err != nil {
		t.Fatal(err)
	}
	st := s.Status()
	if !st.Running || st.Name != "Dom" {
		t.Fatalf("after Configure: %+v", st)
	}
	p1, _ := s.Pairing()
	if err := s.Enable("Dom"); err != nil { // the same: nothing restarts
		t.Fatal(err)
	}
	if err := s.Configure(false, "Dom", 0); err != nil {
		t.Fatal(err)
	}
	if s.Status().Running {
		t.Fatal("still running after off")
	}
	mc, _ := config.ReadMasterConfig(dir)
	if mc.Matter == nil || mc.Matter.Enabled || mc.Matter.Name != "Dom" {
		t.Fatalf("saved %+v", mc.Matter)
	}
	if err := s.Configure(true, "", 0); err != nil {
		t.Fatal(err)
	}
	p2, _ := s.Pairing()
	if p1.Manual == "" || p2.Manual == "" || p1.Manual == p2.Manual || s.Status().Name != DefaultName {
		t.Fatalf("the same pairing code in a new window or name not defaulted: %q %q %+v", p1.Manual, p2.Manual, s.Status())
	}
	if err := s.Configure(true, "x", 80); err == nil {
		t.Fatal("port 80 accepted")
	}
	if p, err := s.Pairing(); err != nil || !strings.HasPrefix(p.QR, "MT:") {
		t.Fatalf("pairing %+v %v", p, err)
	}
	if err := s.OpenWindow(); err != nil { // already open: no error, the same code
		t.Fatal(err)
	}
	if p, _ := s.Pairing(); p.Manual != p2.Manual {
		t.Fatalf("an open window changed its code: %q %q", p.Manual, p2.Manual)
	}
}

// The bridge's state is the owner's only: 0700 directory, 0600 files.
func TestStatePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions")
	}
	dir := enabledDir(t)
	s := newTestServer(t, dir, &fakeLua{objs: []ExposedObject{{Path: "CLU212345678.DOU0001", Type: "switch"}}})
	s.Stop()
	root := filepath.Join(dir, "matter")
	n := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		want := fs.FileMode(0o600)
		if d.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s: %v, want %v", p, info.Mode().Perm(), want)
		}
		n++
		return nil
	})
	if err != nil || n < 3 {
		t.Fatalf("walk: %v (%d entries)", err, n)
	}
}

// A start never drives the CLU: the library would send each output its stored value (a
// lamp at power-up), but on a bridge the object's own state stands.
func TestStartDrivesNothing(t *testing.T) {
	lamp := ExposedObject{Path: "CLU212345678.DOU0001", Type: "light", Value: 0.0}
	dim := ExposedObject{Path: "CLU212345678.DIM0001", Type: "light", Dimmable: true, Value: 0.0}
	dir := enabledDir(t)
	lua := &fakeLua{objs: []ExposedObject{lamp, dim}}
	s := newTestServer(t, dir, lua)
	s.NotifyStateChange(lamp.Path, 1, "light") // stored: on
	s.NotifyStateChange(dim.Path, 0.8, "light")
	eventually(t, "stored", func() bool {
		var on bool
		_ = s.with(func(r *running) error {
			r.mu.Lock()
			d := r.devices[lamp.Path]
			r.mu.Unlock()
			return r.n.Do(func() error {
				for _, c := range d.e.Clusters() {
					if o, ok := c.(interface{ OnOff() bool }); ok {
						on = o.OnOff()
					}
				}
				return nil
			})
		})
		return on
	})
	s.Stop()
	s = newTestServer(t, dir, lua) // switched off at the wall meanwhile (Value 0)
	s.Stop()
	if got := lua.took(); len(got) != 0 {
		t.Fatalf("a start sent %q", got)
	}
}

// The Matter access profile: a hidden object stays off the bridge, a read-only one is on it
// and refuses commands before Lua; a change applies at the next Sync, endpoints stay reserved.
func TestAccessProfile(t *testing.T) {
	lamp := ExposedObject{Path: "CLU212345678.DOU0001", Type: "light", Value: 0.0}
	plug := ExposedObject{Path: "CLU212345678.DOU0002", Type: "switch", Value: 0.0}
	other := ExposedObject{Path: "CLU212345678.DOU0003", Type: "switch", Value: 0.0}
	acc := &fakeAccess{}
	acc.set(lamp.Path, accesscontrol.AccessHidden)
	acc.set(plug.Path, accesscontrol.AccessReadonly)
	lua := &fakeLua{objs: []ExposedObject{lamp, plug}}
	s := startServer(t, Options{Dir: enabledDir(t), Lua: lua, Access: acc})

	if s.endpointOf(lamp.Path) != 0 {
		t.Fatal("a hidden object is on the bridge")
	}
	if d := s.device(plug.Path); d == nil || !d.obj.readonly() {
		t.Fatal("a read-only object is not on the bridge as read-only")
	}
	if err := s.command(plug.Path, "mt.set(h, 1)"); !errors.Is(err, errReadOnly) {
		t.Fatalf("command to a read-only object: %v", err)
	}
	list, err := s.Devices()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if d.Path == lamp.Path && (!d.Hidden || d.Endpoint != 0) {
			t.Errorf("hidden in the list: %+v", d)
		}
		if d.Path == plug.Path && (!d.Readonly || d.ReadonlyBy != "profile" || d.Hidden) {
			t.Errorf("read-only in the list: %+v", d)
		}
	}

	// opened in the profile: on the bridge after the access change's Sync
	acc.set(lamp.Path, accesscontrol.AccessFull)
	acc.set(plug.Path, accesscontrol.AccessFull)
	epPlug := s.endpointOf(plug.Path)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	epLamp := s.endpointOf(lamp.Path)
	if epLamp == 0 || s.endpointOf(plug.Path) != epPlug || s.device(plug.Path).obj.readonly() {
		t.Fatalf("after opening: lamp %d, plug %d (was %d)", epLamp, s.endpointOf(plug.Path), epPlug)
	}
	if err := s.command(plug.Path, "mt.set(h, 1)"); err != nil {
		t.Fatal(err)
	}

	// made read-only again: refused at once, before any Sync, without Lua
	acc.set(plug.Path, accesscontrol.AccessReadonly)
	before := len(lua.took())
	if err := s.command(plug.Path, "mt.set(h, 0)"); !errors.Is(err, errReadOnly) || len(lua.took()) != before {
		t.Fatalf("live read-only: %v, %d calls", err, len(lua.took())-before)
	}
	acc.set(plug.Path, accesscontrol.AccessHidden)
	if err := s.command(plug.Path, "mt.set(h, 0)"); !errors.Is(err, errHidden) || len(lua.took()) != before {
		t.Fatalf("live hidden: %v", err)
	}
	acc.set(plug.Path, accesscontrol.AccessFull)

	// hidden again: it leaves, a new object does not take its number, and it comes back on it
	acc.set(lamp.Path, accesscontrol.AccessHidden)
	lua.set(lamp, plug, other)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if s.endpointOf(lamp.Path) != 0 {
		t.Fatal("hidden but still on the bridge")
	}
	if ep := s.endpointOf(other.Path); ep == 0 || ep == epLamp {
		t.Fatalf("a new object got %d (the hidden one had %d)", ep, epLamp)
	}
	acc.set(lamp.Path, accesscontrol.AccessFull)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if s.endpointOf(lamp.Path) != epLamp {
		t.Fatalf("back on %d, was %d", s.endpointOf(lamp.Path), epLamp)
	}
}

// Switched off on the panel, the bridge stays off whatever Matter.bridge() in code asks,
// across restarts, until it is switched on on the panel; the panel shows that code asks.
func TestPanelOffWinsOverCode(t *testing.T) {
	dir := pairedDir(t)
	lua := &fakeLua{objs: []ExposedObject{{Path: "CLU212345678.DOU0001", Type: "switch"}}}
	s := New(Options{Dir: dir, Lua: lua, Listen: mustAddr("[::1]:0"), NoMDNS: true})
	t.Cleanup(s.Stop)
	s.LuaEnable("Dom") // never touched on the panel: code turns it on once the load is done
	if s.Status().Running {
		t.Fatal("started in the middle of a load")
	}
	if err := s.Loaded(); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); !st.Running || st.Name != "Dom" || st.KeptOff {
		t.Fatalf("code on an untouched panel: %+v", st)
	}

	if err := s.Configure(false, "Dom", 0); err != nil {
		t.Fatal(err)
	}
	s.LuaReset() // a reload: the module asks again
	s.LuaEnable("Dom")
	if err := s.Loaded(); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Running || st.Enabled || !st.KeptOff {
		t.Fatalf("off on the panel, code asks: %+v", st)
	}
	if mc, _ := config.ReadMasterConfig(dir); mc.Matter == nil || !mc.Matter.PanelOff || mc.Matter.Enabled {
		t.Fatalf("saved %+v", mc.Matter)
	}
	s.LuaReset() // the call removed from code: no hint
	if s.Status().KeptOff {
		t.Fatal("hint without code asking")
	}
	s.Stop()

	// a restart: still off
	s = New(Options{Dir: dir, Lua: lua, Listen: mustAddr("[::1]:0"), NoMDNS: true})
	t.Cleanup(s.Stop)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if err := s.Enable("Dom"); err != nil {
		t.Fatal(err)
	}
	if s.Status().Running {
		t.Fatal("code turned on what the panel switched off, after a restart")
	}

	// on on the panel: code works again (its name too)
	if err := s.Configure(true, "Dom", 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Enable("Biuro"); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); !st.Running || st.Name != "Biuro" {
		t.Fatalf("on on the panel: %+v", st)
	}
	if mc, _ := config.ReadMasterConfig(dir); mc.Matter.PanelOff {
		t.Fatal("still off on the panel")
	}
}

// A command and a failing or refused one change the counters Status, Lua and the metrics show.
func TestCommandCounters(t *testing.T) {
	plug := ExposedObject{Path: "CLU212345678.DOU0001", Type: "switch", Name: "Gniazdko", Value: 0.0}
	acc := &fakeAccess{}
	lua := &fakeLua{objs: []ExposedObject{plug}}
	s := startServer(t, Options{Dir: enabledDir(t), Lua: lua, Access: acc})
	if st := s.Status(); st.Commands != 0 || st.Failures != 0 || st.LastCommand != 0 || st.Sessions != 0 {
		t.Fatalf("before any command: %+v", st)
	}
	if err := s.command(plug.Path, "mt.set(h, 1)"); err != nil {
		t.Fatal(err)
	}
	lua.setFail(errors.New("CLU busy"))
	if err := s.command(plug.Path, "mt.set(h, 0)"); err == nil {
		t.Fatal("a failed command succeeded")
	}
	lua.setFail(nil)
	acc.set(plug.Path, accesscontrol.AccessReadonly)
	if err := s.command(plug.Path, "mt.set(h, 0)"); !errors.Is(err, errReadOnly) {
		t.Fatal(err)
	}
	st := s.Status()
	if st.Commands != 3 || st.Failures != 2 || st.LastCommand < time.Now().Add(-time.Minute).Unix() {
		t.Fatalf("after 3 commands, 2 failing: %+v", st)
	}
	out := s.LuaStatus()
	for _, want := range []string{`"sessions":0`, `"commands":3`, `"failures":2`, `"lastCommand":`} {
		if !strings.Contains(out, want) {
			t.Errorf("LuaStatus lacks %s: %s", want, out)
		}
	}

	// one vclu ran past InvokeTimeout was answered TIMEOUT
	if err := s.counted(time.Now().Add(-InvokeTimeout), nil); err != nil || s.Status().Failures != 3 {
		t.Fatalf("a timed-out command: %v %+v", err, s.Status())
	}
}

func ptr[T any](v T) *T { return &v }

// Sync renames and replaces a device's object while the notifier shows its values (go test -race).
func TestSyncWhileNotifying(t *testing.T) {
	plug := ExposedObject{Path: "CLU212345678.DOU0001", Type: "switch", Name: "Gniazdko", Value: 1.0}
	lua := &fakeLua{objs: []ExposedObject{plug}}
	s := newTestServer(t, enabledDir(t), lua)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 200 {
			s.NotifyStateChange(plug.Path, float64(i%2), "switch")
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 50 {
			o := plug
			o.Name = fmt.Sprintf("Gniazdko %d", i%2)
			lua.set(o)
			if err := s.Sync(); err != nil {
				t.Error(err)
			}
		}
	}()
	wg.Wait()
}

// shown is the value a device shows, as the Matter page reads it.
func (s *Server) shown(path string) (float64, bool) {
	var v float64
	var ok bool
	_ = s.with(func(r *running) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		if d := r.devices[path]; d != nil {
			v, ok = d.last, d.known
		}
		return nil
	})
	return v, ok
}

// A change made after the objects were read and before the device was added is not lost:
// at the start and at a Sync that adds the object.
func TestChangeWhileAddingIsKept(t *testing.T) {
	a := ExposedObject{Path: "CLU212345678.DOU0001", Type: "switch", Value: 0.0}
	b := ExposedObject{Path: "CLU212345678.DOU0002", Type: "switch", Value: 0.0}
	lua := &fakeLua{objs: []ExposedObject{a}}
	var s *Server
	change := func(path string) func() {
		return func() {
			s.NotifyStateChange(path, 1, "switch")
			// a running notifier takes it before the device is there (at the start none runs yet)
			for deadline := time.Now().Add(5 * time.Second); s.running() && time.Now().Before(deadline); {
				s.mu.Lock()
				n := len(s.pending)
				s.mu.Unlock()
				if n == 0 {
					return
				}
				time.Sleep(time.Millisecond)
			}
		}
	}
	s = New(Options{Dir: enabledDir(t), Lua: lua, Listen: mustAddr("[::1]:0"), NoMDNS: true})
	lua.read = change(a.Path)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	eventually(t, "the change made while starting", func() bool { v, ok := s.shown(a.Path); return ok && v == 1 })

	lua.set(a, b)
	lua.mu.Lock()
	lua.read = change(b.Path)
	lua.mu.Unlock()
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the change made while syncing", func() bool { v, ok := s.shown(b.Path); return ok && v == 1 })
}

// Saving the page without a change keeps the node running (no restart, sessions stay);
// another name, port or on/off restarts or stops it.
func TestSaveWithoutChangeKeepsNode(t *testing.T) {
	lua := &fakeLua{objs: []ExposedObject{{Path: "CLU212345678.DOU0001", Type: "switch", Value: 0.0}}}
	s := newTestServer(t, enabledDir(t), lua)
	node := func() *running {
		s.use.RLock()
		defer s.use.RUnlock()
		return s.run
	}
	r := node()
	if err := s.Configure(true, "vclu test", 0); err != nil {
		t.Fatal(err)
	}
	if node() != r {
		t.Fatal("a save without a change restarted the node")
	}
	if err := s.Enable("vclu test"); err != nil {
		t.Fatal(err)
	}
	if node() != r {
		t.Fatal("Matter.bridge():name() with the same name restarted the node")
	}
	if err := s.Configure(true, "Dom", 0); err != nil {
		t.Fatal(err)
	}
	if n := node(); n == r || n == nil || n.cfg.Name != "Dom" {
		t.Fatal("a new name did not restart the node")
	}
}
