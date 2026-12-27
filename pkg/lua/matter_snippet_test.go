package lua

import (
	"strings"
	"testing"

	mc "github.com/Domktorymysli/vclu/pkg/matter/controller"
)

// snippetDevices are the device list as Lua sees it, one device of each kind the controller makes.
const snippetDevices = `[
 {"id":"shelly_plug_m_gen3","name":"Gniazdko \"100%\" biurko","area":"Biuro","online":true,"functions":[
  {"key":"","kind":"switch","endpoint":1,"path":"matter.shelly_plug_m_gen3","value":1},
  {"key":"power","kind":"power","endpoint":1,"path":"matter.shelly_plug_m_gen3.power","value":40},
  {"key":"energy","kind":"energy","endpoint":1,"path":"matter.shelly_plug_m_gen3.energy","value":1.5}]},
 {"id":"lampa","name":"Lampa","online":true,"functions":[{"key":"","kind":"dimmer","endpoint":1,"path":"matter.lampa","value":0.5}]},
 {"id":"zarowka","name":"Żarówka","online":true,"functions":[{"key":"","kind":"light","endpoint":1,"path":"matter.zarowka","value":0}]},
 {"id":"okno","name":"Okno","online":true,"functions":[{"key":"","kind":"contact","endpoint":1,"path":"matter.okno","value":1}]},
 {"id":"ruch","name":"Ruch","online":true,"functions":[{"key":"","kind":"motion","endpoint":1,"path":"matter.ruch","value":0}]},
 {"id":"termometr","name":"Termometr","online":true,"functions":[
  {"key":"","kind":"temperature","endpoint":1,"path":"matter.termometr","value":21.5},
  {"key":"humidity","kind":"humidity","endpoint":2,"path":"matter.termometr.humidity","value":40}]}]`

func snippetDevice(id, name, area string, kinds ...string) mc.DeviceStatus {
	d := mc.DeviceStatus{Device: mc.Device{ID: id, Name: name, Area: area}}
	for i, k := range kinds {
		key := ""
		if i > 0 {
			key = k
		}
		d.Functions = append(d.Functions, mc.Function{Key: key, Kind: k, Endpoint: 1})
	}
	return d
}

// The Lua snippet of the Matter page runs as it is: real objects and methods, its dashboard
// shows the values, its tiles and its reaction send the device's commands.
func TestMatterLuaSnippet(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	f := &fakeMatterCtl{list: snippetDevices}
	engine.SetMatterController(f.bridge())

	plug := mc.LuaSnippet(snippetDevice("shelly_plug_m_gen3", `Gniazdko "100%" biurko`, "Biuro", mc.KindSwitch, mc.KindPower, mc.KindEnergy))
	for _, want := range []string{`Matter.device("shelly_plug_m_gen3.power")`, `power:onChange(`, `dev:switchOff()`,
		`Dashboard.new("matter_shelly_plug_m_gen3")`, `:toggle("dev"`, `:status("power"`, `:status("energy"`} {
		if !strings.Contains(plug, want) {
			t.Errorf("snippet lacks %s:\n%s", want, plug)
		}
	}
	if n := strings.Count(plug, "\n"); n < 8 || n > 22 {
		t.Errorf("snippet has %d lines", n)
	}
	luaOK(t, engine, plug)
	vals := luaOut(t, engine, `return Dashboard.API.getValues("matter_shelly_plug_m_gen3")`)
	for _, want := range []string{`"power":{`, `40`, `1.5`} {
		if !strings.Contains(vals, want) {
			t.Errorf("dashboard values lack %s: %s", want, vals)
		}
	}
	// the power drops: the device finished, the plug goes off
	f.push(`{"type":"state","id":"shelly_plug_m_gen3","key":"power","value":2,"known":true}`)
	luaOK(t, engine, `MatterDevices.pollEvents()`)
	if got := f.took(); got != "shelly_plug_m_gen3/ off []" {
		t.Errorf("after the power drop: %q", got)
	}
	if out := luaOut(t, engine, `return Dashboard.API.executeAction("matter_shelly_plug_m_gen3", "dev", "toggle", true)`); !strings.Contains(out, "success") {
		t.Errorf("toggle: %s", out)
	}
	if got := f.took(); got != "shelly_plug_m_gen3/ on []" {
		t.Errorf("toggle sent %q", got)
	}

	lamp := mc.LuaSnippet(snippetDevice("lampa", "Lampa", "", mc.KindDimmer))
	luaOK(t, engine, lamp)
	if out := luaOut(t, engine, `return Dashboard.API.executeAction("matter_lampa", "dev", "set", 40)`); !strings.Contains(out, "success") {
		t.Errorf("dimmer: %s", out)
	}
	if got := f.took(); got != "lampa/ level [0.4]" {
		t.Errorf("dimmer sent %q", got)
	}

	for _, d := range []mc.DeviceStatus{
		snippetDevice("zarowka", "Żarówka", "", mc.KindLight),
		snippetDevice("okno", "Okno", "Salon", mc.KindContact),
		snippetDevice("ruch", "Ruch", "", mc.KindMotion),
		snippetDevice("termometr", "Termometr", "", mc.KindTemperature, mc.KindHumidity),
	} {
		s := mc.LuaSnippet(d)
		luaOK(t, engine, s)
		luaOK(t, engine, `assert(Dashboard.API.getDefinition("matter_`+d.ID+`"))`)
	}
	f.push(`{"type":"state","id":"okno","key":"","value":0,"known":true}`, `{"type":"state","id":"ruch","key":"","value":1,"known":true}`,
		`{"type":"state","id":"termometr","key":"","value":22,"known":true}`, `{"type":"state","id":"lampa","key":"","value":0.2,"known":true}`)
	luaOK(t, engine, `MatterDevices.pollEvents()`)
	if out := luaOut(t, engine, `return Dashboard.API.getValues("matter_okno")`); !strings.Contains(out, "zamknięte") {
		t.Errorf("contact tile: %s", out)
	}
}
