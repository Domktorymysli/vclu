package matter

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Domktorymysli/vclu-loom/behaviors/colorcontrol"
	"github.com/Domktorymysli/vclu-loom/behaviors/fancontrol"
	"github.com/Domktorymysli/vclu-loom/behaviors/windowcovering"
	"github.com/Domktorymysli/vclu-loom/bridge"
	cc "github.com/Domktorymysli/vclu-loom/clusters/colorcontrol"
	tc "github.com/Domktorymysli/vclu-loom/clusters/thermostat"
	"github.com/Domktorymysli/vclu-loom/devices"
	"github.com/Domktorymysli/vclu-loom/dm"
	"github.com/Domktorymysli/vclu-loom/endpoint"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
)

// ExposedObject is what ExposedObjects:toJSON gives for one object (the fields Matter uses).
type ExposedObject struct {
	Path     string   `json:"path"`
	Type     string   `json:"type"`
	Name     string   `json:"name"`
	Area     string   `json:"area"`
	Value    any      `json:"value"`
	Readonly bool     `json:"readonly"`
	Satel    bool     `json:"satel,omitempty"`
	Guarded  bool     `json:"guarded,omitempty"` // each command needs a PIN or a confirmation
	Dimmable bool     `json:"dimmable,omitempty"`
	HasColor bool     `json:"hasColor,omitempty"` // an RGB light (RemoteRGBLight)
	Color    *RGB     `json:"color,omitempty"`    // its colour, brightest channel 255; nil until reported
	Kinds    []string `json:"kinds,omitempty"`
	// covers: position 0 = closed .. 100 = open, movement 0 stopped, 1 up, 2 down; slats in
	// degrees, 0 = open .. 90 = closed
	HasPos   bool     `json:"hasPosition,omitempty"`
	Position *float64 `json:"position,omitempty"`
	Movement *float64 `json:"movement,omitempty"`
	HasTilt  bool     `json:"hasTilt,omitempty"`
	Tilt     *float64 `json:"tilt,omitempty"`
	Climate  *Climate `json:"climate,omitempty"` // a thermostat exposed as climate

	// Available false: its CLU does not answer, the value is not known now
	Available *bool `json:"available,omitempty"`

	access accesscontrol.AccessLevel // the Matter access profile's level, set by fetchExposed
}

// RGB is a colour light's colour as toJSON gives it (0..255).
type RGB struct {
	R int `json:"r"`
	G int `json:"g"`
	B int `json:"b"`
}

// hueSat is the colour as Matter's hue and saturation (0..254); false for black.
func (c *RGB) hueSat() (hue, sat uint8, ok bool) {
	if c == nil {
		return 0, 0, false
	}
	ch := func(v int) uint8 { return uint8(min(max(v, 0), 255)) }
	r, g, b := ch(c.R), ch(c.G), ch(c.B)
	if max(r, g, b) == 0 {
		return 0, 0, false
	}
	hue, sat, _ = colorcontrol.FromRGB(r, g, b)
	return hue, sat, true
}

// Climate is a thermostat as ExposedObjects._climateJSON gives it (°C).
type Climate struct {
	Min     float64  `json:"min"`
	Max     float64  `json:"max"`
	Active  string   `json:"active"` // heat or cool: the mode when on
	Mode    string   `json:"mode"`   // off, heat or cool; empty until reported
	Current *float64 `json:"current"`
	Target  *float64 `json:"target"`
}

// kind is the Matter device type an object becomes.
type kind string

const (
	kindNone        kind = ""
	kindOnOffLight  kind = "onoff_light"
	kindDimmable    kind = "dimmable_light"
	kindColor       kind = "color_light" // Extended Color Light
	kindPlug        kind = "plug"
	kindTemperature kind = "temperature"
	kindHumidity    kind = "humidity"
	kindIlluminance kind = "light_sensor"
	kindContact     kind = "contact"
	kindOccupancy   kind = "occupancy"
	kindButton      kind = "button"
	kindCover       kind = "window_covering"
	kindThermostat  kind = "thermostat"
	kindFan         kind = "fan"
	kindScene       kind = "scene" // an on/off plug that runs the scene and goes back off
)

// kindOf maps an exposed type as pkg/homekit/accessory_factory.go does. A thermostat needs
// getTarget and setSetpoint; it heats or cools (getDirection), as in HomeKit.
func kindOf(o ExposedObject) kind {
	switch o.Type {
	case "switch":
		return kindPlug
	case "light", "dimmer":
		switch {
		case o.HasColor:
			return kindColor
		case o.Dimmable:
			return kindDimmable
		}
		return kindOnOffLight
	case "temperature":
		return kindTemperature
	case "humidity":
		return kindHumidity
	case "illuminance":
		return kindIlluminance
	case "binary_sensor":
		return kindContact
	case "sensor", "motion", "occupancy":
		return kindOccupancy
	case "click":
		return kindButton
	case "cover":
		return kindCover
	case "climate":
		if o.Climate != nil {
			return kindThermostat
		}
	case "fan":
		return kindFan
	case "scene":
		return kindScene
	}
	return kindNone
}

// variant is what else fixes the device's clusters: a rebuild when it changes.
func (o ExposedObject) variant() string {
	switch {
	case o.Type == "cover" && o.HasTilt:
		return "tilt"
	case o.Climate != nil:
		lo, hi := climateLimits(*o.Climate)
		if o.Climate.cools() {
			return fmt.Sprintf("%d..%d cool", lo, hi)
		}
		return fmt.Sprintf("%d..%d", lo, hi)
	}
	return ""
}

// readonly: Satel stays read-only here, as in HomeKit; so does what the access profile makes
// so, and a device guarded by a PIN or a confirmation (Matter cannot ask for either).
func (o ExposedObject) readonly() bool { return o.readonlyBy() != "" }

// readonlyBy says why an object is read-only: "code" (expose), "satel", "guard", "profile" or "".
func (o ExposedObject) readonlyBy() string {
	switch {
	case o.Readonly:
		return "code"
	case o.Satel:
		return "satel"
	case o.Guarded:
		return "guard"
	case o.access == accesscontrol.AccessReadonly:
		return "profile"
	}
	return ""
}

// available: false while the object's CLU does not answer.
func (o ExposedObject) available() bool { return o.Available == nil || *o.Available }

// knownState: vclu knows the object's state, so Matter may show it; otherwise the device is
// unreachable (the ecosystems show no response, commands fail): unknown is not off.
func knownState(k kind, o ExposedObject) bool {
	if !o.available() {
		return false
	}
	switch k {
	case kindButton, kindScene:
		return true
	case kindCover: // a roller without a position has only its movement
		return o.Position != nil || (!o.HasPos && o.Movement != nil)
	case kindThermostat:
		return o.Climate != nil && o.Climate.Mode != ""
	}
	v, ok := value(o.Value)
	return ok && (k != kindPlug || v >= 0)
}

// hidden: the access profile keeps the object out of Matter.
func (o ExposedObject) hidden() bool { return o.access == accesscontrol.AccessHidden }

// displayName is the room and the name, as in HomeKit, cut to NodeLabel's 32 bytes.
func (o ExposedObject) displayName() string {
	name := o.Name
	if name == "" {
		name = o.Path
	}
	if o.Area != "" && o.Name != "" {
		name = o.Area + " " + o.Name
	}
	return cut(name, 32)
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return strings.TrimSpace(s)
}

// uniqueID is the bridge key of a path: the path itself, or its hash past the library's 64 bytes.
// The library turns it into an HMAC before an ecosystem sees it.
func uniqueID(path string) string {
	if len(path) <= bridge.MaxUniqueID {
		return path
	}
	h := sha256.Sum256([]byte(path))
	return "h-" + hex.EncodeToString(h[:20])
}

// value reads a number from the JSON value (bool true is 1); false when unknown.
func value(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// device is an exposed object on its bridged endpoint. path, kind, ep, e, bd and the funcs
// never change; obj is syncDevices' (syncMu); last, known and reachable are under running.mu.
type device struct {
	path   string
	obj    ExposedObject
	kind   kind
	ep     uint16
	e      *endpoint.Endpoint
	bd     *bridge.Bridged
	report func(v float64) error // a state from vclu
	click  func(code int) error  // a click: 0 single, 1 double, 2 long
	// state takes a cover's, a thermostat's or a colour light's whole state; it returns the
	// value the Matter page shows (the position, the temperature). Called by one goroutine at a time.
	state     func(st ExposedObject) (shown float64, known bool, err error)
	last      float64
	known     bool
	reachable bool
}

// errReadOnly and errHidden answer a command vclu refuses; the library reverts the attribute.
var (
	errReadOnly = errors.New("read-only in vclu")
	errHidden   = errors.New("hidden from Matter in vclu")
)

// toLevel and toPercent convert between vclu's brightness (0..1, percent in commands) and
// Matter's level 1..254.
func toLevel(v float64) uint8 {
	return uint8(math.Max(1, math.Min(254, math.Round(v*254))))
}

func toPercent(level uint8) int {
	return int(math.Max(1, math.Round(float64(level)*100/254)))
}

func clampf(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// toLift and fromLift convert vclu's cover position (0 closed .. 100 open, as in Grenton) and
// Matter's lift (percent100ths, 0 open .. 10000 closed).
func toLift(pos float64) uint16 { return uint16(math.Round((100 - clampf(pos, 0, 100)) * 100)) }

func fromLift(p uint16) int { return int(math.Round(100 - float64(min(p, 10000))/100)) }

// toTilt and fromTilt convert Grenton's slat angle (0 open .. 90 closed, degrees) and Matter's
// tilt (percent100ths, 0 open .. 10000 closed).
func toTilt(deg float64) uint16 { return uint16(math.Round(clampf(deg, 0, 90) * 10000 / 90)) }

func fromTilt(p uint16) int { return int(math.Round(float64(min(p, 10000)) * 90 / 10000)) }

// motion is a roller's movement (getState: 1 up, 2 down) as a Matter motion.
func motion(m float64) windowcovering.Motion {
	switch m {
	case 1:
		return windowcovering.Opening
	case 2:
		return windowcovering.Closing
	}
	return windowcovering.Stopped
}

// toCenti is °C in Matter's 0.01 °C.
func toCenti(c float64) int16 { return int16(math.Round(clampf(c, -273.15, 327.67) * 100)) }

func centiString(c int16) string { return strconv.FormatFloat(float64(c)/100, 'f', -1, 64) }

// cools: the thermostat cools when on (getDirection "cool"); otherwise it heats.
func (c Climate) cools() bool { return c.Active == "cool" }

// climateLimits are the expose min/max (default vclu's 5..35 °C) as the thermostat's absolute
// limits, heating or cooling.
func climateLimits(c Climate) (lo, hi int16) {
	lo, hi = toCenti(c.Min), toCenti(c.Max)
	if lo >= hi {
		lo, hi = 500, 3500
	}
	return lo, hi
}

// fanLevels: a fan's value is its speed 0..4 (off, then 25 % steps), as in HomeKit.
const fanLevels = 4

func fanPercent(v float64) uint8 { return uint8(clampf(math.Round(v), 0, fanLevels) * 100 / fanLevels) }

// fanLevel is the speed a setting asks for; MultiSpeed gives it, a percent rounds to it.
func fanLevel(set fancontrol.Setting) int {
	if sp, ok := set.Speed.Get(); ok {
		return int(min(sp, fanLevels))
	}
	p, _ := set.Percent.Get()
	return int(math.Round(float64(p) * fanLevels / 100))
}

// build makes the device's endpoint on env; run runs a command on the object (call is Lua
// using h and mt, lua/command.lua), refuses it when read-only, and returns when vclu executed it.
func build(env *endpoint.Env, o ExposedObject, k kind, run func(call string) error) (*device, *endpoint.Endpoint, error) {
	d := &device{path: o.Path, obj: o, kind: k}
	start, ok := value(o.Value)
	switch k {
	case kindPlug, kindOnOffLight:
		cfg := devices.OnOffConfig{On: ok && start > 0, SetOn: func(on bool) error {
			return run(fmt.Sprintf("mt.set(h, %d)", b2i(on)))
		}}
		var x *devices.OnOff
		if k == kindPlug {
			x = devices.NewOnOffPlugInUnit(env, cfg)
		} else {
			x = devices.NewOnOffLight(env, cfg)
		}
		d.report = func(v float64) error { return x.OnOff.Report(v > 0) }
		return d, x.Endpoint, nil
	case kindDimmable:
		cfg := devices.LightConfig{On: ok && start > 0, SetOn: lightOn(run), SetLevel: lightLevel(run)}
		if ok && start > 0 {
			cfg.Level = toLevel(start)
		}
		x := devices.NewDimmableLight(env, cfg)
		d.report = levelReport(x.OnOff, x.Level)
		return d, x.Endpoint, nil
	case kindColor:
		return buildColorLight(d, env, o, run)
	case kindTemperature, kindHumidity:
		newFn, lo, hi := devices.NewTemperatureSensor, int32(-4000), int32(12500)
		if k == kindHumidity {
			newFn, lo, hi = devices.NewHumiditySensor, 0, 10000
		}
		x, err := newFn(env, devices.SensorConfig{Min: dm.NonNull(lo), Max: dm.NonNull(hi)})
		if err != nil {
			return nil, nil, err
		}
		d.report = func(v float64) error {
			c := int32(math.Round(v * 100))
			if c < lo || c > hi {
				return x.Measurement.ReportUnknown()
			}
			return x.Measurement.Report(c)
		}
		return d, x.Endpoint, nil
	case kindIlluminance:
		x, err := devices.NewLightSensor(env, devices.LightSensorConfig{})
		if err != nil {
			return nil, nil, err
		}
		d.report = func(v float64) error {
			if v < 0 || math.IsInf(v, 0) {
				return x.Illuminance.ReportUnknown()
			}
			return x.Illuminance.ReportLux(v)
		}
		return d, x.Endpoint, nil
	case kindContact:
		x := devices.NewContactSensor(env, devices.SensorConfig{})
		d.report = func(v float64) error { return x.State.Report(v <= 0) } // vclu 1 is open, Matter true is closed
		return d, x.Endpoint, nil
	case kindOccupancy:
		x := devices.NewOccupancySensor(env, devices.SensorConfig{})
		d.report = func(v float64) error { return x.Occupancy.Report(v > 0) }
		return d, x.Endpoint, nil
	case kindButton:
		x, err := devices.NewGenericSwitch(env, devices.SensorConfig{})
		if err != nil {
			return nil, nil, err
		}
		d.click = func(code int) error {
			switch code {
			case 0:
				return x.Switch.Click(1)
			case 1:
				return x.Switch.Click(2)
			case 2:
				return x.Switch.LongPress()
			}
			return nil
		}
		return d, x.Endpoint, nil
	case kindCover:
		return buildCover(d, env, o, run)
	case kindThermostat:
		return buildThermostat(d, env, o, run)
	case kindFan:
		x := devices.NewFan(env, devices.FanConfig{SpeedMax: fanLevels, SetFan: func(set fancontrol.Setting) error {
			return run(fmt.Sprintf("mt.set(h, %d)", fanLevel(set)))
		}})
		d.report = func(v float64) error { return x.FanControl.Report(fanPercent(v)) }
		return d, x.Endpoint, nil
	case kindScene:
		var x *devices.OnOff
		// a scene has no state: back off after a run, as HomeKit's tile. Queued on the device's
		// Driver, so it is reported after the library took the run's outcome: Off is then the
		// confirmed value a failed run is reverted to.
		off := func() error {
			if env.Driver == nil {
				return x.OnOff.Report(false)
			}
			env.Driver.Send(fmt.Sprintf("%d/vclu-scene-off", env.Endpoint), func() { _ = x.OnOff.Report(false) })
			return nil
		}
		x = devices.NewOnOffPlugInUnit(env, devices.OnOffConfig{SetOn: func(on bool) error {
			if !on {
				return nil
			}
			if err := run("mt.scene(h)"); err != nil {
				return err
			}
			return off()
		}})
		d.report = func(float64) error { return off() }
		return d, x.Endpoint, nil
	}
	return nil, nil, fmt.Errorf("matter: %s (%s) has no Matter device", o.Path, o.Type)
}

// lightOn and lightLevel are a dimmable light's commands: on and off keep the last brightness,
// a level asked while off waits for the next on (lua/command.lua).
func lightOn(run func(string) error) func(bool) error {
	return func(on bool) error {
		if on {
			return run("mt.on(h)")
		}
		return run("mt.off(h)")
	}
}

func lightLevel(run func(string) error) func(uint8) error {
	return func(level uint8) error { return run(fmt.Sprintf("mt.level(h, %d)", toPercent(level))) }
}

// levelReport shows a light's brightness (0..1): on at its level, or off keeping the level.
func levelReport(on interface{ Report(bool) error }, level interface{ Report(uint8) error }) func(float64) error {
	return func(v float64) error {
		if v > 0 {
			if err := level.Report(toLevel(v)); err != nil {
				return err
			}
		}
		return on.Report(v > 0)
	}
}

// buildColorLight makes an Extended Color Light of an RGB light: on and level as a dimmable
// light, the colour at full brightness through setColor (mt.color); hue, saturation, xy and
// colour temperature all become RGB. Its state comes whole (value and colour, _matterState).
func buildColorLight(d *device, env *endpoint.Env, o ExposedObject, run func(string) error) (*device, *endpoint.Endpoint, error) {
	start, ok := value(o.Value)
	cfg := devices.ColorLightConfig{On: ok && start > 0, SetOn: lightOn(run), SetLevel: lightLevel(run),
		SetColor: func(c colorcontrol.Color) error {
			r, g, b := c.RGB()
			return run(fmt.Sprintf("mt.color(h, %d, %d, %d)", r, g, b))
		},
	}
	if ok && start > 0 {
		cfg.Level = toLevel(start)
	}
	if hue, sat, ok := o.Color.hueSat(); ok {
		cfg.Color = dm.Some(colorcontrol.Color{Mode: cc.ColorModeCurrentHueAndCurrentSaturation, Hue: hue, Saturation: sat})
	}
	x := devices.NewExtendedColorLight(env, cfg)
	d.report = levelReport(x.OnOff, x.Level)
	d.state = func(st ExposedObject) (float64, bool, error) {
		var errs []error
		if hue, sat, ok := st.Color.hueSat(); ok { // black or unknown: the colour stays
			errs = append(errs, x.Color.ReportHueSat(hue, sat))
		}
		v, ok := value(st.Value)
		if !ok {
			return 0, false, errors.Join(errs...)
		}
		return v, true, errors.Join(append(errs, d.report(v))...)
	}
	return d, x.Endpoint, nil
}

// buildCover makes a Window Covering: lift always, tilt with slats. A known movement is reported
// when it changes (a command's own motion stays until the CLU reports one); without one the
// cover is at rest wherever it is reported.
func buildCover(d *device, env *endpoint.Env, o ExposedObject, run func(string) error) (*device, *endpoint.Endpoint, error) {
	cfg := devices.WindowCoveringConfig{Tilt: o.HasTilt,
		GoToLift: func(p uint16) error { return run(fmt.Sprintf("mt.position(h, %d)", fromLift(p))) },
		Stop:     func() error { return run("mt.stop(h)") },
	}
	if o.HasTilt {
		cfg.GoToTilt = func(p uint16) error { return run(fmt.Sprintf("mt.tilt(h, %d)", fromTilt(p))) }
	}
	x, err := devices.NewWindowCovering(env, cfg)
	if err != nil {
		return nil, nil, err
	}
	c := x.Covering
	var lastMove, lastTilt *float64
	d.state = func(st ExposedObject) (float64, bool, error) {
		var errs []error
		if st.Position != nil {
			errs = append(errs, c.ReportLift(toLift(*st.Position)))
		}
		if st.Tilt != nil && o.HasTilt && (lastTilt == nil || *lastTilt != *st.Tilt) {
			t := *st.Tilt
			lastTilt = &t
			// Grenton reports the angle the slats stopped at: rounding may never meet the target
			errs = append(errs, c.ReportTilt(toTilt(t)), c.ReportTiltMotion(windowcovering.Stopped))
		}
		switch {
		case st.Movement == nil:
			errs = append(errs, c.ReportLiftMotion(windowcovering.Stopped))
		case lastMove == nil || *lastMove != *st.Movement:
			m := *st.Movement
			lastMove = &m
			errs = append(errs, c.ReportLiftMotion(motion(m)))
		}
		if st.Position == nil {
			return 0, false, errors.Join(errs...)
		}
		return *st.Position, true, errors.Join(errs...)
	}
	return d, x.Endpoint, nil
}

// buildThermostat makes a Thermostat that heats, or cools when getDirection says so (as in
// HomeKit; no vclu thermostat does both, so no Auto): limits from the expose min/max, the
// setpoint through setSetpoint, Off and Heat (or Cool) through the object's stop and start
// (lua/command.lua).
func buildThermostat(d *device, env *endpoint.Env, o ExposedObject, run func(string) error) (*device, *endpoint.Endpoint, error) {
	c := *o.Climate
	lo, hi := climateLimits(c)
	active := tc.SystemModeHeat
	if c.cools() {
		active = tc.SystemModeCool
	}
	target := func(v int16) error { return run("mt.target(h, " + centiString(v) + ")") }
	cfg := devices.ThermostatConfig{SystemMode: active,
		SetSystemMode: func(m tc.SystemModeEnum) error {
			switch m {
			case tc.SystemModeOff:
				return run("mt.active(h, false)")
			case active:
				return run("mt.active(h, true)")
			}
			return fmt.Errorf("system mode %d not served", m)
		},
	}
	if c.cools() {
		cfg.CoolingOnly, cfg.AbsMinCool, cfg.AbsMaxCool, cfg.SetCoolingSetpoint = true, lo, hi, target
	} else {
		cfg.AbsMinHeat, cfg.AbsMaxHeat, cfg.SetHeatingSetpoint = lo, hi, target
	}
	if c.Target != nil { // the defaults until something is stored; the state follows at once
		if sp := min(max(toCenti(*c.Target), lo), hi); c.cools() {
			cfg.CoolingSetpoint = sp
		} else {
			cfg.HeatingSetpoint = sp
		}
	}
	if c.Mode == "off" {
		cfg.SystemMode = tc.SystemModeOff
	}
	x, err := devices.NewThermostat(env, cfg)
	if err != nil {
		return nil, nil, err
	}
	th := x.Thermostat
	report := th.ReportHeatingSetpoint
	if c.cools() {
		report = th.ReportCoolingSetpoint
	}
	d.state = func(st ExposedObject) (float64, bool, error) {
		cl := st.Climate
		if cl == nil {
			return 0, false, nil
		}
		var errs []error
		if cl.Target != nil {
			errs = append(errs, report(toCenti(*cl.Target)))
		}
		switch cl.Mode {
		case "off":
			errs = append(errs, th.ReportSystemMode(tc.SystemModeOff))
		case "heat":
			errs = append(errs, th.ReportSystemMode(tc.SystemModeHeat))
		case "cool":
			errs = append(errs, th.ReportSystemMode(tc.SystemModeCool))
		}
		if cl.Current == nil { // no reading, or its CLU does not answer: not 0 °C
			return 0, false, errors.Join(append(errs, th.ReportLocalTemperatureUnknown())...)
		}
		return *cl.Current, true, errors.Join(append(errs, th.ReportLocalTemperature(toCenti(*cl.Current)))...)
	}
	return d, x.Endpoint, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
