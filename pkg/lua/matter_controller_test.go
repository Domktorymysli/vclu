package lua

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// fakeMatterCtl is the controller as Lua sees it: a device list, an event queue, the commands.
type fakeMatterCtl struct {
	mu     sync.Mutex
	list   string
	events []string
	cmds   []string
	fail   bool
}

func (f *fakeMatterCtl) bridge() MatterControllerBridge {
	return MatterControllerBridge{
		Devices: func() string { f.mu.Lock(); defer f.mu.Unlock(); return f.list },
		Poll: func() (string, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.events) == 0 {
				return "", false
			}
			e := f.events[0]
			f.events = f.events[1:]
			return e, true
		},
		Command: func(id, key, op string, args ...float64) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.fail {
				return fmt.Errorf("busy")
			}
			f.cmds = append(f.cmds, strings.TrimSpace(fmt.Sprintf("%s/%s %s %v", id, key, op, args)))
			return nil
		},
	}
}

func (f *fakeMatterCtl) push(ev ...string) {
	f.mu.Lock()
	f.events = append(f.events, ev...)
	f.mu.Unlock()
}

func (f *fakeMatterCtl) took() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := strings.Join(f.cmds, "; ")
	f.cmds = nil
	return s
}

const matterDeviceList = `[{"id":"gniazdko_salon","name":"Gniazdko ]] salon","area":"Salon","vendor":"Shelly","online":true,
 "functions":[{"key":"","kind":"switch","endpoint":1,"path":"matter.gniazdko_salon","value":0},
  {"key":"power","kind":"power","endpoint":1,"path":"matter.gniazdko_salon.power","value":12.5},
  {"key":"energy","kind":"energy","endpoint":1,"path":"matter.gniazdko_salon.energy","value":null}]},
 {"id":"lampa","name":"Lampa","online":false,
 "functions":[{"key":"","kind":"dimmer","endpoint":1,"path":"matter.lampa","value":0,"color":true},
  {"key":"contact","kind":"contact","endpoint":2,"path":"matter.lampa.contact","value":1},
  {"key":"bad","kind":"switch","endpoint":3,"path":"CLU212345678.DOU0001","value":1}]}]`

// Paired Matter devices are registry objects: switched from Lua (the command queued, the
// value shown at once), updated by the device's reports, back to the device's value after a
// failed command, unavailable while the device does not answer, exposed by exposeRegistry with
// the device's name and area, and made again after a reload.
func TestMatterDevicesObjects(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if out := luaOut(t, engine, `return tostring(Matter.device("gniazdko_salon"))`); out != "nil" {
		t.Fatalf("a device without the controller: %q", out)
	}
	f := &fakeMatterCtl{list: matterDeviceList}
	engine.SetMatterController(f.bridge())

	out := luaOut(t, engine, `
		local p = Matter.device("gniazdko_salon")
		local w = Matter.device("gniazdko_salon.power")
		return string.format("%s %s %s %s %s %s", tostring(p:getValue()), tostring(w:getValue()),
			tostring(Matter.device("gniazdko_salon.energy"):getValue()), p._name,
			tostring(_registry["matter.gniazdko_salon"] == p), tostring(_registry["CLU212345678.DOU0001"]))`)
	if out != "0 12.5 nil Gniazdko ]] salon true nil" {
		t.Fatalf("objects: %q", out)
	}
	if _, err := engine.Execute(`Matter.device("")`); err == nil {
		t.Fatal("an empty id accepted")
	}

	// a command: queued, shown at once
	luaOK(t, engine, `Matter.device("gniazdko_salon"):switchOn()`)
	if got := f.took(); got != "gniazdko_salon/ on []" {
		t.Fatalf("commands %q", got)
	}
	if out := luaOut(t, engine, `return tostring(Matter.device("gniazdko_salon"):getValue())`); out != "1" {
		t.Fatalf("after switchOn %q", out)
	}
	// it failed on the device: the last reported value again
	f.push(`{"type":"result","id":"gniazdko_salon","key":"","op":"on","ok":false,"error":"timeout"}`)
	if out := luaOut(t, engine, `MatterDevices.pollEvents() return tostring(Matter.device("gniazdko_salon"):getValue())`); out != "0" {
		t.Fatalf("after a failed command %q", out)
	}
	// a wall press and a reading, with onChange
	luaOK(t, engine, `_seen = {} Matter.device("gniazdko_salon"):onChange(function(v) table.insert(_seen, v) end)`)
	f.push(`{"type":"state","id":"gniazdko_salon","key":"","value":1,"known":true}`,
		`{"type":"state","id":"gniazdko_salon","key":"power","value":40.25,"known":true}`,
		`{"type":"state","id":"gniazdko_salon","key":"energy","known":false}`)
	if out := luaOut(t, engine, `MatterDevices.pollEvents()
		return table.concat(_seen, ",") .. " " .. tostring(Matter.device("gniazdko_salon.power"):getValue())`); out != "1 40.25" {
		t.Fatalf("reports %q", out)
	}

	// a write through the expose handle (HomeKit, Home Assistant, dashboards) is a command too
	luaOK(t, engine, `local h = expose(Matter.device("gniazdko_salon"), "switch", { path = "t:plug" }) h:setValue(0)`)
	if got := f.took(); got != "gniazdko_salon/ off []" {
		t.Fatalf("a write through the handle sent %q", got)
	}
	luaOK(t, engine, `ExposedObjects:get("t:plug"):unexpose()`)

	// a dimmer: level, colour; a sensor has no commands
	luaOK(t, engine, `local l = Matter.device("lampa") l:setValue(0.4) l:setHueSaturation(120, 0.5) l:switchOff()`)
	if got := f.took(); got != "lampa/ level [0.4]; lampa/ hs [120 0.5]; lampa/ off []" {
		t.Fatalf("dimmer commands %q", got)
	}
	if out := luaOut(t, engine, `return tostring(Matter.device("lampa.contact").switchOn)`); out != "nil" {
		t.Fatalf("a contact has switchOn: %q", out)
	}

	// exposed with the device's name and area; offline is unavailable
	luaOK(t, engine, `exposeRegistry()`)
	out = luaOut(t, engine, `
		local h = ExposedObjects:get("matter.gniazdko_salon")
		local w = ExposedObjects:get("matter.gniazdko_salon.power")
		local c = ExposedObjects:get("matter.lampa.contact")
		return string.format("%s %s %s %s %s %s %s", h.type, tostring(h.options.name), tostring(h.options.area), w.type,
			c.type, tostring(h:isAvailable()), tostring(ExposedObjects:get("matter.lampa"):isAvailable()))`)
	if out != "switch Gniazdko ]] salon Salon power binary_sensor true false" {
		t.Fatalf("exposed %q", out)
	}
	luaOK(t, engine, `_av = {} StateBus:getShared():on("availability_changed", function(d) table.insert(_av, d.clu .. "=" .. tostring(d.available)) end)`)
	f.push(`{"type":"online","id":"gniazdko_salon","online":false}`, `{"type":"online","id":"lampa","online":true}`)
	out = luaOut(t, engine, `MatterDevices.pollEvents()
		return table.concat(_av, ",") .. " " .. tostring(ExposedObjects:get("matter.gniazdko_salon.power"):isAvailable()) ..
			" " .. tostring(ExposedObjects:get("matter.lampa"):isAvailable())`)
	if out != "matter.gniazdko_salon=false,matter.lampa=true false true" {
		t.Fatalf("online %q", out)
	}

	// renamed on the page
	f.push(`{"type":"meta","id":"gniazdko_salon","name":"Kontakt","area":"Kuchnia"}`)
	out = luaOut(t, engine, `MatterDevices.pollEvents() local h = ExposedObjects:get("matter.gniazdko_salon.power")
		return h.options.name .. "/" .. h.options.area`)
	if out != "Kontakt moc/Kuchnia" {
		t.Fatalf("renamed %q", out)
	}

	// a command the controller refuses changes nothing
	f.mu.Lock()
	f.fail = true
	f.mu.Unlock()
	if out := luaOut(t, engine, `local p = Matter.device("gniazdko_salon") local v = p:getValue() p:toggle()
		return tostring(p:getValue() == v)`); out != "true" {
		t.Fatalf("a refused command changed the value: %q", out)
	}

	// a reload makes them again
	if err := engine.Reinitialize("CLU"); err != nil {
		t.Fatal(err)
	}
	if out := luaOut(t, engine, `return tostring(Matter.device("lampa") ~= nil) .. tostring(_registry["matter.lampa.contact"] ~= nil)`); out != "truetrue" {
		t.Fatalf("after a reload %q", out)
	}
}

// The objects describe themselves for the sandbox, which makes them again with no controller.
func TestMatterDevicesDescriptor(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	f := &fakeMatterCtl{list: matterDeviceList}
	engine.SetMatterController(f.bridge())
	out := luaOut(t, engine, `
		local d = Matter.device("gniazdko_salon"):describe()
		local o = MatterDevices.fromDescriptor({ kind = d.kind, state = 1, config = d.config })
		return string.format("%s %s %s %s", d.kind, o._registryPath, tostring(o:getValue()), o:_getExposeType())`)
	if out != "matter matter.gniazdko_salon 1 switch" {
		t.Fatalf("%q", out)
	}
	if _, err := engine.Execute(`MatterDevices.fromDescriptor({ kind = "matter", config = { id = "x", key = "", kind = "os.exit" } })`); err == nil {
		t.Fatal("an unknown kind accepted")
	}
}
