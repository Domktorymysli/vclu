package server

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
)

const virtualModuleOM = `CLU520099998 = OBJECT:new(0, 0xAC14000C)
-- NAME_CLU vclu=CLU520099998

-- MODULES
mm_331761139 = OBJECT:new(2, 0x13c645f3, 0x1e, "13c645f3") -- 331761139 02 01

-- IO_MODULES
 DOU5577 = OBJECT:new(4, mm_331761139, 0)
-- NAME_IO x331761139_DOUT_01=DOU5577
`

func virtualModuleDir(t *testing.T, om string) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"a", "modules/dashboards"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"a/om.lua":                 om,
		"modules/lights.lua":       "local l = CLU520099998.DOU4780 -- and CLU520099998.DOU47801\n",
		"modules/dashboards/x.lua": "-- DOU5577 only\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	err := config.UpdateMasterConfig(dir, func(c *config.VCLUConfig) error {
		c.Device = &config.VCLUDeviceConfig{
			SerialNumber: 520099998,
			Category:     config.DeviceCategoryCLU,
			Modules:      []config.ModuleInstance{{ID: "a", TypeID: "dout8t", Serial: "331761139", Name: "DOUT8T_1"}},
			IOObjects: []config.IOInstance{
				{ID: "DOU4780", ModuleID: "a", TypeID: "dout", Index: 0, LuaType: 4},
				{ID: "DOU7691", ModuleID: "a", TypeID: "dout", Index: 1, LuaType: 4},
			},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func savedIDs(t *testing.T, dir string) string {
	t.Helper()
	mc, err := config.ReadMasterConfig(dir)
	if err != nil || mc == nil || mc.Device == nil {
		t.Fatalf(".vclu.json: %v", err)
	}
	var ids []string
	for _, o := range mc.Device.IOObjects {
		ids = append(ids, o.ID)
	}
	return strings.Join(ids, " ")
}

// lockedLog collects the log; the reload's goroutines write to it too.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *lockedLog) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf.Reset()
}

func captureLog(t *testing.T) *lockedLog {
	t.Helper()
	l := &lockedLog{}
	log.SetOutput(l)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return l
}

// A reset from Object Manager saves the project's id for the module's output, logs the old
// and new path, names the module that still uses the old one, and a second reset changes nothing.
func TestResetTakesVirtualModuleIDs(t *testing.T) {
	dir := virtualModuleDir(t, virtualModuleOM)
	engine := lua.NewLuaEngine()
	defer engine.Close()
	s := &Server{serverDir: dir, deviceConfig: &config.CLUDeviceConfig{FirmwareVersionStr: "test"}, luaEngine: engine}
	logs := captureLog(t)

	s.reloadLuaEngine()
	if got := savedIDs(t, dir); got != "DOU5577 DOU7691" {
		t.Errorf("ids after the reset: %s, want DOU5577 DOU7691", got)
	}
	out := logs.String()
	for _, want := range []string{
		"DOUT8T_1 DOUT1: CLU520099998.DOU4780 is now CLU520099998.DOU5577",
		"modules/lights.lua uses CLU520099998.DOU4780, now CLU520099998.DOU5577",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log without %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "dashboards/x.lua") {
		t.Errorf("a file without the old id named:\n%s", out)
	}

	logs.Reset()
	s.reloadLuaEngine()
	if strings.Contains(logs.String(), "[MODULES]") {
		t.Errorf("second reset:\n%s", logs.String())
	}
}

// om.lua of another CLU, or none, leaves the ids as they are.
func TestVirtualModuleIDsOtherProject(t *testing.T) {
	dir := virtualModuleDir(t, strings.ReplaceAll(virtualModuleOM, "CLU520099998", "CLU221099437"))
	if r := takeVirtualModuleIDs(dir); r != nil {
		t.Errorf("another CLU's project renamed %+v", r)
	}
	if err := os.Remove(filepath.Join(dir, "a", "om.lua")); err != nil {
		t.Fatal(err)
	}
	if r := takeVirtualModuleIDs(dir); r != nil {
		t.Errorf("no om.lua renamed %+v", r)
	}
	if got := savedIDs(t, dir); got != "DOU4780 DOU7691" {
		t.Errorf("ids %s", got)
	}
}

// A new id that was another object's old one: both change, and the old id the project
// still has is no warning.
func TestVirtualModuleIDsOldIDStillLive(t *testing.T) {
	om := virtualModuleOM + " DOU4780 = OBJECT:new(4, mm_331761139, 1)\n"
	dir := virtualModuleDir(t, om)
	logs := captureLog(t)
	if r := takeVirtualModuleIDs(dir); len(r) != 2 {
		t.Fatalf("renames %+v", r)
	}
	if got := savedIDs(t, dir); got != "DOU5577 DOU4780" {
		t.Errorf("ids %s, want DOU5577 DOU4780", got)
	}
	if strings.Contains(logs.String(), "WARNING") {
		t.Errorf("warned about an id the project has:\n%s", logs.String())
	}
}

// An om.lua that does not parse leaves .vclu.json as it was.
func TestVirtualModuleIDsBrokenProject(t *testing.T) {
	dir := virtualModuleDir(t, virtualModuleOM+" DOU0001 = OBJECT:new(4, mm_331761139, 99999999999999999999)\n")
	before, err := os.ReadFile(filepath.Join(dir, ".vclu.json"))
	if err != nil {
		t.Fatal(err)
	}
	logs := captureLog(t)
	if r := takeVirtualModuleIDs(dir); r != nil {
		t.Errorf("renamed %+v", r)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ".vclu.json"))
	if !bytes.Equal(before, after) {
		t.Errorf(".vclu.json changed:\n%s", after)
	}
	if !strings.Contains(logs.String(), "om.lua not read for the module ids") {
		t.Errorf("no log:\n%s", logs.String())
	}
}

// A start takes the project's ids as a reset does.
func TestStartTakesVirtualModuleIDs(t *testing.T) {
	dir := virtualModuleDir(t, virtualModuleOM)
	engine := lua.NewLuaEngine()
	defer engine.Close()
	s := &Server{serverDir: dir, deviceConfig: &config.CLUDeviceConfig{FirmwareVersionStr: "test"}, luaEngine: engine}
	captureLog(t)

	s.LoadInitialData()
	if got := savedIDs(t, dir); got != "DOU5577 DOU7691" {
		t.Errorf("ids after the start: %s, want DOU5577 DOU7691", got)
	}
}
