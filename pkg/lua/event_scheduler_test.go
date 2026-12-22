package lua

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// A CLU's event scheduler (class 43, #438): its rule list read and edited, every change read
// back from the CLU. The CLU side is fakeEventScheduler on a fakeCLU.

// fakeEventScheduler is an EventScheduler object on the fake CLU: 16 rule ids, the list as
// text {{id, state, "rule"},...}, NextRule as one entry or N\A, State 0/1.
const fakeEventScheduler = `
SCH0001 = { rules = {}, state = 1 }
local function one(id, r) return string.format('{%d,%d,"%s"}', id, r.on, r.rule) end
function SCH0001:get(i)
	if i == 0 then
		local parts = {}
		for id = 1, 16 do
			if self.rules[id] then parts[#parts + 1] = one(id, self.rules[id]) end
		end
		return "{" .. table.concat(parts, ",") .. "}"
	elseif i == 1 then
		return self.current or "N\\A"
	elseif i == 2 then
		for id = 1, 16 do
			local r = self.rules[id]
			if r and r.on == 1 then return one(id, r) end
		end
		return "N\\A"
	elseif i == 5 then
		return self.state
	end
end
function SCH0001:execute(m, a)
	if m == 0 then self.state = 1
	elseif m == 1 then self.state = 0
	elseif m == 2 then
		for id = 1, 16 do
			if not self.rules[id] then self.rules[id] = { on = 1, rule = a } return id end
		end
		return 0
	elseif m == 3 then self.rules[a] = nil
	elseif m == 5 and self.rules[a] then self.rules[a].on = 1
	elseif m == 6 and self.rules[a] then self.rules[a].on = 0
	end
end
`

// schedulerCommands records the commands sent without a reply and runs them on the fake CLU.
type schedulerCommands struct {
	mu   sync.Mutex
	clu  *fakeCLU
	list []string
}

func (s *schedulerCommands) send(ip, script string) error {
	s.mu.Lock()
	s.list = append(s.list, script)
	s.mu.Unlock()
	_, _ = s.clu.send(ip, script)
	return nil
}

func (s *schedulerCommands) take() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := strings.Join(s.list, ";")
	s.list = nil
	return out
}

func newSchedulerEngine(t *testing.T) (*LuaEngine, *fakeCLU, *schedulerCommands) {
	t.Helper()
	clu := newFakeCLU(t)
	if err := clu.L.DoString(fakeEventScheduler); err != nil {
		t.Fatal(err)
	}
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	engine.SetCommandSender(clu.send)
	cmds := &schedulerCommands{clu: clu}
	engine.SetCommandNoReplySender(cmds.send)
	mustExec(t, engine, `
CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80003, EventBus:getShared())
SCH = RemoteEventScheduler:new(CLU212345678, "SCH0001", "harmonogram")
registerObject("CLU212345678.SCH0001", SCH)
RemoteEventScheduler.timer = { after = function(ms, fn) fn() end }`)
	return engine, clu, cmds
}

// settled waits until the scheduler's background read has ended.
func settled(t *testing.T, engine *LuaEngine) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if mustExec(t, engine, `return tostring(SCH._reading == true)`) == "false" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the scheduler's read never ended")
}

// rulesText is the scheduler's list as "id:on:rule" entries.
const rulesText = `(function()
	local out = {}
	for _, r in ipairs(SCH:getRules() or {}) do
		out[#out + 1] = r.id .. ":" .. tostring(r.enabled) .. ":" .. r.rule
	end
	return table.concat(out, "|")
end)()`

func TestEventSchedulerParseRules(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	for _, tc := range []struct{ in, want string }{
		{`nil`, `nil`},
		{`""`, ``},
		{`"{}"`, ``},
		{`"N\\A"`, ``},
		{`'{{1,1,"30 6 * * 1,2,3,4,5"}}'`, `1 on 6:30 days=1,2,3,4,5 rule=30 6 * * 1,2,3,4,5`},
		// many, out of order, one disabled, one every day
		{`'{{3,0,"0 22 * * *"}, {1,1,"15 7 * * 0,6"},{ 2 , 1 , "5 12 * * 3" }}'`,
			`1 on 7:15 days=0,6 rule=15 7 * * 0,6|2 on 12:5 days=3 rule=5 12 * * 3|3 off 22:0 days=* rule=0 22 * * *`},
		// as a quoted text, the way a CLU may answer a string feature
		{`'"{{4,1,\"0 8 * * *\"}}"'`, `4 on 8:0 days=* rule=0 8 * * *`},
		// a rule that does not read as one keeps its text, without fields
		{`'{{5,1,"*/5 * * * *"}}'`, `5 on nil:nil days=* rule=*/5 * * * *`},
		// days as a range, as the CLU may keep a rule made elsewhere
		{`'{{6,1,"0 7 * * 1-5"}}'`, `6 on 7:0 days=1,2,3,4,5 rule=0 7 * * 1-5`},
		// days or a time out of range: no fields, not "every day"
		{`'{{7,1,"0 7 * * 9"}}'`, `7 on nil:nil days=* rule=0 7 * * 9`},
		{`'{{8,1,"0 7 * * 5-1"}}'`, `8 on nil:nil days=* rule=0 7 * * 5-1`},
		{`'{{9,1,"75 7 * * *"}}'`, `9 on nil:nil days=* rule=75 7 * * *`},
		// not a rule list: unknown, not empty
		{`"table: 0x1234"`, `nil`},
		{`"error"`, `nil`},
		{`'{{1,1,"0 7 * * *"},{2,1}}'`, `nil`},
	} {
		got := mustExec(t, engine, `local list = RemoteEventScheduler.parseRules(`+tc.in+`)
			if list == nil then return "nil" end
			local out = {}
			for _, r in ipairs(list) do
				out[#out + 1] = string.format("%d %s %s:%s days=%s rule=%s", r.id, r.enabled and "on" or "off",
					tostring(r.hour), tostring(r.minute), r.days and table.concat(r.days, ",") or "*", r.rule)
			end
			return table.concat(out, "|")`)
		if got != tc.want {
			t.Errorf("parseRules(%s):\n got %s\nwant %s", tc.in, got, tc.want)
		}
	}
}

func TestEventSchedulerCheckRule(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	good := map[string]string{
		"30 6 * * 1,2,3,4,5": "30 6 * * 1,2,3,4,5",
		"0 0 * * *":          "0 0 * * *",
		"59 23 * * 6":        "59 23 * * 6",
		" 05  7 * *  3,1,3 ": "5 7 * * 1,3",
	}
	for in, want := range good {
		if got := mustExec(t, engine, `return (RemoteEventScheduler.checkRule("`+in+`"))`); got != want {
			t.Errorf("checkRule(%q) = %q, want %q", in, got, want)
		}
	}
	bad := map[string]string{
		"60 6 * * 1":     "minute",
		"-1 6 * * 1":     "minute",
		"30 24 * * 1":    "hour",
		"30 x * * 1":     "hour",
		"30 6 1 * 1":     "always *",
		"30 6 * 12 1":    "always *",
		"30 6 * * 7":     "0-6",
		"30 6 * * 1-5":   "ranges",
		"30 6 * * 1,,2":  "0-6",
		"30 6 * *":       "5 fields",
		"30 6 * * 1 2":   "5 fields",
		"":               "5 fields",
		"30 6 * * mon":   "0-6",
		"30 6 * * 1;x()": "0-6",
	}
	for in, reason := range bad {
		got := mustExec(t, engine, `local r, why = RemoteEventScheduler.checkRule("`+in+`") return tostring(r) .. "|" .. tostring(why)`)
		if !strings.HasPrefix(got, "nil|") || !strings.Contains(got, reason) {
			t.Errorf("checkRule(%q) = %s, want refused naming %q", in, got, reason)
		}
	}
	if got := mustExec(t, engine, `local r, why = RemoteEventScheduler.checkRule(630) return tostring(r) .. "|" .. tostring(why)`); !strings.HasPrefix(got, "nil|") {
		t.Errorf("a number as a rule: %s", got)
	}
}

// Reading starts in the background: nothing until the CLU answers, then the list, the next
// rule and the state.
func TestEventSchedulerReads(t *testing.T) {
	engine, clu, _ := newSchedulerEngine(t)
	if err := clu.L.DoString(`SCH0001.rules = { [2] = { on = 0, rule = "0 22 * * *" }, [5] = { on = 1, rule = "30 6 * * 1,2,3,4,5" } }`); err != nil {
		t.Fatal(err)
	}
	// the read waits for its timer: nothing is known before it
	mustExec(t, engine, `RemoteEventScheduler.timer = { after = function(ms, fn) LATER = fn end }`)
	if got := mustExec(t, engine, `return tostring(SCH:getRules() == nil and LATER ~= nil)`); got != "true" {
		t.Errorf("before the first read: %s", got)
	}
	mustExec(t, engine, `LATER()`)
	settled(t, engine)
	if got := mustExec(t, engine, `return `+rulesText); got != "2:false:0 22 * * *|5:true:30 6 * * 1,2,3,4,5" {
		t.Errorf("rules %s", got)
	}
	if got := mustExec(t, engine, `local n = SCH:getNextRule() return n.id .. " " .. n.hour .. ":" .. n.minute .. " " .. tostring(SCH:getState()) .. " " .. tostring(SCH:isRunning())`); got != "5 6:30 1 true" {
		t.Errorf("next and state: %s", got)
	}
	// reads go as get without return (CLU:execute with return times out)
	clu.mu.Lock()
	defer clu.mu.Unlock()
	for _, s := range clu.sent {
		if strings.Contains(s, "return") {
			t.Errorf("sent %q", s)
		}
	}
}

// A refused timer (nil or a negative id, at the timer limit) leaves no read pending forever.
func TestEventSchedulerRefusedTimer(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, `
CLU212345678 = CLU_REMOTE:new(212345678, 0xC0A80003, EventBus:getShared())
SCH = RemoteEventScheduler:new(CLU212345678, "SCH0001", "harmonogram")`)
	for _, id := range []string{"-1", "nil"} {
		got := mustExec(t, engine, `
			EventBus:getShared().setTimeout = function() return `+id+` end
			SCH:refresh()
			local first = SCH._reading
			EventBus:getShared().setTimeout = nil
			SCH:refresh()
			return tostring(first) .. "," .. tostring(SCH._reading)`)
		if got != "false,true" {
			t.Errorf("setTimeout returning %s: %s", id, got)
		}
		mustExec(t, engine, `SCH._reading = false`)
	}
}

// The rule that has just fired (CurrentRule, feature 1) is read with the others; N\A is none.
func TestEventSchedulerCurrentRule(t *testing.T) {
	engine, clu, _ := newSchedulerEngine(t)
	if err := clu.L.DoString(`SCH0001.rules = { [4] = { on = 1, rule = "15 7 * * 0,6" } }
		SCH0001.current = '{4,1,"15 7 * * 0,6"}'`); err != nil {
		t.Fatal(err)
	}
	current := `(function() local c = SCH:getCurrentRule()
		return c and (c.id .. " " .. c.hour .. ":" .. c.minute .. " " .. table.concat(c.days, ",") .. " " .. tostring(c.enabled)) or "nil" end)()`
	mustExec(t, engine, `RemoteEventScheduler.timer = { after = function(ms, fn) LATER = fn end }`)
	if got := mustExec(t, engine, `return `+current); got != "nil" {
		t.Errorf("before the first read: %s", got)
	}
	mustExec(t, engine, `LATER()`)
	settled(t, engine)
	if got := mustExec(t, engine, `return `+current); got != "4 7:15 0,6 true" {
		t.Errorf("current rule: %s", got)
	}
	// a copy: changing it changes nothing kept
	mustExec(t, engine, `SCH:getCurrentRule().id = 9`)
	if got := mustExec(t, engine, `return SCH:getCurrentRule().id`); got != "4" {
		t.Errorf("the kept rule changed: %s", got)
	}
	// a minute later the CLU says N\A: none
	if err := clu.L.DoString(`SCH0001.current = nil`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `SCH:refresh() LATER()`)
	settled(t, engine)
	if got := mustExec(t, engine, `return `+current); got != "nil" {
		t.Errorf("after N\\A: %s", got)
	}
}

// Every change sends its method with its argument, then the list is read again from the CLU.
func TestEventSchedulerChangesReadAgain(t *testing.T) {
	engine, clu, cmds := newSchedulerEngine(t)
	mustExec(t, engine, `SCH:getRules()`)
	settled(t, engine)
	for _, tc := range []struct{ call, sent, rules string }{
		{`SCH:addRule("30 6 * * 5,1")`, `SCH0001:execute(2, "30 6 * * 1,5")`, `1:true:30 6 * * 1,5`},
		{`SCH:addRule("0 22 * * *")`, `SCH0001:execute(2, "0 22 * * *")`, `1:true:30 6 * * 1,5|2:true:0 22 * * *`},
		{`SCH:disableRule(1)`, `SCH0001:execute(6, 1)`, `1:false:30 6 * * 1,5|2:true:0 22 * * *`},
		{`SCH:enableRule(1)`, `SCH0001:execute(5, 1)`, `1:true:30 6 * * 1,5|2:true:0 22 * * *`},
		{`SCH:deleteRule(2)`, `SCH0001:execute(3, 2)`, `1:true:30 6 * * 1,5`},
		{`SCH:stop()`, `SCH0001:execute(1)`, `1:true:30 6 * * 1,5`},
		{`SCH:start()`, `SCH0001:execute(0)`, `1:true:30 6 * * 1,5`},
	} {
		clu.mu.Lock()
		clu.sent = nil
		clu.mu.Unlock()
		if got := mustExec(t, engine, `return tostring((`+tc.call+`))`); got != "true" {
			t.Errorf("%s returned %s", tc.call, got)
		}
		settled(t, engine)
		if got := cmds.take(); got != tc.sent {
			t.Errorf("%s sent %q, want %q", tc.call, got, tc.sent)
		}
		// read again: the list first, from the CLU
		var reads []string
		clu.mu.Lock()
		for _, s := range clu.sent {
			if strings.Contains(s, ":get(") {
				reads = append(reads, s)
			}
		}
		clu.mu.Unlock()
		if len(reads) == 0 || reads[0] != "SCH0001:get(0)" {
			t.Errorf("%s: not read again, read %q", tc.call, reads)
		}
		if got := mustExec(t, engine, `return `+rulesText); got != tc.rules {
			t.Errorf("%s: rules %s, want %s", tc.call, got, tc.rules)
		}
	}
	if got := mustExec(t, engine, `return tostring(SCH:getState())`); got != "1" {
		t.Errorf("state after start: %s", got)
	}
	// what the CLU says wins over what was sent: a rule the CLU did not take is not shown
	if err := clu.L.DoString(`local add = SCH0001.execute
		function SCH0001:execute(m, a) if m == 2 then return 0 end return add(self, m, a) end`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `SCH:addRule("0 9 * * *")`)
	settled(t, engine)
	if got := mustExec(t, engine, `return `+rulesText); got != `1:true:30 6 * * 1,5` {
		t.Errorf("a rule the CLU refused is shown: %s", got)
	}
}

// A malformed rule or id is refused with its reason, and nothing goes to the CLU.
func TestEventSchedulerRefusesBadInput(t *testing.T) {
	engine, _, cmds := newSchedulerEngine(t)
	for _, call := range []string{
		`SCH:addRule("61 6 * * 1")`, `SCH:addRule("30 6 * * 1-5")`, `SCH:addRule("30 6 1 1 *")`, `SCH:addRule(nil)`,
		`SCH:deleteRule(0)`, `SCH:deleteRule(17)`, `SCH:enableRule(1.5)`, `SCH:disableRule("x")`,
	} {
		got := mustExec(t, engine, `local ok, why = `+call+` return tostring(ok) .. "|" .. tostring(why)`)
		if !strings.HasPrefix(got, "nil|") || got == "nil|nil" {
			t.Errorf("%s = %s, want refused with a reason", call, got)
		}
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent %q", got)
	}
	// a full list takes no more
	mustExec(t, engine, `SCH._rules = {}
		for id = 1, 16 do SCH._rules[id] = { id = id, enabled = true, rule = "0 0 * * *" } end`)
	if got := mustExec(t, engine, `local ok, why = SCH:addRule("0 1 * * *") return tostring(ok) .. "|" .. tostring(why)`); !strings.Contains(got, "full") {
		t.Errorf("full: %s", got)
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent to a full scheduler %q", got)
	}
}

// A read-only scheduler shows its rules and refuses every change, also a raw execute or set.
func TestEventSchedulerReadOnlyRefusesChanges(t *testing.T) {
	engine, clu, cmds := newSchedulerEngine(t)
	if err := clu.L.DoString(`SCH0001.rules = { [1] = { on = 1, rule = "30 6 * * 1" } }`); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `return tostring(SCH:readonly() == SCH) .. " " .. tostring(SCH:isReadOnly())`); got != "true true" {
		t.Errorf("readonly() chains: %s", got)
	}
	for _, call := range []string{
		`SCH:addRule("0 7 * * *")`, `SCH:deleteRule(1)`, `SCH:enableRule(1)`, `SCH:disableRule(1)`, `SCH:start()`, `SCH:stop()`,
	} {
		got := mustExec(t, engine, `local ok, why = `+call+` return tostring(ok) .. "|" .. tostring(why)`)
		if got != "nil|SCH0001 is read-only" {
			t.Errorf("%s = %s", call, got)
		}
	}
	for _, raw := range []string{`SCH:execute(3, 1)`, `SCH:set(5, 0)`} {
		if _, err := engine.Execute(raw); err == nil || !strings.Contains(err.Error(), "read-only") {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent %q", got)
	}
	// it still reads
	mustExec(t, engine, `SCH:getRules()`)
	settled(t, engine)
	if got := mustExec(t, engine, `return `+rulesText); got != "1:true:30 6 * * 1" {
		t.Errorf("rules %s", got)
	}
}

// An event scheduler is never exposed: exposeRegistry() leaves it out.
func TestEventSchedulerNotExposed(t *testing.T) {
	engine, _, _ := newSchedulerEngine(t)
	if got := mustExec(t, engine, `return tostring(SCH:_getExposeType())`); got != "nil" {
		t.Errorf("expose type %s", got)
	}
}

// What a plugin's widget gets: the scheduler read-only, its rules, next rule and state
// readable without the clu permission (the CLU is asked later, off the plugin's call), every
// change refused.
func TestEventSchedulerInPluginWidget(t *testing.T) {
	engine, clu, cmds := newSchedulerEngine(t)
	if err := clu.L.DoString(`SCH0001.rules = { [3] = { on = 1, rule = "15 7 * * 1,2" } }`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}
		PENDING = {}
		RemoteEventScheduler.timer = { after = function(ms, fn) PENDING[#PENDING + 1] = fn end }
		PluginSandbox:create("@jan/plan", { api = 2 })`)
	if _, e := runPlugin(t, engine, "@jan/plan", `
local p = Plugin:new("plan", {})
p:widget("event_scheduler", {
	options = { scheduler = { type = "object" } },
	draw = function(s) s:size(10, 10) end,
	values = function(o)
		local rules = o.scheduler:getRules()
		local first, next = rules and rules[1], o.scheduler:getNextRule()
		local ok = pcall(function() o.scheduler:addRule("0 8 * * *") end)
		return { n = rules and #rules or -1, first = first and (first.hour .. ":" .. first.minute .. " " .. table.concat(first.days, ",")) or "",
			next = next and next.id or 0, running = o.scheduler:isRunning() == true, changed = ok }
	end,
})
return p`); e != "nil" {
		t.Fatalf("plugin: %s", e)
	}
	if e := inModule(t, engine, "plan", `Dashboard.new('plan'):section('S')
		:widget('plan.event_scheduler', 'h', 'Harmonogram', { scheduler = _:get('CLU212345678.SCH0001') })
		:build()`); e != "" {
		t.Fatal(e)
	}
	var vals map[string]map[string]any
	dashJSON(t, engine, `Dashboard.API.getValues("plan")`, &vals)
	if v := vals["h"]; v["n"] != -1.0 || v["error"] != nil {
		t.Errorf("before the read: %v", v)
	}
	mustExec(t, engine, `for _, fn in ipairs(PENDING) do fn() end`)
	settled(t, engine)
	dashJSON(t, engine, `Dashboard.API.getValues("plan")`, &vals)
	if v := vals["h"]; v["n"] != 1.0 || v["first"] != "7:15 1,2" || v["next"] != 3.0 || v["running"] != true || v["changed"] != false {
		t.Errorf("values %v", v)
	}
	if got := cmds.take(); got != "" {
		t.Errorf("the plugin sent %q", got)
	}
}

// An answer that is not a rule list keeps the list read before; a failing OnRulesChange
// handler does not stop later reads.
func TestEventSchedulerReadKeepsListOnOddAnswer(t *testing.T) {
	engine, clu, _ := newSchedulerEngine(t)
	if err := clu.L.DoString(`SCH0001.rules = { [1] = { on = 1, rule = "30 6 * * 1" } }`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `SCH:getRules()`)
	settled(t, engine)
	if err := clu.L.DoString(`local get = SCH0001.get
		function SCH0001:get(i) if i == 0 and ODD then return ODD end return get(self, i) end
		ODD = "table: 0x1234"`); err != nil {
		t.Fatal(err)
	}
	readScheduler(t, engine)
	if got := mustExec(t, engine, `return `+rulesText); got != "1:true:30 6 * * 1" {
		t.Errorf("after an odd answer: %q", got)
	}

	mustExec(t, engine, `SCH:onEvent("OnRulesChange", function() error("handler") end)`)
	if err := clu.L.DoString(`ODD = nil; SCH0001.rules[2] = { on = 1, rule = "0 7 * * *" }`); err != nil {
		t.Fatal(err)
	}
	readScheduler(t, engine)
	if err := clu.L.DoString(`SCH0001.rules[3] = { on = 0, rule = "0 8 * * *" }`); err != nil {
		t.Fatal(err)
	}
	readScheduler(t, engine)
	if got := mustExec(t, engine, `return `+rulesText); got != "1:true:30 6 * * 1|2:true:0 7 * * *|3:false:0 8 * * *" {
		t.Errorf("after a failing handler: %q", got)
	}
}
