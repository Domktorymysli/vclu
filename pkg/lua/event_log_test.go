package lua

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A slow callback is logged with its file and line, from fire and from emit (#523).
func TestSlowCallbackNamesItsFile(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	file := filepath.Join(t.TempDir(), "swiatla.lua")
	src := `
SLOW = function()
	T = T + 5
end
`
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := engine.doFile(file); err != nil {
		t.Fatal(err)
	}
	out := captureLog(t)
	mustExec(t, engine, `
		T = 0
		local clock = os.clock
		os.clock = function() return T end
		local bus = EventBus:new()
		bus:on({ id = 9 }, 1, SLOW)
		bus:on("plain", SLOW)
		bus:on("bad", function() error("boom") end)
		bus:fire({ id = 9 }, 1)
		bus:emit("plain")
		bus:emit("bad")
		os.clock = clock`)
	log := out.String()
	for _, want := range []string{
		"[ERROR] [EVENT] Slow callback for '9-1' took 5.0s at " + file + ":2",
		"[ERROR] [EVENT] Slow callback for 'plain' took 5.0s at " + file + ":2",
		"[ERROR] [EVENT] Callback for 'bad' failed: ",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in\n%s", want, log)
		}
	}
}

// A plugin's callback runs in the sandbox's wrapper: the log names the plugin, not vclu's file.
func TestSlowPluginCallbackNamesThePlugin(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, `T = 0; CLOCK = os.clock
		PluginSandbox:create("@jan/wolny", {api = 1})
		PluginSandbox:execute("@jan/wolny", [==[Plugin:new("wolny", {}):on("evt", function() end)]==])`)
	out := captureLog(t)
	mustExec(t, engine, `
		local seen = 0
		os.clock = function() seen = seen + 1 return seen * 5 end
		EventBus:getShared():emit("evt")
		os.clock = CLOCK`)
	if log := out.String(); !strings.Contains(log, "Slow callback for 'evt' took 5.0s at plugin @jan/wolny") {
		t.Errorf("log:\n%s", log)
	}
}

// A CLU that does not answer is logged by serial, address and time; another error keeps its
// reason, and the caller gets the raw error either way (#523).
func TestExecuteErrorNamesTheCLU(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	out := captureLog(t)
	const timeout = "failed to receive response: read udp4 192.168.0.10:34870->192.168.0.5:1234: i/o timeout"
	got := mustExec(t, engine, `
		T = 0
		local clock = os.clock
		os.clock = function() return T end
		ERR = "`+timeout+`"
		__go_send_command = function() T = T + 5 return nil, ERR end
		local clu = CLU_REMOTE:new(212345678, 3232235525, EventBus:getShared())
		local r1, e1 = clu:execute(0, "DOU0001:get(0)")
		ERR = "command too long"
		local r2, e2 = clu:execute(0, "x")
		os.clock = clock
		return tostring(r1) .. "|" .. e1 .. "|" .. tostring(r2) .. "|" .. e2`)
	if got != "nil|"+timeout+"|nil|command too long" {
		t.Errorf("returned %q", got)
	}
	log := out.String()
	for _, want := range []string{
		"[ERROR] [CLU] CLU212345678 (192.168.0.5) did not answer within 5 s; check its power and network, or the command sent (logged above)",
		"[ERROR] [CLU] CLU212345678 (192.168.0.5): command failed: command too long",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in\n%s", want, log)
		}
	}
	if strings.Contains(log, "[ERROR] [CLU] CLU212345678 (192.168.0.5): command failed: failed to receive") {
		t.Error("the raw timeout is still logged")
	}
}
