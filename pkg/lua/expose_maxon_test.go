package lua

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// expose():maxOn(s) (#417): an output is switched off s after it went on, whoever switched it
// on, also across a restart and a Lua reload. A fake CLU keeps the relay and can go offline;
// the guard's tick runs on a virtual clock.

const maxOnHarness = `
	TICKS = { list = {} }
	__go_setInterval = function(fn, ms) TICKS.ms = ms; table.insert(TICKS.list, fn); return #TICKS.list end
	function tick() for i, fn in ipairs(TICKS.list) do fn() end end
	LOGS = {}
	for i, lvl in ipairs({ "info", "warn", "error" }) do
		Logger[lvl] = function(self, fmt, ...) LOGS[#LOGS + 1] = lvl .. " " .. Logger:format(fmt, ...) end
	end
	function logs() local s = table.concat(LOGS, "\n"); LOGS = {}; return s end
	NOTES = {}
	__go_cloud_notify = function(json) table.insert(NOTES, JSON.decode(json)); return true end
	function notes()
		local out = {}
		for i, n in ipairs(NOTES) do out[i] = n.title .. "|" .. tostring(n.tag) end
		NOTES = {}
		return table.concat(out, ";")
	end
	-- the CLU: commands go to Go (recorded across reloads), the relay follows them unless offline
	CLU = { address = "192.168.0.5", relay = 0, offline = false }
	function CLU:executeNoReply(m, script)
		__go_send_command_noreply(self.address, script)
		if self.offline then return end
		if script:find(":execute%(1") then self.relay = 1 elseif script:find(":execute%(2") then self.relay = 0 end
	end
	function CLU:executeAsync(script, done)
		__go_send_command_noreply(self.address, "ask " .. script)
		if self.offline then return done(nil, "timeout") end
		done(tostring(self.relay), nil)
	end
	PUMP = RemoteSwitch:new(CLU, "DOU0001", "pompa")
	registerObject("CLU212345678.DOU0001", PUMP)
	RemoteSubscription.activeSubscriptions["192.168.0.5:1"] = { cluIP = "192.168.0.5", sessionID = 1,
		cluSerial = "CLU212345678", objects = { { objId = "DOU0001", featureIndex = 0 } } }
	-- a report of the CLU (origin grenton); press() is the wall button
	function report(v) RemoteSubscription.handleReport("192.168.0.5", 1, "{" .. v .. "}") end
	function press() CLU.relay = 1; report(1) end
	function entry()
		local e = persist("outputguard"):get("CLU212345678.DOU0001")
		return e and (e.origin .. "@" .. math.floor((e.since - T0) / 1000)) or "none"
	end
`

type maxOnEngine struct {
	*LuaEngine
	clk  *stepClock
	t0   time.Time
	mu   sync.Mutex
	sent []string
}

// newMaxOnEngine starts vCLU on the KV store in dir at the clock's time.
func newMaxOnEngine(t *testing.T, dir string, clk *stepClock, t0 time.Time) *maxOnEngine {
	t.Helper()
	me := &maxOnEngine{LuaEngine: NewLuaEngine(), clk: clk, t0: t0}
	t.Cleanup(me.Close)
	me.SetKVStoreManager(plugins.NewKVStoreManager(dir))
	me.SetCommandNoReplySender(func(ip, script string) error {
		me.mu.Lock()
		me.sent = append(me.sent, script)
		me.mu.Unlock()
		return nil
	})
	me.harness(t)
	return me
}

func (me *maxOnEngine) harness(t *testing.T) {
	t.Helper()
	SetClock(me.state, fixedClockFunc(me.clk.now))
	mustExec(t, me.LuaEngine, maxOnHarness)
	mustExec(t, me.LuaEngine, `T0 = `+strconv.FormatInt(me.t0.UnixMilli(), 10))
}

func (me *maxOnEngine) reload(t *testing.T) {
	t.Helper()
	if err := me.Reinitialize("CLU"); err != nil {
		t.Fatal(err)
	}
	me.harness(t)
}

// advance moves the clock in steps of the guard's tick.
func (me *maxOnEngine) advance(t *testing.T, d time.Duration) {
	t.Helper()
	for d > 0 {
		s := min(time.Second, d)
		me.clk.t = me.clk.t.Add(s)
		d -= s
		mustExec(t, me.LuaEngine, `tick()`)
	}
}

// commands returns the commands sent since the last call, joined with ";".
func (me *maxOnEngine) commands() string {
	me.mu.Lock()
	defer me.mu.Unlock()
	s := strings.Join(me.sent, ";")
	me.sent = nil
	return s
}

func (me *maxOnEngine) exec(t *testing.T, script string) string {
	t.Helper()
	return mustExec(t, me.LuaEngine, script)
}

const offCmd = "DOU0001:execute(2, 0)"

func newMaxOn(t *testing.T) *maxOnEngine {
	t.Helper()
	t0 := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)
	return newMaxOnEngine(t, t.TempDir(), &stepClock{t: t0}, t0)
}

// An ON the CLU reports (a wall button) and an ON from module code are switched off after the
// limit, logged with who switched them on; the start is gone once off.
func TestExposeMaxOn_OffAfterTheLimit(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(1800); report(0); tick(); logs()`)
	if got := me.exec(t, `return TICKS.ms`); got != "1000" {
		t.Fatalf("tick = %s ms, want 1000", got)
	}
	me.exec(t, `press()`)
	if got := me.exec(t, `return entry()`); got != "grenton@0" {
		t.Fatalf("entry after a press = %s, want grenton@0", got)
	}
	me.advance(t, 1799*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("before the limit: %q", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); got != offCmd+";ask DOU0001:get(0)" {
		t.Fatalf("at the limit: %q, want the off and its check", got)
	}
	got := me.exec(t, `return PUMP:getValue() .. "/" .. CLU.relay .. "/" .. entry() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "0/0/none|warn ") || !strings.Contains(got, "maxOn") || !strings.Contains(got, "grenton") {
		t.Errorf("after the limit: %q, want off, no entry and a warning naming grenton", got)
	}

	// from module code
	me.exec(t, `PUMP:switchOn()`)
	me.commands()
	if got := me.exec(t, `return entry()`); got != "lua@1800" {
		t.Fatalf("entry after switchOn = %s, want lua@1800", got)
	}
	me.advance(t, 1800*time.Second)
	got = me.exec(t, `return CLU.relay .. "/" .. entry() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "0/none|warn ") || !strings.Contains(got, "switched on by lua") {
		t.Errorf("module code: %q, want off and a warning naming lua", got)
	}
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Errorf("module code: commands %q", got)
	}
}

// A second ON halfway does not move the deadline; an OFF and a new ON start a new window.
func TestExposeMaxOn_RepeatedOnKeepsTheDeadline(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(600); report(0); press()`)
	me.advance(t, 300*time.Second)
	me.exec(t, `press(); PUMP:switchOn(); expose(PUMP, "switch"):maxOn(600)`)
	me.commands()
	me.advance(t, 300*time.Second)
	if got := me.exec(t, `return CLU.relay .. "/" .. entry()`); got != "0/none" {
		t.Fatalf("at the first deadline: %s, want 0/none", got)
	}
	me.commands()

	// off by hand, then on again: a new window
	me.exec(t, `press()`)
	me.advance(t, 100*time.Second)
	me.exec(t, `CLU.relay = 0; report(0)`)
	if got := me.exec(t, `return entry()`); got != "none" {
		t.Fatalf("after an OFF: %s, want none", got)
	}
	me.advance(t, 100*time.Second)
	me.exec(t, `press()`)
	me.advance(t, 599*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("new window cut short: %q", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Errorf("new window: %q, want the off", got)
	}
}

// After a restart a running window keeps its deadline, an expired one is switched off as soon as
// the CLU's first value comes, and an ON with no start kept starts a new window.
func TestExposeMaxOn_Restart(t *testing.T) {
	dir := t.TempDir()
	t0 := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)
	clk := &stepClock{t: t0}
	a := newMaxOnEngine(t, dir, clk, t0)
	a.exec(t, `PUMP:expose():maxOn(1800); report(0); press()`)
	a.advance(t, 600*time.Second)
	a.Close() // vCLU stops; the relay stays on
	clk.t = clk.t.Add(60 * time.Second)

	b := newMaxOnEngine(t, dir, clk, t0)
	b.exec(t, `PUMP:expose():maxOn(1800); tick()`)
	if got := b.exec(t, `return entry()`); got != "grenton@0" {
		t.Fatalf("kept start = %s, want grenton@0", got)
	}
	// the first value fires no onChange; it is read on the tick
	b.exec(t, `CLU.relay = 1; report(1)`)
	b.advance(t, 1139*time.Second)
	if got := b.commands(); got != "" {
		t.Fatalf("before the original deadline: %q", got)
	}
	b.advance(t, time.Second)
	if got := b.commands(); !strings.HasPrefix(got, offCmd) {
		t.Fatalf("at the original deadline: %q, want the off", got)
	}

	// expired while vCLU was down: off at once after the first value
	b.exec(t, `press()`)
	b.advance(t, 60*time.Second)
	b.Close()
	clk.t = clk.t.Add(time.Hour)
	c := newMaxOnEngine(t, dir, clk, t0)
	c.exec(t, `PUMP:expose():maxOn(1800); tick()`)
	if got := c.commands(); got != "" {
		t.Fatalf("before the first value: %q", got)
	}
	c.exec(t, `CLU.relay = 1; report(1); tick()`)
	if got := c.commands(); !strings.HasPrefix(got, offCmd) {
		t.Fatalf("expired window: %q, want the off at once", got)
	}
	if got := c.exec(t, `return entry() .. "/" .. CLU.relay`); got != "none/0" {
		t.Errorf("after the off: %s", got)
	}

	// on with nothing kept (switched on while vCLU was down): a new window from the first value
	c.Close()
	start := clk.t.Add(time.Minute)
	clk.t = start
	d := newMaxOnEngine(t, dir, clk, start)
	d.exec(t, `PUMP:expose():maxOn(1800); CLU.relay = 1; report(1); tick()`)
	if got := d.exec(t, `return entry()`); got != "grenton@0" {
		t.Fatalf("new window = %s, want grenton@0", got)
	}
	d.advance(t, 1799*time.Second)
	if got := d.commands(); got != "" {
		t.Fatalf("new window cut short: %q", got)
	}
	d.advance(t, time.Second)
	if got := d.commands(); !strings.HasPrefix(got, offCmd) {
		t.Errorf("new window: %q, want the off", got)
	}
}

// A Lua reload during the window switches nothing off and keeps the deadline.
func TestExposeMaxOn_ReloadKeepsTheWindow(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(1800); report(0); press()`)
	me.advance(t, 900*time.Second)
	me.reload(t)
	if got := me.commands(); got != "" {
		t.Fatalf("the reload sent %q", got)
	}
	me.exec(t, `PUMP:expose():maxOn(1800); CLU.relay = 1; report(1); tick()`)
	if got := me.exec(t, `return entry()`); got != "grenton@0" {
		t.Fatalf("after the reload: %s, want grenton@0", got)
	}
	me.advance(t, 899*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("before the deadline: %q", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Errorf("at the deadline: %q, want the off", got)
	}
}

// A start kept for a path no module guards any more is dropped once the modules have loaded
// (not when one failed): guarded again later while on, the output gets a new window.
func TestExposeMaxOn_StaleStartIsPruned(t *testing.T) {
	me := newMaxOn(t)
	dir := t.TempDir()
	mods := filepath.Join(dir, "modules")
	if err := os.MkdirAll(mods, 0o755); err != nil {
		t.Fatal(err)
	}
	module := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(mods, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	load := func() {
		t.Helper()
		me.reload(t)
		me.LoadUserModules(dir)
	}
	module("pompa.lua", `PUMP:expose():maxOn(600)`)
	me.LoadUserModules(dir)
	me.exec(t, `report(0); press()`)
	me.advance(t, 100*time.Second)

	// a module failing to load leaves the starts alone
	module("zepsuty.lua", `error("broken")`)
	module("pompa.lua", `-- maxOn taken out`)
	load()
	if got := me.exec(t, `return entry()`); got != "grenton@0" {
		t.Fatalf("after a failed load: %s, want grenton@0 kept", got)
	}
	if err := os.Remove(filepath.Join(mods, "zepsuty.lua")); err != nil {
		t.Fatal(err)
	}
	load()
	if got := me.exec(t, `return entry()`); got != "none" {
		t.Fatalf("guard removed: %s, want none", got)
	}

	// past the old deadline, the guard comes back while the pump runs
	me.advance(t, 1000*time.Second)
	module("pompa.lua", `PUMP:expose():maxOn(600)`)
	load()
	me.exec(t, `CLU.relay = 1; report(1); tick()`)
	if got := me.exec(t, `return entry()`); got != "grenton@1100" {
		t.Fatalf("guard back: %s, want a new window grenton@1100", got)
	}
	me.advance(t, 599*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("switched off before the new window ended: %q", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Errorf("new window: %q, want the off", got)
	}
}

// An off the CLU does not take (offline) is retried with backoff, logged at error level and
// notified once; the start stays until an OFF, and the notification is replaced when it is off.
func TestExposeMaxOn_FailedOffIsRetried(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(60); report(0); press(); CLU.offline = true; logs()`)
	me.advance(t, 60*time.Second)
	if got := me.commands(); got != offCmd+";ask DOU0001:get(0)" {
		t.Fatalf("at the limit: %q", got)
	}
	got := me.exec(t, `return entry() .. "|" .. notes() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "grenton@0|Output not switched off|maxon:CLU212345678.DOU0001|") ||
		!strings.Contains(got, "error [OutputGuard] CLU212345678.DOU0001: not switched off") || !strings.Contains(got, "timeout") {
		t.Fatalf("after a failed off: %q, want the entry kept, a notification and an error", got)
	}
	// 10 s, then 20 s
	me.advance(t, 9*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("retried before 10 s: %q", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Fatalf("no retry after 10 s: %q", got)
	}
	me.advance(t, 19*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("retried before 20 s more: %q", got)
	}
	me.advance(t, time.Second)
	me.commands()
	got = me.exec(t, `return entry() .. "|" .. notes() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "grenton@0||") || strings.Count(got, "error ") != 2 {
		t.Fatalf("retries: %q, want the entry kept, no second notification, an error each", got)
	}

	// the CLU is back: the next try switches it off and clears the start
	me.exec(t, `CLU.offline = false`)
	me.advance(t, 40*time.Second)
	got = me.exec(t, `return CLU.relay .. "/" .. entry() .. "|" .. notes()`)
	if got != "0/none|Output switched off|maxon:CLU212345678.DOU0001" {
		t.Errorf("back online: %q, want off, no entry and the notification replaced", got)
	}
}

// A VirtualSwitch (and a VirtualDimmer) is guarded the same way.
func TestExposeMaxOn_Virtual(t *testing.T) {
	me := newMaxOn(t)
	got := me.exec(t, `(function()
		SW = VirtualSwitch:new("grzalka")
		DIM = VirtualDimmer:new("led")
		expose(SW, "switch", { id = "grzalka" }):maxOn(120)
		expose(DIM, "dimmer", { id = "led" }):maxOn(60)
		SW:switchOn(); DIM:setValue(0.4)
		local e = persist("outputguard"):get("vclu:grzalka")
		return e.origin .. "/" .. tostring(persist("outputguard"):get("vclu:led") ~= nil)
	end)()`)
	if got != "lua/true" {
		t.Fatalf("entries = %s, want lua/true", got)
	}
	me.advance(t, 30*time.Second)
	me.exec(t, `DIM:setValue(0.8)`) // brighter is no new window
	me.advance(t, 30*time.Second)
	if got := me.exec(t, `return SW:getValue() .. "/" .. DIM:getValue()`); got != "1/0" {
		t.Fatalf("after 60 s: %s, want 1/0", got)
	}
	me.advance(t, 60*time.Second)
	if got := me.exec(t, `return SW:getValue() .. "/" .. tostring(persist("outputguard"):get("vclu:grzalka"))`); got != "0/nil" {
		t.Errorf("after 120 s: %s, want 0/nil", got)
	}
	// :maxOn(false) removes it, unexpose() too
	me.exec(t, `expose(SW, "switch"):maxOn(false); SW:switchOn(); DIM:switchOn(); ExposedObjects:get("vclu:led"):unexpose()`)
	me.advance(t, time.Hour)
	if got := me.exec(t, `return SW:getValue() .. "/" .. DIM:getValue() .. "/" .. tostring(persist("outputguard"):get("vclu:led"))`); got != "1/0.8/nil" {
		t.Errorf("removed guards: %s, want 1/0.8/nil", got)
	}
}

// :maxOn subscribes a Grenton output next to the Sync list.
func TestExposeMaxOn_Subscribes(t *testing.T) {
	me := newMaxOn(t)
	got := me.exec(t, `(function()
		RemoteSubscription.config.enabled = true
		RemoteSubscription.config.whitelist = {}
		local seen = {}
		RemoteSubscription.subscribe = function(ip, batch, serial)
			for i, o in ipairs(batch) do table.insert(seen, serial .. "." .. o.objId) end
			return 7
		end
		PUMP:expose():maxOn(60)
		RemoteSubscription.autoSubscribe()
		return table.concat(seen, ",")
	end)()`)
	if got != "CLU212345678.DOU0001" {
		t.Errorf("subscribed %q, want CLU212345678.DOU0001", got)
	}
}

// Contract: :maxOn(s) on an exposed output switches it off s after any ON; wrong arguments and
// maxOn as an expose()/update() option raise at the caller's line.
func TestContract_ExposeMaxOn(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, remoteDevices)
	for script, want := range map[string]string{
		`mk():maxOn("1800")`:                 "expose:maxOn: expects seconds > 0, or false",
		`mk():maxOn(0)`:                      "expose:maxOn: expects seconds > 0, or false",
		`mk():maxOn(-5)`:                     "expose:maxOn: expects seconds > 0, or false",
		`mk():maxOn(0/0)`:                    "expose:maxOn: expects seconds > 0, or false",
		`mk():maxOn()`:                       "expose:maxOn: expects seconds > 0, or false",
		`mk():maxOn(true)`:                   "expose:maxOn: expects seconds > 0, or false",
		`mk():maxOn(60)`:                     "expose:maxOn: needs an output with switchOff",
		`mk("switch", { maxOn = 60 })`:       "expose: use :maxOn() instead of the option maxOn",
		`mk():update({ maxOn = 60 })`:        "expose: use :maxOn() instead of the option maxOn",
		`PUMP:expose({ maxOn = 60 })`:        "expose: use :maxOn() instead of the option maxOn",
		`expose(PUMP, "switch"):maxOn("x")`:  "expose:maxOn: expects seconds > 0, or false",
		`expose(PUMP, "switch"):maxOn(-0.5)`: "expose:maxOn: expects seconds > 0, or false",
	} {
		_, err := me.Execute(script)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", script, err, want)
			continue
		}
		if !strings.Contains(err.Error(), "<string>:1: "+want) {
			t.Errorf("%s: the error does not blame the caller's line: %v", script, err)
		}
	}

	// valid forms chain; the output goes off after the limit whoever switched it on
	me.exec(t, `
		H = expose(PUMP, "switch", { id = "pompa" })
		assert(H:maxOn(30) == H and H:maxOn(false) == H and H:maxOn(30) == H)
		report(0)
		H:setValue(1)`)
	me.advance(t, 30*time.Second)
	if got := me.exec(t, `return PUMP:getValue() .. "/" .. CLU.relay`); got != "0/0" {
		t.Errorf("setValue then 30 s: %s, want 0/0", got)
	}
	me.exec(t, `press()`)
	me.advance(t, 30*time.Second)
	if got := me.exec(t, `return PUMP:getValue() .. "/" .. CLU.relay`); got != "0/0" {
		t.Errorf("a press then 30 s: %s, want 0/0", got)
	}
}
