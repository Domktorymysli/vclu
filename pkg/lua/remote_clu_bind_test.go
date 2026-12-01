package lua

import (
	"strings"
	"testing"
)

// cluBindHarness, on top of featureHarness: timers run by hand, a wrapped write
// "(function() setVar(...) Script() end)()" is applied as the CLU would (RAN lists the OM
// scripts run), blocking sends are counted, restart(v) puts a feature back at its OM value.
const cluBindHarness = `
TIMEOUTS = {}
INTERVALS = {}
CANCELLED = {}
TIMER_SEQ = { n = 0 }
EventBus:getShared().setTimeout = function(self, fn, ms)
	TIMER_SEQ.n = TIMER_SEQ.n + 1
	TIMEOUTS[#TIMEOUTS + 1] = { fn = fn, id = 2000 + TIMER_SEQ.n }
	return 2000 + TIMER_SEQ.n
end
EventBus:getShared().setInterval = function(self, fn, ms) INTERVALS[#INTERVALS + 1] = fn return 1000 + #INTERVALS end
EventBus:getShared().clearInterval = function(self, id)
	if not id then return end
	if id > 2000 then CANCELLED[id] = true elseif id > 1000 then INTERVALS[id - 1000] = false end
end
function liveTimeouts()
	local n = 0
	for i, t in ipairs(TIMEOUTS) do if not CANCELLED[t.id] then n = n + 1 end end
	return n
end
function flush()
	while #TIMEOUTS > 0 do
		local t = table.remove(TIMEOUTS, 1)
		if not CANCELLED[t.id] then t.fn() end
	end
end
function tick() for i, fn in ipairs(INTERVALS) do if fn then fn() end end flush() end
RAN = {}
BLOCKING = { n = 0 }
local blocking = __go_send_command
__go_send_command = function(ip, script)
	BLOCKING.n = BLOCKING.n + 1
	return blocking(ip, script)
end
local noreply = __go_send_command_noreply
__go_send_command_noreply = function(ip, script)
	if script:match("^%(function%(%) setVar") then
		SENT[#SENT + 1] = script
		local env = setmetatable({ setVar = function(n, v) VALUES[n] = v end }, {
			__index = function(t, name) return function() RAN[#RAN + 1] = name end end })
		local f = loadstring("return " .. script)
		setfenv(f, env)
		f()
		return true
	end
	return noreply(ip, script)
end
function writes()
	local out = {}
	for i, s in ipairs(SENT) do if s:find("setVar", 1, true) then out[#out + 1] = s end end
	return table.concat(out, "\n")
end
function source(v)
	local s = { v = v, cbs = {}, _name = "source" }
	function s:getValue() return self.v end
	function s:onChange(cb) self.cbs[#self.cbs + 1] = cb return function() self.cbs = {} end end
	function s:change(nv) local old = self.v self.v = nv for i, cb in ipairs(self.cbs) do cb(nv, old) end end
	return s
end
SYNC = { enabled = true, ttl = 60, batchSize = 8, batchDelay = 50, objects = { "CLU221000290.DOU0001" }, features = {} }
function subscribe() LuaAPI.syncRemoteConfig(SYNC) RemoteSubscription.autoSubscribe() end
-- the CLU after a restart: the feature at its OM value, the next report or renewal answer says so
function renewAnswer(path)
	local sid = sessionOf(path)
	local values = {}
	for i, k in ipairs(SESSIONS[tostring(sid)]) do values[i] = VALUES[k] end
	RemoteSubscription.refresh("192.168.0.3", sid)
	RemoteSubscription.applyRenewAnswer("192.168.0.3", sid, values)
end
`

func newCLUBindEngine(t *testing.T, values string) *LuaEngine {
	t.Helper()
	engine, _ := newFeatureEngine(t, values)
	mustExec(t, engine, cluBindHarness)
	return engine
}

// bind adds the feature (not saved in the config), writes the value at start and on each
// change, never the same value twice nor nil, and never waits for the CLU.
func TestCLUBindWritesChanges(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_temp = 0`)
	got := mustExec(t, engine, `
LuaAPI.syncRemoteConfig(SYNC)
local src = source(21.5)
CLU221000290:bind("ha_temp", src)
flush()
local out = { tostring(VALUES.ha_temp) }
RemoteSubscription.autoSubscribe()
local f = _:get("CLU221000290.ha_temp")
out[#out + 1] = f._type .. " " .. tostring(f:getValue()) .. " " .. #RemoteFeatures.list
src:change(22) flush()
src:change(22) flush()
src:change(nil) flush()
src:change(22.5) flush()
out[#out + 1] = tostring(VALUES.ha_temp)
out[#out + 1] = writes()
out[#out + 1] = "blocking " .. BLOCKING.n
return table.concat(out, "\n")`)
	want := strings.Join([]string{
		"21.5",
		"CLU_FEATURE_NUMBER 21.5 0",
		"22.5",
		`setVar("ha_temp", 21.5)`,
		`setVar("ha_temp", 22)`,
		`setVar("ha_temp", 22.5)`,
		"blocking 1",
	}, "\n")
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// the one blocking send is autoSubscribe's clientRegister
	if regs := registers(t, engine); len(regs) != 1 || !strings.Contains(regs[0], `"ha_temp"`) {
		t.Errorf("the feature bind added is not subscribed: %q", regs)
	}
}

// script runs on the CLU after a write caused by a change, in the same message; not at start.
func TestCLUBindScript(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_pralka = 0`)
	got := mustExec(t, engine, `
subscribe()
local src = source(1)
CLU221000290:bind("ha_pralka", src, { script = "HaZmiana" })
flush()
local out = { tostring(VALUES.ha_pralka) .. " ran " .. #RAN }
src:change(0) flush()
out[#out + 1] = tostring(VALUES.ha_pralka) .. " ran " .. table.concat(RAN, ",")
out[#out + 1] = writes()
return table.concat(out, "\n")`)
	want := "1 ran 0\n0 ran HaZmiana\nsetVar(\"ha_pralka\", 1)\n(function() setVar(\"ha_pralka\", 0) HaZmiana() end)()"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A CLU back at its OM values (a restart, a configuration sent from OM) is seen in its next
// report or renewal answer: every bound feature is written again, in one message, without
// the script; a value the CLU already has is not.
func TestCLUBindRewriteAfterRestart(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_a = 0 VALUES.ha_b = 0 VALUES.ha_c = 7`)
	got := mustExec(t, engine, `
local a, b, c = source(10), source(20), source(7)
CLU221000290:bind("ha_a", a, { script = "Zmiana" })
CLU221000290:bind("ha_b", b, { script = "Zmiana" })
CLU221000290:bind("ha_c", c)
flush()
subscribe()
SENT = {}
VALUES.ha_a = 0 VALUES.ha_b = 0 VALUES.ha_c = 7
renewAnswer("CLU221000290.ha_a")
flush()
local out = { writes(), VALUES.ha_a .. " " .. VALUES.ha_b .. " " .. VALUES.ha_c .. " ran " .. #RAN }
SENT = {}
VALUES.ha_b = 5
push("CLU221000290.ha_b")
flush()
out[#out + 1] = writes() .. " " .. VALUES.ha_b
return table.concat(out, "\n")`)
	want := "(function() setVar(\"ha_a\", 10) setVar(\"ha_b\", 20) end)()\n10 20 7 ran 0\nsetVar(\"ha_b\", 20) 20"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A Grenton object bound before its first report (which fires no onChange) is written once
// the report has come.
func TestCLUBindWaitsForFirstReport(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_lamp = 0`)
	got := mustExec(t, engine, `
LuaAPI.syncRemoteConfig(SYNC)
CLU221000290:bind("ha_lamp", _:get("CLU221000290.DOU0001"))
flush()
local before = writes()
RemoteSubscription.autoSubscribe()
tick()
return "[" .. before .. "] " .. writes() .. " " .. tostring(VALUES.ha_lamp)`)
	if got != `[] setVar("ha_lamp", 1) 1` {
		t.Errorf("got %s", got)
	}
}

// unbind stops the writes and the rewrites; a second bind of a name replaces the first.
func TestCLUBindUnbindAndReplace(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_x = 0`)
	got := mustExec(t, engine, `
local one, two = source(1), source(2)
CLU221000290:bind("ha_x", one)
CLU221000290:bind("ha_x", two)
flush()
subscribe()
one:change(3) flush()
local out = { tostring(VALUES.ha_x) }
local unbind = CLU221000290:bind("ha_x", two)
flush()
unbind()
two:change(4) flush()
VALUES.ha_x = 0
push("CLU221000290.ha_x")
flush()
out[#out + 1] = tostring(VALUES.ha_x)
return table.concat(out, " ")`)
	if got != "2 0" {
		t.Errorf("got %s", got)
	}
}

// A feature picked on the Grenton page is the one bound, with its type: a boolean goes as
// 1/0 to a number feature; another type asked for is an error, as are a bad name or script.
func TestCLUBindPickedFeatureAndErrors(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.temp = 0`)
	got := mustExec(t, engine, `
SYNC.features = {{ clu = "CLU221000290", name = "temp", type = "number" }}
subscribe()
local before = _:get("CLU221000290.temp")
local src = source(true)
CLU221000290:bind("temp", src)
flush()
local out = { tostring(before == _:get("CLU221000290.temp")) .. " " .. tostring(VALUES.temp) }
for i, args in ipairs({
	{ "temp", source(1), { type = "string" } },
	{ "bad-name", source(1) },
	{ "ok", source(1), { script = "Zmiana()" } },
	{ "ok", {} },
	{ "ok", source(1), { scirpt = "x" } },
	{ "DOU0001", source(1) },
}) do
	local ok, err = pcall(CLU221000290.bind, CLU221000290, args[1], args[2], args[3])
	out[#out + 1] = tostring(ok) .. " " .. tostring(err):gsub("^.-CLU_REMOTE", "CLU_REMOTE")
end
return table.concat(out, "\n")`)
	for _, want := range []string{
		"true 1",
		"false CLU_REMOTE: bind(temp): CLU221000290.temp is a number feature on the Grenton page",
		"false CLU_REMOTE: feature name must be a Lua identifier",
		"false CLU_REMOTE: bind: script must be the name of an OM script",
		"false CLU_REMOTE: bind needs an object with onChange",
		"false CLU_REMOTE: bind: unknown option scirpt",
		"false CLU_REMOTE: bind(DOU0001): CLU221000290.DOU0001 is an object of the project",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// A feature bind added stays when the Sync config changes, and goes with a reload.
func TestCLUBindFeatureKeptOverConfigChange(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_t = 0`)
	got := mustExec(t, engine, `
CLU221000290:bind("ha_t", source("21"))
flush()
SYNC.objects = {}
subscribe()
local f = _:get("CLU221000290.ha_t")
return tostring(f ~= nil) .. " " .. f._type .. " " .. VALUES.ha_t`)
	if got != "true CLU_FEATURE_TEXT 21" {
		t.Errorf("got %s", got)
	}
	if err := engine.Reinitialize("VCLU"); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `return tostring(#RemoteFeatures.declared) .. " " .. tostring(CLU221000290)`); got != "0 nil" {
		t.Errorf("after a reload: %s", got)
	}
}

// A Lua keyword is no feature name nor script name.
func TestCLUBindRefusesKeywords(t *testing.T) {
	engine := newCLUBindEngine(t, ``)
	got := mustExec(t, engine, `
local out = {}
for i, args in ipairs({ { "end", {} }, { "ok", { script = "end" } }, { "ok", { script = "return" } } }) do
	local ok, err = pcall(CLU221000290.bind, CLU221000290, args[1], source(1), args[2])
	out[#out + 1] = tostring(ok) .. " " .. tostring(err):gsub("^.-CLU_REMOTE", "CLU_REMOTE")
end
return table.concat(out, "\n")`)
	want := "false CLU_REMOTE: bind: a feature cannot be named end, a Lua keyword\n" +
		"false CLU_REMOTE: bind: script must be the name of an OM script, got end\n" +
		"false CLU_REMOTE: bind: script must be the name of an OM script, got return"
	if got != want {
		t.Errorf("got:\n%s", got)
	}
}

// A feature bind adds after the CLUs were subscribed (a timer, vclu_exec) joins their
// sessions: one autoSubscribe RESUBSCRIBE_MS after the last of a series.
func TestCLUBindLateFeatureSubscribed(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_a = 0 VALUES.ha_b = 0`)
	got := mustExec(t, engine, `
subscribe()
flush()
CLU221000290:bind("ha_a", source(1))
CLU221000290:bind("ha_b", source(2))
return #TIMEOUTS .. " " .. liveTimeouts()`)
	// the second resubscribe clears the first; one flush for both writes
	if got != "3 2" {
		t.Errorf("timers: %s", got)
	}
	mustExec(t, engine, `flush()`)
	regs := registers(t, engine)
	if len(regs) != 2 || !strings.Contains(regs[1], `"ha_a", "ha_b"`) {
		t.Errorf("subscribed again: %q", regs)
	}
}

// A type changed on the Grenton page makes a new object: the binding moves to it with a
// warning and writes its start; unticking the feature keeps the bound one.
func TestCLUBindFollowsTypeChange(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.temp = 0`)
	got := mustExec(t, engine, `
SYNC.features = {{ clu = "CLU221000290", name = "temp", type = "number" }}
subscribe()
local src = source(21)
CLU221000290:bind("temp", src)
flush()
SYNC.features = {{ clu = "CLU221000290", name = "temp", type = "string" }}
subscribe()
flush()
local f = _:get("CLU221000290.temp")
local out = { f._type .. " " .. type(VALUES.temp) .. ":" .. tostring(VALUES.temp) }
src:change(22) flush()
out[#out + 1] = type(VALUES.temp) .. ":" .. tostring(VALUES.temp)
local moved = false
for i, w in ipairs(WARN) do if w:find("the binding moves", 1, true) then moved = true end end
out[#out + 1] = tostring(moved)
SYNC.features = {}
subscribe()
src:change(23) flush()
out[#out + 1] = tostring(_:get("CLU221000290.temp") ~= nil) .. " " .. tostring(VALUES.temp)
return table.concat(out, " | ")`)
	if got != "CLU_FEATURE_TEXT string:21 | string:22 | true | true 23" {
		t.Errorf("got %s", got)
	}
}

// A virtual object at its default (a reload without persist) is not written over the CLU's
// value: the CLU's value seeds it, a later change is written and rewritten after a restart.
func TestCLUBindUnseededVirtualTakesCLUValue(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_t = 21.5`)
	got := mustExec(t, engine, `
local n = VirtualNumber:new("t")
CLU221000290:bind("ha_t", n)
flush()
tick()
local out = { "[" .. writes() .. "] " .. tostring(n:getValue()) }
subscribe()
tick()
out[#out + 1] = "[" .. writes() .. "] " .. tostring(n:getValue()) .. " " .. tostring(VALUES.ha_t)
n:setValue(22) flush()
VALUES.ha_t = 0
push("CLU221000290.ha_t")
flush()
out[#out + 1] = writes() .. " " .. tostring(VALUES.ha_t)
return table.concat(out, "\n")`)
	want := "[] 0\n[] 21.5 21.5\nsetVar(\"ha_t\", 22)\nsetVar(\"ha_t\", 22) 22"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// An object with a value (initial, persisted, set before the CLU answered) is written at
// start as before; one the CLU has no value for waits for its own.
func TestCLUBindSeededVirtualWritten(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_a = 1 VALUES.ha_b = 1 VALUES.ha_c = 1`)
	got := mustExec(t, engine, `
persist("virtual-objects"):set("b", 7)
local a = VirtualNumber:new("a", { initial = 5 })
local b = VirtualNumber:new("b", { persist = true })
local c = VirtualSwitch:new("c")
local d = VirtualNumber:new("d")
CLU221000290:bind("ha_a", a)
CLU221000290:bind("ha_b", b)
CLU221000290:bind("ha_c", c, { type = "number" })
CLU221000290:bind("ha_d", d)
c:setValue(0)
flush()
tick()
local out = { writes() }
SENT = {}
d:setValue(3) flush()
out[#out + 1] = writes()
return table.concat(out, "\n")`)
	// c set to its default fires no change: the next read writes it
	want := "(function() setVar(\"ha_a\", 5) setVar(\"ha_b\", 7) end)()\nsetVar(\"ha_c\", 0)\nsetVar(\"ha_d\", 3)"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Seeding from the CLU: at once when the feature's value is known at bind, 1/0 and true/false
// either way, a text; a value of another type is not taken (nor written); nothing is written
// back nor the script run, a later change is written with it; the CLU's own change after the
// start does not change the object (one way), the object's value is written again.
func TestCLUBindSeedCases(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_n = 4 VALUES.ha_b = true VALUES.ha_s = "ok" VALUES.ha_x = 5 VALUES.ha_d = 0`)
	got := mustExec(t, engine, `
DEBUG = {}
Logger:getShared().debug = function(self, fmt, ...)
	local ok, line = pcall(string.format, tostring(fmt), ...)
	DEBUG[#DEBUG + 1] = ok and line or tostring(fmt)
end
SYNC.features = {
	{ clu = "CLU221000290", name = "ha_n", type = "number" },
	{ clu = "CLU221000290", name = "ha_b", type = "boolean" },
	{ clu = "CLU221000290", name = "ha_s", type = "string" },
	{ clu = "CLU221000290", name = "ha_x", type = "number" },
	{ clu = "CLU221000290", name = "ha_d", type = "number" },
}
subscribe()
local n = VirtualSwitch:new("n")
local b = VirtualSwitch:new("b")
local s = VirtualText:new("s")
local x = VirtualText:new("x")
local d = VirtualNumber:new("d")
CLU221000290:bind("ha_n", n, { script = "Zmiana" })
CLU221000290:bind("ha_b", b)
CLU221000290:bind("ha_s", s)
CLU221000290:bind("ha_x", x)
CLU221000290:bind("ha_d", d)
local out = { n:getValue() .. " " .. b:getValue() .. " " .. s:getValue() .. " [" .. x:getValue() .. "] " .. d:getValue() }
flush() tick()
out[#out + 1] = "[" .. writes() .. "] ran " .. #RAN
-- the CLU's 0 is the default: taken, but no meter reading
out[#out + 1] = tostring(d._seeded) .. " " .. tostring(d._set)
n:setValue(0) flush()
out[#out + 1] = writes() .. " ran " .. table.concat(RAN, ",")
SENT = {}
VALUES.ha_b = false
push("CLU221000290.ha_b")
flush()
out[#out + 1] = b:getValue() .. " " .. writes() .. " " .. tostring(VALUES.ha_b)
return table.concat(out, "\n")`)
	want := strings.Join([]string{
		"4 1 ok [] 0",
		"[] ran 0",
		"false true",
		`(function() setVar("ha_n", 0) Zmiana() end)() ran Zmiana`,
		`1 setVar("ha_b", true) true`,
	}, "\n")
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// once, though the start is read each second
	debug := mustExec(t, engine, `
tick() tick()
local out = {}
for i, l in ipairs(DEBUG) do if l:find("not seeded", 1, true) then out[#out + 1] = l end end
return table.concat(out, "\n")`)
	if debug != "CLU_REMOTE 221000290: bind(ha_x): the CLU's 5 does not fit a string, not seeded" {
		t.Errorf("debug: %q", debug)
	}
}

// With map the object is not seeded from the CLU: nothing is written until it is set.
func TestCLUBindMapNotSeeded(t *testing.T) {
	engine := newCLUBindEngine(t, `VALUES.ha_m = 50`)
	got := mustExec(t, engine, `
subscribe()
local n = VirtualNumber:new("m")
CLU221000290:bind("ha_m", n, { map = function(v) return v * 100 end })
flush() tick()
local out = { "[" .. writes() .. "] " .. n:getValue() }
n:setValue(0.3) flush()
out[#out + 1] = writes()
return table.concat(out, "\n")`)
	if got != "[] 0\nsetVar(\"ha_m\", 30)" {
		t.Errorf("got:\n%s", got)
	}
}
