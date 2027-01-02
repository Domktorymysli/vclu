package mcp

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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

// productionGoFunctions lists the __go_* globals of a production engine.
func productionGoFunctions(t *testing.T) []string {
	t.Helper()
	return strings.Split(runProd(t, listGoFunctions), ",")
}

// runProd runs script on a production engine with everything cmd/vclu and pkg/server inject
// (cloud, Satel, cameras, metrics, CLU senders...).
func runProd(t *testing.T, script string) string {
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
	engine.SetMatterController(lua.MatterControllerBridge{Devices: func() string { return "[]" },
		Poll: func() (string, bool) { return "", false }, Command: func(string, string, string, ...float64) error { return nil }})
	engine.SetCloud(lua.CloudBridge{
		Notify:         func(string) error { return nil },
		Presence:       func() string { return "" },
		SetEnabled:     func(bool) error { return nil },
		Enabled:        func() bool { return false },
		ObjectsChanged: func() {},
		PINLocked:      func(lua.PINLock) {},
	})
	engine.SetNotify(lua.NotifyBridge{
		Plan:     func(string) (string, error) { return `{}`, nil },
		Registry: func(string) error { return nil },
		Count:    func(string, string, string, string) {},
	})
	got, err := engine.Execute(script)
	if err != nil {
		t.Fatalf("production: %v", err)
	}
	return got
}

func sandboxGoFunctions(t *testing.T) []string {
	t.Helper()
	return strings.Split(runSandbox(t, listGoFunctions), ",")
}

// runSandbox runs script as a draft module and returns the string it returns.
func runSandbox(t *testing.T, script string) string {
	t.Helper()
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/probe.lua", `print("OUT:" .. tostring((function() `+script+` end)()))`)
	result, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil || !result.Success {
		t.Fatalf("sandbox run: %v %v", err, result.Errors)
	}
	for _, l := range result.Logs {
		if s, ok := strings.CutPrefix(l, "OUT:"); ok {
			return s
		}
	}
	t.Fatalf("no output in the sandbox logs: %v", result.Logs)
	return ""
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

// loadStepFiles hold production's load sequence: the engine, the server's (re)load and
// cmd/vclu's hooks around it.
var loadStepFiles = []string{"../lua/lua.go", "../server/server.go", "../../cmd/vclu/main.go"}

// productionLoadSteps lists the Lua that those files run through the engine: a string
// literal, a constant's name, or the format of fmt.Sprintf.
func productionLoadSteps(t *testing.T) []string {
	t.Helper()
	var steps []string
	fset := token.NewFileSet()
	for _, path := range loadStepFiles {
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			switch sel.Sel.Name {
			case "Execute", "ExecuteWithTimeout":
				steps = append(steps, luaStepText(call.Args[0]))
			case "executeAsNoLimit":
				steps = append(steps, luaStepText(call.Args[len(call.Args)-1]))
			case "SetGlobal":
				if !strings.HasSuffix(path, "lua.go") { // there: the bridges, TestSandboxGoFunctionsMatchProduction
					steps = append(steps, "global "+luaStepText(call.Args[0]))
				}
			case "SetOnPreLuaLoad", "SetOnLuaReset":
				// the hooks' Go steps: what they call, logging and goroutines aside
				ast.Inspect(call.Args[0], func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.GoStmt:
						return false
					case *ast.CallExpr:
						name := luaStepText(x)
						if !strings.HasPrefix(name, "log.") && !strings.HasSuffix(name, ".Execute()") {
							steps = append(steps, "hook "+sel.Sel.Name+": "+name)
						}
					}
					return true
				})
			}
			return true
		})
	}
	slices.Sort(steps)
	return slices.Compact(steps)
}

func luaStepText(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.BasicLit:
		if s, err := strconv.Unquote(x.Value); err == nil {
			return s
		}
		return x.Value
	case *ast.Ident:
		return x.Name
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && len(x.Args) > 0 {
			return luaStepText(x.Args[0])
		}
		var b strings.Builder
		_ = printer.Fprint(&b, token.NewFileSet(), x.Fun)
		return b.String() + "()"
	}
	var b strings.Builder
	_ = printer.Fprint(&b, token.NewFileSet(), e)
	return b.String()
}

// listGlobals: every global but the __go_ bridges, and every field of a global table, with its type.
const listGlobals = `local t = {}
local skip = { _G = true, package = true, _registry = true, _nameIndex = true }
for k, v in pairs(_G) do
	if type(k) == "string" and k:sub(1, 5) ~= "__go_" then
		t[#t + 1] = k .. ":" .. type(v)
		if type(v) == "table" and not skip[k] then
			for f, x in pairs(v) do
				if type(f) == "string" then t[#t + 1] = k .. "." .. f .. ":" .. type(x) end
			end
		end
	end
end
table.sort(t)
return table.concat(t, ",")`

// A draft sees the globals production has after bootstrap (OutputGuard, Cloud, Camera,
// Metrics, Calendar, Plugin, the Virtual and Remote classes...) and their fields, and nothing the
// sandbox adds beyond its own __sandbox_ helpers: a name only one side has is a draft that runs in
// one and fails in the other. A deliberate difference goes in sandboxExcludedGlobals.
func TestSandboxGlobalsMatchProduction(t *testing.T) {
	prod := strings.Split(runProd(t, listGlobals), ",")
	for _, name := range []string{"OutputGuard:table", "Cloud:table", "Camera:table", "Metrics:table",
		"Calendar:table", "Plugin.getPlugin:function", "VirtualThermostat:table", "RemoteSwitch:table"} {
		if !slices.Contains(prod, name) {
			t.Fatalf("production has no %s (%d names): has the runtime changed?", name, len(prod))
		}
	}
	if len(prod) < 1000 {
		t.Fatalf("production globals incomplete (%d): the runtime did not load", len(prod))
	}
	sandbox := strings.Split(runSandbox(t, listGlobals), ",")
	for _, name := range prod {
		_, excluded := sandboxExcluded[name]
		_, excludedGlobal := sandboxExcludedGlobals[name]
		excluded = excluded || excludedGlobal
		switch in := slices.Contains(sandbox, name); {
		case !in && !excluded:
			t.Errorf("%s exists in production but not in the draft sandbox: load or register it in sandbox.go, "+
				"or list it in sandboxExcludedGlobals with the reason", name)
		case in && excludedGlobal:
			t.Errorf("%s is in the sandbox and also listed in sandboxExcludedGlobals", name)
		}
	}
	for _, name := range sandbox {
		own := strings.HasPrefix(name, "__sandbox_") || strings.HasPrefix(name, "_SANDBOX:")
		if !own && !slices.Contains(prod, name) {
			t.Errorf("%s exists only in the sandbox: a draft using it would fail on the house", name)
		}
	}
	for name := range sandboxExcludedGlobals {
		if !slices.Contains(prod, name) {
			t.Errorf("sandboxExcludedGlobals lists %s, which production no longer has", name)
		}
	}
}

// Every step production runs to load the Lua state (engine, server, cmd/vclu hooks) has a
// decision in sandboxLoadSteps: mirrored in SandboxEngine.load or left out with the reason.
func TestSandboxLoadStepsMatchProduction(t *testing.T) {
	steps := productionLoadSteps(t)
	if !slices.Contains(steps, "exposeRegistry()") || !slices.Contains(steps, "SYSTEM.Init()") {
		t.Fatalf("load steps not found, has the code moved? %v", steps)
	}
	for _, s := range steps {
		if _, ok := sandboxLoadSteps[s]; !ok {
			t.Errorf("production load step %q has no decision for the draft sandbox: mirror it in "+
				"SandboxEngine.load or say in sandboxLoadSteps why it is left out", s)
		}
	}
	for s := range sandboxLoadSteps {
		if !slices.Contains(steps, s) {
			t.Errorf("sandboxLoadSteps lists %q, which production no longer runs", s)
		}
	}
}

// wallClockFiles are the pkg/lua files that read the system clock, and why that is not a
// draft's time; the rest go through clockNow/monoMs, which the sandbox sets to its clock.
var wallClockFiles = map[string]string{
	"clock.go":         "RealClock and the fallback without a clock set",
	"cloud.go":         "__go_cloud_now_ms: the sandbox registers its own on the virtual clock",
	"lua.go":           "the run loop's busy time and queues, not Lua-visible",
	"http.go":          "when an async response arrived, for its expiry",
	"http_server.go":   "request ids",
	"mqtt.go":          "connection times in stats",
	"modbus.go":        "a request's socket deadline",
	"plugin_budget.go": "plugins' CPU budget; plugins do not run in the sandbox",
	"plugin_io.go":     "plugins' sockets",
	"plugin_tcp.go":    "plugins' sockets",
	"plugin_ws.go":     "plugins' sockets",
	"virtualclu.go":    "CreateVirtualCLU, only when bootstrap_go.lua fails",
}

// A new read of the system clock in pkg/lua would give drafts real time where the sandbox
// promises virtual time; it needs clockNow(L), or a line here saying why no draft sees it.
func TestSandboxClockCoversWallClockReads(t *testing.T) {
	files, err := filepath.Glob("../lua/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("pkg/lua sources not found: %v", err)
	}
	reads := regexp.MustCompile(`time\.(Now|Since|Until)\(`)
	for _, f := range files {
		name := filepath.Base(f)
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		_, allowed := wallClockFiles[name]
		if found := reads.Match(src); found && !allowed {
			t.Errorf("%s reads the system clock: use clockNow(L)/monoMs(L) for anything Lua sees, "+
				"or add the file to wallClockFiles with the reason", name)
		} else if !found && allowed {
			t.Errorf("wallClockFiles lists %s, which no longer reads the system clock", name)
		}
	}
}

// calendarProbe reads a calendar through Calendar.get without depending on the time it runs.
const calendarProbe = `local out = {}
local function add(k, v) out[#out + 1] = k .. "=" .. JSON:encode(v) end
local cal = Calendar.get('dom')
if not cal then return "nil" end
local info = cal:info()
info.pauses = nil -- paused() is about today
add("info", info)
add("between", cal:between('2027-01-01', '2027-02-28', { skipped = true }))
add("day", cal:day('2027-01-06'))
add("sun", cal:sun('2027-06-21'))
add("isDay", cal:isDay(1782000000))
add("week", cal:week('temp'))
add("segments", cal:segments('taryfa', '2027-01-07'))
add("color", { cal:color('temp', 21), cal:color('taryfa', 'tania') })
add("editable", { cal.editable, cal.remote, cal.roles })
add("list", #Calendar.list())
return table.concat(out, "\n")`

// Calendar.get in a draft gives what it gives on the house: the copy of a module's calendar
// reads the same events, skips, pauses, saved weeks, location and holidays.
func TestSandboxCalendarGetMatchesProduction(t *testing.T) {
	engine := houseEngine(t)
	prod, err := engine.Execute(`return (function() ` + calendarProbe + ` end)()`)
	if err != nil {
		t.Fatal(err)
	}
	if prod == "nil" || !strings.Contains(prod, "dentysta") {
		t.Fatalf("production probe: %s", prod)
	}
	se, ws, _ := newTestSandbox(t)
	se.SetObjectSource(liveSource(engine))
	writeDraft(t, ws, "modules/probe.lua", `print("OUT:" .. tostring((function() `+calendarProbe+` end)()))`)
	res, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireSuccess(t, res)
	var got string
	for _, l := range res.Logs {
		if s, ok := strings.CutPrefix(l, "OUT:"); ok {
			got = s
		}
	}
	if got != prod {
		t.Errorf("Calendar.get differs\nproduction:\n%s\nsandbox:\n%s", prod, got)
	}
}
