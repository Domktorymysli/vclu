package lua

import (
	"strconv"
	"strings"
	"testing"
	"time"

	glua "github.com/yuin/gopher-lua"
)

// A CLU's week scheduler (class 16, #445): Data read into the week tile's week and written
// back. The format is Object Manager's editor's, not yet a sample from a real CLU.

const planAlphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ !#$()*+,-./:;<=>?@[]^_`{|}~"

func planDigits(n int) string {
	return string(planAlphabet[n/90]) + string(planAlphabet[n%90])
}

// planData writes days[0..6] (0 Sunday) of 96 codes and the scale.
func planData(days [7][96]int, scale string) string {
	var b strings.Builder
	for _, d := range days {
		for _, c := range d {
			b.WriteString(planDigits(c))
		}
	}
	return b.String() + scale
}

// The sample: Max 30, so k = 8100 / 30 = 270 ("+00:30"); 18 °C all week, workdays 21 from
// 6:00 to 8:00 and 21.5 from 16:00 to 22:00, the weekend 21 from 8:00 to 23:00.
func samplePlan() [7][96]int {
	var days [7][96]int
	for d := range days {
		for s := range days[d] {
			days[d][s] = 18 * 270
		}
	}
	for d := 1; d <= 5; d++ {
		for s := 24; s < 32; s++ {
			days[d][s] = 21 * 270
		}
		for s := 64; s < 88; s++ {
			days[d][s] = 5805 // 21.5
		}
	}
	for _, d := range []int{0, 6} {
		for s := 32; s < 92; s++ {
			days[d][s] = 21 * 270
		}
	}
	return days
}

var samplePlanData = planData(samplePlan(), "+00:30")

// fakeWeekScheduler is a Scheduler on the fake CLU: Data, State, Value, Min, Max.
const fakeWeekScheduler = `
SCH0001 = { data = "", state = 1, value = 18, min = 0, max = 30, writes = 0 }
function SCH0001:get(i)
	if i == 0 then return self.data
	elseif i == 1 then return self.state
	elseif i == 2 then return self.value
	elseif i == 3 then return self.min
	elseif i == 4 then return self.max
	end
	error("no feature " .. tostring(i))
end
function SCH0001:set(i, v)
	if i == 0 then self.data = v; self.writes = self.writes + 1 end
end
function SCH0001:execute(m)
	if m == 0 then self.state = 1 elseif m == 1 then self.state = 0 end
end
`

// setPlan puts Data on the fake CLU's scheduler.
func (c *fakeCLU) setPlan(data string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.L.SetField(c.L.GetGlobal("SCH0001"), "data", glua.LString(data))
}

// planWrites counts the plans written to the fake CLU's scheduler.
func (c *fakeCLU) planWrites() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.L.GetField(c.L.GetGlobal("SCH0001"), "writes").String()
}

// sentScripts copies what was sent with a reply.
func (c *fakeCLU) sentScripts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.sent...)
}

func newWeekEngine(t *testing.T) (*LuaEngine, *fakeCLU, *schedulerCommands) {
	t.Helper()
	clu := newFakeCLU(t)
	if err := clu.L.DoString(fakeWeekScheduler); err != nil {
		t.Fatal(err)
	}
	clu.setPlan(samplePlanData)
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	engine.SetCommandSender(clu.send)
	cmds := &schedulerCommands{clu: clu}
	engine.SetCommandNoReplySender(cmds.send)
	mustExec(t, engine, `
CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80003, EventBus:getShared())
WEEK = RemoteScheduler:new(CLU212345678, "SCH0001", "tydzien")
registerObject("CLU212345678.SCH0001", WEEK)
RemoteScheduler.timer = { after = function(ms, fn) fn() end }`)
	return engine, clu, cmds
}

// weekSettled waits until the scheduler's background read (and write) has ended.
func weekSettled(t *testing.T, engine *LuaEngine) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if mustExec(t, engine, `return tostring(WEEK._reading == true)`) == "false" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the scheduler's read never ended")
}

func readWeek(t *testing.T, engine *LuaEngine) {
	t.Helper()
	mustExec(t, engine, `WEEK:refresh()`)
	weekSettled(t, engine)
}

// weekText is a week as "mo 06:00-08:00=21 ...|tu ...".
const weekText = `(function(wk)
	local out = {}
	for _, d in ipairs({ "mo", "tu", "we", "th", "fr", "sa", "su" }) do
		local parts = { d }
		for _, iv in ipairs(wk.week[d]) do parts[#parts + 1] = iv.from .. "-" .. iv.to .. "=" .. iv.value end
		out[#out + 1] = table.concat(parts, " ")
	end
	return table.concat(out, "|")
end)`

const sampleWorkday = "00:00-06:00=18 06:00-08:00=21 08:00-16:00=18 16:00-22:00=21.5 22:00-24:00=18"
const sampleWeekend = "00:00-08:00=18 08:00-23:00=21 23:00-24:00=18"

func sampleWeekText() string {
	var out []string
	for _, d := range []string{"mo", "tu", "we", "th", "fr"} {
		out = append(out, d+" "+sampleWorkday)
	}
	return strings.Join(append(out, "sa "+sampleWeekend, "su "+sampleWeekend), "|")
}

// Data turns into the week (days mo..su from the CLU's 0 Sunday) and back into the same text.
func TestSchedulerDecodeEncode(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, `DATA = "`+samplePlanData+`"`)
	if got := mustExec(t, engine, `local p = RemoteScheduler.decode(DATA) return RemoteScheduler.encode(p) == DATA and p.op .. p.k or "differs"`); got != ":270" {
		t.Errorf("round trip: %s", got)
	}
	// the default plan Object Manager writes: 5399 everywhere, scale for Max 1
	var flat [7][96]int
	for d := range flat {
		for s := range flat[d] {
			flat[d][s] = 5399
		}
	}
	mustExec(t, engine, `DATA = "`+planData(flat, "+00:~~")+`"`)
	if got := mustExec(t, engine, `local p = RemoteScheduler.decode(DATA) return p.days[0][1] .. " " .. p.k .. " " .. tostring(RemoteScheduler.encode(p) == DATA)`); got != "5399 8099 true" {
		t.Errorf("default plan: %s", got)
	}
	// a plan without its scale takes it from Max
	mustExec(t, engine, `DATA = "`+planData(samplePlan(), "")+`"`)
	if got := mustExec(t, engine, `local p = RemoteScheduler.decode(DATA, 30) return p.op .. p.k .. " " .. tostring(RemoteScheduler.encode(p) == DATA)`); got != ":270 true" {
		t.Errorf("no scale: %s", got)
	}
	for _, tc := range []struct{ in, why string }{
		{`nil`, "no plan"},
		{`""`, "the plan has 0 characters"},
		{`DATA:sub(1, 100)`, "the plan has 100 characters"},
		{`DATA:sub(1, 1343) .. '"'`, "a character it does not use"},
		{`DATA .. "-0a:00"`, "scale -0a:00 is not supported"},
		{`DATA .. "+01:30"`, "is not supported"},
		{`DATA .. "+00%30"`, "is not supported"},
		{`DATA .. "+00:00"`, "is not supported"},
		{`DATA`, "needs Max"},
	} {
		got := mustExec(t, engine, `local p, why = RemoteScheduler.decode(`+tc.in+`) return tostring(p) .. "|" .. tostring(why)`)
		if !strings.HasPrefix(got, "nil|") || !strings.Contains(got, tc.why) {
			t.Errorf("decode(%s) = %s, want refused with %q", tc.in, got, tc.why)
		}
	}
}

// Reading: before the first read the week is not there; then the week, the palette (values
// in Data, Min and Max, sorted by number), the default (Min), running and the value now.
func TestSchedulerReadsWeek(t *testing.T) {
	engine, clu, cmds := newWeekEngine(t)
	mustExec(t, engine, `RemoteScheduler.timer = { after = function(ms, fn) LATER = fn end }`)
	if got := mustExec(t, engine, `local ok, e = pcall(WEEK.week, WEEK) return tostring(ok) .. " " .. tostring(e)`); !strings.Contains(got, "being read from the CLU") {
		t.Errorf("before the read: %s", got)
	}
	if clu.last() != "" {
		t.Errorf("read on the caller's stack: %q", clu.last())
	}
	mustExec(t, engine, `RemoteScheduler.timer = { after = function(ms, fn) fn() end } LATER()`)
	weekSettled(t, engine)
	if got := mustExec(t, engine, `return `+weekText+`(WEEK:week())`); got != sampleWeekText() {
		t.Errorf("week:\n got %s\nwant %s", got, sampleWeekText())
	}
	if got := mustExec(t, engine, `local w = WEEK:week() return table.concat(w.values, ",") .. " default=" .. w.default ..
		" step=" .. w.step .. " v=" .. w.version .. " running=" .. tostring(w.running) .. " now=" .. WEEK:getValue() .. " format=" .. w.format`); got != "0,18,21,21.5,30 default=0 step=15 v=1 running=true now=18 format=1" {
		t.Errorf("week fields: %s", got)
	}
	// only features 0-4 were read, nothing sent without a reply
	for _, s := range clu.sentScripts() {
		if !strings.HasPrefix(s, "SCH0001:get(") || strings.Contains(s, "return") {
			t.Errorf("sent %q", s)
		}
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent without a reply %q", got)
	}
	// read again unchanged: the same version
	readWeek(t, engine)
	if got := mustExec(t, engine, `return WEEK:week().version`); got != "1" {
		t.Errorf("unchanged version %s", got)
	}
}

// An edit writes the right Data in one packet and reads it again; unchanged slots keep their codes.
func TestSchedulerSetWeekWrites(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	readWeek(t, engine)
	// Monday's morning to 9:00, Sunday's 21 at 30 (Max, from the palette)
	got := mustExec(t, engine, `local w = WEEK:week()
		w.week.mo[2].to = "09:00"; w.week.mo[3].from = "09:00"
		w.week.su[2].value = "30"
		return WEEK:setWeek(w.week, { version = w.version })`)
	if got != strconv.Itoa(1) {
		t.Errorf("setWeek returned %s", got)
	}
	weekSettled(t, engine)
	want := samplePlan()
	for s := 32; s < 36; s++ {
		want[1][s] = 21 * 270
	}
	for s := 32; s < 92; s++ {
		want[0][s] = 8099 // 30 * 270 = 8100, the highest code
	}
	if got := mustExec(t, engine, `return WEEK:getData()`); got != planData(want, "+00:30") {
		t.Errorf("written Data differs:\n got %s\nwant %s", got, planData(want, "+00:30"))
	}
	var write string
	for _, s := range clu.sentScripts() {
		if strings.HasPrefix(s, "SCH0001:set(") {
			write = s
		}
	}
	if write != `SCH0001:set(0, "`+planData(want, "+00:30")+`")` {
		t.Errorf("write %q", write)
	}
	// one CLU packet: a script of at most 1443 bytes fits (measured from 192.168.0.50)
	if len(write) > 1443 {
		t.Errorf("the write is %d bytes", len(write))
	}
	if got := mustExec(t, engine, `return WEEK:week().version .. " " .. `+weekText+`(WEEK:week()):match("^mo [^|]*")`) + " " + clu.planWrites(); got != "2 mo 00:00-06:00=18 06:00-09:00=21 09:00-16:00=18 16:00-22:00=21.5 22:00-24:00=18 1" {
		t.Errorf("read back: %s", got)
	}
	// the same week again: nothing to write
	mustExec(t, engine, `local w = WEEK:week() WEEK:setWeek(w.week, { version = w.version })`)
	weekSettled(t, engine)
	if got := clu.planWrites(); got != "1" {
		t.Errorf("an unchanged week was written: %s", got)
	}
}

// Named values are shown and chosen by name, written as their number.
func TestSchedulerLabels(t *testing.T) {
	engine, _, _ := newWeekEngine(t)
	mustExec(t, engine, `WEEK:label(18, "eco"):label(21, "komfort"):label(21.5, "komfort+")`)
	readWeek(t, engine)
	if got := mustExec(t, engine, `local w = WEEK:week() return table.concat(w.values, ",") .. " " .. w.week.mo[2].value .. " " .. w.week.mo[1].value`); got != "0,eco,komfort,komfort+,30 komfort eco" {
		t.Errorf("named: %s", got)
	}
	// a stretch of the default (Min, 0) made "komfort": its code is 21's, 5670
	mustExec(t, engine, `local w = WEEK:week()
		table.insert(w.week.tu, 1, { from = "00:00", to = "01:00", value = "komfort" })
		w.week.tu[2].from = "01:00"
		WEEK:setWeek(w.week, { version = w.version })`)
	weekSettled(t, engine)
	if got := mustExec(t, engine, `return RemoteScheduler.decode(WEEK:getData()).days[2][1] .. " " .. WEEK:getData():sub(2*96*2+1, 2*96*2+2)`); got != "5670 "+planDigits(5670) {
		t.Errorf("named write: %s", got)
	}
	for _, tc := range []struct{ code, why string }{
		{`WEEK:label("0", "off")`, "must be a number"},
		{`WEEK:label(0, "1")`, "not a number"},
		{`WEEK:label(0, "eco")`, `"eco" already names 18`},
	} {
		got := mustExec(t, engine, `local ok, e = pcall(function() `+tc.code+` end) return tostring(e)`)
		if !strings.Contains(got, tc.why) {
			t.Errorf("%s: %s", tc.code, got)
		}
	}
}

// Refusals: nothing is sent for a week off the 15-minute grid, an unknown value, a stale
// version, a read-only scheduler; a plan changed on the CLU meanwhile is not overwritten.
func TestSchedulerSetWeekRefusals(t *testing.T) {
	engine, clu, cmds := newWeekEngine(t)
	readWeek(t, engine)
	for _, tc := range []struct{ edit, why string }{
		{`w.week.mo[2].to = "08:10"`, "steps of 15 minutes"},
		{`w.week.mo[2].value = "22"`, "not one of the scheduler's values"},
		{`w.week.xx = {}`, `unknown day "xx"`},
		{`w.week.mo[2].from = "05:00"`, "overlaps"},
		{`w.version = 7`, "the week changed"},
	} {
		got := mustExec(t, engine, `local w = WEEK:week() `+tc.edit+`
			local ok, e = pcall(WEEK.setWeek, WEEK, w.week, { version = w.version }) return tostring(ok) .. " " .. tostring(e)`)
		if !strings.HasPrefix(got, "false") || !strings.Contains(got, tc.why) {
			t.Errorf("%s: %s, want %q", tc.edit, got, tc.why)
		}
	}
	if got := clu.planWrites(); got != "0" {
		t.Errorf("written %s", got)
	}
	// changed in myGrenton after the read: the edit is not written, the CLU's plan is read
	other := samplePlan()
	other[3][0] = 0
	mustExec(t, engine, `RemoteScheduler.timer = { after = function(ms, fn) LATER = fn end }`)
	mustExec(t, engine, `local w = WEEK:week() w.week.mo[2].to = "09:00"; w.week.mo[3].from = "09:00"
		WEEK:setWeek(w.week, { version = w.version })`)
	clu.setPlan(planData(other, "+00:30"))
	mustExec(t, engine, `RemoteScheduler.timer = { after = function(ms, fn) fn() end } LATER()`)
	weekSettled(t, engine)
	if got := clu.planWrites() + " " + mustExec(t, engine, `return tostring(WEEK:getData() == "`+planData(other, "+00:30")+`") .. " " .. WEEK:week().version`); got != "0 true 2" {
		t.Errorf("changed meanwhile: %s", got)
	}
	// read-only: the week is shown, every change refused, nothing sent
	mustExec(t, engine, `WEEK:readonly()`)
	if got := mustExec(t, engine, `local w = WEEK:week() local ok, e = pcall(WEEK.setWeek, WEEK, w.week, { version = w.version })
		local s, why = WEEK:stop() return tostring(ok) .. " " .. tostring(e) .. " " .. tostring(s) .. " " .. tostring(why)`); !strings.Contains(got, "false") ||
		strings.Count(got, "SCH0001 is read-only") != 2 {
		t.Errorf("read-only: %s", got)
	}
	if got := mustExec(t, engine, `local ok, e = pcall(WEEK.set, WEEK, 0, "x") return tostring(e)`); !strings.Contains(got, "read-only") {
		t.Errorf("raw set: %s", got)
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent %q", got)
	}
}

// start and stop send execute 0 and 1 and read the state again.
func TestSchedulerStartStop(t *testing.T) {
	engine, _, cmds := newWeekEngine(t)
	readWeek(t, engine)
	mustExec(t, engine, `WEEK:stop()`)
	weekSettled(t, engine)
	if got := cmds.take() + " " + mustExec(t, engine, `return tostring(WEEK:isRunning())`); got != "SCH0001:execute(1) false" {
		t.Errorf("stop: %s", got)
	}
	mustExec(t, engine, `WEEK:start()`)
	weekSettled(t, engine)
	if got := cmds.take() + " " + mustExec(t, engine, `return tostring(WEEK:isRunning())`); got != "SCH0001:execute(0) true" {
		t.Errorf("start: %s", got)
	}
}

// A malformed Data is a reason on the week, not a crash; a good one later clears it.
func TestSchedulerMalformedData(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	clu.setPlan("garbage")
	readWeek(t, engine)
	if got := mustExec(t, engine, `local ok, e = pcall(WEEK.week, WEEK) return tostring(ok) .. " " .. tostring(e)`); !strings.Contains(got, "false") || !strings.Contains(got, "the plan has 7 characters") {
		t.Errorf("malformed: %s", got)
	}
	if got := mustExec(t, engine, `local ok, e = pcall(WEEK.setWeek, WEEK, {}, {}) return tostring(e)`); !strings.Contains(got, "the plan has 7 characters") {
		t.Errorf("write on a malformed plan: %s", got)
	}
	clu.setPlan(samplePlanData)
	readWeek(t, engine)
	if got := mustExec(t, engine, `return WEEK:week().version`); got != "2" {
		t.Errorf("after a good read: %s", got)
	}
}

// A second edit while one is on its way is refused as a changed week, not lost.
func TestSchedulerSecondEditWhileSaving(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	readWeek(t, engine)
	mustExec(t, engine, `RemoteScheduler.timer = { after = function(ms, fn) LATER = fn end }`)
	mustExec(t, engine, `local w = WEEK:week() w.week.mo[2].to = "09:00"; w.week.mo[3].from = "09:00"
		WEEK:setWeek(w.week, { version = w.version })`)
	got := mustExec(t, engine, `local w = WEEK:week() w.week.tu[2].to = "09:00"; w.week.tu[3].from = "09:00"
		local ok, e = pcall(WEEK.setWeek, WEEK, w.week, { version = w.version }) return tostring(ok) .. " " .. tostring(e)`)
	if !strings.HasPrefix(got, "false") || !strings.Contains(got, "the week changed") {
		t.Errorf("second edit: %s", got)
	}
	mustExec(t, engine, `RemoteScheduler.timer = { after = function(ms, fn) fn() end } LATER()`)
	weekSettled(t, engine)
	if got := clu.planWrites() + " " + mustExec(t, engine, `return WEEK:week().version .. " " .. WEEK:week().week.mo[2].to .. " " .. WEEK:week().week.tu[2].to`); got != "1 2 09:00 08:00" {
		t.Errorf("after the first edit: %s", got)
	}
	// once read back, the next edit goes
	mustExec(t, engine, `local w = WEEK:week() w.week.tu[2].to = "09:00"; w.week.tu[3].from = "09:00"
		WEEK:setWeek(w.week, { version = w.version })`)
	weekSettled(t, engine)
	if got := clu.planWrites(); got != "2" {
		t.Errorf("next edit: %s writes", got)
	}
}

// Sync: the scheduler subscribes Value and State only, next to the other objects, also after
// its plan was read; a feature above 4 is refused before it reaches the CLU.
func TestSchedulerSubscribesAndRefusesOtherFeatures(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	readWeek(t, engine)
	mustExec(t, engine, `RemoteSubscription.config.enabled = true
		RemoteSubscription.config.batchDelay = 0
		RemoteSubscription.config.whitelist = { ["CLU212345678.SCH0001"] = true }
		RemoteSubscription.activeSubscriptions = {}
		EventBus:getShared().setTimeout = function(self, fn) fn() return 1 end
		RemoteSubscription.autoSubscribe()`)
	var reg string
	for _, s := range clu.sentScripts() {
		if strings.Contains(s, "clientRegister") {
			reg = s
		}
	}
	if !strings.Contains(reg, "{{SCH0001, 2}, {SCH0001, 1}}") {
		t.Errorf("register %q", reg)
	}
	for _, i := range []string{"5", "17", "-1"} {
		if got := mustExec(t, engine, `local ok, e = pcall(WEEK.get, WEEK, `+i+`) return tostring(e)`); !strings.Contains(got, "features 0-4") {
			t.Errorf("get(%s): %s", i, got)
		}
	}
	if s := clu.last(); strings.Contains(s, ":get(5)") || strings.Contains(s, ":get(17)") {
		t.Errorf("sent %q", s)
	}
}

// setFakeLimits sets Min and Max on the fake CLU's scheduler.
func (c *fakeCLU) setFakeLimits(min, max float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.L.SetField(c.L.GetGlobal("SCH0001"), "min", glua.LNumber(min))
	c.L.SetField(c.L.GetGlobal("SCH0001"), "max", glua.LNumber(max))
}

// Max 100 on a scale of 81: its code would be 8100, one past the last, so it is not offered
// and refused on save instead of being written as 99.99.
func TestSchedulerMaxNotExact(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	clu.setFakeLimits(0, 100)
	var days [7][96]int
	for d := range days {
		for s := range days[d] {
			days[d][s] = 18 * 81
		}
	}
	clu.setPlan(planData(days, "+00:0[")) // "0[" is 81
	readWeek(t, engine)
	if got := mustExec(t, engine, `local w = WEEK:week() return table.concat(w.values, ",") .. " omitted=" .. table.concat(w.omitted or {}, ",")`); got != "0,18 omitted=100" {
		t.Errorf("palette: %s", got)
	}
	got := mustExec(t, engine, `local w = WEEK:week() w.week.mo = { { from = "00:00", to = "24:00", value = "100" } }
		local ok, e = pcall(WEEK.setWeek, WEEK, w.week, { version = w.version }) return tostring(ok) .. " " .. tostring(e)`)
	if !strings.HasPrefix(got, "false") || !strings.Contains(got, "value 100 cannot be written exactly") {
		t.Errorf("save of 100: %s", got)
	}
	weekSettled(t, engine)
	if got := clu.planWrites(); got != "0" {
		t.Errorf("written %s", got)
	}
	// Max 30 on its own scale of 270 reads back as 30 (8099 / 270 shows 30): offered
	clu.setFakeLimits(0, 30)
	clu.setPlan(samplePlanData)
	readWeek(t, engine)
	if got := mustExec(t, engine, `local w = WEEK:week() return table.concat(w.values, ",") .. " " .. tostring(w.omitted)`); got != "0,18,21,21.5,30 nil" {
		t.Errorf("Max 30: %s", got)
	}
}

// A negative Min has no code on a "/ k" scale: not offered, not the default of a cleared
// stretch (the lowest value is), refused on save.
func TestSchedulerNegativeMinNotExact(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	clu.setFakeLimits(-5, 30)
	readWeek(t, engine)
	if got := mustExec(t, engine, `local w = WEEK:week() return table.concat(w.values, ",") .. " default=" .. w.default .. " omitted=" .. table.concat(w.omitted or {}, ",")`); got != "18,21,21.5,30 default=18 omitted=-5" {
		t.Errorf("palette: %s", got)
	}
	got := mustExec(t, engine, `local w = WEEK:week() w.week.mo = { { from = "00:00", to = "24:00", value = "-5" } }
		local ok, e = pcall(WEEK.setWeek, WEEK, w.week, { version = w.version }) return tostring(ok) .. " " .. tostring(e)`)
	if !strings.HasPrefix(got, "false") || !strings.Contains(got, "value -5 cannot be written exactly") {
		t.Errorf("save of -5: %s", got)
	}
	// a cleared Monday is the default, 18, not code 0
	mustExec(t, engine, `local w = WEEK:week() w.week.mo = {} WEEK:setWeek(w.week, { version = w.version })`)
	weekSettled(t, engine)
	if got := clu.planWrites() + " " + mustExec(t, engine, `local p = RemoteScheduler.decode(WEEK:getData()) return p.days[1][1] .. " " .. p.days[1][30]`); got != "1 4860 4860" {
		t.Errorf("cleared Monday: %s", got)
	}
}

// No sender: executeAsync says the command did not go and never answers; the read ends
// instead of leaving the scheduler reading for good.
func TestSchedulerReadEndsWhenNotSent(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	mustExec(t, engine, `SENDER = __go_send_command_async
		__go_send_command_async = function() return false end
		WEEK:refresh()`)
	if got := mustExec(t, engine, `local n = 0 for _ in pairs(CLU_REMOTE._pending) do n = n + 1 end
		return tostring(WEEK._reading) .. " " .. n`); got != "false 0" {
		t.Errorf("after a send that did not go: %s", got)
	}
	mustExec(t, engine, `__go_send_command_async = SENDER`)
	readWeek(t, engine)
	if got := mustExec(t, engine, `return WEEK:week().version`); got != "1" || len(clu.sentScripts()) == 0 {
		t.Errorf("read after the sender is back: %s", got)
	}
}

// "→ next" is on the wall clock: on the day clocks go forward, Sunday's 8:00 is 6:00 UTC.
func TestSchedulerNextChangeDST(t *testing.T) {
	engine, _, _ := newWeekEngine(t)
	readWeek(t, engine)
	SetClock(engine.state, fixedClock{time.Date(2027, 3, 27, 23, 30, 0, 0, time.UTC)}) // Sunday 0:30 CET
	mustExec(t, engine, `datetime.setTimezone("Europe/Warsaw")`)
	want := time.Date(2027, 3, 28, 6, 0, 0, 0, time.UTC).Unix()
	if got := mustExec(t, engine, `local n = WEEK:nextChange() return n.value .. " " .. string.format("%d", n.at)`); got != "21 "+strconv.FormatInt(want, 10) {
		t.Errorf("next change: %s, want 21 at %d", got, want)
	}
}
