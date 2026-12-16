package matter

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/Domktorymysli/vclu-loom/bridge"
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
	Dimmable bool     `json:"dimmable,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`

	access accesscontrol.AccessLevel // the Matter access profile's level, set by fetchExposed
}

// kind is the Matter device type an object becomes.
type kind string

const (
	kindNone        kind = ""
	kindOnOffLight  kind = "onoff_light"
	kindDimmable    kind = "dimmable_light"
	kindPlug        kind = "plug"
	kindTemperature kind = "temperature"
	kindHumidity    kind = "humidity"
	kindContact     kind = "contact"
	kindOccupancy   kind = "occupancy"
	kindButton      kind = "button"
)

// kindOf maps an exposed type as pkg/homekit/accessory_factory.go does; covers, thermostats,
// fans and scenes have no device in the library yet and stay out.
func kindOf(o ExposedObject) kind {
	switch o.Type {
	case "switch":
		return kindPlug
	case "light", "dimmer":
		if o.Dimmable {
			return kindDimmable
		}
		return kindOnOffLight
	case "temperature":
		return kindTemperature
	case "humidity":
		return kindHumidity
	case "binary_sensor":
		return kindContact
	case "sensor", "motion", "occupancy":
		return kindOccupancy
	case "click":
		return kindButton
	}
	return kindNone
}

// readonly: Satel stays read-only here, as in HomeKit; so does what the access profile makes so.
func (o ExposedObject) readonly() bool { return o.readonlyBy() != "" }

// readonlyBy says why an object is read-only: "code" (expose), "satel", "profile" or "".
func (o ExposedObject) readonlyBy() string {
	switch {
	case o.Readonly:
		return "code"
	case o.Satel:
		return "satel"
	case o.access == accesscontrol.AccessReadonly:
		return "profile"
	}
	return ""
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

// device is an exposed object on its bridged endpoint.
type device struct {
	obj    ExposedObject
	kind   kind
	ep     uint16
	e      *endpoint.Endpoint
	report func(v float64) error // a state from vclu
	click  func(code int) error  // a click: 0 single, 1 double, 2 long
	last   float64
	known  bool
	armed  atomic.Bool // outputs reach vclu (see buildDevice)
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

// build makes the device's endpoint on env; cmd runs a command on the object (call is Lua
// using h and mt, lua/command.lua) and returns when vclu executed it.
func build(env *endpoint.Env, o ExposedObject, k kind, cmd func(call string) error) (*device, *endpoint.Endpoint, error) {
	d, e, err := buildDevice(env, o, k, cmd)
	if err == nil {
		d.armed.Store(true) // before the endpoint is added: no command can come earlier
	}
	return d, e, err
}

func buildDevice(env *endpoint.Env, o ExposedObject, k kind, cmd func(call string) error) (*device, *endpoint.Endpoint, error) {
	d := &device{obj: o, kind: k}
	// The library drives each output with its stored value when the servers are made (a lamp
	// at power-up); a bridge must not: the CLU's state stands and is reported after Add. Until
	// armed, outputs run here, inline, and do nothing; then on their own goroutine.
	env.Driver = endpoint.NewDriver(func(f func()) {
		if d.armed.Load() {
			go f()
		} else {
			f()
		}
	})
	ro := o.readonly()
	run := func(call string) error {
		if !d.armed.Load() {
			return nil
		}
		if ro {
			return errReadOnly
		}
		return cmd(call)
	}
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
		cfg := devices.LightConfig{On: ok && start > 0,
			SetOn: func(on bool) error {
				if on {
					return run("mt.on(h)")
				}
				return run("mt.off(h)")
			},
			SetLevel: func(level uint8) error { return run(fmt.Sprintf("mt.level(h, %d)", toPercent(level))) },
		}
		if ok && start > 0 {
			cfg.Level = toLevel(start)
		}
		x := devices.NewDimmableLight(env, cfg)
		d.report = func(v float64) error {
			if v > 0 {
				if err := x.Level.Report(toLevel(v)); err != nil {
					return err
				}
			}
			return x.OnOff.Report(v > 0)
		}
		return d, x.Endpoint, nil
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
	}
	return nil, nil, fmt.Errorf("matter: %s (%s) has no Matter device", o.Path, o.Type)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
