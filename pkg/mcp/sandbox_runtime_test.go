package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runDraftScenario(t *testing.T, se *SandboxEngine, path string, sc SandboxScenario) *SandboxResult {
	t.Helper()
	result, err := se.RunScenario([]string{path}, sc)
	if err != nil {
		t.Fatalf("RunScenario: %v", err)
	}
	if !result.Success {
		t.Fatalf("draft failed: %v\nlogs: %v", result.Errors, result.Logs)
	}
	return result
}

func hasLog(result *SandboxResult, want string) bool {
	for _, l := range result.Logs {
		if strings.Contains(l, want) {
			return true
		}
	}
	return false
}

func blockedOf(result *SandboxResult, typ string) []BlockedCall {
	var out []BlockedCall
	for _, b := range result.BlockedCalls {
		if b.Type == typ {
			out = append(out, b)
		}
	}
	return out
}

func seconds(s float64) *float64 { return &s }

// A dashboard's "media:<name>" picture resolves from the media library as in production;
// without __go_media_url every picture was logged as missing and drawn empty.
func TestSandboxDashboardMediaImage(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	se.SetMediaResolver(func(name string) (string, bool) {
		if name == "salon" {
			return "/media/abc.jpg", true
		}
		return "", false
	})
	writeDraft(t, ws, "modules/dashboards/salon.lua", `
		Dashboard.new('salon'):section('Pokoje')
			:image('foto', 'Salon', 'media:salon')
			:build()
		local def = JSON.decode(Dashboard.API.getDefinition('salon'))
		for _, w in ipairs(def.widgets) do
			if w.id == 'foto' then print('URL:' .. tostring(w.url)) end
		end
	`)
	result := runDraftScenario(t, se, "modules/dashboards/salon.lua", SandboxScenario{})
	if !hasLog(result, "URL:/media/abc.jpg") {
		t.Errorf("the picture did not resolve: %v", result.Logs)
	}
	if hasLog(result, "no picture media:salon") {
		t.Errorf("an existing picture was logged as missing: %v", result.Logs)
	}
}

// A module polling an energy meter over Modbus (as the SDM120 meters are read) runs as in
// production: the request is a blocked call and its error comes back later, on the poll;
// before, Modbus said "backend not available" at once, as if production had no Modbus.
func TestSandboxModbusModule(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/licznik.lua", `
		assert(Modbus.isAvailable(), 'Modbus not available')
		local function read()
			local sync = true
			Modbus.readInput({ host = '192.168.0.9', port = 4196, unit = 1, addr = 0, qty = 2 }, function(v, err)
				print('MODBUS sync=' .. tostring(sync) .. ' err=' .. tostring(err))
			end)
			sync = false
		end
		read()
		setInterval(read, 10000)
	`)
	result := runDraftScenario(t, se, "modules/licznik.lua", SandboxScenario{
		Steps: []SandboxStep{{Advance: seconds(15)}},
	})
	if !hasLog(result, "MODBUS sync=false err=blocked: sandbox mode") {
		t.Errorf("the callback did not get the refusal later: %v", result.Logs)
	}
	if hasLog(result, "sync=true") || hasLog(result, "not available") {
		t.Errorf("the callback ran as without Modbus: %v", result.Logs)
	}
	calls := blockedOf(result, "modbus.request")
	if len(calls) != 2 {
		t.Fatalf("%d modbus.request blocked calls, want 2: %v", len(calls), result.BlockedCalls)
	}
	if calls[0].Args["arg2"] != "192.168.0.9" || fmt.Sprint(calls[0].Args["arg3"]) != "4196" {
		t.Errorf("blocked call args: %v", calls[0].Args)
	}
}

// The cloud's clock (PIN locks, deadlines of calls from the app) is the scenario's.
func TestSandboxCloudClock(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/zegar.lua", `
		print('CLOUD:' .. string.format('%d', __go_cloud_now_ms()))
		setTimeout(function() print('CLOUD:' .. string.format('%d', __go_cloud_now_ms())) end, 60000)
	`)
	at := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	result := runDraftScenario(t, se, "modules/zegar.lua", SandboxScenario{
		At:    at,
		Steps: []SandboxStep{{Advance: seconds(61)}},
	})
	for _, want := range []int64{at.UnixMilli(), at.Add(time.Minute).UnixMilli()} {
		if !hasLog(result, fmt.Sprintf("CLOUD:%d", want)) {
			t.Errorf("no CLOUD:%d: %v", want, result.Logs)
		}
	}
}

// Cloud notifications and Satel commands are blocked calls (before: "not available" with no
// trace); the GATE Alarm disarm switch is read from .vclu.json; state changes get their id.
func TestSandboxRuntimeFunctions(t *testing.T) {
	se, ws, serverDir := newTestSandbox(t)
	cfg := `{"grenton":{"exposeThermostats":true,"gateAlarm":{"allowDisarm":true}}}`
	if err := os.WriteFile(filepath.Join(serverDir, ".vclu.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	writeDraft(t, ws, "modules/reszta.lua", `
		local id, err = Cloud.notify({ title = 'Pralka', body = 'Gotowe' })
		print('NOTIFY:' .. tostring(id) .. ' ' .. tostring(err))
		print('SATEL:' .. tostring(Satel.armPartition(1, 0)))
		print('DISARM:' .. tostring(RemoteGateAlarm.disarmAllowed()))
		print('THERMOSTATS:' .. tostring(__go_expose_thermostats()))
		print('ID:' .. tostring(__go_state_change_id()))
		print('SEQ:' .. type(__go_callback_seq()))
	`)
	result := runDraftScenario(t, se, "modules/reszta.lua", SandboxScenario{})
	for _, want := range []string{"NOTIFY:nil blocked: sandbox mode", "SATEL:false", "DISARM:true", "THERMOSTATS:true", "SEQ:number"} {
		if !hasLog(result, want) {
			t.Errorf("no %q: %v", want, result.Logs)
		}
	}
	if hasLog(result, "ID:nil") {
		t.Errorf("no state change id: %v", result.Logs)
	}
	if len(blockedOf(result, "notify")) != 1 || len(blockedOf(result, "satel.arm")) != 1 {
		t.Errorf("blocked calls: %v", result.BlockedCalls)
	}
}

// __go_callback_seq moves with every top-level callback, so a guard a stopped callback left
// (VirtualPresence) is told from a live one.
func TestSandboxCallbackSeq(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/seq.lua", `
		local first = __go_callback_seq()
		setTimeout(function()
			print('SEQ moved:' .. tostring(__go_callback_seq() > first))
		end, 1000)
	`)
	result := runDraftScenario(t, se, "modules/seq.lua", SandboxScenario{
		Steps: []SandboxStep{{Advance: seconds(2)}},
	})
	if !hasLog(result, "SEQ moved:true") {
		t.Errorf("the sequence did not move: %v", result.Logs)
	}
}
