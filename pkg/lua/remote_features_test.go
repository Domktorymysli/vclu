package lua

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/history"
	lua "github.com/yuin/gopher-lua"
)

// featureHarness is a CLU in Lua that answers clientRegister as a real one: an entry
// {OBJ, idx} or "name" gets its value from VALUES (numbers bare, texts quoted with %q,
// true/false, nil for a name it does not have), the answer ends with \n\r as DOM1's does.
// setVar scripts sent without a reply write VALUES. Every script is in SENT. report(sid)
// pushes the session's current values as the CLU does on a change.
const featureHarness = `
SENT = {}
VALUES = {}
SESSIONS = {}
DESTROY_ANSWERS = { on = false }
local function encode(v)
	if type(v) == "string" then return string.format("%q", v) end
	return tostring(v)
end
function reportOf(sid)
	local out = {}
	for i, key in ipairs(SESSIONS[sid]) do out[i] = encode(VALUES[key]) end
	return "{" .. table.concat(out, ",") .. "}\n\r"
end
local function register(script)
	local sid, list = script:match("clientRegister%('.-', %d+, (%d+), (.*)%)$")
	if not sid then return nil end
	local keys, pos = {}, 2
	while pos <= #list do
		local s, e, name = list:find('^"([%w_]+)"', pos)
		if s then
			keys[#keys + 1] = name
		else
			local obj, idx
			s, e, obj, idx = list:find("^{([%w_]+), (%d+)}", pos)
			if not s then break end
			keys[#keys + 1] = obj .. ":" .. idx
		end
		pos = e + 1
		local sep = list:find("^, ", pos)
		if sep then pos = pos + 2 else break end
	end
	SESSIONS[sid] = keys
	return "clientReport:" .. sid .. ":" .. reportOf(sid)
end
__go_send_command = function(ip, script)
	SENT[#SENT + 1] = script
	local answer = register(script)
	if answer then return answer, nil end
	return nil, "timeout"
end
__go_send_command_noreply = function(ip, script)
	SENT[#SENT + 1] = script
	if script:match("^SYSTEM:clientDestroy") then
		-- DOM1 does not answer a clientDestroy at all
		return false, "timeout"
	end
	if script:match("^setVar") then
		local f = loadstring(script)
		setfenv(f, { setVar = function(n, v) VALUES[n] = v end })
		f()
		return true
	end
	register(script)
	return true
end
__vclu_ip = "192.168.0.100"
WARN = {}
local logger = Logger:getShared()
local warn = logger.warn
logger.warn = function(self, fmt, ...)
	local ok, line = pcall(string.format, tostring(fmt), ...)
	WARN[#WARN + 1] = ok and line or tostring(fmt)
	return warn(self, fmt, ...)
end
EventBus:getShared().setTimeout = function(self, fn, ms) return 1 end
EventBus:getShared().setInterval = function(self, fn, ms) return 1 end
EventBus:getShared().clearInterval = function(self, id) end
CLU221000290 = CLU_REMOTE:new(221000290, "192.168.0.3", EventBus:getShared())
registerObject("CLU221000290.DOU0001", RemoteSwitch:new(CLU221000290, "DOU0001", "lamp"))
VALUES["DOU0001:0"] = 1
function sessionOf(path)
	local name = path:match("%.(.+)$")
	for key, sub in pairs(RemoteSubscription.activeSubscriptions) do
		for i, o in ipairs(sub.objects) do
			if o.objId == name then return sub.sessionID end
		end
	end
end
function featureValuesOthers()
	return tostring(_:get("CLU221000290.temp"):getValue()) .. " " .. tostring(_:get("CLU221000290.alarm"):getValue())
end
function push(path) local sid = sessionOf(path) RemoteSubscription.handleReport("192.168.0.3", sid, reportOf(tostring(sid))) end
`

func newFeatureEngine(t *testing.T, values string) (*LuaEngine, *history.Store) {
	t.Helper()
	engine, store, _ := newHistoryEngine(t)
	mustExec(t, engine, featureHarness)
	mustExec(t, engine, values)
	return engine, store
}

const threeFeatures = `LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 4, batchDelay = 50,
	objects = { "CLU221000290.DOU0001" },
	features = {
		{ clu = "CLU221000290", name = "temp", type = "number" },
		{ clu = "CLU221000290", name = "status", type = "string" },
		{ clu = "CLU221000290", name = "alarm", type = "boolean" },
	} })
RemoteSubscription.autoSubscribe()`

func registers(t *testing.T, engine *LuaEngine) []string {
	t.Helper()
	got := mustExec(t, engine, `
local out = {}
for i, s in ipairs(SENT) do if s:match("clientRegister") then out[#out + 1] = s end end
return table.concat(out, "\n")`)
	if got == "" {
		return nil
	}
	return strings.Split(got, "\n")
}

func featureValues(t *testing.T, engine *LuaEngine) string {
	t.Helper()
	return mustExec(t, engine, `
local out = {}
for i, n in ipairs({"temp", "status", "alarm"}) do
	local o = _:get("CLU221000290." .. n)
	out[i] = n .. "=" .. type(o:getValue()) .. ":" .. tostring(o:getValue())
end
return table.concat(out, " ")`)
}

// A user feature is subscribed like an object, by its quoted name, in the same session as the
// CLU's objects; the answer gives each its typed value.
func TestFeatureSubscribedWithObjects(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 21.5 VALUES.status = "21" VALUES.alarm = true`)
	mustExec(t, engine, threeFeatures)
	regs := registers(t, engine)
	if len(regs) != 1 || !strings.Contains(regs[0], `{{DOU0001, 0}, "alarm", "status", "temp"}`) {
		t.Fatalf("clientRegister: %q", regs)
	}
	if got := featureValues(t, engine); got != "temp=number:21.5 status=string:21 alarm=boolean:true" {
		t.Errorf("values: %s", got)
	}
	if got := mustExec(t, engine, `return tostring(_:get("CLU221000290.DOU0001"):getValue())`); got != "1" {
		t.Errorf("the object in the same session: %s", got)
	}
}

// A change the CLU pushes fires onChange with the old value and is recorded with origin
// grenton; the first report is no change.
func TestFeaturePushedChange(t *testing.T) {
	engine, store := newFeatureEngine(t, `VALUES.temp = 21.5 VALUES.status = "ok" VALUES.alarm = false`)
	mustExec(t, engine, threeFeatures)
	got := mustExec(t, engine, `
CHANGES = {}
_:get("CLU221000290.temp"):onChange(function(v, old) CHANGES[#CHANGES + 1] = tostring(old) .. ">" .. tostring(v) end)
VALUES.temp = 22
push("CLU221000290.temp")
return table.concat(CHANGES, ",")`)
	if got != "21.5>22" {
		t.Errorf("onChange: %q", got)
	}
	all := store.Query(history.Query{Path: "CLU221000290.temp"})
	if len(all) != 1 || all[0].Origin != "grenton" || all[0].Actor != "device:CLU221000290" {
		t.Fatalf("history: %+v", all)
	}
}

// Texts come quoted: a comma, a brace, a quote, a backslash or a newline inside keep their
// place and their bytes; a text that looks like a number stays text.
func TestFeatureReportTexts(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = -2.5 VALUES.alarm = false VALUES.status = "start"`)
	mustExec(t, engine, threeFeatures)
	for _, v := range []string{`a,b}`, `"quoted", {x}`, `back\slash`, "line1\nline2", "21", "", "zażółć"} {
		engine.SetGlobal("V", lua.LString(v))
		mustExec(t, engine, `VALUES.status = V push("CLU221000290.status")`)
		got := mustExec(t, engine, `local s = _:get("CLU221000290.status"):getValue() return tostring(s == V) .. "|" .. featureValuesOthers()`)
		if got != "true|-2.5 false" {
			t.Errorf("text %q: %s (%s)", v, got, featureValues(t, engine))
		}
	}
}

// nil in a report is a feature the CLU does not have: shown missing with no value, the
// session goes on for the others, and a later report with a value brings it back.
func TestFeatureNilIsMissing(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 21.5 VALUES.alarm = true`)
	mustExec(t, engine, threeFeatures)
	var status []struct{ Name, State string }
	if err := json.Unmarshal([]byte(mustExec(t, engine, `return RemoteFeatures.status()`)), &status); err != nil {
		t.Fatal(err)
	}
	if len(status) != 3 || status[1].Name != "status" || status[1].State != "missing" || status[0].State != "ok" {
		t.Errorf("status: %+v", status)
	}
	got := mustExec(t, engine, `
local st = _:get("CLU221000290.status")
local before = tostring(st:getValue()) .. ":" .. tostring(st._missing)
VALUES.temp = 23
push("CLU221000290.temp")
local t = tostring(_:get("CLU221000290.temp"):getValue())
VALUES.status = "jest"
push("CLU221000290.status")
return before .. "|" .. t .. "|" .. tostring(st:getValue()) .. ":" .. tostring(st._missing)`)
	if got != "nil:true|23|jest:false" {
		t.Errorf("missing: %s", got)
	}
}

// A clientDestroy the CLU does not answer is no error: the next autoSubscribe goes on and
// the features stay subscribed.
func TestFeatureDestroyWithoutAnswer(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 21.5 VALUES.status = "ok" VALUES.alarm = false`)
	mustExec(t, engine, threeFeatures)
	got := mustExec(t, engine, `
VALUES.temp = 30
RemoteSubscription.autoSubscribe()
local destroys, n = 0, 0
for i, s in ipairs(SENT) do if s:match("clientDestroy") then destroys = destroys + 1 end end
for k in pairs(RemoteSubscription.activeSubscriptions) do n = n + 1 end
return destroys .. "|" .. n .. "|" .. tostring(_:get("CLU221000290.temp"):getValue())`)
	if got != "1|1|30" {
		t.Errorf("destroy without an answer: %s", got)
	}
}

// Many entries go in sessions of batchSize, features and objects alike.
func TestFeatureBatches(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 1`)
	var list strings.Builder
	for i := 0; i < 9; i++ {
		name := "cecha_" + string(rune('a'+i))
		mustExec(t, engine, `VALUES.`+name+` = `+string(rune('1'+i)))
		list.WriteString(`{ clu = "CLU221000290", name = "` + name + `", type = "number" },`)
	}
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 4, batchDelay = 50,
	objects = { "CLU221000290.DOU0001" }, features = {`+list.String()+`} }) RemoteSubscription.autoSubscribe()`)
	regs := registers(t, engine)
	if len(regs) != 3 {
		t.Fatalf("%d sessions for 10 entries in batches of 4: %q", len(regs), regs)
	}
	if got := mustExec(t, engine, `return tostring(_:get("CLU221000290.cecha_i"):getValue())`); got != "9" {
		t.Errorf("last feature: %s", got)
	}
}

// A report of the wrong type for the feature is not applied, with one warning.
func TestFeatureWrongTypeNotApplied(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = "dwadziescia" VALUES.status = 5 VALUES.alarm = 1`)
	mustExec(t, engine, threeFeatures)
	if got := featureValues(t, engine); got != "temp=nil:nil status=nil:nil alarm=nil:nil" {
		t.Errorf("values: %s", got)
	}
	if got := mustExec(t, engine, `push("CLU221000290.temp") local n = 0 for i, w in ipairs(WARN) do if w:find("not a", 1, true) then n = n + 1 end end return n`); got != "3" {
		t.Errorf("warnings: %s", got)
	}
}

// setValue writes with setVar (quoted as CLU:set does), keeps the value at once; it takes
// only the feature's type.
func TestFeatureSetValue(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 21.5 VALUES.status = "ok" VALUES.alarm = false`)
	mustExec(t, engine, threeFeatures)
	got := mustExec(t, engine, `
local st = _:get("CLU221000290.status")
st:setValue('a"b')
local now = st:getValue()
local ok1 = pcall(st.setValue, st, 5)
local t = _:get("CLU221000290.temp")
local ok2 = pcall(t.setValue, t, "5")
local ok3 = pcall(t.setValue, t, 0/0)
t:setValue(19)
return now .. "|" .. VALUES.status .. "|" .. tostring(ok1) .. tostring(ok2) .. tostring(ok3) .. "|" .. VALUES.temp`)
	if got != `a"b|a"b|falsefalsefalse|19` {
		t.Errorf("setValue: %s", got)
	}
}

// setValue of a text: any bytes up to MAX_VALUE reach the CLU as they are and are reported
// back the same; a longer one is refused before anything is sent or kept.
func TestFeatureSetValueText(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 1 VALUES.status = "ok" VALUES.alarm = false`)
	mustExec(t, engine, threeFeatures)
	for _, v := range []string{
		"line1\nline2", `back\slash`, `a]]b`, "nul\x00byte", `"); setVar("x", 1) --`,
		"zażółć gęślą jaźń", strings.Repeat("ż", 100), strings.Repeat("a", 200), strings.Repeat("\x01", 200),
	} {
		engine.SetGlobal("V", lua.LString(v))
		got := mustExec(t, engine, `
local st = _:get("CLU221000290.status")
local ok, err = pcall(st.setValue, st, V)
if not ok then return "error: " .. tostring(err) end
local same = VALUES.status == V
st._lastState = nil
push("CLU221000290.status")
return tostring(same) .. tostring(st:getValue() == V) .. tostring(VALUES.x)`)
		if got != "truetruenil" {
			t.Errorf("setValue(%q): %s", v, got)
		}
	}
	for _, v := range []string{strings.Repeat("a", 201), strings.Repeat("ż", 101)} {
		engine.SetGlobal("V", lua.LString(v))
		got := mustExec(t, engine, `
local st = _:get("CLU221000290.status")
local before, sent = st:getValue(), #SENT
local ok, err = pcall(st.setValue, st, V)
return tostring(ok) .. "|" .. tostring(st:getValue() == before) .. "|" .. tostring(#SENT == sent) .. "|" .. tostring(err)`)
		if !strings.HasPrefix(got, "false|true|true|") || !strings.Contains(got, "at most 200 bytes") {
			t.Errorf("setValue of %d bytes: %s", len(v), got)
		}
	}
}

// Unticking a feature removes its object; a bad entry in the config is skipped.
func TestFeatureConfigChanges(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 21.5 VALUES.status = "ok" VALUES.alarm = false`)
	mustExec(t, engine, threeFeatures)
	got := mustExec(t, engine, `
SENT = {}
LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 4, batchDelay = 50, objects = {},
	features = {
		{ clu = "CLU221000290", name = "temp", type = "number" },
		{ clu = "CLU221000290", name = 'x") os.exit() --', type = "number" },
		{ clu = "CLU221000290", name = "y", type = "table" },
	} })
RemoteSubscription.autoSubscribe()
local n = 0
for path in pairs(_registry) do if type(path) == "string" and path:match("^CLU221000290%.") then n = n + 1 end end
return n .. "|" .. tostring(_:get("CLU221000290.status")) .. "|" .. tostring(_:get("CLU221000290.temp") ~= nil)`)
	if got != "2|nil|true" {
		t.Errorf("after untick: %s", got)
	}
	regs := registers(t, engine)
	if len(regs) != 1 || !strings.HasSuffix(regs[0], `{"temp"})`) {
		t.Errorf("subscribed after untick: %q", regs)
	}
}

// With Sync off nothing is subscribed; the object is there.
func TestFeatureNotSubscribedWithSyncOff(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 21.5`)
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = false, objects = {},
	features = {{ clu = "CLU221000290", name = "temp", type = "number" }} }) RemoteSubscription.autoSubscribe()`)
	if regs := registers(t, engine); len(regs) != 0 {
		t.Errorf("subscribed with Sync off: %q", regs)
	}
	if got := mustExec(t, engine, `return tostring(_:get("CLU221000290.temp") ~= nil)`); got != "true" {
		t.Errorf("object with Sync off: %s", got)
	}
}

// Exposed read-only: a number is a Home Assistant sensor, a string a text shown as a
// sensor, a boolean a binary sensor; none takes a command; an access profile hides it.
func TestFeatureExposedInHomeAssistant(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 21.5 VALUES.status = "ok" VALUES.alarm = true`)
	mustExec(t, engine, `
_pub = {}
HAStatePublisher.setup({
	publish = function(self, topic, payload) table.insert(_pub, { topic = topic, payload = payload }) end,
	subscribe = function() end, unsubscribe = function() end,
})
AccessControl.loadProfiles({ ha = { default = "full", objects = { ["CLU221000290.alarm"] = "hidden" } } }, { mqtt = { "ha" } })
`+threeFeatures+`
exposeRegistry()`)
	got := mustExec(t, engine, `
local out = {}
for i, n in ipairs({"temp", "status", "alarm"}) do
	local h = ExposedObjects:get("CLU221000290." .. n)
	out[#out + 1] = n .. "=" .. (h and (h.type .. ":" .. tostring(h.options.readonly) .. ":" .. tostring(h.options.mqtt)) or "none")
end
return table.concat(out, " ")`)
	if got != "temp=number:true:true status=text:true:true alarm=sensor:true:false" {
		t.Errorf("handles: %s", got)
	}
	configs := mustExec(t, engine, `
local out = {}
for i, p in ipairs(_pub) do
	if p.topic:find("/config", 1, true) and p.payload ~= "" then out[#out + 1] = p.topic .. " " .. p.payload end
end
return table.concat(out, "\n")`)
	for _, want := range []string{"homeassistant/sensor/vclu_clu221000290_temp/", "homeassistant/sensor/vclu_clu221000290_status/"} {
		if !strings.Contains(configs, want) {
			t.Errorf("discovery lacks %q:\n%s", want, configs)
		}
	}
	if strings.Contains(configs, "clu221000290_alarm") || strings.Contains(configs, "clu221000290_temp/config {\"command_topic") {
		t.Errorf("the hidden feature in discovery:\n%s", configs)
	}
	for _, line := range strings.Split(configs, "\n") {
		if !strings.Contains(line, "_dou0001") && strings.Contains(line, "clu221000290_") && strings.Contains(line, "command_topic") {
			t.Errorf("a feature takes commands: %s", line)
		}
	}
}

// unquote reads the escapes Lua's %q writes and refuses what is not one quoted text.
func TestFeatureUnquote(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	got := mustExec(t, engine, `
local out = {}
for i, v in ipairs({ 'a,b}', '"x"', 'back\\slash', 'l1\nl2', '\0', 'tab\there', 'żółw' }) do
	out[#out + 1] = tostring(RemoteFeature.unquote(string.format("%q", v)) == v)
end
for i, raw in ipairs({ 'abc', '"a"b"', '"\\q"', '"\\300"' }) do
	out[#out + 1] = tostring(RemoteFeature.unquote(raw))
end
return table.concat(out, " ")`)
	if got != "true true true true true true true nil nil nil nil" {
		t.Errorf("unquote: %s", got)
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

// 28 user features of 64 characters do not fit one request: the sessions are cut so each
// clientRegister stays within MAX_SCRIPT, and every feature is subscribed.
func TestFeatureBatchesWithinScriptLimit(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 1`)
	var list strings.Builder
	for i := 0; i < 28; i++ {
		name := strings.Repeat("c", 62) + string(rune('a'+i%26)) + string(rune('a'+i/26))
		mustExec(t, engine, `VALUES.`+name+` = 1`)
		list.WriteString(`{ clu = "CLU221000290", name = "` + name + `", type = "number" },`)
	}
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 28, batchDelay = 50,
	objects = {}, features = {`+list.String()+`} }) RemoteSubscription.autoSubscribe()`)
	regs := registers(t, engine)
	entries := 0
	for _, r := range regs {
		if len(r) > 1100 {
			t.Errorf("clientRegister of %d bytes", len(r))
		}
		entries += strings.Count(r, `"c`)
	}
	if len(regs) < 2 || entries != 28 {
		t.Errorf("%d features in %d sessions", entries, len(regs))
	}
	if got := mustExec(t, engine, `local n = 0 for path, o in pairs(RemoteFeatures.objects) do if o:getValue() == 1 then n = n + 1 end end return n`); got != "28" {
		t.Errorf("features with a value: %s", got)
	}
}

// A number in exponent form (as Lua 5.1 prints it) is a number.
func TestFeatureNumberExponent(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 1 VALUES.status = "ok" VALUES.alarm = false`)
	mustExec(t, engine, threeFeatures)
	got := mustExec(t, engine, `
local t = _:get("CLU221000290.temp")
local out = {}
for i, raw in ipairs({ "1e-05", "1e+20", "-2.5E+3", 7 }) do
	local sid = sessionOf("CLU221000290.temp")
	RemoteSubscription.handleReport("192.168.0.3", sid, "{1,false,\"ok\"," .. tostring(raw) .. "}")
	out[i] = tostring(t:getValue())
end
return table.concat(out, " ")`)
	if got != "1e-05 1e+20 -2500 7" {
		t.Errorf("numbers: %s", got)
	}
}

// A cut report keeps the old brace stripping: "{5" and "5}" are 5.
func TestFeatureParseCutReport(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 1`)
	mustExec(t, engine, `LuaAPI.syncRemoteConfig({ enabled = true, ttl = 60, batchSize = 4, batchDelay = 50,
	objects = {}, features = {{ clu = "CLU221000290", name = "temp", type = "number" }} }) RemoteSubscription.autoSubscribe()`)
	got := mustExec(t, engine, `
local sid = sessionOf("CLU221000290.temp")
local out = {}
for i, r in ipairs({ "{5", "6}", "{7}\n\r" }) do
	RemoteSubscription.handleReport("192.168.0.3", sid, r)
	out[i] = tostring(_:get("CLU221000290.temp"):getValue())
end
return table.concat(out, " ")`)
	if got != "5 6 7" {
		t.Errorf("cut reports: %s", got)
	}
}

// User features stay out of HomeKit (a boolean would be a motion sensor there) by every
// way of exposing them; MQTT keeps them.
func TestFeatureNotExposedToHomeKit(t *testing.T) {
	engine, _ := newFeatureEngine(t, `VALUES.temp = 21.5 VALUES.status = "ok" VALUES.alarm = true`)
	mustExec(t, engine, threeFeatures+`
exposeRegistry()`)
	got := mustExec(t, engine, `
local out = {}
local function inHomekit(path) return ExposedObjects:toJSON({ homekit = true }):find(path, 1, true) ~= nil end
local alarm = _:get("CLU221000290.alarm")
alarm:expose({ homekit = true })
out[#out + 1] = "method " .. tostring(inHomekit("CLU221000290.alarm"))
ExposedObjects:get("CLU221000290.temp"):update({ homekit = true })
out[#out + 1] = "update " .. tostring(inHomekit("CLU221000290.temp"))
ExposedObjects:get("CLU221000290.status"):homekitOnly()
out[#out + 1] = "homekitOnly " .. tostring(inHomekit("CLU221000290.status"))
alarm:unexpose()
expose(alarm, "sensor", { path = "t:alarm", homekit = true })
out[#out + 1] = "global " .. tostring(inHomekit("t:alarm"))
expose(alarm, "sensor", { homekit = true })
out[#out + 1] = "again " .. tostring(inHomekit("t:alarm")) .. " " .. tostring(ExposedObjects:get("t:alarm").options.homekit)
out[#out + 1] = "mqtt " .. tostring(ExposedObjects:toJSON({ mqtt = true }):find("t:alarm", 1, true) ~= nil)
return table.concat(out, "\n")`)
	want := "method false\nupdate false\nhomekitOnly false\nglobal false\nagain false false\nmqtt true"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
