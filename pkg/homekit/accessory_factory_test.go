package homekit

import (
	"math"
	"net/http/httptest"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/brutella/hap"
	"github.com/brutella/hap/accessory"
	"github.com/brutella/hap/characteristic"
)

type fakeLua struct{ json string }

func (f fakeLua) Execute(script string) (string, error) { return f.json, nil }

func findChar(a *accessory.A, typ string) *characteristic.C {
	for _, sv := range a.Ss {
		for _, c := range sv.Cs {
			if c.Type == typ {
				return c
			}
		}
	}
	return nil
}

func hasPerm(c *characteristic.C, p string) bool {
	for _, x := range c.Permissions {
		if x == p {
			return true
		}
	}
	return false
}

// The accessory name is prefixed with the room so accessories are distinguishable
// during Apple Home pairing (HomeKit has no per-accessory room hint).
func TestDisplayNameIncludesRoom(t *testing.T) {
	cases := []struct{ area, name, path, want string }{
		{"Salon", "Światło", "p", "Salon Światło"},
		{"Kuchnia", "Temperatura", "p", "Kuchnia Temperatura"},
		{"", "Światło", "p", "Światło"},
		{"", "", "clu.dou1", "clu.dou1"},
	}
	for _, c := range cases {
		o := ExposedObject{Area: c.area, Name: c.name, Path: c.path}
		if got := o.displayName(); got != c.want {
			t.Errorf("displayName(area=%q, name=%q) = %q, want %q", c.area, c.name, got, c.want)
		}
	}
}

// #3: a readonly accessory's control characteristic must drop PairedWrite so the
// Home app shows it as a read-only status tile instead of a (useless) toggle.
func TestReadonlyAccessoryDropsWritePerm(t *testing.T) {
	s := &Server{}
	obj := ExposedObject{Path: "t:sw", Name: "Pompa", Type: "switch", Value: float64(0)}

	ro := s.createExposedAccessory(obj, true)
	on := findChar(ro.Accessory, characteristic.TypeOn)
	if on == nil {
		t.Fatal("no On characteristic on switch accessory")
	}
	if hasPerm(on, characteristic.PermissionWrite) {
		t.Error("readonly switch On must NOT have PairedWrite")
	}
	if !hasPerm(on, characteristic.PermissionRead) {
		t.Error("readonly switch On must still be readable")
	}

	rw := s.createExposedAccessory(obj, false)
	on2 := findChar(rw.Accessory, characteristic.TypeOn)
	if !hasPerm(on2, characteristic.PermissionWrite) {
		t.Error("writable switch On must keep PairedWrite")
	}
}

// #2: a Hidden object must NOT become a HomeKit accessory, even when it was exposed
// with readonly=true (hidden is the stricter level, must win).
func TestHiddenWinsOverReadonly(t *testing.T) {
	mgr := accesscontrol.NewManager(t.TempDir())
	mgr.SetAccess(accesscontrol.IntegrationHomeKit, "t:hidden", accesscontrol.AccessHidden)

	objectsJSON := `[
		{"path":"t:hidden","type":"switch","name":"Piec","value":0,"readonly":true},
		{"path":"t:visible","type":"switch","name":"Lampa","value":0,"readonly":false}
	]`

	s := &Server{
		luaExecutor:   fakeLua{json: objectsJSON},
		accessManager: mgr,
		accessories:   make(map[string]*AccessoryWrapper),
	}
	objs, err := s.fetchExposed()
	if err != nil {
		t.Fatalf("fetchExposed: %v", err)
	}
	s.accessories = s.buildAccessories(objs)

	if _, ok := s.accessories["t:hidden"]; ok {
		t.Error("readonly+hidden object must NOT become an accessory")
	}
	if _, ok := s.accessories["t:visible"]; !ok {
		t.Error("non-hidden object must become an accessory")
	}
}

// expose(p, "occupancy") is an OccupancySensor (not a motion sensor), read-only, 1 = occupied.
func TestOccupancyAccessory(t *testing.T) {
	s := &Server{}
	w := s.createExposedAccessory(ExposedObject{Path: "room:lazienka", Type: "occupancy", Name: "Łazienka", Value: float64(1)}, true)
	if w == nil {
		t.Fatal("no accessory for occupancy")
	}
	c := findChar(w.Accessory, characteristic.TypeOccupancyDetected)
	if c == nil {
		t.Fatal("no OccupancyDetected characteristic")
	}
	if findChar(w.Accessory, characteristic.TypeMotionDetected) != nil {
		t.Error("occupancy must not be a motion sensor")
	}
	if hasPerm(c, characteristic.PermissionWrite) {
		t.Error("OccupancyDetected must be read-only")
	}
	if c.Value() != characteristic.OccupancyDetectedOccupancyDetected {
		t.Errorf("initial = %v, want detected", c.Value())
	}
	w.UpdateFunc(0)
	if c.Value() != characteristic.OccupancyDetectedOccupancyNotDetected {
		t.Errorf("after 0 = %v, want not detected", c.Value())
	}
}

// A switch whose value is negative (a GATE Alarm's zone reports -1 when its state is
// unknown) answers a read with "No Response", not off, until a known value comes.
func TestSwitchUnknownValueNoResponse(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest("GET", "/characteristics", nil)
	w := s.createExposedAccessory(ExposedObject{Path: "gate:zone", Name: "Strefa", Type: "switch", Value: float64(-1)}, true)
	on := findChar(w.Accessory, characteristic.TypeOn)
	if _, code := on.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
		t.Errorf("unknown at start: code %d", code)
	}
	w.UpdateFunc(1)
	if v, code := on.ValueRequest(req); code != 0 || v != true {
		t.Errorf("armed: %v, code %d", v, code)
	}
	w.UpdateFunc(-1)
	if _, code := on.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
		t.Errorf("unknown again: code %d", code)
	}
	w.UpdateFunc(0)
	if v, code := on.ValueRequest(req); code != 0 || v != false {
		t.Errorf("disarmed: %v, code %d", v, code)
	}
}

// A value vCLU does not know (nil, NaN from __go_homekit_notify, or its CLU offline) is
// "not responding", never hap's default off, 0, closed or 0 °C; a value clears it.
func TestNilValueNoResponse(t *testing.T) {
	req := httptest.NewRequest("GET", "/characteristics", nil)
	off := false
	cases := []struct {
		obj  ExposedObject
		char string
		set  float64
	}{
		{ExposedObject{Type: "switch"}, characteristic.TypeOn, 1},
		{ExposedObject{Type: "light"}, characteristic.TypeOn, 1},
		{ExposedObject{Type: "dimmer", Dimmable: true}, characteristic.TypeBrightness, 0.5},
		{ExposedObject{Type: "cover"}, characteristic.TypeCurrentPosition, 40},
		{ExposedObject{Type: "cover", HasPos: true}, characteristic.TypeCurrentPosition, 40},
		{ExposedObject{Type: "sensor"}, characteristic.TypeMotionDetected, 1},
		{ExposedObject{Type: "motion"}, characteristic.TypeMotionDetected, 0},
		{ExposedObject{Type: "occupancy"}, characteristic.TypeOccupancyDetected, 1},
		{ExposedObject{Type: "temperature"}, characteristic.TypeCurrentTemperature, -4.5},
		{ExposedObject{Type: "humidity"}, characteristic.TypeCurrentRelativeHumidity, 40},
		{ExposedObject{Type: "fan"}, characteristic.TypeActive, 2},
		{ExposedObject{Type: "illuminance"}, characteristic.TypeCurrentAmbientLightLevel, 300},
		{ExposedObject{Type: "binary_sensor"}, characteristic.TypeContactSensorState, 0},
		// a known value whose CLU does not answer
		{ExposedObject{Type: "switch", Value: float64(1), Available: &off}, characteristic.TypeOn, 0},
	}
	s := &Server{}
	for _, c := range cases {
		c.obj.Path, c.obj.Name = "p", "P"
		w := s.createExposedAccessory(c.obj, false)
		ch := findChar(w.Accessory, c.char)
		if _, code := ch.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
			t.Errorf("%s: unknown at start answers %d", c.obj.Type, code)
		}
		w.UpdateFunc(c.set)
		if _, code := ch.ValueRequest(req); code != 0 {
			t.Errorf("%s: after %v answers %d", c.obj.Type, c.set, code)
		}
		w.UpdateFunc(math.NaN())
		if _, code := ch.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
			t.Errorf("%s: unknown again answers %d", c.obj.Type, code)
		}
	}

	// a thermostat: unknown while its temperature is
	w := s.createExposedAccessory(ExposedObject{Path: "th", Name: "T", Type: "climate",
		Climate: &ExposedClimate{Min: 5, Max: 30, Active: "heat"}}, false)
	cur := findChar(w.Accessory, characteristic.TypeCurrentTemperature)
	if _, code := cur.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
		t.Errorf("climate: unknown at start answers %d", code)
	}
	temp := 21.5
	w.ClimateFunc(ExposedClimate{Min: 5, Max: 30, Active: "heat", Current: &temp})
	if v, code := cur.ValueRequest(req); code != 0 || v != 21.5 {
		t.Errorf("climate: %v, code %d", v, code)
	}
	w.ClimateFunc(ExposedClimate{Min: 5, Max: 30, Active: "heat"})
	if _, code := cur.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
		t.Errorf("climate: unknown again answers %d", code)
	}
	// its target alone is known; its CLU not answering makes all of it unknown
	target, mode := findChar(w.Accessory, characteristic.TypeTargetTemperature), findChar(w.Accessory, characteristic.TypeTargetHeatingCoolingState)
	point := 22.0
	w.ClimateFunc(ExposedClimate{Min: 5, Max: 30, Active: "heat", Mode: "heat", Target: &point})
	if v, code := target.ValueRequest(req); code != 0 || v != 22.0 {
		t.Errorf("climate target: %v, code %d", v, code)
	}
	w.ClimateFunc(ExposedClimate{Min: 5, Max: 30, Active: "heat", Mode: "heat", Target: &point, Available: &off})
	for _, c := range []*characteristic.C{target, mode} {
		if _, code := c.ValueRequest(req); code != hap.JsonStatusServiceCommunicationFailure {
			t.Errorf("climate, CLU down: %s answers %d", c.Type, code)
		}
	}

	// a roller without a position is known by its movement
	w = s.createExposedAccessory(ExposedObject{Path: "r", Name: "R", Type: "cover", HasPos: true, Value: float64(0)}, false)
	if _, code := findChar(w.Accessory, characteristic.TypeCurrentPosition).ValueRequest(req); code != 0 {
		t.Errorf("roller without position answers %d", code)
	}
}

// An analog input or a module's supply voltage (AnalogIN, "voltage") has no HomeKit accessory:
// not a motion sensor as before #463. A DIN ("sensor") still is one.
func TestVoltageNoAccessory(t *testing.T) {
	s := &Server{}
	if w := s.createExposedAccessory(ExposedObject{Path: "CLU212345678.POW0001", Type: "voltage", Name: "Zasilanie", Value: float64(24)}, true); w != nil {
		t.Errorf("voltage became an accessory: %s", w.Type)
	}
	w := s.createExposedAccessory(ExposedObject{Path: "CLU212345678.DIN0001", Type: "sensor", Name: "Wejście", Value: float64(1)}, true)
	if w == nil || findChar(w.Accessory, characteristic.TypeMotionDetected) == nil {
		t.Error("a DIN is no longer a motion sensor")
	}
}
