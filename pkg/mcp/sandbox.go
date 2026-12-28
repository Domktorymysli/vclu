package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/history"
	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/stats"
	"github.com/Domktorymysli/vclu/pkg/workspace"
	lua "github.com/yuin/gopher-lua"
	luaparse "github.com/yuin/gopher-lua/parse"
)

// sandboxTimeout is a var so tests can shorten it.
var sandboxTimeout = 5 * time.Second

// sandboxMemoryLimit stops a draft test whose heap grows by more than this:
// the sandbox shares the process with production, and a runaway loop would
// otherwise get vCLU killed by the OOM killer within seconds. A single Go call
// (e.g. table.concat of huge strings) can still overshoot it.
var sandboxMemoryLimit = defaultSandboxMemoryLimit()

// defaultSandboxMemoryLimit is 256 MB, or 15% of RAM on smaller machines
// (the peak can reach about twice the limit), but not below 64 MB.
func defaultSandboxMemoryLimit() uint64 {
	limit := uint64(256 << 20)
	if total := stats.TotalRAM(); total > 0 && total*15/100 < limit {
		limit = max(total*15/100, 64<<20)
	}
	return limit
}

var errSandboxMemory = errors.New("sandbox memory limit exceeded")

// heapBytes reads the heap size (garbage included) without stopping the world.
func heapBytes() uint64 { return readMetric("/memory/classes/heap/objects:bytes") }

// liveBytes is the heap the last GC found alive; allocations made during or
// after that GC do not count.
func liveBytes() uint64 { return readMetric("/gc/heap/live:bytes") }

// allocatedBytes is the total ever allocated on the heap.
func allocatedBytes() uint64 { return readMetric("/gc/heap/allocs:bytes") }

func readMetric(name string) uint64 {
	s := []metrics.Sample{{Name: name}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s[0].Value.Uint64()
}

func memoryError(limit uint64) error {
	return fmt.Errorf("%w (%d MB): the draft allocates without bound", errSandboxMemory, limit>>20)
}

// guardForcedGCs counts GCs forced by guardMemory (for tests).
var guardForcedGCs atomic.Int64

// guardMemory cancels ctx when the heap grows past limit over base (live
// bytes after a GC, see RunScenario). The heap metric counts garbage, so a
// crossing is confirmed with the live heap after a GC; after a false alarm
// the next forced GC waits 250 ms unless the heap passes twice the limit,
// which the normal GC cycle (heap up to about 2x live) does not reach.
func guardMemory(ctx context.Context, cancel context.CancelCauseFunc, limit, base uint64) {
	over := func(h uint64) bool { return h > base && h-base > limit }
	var quietUntil time.Time
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			h := heapBytes()
			if !over(h) || now.Before(quietUntil) && h-base < 2*limit {
				continue
			}
			// the draft keeps allocating during the GC and that counts as live:
			// subtract it, a real leak was over the limit before the GC
			a0 := allocatedBytes()
			runtime.GC()
			guardForcedGCs.Add(1)
			live, during := liveBytes(), allocatedBytes()-a0
			// during also counts the sweep and other goroutines; past 3x the
			// limit live alone decides
			if live > during && over(live-during) || live > base && live-base > 3*limit {
				cancel(errSandboxMemory)
				return
			}
			quietUntil = time.Now().Add(250 * time.Millisecond)
		}
	}
}

const (
	maxStateChanges    = 1000
	maxBlockedCalls    = 100
	maxCluCalls        = 1000
	maxSandboxLogLines = 500
)

// blockedFunctions is the list of Lua functions forbidden in draft code.
var blockedFunctions = []string{
	"os.execute", "os.remove", "os.rename", "os.exit",
	"io.open", "io.read", "io.write", "io.close", "io.popen",
	"loadfile", "dofile",
}

// SandboxEngine runs draft Lua code in an isolated environment.
type SandboxEngine struct {
	runtimePath string               // Lua runtime path (bootstrap_go.lua etc.)
	cluDataPath string               // CLU data path (a/ directory with om.lua, user.lua)
	serverDir   string               // server dir (for modules, proxy files, imports)
	live        liveSnapshot         // the last live object snapshot, for a busy runtime
	ws          *workspace.Workspace // workspace for reading drafts
	// objectSource returns SandboxObjects.export() of the live runtime
	objectSource func() (string, error)
	media        vclulua.MediaResolver // the media library, for "media:<name>"
	chunksMu     sync.Mutex
	chunksIdle   *time.Timer // drops the compiled runtime files when no draft test ran for a while
	runs         int         // runs going on, which keep the compiled runtime files
}

// runtimeChunksIdle is how long compiled runtime files (~50 MB) are kept after the last draft test.
var runtimeChunksIdle = 10 * time.Minute

var dropRuntimeChunks = vclulua.DropRuntimeChunks // a var for tests

// runStarted keeps the compiled runtime files while a run goes on.
func (se *SandboxEngine) runStarted() {
	se.chunksMu.Lock()
	defer se.chunksMu.Unlock()
	se.runs++
	if se.chunksIdle != nil {
		se.chunksIdle.Stop()
	}
}

// runEnded starts the idle wait after which the last run's compiled runtime files are dropped.
func (se *SandboxEngine) runEnded() {
	se.chunksMu.Lock()
	defer se.chunksMu.Unlock()
	if se.runs--; se.runs == 0 {
		se.chunksIdle = time.AfterFunc(runtimeChunksIdle, dropRuntimeChunks)
	}
}

// NewSandboxEngine creates a new sandbox engine.
func NewSandboxEngine(runtimePath, cluDataPath, serverDir string, ws *workspace.Workspace) *SandboxEngine {
	return &SandboxEngine{
		runtimePath: runtimePath,
		cluDataPath: cluDataPath,
		serverDir:   serverDir,
		ws:          ws,
	}
}

// RunDraft executes one or more draft files in the sandbox and returns the result.
func (se *SandboxEngine) RunDraft(draftPaths []string, injectEvents []InjectEvent) (*SandboxResult, error) {
	return se.RunScenario(draftPaths, SandboxScenario{Events: injectEvents})
}

// RunScenario loads the drafts, injects events and runs the scenario steps.
func (se *SandboxEngine) RunScenario(draftPaths []string, sc SandboxScenario) (*SandboxResult, error) {
	start := time.Now()
	for _, p := range draftPaths {
		if err := se.ws.CheckDraftPath(p); err != nil {
			return nil, err
		}
	}

	result := &SandboxResult{
		Env:          "sandbox",
		StateChanges: []StateChange{},
		BlockedCalls: []BlockedCall{},
		CluCalls:     []CluCall{},
		Logs:         []string{},
		Errors:       []string{},
	}

	// Two time limits (sandbox_budget.go) and a memory guard
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	budget := newSandboxBudget(cancel)
	defer budget.stop()
	memLimit := sandboxMemoryLimit
	// compiled runtime files are shared by every run; warm first so the base counts them
	budget.enter(phaseRuntime)
	se.runStarted()
	vclulua.WarmRuntimeChunks(se.runtimePath)
	budget.enter(phaseGC)
	runtime.GC() // a base without leftover garbage, the same every run
	go guardMemory(ctx, cancel, memLimit, liveBytes())

	done := make(chan error, 1)
	go func() {
		err := se.runScenario(ctx, budget, draftPaths, sc, result, memLimit)
		se.runEnded() // when the Lua stops, also after a limit
		done <- err
	}()

	// limitErr is the error of whichever limit cancelled ctx, if any.
	limitErr := func() error {
		switch cause := context.Cause(ctx); {
		case errors.Is(cause, errSandboxMemory):
			return memoryError(memLimit)
		case errors.Is(cause, errSandboxStart):
			return budget.startError()
		case errors.Is(cause, errSandboxDraft):
			return fmt.Errorf("%w (%s)", errSandboxDraft, budget.limits[1])
		default:
			return cause // nil while ctx runs
		}
	}

	select {
	case err := <-done:
		result.Timing = budget.timing() // before DurationMs, so the phases fit in it
		result.DurationMs = time.Since(start).Milliseconds()
		if errors.Is(context.Cause(ctx), errSandboxMemory) {
			err = limitErr()
			debug.FreeOSMemory()
		} else if lerr := limitErr(); err != nil && errors.Is(lerr, errSandboxDraft) {
			err = fmt.Errorf("%v: %w", lerr, err) // keeps where the draft stopped
		} else if err != nil && lerr != nil {
			err = lerr
		}
		if err != nil {
			result.Errors = append(result.Errors, err.Error())
		} else {
			result.Success = len(result.Errors) == 0
		}
		return result, nil

	case <-ctx.Done():
		// The context aborts Lua and advance; result is only safe to read once
		// the goroutine has returned.
		budget.freeze() // the memory guard's cancel does not go through the budget
		timeoutErr := limitErr().Error()
		if errors.Is(context.Cause(ctx), errSandboxMemory) {
			defer debug.FreeOSMemory()
		}
		select {
		case <-done:
			result.Errors = append(result.Errors, timeoutErr)
		case <-time.After(time.Second):
			result = &SandboxResult{Env: "sandbox", Errors: []string{timeoutErr}}
		}
		result.Success = false
		result.Timing = budget.timing()
		result.DurationMs = time.Since(start).Milliseconds()
		return result, nil
	}
}

// sandboxRun is one scenario: the virtual clock, KV and recorded calls outlive
// a reload step, the Lua state and its timers do not.
type sandboxRun struct {
	memLimit uint64 // heap growth that stops the scenario
	ctx      context.Context
	clocks   *sandboxBudget // the start and draft time limits
	se       *SandboxEngine
	drafts   []string
	result   *SandboxResult
	clock    *sandboxClock
	kv       *sandboxKV
	objects  string // JSON array of object descriptors
	house    sandboxHouse
	timezone string // datetime.setTimezone of the live runtime or the scenario
	budget   int    // timer callbacks left for the scenario
	// callbacks counts top-level calls into Lua (__go_callback_seq): loads, events, steps, timers
	callbacks uint64
	// loggedErrors are Logger:error messages; new ones during a step fail it
	loggedErrors []string
	timers       *sandboxTimers
	history      *history.Store // per scenario; survives a reload step
	snapshot     map[string]any
	loads        int
	verbose      bool // keep what the runtime prints at start-up
	startup      bool // in load() until the drafts load: print output is the runtime's
}

// runScenario does the actual sandbox execution (called in goroutine).
func (se *SandboxEngine) runScenario(ctx context.Context, budget *sandboxBudget, draftPaths []string, sc SandboxScenario, result *SandboxResult, memLimit uint64) error {
	at := time.Now()
	if !sc.At.IsZero() {
		at = sc.At
	}
	run := &sandboxRun{
		memLimit: memLimit,
		ctx:      ctx,
		clocks:   budget,
		budget:   maxCallbacksPerScenario,
		se:       se,
		drafts:   productionOrder(draftPaths),
		result:   result,
		clock:    &sandboxClock{now: at},
		kv:       newSandboxKV(),
		verbose:  sc.Verbose,
	}
	run.history = history.New(history.DefaultConfig(), run.clock.Now)
	run.clocks.enter(phaseObjects)
	if err := run.resolveObjects(sc.Fixtures, sc.CanRead); err != nil {
		return err
	}
	if sc.Timezone != "" {
		run.timezone = sc.Timezone
	}

	L, err := run.load()
	if L != nil {
		defer func() { L.Close() }()
	}
	if err != nil {
		return err
	}

	// Inject events on EventBus
	cluMark := len(result.CluCalls)
	for _, evt := range sc.Events {
		run.callbacks++
		run.loggedErrors = run.loggedErrors[:0]
		if err := se.injectEvent(L, evt); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("event injection failed: %v", err))
		}
		for _, e := range run.loggedErrors {
			result.Errors = append(result.Errors, fmt.Sprintf("event %s: %s", evt.Name, e))
		}
	}

	if L, err = run.runSteps(L, sc.Steps, cluMark); err != nil {
		return err
	}

	// Compute state changes (diff snapshot vs current)
	result.StateChanges = se.diffState(L, run.snapshot)
	return nil
}

// load builds a fresh Lua state: bootstrap, om.lua, proxies, integration
// objects, then the drafts. The first load also takes the state snapshot.
// Up to the drafts it runs on the start clock, also on a reload.
func (run *sandboxRun) load() (*lua.LState, error) {
	se, result := run.se, run.result
	run.loads++
	run.clocks.startBuild()
	run.startup = true
	defer func() { run.startup = false }()

	// 1. Create isolated Lua state; the scenario timeout aborts running Lua
	L := lua.NewState()
	L.SetContext(run.ctx)
	vclulua.RegisterErrorLevel(L)

	// Disable dangerous globals
	L.SetGlobal("dofile", lua.LNil)
	L.SetGlobal("loadfile", lua.LNil)
	vclulua.InstallRuntimeLoader(L, se.runtimePath) // runtime files run from compiled chunks

	L.SetGlobal("_VCLU_RUNTIME_PATH", lua.LString(se.runtimePath))
	L.SetGlobal("_CLU", lua.LString("VCLU"))
	L.SetGlobal("_SANDBOX", lua.LTrue)

	// 2. Register sandbox-specific print (captures output)
	L.SetGlobal("print", L.NewFunction(func(L *lua.LState) int {
		args := make([]string, L.GetTop())
		for i := 1; i <= L.GetTop(); i++ {
			args[i-1] = L.Get(i).String()
		}
		msg := strings.Join(args, "\t")
		if run.startup && !run.verbose && !isLoggerWarning(msg) {
			return 0
		}
		if len(result.Logs) < maxSandboxLogLines {
			result.Logs = append(result.Logs, msg)
		}
		return 0
	}))

	// 3. Virtual clock and timers: time stands still, timers fire only on advance
	run.timers = newSandboxTimers(run.clock)
	run.timers.ctx, run.timers.budget, run.timers.seq = run.ctx, &run.budget, &run.callbacks
	if err := run.timers.install(L); err != nil {
		return L, fmt.Errorf("sandbox clock: %w", err)
	}

	// Pure libraries (json, xml, datetime, color) as in production; no side effects
	vclulua.RegisterParserFunctions(L)
	vclulua.RegisterSceneFunctions(L) // :scene() on a dashboard checks its drawing in Go
	vclulua.RegisterHistoryFunctions(L, run.history)

	// 4. Register blocked stubs for side-effect systems
	se.registerBlockedStubs(L, result, run.memLimit)
	run.registerRuntime(L)

	// 5. In-memory KV, shared by every load of this scenario
	run.kv.install(L)

	// 6. Register parser stubs
	L.SetGlobal("__go_parse_config_txt", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LString("{}"))
		return 1
	}))
	L.SetGlobal("__go_parse_om_file", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LString("{}"))
		return 1
	}))

	// 7. Load bootstrap (initializes core Lua modules: Logger, EventBus, CLU, etc.)
	bootstrapPath := se.runtimePath + "/bootstrap_go.lua"
	if err := vclulua.DoRuntimeFile(L, bootstrapPath); err != nil {
		return L, fmt.Errorf("bootstrap failed: %w", err)
	}

	if err := L.DoString(sandboxStopMQTTPollerLua); err != nil {
		return L, fmt.Errorf("sandbox MQTT poller: %w", err)
	}

	// 8. Logger prints, and print is captured above; __sandbox_log is for
	// messages from the sandbox itself
	L.SetGlobal("__sandbox_log", L.NewFunction(func(L *lua.LState) int {
		msg := L.CheckString(1)
		if len(result.Logs) < maxSandboxLogLines {
			result.Logs = append(result.Logs, msg)
		}
		return 0
	}))

	// 8b. Errors the runtime only logs (a failing EventBus/StateBus handler)
	// are collected so a scenario step that causes one fails. The list is
	// emptied before every step, so the cap applies per step.
	L.SetGlobal("__sandbox_error", L.NewFunction(func(L *lua.LState) int {
		if len(run.loggedErrors) < maxBlockedCalls {
			run.loggedErrors = append(run.loggedErrors, L.CheckString(1))
		}
		return 0
	}))
	if err := L.DoString(sandboxLoggerHookLua); err != nil {
		return L, fmt.Errorf("sandbox logger: %w", err)
	}
	// production loads plugins before user.lua; here they are stand-ins
	if err := run.installPlugins(L); err != nil {
		return L, fmt.Errorf("sandbox plugins: %w", err)
	}
	if err := run.applyHouseBeforeOM(L); err != nil {
		return L, fmt.Errorf("sandbox house: %w", err)
	}

	// 9. package.path, user.lua, then om.lua: the order of LoadCLUData, since
	// om.lua event bindings may reference functions from user.lua
	run.clocks.enter(phaseOM)
	packageScript := fmt.Sprintf(`package.path = "%s/?.lua;" .. package.path`, se.cluDataPath)
	if err := L.DoString(packageScript); err != nil {
		log.Printf("[SANDBOX] failed to set package.path: %v", err)
	}
	if err := L.DoString(sandboxLoadUserLua); err != nil {
		log.Printf("[SANDBOX] failed to load user.lua: %v", err)
	}

	// 10. Load om.lua (creates CLU objects — safe, in-memory only)
	omPath := se.cluDataPath + "/om.lua"
	if err := L.DoFile(omPath); err != nil {
		return L, fmt.Errorf("om.lua failed: %w", err)
	}

	// 11. Init SYSTEM (fires EVENT_ON_INIT — handlers run with blocked stubs)
	if err := L.DoString("SYSTEM.Init()"); err != nil {
		return L, fmt.Errorf("SYSTEM.Init failed: %w", err)
	}

	// 11b. Proxy files register CLU objects (CLU220000592.DOU4992...) as in
	// production; they are only read here, never regenerated.
	proxies, _ := filepath.Glob(filepath.Join(config.GetOMFilesDir(se.serverDir), "proxy_*.lua"))
	for _, p := range proxies {
		if err := L.DoFile(p); err != nil {
			result.Logs = append(result.Logs, fmt.Sprintf("[WARN] %s skipped: %v", filepath.Base(p), err))
		}
	}
	if err := run.applyHouseAfterProxies(L); err != nil {
		return L, fmt.Errorf("sandbox house: %w", err)
	}

	// 11c. Integration objects (satel.zone.N...) from the live snapshot or fixtures
	run.clocks.enter(phaseObjects)
	if err := run.loadObjects(L); err != nil {
		return L, err
	}
	run.clocks.enter(phaseRuntime)

	// 11d. Zone of the live runtime (set by modules/init.lua there), so drafts
	// see the same local hour without loading init.lua
	if run.timezone != "" {
		fn := L.GetField(L.GetGlobal("datetime"), "setTimezone")
		if err := L.CallByParam(lua.P{Fn: fn, NRet: 0, Protect: true}, lua.LString(run.timezone)); err != nil {
			return L, fmt.Errorf("timezone %q: %w", run.timezone, err)
		}
	}

	// 11e. Read-only copies of the house's calendars, in the zone above
	if err := run.installCalendars(L); err != nil {
		return L, fmt.Errorf("sandbox calendars: %w", err)
	}

	// 12. Take state snapshot BEFORE loading draft (for state_changes diff)
	if run.snapshot == nil {
		run.snapshot = se.takeStateSnapshot(L)
	}

	// 13. Load draft files
	// package.path MUST mirror production (pkg/lua.LoadUserModules): the root is the
	// modules/ directory itself, so modules/dashboards/home.lua is require("dashboards/home").
	// Anchoring one level higher would make the sandbox accept require paths that fail in
	// production (and reject ones that work) — a green draft_test would prove nothing.
	//
	// Drafts come first so they shadow production; production is appended so a draft can
	// require() a module that exists only in production and has not been drafted.
	draftModulesDir := se.ws.GetDraftFullPath("modules")
	prodModulesDir := filepath.Join(se.serverDir, "modules")
	draftPackagePath := fmt.Sprintf(
		`package.path = "%s/?.lua;%s/?/init.lua;%s/?.lua;%s/?/init.lua;" .. package.path`,
		draftModulesDir, draftModulesDir, prodModulesDir, prodModulesDir)
	if err := L.DoString(draftPackagePath); err != nil {
		log.Printf("[SANDBOX] failed to set draft package.path: %v", err)
	}
	before := vclulua.LoadedModules(L)
	run.startup = false
	run.callbacks++
	run.clocks.enter(phaseDraft)
	for _, dp := range run.drafts {
		// as in LuaEngine.LoadUserModules: a module acts as itself
		name := strings.TrimSuffix(filepath.Base(dp), ".lua")
		restore := vclulua.WithStateContext(L, "lua", "automation:module:"+name, "")
		var err error
		if dp == "modules/init.lua" {
			err = L.DoFile(se.ws.GetDraftFullPath(dp))
		} else {
			// as require() names it, so an init.lua draft that requires it runs it once
			modName := strings.TrimSuffix(strings.TrimPrefix(dp, "modules/"), ".lua")
			if before[modName] {
				result.Logs = append(result.Logs, fmt.Sprintf("[WARN] %s has a runtime module's name: require(%q) keeps the runtime one", dp, modName))
			}
			_, err = vclulua.RunModule(L, se.ws.GetDraftFullPath(dp), modName, before)
		}
		restore()
		if err != nil {
			return L, fmt.Errorf("draft %s load failed: %w", dp, err)
		}
	}
	// what production runs once every module loaded (LoadUserModules, the post-load hook);
	// its lines are the runtime's, as at start-up (exposeRegistry logs every object)
	run.startup = true
	if err := L.DoString(sandboxAfterModules); err != nil {
		return L, fmt.Errorf("after the modules loaded: %w", err)
	}
	// the CLUs report once the modules loaded (triggerAutoSubscribe): the house's last values
	if err := run.seedCLU(L); err != nil {
		return L, fmt.Errorf("sandbox CLU values: %w", err)
	}
	return L, nil
}

// sandboxAfterModules mirrors LuaEngine.LoadUserModules (OutputGuard.prune after a load
// without failures; a failed draft has returned above) and the post-load exposeRegistry().
const sandboxAfterModules = `OutputGuard.prune()
exposeRegistry()`

// productionOrder sorts drafts as LoadUserModules loads modules: init.lua first, then the
// files of modules/ by name; drafts in subdirectories (loaded by require there) come last.
func productionOrder(paths []string) []string {
	rank := func(p string) int {
		switch {
		case p == "modules/init.lua":
			return 0
		case strings.Count(p, "/") == 1:
			return 1
		default:
			return 2
		}
	}
	out := slices.Clone(paths)
	slices.SortStableFunc(out, func(a, b string) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(a, b)
	})
	return out
}

// isLoggerWarning tells a Logger:warn or Logger:error line (LoggerGo's level tag), kept
// from the start-up too.
func isLoggerWarning(msg string) bool {
	return strings.HasPrefix(msg, "[WARN] ") || strings.HasPrefix(msg, "[ERROR] ")
}

// registerBlockedStubs registers __go_* stubs that log blocked calls.
func (se *SandboxEngine) registerBlockedStubs(L *lua.LState, result *SandboxResult, memLimit uint64) {
	blocked := func(callType string) *lua.LFunction {
		return L.NewFunction(func(L *lua.LState) int {
			if len(result.BlockedCalls) < maxBlockedCalls {
				args := make(map[string]any)
				for i := 1; i <= L.GetTop(); i++ {
					key := fmt.Sprintf("arg%d", i)
					args[key] = luaValueToGo(L.Get(i))
				}
				result.BlockedCalls = append(result.BlockedCalls, BlockedCall{
					Type: callType,
					Args: args,
				})
			}
			// Return error to caller
			L.Push(lua.LFalse)
			L.Push(lua.LString("blocked: sandbox mode"))
			return 2
		})
	}

	// a paired Matter device's command (pkg/matter/controller)
	L.SetGlobal("__go_matterctl_cmd", blocked("matter.command"))

	// MQTT stubs
	L.SetGlobal("__go_mqtt_connect", blocked("mqtt.connect"))
	L.SetGlobal("__go_mqtt_disconnect", blocked("mqtt.disconnect"))
	L.SetGlobal("__go_mqtt_publish", blocked("mqtt.publish"))
	L.SetGlobal("__go_mqtt_subscribe", blocked("mqtt.subscribe"))
	L.SetGlobal("__go_mqtt_unsubscribe", blocked("mqtt.unsubscribe"))
	L.SetGlobal("__go_mqtt_is_connected", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LFalse)
		return 1
	}))
	L.SetGlobal("__go_mqtt_poll", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNil)
		return 1
	}))
	L.SetGlobal("__go_mqtt_stats", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LString(`{"connected":false}`))
		return 1
	}))

	// GPIO stubs
	L.SetGlobal("__go_gpio_setup", blocked("gpio.setup"))
	L.SetGlobal("__go_gpio_write", blocked("gpio.write"))
	L.SetGlobal("__go_gpio_toggle", blocked("gpio.toggle"))
	L.SetGlobal("__go_gpio_release", blocked("gpio.release"))
	L.SetGlobal("__go_gpio_read", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNumber(0))
		L.Push(lua.LNil)
		return 2
	}))
	// No __go_gpio_poll: without it bootstrap skips the 50 ms input poller,
	// which would only burn timer callbacks on every advance step.
	L.SetGlobal("__go_gpio_stats", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LString(`{"inputs":0,"outputs":0}`))
		return 1
	}))

	// HTTP: refused as an unreachable host is, status 0 and the error in production's shape;
	// an async request's error arrives on its first poll
	httpRefused := func(L *lua.LState) int {
		L.Push(lua.LNumber(0))
		L.Push(lua.LString(""))
		L.Push(lua.LString("{}"))
		L.Push(lua.LString("blocked: sandbox mode"))
		L.Push(lua.LString("{}"))
		return 5
	}
	httpRequest, httpAsync := blocked("http.request"), blocked("http.async_request")
	L.SetGlobal("__go_http_request", L.NewFunction(func(L *lua.LState) int {
		httpRequest.GFunction(L)
		L.SetTop(0)
		return httpRefused(L)
	}))
	httpPending := map[string]bool{}
	L.SetGlobal("__go_http_async_request", L.NewFunction(func(L *lua.LState) int {
		id := L.CheckString(2)
		httpAsync.GFunction(L)
		if len(httpPending) < maxBlockedCalls {
			httpPending[id] = true
		}
		return 0
	}))
	L.SetGlobal("__go_http_get_async_response", L.NewFunction(func(L *lua.LState) int {
		id := L.CheckString(1)
		if !httpPending[id] {
			L.Push(lua.LNil)
			return 1
		}
		delete(httpPending, id)
		return httpRefused(L)
	}))

	// HTTP server stubs
	L.SetGlobal("__go_http_server_start", blocked("http_server.start"))
	L.SetGlobal("__go_http_server_stop", blocked("http_server.stop"))
	L.SetGlobal("__go_http_server_is_running", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LFalse)
		return 1
	}))
	L.SetGlobal("__go_http_server_add_endpoint", blocked("http_server.add_endpoint"))
	L.SetGlobal("__go_http_server_remove_endpoint", L.NewFunction(func(L *lua.LState) int {
		return 0
	}))
	L.SetGlobal("__go_http_server_poll", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNil)
		return 1
	}))
	L.SetGlobal("__go_http_server_respond", L.NewFunction(func(L *lua.LState) int {
		return 0
	}))
	L.SetGlobal("__go_http_server_get_callback", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNil)
		return 1
	}))

	// Modbus: the request is refused as a dead device would be, its error arrives on the next poll
	var modbusRefused []string
	modbusRequest := blocked("modbus.request")
	L.SetGlobal("__go_modbus_request", L.NewFunction(func(L *lua.LState) int {
		modbusRequest.GFunction(L)
		modbusRefused = append(modbusRefused, L.CheckString(1))
		L.Push(lua.LTrue)
		L.Push(lua.LNil)
		return 2
	}))
	L.SetGlobal("__go_modbus_poll_async", L.NewFunction(func(L *lua.LState) int {
		id := ""
		if len(modbusRefused) > 0 {
			id, modbusRefused = modbusRefused[0], modbusRefused[1:]
		}
		L.Push(lua.LString(id))
		return 1
	}))
	L.SetGlobal("__go_modbus_get_response", L.NewFunction(func(L *lua.LState) int {
		L.CheckString(1)
		L.Push(lua.LNil)
		L.Push(lua.LString("blocked: sandbox mode"))
		return 2
	}))
	L.SetGlobal("__go_modbus_stats", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LString(`{"requests":0,"errors":0,"targets":[],"open":0,"uncollected":0}`))
		return 1
	}))

	// MQTT lifecycle events: nothing connects, so there are none
	L.SetGlobal("__go_mqtt_poll_event", L.NewFunction(func(L *lua.LState) int { return 0 }))

	// vclu cloud: notifications and the on/off switch are refused (nil, error as in production);
	// no presence, not paired
	for _, name := range []string{"notify", "set_enabled"} {
		stub := blocked("cloud." + name)
		L.SetGlobal("__go_cloud_"+name, L.NewFunction(func(L *lua.LState) int {
			stub.GFunction(L)
			L.Push(lua.LNil)
			L.Push(lua.LString("blocked: sandbox mode"))
			return 2
		}))
	}

	// a plugin stand-in's method (lua/plugins.lua) and a change to a copy of the house's
	// calendar (lua/calendars.lua): "<kind>:<id>:<method>" with the arguments after those two
	recordCall := func(kind string) *lua.LFunction {
		return L.NewFunction(func(L *lua.LState) int {
			if len(result.BlockedCalls) < maxBlockedCalls {
				args := make(map[string]any)
				for i := 3; i <= L.GetTop(); i++ {
					args[fmt.Sprintf("arg%d", i-2)] = luaValueToGo(L.Get(i))
				}
				result.BlockedCalls = append(result.BlockedCalls, BlockedCall{
					Type: kind + ":" + L.CheckString(1) + ":" + L.CheckString(2),
					Args: args,
				})
			}
			return 0
		})
	}
	// Notify: each notification with the channels it would go to (the code's route or the
	// default), nothing sent
	L.SetGlobal("__sandbox_notify", L.NewFunction(func(L *lua.LState) int {
		var args map[string]any
		if json.Unmarshal([]byte(L.CheckString(1)), &args) == nil && len(result.BlockedCalls) < maxBlockedCalls {
			result.BlockedCalls = append(result.BlockedCalls, BlockedCall{Type: "notify", Args: args})
		}
		return 0
	}))
	L.SetGlobal("__sandbox_plugin_call", recordCall("plugin"))
	L.SetGlobal("__sandbox_calendar_call", recordCall("calendar"))
	L.SetGlobal("__go_cloud_enabled", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LFalse)
		return 1
	}))
	L.SetGlobal("__go_cloud_presence", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNil)
		return 1
	}))
	L.SetGlobal("__go_cloud_objectsChanged", L.NewFunction(func(L *lua.LState) int { return 0 }))
	L.SetGlobal("__go_cloud_pin_locked", L.NewFunction(func(L *lua.LState) int { return 0 }))

	// Satel panel commands; the satel.* objects come from the live snapshot
	for _, name := range []string{"arm", "force_arm", "disarm", "clear_alarm", "set_output"} {
		L.SetGlobal("__go_satel_"+name, blocked("satel."+name))
	}

	// Metrics: arguments checked as in production, no series is kept
	L.SetGlobal("__go_metric_register", L.NewFunction(func(L *lua.LState) int {
		L.CheckString(1)
		L.OptString(2, "")
		L.OptInt(3, 60)
		L.OptBool(4, false)
		L.OptString(5, "")
		return 0
	}))

	// HomeKit stub
	L.SetGlobal("__go_homekit_notify", blocked("homekit.notify"))

	// CLU commands are recorded, not sent; a reply-expecting call gets nil
	record := func(L *lua.LState) int {
		if len(result.CluCalls) < maxCluCalls {
			result.CluCalls = append(result.CluCalls, CluCall{
				Target: L.CheckString(1),
				Script: L.CheckString(2),
			})
		} else {
			result.CluCallsDropped++
		}
		return 0
	}
	L.SetGlobal("__go_send_command", L.NewFunction(record))
	L.SetGlobal("__go_send_command_noreply", L.NewFunction(record))

	// Client push stub
	L.SetGlobal("__go_client_push_notify", L.NewFunction(func(L *lua.LState) int {
		return 0
	}))

	// One string.rep can allocate gigabytes before the memory guard looks;
	// a quarter of the budget leaves room for the next concatenation
	if strT, ok := L.GetGlobal("string").(*lua.LTable); ok {
		rep := strT.RawGetString("rep")
		strT.RawSetString("rep", L.NewFunction(func(L *lua.LState) int {
			if n := L.OptInt64(2, 0); n > 0 && int64(len(L.CheckString(1)))*n > int64(memLimit/4) {
				L.RaiseError("%v: string.rep of %d bytes", errSandboxMemory, int64(len(L.CheckString(1)))*n)
			}
			L.Insert(rep, 1)
			L.Call(L.GetTop()-1, lua.MultRet)
			return L.GetTop()
		}))
	}

	// Processes and file writes; reads only of files vclu_read_file shows and modules' data
	if osT, ok := L.GetGlobal("os").(*lua.LTable); ok {
		for _, name := range []string{"execute", "exit", "remove", "rename", "tmpname", "setenv"} {
			osT.RawSetString(name, blocked("os."+name))
		}
	}
	if ioT, ok := L.GetGlobal("io").(*lua.LTable); ok {
		ioT.RawSetString("popen", blocked("io.popen"))
		ioT.RawSetString("tmpfile", blocked("io.tmpfile"))
		// passThrough calls orig with the caller's arguments, unless block says otherwise
		passThrough := func(name string, block func(L *lua.LState) bool) {
			orig, stub := ioT.RawGetString(name), blocked("io."+name)
			ioT.RawSetString(name, L.NewFunction(func(L *lua.LState) int {
				if block(L) {
					return stub.GFunction(L)
				}
				L.Insert(orig, 1)
				L.Call(L.GetTop()-1, lua.MultRet)
				return L.GetTop()
			}))
		}
		unreadable := func(L *lua.LState) bool {
			name, ok := L.Get(1).(lua.LString)
			return ok && !sandboxReadable(se.serverDir, string(name))
		}
		passThrough("open", func(L *lua.LState) bool {
			return strings.ContainsAny(L.OptString(2, "r"), "wa+") || unreadable(L)
		})
		passThrough("lines", unreadable)
		passThrough("input", unreadable)
		passThrough("output", func(L *lua.LState) bool { _, name := L.Get(1).(lua.LString); return name })
	}
}

// sandboxReadable: a draft reads what vclu_read_file shows (mcpAllowedPath) and the data files
// of modules and drafts; never the secrets, nothing outside the data directory or behind a symlink.
func sandboxReadable(serverDir, name string) bool {
	root, err := filepath.EvalSymlinks(serverDir)
	if err != nil {
		return false
	}
	abs, err := filepath.Abs(name)
	if err != nil {
		return false
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	} else if dir, derr := filepath.EvalSymlinks(filepath.Dir(abs)); derr == nil {
		abs = filepath.Join(dir, filepath.Base(abs)) // a missing file fails as in production
	} else {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	if mcpAllowedPath(rel) {
		return true
	}
	switch filepath.Base(rel) {
	case ".vclu.json", "keys.json", "plugin_secrets.json":
		return false
	}
	return strings.HasPrefix(rel, "modules/") || strings.HasPrefix(rel, "workspace/drafts/")
}

// takeStateSnapshot captures the current state of all registry objects.
func (se *SandboxEngine) takeStateSnapshot(L *lua.LState) map[string]any {
	snapshot := make(map[string]any)

	// Call _registry:toJSON() to get state
	err := L.DoString(`__sandbox_snapshot = _registry:toJSON()`)
	if err != nil {
		log.Printf("[SANDBOX] failed to take snapshot: %v", err)
		return snapshot
	}

	jsonStr := L.GetGlobal("__sandbox_snapshot")
	L.SetGlobal("__sandbox_snapshot", lua.LNil)

	if jsonStr == lua.LNil {
		return snapshot
	}

	// Parse the JSON array
	var devices []struct {
		Path  string `json:"path"`
		State any    `json:"state"`
	}
	if err := json.Unmarshal([]byte(jsonStr.String()), &devices); err != nil {
		log.Printf("[SANDBOX] failed to parse snapshot: %v", err)
		return snapshot
	}

	for _, d := range devices {
		snapshot[d.Path] = d.State
	}
	return snapshot
}

// diffState compares current state against the snapshot.
func (se *SandboxEngine) diffState(L *lua.LState, snapshot map[string]any) []StateChange {
	var changes []StateChange

	// Get current state
	current := se.takeStateSnapshot(L)

	paths := make([]string, 0, len(current))
	for path := range current {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		newVal := current[path]
		oldVal, existed := snapshot[path]
		if !existed || !stateEqual(oldVal, newVal) {
			if len(changes) < maxStateChanges {
				changes = append(changes, StateChange{
					Path:     path,
					OldValue: oldVal,
					NewValue: newVal,
				})
			}
		}
	}

	return changes
}

// stateEqual compares two state values.
func stateEqual(a, b any) bool {
	// Compare as JSON for type-safe comparison
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// injectEvent emits an event on the sandbox EventBus.
func (se *SandboxEngine) injectEvent(L *lua.LState, evt InjectEvent) error {
	// Convert data to Lua table
	dataJSON, err := json.Marshal(evt.Data)
	if err != nil {
		return fmt.Errorf("failed to marshal event data: %w", err)
	}

	return runLuaChunk(L, sandboxInjectEventLua, lua.LString(evt.Name), lua.LString(dataJSON))
}

// luaValueToGo converts a Lua value to a Go value for JSON serialization.
// Cyclic or oversized tables come back as an error string, never recurse forever.
func luaValueToGo(val lua.LValue) any {
	v, err := vclulua.LuaToGo(val)
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return v
}

// ValidateDraft checks Lua syntax and blocklist.
func ValidateDraft(content string) *ValidationReport {
	report := &ValidationReport{
		Valid:    true,
		Errors:   []string{},
		Warnings: []string{},
	}

	// 1. Parse AST
	_, err := luaparse.Parse(strings.NewReader(content), "draft")
	if err != nil {
		report.Valid = false
		report.Errors = append(report.Errors, fmt.Sprintf("syntax error: %v", err))
		return report // no point checking blocklist if syntax is broken
	}

	// 2. Check blocklist (simple string scan — catches both calls and references)
	for _, fn := range blockedFunctions {
		if strings.Contains(content, fn) {
			report.Valid = false
			report.Errors = append(report.Errors, fmt.Sprintf("forbidden function: %s", fn))
		}
	}

	// 3. Check for raw require (warn only — some requires are OK)
	if strings.Contains(content, "require") {
		// Allow require for modules in the project
		lines := strings.Split(content, "\n")
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.Contains(trimmed, "require") && !strings.HasPrefix(trimmed, "--") {
				// Warn about require usage
				report.Warnings = append(report.Warnings, fmt.Sprintf("line %d: require() used — ensure module is in modules/ directory", i+1))
			}
		}
	}

	// 4. Alarms, locks and gates sent to the cloud without a PIN or a confirmation (warn only)
	report.Warnings = append(report.Warnings, remoteWarnings(content)...)

	return report
}
