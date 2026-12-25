package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// A proxy of one CLU: inputs, an output, a thermostat and an RGB light.
const cluValuesProxy = `
CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80009, system:getEventBus())
local _clu = CLU212345678
dom9 = {}
dom9.DIN0001 = RemoteSensor:new(_clu, "DIN0001", "ruch_korytarz")
registerObject("CLU212345678.DIN0001", dom9.DIN0001)
dom9.DIN0002 = RemoteSensor:new(_clu, "DIN0002", "ruch_garaz")
registerObject("CLU212345678.DIN0002", dom9.DIN0002)
dom9.DIN0003 = RemoteSensor:new(_clu, "DIN0003", "opis")
registerObject("CLU212345678.DIN0003", dom9.DIN0003)
dom9.DOU0001 = RemoteSwitch:new(_clu, "DOU0001", "lampa")
registerObject("CLU212345678.DOU0001", dom9.DOU0001)
dom9.THE0001 = RemoteThermostat:new(_clu, "THE0001", "salon")
registerObject("CLU212345678.THE0001", dom9.THE0001)
dom9.LED0001 = RemoteRGBLight:new(_clu, "LED0001", "pasek")
registerObject("CLU212345678.LED0001", dom9.LED0001)
`

// What the house has seen: DIN0002 never reported.
const cluValuesReports = `
_:sync("CLU212345678.DIN0001", 1)
_:sync("CLU212345678.DIN0003", "drzwi otwarte")
_:sync("CLU212345678.DOU0001", 0)
_:sync("CLU212345678.THE0001", 21.5)
local t = _:get("CLU212345678.THE0001")
t:fromFeature(3, 22); t:fromFeature(6, 1); t:fromFeature(8, 2); t:fromFeature(12, 22.5)
local led = _:get("CLU212345678.LED0001")
_:sync("CLU212345678.LED0001", 0.5)
led:_setColor(255, 0, 16)
`

// cluValuesProbe reads every value a draft can; the same text in production and the sandbox.
const cluValuesProbe = `local function v(p) return tostring(_:get(p):getValue()) end
local t, led = _:get("CLU212345678.THE0001"), _:get("CLU212345678.LED0001")
local r, g, b = led:getColor()
return table.concat({ v("CLU212345678.DIN0001"), v("CLU212345678.DIN0002"), v("CLU212345678.DIN0003"),
	v("CLU212345678.DOU0001"), v("CLU212345678.THE0001"), tostring(t:getSetpoint()), tostring(t:getState()),
	tostring(t:getMode()), tostring(t:getTarget()), v("CLU212345678.LED0001"),
	tostring(r) .. "," .. tostring(g) .. "," .. tostring(b), tostring(_:value("ruch_korytarz")) }, " ")`

// cluHouse is a production runtime with cluValuesProxy and its reports; sent counts what
// it sent to a CLU.
func cluHouse(t *testing.T) (*lua.LuaEngine, *atomic.Int32) {
	t.Helper()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	sent := &atomic.Int32{}
	engine.SetCommandSender(func(string, string) (string, error) { sent.Add(1); return "", nil })
	engine.SetCommandNoReplySender(func(string, string) error { sent.Add(1); return nil })
	if _, err := engine.Execute(cluValuesProxy + cluValuesReports); err != nil {
		t.Fatal(err)
	}
	sent.Store(0)
	return engine, sent
}

func writeCluProxy(t testing.TB, serverDir, proxy string) {
	t.Helper()
	dir := filepath.Join(serverDir, "imports")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "proxy_212345678.lua"), []byte(proxy), 0644); err != nil {
		t.Fatal(err)
	}
}

func cluSandbox(t *testing.T, engine *lua.LuaEngine) (*SandboxEngine, func(string, SandboxScenario) *SandboxResult) {
	t.Helper()
	se, ws, serverDir := newTestSandbox(t)
	writeCluProxy(t, serverDir, cluValuesProxy)
	se.SetObjectSource(liveSource(engine))
	return se, func(draft string, sc SandboxScenario) *SandboxResult {
		writeDraft(t, ws, "modules/probe.lua", draft)
		res, err := se.RunScenario([]string{"modules/probe.lua"}, sc)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
}

func probeOut(t *testing.T, res *SandboxResult) string {
	t.Helper()
	requireSuccess(t, res)
	for _, l := range res.Logs {
		if s, ok := strings.CutPrefix(l, "OUT:"); ok {
			return s
		}
	}
	t.Fatalf("no output: %v", res.Logs)
	return ""
}

// afterLoad runs code on a timer, once the modules loaded and the CLUs reported.
func afterLoad(code string) string {
	return `EventBus:getShared():setTimeout(function() ` + code + ` end, 10)`
}

var advanceStep = []SandboxStep{{Advance: ptrFloat(1)}}

// A draft reads what the house last saw; an object without a report stays nil. Seeding is
// no change, no event and no CLU call.
func TestSandboxCLUValues_DraftSeesTheHouse(t *testing.T) {
	engine, _ := cluHouse(t)
	_, run := cluSandbox(t, engine)
	res := run(`
		local changes = { n = 0 }
		_:get("CLU212345678.DIN0001"):onChange(function() changes.n = changes.n + 1 end)
		`+afterLoad(`print("OUT:" .. (function() `+cluValuesProbe+` end)() .. " " .. changes.n)`),
		SandboxScenario{Steps: advanceStep})
	got := probeOut(t, res)
	want := "1 nil drzwi otwarte 0 21.5 22 1 2 22.5 0.5 255,0,16 1 0"
	if got != want {
		t.Errorf("draft reads %q, want %q", got, want)
	}
	if len(res.StateChanges) != 0 || len(res.CluCalls) != 0 {
		t.Errorf("seeding is no change and no CLU call: %+v %+v", res.StateChanges, res.CluCalls)
	}
}

// As on the house right after a promote, a module's top-level code runs before the CLUs
// report: it reads nil, and the value counts as a reading when it comes.
func TestSandboxCLUValues_NilWhileTheModuleLoads(t *testing.T) {
	engine, _ := cluHouse(t)
	_, run := cluSandbox(t, engine)
	res := run(`
		local din = _:get("CLU212345678.DIN0001")
		local seen = { at = tostring(din:getValue()), raw = din._rawChanges or 0 }
		`+afterLoad(`print("OUT:" .. seen.at .. " " .. tostring(din:getValue()) .. " " .. ((din._rawChanges or 0) - seen.raw))`),
		SandboxScenario{Steps: advanceStep})
	if got := probeOut(t, res); got != "nil 1 1" {
		t.Errorf("draft reads %q, want \"nil 1 1\"", got)
	}
}

// A set step changes the copied value as a CLU report does (OnChange from the house's value);
// the house keeps its own, and nothing reaches a CLU.
func TestSandboxCLUValues_SetStepWinsProductionUntouched(t *testing.T) {
	engine, sent := cluHouse(t)
	_, run := cluSandbox(t, engine)
	set, zero := "CLU212345678.DIN0001", []byte("0")
	res := run(`
		local din = _:get("CLU212345678.DIN0001")
		din:onChange(function(new, old) print("CHANGE " .. tostring(old) .. "->" .. tostring(new)) end)
		_:get("CLU212345678.DOU0001"):switchOn()
		_:get("CLU212345678.THE0001"):setSetpoint(18)`,
		SandboxScenario{Steps: []SandboxStep{
			{Set: &set, Value: zero},
			{ExpectState: map[string]any{set: 0.0, "CLU212345678.DOU0001": 1.0}},
		}})
	requireSuccess(t, res)
	if !strings.Contains(logsOf(res), "CHANGE 1->0") {
		t.Errorf("no OnChange from the house's value: %s", logsOf(res))
	}
	if len(res.CluCalls) != 2 {
		t.Errorf("clu_calls = %+v, want switchOn and the set point recorded", res.CluCalls)
	}
	got, err := engine.Execute(`local t = _:get("CLU212345678.THE0001")
		return tostring(_:get("CLU212345678.DIN0001"):getValue()) .. " " ..
			tostring(_:get("CLU212345678.DOU0001"):getValue()) .. " " .. tostring(t:getSetpoint())`)
	if err != nil {
		t.Fatal(err)
	}
	if got != "1 0 22" {
		t.Errorf("production after the draft: %q, want \"1 0 22\"", got)
	}
	if n := sent.Load(); n != 0 {
		t.Errorf("%d commands reached a CLU", n)
	}
}

// A fixture at a CLU object's path replaces it; the other CLU objects keep the house's values.
func TestSandboxCLUValues_FixturesWin(t *testing.T) {
	engine, _ := cluHouse(t)
	_, run := cluSandbox(t, engine)
	res := run(afterLoad(`print("OUT:" .. tostring(_:get("CLU212345678.DIN0001"):getValue()) .. " " ..
		tostring(_:get("CLU212345678.THE0001"):getValue()))`),
		SandboxScenario{Steps: advanceStep, Fixtures: []ObjectDescriptor{{Path: "CLU212345678.DIN0001", Kind: "satel_zone",
			State: 0, Config: map[string]any{"number": 1}}}})
	if got := probeOut(t, res); got != "0 21.5" {
		t.Errorf("draft reads %q, want \"0 21.5\"", got)
	}
}

// An object the bot may not read starts empty: its value would tell what the bot cannot see.
func TestSandboxCLUValues_HiddenFromTheBot(t *testing.T) {
	engine, _ := cluHouse(t)
	_, run := cluSandbox(t, engine)
	res := run(afterLoad(`print("OUT:" .. tostring(_:get("CLU212345678.DIN0001"):getValue()) .. " " ..
		tostring(_:get("CLU212345678.THE0001"):getValue()) .. " " .. tostring(_:get("CLU212345678.THE0001"):getSetpoint()))`),
		SandboxScenario{Steps: advanceStep, CanRead: func(p string) bool { return p != "CLU212345678.THE0001" }})
	if got := probeOut(t, res); got != "1 nil nil" {
		t.Errorf("draft reads %q, want \"1 nil nil\"", got)
	}
}

// A reload step starts again from the house's values, as the integration objects do.
func TestSandboxCLUValues_ReloadStartsFromTheHouse(t *testing.T) {
	engine, _ := cluHouse(t)
	_, run := cluSandbox(t, engine)
	set, reload := "CLU212345678.DIN0001", true
	res := run(``, SandboxScenario{Steps: []SandboxStep{
		{Set: &set, Value: []byte("0")},
		{Reload: &reload},
		{ExpectState: map[string]any{set: 1.0}},
	}})
	requireSuccess(t, res)
}

// The export carries values only: no handlers, no CLU, nothing that is not a plain value, and a
// value that would not encode costs only that field.
func TestSandboxCLUValues_ExportValuesOnly(t *testing.T) {
	engine, _ := cluHouse(t)
	if _, err := engine.Execute(`
		local din = _:get("CLU212345678.DIN0002")
		din:onChange(function() end)
		din._lastState = 0/0
		din._point = { nested = { 1 } }
		_:get("CLU212345678.DOU0001")._mode = { 1, nil, 3 }
		_:get("CLU212345678.DOU0001")._target = { 1, a = 2 }
		_:get("CLU212345678.DOU0001")._secret = "nie-eksportuj"`); err != nil {
		t.Fatal(err)
	}
	out, err := engine.Execute(`return SandboxObjects.export()`)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"DIN0002", "nie-eksportuj", "_eventHandlers", "_clu\""} {
		if strings.Contains(out, leak) {
			t.Errorf("export has %q: %s", leak, out)
		}
	}
	for _, want := range []string{`"CLU212345678.DOU0001":{"_lastState":0}`, `"_mode":2`} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %s: %s", want, out)
		}
	}
}

// The values a draft reads in the sandbox are those production reads (parity probe).
func TestSandboxCLUValuesMatchProduction(t *testing.T) {
	engine, _ := cluHouse(t)
	prod, err := engine.Execute(`return (function() ` + cluValuesProbe + ` end)()`)
	if err != nil {
		t.Fatal(err)
	}
	_, run := cluSandbox(t, engine)
	got := probeOut(t, run(afterLoad(`print("OUT:" .. (function() `+cluValuesProbe+` end)())`), SandboxScenario{Steps: advanceStep}))
	if got != prod {
		t.Errorf("getValue differs\nproduction: %s\nsandbox:    %s", prod, got)
	}
}

// bigCluProxy is a house of n CLU objects (inputs and outputs) on 10 CLUs.
func bigCluProxy(n int) (proxy, reports string) {
	var p, r strings.Builder
	for c := range 10 {
		fmt.Fprintf(&p, "CLU21234567%d = CLU_REMOTE:new(21234567%d, 0xC0A800%02X, system:getEventBus())\n", c, c, 10+c)
	}
	for i := range n {
		kind, id := "RemoteSensor", fmt.Sprintf("DIN%04d", i)
		if i%2 == 1 {
			kind, id = "RemoteSwitch", fmt.Sprintf("DOU%04d", i)
		}
		path := fmt.Sprintf("CLU21234567%d.%s", i%10, id)
		fmt.Fprintf(&p, "registerObject(%q, %s:new(CLU21234567%d, %q, %q))\n", path, kind, i%10, id, "obj_"+id)
		fmt.Fprintf(&r, "_:sync(%q, %d)\n", path, i%2)
	}
	return p.String(), r.String()
}

// The draft test time on a house of 2000 CLU objects with and without their values (the PR's number).
func TestSandboxCLUValues_StartTime2000(t *testing.T) {
	if testing.Short() {
		t.Skip("timing")
	}
	proxy, reports := bigCluProxy(2000)
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(proxy + reports); err != nil {
		t.Fatal(err)
	}
	src := liveSource(engine)
	exportStart := time.Now()
	raw, err := src()
	if err != nil {
		t.Fatal(err)
	}
	exportTime := time.Since(exportStart)

	se, ws, serverDir := newTestSandbox(t)
	writeCluProxy(t, serverDir, proxy)
	writeDraft(t, ws, "modules/probe.lua", `local _ = _:get("CLU212345671.DOU0001")`)
	measure := func(source func() (string, error)) time.Duration {
		se.SetObjectSource(source)
		best := time.Duration(1 << 62)
		for range 3 {
			res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{})
			if err != nil {
				t.Fatal(err)
			}
			requireSuccess(t, res)
			best = min(best, time.Duration(res.DurationMs)*time.Millisecond)
		}
		return best
	}
	empty := `{"version":1,"timezone":"","objects":[],"house":{}}`
	without := measure(func() (string, error) { return empty, nil })
	with := measure(func() (string, error) { return raw, nil })
	t.Logf("2000 CLU objects: export %s (%d KB), draft test %s without values, %s with",
		exportTime.Round(time.Millisecond), len(raw)/1024, without, with)
}
