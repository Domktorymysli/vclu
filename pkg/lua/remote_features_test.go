package lua

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/history"
	lua "github.com/yuin/gopher-lua"
)

// featureHarness runs async and fire-and-forget sends through the blocking sender (the
// fake CLU) at once, and keeps timeouts and intervals in tables: round() is one poll with
// every request of it answered.
const featureHarness = `
__go_send_command_async = function(ip, script, id)
	local result, err = __go_send_command(ip, script)
	__vclu_command_reply(id, result or "", err)
	return true
end
__go_send_command_noreply = function(ip, script)
	__go_send_command(ip, script)
	return true
end
_timeouts, DELAYS = {}, {}
EventBus:getShared().setTimeout = function(self, fn, ms)
	table.insert(_timeouts, fn)
	DELAYS[#DELAYS + 1] = ms
	return #_timeouts
end
NOW = { t = 1000000 }
RemoteFeatures.now = function() return NOW.t end
-- past every CLU's backoff
function later() NOW.t = NOW.t + 301 end
INTERVALS = { n = 0 }
EventBus:getShared().setInterval = function(self, fn, ms)
	INTERVALS.n = INTERVALS.n + 1
	return INTERVALS.n
end
EventBus:getShared().clearInterval = function(self, id) end
function round()
	RemoteFeatures.poll()
	while #_timeouts > 0 do table.remove(_timeouts, 1)() end
end
WARN = {}
local logger = Logger:getShared()
local warn = logger.warn
logger.warn = function(self, fmt, ...)
	local ok, line = pcall(string.format, tostring(fmt), ...)
	WARN[#WARN + 1] = ok and line or tostring(fmt)
	return warn(self, fmt, ...)
end
CLU221000290 = CLU_REMOTE:new(221000290, 0xC0A80003, EventBus:getShared())
`

// cluSender wraps a fake CLU: names in poison make it stop answering (as a CLU that
// resets), and sent keeps every script.
type cluSender struct {
	mu     sync.Mutex
	clu    *fakeCLU
	poison []string
	sent   []string
}

func (s *cluSender) send(ip, script string) (string, error) {
	s.mu.Lock()
	s.sent = append(s.sent, script)
	poison := append([]string(nil), s.poison...)
	s.mu.Unlock()
	for _, p := range poison {
		if strings.Contains(script, `"`+p+`"`) {
			return "", errors.New("i/o timeout")
		}
	}
	return s.clu.send(ip, script)
}

func (s *cluSender) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.sent
	s.sent = nil
	return out
}

func newFeaturePollEngine(t *testing.T, values string) (*LuaEngine, *cluSender, *history.Store) {
	t.Helper()
	engine, store, _ := newHistoryEngine(t)
	clu := newFakeCLU(t)
	if err := clu.L.DoString(values); err != nil {
		t.Fatal(err)
	}
	s := &cluSender{clu: clu}
	engine.SetCommandSender(s.send)
	mustExec(t, engine, featureHarness)
	return engine, s, store
}

// readsOf gives, per script sent, the names it reads (getVar list) or "" for another script.
func readsOf(sent []string) []string {
	var out []string
	for _, s := range sent {
		i := strings.Index(s, "ipairs({")
		if i < 0 {
			out = append(out, "")
			continue
		}
		rest := s[i+len("ipairs({"):]
		out = append(out, strings.ReplaceAll(rest[:strings.Index(rest, "})")], `"`, ""))
	}
	return out
}

const threeFeatures = `LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 4, batchDelay = 50, objects = {},
	features = {
		{ clu = "CLU221000290", name = "temp", type = "number" },
		{ clu = "CLU221000290", name = "status", type = "string" },
		{ clu = "CLU221000290", name = "alarm", type = "boolean" },
	} })`

// A picked feature is an object CLU<serial>.<name> with its typed value: read alone once,
// then with the CLU's other features in one request, never starting with return.
func TestFeaturesPolledTogetherAfterAloneRead(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 status = "21" alarm = false`)
	mustExec(t, engine, threeFeatures)

	mustExec(t, engine, `round()`)
	first := readsOf(s.take())
	if strings.Join(first, " ") != "alarm status temp" {
		t.Errorf("first round reads %q, want each feature alone", first)
	}
	got := mustExec(t, engine, `
local out = {}
for i, n in ipairs({"temp", "status", "alarm"}) do
	local o = _:get("CLU221000290." .. n)
	out[#out + 1] = n .. "=" .. type(o:getValue()) .. ":" .. tostring(o:getValue())
end
return table.concat(out, " ")`)
	if got != "temp=number:21.5 status=string:21 alarm=boolean:false" {
		t.Errorf("values: %s", got)
	}

	mustExec(t, engine, `round()`)
	sent := s.take()
	if r := readsOf(sent); len(r) != 1 || r[0] != "alarm,status,temp" {
		t.Errorf("second round reads %q, want one request with all three", r)
	}
	for _, script := range sent {
		if strings.HasPrefix(strings.TrimSpace(script), "return") {
			t.Errorf("script starts with return, the CLU adds it: %s", script)
		}
	}
}

// A change on the CLU fires onChange with the old value and is recorded with origin grenton;
// the first reading is no change.
func TestFeatureChangeEventAndHistory(t *testing.T) {
	engine, s, store := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = false`)
	mustExec(t, engine, threeFeatures)
	mustExec(t, engine, `
CHANGES = {}
_:get("CLU221000290.temp"):onChange(function(v, old) CHANGES[#CHANGES + 1] = tostring(old) .. ">" .. tostring(v) end)
round()`)
	if err := s.clu.L.DoString(`temp = 22`); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `round() round() return table.concat(CHANGES, ",")`); got != "21.5>22" {
		t.Errorf("onChange: %q", got)
	}
	all := store.Query(history.Query{Path: "CLU221000290.temp"})
	if len(all) != 1 || all[0].Origin != "grenton" || all[0].Actor != "device:221000290" {
		t.Fatalf("history: %+v", all)
	}
}

// A text that looks like a number stays text.
func TestFeatureStringStaysString(t *testing.T) {
	engine, _, _ := newFeaturePollEngine(t, `temp = 1 status = "21.5" alarm = true`)
	mustExec(t, engine, threeFeatures)
	if got := mustExec(t, engine, `round() local v = _:get("CLU221000290.status"):getValue() return type(v) .. ":" .. v`); got != "string:21.5" {
		t.Errorf("status = %s", got)
	}
}

// A feature the CLU does not have (nil) is read alone and then paused: not read in the next
// rounds, read alone again after RETRY_SECONDS or on Sync now.
func TestFeatureMissingPausedThenRetried(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 alarm = false`)
	mustExec(t, engine, threeFeatures)
	mustExec(t, engine, `round()`)
	s.take()
	for i := 0; i < 3; i++ {
		mustExec(t, engine, `NOW.t = NOW.t + 5 round()`)
	}
	for _, r := range readsOf(s.take()) {
		if strings.Contains(r, "status") {
			t.Errorf("a missing feature read again at once: %q", r)
		}
	}
	var status []struct{ Name, State string }
	if err := json.Unmarshal([]byte(mustExec(t, engine, `return RemoteFeatures.status()`)), &status); err != nil {
		t.Fatal(err)
	}
	if len(status) != 3 || status[1].Name != "status" || status[1].State != "missing" || status[0].State != "ok" {
		t.Errorf("status: %+v", status)
	}

	// it appears on the CLU: read again after the retry time, alone
	if err := s.clu.L.DoString(`status = "ok"`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `NOW.t = NOW.t + RemoteFeatures.RETRY_SECONDS round()`)
	if r := readsOf(s.take()); strings.Join(r, " ") != "alarm,temp status" {
		t.Errorf("after the retry time: %q", r)
	}
	if got := mustExec(t, engine, `return _:get("CLU221000290.status"):getValue()`); got != "ok" {
		t.Errorf("status = %s", got)
	}

	// Sync now resumes a paused feature at once
	if err := s.clu.L.DoString(`status = nil`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `round()`)
	if err := s.clu.L.DoString(`status = "back"`); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `LuaAPI.autoSubscribe() round() return _:get("CLU221000290.status"):getValue()`); got != "back" {
		t.Errorf("after Sync now: %s", got)
	}
}

// A name whose read stops the CLU is never sent with other names. No answer alone only backs
// the CLU off; the name is paused only after SUSPECT_ROUNDS rounds in which the CLU answered
// the others, and is read alone again after RETRY_SECONDS. The others go on together.
func TestFeatureThatStopsTheCLUIsPaused(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = false`)
	s.poison = []string{"alarm"}
	mustExec(t, engine, threeFeatures)
	for i := 0; i < 6; i++ {
		mustExec(t, engine, `round() NOW.t = NOW.t + 11`)
	}
	reads := readsOf(s.take())
	alarm := 0
	for _, r := range reads {
		if strings.Contains(r, "alarm") {
			alarm++
			if r != "alarm" {
				t.Errorf("a feature not read alone yet was sent with others: %q", r)
			}
		}
	}
	// round 1: alarm first alone, no answer (CLU down); then three rounds with the others before it
	if alarm != 1+RemoteFeaturesSuspectRounds {
		t.Errorf("alarm read %d times, want %d: %q", alarm, 1+RemoteFeaturesSuspectRounds, reads)
	}
	if reads[len(reads)-1] != "status,temp" {
		t.Errorf("the other features are not read together at the end: %q", reads)
	}
	if got := mustExec(t, engine, `return tostring(_:get("CLU221000290.temp"):getValue()) .. tostring(_:get("CLU221000290.alarm")._pausedWhy)`); got != "21.5no_answer_alone" {
		t.Errorf("after the rounds: %s", got)
	}
	mustExec(t, engine, `NOW.t = NOW.t + RemoteFeatures.RETRY_SECONDS round()`)
	if r := readsOf(s.take()); strings.Join(r, " ") != "status,temp alarm" {
		t.Errorf("after the retry time: %q", r)
	}
}

// RemoteFeaturesSuspectRounds is RemoteFeatures.SUSPECT_ROUNDS.
const RemoteFeaturesSuspectRounds = 3

// A CLU offline for many rounds (or restarting) is only backed off: when it answers again,
// every feature is read again without a reload.
func TestFeatureCLUOfflineComesBack(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = false`)
	mustExec(t, engine, threeFeatures)
	mustExec(t, engine, `round() round()`)
	s.clu.down = true
	for i := 0; i < 12; i++ {
		mustExec(t, engine, `round() later()`)
	}
	s.take()
	s.clu.down = false
	if err := s.clu.L.DoString(`temp = 23 status = "po restarcie" alarm = true`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `round() round()`)
	if r := readsOf(s.take()); strings.Join(r, " ") != "alarm status temp alarm,status,temp" {
		t.Errorf("after the CLU is back: %q", r)
	}
	got := mustExec(t, engine, `
local out = {}
for i, n in ipairs({"temp", "status", "alarm"}) do out[i] = tostring(_:get("CLU221000290." .. n):getValue()) end
return table.concat(out, "|")`)
	if got != "23|po restarcie|true" {
		t.Errorf("values: %s", got)
	}
}

// One lost answer to a read alone, while the CLU answers the others, pauses nothing.
func TestFeatureLostAnswerPausesNothing(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = false`)
	mustExec(t, engine, threeFeatures)
	mustExec(t, engine, `round() round()`)
	// temp goes back to a read alone (as after a request without an answer) and its answer is lost once
	mustExec(t, engine, `_:get("CLU221000290.temp")._checked = false`)
	s.poison = []string{"temp"}
	mustExec(t, engine, `round() later()`)
	s.poison = nil
	if err := s.clu.L.DoString(`temp = 22`); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `round() round() return tostring(_:get("CLU221000290.temp"):getValue()) .. tostring(_:get("CLU221000290.temp")._pausedUntil)`); got != "22nil" {
		t.Errorf("after one lost answer: %s", got)
	}
}

// Two requests to one CLU are ALONE_SPACING_MS apart (the CLU drops series).
func TestFeatureReadsAloneSpaced(t *testing.T) {
	engine, _, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = false`)
	mustExec(t, engine, threeFeatures)
	if got := mustExec(t, engine, `round() return table.concat(DELAYS, ",")`); got != "300,300,50" {
		t.Errorf("delays: %s", got)
	}
}

// A renew of the subscriptions waits for the features' chain and runs when it ends.
func TestFeatureChainHoldsRenew(t *testing.T) {
	engine, _, _ := newFeaturePollEngine(t, `temp = 21.5`)
	got := mustExec(t, engine, `
LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 4, batchDelay = 50, objects = {},
	features = {{ clu = "CLU221000290", name = "temp", type = "number" }} })
PENDING = {}
__go_send_command_async = function(ip, script, id)
	local result, err = __go_send_command(ip, script)
	PENDING[#PENDING + 1] = function() __vclu_command_reply(id, result or "", err) end
	return true
end
RemoteFeatures.poll()
RemoteSubscription.refreshAll()
local waiting = RemoteSubscription._renewAfterPoll
local calls = { n = 0 }
RemoteSubscription.refreshAll = function() calls.n = calls.n + 1 end
PENDING[1]()
while #_timeouts > 0 do table.remove(_timeouts, 1)() end
return tostring(waiting) .. "|" .. calls.n .. "|" .. tostring(RemoteSubscription._renewAfterPoll)`)
	if got != "true|1|false" {
		t.Errorf("renew during the chain: %s", got)
	}
}

// A request without an answer backs off and sends its features back to reads one by one.
func TestFeatureTimeoutBacksOffAndReadsAlone(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = false`)
	mustExec(t, engine, threeFeatures)
	mustExec(t, engine, `round() round()`)
	s.take()
	s.clu.down = true
	mustExec(t, engine, `round()`)
	if r := readsOf(s.take()); len(r) != 1 || r[0] != "alarm,status,temp" {
		t.Fatalf("reads while down: %q", r)
	}
	mustExec(t, engine, `round()`)
	if r := s.take(); len(r) != 0 {
		t.Errorf("asked during the backoff: %q", r)
	}
	s.clu.down = false
	mustExec(t, engine, `for _, d in pairs(RemoteFeatures._down) do d.untilTime = 0 end round()`)
	if r := readsOf(s.take()); strings.Join(r, " ") != "alarm status temp" {
		t.Errorf("after the timeout: %q, want each alone", r)
	}
	if got := mustExec(t, engine, `return #WARN > 0 and WARN[1] or ""`); !strings.Contains(got, "did not answer") {
		t.Errorf("warning: %q", got)
	}
}

// setValue writes with setVar (quoted as CLU:set does), keeps the value at once, and a
// read answered with the value from before the write does not bring it back.
func TestFeatureSetValue(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = false`)
	mustExec(t, engine, threeFeatures)
	mustExec(t, engine, `round()`)
	got := mustExec(t, engine, `
local st = _:get("CLU221000290.status")
st:setValue('a"b')
local now = st:getValue()
local ok1 = pcall(st.setValue, st, 5)
local t = _:get("CLU221000290.temp")
local ok2 = pcall(t.setValue, t, "5")
local ok3 = pcall(t.setValue, t, 0/0)
return now .. "|" .. tostring(ok1) .. tostring(ok2) .. tostring(ok3)`)
	if got != `a"b|falsefalsefalse` {
		t.Errorf("setValue: %s", got)
	}
	if v := s.clu.global("status"); v.String() != `a"b` {
		t.Errorf("status on the CLU = %v", v)
	}

	// an answer to a read sent before a write is older than the write
	got = mustExec(t, engine, `
PENDING = {}
__go_send_command_async = function(ip, script, id)
	local result, err = __go_send_command(ip, script)
	PENDING[#PENDING + 1] = function() __vclu_command_reply(id, result or "", err) end
	return true
end
local t = _:get("CLU221000290.temp")
RemoteFeatures.poll()
t:setValue(30)
PENDING[1]()
return tostring(t:getValue())`)
	if got != "30" {
		t.Errorf("an older answer replaced the write: %s", got)
	}
}

// check reads one feature alone and says its type, or why it cannot be added.
func TestFeatureCheck(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" fn = print`)
	for call, want := range map[string]string{
		`LuaAPI.checkCluFeature("CLU221000290", "temp")`:   `{"type":"number","value":21.5}`,
		`LuaAPI.checkCluFeature("CLU221000290", "status")`: `{"type":"string","value":"ok"}`,
		`LuaAPI.checkCluFeature("CLU221000290", "nie_ma")`: `no user feature nie_ma`,
		`LuaAPI.checkCluFeature("CLU221000290", "fn")`:     `not a number, string or boolean`,
		`LuaAPI.checkCluFeature("CLU999", "temp")`:         `no CLU CLU999`,
	} {
		if got := mustExec(t, engine, "return "+call); !strings.Contains(got, want) {
			t.Errorf("%s = %s, want %s", call, got, want)
		}
	}
	s.take()
	for _, call := range []string{
		`LuaAPI.checkCluFeature("CLU221000290", 'x") os.exit() --')`,
		`LuaAPI.checkCluFeature("CLU221000290", "a.b")`,
		`LuaAPI.checkCluFeature("CLU221000290", "")`,
	} {
		if got := mustExec(t, engine, "return "+call); !strings.Contains(got, "Lua identifier") {
			t.Errorf("%s = %s", call, got)
		}
	}
	if sent := s.take(); len(sent) != 0 {
		t.Errorf("a bad name was sent: %q", sent)
	}
	s.clu.down = true
	if got := mustExec(t, engine, `return LuaAPI.checkCluFeature("CLU221000290", "temp")`); !strings.Contains(got, "did not answer") {
		t.Errorf("down: %s", got)
	}
}

// Unticking a feature removes its object; a bad entry in the config is skipped.
func TestFeatureConfigChanges(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = false`)
	mustExec(t, engine, threeFeatures)
	got := mustExec(t, engine, `
LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 4, batchDelay = 50, objects = {},
	features = {
		{ clu = "CLU221000290", name = "temp", type = "number" },
		{ clu = "CLU221000290", name = 'x") os.exit() --', type = "number" },
		{ clu = "CLU221000290", name = "y", type = "table" },
	} })
local n = 0
for path in pairs(_registry) do if type(path) == "string" and path:match("^CLU221000290%.") then n = n + 1 end end
return n .. "|" .. tostring(_:get("CLU221000290.status")) .. "|" .. tostring(_:get("CLU221000290.temp") ~= nil)`)
	if got != "1|nil|true" {
		t.Errorf("after untick: %s", got)
	}
	mustExec(t, engine, `round()`)
	for _, r := range readsOf(s.take()) {
		if r != "temp" {
			t.Errorf("read %q", r)
		}
	}
}

// With Sync off nothing is read.
func TestFeatureNotReadWithSyncOff(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5`)
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = false, objects = {},
	features = {{ clu = "CLU221000290", name = "temp", type = "number" }} }) round()`)
	if sent := s.take(); len(sent) != 0 {
		t.Errorf("sent with Sync off: %q", sent)
	}
	if got := mustExec(t, engine, `return tostring(_:get("CLU221000290.temp") ~= nil)`); got != "true" {
		t.Errorf("object with Sync off: %s", got)
	}
}

// Many features of one CLU go in requests within the CLU's limits.
func TestFeatureRequestsWithinLimits(t *testing.T) {
	var values, list strings.Builder
	for i := 0; i < 30; i++ {
		name := "cecha_o_bardzo_dlugiej_nazwie_ktora_zajmuje_duzo_miejsca_" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		values.WriteString(name + " = '" + strings.Repeat("x", 300) + "'\n")
		list.WriteString(`{ clu = "CLU221000290", name = "` + name + `", type = "string" },`)
	}
	engine, s, _ := newFeaturePollEngine(t, values.String())
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = true, objects = {}, features = {`+list.String()+`} }) round()`)
	s.take()
	mustExec(t, engine, `round()`)
	sent := s.take()
	total := 0
	for _, script := range sent {
		n := strings.Count(readsOf([]string{script})[0], ",") + 1
		total += n
		if len(script) > 1200 || n > 8 {
			t.Errorf("request of %d bytes, %d features", len(script), n)
		}
		answer, _ := s.clu.send("", script)
		if len(answer) > 2047 {
			t.Errorf("answer of %d characters", len(answer))
		}
	}
	if total != 30 || len(sent) >= 30 {
		t.Errorf("%d features in %d requests", total, len(sent))
	}
	if got := mustExec(t, engine, `return #_:get("CLU221000290.cecha_o_bardzo_dlugiej_nazwie_ktora_zajmuje_duzo_miejsca_aa"):getValue()`); got != "200" {
		t.Errorf("a long value is cut to %s", got)
	}
}

// A feature on the Sync list of objects is not subscribed.
func TestFeatureNotSubscribed(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `temp = 21.5`)
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 4, batchDelay = 50,
	objects = { "CLU221000290.temp" }, features = {{ clu = "CLU221000290", name = "temp", type = "number" }} })
	RemoteSubscription.autoSubscribe()`)
	for _, script := range s.take() {
		if strings.Contains(script, "clientRegister") {
			t.Errorf("a feature subscribed: %s", script)
		}
	}
}

// Exposed read-only: a number is a Home Assistant sensor, a string a text shown as a
// sensor, a boolean a binary sensor; none takes a command; an access profile hides it.
func TestFeatureExposedInHomeAssistant(t *testing.T) {
	engine, _, _ := newFeaturePollEngine(t, `temp = 21.5 status = "ok" alarm = true`)
	mustExec(t, engine, `
_pub = {}
HAStatePublisher.setup({
	publish = function(self, topic, payload) table.insert(_pub, { topic = topic, payload = payload }) end,
	subscribe = function() end, unsubscribe = function() end,
})
AccessControl.loadProfiles({ ha = { default = "full", objects = { ["CLU221000290.alarm"] = "hidden" } } }, { mqtt = { "ha" } })
`+threeFeatures+`
round()
exposeRegistry()`)
	got := mustExec(t, engine, `
local out = {}
for _, n in ipairs({"temp", "status", "alarm"}) do
	local h = ExposedObjects:get("CLU221000290." .. n)
	out[#out + 1] = n .. "=" .. (h and (h.type .. ":" .. tostring(h.options.readonly) .. ":" .. tostring(h.options.mqtt)) or "none")
end
return table.concat(out, " ")`)
	if got != "temp=number:true:true status=text:true:true alarm=sensor:true:false" {
		t.Errorf("handles: %s", got)
	}
	configs := mustExec(t, engine, `
local out = {}
for _, p in ipairs(_pub) do
	if p.topic:find("/config", 1, true) and p.payload ~= "" then out[#out + 1] = p.topic .. " " .. p.payload end
end
return table.concat(out, "\n")`)
	for _, want := range []string{"homeassistant/sensor/vclu_clu221000290_temp/", "homeassistant/sensor/vclu_clu221000290_status/"} {
		if !strings.Contains(configs, want) {
			t.Errorf("discovery lacks %q:\n%s", want, configs)
		}
	}
	if strings.Contains(configs, "command_topic") || strings.Contains(configs, "alarm") {
		t.Errorf("a command topic or the hidden feature in discovery:\n%s", configs)
	}
}

// The config comes before the CLUs on a load (pre-load hook): the objects are made once the
// proxy files have made the CLUs, before the user modules.
func TestFeatureObjectsAfterProxyFiles(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = false, objects = {},
	features = {{ clu = "CLU221000290", name = "temp", type = "number" }} })`)
	if got := mustExec(t, engine, `return tostring(_:get("CLU221000290.temp"))`); got != "nil" {
		t.Fatalf("object before the CLU: %s", got)
	}
	dir := t.TempDir()
	proxy := "CLU221000290 = CLU_REMOTE:new(221000290, 0xC0A80003, EventBus:getShared())\n"
	if err := os.WriteFile(filepath.Join(dir, "proxy_221000290.lua"), []byte(proxy), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := engine.LoadProxyFiles(dir); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `return _:get("CLU221000290.temp")._type`); got != "CLU_FEATURE_NUMBER" {
		t.Errorf("object after the proxy files: %s", got)
	}
}

// setValue of a text: any bytes up to MAX_VALUE reach the CLU as they are and read back the
// same; a longer one is refused before anything is sent or kept.
func TestFeatureSetValueText(t *testing.T) {
	engine, s, _ := newFeaturePollEngine(t, `status = "ok"`)
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = true, objects = {},
	features = {{ clu = "CLU221000290", name = "status", type = "string" }} }) round()`)
	for _, v := range []string{
		"line1\nline2", `back\slash`, `a]]b`, "nul\x00byte", `"); setVar("x", 1) --`,
		"zażółć gęślą jaźń", strings.Repeat("ż", 100), strings.Repeat("a", 200), strings.Repeat("\x01", 200),
	} {
		engine.SetGlobal("V", lua.LString(v))
		got := mustExec(t, engine, `
local st = _:get("CLU221000290.status")
local ok, err = pcall(st.setValue, st, V)
if not ok then return "error: " .. tostring(err) end
round()
return tostring(st:getValue() == V)`)
		if got != "true" {
			t.Errorf("setValue(%q): %s", v, got)
		}
		if back := s.clu.global("status"); back.String() != v {
			t.Errorf("setValue(%q): the CLU has %q", v, back.String())
		}
	}
	s.take()
	for _, v := range []string{strings.Repeat("a", 201), strings.Repeat("ż", 101)} {
		engine.SetGlobal("V", lua.LString(v))
		got := mustExec(t, engine, `
local st = _:get("CLU221000290.status")
local before = st:getValue()
local ok, err = pcall(st.setValue, st, V)
return tostring(ok) .. "|" .. tostring(st:getValue() == before) .. "|" .. tostring(err)`)
		if !strings.HasPrefix(got, "false|true|") || !strings.Contains(got, "at most 200 bytes") {
			t.Errorf("setValue of %d bytes: %s", len(v), got)
		}
	}
	if sent := s.take(); len(sent) != 0 {
		t.Errorf("sent for a refused text: %q", sent)
	}
}

// A value longer than MAX_VALUE is cut before a character, never inside one.
func TestFeatureLongValueCutAtCharacter(t *testing.T) {
	engine, _, _ := newFeaturePollEngine(t, `status = string.rep("a", 199) .. string.rep("ż", 10)`)
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = true, objects = {},
	features = {{ clu = "CLU221000290", name = "status", type = "string" }} }) round()`)
	if got := mustExec(t, engine, `return #_:get("CLU221000290.status"):getValue()`); got != "199" {
		t.Errorf("cut to %s bytes, want 199", got)
	}
}
