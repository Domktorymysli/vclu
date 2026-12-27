package lua

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/notify"
	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// expose():maxOn(s) (#417): an output is switched off s after it went on, whoever switched it
// on, also across a restart and a Lua reload. A fake CLU keeps the relay (with an optional lag,
// as a ramp) and can go offline; timers and the monotonic clock are virtual, the wall clock is
// the step clock and can jump on its own.

const maxOnHarness = `
	MONO = { ms = 0 }
	__go_mono_ms = function() return MONO.ms end
	TICKS = { list = {} }
	-- only the guard's tick runs; other intervals (the subscription's renewals) stay idle
	__go_setInterval = function(fn, ms)
		if TICKS.fail then return -1 end
		if ms ~= OutputGuard.TICK_MS then return 1000 + ms end
		TICKS.ms = ms; table.insert(TICKS.list, fn); return #TICKS.list
	end
	function tick() for i, fn in ipairs(TICKS.list) do fn() end end
	TOUT = { list = {} }
	__go_setTimeout = function(fn, ms) table.insert(TOUT.list, { fn = fn, due = MONO.ms + ms }); return #TOUT.list end
	__go_clearTimer = function(id) if TOUT.list[id] then TOUT.list[id].fn = nil end end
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
	function bodies()
		local out = {}
		for i, n in ipairs(NOTES) do out[i] = n.title .. ": " .. n.body .. "|" .. tostring(n.priority) end
		NOTES = {}
		return table.concat(out, ";")
	end
	-- a CLU: commands go to Go (recorded across reloads) and to SENDS with their time, the relay
	-- follows them unless offline
	SENDS = {}
	FakeCLU = {}
	FakeCLU.__index = FakeCLU
	function FakeCLU.new(id, address) return setmetatable({ id = id, address = address, relay = 0, offline = false }, FakeCLU) end
	CLU = FakeCLU.new("CLU212345678", "192.168.0.5")
	function FakeCLU:executeNoReply(m, script)
		__go_send_command_noreply(self.address, script)
		table.insert(SENDS, self.id .. " " .. script .. "@" .. MONO.ms)
		if self.offline then return end
		if script:find(":execute%(1") then self.relay = 1
		elseif script:find(":execute%(2") then
			if self.lagMs then self.offAt = MONO.ms + self.lagMs else self.relay = 0 end
		end
	end
	function FakeCLU:executeAsync(script, done)
		if self.throwAsk then error("no socket") end
		__go_send_command_noreply(self.address, "ask " .. script)
		table.insert(SENDS, self.id .. " ask " .. script .. "@" .. MONO.ms)
		if self.offline then return done(nil, "timeout") end
		done(tostring(self.relay), nil)
	end
	function cluOff() if CLU.offAt and MONO.ms >= CLU.offAt then CLU.relay, CLU.offAt = 0, nil end end
	-- timers fire at their own time within the step, in order; the guard's tick at its end
	function step(ms)
		local target = MONO.ms + ms
		while true do
			local best
			for i, tm in ipairs(TOUT.list) do
				if tm.fn and tm.due <= target and (not best or tm.due < best.due) then best = tm end
			end
			if not best then break end
			if best.due > MONO.ms then MONO.ms = best.due end
			cluOff()
			local fn = best.fn
			best.fn = nil
			fn()
		end
		MONO.ms = target
		cluOff()
		tick()
	end
	PUMP = RemoteSwitch:new(CLU, "DOU0001", "pompa")
	registerObject("CLU212345678.DOU0001", PUMP)
	RemoteSubscription.activeSubscriptions["192.168.0.5:1"] = { cluIP = "192.168.0.5", sessionID = 1,
		cluSerial = "CLU212345678", objects = { { objId = "DOU0001", featureIndex = 0 } } }
	-- a report of the CLU (origin grenton); press() is the wall button
	function report(v) RemoteSubscription.handleReport("192.168.0.5", 1, "{" .. v .. "}") end
	function press() CLU.relay = 1; report(1) end
	function entry(path)
		local e = persist("outputguard"):get(path or "CLU212345678.DOU0001")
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

// advance moves both clocks in 1 s steps, firing due timers and the guard's tick.
func (me *maxOnEngine) advance(t *testing.T, d time.Duration) {
	t.Helper()
	for d > 0 {
		s := min(time.Second, d)
		me.clk.t = me.clk.t.Add(s)
		d -= s
		mustExec(t, me.LuaEngine, `step(`+strconv.FormatInt(s.Milliseconds(), 10)+`)`)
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

const (
	offCmd = "DOU0001:execute(2, 0)"
	askCmd = "ask DOU0001:get(0)"
)

var maxOnT0 = time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)

func newMaxOn(t *testing.T) *maxOnEngine {
	t.Helper()
	return newMaxOnEngine(t, t.TempDir(), &stepClock{t: maxOnT0}, maxOnT0)
}

// An ON the CLU reports (a wall button) and an ON from module code are switched off after the
// limit, logged with who switched them on; the off is read back a moment later and the start
// is gone once off.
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
	if got := me.commands(); got != offCmd {
		t.Fatalf("at the limit: %q, want the off", got)
	}
	me.advance(t, 5*time.Second)
	if got := me.commands(); got != askCmd {
		t.Fatalf("5 s later: %q, want the check", got)
	}
	got := me.exec(t, `return PUMP:getValue() .. "/" .. CLU.relay .. "/" .. entry() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "0/0/none|warn ") || !strings.Contains(got, "maxOn") || !strings.Contains(got, "grenton") {
		t.Errorf("after the limit: %q, want off, no entry and a warning naming grenton", got)
	}

	// from module code
	me.exec(t, `PUMP:switchOn()`)
	me.commands()
	if got := me.exec(t, `return entry()`); got != "lua@1805" {
		t.Fatalf("entry after switchOn = %s, want lua@1805", got)
	}
	me.advance(t, 1805*time.Second)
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
	me.advance(t, 305*time.Second)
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
	clk := &stepClock{t: maxOnT0}
	a := newMaxOnEngine(t, dir, clk, maxOnT0)
	a.exec(t, `PUMP:expose():maxOn(1800); report(0); press()`)
	a.advance(t, 600*time.Second)
	a.Close() // vCLU stops; the relay stays on
	clk.t = clk.t.Add(60 * time.Second)

	b := newMaxOnEngine(t, dir, clk, maxOnT0)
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
	b.advance(t, 5*time.Second)

	// expired while vCLU was down: off at once after the first value
	b.exec(t, `press()`)
	b.advance(t, 60*time.Second)
	b.Close()
	clk.t = clk.t.Add(time.Hour)
	c := newMaxOnEngine(t, dir, clk, maxOnT0)
	c.exec(t, `PUMP:expose():maxOn(1800); tick()`)
	if got := c.commands(); got != "" {
		t.Fatalf("before the first value: %q", got)
	}
	c.exec(t, `CLU.relay = 1; report(1); tick()`)
	if got := c.commands(); !strings.HasPrefix(got, offCmd) {
		t.Fatalf("expired window: %q, want the off at once", got)
	}
	c.advance(t, 5*time.Second)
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

// Sync off (the default), a reload: no report comes, so the guard reads the output once and the
// window goes on to its deadline; with no answer at all it is told as an error and notified.
func TestExposeMaxOn_NoValueIsRead(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(1800); report(0); PUMP:switchOn()`)
	me.advance(t, 900*time.Second)
	me.reload(t)
	me.exec(t, `CLU.relay = 1; PUMP:expose():maxOn(1800); logs()`)
	me.commands()
	me.advance(t, 11*time.Second)
	if got := me.commands(); got != askCmd {
		t.Fatalf("no value: %q, want one read", got)
	}
	me.advance(t, 888*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("before the deadline: %q", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Fatalf("at the deadline: %q, want the off", got)
	}

	// the CLU does not answer: told once the window is open with no value for a minute
	me.advance(t, 5*time.Second)
	me.exec(t, `press()`)
	me.advance(t, 30*time.Second)
	me.reload(t)
	me.exec(t, `CLU.offline = true; PUMP:expose():maxOn(1800); logs()`)
	me.advance(t, 61*time.Second)
	got := me.exec(t, `return notes() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "Nie wiadomo, czy wyłączone|maxon:CLU212345678.DOU0001|") || !strings.Contains(got, "error [OutputGuard] CLU212345678.DOU0001: no value") {
		t.Errorf("no answer: %q, want an error and a notification", got)
	}
}

// An off the CLU does not take (offline) is retried with backoff; the first failure is a
// warning, from the second on it is an error and notified once; the start stays until an OFF,
// and the notification is replaced when it is off.
func TestExposeMaxOn_FailedOffIsRetried(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(60); report(0); press(); CLU.offline = true; logs()`)
	me.advance(t, 65*time.Second) // off at 60, read back at 65
	if got := me.commands(); got != offCmd+";"+askCmd {
		t.Fatalf("at the limit: %q", got)
	}
	got := me.exec(t, `return entry() .. "|" .. notes() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "grenton@0||") || strings.Contains(got, "error ") || !strings.Contains(got, "warn [OutputGuard] CLU212345678.DOU0001: not switched off") {
		t.Fatalf("after the first failed off: %q, want the entry kept and only a warning", got)
	}
	// again after 10 s: the second failure is an error, notified
	me.advance(t, 9*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("retried before 10 s: %q", got)
	}
	me.advance(t, 6*time.Second)
	if got := me.commands(); got != offCmd+";"+askCmd {
		t.Fatalf("no retry after 10 s: %q", got)
	}
	got = me.exec(t, `return entry() .. "|" .. notes() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "grenton@0|Nie udało się wyłączyć|maxon:CLU212345678.DOU0001|") || !strings.Contains(got, "timeout") || strings.Count(got, "error ") != 1 {
		t.Fatalf("after the second failed off: %q, want an error and a notification", got)
	}
	// then after 20 s: an error, no second notification
	me.advance(t, 25*time.Second)
	got = me.exec(t, `return entry() .. "|" .. notes() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "grenton@0||") || strings.Count(got, "error ") != 1 {
		t.Fatalf("third try: %q, want the entry kept, an error, no notification", got)
	}

	// the CLU is back: the next try switches it off and clears the start
	me.exec(t, `CLU.offline = false`)
	me.advance(t, 45*time.Second)
	got = me.exec(t, `return CLU.relay .. "/" .. entry() .. "|" .. notes()`)
	if got != "0/none|Udało się wyłączyć|maxon:CLU212345678.DOU0001" {
		t.Errorf("back online: %q, want off, no entry and the notification replaced", got)
	}
}

// The household reads the device's name and area and the limit, no path and no internal error;
// the log keeps the path in English. English with LANG "en"; without any name, the path.
func TestExposeMaxOn_NotificationTexts(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():name("Pompa"):area("Kotłownia"):maxOn(1800); report(0); press(); CLU.offline = true; logs()`)
	me.advance(t, 1820*time.Second) // two failed offs
	got := me.exec(t, `return bodies() .. "#" .. logs()`)
	want := "Nie udało się wyłączyć: Pompa (Kotłownia) nie wyłącza się po 30 min. vclu próbuje dalej.|high#"
	if !strings.HasPrefix(got, want) || !strings.Contains(got, "error [OutputGuard] CLU212345678.DOU0001: not switched off after maxOn (timeout)") {
		t.Fatalf("failed off: %q, want %q and the path in the log", got, want)
	}
	me.exec(t, `CLU.offline = false`)
	me.advance(t, 30*time.Second)
	if got := me.exec(t, `return bodies()`); got != "Udało się wyłączyć: Pompa (Kotłownia): wyłączenie potwierdzone.|high" {
		t.Fatalf("off: %q", got)
	}

	// a name (a plugin's too) is one line of at most 60 bytes
	long := newMaxOn(t)
	long.exec(t, `PUMP:expose():name("Pompa\n" .. string.rep("ż", 40)):maxOn(60); report(0); press(); CLU.offline = true`)
	long.advance(t, 80*time.Second)
	if got := long.exec(t, `return bodies()`); got != "Nie udało się wyłączyć: Pompa "+strings.Repeat("ż", 27)+"… nie wyłącza się po 1 min. vclu próbuje dalej.|high" {
		t.Errorf("long name: %q", got)
	}

	en := newMaxOn(t)
	en.exec(t, `OutputGuard.LANG = "en"; PUMP._name = nil; PUMP:expose():maxOn(5400).options.name = nil; report(0); press(); CLU.offline = true`)
	en.advance(t, 5420*time.Second)
	if got := en.exec(t, `return bodies()`); got != "Did not switch off: CLU212345678.DOU0001 is still on after 1 h 30 min. vclu keeps trying.|high" {
		t.Errorf("English, no name: %q", got)
	}
}

// One notification an incident however many retries, one follow-up when it is off, also when a
// person switched it off in the meantime; nothing more after it.
func TestExposeMaxOn_OneNotificationAnIncident(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(60); report(0); press(); CLU.offline = true`)
	me.advance(t, 15*time.Minute) // retries at 10, 20, 40, 80, 160, 300 s
	if got := me.exec(t, `return notes()`); got != "Nie udało się wyłączyć|maxon:CLU212345678.DOU0001" {
		t.Fatalf("during the retries: %q, want one notification", got)
	}
	// a person switches it off at the wall while the guard waits for its next try
	me.exec(t, `CLU.offline = false; CLU.relay = 0; report(0)`)
	me.advance(t, 6*time.Minute)
	if got := me.exec(t, `return notes() .. "|" .. CLU.relay .. "/" .. entry()`); got != "Udało się wyłączyć|maxon:CLU212345678.DOU0001|0/none" {
		t.Fatalf("switched off by a person: %q, want one follow-up", got)
	}
	me.advance(t, 10*time.Minute)
	if got := me.exec(t, `return notes()`); got != "" {
		t.Errorf("after the follow-up: %q", got)
	}
	// a new incident is told again
	me.exec(t, `press(); CLU.offline = true`)
	me.advance(t, 90*time.Second)
	if got := me.exec(t, `return notes()`); got != "Nie udało się wyłączyć|maxon:CLU212345678.DOU0001" {
		t.Errorf("next incident: %q", got)
	}
}

// The notification goes from the sender system:maxOn along its route, as any other: here to a
// module's channel only, no push.
func TestExposeMaxOn_NotificationFollowsTheRoute(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `GOT = {}
		Notify.channel("dom", { label = "Dom", send = function(msg) GOT[#GOT + 1] = msg.from .. "|" .. msg.title .. "|" .. msg.priority; return true end })
		Notify.route("system:maxOn", { "dom" })
		PUMP:expose():name("Pompa"):maxOn(60); report(0); press(); CLU.offline = true`)
	me.advance(t, 90*time.Second)
	if got := me.exec(t, `return table.concat(GOT, ";") .. "#" .. notes()`); got != "system:maxOn|Nie udało się wyłączyć|high#" {
		t.Errorf("routed: %q, want the channel only", got)
	}
}

// Muting system:maxOn on the Powiadomienia page silences it, high priority too: counted as muted,
// and the guard goes on trying.
func TestExposeMaxOn_MutedIsSilent(t *testing.T) {
	me := newMaxOn(t)
	rs := notify.NewRouteStore("", nil)
	me.SetNotify(NotifyBridge{Plan: rs.PlanJSON, Registry: rs.SetRegistryJSON, Count: rs.Count})
	if err := rs.Mute(notify.SenderMaxOn, 0); err != nil {
		t.Fatal(err)
	}
	me.exec(t, `PUMP:expose():maxOn(60); report(0); press(); CLU.offline = true`)
	me.advance(t, 90*time.Second)
	if got := me.exec(t, `return notes()`); got != "" {
		t.Errorf("muted: %q, want nothing", got)
	}
	if m := rs.Stats().View()[notify.SenderMaxOn]; m.Muted.Day != 1 || m.Sent.Day != 0 {
		t.Errorf("counters %+v, want one muted", m)
	}
	me.exec(t, `CLU.offline = false`)
	me.advance(t, 45*time.Second)
	if got := me.exec(t, `return CLU.relay .. "/" .. entry() .. "|" .. notes()`); got != "0/none|" {
		t.Errorf("back online: %s, want off and still nothing", got)
	}
}

// A notification that fails (Notify raising) is logged and never holds up the retries.
func TestExposeMaxOn_NotificationFailureKeepsRetrying(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `Notify._system = function() error("no route") end
		PUMP:expose():maxOn(60); report(0); press(); CLU.offline = true; logs()`)
	me.advance(t, 90*time.Second)
	if got := me.exec(t, `return logs()`); !strings.Contains(got, "warn [OutputGuard] CLU212345678.DOU0001: notification not sent") {
		t.Fatalf("logs %q, want the failed notification logged", got)
	}
	me.exec(t, `CLU.offline = false`)
	me.advance(t, 45*time.Second)
	if got := me.exec(t, `return CLU.relay .. "/" .. entry()`); got != "0/none" {
		t.Errorf("after a failed notification: %s, want 0/none", got)
	}
}

// An output that goes off a few seconds after the command (a ramp, a slow gateway) is no failure.
func TestExposeMaxOn_SlowOffIsNoFailure(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `CLU.lagMs = 3000; PUMP:expose():maxOn(60); report(0); press(); logs()`)
	me.advance(t, 70*time.Second)
	got := me.exec(t, `return CLU.relay .. "/" .. entry() .. "|" .. notes() .. "|" .. logs()`)
	if !strings.HasPrefix(got, "0/none||") || strings.Contains(got, "not switched off") {
		t.Errorf("slow off: %q, want off and no failure", got)
	}
}

// A read that fails to send does not leave the guard waiting for an answer forever.
func TestExposeMaxOn_AskThatThrowsIsRetried(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(60); report(0); press(); CLU.throwAsk = true`)
	me.advance(t, 65*time.Second)
	me.exec(t, `CLU.throwAsk = false; CLU.relay = 1`)
	me.advance(t, 20*time.Second)
	if got := me.exec(t, `return CLU.relay .. "/" .. entry()`); got != "0/none" {
		t.Errorf("after a read that threw: %s, want 0/none", got)
	}
}

// The window is timed on the monotonic clock: a wall clock jump (NTP) neither ends nor stretches
// it; a kept start the wall clock cannot vouch for (set before NTP) opens a new window.
func TestExposeMaxOn_WallClockJumps(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(600); report(0); press()`)
	me.clk.t = me.clk.t.Add(48 * time.Hour) // the wall clock jumps, the monotonic one does not
	me.exec(t, `tick()`)
	me.advance(t, 599*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("after a jump forward: %q, want nothing before 600 s", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Fatalf("at 600 s: %q, want the off", got)
	}
	me.advance(t, 5*time.Second)
	me.commands()

	// an ON before NTP (wall clock in 1970), then a reload once the clock is right
	me.clk.t = time.Unix(100, 0)
	me.exec(t, `press()`)
	me.clk.t = maxOnT0.Add(time.Hour)
	me.reload(t)
	me.exec(t, `PUMP:expose():maxOn(600); CLU.relay = 1; report(1); tick()`)
	if got := me.exec(t, `return entry()`); got != "grenton@3600" {
		t.Fatalf("start from before NTP: %s, want a new window grenton@3600", got)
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

// An ON from a nil state (no report yet) is told with its own origin; an ON by someone while an
// off is being retried is a new window, not switched off.
func TestExposeMaxOn_Origins(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `PUMP:expose():maxOn(60); PUMP:switchOn(); tick()`)
	if got := me.exec(t, `return entry()`); got != "lua@0" {
		t.Fatalf("ON from a nil state: %s, want lua@0", got)
	}
	me.advance(t, 65*time.Second)

	me.exec(t, `press(); CLU.offline = true`)
	me.advance(t, 70*time.Second) // off at 125, failed at 130, again at 140
	me.exec(t, `CLU.offline = false; PUMP:switchOn()`)
	me.commands()
	if got := me.exec(t, `return entry()`); got != "lua@135" {
		t.Fatalf("ON during a retry: %s, want a new window lua@135", got)
	}
	me.advance(t, 59*time.Second)
	if got := me.commands(); got != "" {
		t.Fatalf("new window cut short: %q", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Errorf("new window: %q, want the off", got)
	}
}

// A CLU drops a burst: six outputs on one CLU reaching their limit in the same tick are switched
// off, and read back, one by one at least batchDelay apart; all still go off, and an output on
// another CLU is not held up by that queue.
func TestExposeMaxOn_SendsAreSpacedPerCLU(t *testing.T) {
	me := newMaxOn(t)
	me.exec(t, `
		OUTS = {}
		for i = 1, 6 do
			local o = RemoteSwitch:new(CLU, string.format("DOU%04d", 10 + i), "o" .. i)
			registerObject("CLU212345678." .. o._objId, o)
			o:expose():maxOn(60)
			o:updateState(0)
			OUTS[i] = o
		end
		CLU2 = FakeCLU.new("CLU212345679", "192.168.0.6")
		OTHER = RemoteSwitch:new(CLU2, "DOU0001", "inny")
		registerObject("CLU212345679.DOU0001", OTHER)
		OTHER:expose():maxOn(60)
		OTHER:updateState(0)
		for i, o in ipairs(OUTS) do o:switchOn() end
		OTHER:switchOn()
		SENDS = {}`)
	me.advance(t, 70*time.Second)
	sends := strings.Split(me.exec(t, `return table.concat(SENDS, ";")`), ";")
	last := map[string]int64{}
	count := map[string]int{}
	for _, s := range sends {
		what, at, _ := strings.Cut(s, "@")
		ms, err := strconv.ParseInt(at, 10, 64)
		if err != nil {
			t.Fatalf("send %q", s)
		}
		clu, cmd, _ := strings.Cut(what, " ")
		if prev, ok := last[clu]; ok && ms-prev < 50 {
			t.Errorf("%s: %q %d ms after the previous send, want >= 50", clu, cmd, ms-prev)
		}
		last[clu] = ms
		count[clu]++
		if clu == "CLU212345679" && cmd == "DOU0001:execute(2, 0)" && ms != 60000 {
			t.Errorf("the other CLU's off at %d ms, want 60000 (not behind the first CLU's queue)", ms)
		}
	}
	if count["CLU212345678"] != 12 || count["CLU212345679"] != 2 {
		t.Errorf("sends %v, want 6 offs and 6 reads, 1 and 1 (%v)", count, sends)
	}
	got := me.exec(t, `(function()
		local out = {}
		for i, o in ipairs(OUTS) do out[i] = o:getValue() .. entry("CLU212345678." .. o._objId) end
		return table.concat(out, ",") .. "|" .. OTHER:getValue() .. entry("CLU212345679.DOU0001") .. "|" .. logs()
	end)()`)
	if !strings.HasPrefix(got, "0none,0none,0none,0none,0none,0none|0none|") || strings.Contains(got, "not switched off") {
		t.Errorf("after the limit: %q, want every output off, no entries, no failure", got)
	}
}

// A VirtualSwitch (and a VirtualDimmer) is guarded the same way; so is a hidden object.
func TestExposeMaxOn_Virtual(t *testing.T) {
	me := newMaxOn(t)
	got := me.exec(t, `(function()
		SW = VirtualSwitch:new("grzalka")
		DIM = VirtualDimmer:new("led")
		HID = VirtualSwitch:new("ukryta")
		expose(SW, "switch", { id = "grzalka" }):maxOn(120)
		expose(DIM, "dimmer", { id = "led" }):maxOn(60)
		expose(HID, "switch", { id = "ukryta", hidden = true }):maxOn(60)
		SW:switchOn(); DIM:setValue(0.4); HID:switchOn()
		local e = persist("outputguard"):get("vclu:grzalka")
		return e.origin .. "/" .. tostring(persist("outputguard"):get("vclu:led") ~= nil)
	end)()`)
	if got != "lua/true" {
		t.Fatalf("entries = %s, want lua/true", got)
	}
	me.advance(t, 30*time.Second)
	me.exec(t, `DIM:setValue(0.8)`) // brighter is no new window
	me.advance(t, 30*time.Second)
	if got := me.exec(t, `return SW:getValue() .. "/" .. DIM:getValue() .. "/" .. HID:getValue()`); got != "1/0/0" {
		t.Fatalf("after 60 s: %s, want 1/0/0", got)
	}
	me.advance(t, 65*time.Second)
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

// :maxOn subscribes a Grenton output next to the Sync list, and with Sync off alone, keeping the
// renewals going; :maxOn(false) takes it off.
func TestExposeMaxOn_Subscribes(t *testing.T) {
	me := newMaxOn(t)
	sub := `(function()
		local seen = {}
		RemoteSubscription.subscribe = function(ip, batch, serial)
			for i, o in ipairs(batch) do table.insert(seen, serial .. "." .. o.objId) end
			return 7
		end
		RemoteSubscription.autoSubscribe()
		return table.concat(seen, ",")
	end)()`
	me.exec(t, `
		registerObject("CLU212345678.DOU0002", RemoteSwitch:new(CLU, "DOU0002", "inna"))
		RemoteSubscription.config.whitelist = { ["CLU212345678.DOU0002"] = true }
		H = PUMP:expose():maxOn(60)`)
	if got := me.exec(t, `RemoteSubscription.config.enabled = true; return `+sub); got != "CLU212345678.DOU0001,CLU212345678.DOU0002" {
		t.Errorf("Sync on: subscribed %q", got)
	}
	if got := me.exec(t, `RemoteSubscription.config.enabled = false; return `+sub); got != "CLU212345678.DOU0001" {
		t.Errorf("Sync off: subscribed %q, want the guarded output only", got)
	}
	if got := me.exec(t, `return tostring(RemoteSubscription._renewTimer ~= nil)`); got != "true" {
		t.Errorf("Sync off: no renew timer")
	}
	if got := me.exec(t, `H:maxOn(false); return `+sub); got != "" {
		t.Errorf("after maxOn(false): subscribed %q", got)
	}
}

// No timer slot for the tick: an error, and the next ON tries again.
func TestExposeMaxOn_NoTimer(t *testing.T) {
	me := newMaxOn(t)
	got := me.exec(t, `TICKS.fail = true; PUMP:expose():maxOn(60); report(0); TICKS.fail = false; return logs()`)
	if !strings.Contains(got, "error [OutputGuard] no timer") {
		t.Fatalf("logs %q, want an error", got)
	}
	me.exec(t, `press()`)
	me.advance(t, 60*time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Errorf("after the timer came: %q, want the off", got)
	}
}

// A start kept for a path no module guards any more is dropped a minute after the modules
// loaded (not when one failed, nor a guard made in that minute): guarded again later while on,
// the output gets a new window.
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
		me.exec(t, `CLU.relay = 1; report(1)`)
		me.advance(t, 61*time.Second)
	}
	module("pompa.lua", `PUMP:expose():maxOn(600)`)
	me.LoadUserModules(dir)
	me.exec(t, `report(0); press()`)
	me.advance(t, 100*time.Second)

	// a guard made 30 s after the load keeps its start
	module("pompa.lua", `TIMERS:setTimeout(30000, function() PUMP:expose():maxOn(600) end)`)
	load()
	if got := me.exec(t, `return entry()`); got != "grenton@0" {
		t.Fatalf("guard made later: %s, want grenton@0 kept", got)
	}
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
	me.reload(t)
	me.LoadUserModules(dir)
	me.exec(t, `CLU.relay = 1; report(1); tick()`)
	if got := me.exec(t, `return entry()`); got != "grenton@1283" {
		t.Fatalf("guard back: %s, want a new window grenton@1283", got)
	}
	me.advance(t, 599*time.Second)
	if got := me.commands(); strings.Contains(got, offCmd) {
		t.Fatalf("switched off before the new window ended: %q", got)
	}
	me.advance(t, time.Second)
	if got := me.commands(); !strings.HasPrefix(got, offCmd) {
		t.Errorf("new window: %q, want the off", got)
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
		`expose(VirtualSwitch:new(), "switch", { hidden = true }):maxOn(60)`: "expose:maxOn: a hidden object needs a registry path or an id",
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
	me.advance(t, 35*time.Second)
	if got := me.exec(t, `return PUMP:getValue() .. "/" .. CLU.relay`); got != "0/0" {
		t.Errorf("setValue then 30 s: %s, want 0/0", got)
	}
	me.exec(t, `press()`)
	me.advance(t, 30*time.Second)
	if got := me.exec(t, `return PUMP:getValue() .. "/" .. CLU.relay`); got != "0/0" {
		t.Errorf("a press then 30 s: %s, want 0/0", got)
	}
}
