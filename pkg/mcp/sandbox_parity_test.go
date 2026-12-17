package mcp

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/camera"
	"github.com/Domktorymysli/vclu/pkg/gpio"
	"github.com/Domktorymysli/vclu/pkg/history"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/metrics"
	"github.com/Domktorymysli/vclu/pkg/plugins"
	"github.com/Domktorymysli/vclu/pkg/satel"
)

const listGoFunctions = `local t = {}
for k in pairs(_G) do
	if type(k) == "string" and k:sub(1, 5) == "__go_" then t[#t + 1] = k end
end
table.sort(t)
return table.concat(t, ",")`

// productionGoFunctions lists the __go_* globals of a production engine with everything
// cmd/vclu and pkg/server inject (cloud, Satel, cameras, metrics, CLU senders...).
func productionGoFunctions(t *testing.T) []string {
	t.Helper()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	dir := t.TempDir()
	engine.SetCommandSender(func(string, string) (string, error) { return "", nil })
	engine.SetCommandNoReplySender(func(string, string) error { return nil })
	engine.SetHomeKitStateHandler(func(string, float64, string) {})
	engine.SetClientPushHandler(func() {})
	engine.SetAutomationStateHandler(func(string, any) {})
	engine.SetKVStoreManager(plugins.NewKVStoreManager(dir))
	engine.SetGPIOManager(lua.NewGPIOManager(gpio.NewMockController(gpio.Config{})))
	engine.SetMetricsCollector(metrics.NewCollector(dir))
	engine.SetHistoryStore(history.New(history.DefaultConfig(), time.Now))
	engine.SetCameraManager(camera.NewManager())
	engine.SetSatelManager(lua.NewSatelManager(satel.New(satel.Config{Host: "127.0.0.1"}), lua.SatelOptions{}))
	engine.SetCloud(lua.CloudBridge{
		Notify:         func(string) error { return nil },
		Presence:       func() string { return "" },
		SetEnabled:     func(bool) error { return nil },
		Enabled:        func() bool { return false },
		ObjectsChanged: func() {},
		PINLocked:      func(lua.PINLock) {},
	})
	got, err := engine.Execute(listGoFunctions)
	if err != nil {
		t.Fatalf("production globals: %v", err)
	}
	return strings.Split(got, ",")
}

func sandboxGoFunctions(t *testing.T) []string {
	t.Helper()
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/probe.lua", `print("GO:" .. (function() `+listGoFunctions+` end)())`)
	result, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil || !result.Success {
		t.Fatalf("sandbox run: %v %v", err, result.Errors)
	}
	for _, l := range result.Logs {
		if s, ok := strings.CutPrefix(l, "GO:"); ok {
			return strings.Split(s, ",")
		}
	}
	t.Fatalf("no list in the sandbox logs: %v", result.Logs)
	return nil
}

// Every production __go_* function is in the sandbox (real or a blocked stub) or excluded with
// a reason: a missing one makes a draft fail, or take another path, where production works.
func TestSandboxGoFunctionsMatchProduction(t *testing.T) {
	prod := productionGoFunctions(t)
	if len(prod) < 100 {
		t.Fatalf("only %d production functions, the engine did not start: %v", len(prod), prod)
	}
	sandbox := sandboxGoFunctions(t)
	t.Logf("production %d, sandbox %d, excluded %d", len(prod), len(sandbox), len(sandboxExcluded))
	for _, name := range prod {
		_, excluded := sandboxExcluded[name]
		switch in := slices.Contains(sandbox, name); {
		case !in && !excluded:
			t.Errorf("%s exists in production but not in the draft sandbox: register it in sandbox.go "+
				"(real, or a blocked stub for side effects) or list it in sandboxExcluded with the reason", name)
		case in && excluded:
			t.Errorf("%s is registered in the sandbox and also listed in sandboxExcluded", name)
		}
	}
	for name := range sandboxExcluded {
		if !slices.Contains(prod, name) {
			t.Errorf("sandboxExcluded lists %s, which production no longer has", name)
		}
	}
}
