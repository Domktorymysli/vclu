package mcp

import (
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// The sandbox takes Satel zones from the production runtime when no
// fixtures are given: SandboxObjects.export() -> SandboxObjects.load().
func TestScenario_LiveObjectsFromRuntime(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		local z = SatelZone:new(2)
		z:_applyState({ violated = true, name = "PIR WIATROŁAP" })
		registerObject("satel.zone.2", z)
	`); err != nil {
		t.Fatal(err)
	}

	se, ws, _ := newTestSandbox(t)
	se.SetObjectSource(func() (string, error) { return engine.Execute("SandboxObjects.export()") })
	writeDraft(t, ws, "modules/probe.lua", `
		local z = _:get("satel.zone.2")
		if not z then error("zone missing") end
		if z:getValue() ~= 1 or z.number ~= 2 or z._name ~= "PIR WIATROŁAP" then
			error("zone rebuilt wrong: " .. tostring(z:getValue()) .. " " .. tostring(z._name))
		end
	`)
	res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{
		Steps: mustSteps(t, `[{"set": "satel.zone.2", "value": 0}, {"expect_state": {"satel.zone.2": 0}}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSuccess(t, res)

	// Fixtures replace the live snapshot entirely
	res, err = se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{Fixtures: []ObjectDescriptor{}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Success || !strings.Contains(strings.Join(res.Errors, " "), "zone missing") {
		t.Fatalf("empty fixtures must hide live objects: %v", res.Errors)
	}
}

func TestScenario_LiveSnapshotWrongVersionSkipped(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	se.SetObjectSource(func() (string, error) { return `{"version": 99, "objects": []}`, nil })
	writeDraft(t, ws, "modules/probe.lua", `x = 1`)
	res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{})
	if err != nil {
		t.Fatal(err)
	}
	requireSuccess(t, res)
	if !strings.Contains(strings.Join(res.Logs, "\n"), "version 99") {
		t.Errorf("version mismatch not reported: %v", res.Logs)
	}
}

func TestHandleDraftTest_ScenarioArgs(t *testing.T) {
	se, ws, serverDir := newTestSandbox(t)
	writeProxy(t, serverDir)
	src, err := os.ReadFile("testdata/wiatrolap.lua")
	if err != nil {
		t.Fatal(err)
	}
	writeDraft(t, ws, "modules/tz.lua", `datetime.setTimezone("Europe/Warsaw")`)
	writeDraft(t, ws, "modules/satel/wiatrolap.lua", string(src))

	srv := phase2Harness(nil, nil)
	srv.sandbox, srv.workspace = se, ws

	var args map[string]any
	if err := json.Unmarshal([]byte(`{
		"path": ["modules/tz.lua", "modules/satel/wiatrolap.lua"],
		"at": "2026-10-04T23:00:00+02:00",
		"fixtures": [{"path": "satel.zone.2", "kind": "satel_zone", "state": 0, "config": {"number": 2}}],
		"steps": [
			{"set": "satel.zone.2", "value": 1},
			{"expect_clu_calls": [{"script": "DOU4992:execute(1, 60000)"}]}
		]
	}`), &args); err != nil {
		t.Fatal(err)
	}
	res, err := srv.handleDraftTest(devBotCtx(false), makeCallRequest(args))
	if err != nil {
		t.Fatal(err)
	}
	m := parseJSON(t, res)
	if m["success"] != true {
		t.Fatalf("scenario failed: %s", extractText(t, res))
	}
	if calls, _ := m["clu_calls"].([]any); len(calls) != 1 {
		t.Errorf("clu_calls = %v", m["clu_calls"])
	}

	// Clients with a stale schema send arrays as JSON strings
	stepsJSON, _ := json.Marshal(args["steps"])
	fixturesJSON, _ := json.Marshal(args["fixtures"])
	args["steps"], args["fixtures"] = string(stepsJSON), string(fixturesJSON)
	res, err = srv.handleDraftTest(devBotCtx(false), makeCallRequest(args))
	if err != nil {
		t.Fatal(err)
	}
	if m := parseJSON(t, res); m["success"] != true {
		t.Fatalf("string-encoded steps/fixtures: %s", extractText(t, res))
	}

	for name, bad := range map[string]map[string]any{
		"at":       {"path": "modules/tz.lua", "at": "23:00"},
		"steps":    {"path": "modules/tz.lua", "steps": []any{map[string]any{"advance": 5, "reload": true}}},
		"fixtures": {"path": "modules/tz.lua", "fixtures": []any{map[string]any{"path": "a", "klass": "x"}}},
	} {
		res, err := srv.handleDraftTest(devBotCtx(false), makeCallRequest(bad))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError || !strings.Contains(extractText(t, res), "invalid "+name) {
			t.Errorf("%s: want 'invalid %s' error, got %s", name, name, extractText(t, res))
		}
	}
}

// A live runtime kept busy (a long callback) does not hold up a draft test that has
// a recent snapshot: it is used and the logs say so. Without one the test waits.
func TestScenario_BusyRuntimeUsesLastSnapshot(t *testing.T) {
	old := liveSnapshotWait
	liveSnapshotWait = 50 * time.Millisecond
	defer func() { liveSnapshotWait = old }()

	se, ws, _ := newTestSandbox(t)
	var busy atomic.Pointer[chan struct{}] // the runtime answers once it is closed
	se.SetObjectSource(func() (string, error) {
		if ch := busy.Load(); ch != nil {
			<-*ch
		}
		return `{"version": 1, "timezone": "Europe/Warsaw", "objects": []}`, nil
	})
	writeDraft(t, ws, "modules/probe.lua", `assert(datetime.timezone() == "Europe/Warsaw", datetime.timezone())`)
	run := func() (*SandboxResult, time.Duration, string) {
		start := time.Now()
		res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{})
		if err != nil {
			t.Fatal(err)
		}
		requireSuccess(t, res)
		return res, time.Since(start), strings.Join(res.Logs, "\n")
	}

	// no snapshot yet: waits for the runtime
	first := make(chan struct{})
	busy.Store(&first)
	time.AfterFunc(150*time.Millisecond, func() { close(first) })
	if res, took, logs := run(); took < 150*time.Millisecond || strings.Contains(logs, "did not answer") {
		t.Errorf("without a snapshot the test must wait for the runtime (%v): %v", took, res.Logs)
	}

	// busy again: the snapshot just taken is used
	second := make(chan struct{})
	defer close(second)
	busy.Store(&second)
	res, took, logs := run()
	// the logs prove the snapshot was used; the bound only catches a wait for the runtime (slow under -race)
	if took > 5*time.Second {
		t.Errorf("waited %v for a busy runtime", took)
	}
	if !strings.Contains(logs, "did not answer within 50ms") {
		t.Errorf("the older snapshot is not reported: %v", res.Logs)
	}
}

// A draft using a paired Matter device: the objects come from the live snapshot, a reading
// drives the plug, and the plug's command is a blocked call (no device is switched).
func TestDraftMatterDevice(t *testing.T) {
	se, ws, serverDir := newTestSandbox(t)
	writeProxy(t, serverDir)
	writeDraft(t, ws, "modules/gniazdko.lua", `
local plug = Matter.device("gniazdko")
Matter.device("gniazdko.power"):onChange(function(w)
    if w > 2000 then plug:switchOff() end
end)`)
	srv := phase2Harness(nil, nil)
	srv.sandbox, srv.workspace = se, ws
	var args map[string]any
	if err := json.Unmarshal([]byte(`{
		"path": "modules/gniazdko.lua",
		"fixtures": [
			{"path": "matter.gniazdko", "kind": "matter", "state": 1, "config": {"id": "gniazdko", "key": "", "kind": "switch", "name": "Gniazdko"}},
			{"path": "matter.gniazdko.power", "kind": "matter", "state": 10, "config": {"id": "gniazdko", "key": "power", "kind": "power"}}],
		"steps": [{"set": "matter.gniazdko.power", "value": 2500}]
	}`), &args); err != nil {
		t.Fatal(err)
	}
	res, err := srv.handleDraftTest(devBotCtx(false), makeCallRequest(args))
	if err != nil {
		t.Fatal(err)
	}
	m := parseJSON(t, res)
	if m["success"] != true {
		t.Fatalf("draft failed: %s", extractText(t, res))
	}
	calls, _ := json.Marshal(m["blocked_calls"])
	if !strings.Contains(string(calls), `"matter.command"`) || !strings.Contains(string(calls), `"off"`) {
		t.Fatalf("blocked_calls %s", calls)
	}
}
