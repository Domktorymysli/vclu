package matter

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu-loom/behaviors/fancontrol"
	"github.com/Domktorymysli/vclu-loom/client"
	fc "github.com/Domktorymysli/vclu-loom/clusters/fancontrol"
	tc "github.com/Domktorymysli/vclu-loom/clusters/thermostat"
	wc "github.com/Domktorymysli/vclu-loom/clusters/windowcovering"
	"github.com/Domktorymysli/vclu-loom/dm"
	"github.com/Domktorymysli/vclu-loom/im"
	"github.com/Domktorymysli/vclu-loom/storage"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
)

// Scales: vclu's cover 0 = closed .. 100 = open against Matter's 0 = open .. 10000 = closed;
// Grenton's slats 0 = open .. 90° = closed; a fan's speed 0..4 in 25 % steps.
func TestScales(t *testing.T) {
	for pos, lift := range map[float64]uint16{0: 10000, 100: 0, 25: 7500, 80: 2000, -5: 10000, 120: 0} {
		if got := toLift(pos); got != lift {
			t.Errorf("toLift(%v) = %d, want %d", pos, got, lift)
		}
	}
	for lift, pos := range map[uint16]int{0: 100, 10000: 0, 7500: 25, 2550: 75, 12000: 0} {
		if got := fromLift(lift); got != pos {
			t.Errorf("fromLift(%d) = %d, want %d", lift, got, pos)
		}
	}
	for deg, tilt := range map[float64]uint16{0: 0, 90: 10000, 45: 5000, 100: 10000} {
		if got := toTilt(deg); got != tilt {
			t.Errorf("toTilt(%v) = %d, want %d", deg, got, tilt)
		}
	}
	if fromTilt(10000) != 90 || fromTilt(5000) != 45 || fromTilt(3300) != 30 {
		t.Error("fromTilt")
	}
	if fanPercent(0) != 0 || fanPercent(1) != 25 || fanPercent(4) != 100 || fanPercent(9) != 100 {
		t.Error("fanPercent")
	}
	sp := func(n uint8) fancontrol.Setting {
		return fancontrol.Setting{Speed: dm.NonNull(n), Percent: dm.NonNull[uint8](0)}
	}
	if fanLevel(sp(3)) != 3 || fanLevel(fancontrol.Setting{Percent: dm.NonNull[uint8](40)}) != 2 {
		t.Error("fanLevel")
	}
	if lo, hi := heatLimits(Climate{Min: 15, Max: 25.5}); lo != 1500 || hi != 2550 {
		t.Errorf("heatLimits %d %d", lo, hi)
	}
	if lo, hi := heatLimits(Climate{}); lo != 500 || hi != 3500 {
		t.Errorf("heatLimits without min/max %d %d", lo, hi)
	}
}

const (
	pathCover   = "CLU212345678.ROL0001"
	pathCoverRO = "CLU212345678.ROL0002"
	pathTherm   = "CLU212345678.THE0001"
	pathThermRO = "CLU212345678.THE0002"
	pathFan     = "CLU212345678.DOU0010"
	pathScene   = "scene.wieczor"
)

func newTypes() []ExposedObject {
	return []ExposedObject{
		{Path: pathCover, Type: "cover", Name: "Roleta", HasPos: true, Position: ptr(40.0), Movement: ptr(0.0),
			HasTilt: true, Tilt: ptr(45.0)},
		{Path: pathCoverRO, Type: "cover", Name: "Markiza", Readonly: true, HasPos: true, Position: ptr(100.0)},
		{Path: pathTherm, Type: "climate", Name: "Salon", Climate: &Climate{Min: 10, Max: 28, Active: "heat", Mode: "heat",
			Current: ptr(21.4), Target: ptr(21.0)}},
		{Path: pathThermRO, Type: "climate", Name: "Biuro", Climate: &Climate{Min: 5, Max: 35, Active: "heat", Target: ptr(20.0)}},
		{Path: pathFan, Type: "fan", Name: "Wentylator", Value: 1.0},
		{Path: pathScene, Type: "scene", Name: "Wieczór"},
	}
}

func readU16(t *testing.T, ctx context.Context, n *client.Node, ep uint16, cl, attr uint32) dm.Nullable[uint16] {
	t.Helper()
	v, err := client.ReadAttribute(ctx, n, ep, cl, attr, client.Nullable(client.DecodeUint16))
	if err != nil {
		t.Fatalf("read 0x%04X/0x%04X: %v", cl, attr, err)
	}
	return v
}

func readI16(t *testing.T, ctx context.Context, n *client.Node, ep uint16, attr tc.AttributeID) dm.Nullable[int16] {
	t.Helper()
	v, err := client.ReadAttribute(ctx, n, ep, tc.ID, uint32(attr), client.Nullable(client.DecodeInt16))
	if err != nil {
		t.Fatalf("thermostat 0x%04X: %v", attr, err)
	}
	return v
}

func readU8(t *testing.T, ctx context.Context, n *client.Node, ep uint16, cl, attr uint32) dm.Nullable[uint8] {
	t.Helper()
	v, err := client.ReadAttribute(ctx, n, ep, cl, attr, client.Nullable(client.DecodeUint8))
	if err != nil {
		t.Fatalf("read 0x%04X/0x%04X: %v", cl, attr, err)
	}
	return v
}

// tookAfter waits for a call vclu ran after the first `before` ones.
func (f *fakeLua) tookAfter(t *testing.T, before int, want string) {
	t.Helper()
	eventually(t, "vclu ran "+want, func() bool { return slices.Contains(f.took()[before:], want) })
}

// Covers, thermostats, fans and scenes over a controller: vclu's state reaches the
// attributes, a command reaches Lua with the right value and direction, a failure is
// reverted, read-only refuses without Lua.
func TestCoverThermostatFanScene(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	lua := &fakeLua{objs: newTypes()}
	acc := &fakeAccess{}
	acc.set(pathThermRO, accesscontrol.AccessReadonly)
	s := startServer(t, Options{Dir: enabledDir(t), Lua: lua, Access: acc})
	n := commission(t, s, newController(t, storage.NewMemory()))
	ctx := ctx10(t)
	cover, coverRO := s.endpointOf(pathCover), s.endpointOf(pathCoverRO)
	therm, thermRO := s.endpointOf(pathTherm), s.endpointOf(pathThermRO)
	fan, scene := s.endpointOf(pathFan), s.endpointOf(pathScene)
	if cover == 0 || coverRO == 0 || therm == 0 || thermRO == 0 || fan == 0 || scene == 0 {
		t.Fatalf("not on the bridge: %d %d %d %d %d %d", cover, coverRO, therm, thermRO, fan, scene)
	}
	wcRead := func(attr wc.AttributeID) dm.Nullable[uint16] { return readU16(t, ctx, n, cover, wc.ID, uint32(attr)) }
	opStatus := func() uint8 {
		v := readU8(t, ctx, n, cover, wc.ID, uint32(wc.AttributeOperationalStatus))
		x, _ := v.Get()
		return x
	}
	cmd := func(ep uint16, cl, c uint32, fields im.Encoder) error {
		_, err := n.Invoke(ctx, client.Command{Endpoint: ep, Cluster: cl, Command: c, Fields: fields})
		return err
	}

	// cover: the state at the start, 40 % open is 60 % closed; slats 45° of 90
	if v := wcRead(wc.AttributeCurrentPositionLiftPercent100ths); v != dm.NonNull[uint16](6000) {
		t.Fatalf("lift at start %v", v)
	}
	if v := wcRead(wc.AttributeCurrentPositionTiltPercent100ths); v != dm.NonNull[uint16](5000) {
		t.Fatalf("tilt at start %v", v)
	}
	// from vclu: moving down, then at 10 %, stopped
	s.NotifyState(pathCover, `{"hasPosition":true,"position":40,"movement":2,"hasTilt":true,"tilt":45}`)
	eventually(t, "closing reported", func() bool { return opStatus() == 0x2|0x2<<2 })
	s.NotifyState(pathCover, `{"hasPosition":true,"position":10,"movement":0,"hasTilt":true,"tilt":90}`)
	eventually(t, "stopped at 10 %", func() bool {
		return opStatus() == 0 && wcRead(wc.AttributeCurrentPositionLiftPercent100ths) == dm.NonNull[uint16](9000) &&
			wcRead(wc.AttributeCurrentPositionTiltPercent100ths) == dm.NonNull[uint16](10000)
	})
	// commands: 20 % closed is 80 % open; UpOrOpen is 100; slats fully closed are 90°; Stop
	before := len(lua.took())
	if err := cmd(cover, wc.ID, uint32(wc.CommandGoToLiftPercentage), &wc.GoToLiftPercentageRequest{LiftPercent100thsValue: 2000}); err != nil {
		t.Fatalf("GoToLiftPercentage: %v", err)
	}
	lua.tookAfter(t, before, pathCover+" mt.position(h, 80)")
	if v := wcRead(wc.AttributeTargetPositionLiftPercent100ths); v != dm.NonNull[uint16](2000) || opStatus()&0xC != 0x1<<2 {
		t.Fatalf("after GoTo: target %v, status 0x%x (opening)", v, opStatus())
	}
	if err := cmd(cover, wc.ID, uint32(wc.CommandUpOrOpen), nil); err != nil {
		t.Fatal(err)
	}
	lua.tookAfter(t, before, pathCover+" mt.position(h, 100)")
	if err := cmd(cover, wc.ID, uint32(wc.CommandGoToTiltPercentage), &wc.GoToTiltPercentageRequest{TiltPercent100thsValue: 10000}); err != nil {
		t.Fatal(err)
	}
	if err := cmd(cover, wc.ID, uint32(wc.CommandStopMotion), nil); err != nil {
		t.Fatal(err)
	}
	lua.tookAfter(t, before, pathCover+" mt.stop(h)")
	if !slices.Contains(lua.took()[before:], pathCover+" mt.tilt(h, 90)") {
		t.Fatalf("slats: vclu ran %q", lua.took()[before:])
	}
	// a failure: FAILURE, the target back where the cover is
	s.NotifyState(pathCover, `{"hasPosition":true,"position":10,"movement":0}`)
	eventually(t, "at rest", func() bool { return opStatus() == 0 })
	lua.setFail(errors.New("CLU busy"))
	if err := cmd(cover, wc.ID, uint32(wc.CommandGoToLiftPercentage), &wc.GoToLiftPercentageRequest{LiftPercent100thsValue: 0}); err == nil {
		t.Fatal("a failed GoTo answered success")
	}
	lua.setFail(nil)
	if v := wcRead(wc.AttributeTargetPositionLiftPercent100ths); v != dm.NonNull[uint16](9000) || opStatus() != 0 {
		t.Fatalf("failed GoTo not reverted: target %v, status 0x%x", v, opStatus())
	}

	// read-only in vclu: refused before Lua
	before = len(lua.took())
	if err := cmd(coverRO, wc.ID, uint32(wc.CommandDownOrClose), nil); err == nil {
		t.Fatal("a read-only cover moved")
	}
	if len(lua.took()) != before {
		t.Fatal("a read-only cover's command reached Lua")
	}
	if v := readU16(t, ctx, n, coverRO, wc.ID, uint32(wc.AttributeCurrentPositionLiftPercent100ths)); v != dm.NonNull[uint16](0) {
		t.Fatalf("read-only cover at %v, want open", v)
	}

	// thermostat: limits from min/max, the reading, target and mode
	if lo, hi := readI16(t, ctx, n, therm, tc.AttributeAbsMinHeatSetpointLimit), readI16(t, ctx, n, therm, tc.AttributeAbsMaxHeatSetpointLimit); lo != dm.NonNull[int16](1000) || hi != dm.NonNull[int16](2800) {
		t.Fatalf("limits %v %v", lo, hi)
	}
	if v := readI16(t, ctx, n, therm, tc.AttributeLocalTemperature); v != dm.NonNull[int16](2140) {
		t.Fatalf("LocalTemperature %v", v)
	}
	if v := readI16(t, ctx, n, therm, tc.AttributeOccupiedHeatingSetpoint); v != dm.NonNull[int16](2100) {
		t.Fatalf("setpoint %v", v)
	}
	mode := func(ep uint16) uint8 {
		v := readU8(t, ctx, n, ep, tc.ID, uint32(tc.AttributeSystemMode))
		x, _ := v.Get()
		return x
	}
	if mode(therm) != uint8(tc.SystemModeHeat) {
		t.Fatalf("mode %d", mode(therm))
	}
	// no reading (its CLU does not answer) is unknown, not 0 °C; stopped is Off
	s.NotifyState(pathTherm, `{"climate":{"min":10,"max":28,"active":"heat","mode":"off","current":null,"target":19.5}}`)
	eventually(t, "unknown, off, 19.5", func() bool {
		return readI16(t, ctx, n, therm, tc.AttributeLocalTemperature).IsNull() && mode(therm) == uint8(tc.SystemModeOff) &&
			readI16(t, ctx, n, therm, tc.AttributeOccupiedHeatingSetpoint) == dm.NonNull[int16](1950)
	})
	write := func(ep uint16, cl uint32, attr uint32, v int64, unsigned bool) error {
		e := client.IntValue(v)
		if unsigned {
			e = client.UintValue(uint64(v))
		}
		return client.WriteAttribute(ctx, n, ep, cl, attr, e, 0)
	}
	before = len(lua.took())
	if err := write(therm, tc.ID, uint32(tc.AttributeOccupiedHeatingSetpoint), 2350, false); err != nil {
		t.Fatal(err)
	}
	lua.tookAfter(t, before, pathTherm+" mt.target(h, 23.5)")
	if err := write(therm, tc.ID, uint32(tc.AttributeSystemMode), int64(tc.SystemModeHeat), true); err != nil {
		t.Fatal(err)
	}
	lua.tookAfter(t, before, pathTherm+" mt.heat(h, true)")
	if err := write(therm, tc.ID, uint32(tc.AttributeSystemMode), int64(tc.SystemModeOff), true); err != nil {
		t.Fatal(err)
	}
	lua.tookAfter(t, before, pathTherm+" mt.heat(h, false)")
	// a failed write is answered at once and reverted
	lua.setFail(errors.New("CLU busy"))
	before = len(lua.took())
	_ = write(therm, tc.ID, uint32(tc.AttributeOccupiedHeatingSetpoint), 2500, false)
	lua.tookAfter(t, before, pathTherm+" mt.target(h, 25)")
	eventually(t, "setpoint reverted", func() bool {
		return readI16(t, ctx, n, therm, tc.AttributeOccupiedHeatingSetpoint) == dm.NonNull[int16](2350)
	})
	lua.setFail(nil)
	// read-only in the Matter access profile: no Lua, the setpoint back
	before = len(lua.took())
	_ = write(thermRO, tc.ID, uint32(tc.AttributeOccupiedHeatingSetpoint), 2400, false)
	eventually(t, "read-only setpoint back", func() bool {
		return readI16(t, ctx, n, thermRO, tc.AttributeOccupiedHeatingSetpoint) == dm.NonNull[int16](2000)
	})
	if got := lua.took()[before:]; len(got) != 0 {
		t.Fatalf("a read-only thermostat reached vclu: %q", got)
	}

	// fan: speed 1 of 4 is 25 %; from vclu 3 is 75 %
	pct := func() dm.Nullable[uint8] { return readU8(t, ctx, n, fan, fc.ID, uint32(fc.AttributePercentSetting)) }
	if v := pct(); v != dm.NonNull[uint8](25) {
		t.Fatalf("fan at start %v", v)
	}
	s.NotifyStateChange(pathFan, 3, "fan")
	eventually(t, "75 %", func() bool { return pct() == dm.NonNull[uint8](75) })
	before = len(lua.took())
	if err := write(fan, fc.ID, uint32(fc.AttributePercentSetting), 100, true); err != nil {
		t.Fatal(err)
	}
	lua.tookAfter(t, before, pathFan+" mt.set(h, 4)")
	if err := write(fan, fc.ID, uint32(fc.AttributeFanMode), int64(fc.FanModeOff), true); err != nil {
		t.Fatal(err)
	}
	lua.tookAfter(t, before, pathFan+" mt.set(h, 0)")
	lua.setFail(errors.New("CLU busy"))
	_ = write(fan, fc.ID, uint32(fc.AttributeSpeedSetting), 2, true)
	eventually(t, "fan reverted", func() bool { return pct() == dm.NonNull[uint8](0) })
	lua.setFail(nil)

	// scene: On runs it, then it shows off
	before = len(lua.took())
	if err := n.On(ctx, scene); err != nil {
		t.Fatal(err)
	}
	lua.tookAfter(t, before, pathScene+" mt.scene(h)")
	eventually(t, "scene back off", func() bool { on, err := n.OnOff(ctx, scene); return err == nil && !on })
	if err := n.Off(ctx, scene); err != nil {
		t.Fatal(err)
	}
	if got := lua.took()[before:]; len(got) != 1 {
		t.Fatalf("Off ran the scene: %q", got)
	}
}

// A start never drives a cover, a thermostat, a fan or a scene: the library keeps what Matter
// saw last, but on a bridge the object's own state stands. Endpoints stay with the path, also
// when a cover gains slats and is built again.
func TestNewTypesStartDrivesNothing(t *testing.T) {
	dir := enabledDir(t)
	lua := &fakeLua{objs: newTypes()}
	s := newTestServer(t, dir, lua)
	eps := map[string]uint16{}
	for _, o := range newTypes() {
		if eps[o.Path] = s.endpointOf(o.Path); eps[o.Path] == 0 {
			t.Fatalf("%s not on the bridge", o.Path)
		}
	}
	// stored in Matter: other states than the objects will have at the next start
	s.NotifyState(pathCover, `{"hasPosition":true,"position":90,"movement":0,"hasTilt":true,"tilt":0}`)
	s.NotifyState(pathTherm, `{"climate":{"min":10,"max":28,"active":"heat","mode":"off","current":20,"target":26}}`)
	s.NotifyStateChange(pathFan, 4, "fan")
	eventually(t, "stored", func() bool {
		var ok bool
		_ = s.with(func(r *running) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			d := r.devices[pathCover]
			ok = d != nil && d.known && d.last == 90
			return nil
		})
		return ok
	})
	s.Stop()

	objs := newTypes()
	objs[0].HasTilt, objs[0].Tilt = false, nil // the slats went: the same endpoint, built again
	lua.set(objs...)
	s = newTestServer(t, dir, lua)
	for path, ep := range eps {
		if got := s.endpointOf(path); got != ep {
			t.Errorf("%s moved from %d to %d", path, ep, got)
		}
	}
	lua.set(newTypes()...)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if d := s.device(pathCover); s.endpointOf(pathCover) != eps[pathCover] || d == nil || !d.obj.HasTilt {
		t.Errorf("the cover with slats again on %d, was %d", s.endpointOf(pathCover), eps[pathCover])
	}
	s.Stop()
	if got := lua.took(); len(got) != 0 {
		t.Fatalf("a start sent %q", got)
	}
}

// A scene shows Off after it ran, also when a later run fails: Off is reported after the
// library took the command's outcome, so a failure reverts to Off, not On.
func TestSceneOffAfterFailure(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	lua := &fakeLua{objs: []ExposedObject{{Path: pathScene, Type: "scene", Name: "Wieczór"}}}
	s := newTestServer(t, enabledDir(t), lua)
	n := commission(t, s, newController(t, storage.NewMemory()))
	ctx := ctx10(t)
	scene := s.endpointOf(pathScene)
	off := func() bool { on, err := n.OnOff(ctx, scene); return err == nil && !on }
	if err := n.On(ctx, scene); err != nil {
		t.Fatal(err)
	}
	eventually(t, "off after a run", off)
	lua.setFail(errors.New("CLU busy"))
	if err := n.On(ctx, scene); err == nil {
		t.Fatal("a failed scene answered success")
	}
	eventually(t, "off after a failed run", off)
	time.Sleep(200 * time.Millisecond)
	if !off() {
		t.Fatal("the scene went back on after a failed run")
	}
}
