package mcp

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// Contract "MCP dev tool answers": vclu_registry's not_exposed lists the objects imported from
// Object Manager that nothing exposes, with a line of Lua that exposes each (see CONTRIBUTING.md).

// newNotExposedServer runs the real runtime: an OM switch and thermostats exposed by
// exposeRegistry() (one thermostat the bot's profile hides, one a module hid) and a GATE Alarm's
// Satel zone it leaves out (explicit only: it arms and disarms).
func newNotExposedServer(t *testing.T, script string) (*MCPServer, *lua.LuaEngine) {
	t.Helper()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(`
		local clu = { address = "192.168.0.3", execute = function() end, executeNoReply = function() end }
		TH = RemoteThermostat:new(clu, "THE1", "aSalon")
		registerObject("CLU1.THE1", TH)
		registerObject("CLU1.THE2", RemoteThermostat:new(clu, "THE2", "aSypialnia"))
		local hid = RemoteThermostat:new(clu, "THE3", "aStrych")
		registerObject("CLU1.THE3", hid)
		expose(hid, "climate", { hidden = true })
		registerObject("CLU1.DOU1", RemoteSwitch:new(clu, "DOU1", "Lampa"))
		ZONE = RemoteGateSatelZone:new(clu, "SAT1", "aStrefa")
		registerObject("CLU1.SAT1", ZONE)
	` + script); err != nil {
		t.Fatal(err)
	}
	access := newMockAccessChecker()
	access.readPaths["CLU1.THE2"] = false
	srv := NewMCPServer(NewDeviceProvider(engine), access, &mockConfigProvider{devMode: true}, &mockMetrics{})
	srv.SetEnabled(true)
	return srv, engine
}

func notExposedByPath(t *testing.T, m map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	list, _ := m["not_exposed"].([]any)
	for _, item := range list {
		o := item.(map[string]any)
		out[o["path"].(string)] = o
	}
	return out
}

func TestContract_MCPRegistry_NotExposedExplicitOnly(t *testing.T) {
	srv, _ := newNotExposedServer(t, `exposeRegistry()`)
	m := devCall(t, srv.handleRegistry, nil)
	got := notExposedByPath(t, m)

	zone, ok := got["CLU1.SAT1"]
	if !ok {
		t.Fatalf("CLU1.SAT1 not in not_exposed: %v", m["not_exposed"])
	}
	if zone["class"] != "GATE_SATEL_ZONE" || zone["type"] != "switch" || zone["name"] != "aStrefa" {
		t.Errorf("CLU1.SAT1 = %v", zone)
	}
	want := `expose(_:get("CLU1.SAT1"), "switch", { name = "aStrefa", area = "<room>" })`
	if zone["hint"] != want {
		t.Errorf("hint = %v, want %s", zone["hint"], want)
	}
	// exposed (the switch, a thermostat): in devices only; hidden by the bot's profile or by a
	// module: nowhere
	for _, p := range []string{"CLU1.DOU1", "CLU1.THE1", "CLU1.THE2", "CLU1.THE3"} {
		if _, ok := got[p]; ok {
			t.Errorf("%s in not_exposed: %v", p, got[p])
		}
	}
	if m["not_exposed_count"] != 1.0 {
		t.Errorf("not_exposed_count = %v", m["not_exposed_count"])
	}
	var paths []string
	for _, d := range m["devices"].([]any) {
		paths = append(paths, d.(map[string]any)["path"].(string))
	}
	sort.Strings(paths)
	if strings.Join(paths, ",") != "CLU1.DOU1,CLU1.THE1" {
		t.Errorf("devices = %v", paths)
	}
}

// Without exposeRegistry() every imported object is listed, each with its own type.
func TestContract_MCPRegistry_NotExposedWithoutExposeRegistry(t *testing.T) {
	srv, _ := newNotExposedServer(t, ``)
	got := notExposedByPath(t, devCall(t, srv.handleRegistry, nil))
	sw, ok := got["CLU1.DOU1"]
	if !ok || !strings.HasPrefix(sw["hint"].(string), `expose(_:get("CLU1.DOU1"), "switch"`) {
		t.Errorf("CLU1.DOU1 = %v", sw)
	}
	if _, ok := got["CLU1.THE1"]; !ok || len(got) != 3 {
		t.Errorf("not_exposed = %v", got)
	}
}

// Once a module exposes it, the zone is a device and not_exposed is gone.
func TestContract_MCPRegistry_ExposedLeavesNotExposed(t *testing.T) {
	srv, _ := newNotExposedServer(t, `exposeRegistry()
		expose(ZONE, "switch", { name = "Strefa", area = "Salon" })`)
	m := devCall(t, srv.handleRegistry, nil)
	if _, ok := m["not_exposed"]; ok {
		t.Errorf("not_exposed = %v", m["not_exposed"])
	}
	if m["count"] != 3.0 {
		t.Errorf("count = %v, devices %v", m["count"], m["devices"])
	}
}

func TestRegistry_NotExposedFilter(t *testing.T) {
	srv, _ := newNotExposedServer(t, `exposeRegistry()`)
	byText := devCall(t, srv.handleRegistry, map[string]any{"filter": map[string]any{"text": "strefa"}})
	if _, ok := notExposedByPath(t, byText)["CLU1.SAT1"]; !ok {
		t.Errorf("text filter: %v", byText["not_exposed"])
	}
	for _, f := range []map[string]any{{"area": "Salon"}, {"type": "climate"}, {"text": "kuchnia"}} {
		if m := devCall(t, srv.handleRegistry, map[string]any{"filter": f}); m["not_exposed"] != nil {
			t.Errorf("filter %v: not_exposed = %v", f, m["not_exposed"])
		}
	}
}

func TestRegistry_NotExposedCapped(t *testing.T) {
	devices := &mockDeviceProvider{}
	for i := range 150 {
		devices.notExposed = append(devices.notExposed, NotExposed{Path: fmt.Sprintf("CLU1.THE%03d", i), Class: "THERMOSTAT", Type: "climate"})
	}
	access := newMockAccessChecker()
	access.readPaths["CLU1.THE000"] = false
	srv := NewMCPServer(devices, access, &mockConfigProvider{devMode: true}, &mockMetrics{})
	srv.SetEnabled(true)
	m := devCall(t, srv.handleRegistry, nil)
	list := m["not_exposed"].([]any)
	if len(list) != maxNotExposed || m["not_exposed_count"] != 149.0 {
		t.Errorf("len %d, count %v", len(list), m["not_exposed_count"])
	}
	if first := list[0].(map[string]any); first["path"] != "CLU1.THE001" {
		t.Errorf("first = %v", first)
	}
}
