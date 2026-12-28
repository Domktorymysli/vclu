package lua

import (
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// bindHarness: a device that confirms a write later (setValue only records it; report(v)
// is its report, as a relay over Wi-Fi or a CLU does), timers run by hand, and a plain
// source whose value may be nil.
const bindHarness = `
INTERVALS = {}
EventBus:getShared().setInterval = function(self, fn, ms) INTERVALS[#INTERVALS + 1] = fn return #INTERVALS end
TIMEOUTS = {}
EventBus:getShared().setTimeout = function(self, fn, ms) TIMEOUTS[#TIMEOUTS + 1] = fn return 1000 + #TIMEOUTS end
EventBus:getShared().clearInterval = function(self, id)
	if not id then return end
	if id > 1000 then TIMEOUTS[id - 1000] = false else INTERVALS[id] = false end
end
function tick() for i, fn in ipairs(INTERVALS) do if fn then fn() end end end
-- runs the timeouts due (the settle after a cover's last report)
function settle()
	local due = TIMEOUTS
	TIMEOUTS = {}
	for i, fn in ipairs(due) do if fn then fn() end end
	return #due
end
function device(name, cls, opts)
	local d = (cls or VirtualNumber):new(name, opts)
	d.sent = {}
	local function record(self, v) self.sent[#self.sent + 1] = tostring(v) end
	if d.setPosition then d.setPosition = record else d.setValue = record end
	function d:report(v) self:updateState(v) end
	function d:log() return table.concat(self.sent, ",") end
	return d
end
function source(v)
	local s = { v = v, cbs = {}, _name = "source" }
	function s:getValue() return self.v end
	function s:onChange(cb) self.cbs[#self.cbs + 1] = cb return function() self.cbs = {} end end
	function s:change(nv) local old = self.v self.v = nv for i, cb in ipairs(self.cbs) do cb(nv, old) end end
	return s
end
`

func newBindEngine(t *testing.T) *LuaEngine {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, bindHarness)
	return engine
}

// A switch both ways: a change on either side reaches the other once; the relay's late
// reports of what bind wrote (also an old one after a quick on-off) do not come back;
// after unbind nothing is copied.
func TestBindSwitchTwoWay(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local dout = VirtualSwitch:new("dout", { initial = 1 })
local relay = device("relay", VirtualSwitch)
local unbind = bind(dout, relay)
local out = { "start " .. relay:log() }
relay:report(1)
dout:switchOff()
dout:switchOn()
dout:switchOff()
out[#out + 1] = "sent " .. relay:log()
relay:report(0) relay:report(1) relay:report(0)
out[#out + 1] = "echo " .. tostring(dout:getValue())
relay:report(1)
out[#out + 1] = "relay " .. tostring(dout:getValue()) .. " " .. relay:log()
unbind()
relay:report(0)
local after = dout:getValue()
dout:switchOff()
out[#out + 1] = "unbound " .. tostring(after) .. " " .. relay:log()
return table.concat(out, " | ")`)
	if got != "start 1 | sent 1,0,1,0 | echo 0 | relay 1 1,0,1,0 | unbound 1 1,0,1,0" {
		t.Errorf("got %s", got)
	}
}

// A 0..1 dimmer and a 0..100 one: map and unmap convert each way, a change on each side
// is written once, the start copies the first.
func TestBindDimmerMap(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local dim = VirtualDimmer:new("dim", { initial = 0.5 })
local zig = device("zigbee")
bind(dim, zig, { map = function(v) return v * 100 end, unmap = function(v) return v / 100 end })
local out = { zig:log() }
zig:report(50)
dim:setValue(0.25)
zig:report(25)
out[#out + 1] = zig:log()
zig:report(80)
out[#out + 1] = tostring(dim:getValue()) .. " " .. zig:log()
return table.concat(out, " | ")`)
	if got != "50 | 50,25 | 0.8 50,25" {
		t.Errorf("got %s", got)
	}
}

// A cover whose device counts 0 = open: the position is written mapped, the reports on the
// way to it do not move the cover back, a move from the device comes over once settled.
func TestBindCoverReversed(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local cover = VirtualCover:new("cover", { initial = 100 })
local dev = device("shutter", nil, { initial = 50 })
bind(cover, dev, { map = function(v) return 100 - v end, unmap = function(v) return 100 - v end })
local out = { dev:log() }
dev:report(0)
cover:setPosition(30)
dev:report(20) dev:report(50) dev:report(70)
out[#out + 1] = tostring(cover:getPosition()) .. " " .. dev:log()
dev:report(10)
out[#out + 1] = tostring(cover:getPosition()) .. " " .. dev:log()
return table.concat(out, " | ")`)
	if got != "0 | 30 0,70 | 90 0,70" {
		t.Errorf("got %s", got)
	}
}

// A report on the way that never reaches the written value stops being an echo after
// ECHO_SECONDS.
func TestBindEchoExpires(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local now = { t = 1000 }
Bind.now = function() return now.t end
local a = VirtualNumber:new("a", { initial = 1 })
local b = device("b")
bind(a, b)
b:report(1)
a:setValue(5)
b:report(4)
local before = a:getValue()
now.t = now.t + Bind.ECHO_SECONDS + 1
b:report(3)
return tostring(before) .. " " .. tostring(a:getValue())`)
	if got != "5 3" {
		t.Errorf("got %s", got)
	}
}

// oneWay copies only a to b; initial picks the side copied at start, false none.
func TestBindOneWayAndInitial(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local out = {}
local sensor = VirtualSensor:new("s", { initial = 1 })
local mirror = VirtualSensor:new("m")
bind(sensor, mirror, { oneWay = true })
mirror:updateState(0)
sensor:updateState(0) sensor:updateState(1)
out[#out + 1] = tostring(sensor:getValue()) .. tostring(mirror:getValue())
local a = VirtualNumber:new("a", { initial = 1 })
local b = VirtualNumber:new("b", { initial = 2 })
bind(a, b, { initial = b })
out[#out + 1] = tostring(a:getValue()) .. tostring(b:getValue())
local c = VirtualNumber:new("c", { initial = 3 })
local d = VirtualNumber:new("d", { initial = 4 })
bind(c, d, { initial = false })
out[#out + 1] = tostring(c:getValue()) .. tostring(d:getValue())
return table.concat(out, " ")`)
	if got != "11 22 34" {
		t.Errorf("got %s", got)
	}
}

// true and 1 are one value; nil is never written; a side without a value yet (a Grenton
// object before its first report fires no onChange) is read until it has one.
func TestBindBooleanNilAndWait(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local out = {}
local src = source(nil)
local sw = device("sw", VirtualSwitch)
bind(src, sw, { oneWay = true })
out[#out + 1] = "wait[" .. sw:log() .. "]"
tick()
src.v = true
tick() tick()
out[#out + 1] = sw:log()
sw:report(1)
src:change(nil)
src:change(false)
out[#out + 1] = sw:log()
return table.concat(out, " ")`)
	if got != "wait[] 1 1,0" {
		t.Errorf("got %s", got)
	}
}

// What cannot be bound is an error at bind, at the caller's line.
func TestBindErrors(t *testing.T) {
	engine := newBindEngine(t)
	cases := map[string]string{
		`bind({}, VirtualSwitch:new("x"))`:                                                    "a needs onChange",
		`bind(VirtualSwitch:new("x"), source(1))`:                                             "b cannot be written",
		`bind(source(1), VirtualSwitch:new("x"))`:                                             "a cannot be written",
		`bind(VirtualSwitch:new("x"), VirtualSwitch:new("y"), { oneway = true })`:             "unknown option oneway",
		`bind(VirtualDimmer:new("x"), VirtualNumber:new("y"), { map = math.floor })`:          "needs unmap",
		`local a = VirtualSwitch:new("x") bind(a, a)`:                                         "same object",
		`bind(VirtualSwitch:new("x"), VirtualSwitch:new("y"), { initial = 1 })`:               "initial must be",
		`local b = VirtualSwitch:new("y") bind(source(1), b, { oneWay = true, initial = b })`: "needs two ways",
	}
	for code, want := range cases {
		engine.SetGlobal("CODE", lua.LString(code))
		got := mustExec(t, engine, `local f = loadstring(CODE, "module") local ok, err = pcall(f) return tostring(ok) .. " " .. tostring(err)`)
		if !strings.HasPrefix(got, "false module:1: bind: ") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", code, got)
		}
	}
	// oneWay needs no write on a
	mustExec(t, engine, `bind(source(1), VirtualSwitch:new("z"), { oneWay = true })`)
}

// An error in map or in the write is logged; the source's other listeners still run.
func TestBindMapErrorLogged(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
WARN = {}
local logger = Logger:getShared()
local warn = logger.warn
logger.warn = function(self, fmt, ...) WARN[#WARN + 1] = string.format(fmt, ...) end
local a = VirtualNumber:new("a", { initial = 1 })
local b = VirtualNumber:new("b")
bind(a, b, { oneWay = true, map = function(v) if v > 5 then error("too big") end return v end })
local seen = { n = 0 }
a:onChange(function() seen.n = seen.n + 1 end)
a:setValue(9)
a:setValue(2)
logger.warn = warn
return tostring(b:getValue()) .. " " .. seen.n .. " " .. tostring(WARN[1] and WARN[1]:find("too big", 1, true) ~= nil)`)
	if got != "2 2 true" {
		t.Errorf("got %s", got)
	}
}

// A plugin control is read with get and written with set; its _notify after the device
// confirmed is no change of the other side.
func TestBindPluginControl(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local plugin = Plugin:new("@test/relay", {})
local dev = { on = 0, sent = {} }
plugin:control("relay", function() return dev.on end, function(v) dev.sent[#dev.sent + 1] = tostring(v) end)
local relay = plugin:get("relay")
relay:_notify()
local dout = VirtualSwitch:new("dout")
bind(dout, relay)
dout:switchOn()
dev.on = 1 relay:_notify()
dev.on = 0 relay:_notify()
return table.concat(dev.sent, ",") .. " " .. tostring(dout:getValue())`)
	if got != "1 0" {
		t.Errorf("got %s", got)
	}
}

// A write the device never confirms, then a change made on the device by hand: a value
// other than the written one is a change at once, not an echo.
func TestBindChangeByHandWhileWaiting(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local out = {}
local mode = VirtualText:new("mode", { initial = "eco" })
local dev = device("dev", VirtualText, { initial = "eco" })
bind(mode, dev)
mode:setValue("comfort")
dev:report("off")
out[#out + 1] = mode:getValue() .. " " .. dev:log()
local dout = VirtualSwitch:new("dout", { initial = 1 })
local relay = device("relay", VirtualSwitch, { initial = 1 })
bind(dout, relay)
dout:switchOff()
relay:report(0) relay:report(1)
out[#out + 1] = tostring(dout:getValue()) .. " " .. relay:log()
return table.concat(out, " | ")`)
	if got != "off comfort | 1 0" {
		t.Errorf("got %s", got)
	}
}

// A cover stopped on the way: once its reports stop, its position is a change of the
// other side; one that reaches the written position leaves nothing to settle.
func TestBindCoverStoppedOnTheWay(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local cover = VirtualCover:new("cover", { initial = 100 })
local dev = device("shutter", VirtualCover, { initial = 100 })
bind(cover, dev)
cover:setPosition(20)
dev:report(70) dev:report(60) dev:report(55)
local before = cover:getPosition()
settle()
local out = { tostring(before) .. " " .. tostring(cover:getPosition()) .. " " .. dev:log() }
cover:setPosition(30)
dev:report(40) dev:report(30)
settle()
out[#out + 1] = tostring(cover:getPosition()) .. " " .. dev:log()
return table.concat(out, " | ")`)
	if got != "20 55 20 | 30 20,30" {
		t.Errorf("got %s", got)
	}
}

// A 0..100 device that rounds (33 for 33.33): its report confirms the write, nothing comes
// back to the dimmer and nothing is written again.
func TestBindDimmerRoundingNoLoop(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local dim = VirtualDimmer:new("dim", { initial = 0 })
local dev = device("dev")
bind(dim, dev, { map = function(v) return v * 100 end, unmap = function(v) return v / 100 end })
dim:setValue(1 / 3)
dev:report(33)
settle()
dev:report(34)
settle()
return string.format("%.4f %s", dim:getValue(), dev:log())`)
	if got != "0.3400 33.33333333333333" {
		t.Errorf("got %s", got)
	}
}

// Binding a pair again replaces the binding: one write per change.
func TestBindPairAgainReplaces(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local a = VirtualNumber:new("a", { initial = 1 })
local b = device("b", nil, { initial = 1 })
bind(a, b)
bind(b, a, { initial = false })
bind(a, b)
a:setValue(5)
return b:log()`)
	if got != "5" {
		t.Errorf("got %s", got)
	}
}

// revert = true: a write b does not take sets a back to b's value: one that fails at once,
// one b does not confirm within REVERT_SECONDS; a confirmed one and one b reports moving
// towards stay; a bind without revert keeps the written value.
func TestBindRevert(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local out = {}
-- a relay that fails: the DOUT goes back at once
local dout = VirtualSwitch:new("dout")
local broken = { v = 0, cbs = {}, _name = "broken" }
function broken:getValue() return self.v end
function broken:setValue(v) error("offline") end
function broken:onChange(cb) self.cbs[#self.cbs + 1] = cb return function() end end
bind(dout, broken, { revert = true, initial = broken })
dout:switchOn()
out[#out + 1] = "failed " .. tostring(dout:getValue())

-- a relay that never answers: the DOUT goes back after the timeout
local dout2 = VirtualSwitch:new("dout2")
local silent = device("silent", VirtualSwitch)
silent:report(0)
bind(dout2, silent, { revert = true, initial = silent })
dout2:switchOn()
local before = dout2:getValue()
settle()
out[#out + 1] = "silent " .. tostring(before) .. ">" .. tostring(dout2:getValue()) .. " " .. silent:log()

-- one that confirms keeps the value
local dout3 = VirtualSwitch:new("dout3")
local good = device("good", VirtualSwitch)
good:report(0)
bind(dout3, good, { revert = true, initial = good })
dout3:switchOn()
good:report(1)
settle()
out[#out + 1] = "confirmed " .. tostring(dout3:getValue())

-- a cover moving towards the position is following
local cover = VirtualCover:new("cover", { initial = 0 })
local motor = device("motor", nil, { initial = 0 })
bind(cover, motor, { revert = true, initial = motor })
local logger = Logger:getShared()
local warn = logger.warn
local reverted = { n = 0 }
logger.warn = function(self, fmt, ...) if string.format(fmt, ...):find("did not follow") then reverted.n = reverted.n + 1 end end
cover:setPosition(80)
motor:report(20)
-- the silence timeout comes while it moves: not reverted
local watchTimeout = TIMEOUTS[1]
TIMEOUTS = {}
watchTimeout()
motor:report(80)
settle()
logger.warn = warn
out[#out + 1] = "moving " .. reverted.n

-- without revert the DOUT keeps what was set
local dout4 = VirtualSwitch:new("dout4")
local silent2 = device("silent2", VirtualSwitch)
silent2:report(0)
bind(dout4, silent2, { initial = silent2 })
dout4:switchOn()
settle()
out[#out + 1] = "plain " .. tostring(dout4:getValue())
return table.concat(out, " | ")`)
	if got != "failed 0 | silent 1>0 1 | confirmed 1 | moving 0 | plain 1" {
		t.Errorf("got %s", got)
	}
}

// A device that settles on another value than the written one is reverted once it stops
// moving (SETTLE_MS), with the reason and the value a went back to given to a revert function;
// the 60 s wait is only for silence.
func TestBindRevertContraryReport(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local seen = {}
local level = VirtualNumber:new("level")
local dev = device("dev")
dev:report(2)
bind(level, dev, { initial = dev, revert = function(why, v) seen[#seen + 1] = why .. " " .. tostring(v) end })
level:setValue(5)
dev:report(3)
settle()
return tostring(level:getValue()) .. " " .. table.concat(seen, ",") .. " " .. Bind.REVERT_SECONDS`)
	if got != "3 did not follow 3 60" {
		t.Errorf("got %s", got)
	}
}

// revert needs two ways and a boolean, at the caller's line.
func TestBindRevertErrors(t *testing.T) {
	engine := newBindEngine(t)
	for code, want := range map[string]string{
		`bind(VirtualSwitch:new("x"), VirtualSwitch:new("y"), { oneWay = true, revert = true })`: "needs two ways",
		`bind(VirtualSwitch:new("x"), VirtualSwitch:new("y"), { revert = 5 })`:                   "revert must be true, false or a function",
	} {
		engine.SetGlobal("CODE", lua.LString(code))
		got := mustExec(t, engine, `local f = loadstring(CODE, "module") local ok, err = pcall(f) return tostring(ok) .. " " .. tostring(err)`)
		if !strings.HasPrefix(got, "false module:1: bind: ") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", code, got)
		}
	}
}

// A dimmer whose state is not known yet (a device's first reading) takes a number without
// an error, and the first brightness above 0 is a switch-on.
func TestDimmerFirstReading(t *testing.T) {
	engine := newBindEngine(t)
	got := mustExec(t, engine, `
local dim = VirtualDimmer:new("dim")
dim._state = nil
local on = 0
dim:onSwitchOn(function() on = on + 1 end)
dim:updateState(0.4)
return tostring(dim:getValue()) .. " " .. on`)
	if got != "0.4 1" {
		t.Fatalf("got %q", got)
	}
}
