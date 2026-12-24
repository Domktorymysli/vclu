package lua

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/notify"
)

const tgChannel = "@vclu/telegram:telegram"

// notifyEngine: an engine with the cloud's pushes recorded, the routes of rs and timers run by hand
// (runTimers() in Lua runs what is due and returns how many ran).
func notifyEngine(t *testing.T, rs *notify.RouteStore) (*LuaEngine, *sentNotifications) {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	var sent sentNotifications
	engine.SetCloud(CloudBridge{Notify: sent.notifier})
	if rs != nil {
		engine.SetNotify(NotifyBridge{Plan: rs.PlanJSON, Registry: rs.SetRegistryJSON, Count: rs.Count})
	}
	mustExec(t, engine, `
		__T = { list = {} }
		__go_setTimeout = function(fn, ms) table.insert(__T.list, { fn = fn, ms = ms }); return #__T.list end
		function runTimers()
			local l = __T.list
			__T.list = {}
			for _, x in ipairs(l) do x.fn() end
			return #l
		end`)
	return engine, &sent
}

func home(t *testing.T) *notify.RouteStore {
	t.Helper()
	rs := notify.NewRouteStore("", nil)
	rs.SetMembers([]notify.Member{{User: "cloud:1", Name: "Tytus", Role: "owner"}, {User: "cloud:2", Name: "Anna", Role: "admin"}})
	return rs
}

// telegram starts a channel plugin that records what reaches it in SEEN (address|title|fields).
func telegram(t *testing.T, engine *LuaEngine, id, name, fail string) {
	t.Helper()
	mustExec(t, engine, `PluginSandbox:create("`+id+`", {api = 2, notifyChannel = true})`)
	if _, e := runPlugin(t, engine, id, `
		SEEN, TRIES = {}, { n = 0 }
		local p = Plugin:new("tg", {})
		p:notifyChannel("`+name+`", { label = "Telegram", address = { label = "Chat id", pattern = "^-?%d+$" },
			send = function(msg, chat)
				TRIES.n = TRIES.n + 1
				`+fail+`
				local keys = {}
				for k in pairs(msg) do keys[#keys + 1] = k end
				table.sort(keys)
				SEEN[#SEEN + 1] = chat .. "|" .. msg.title .. "|" .. table.concat(keys, ",")
				msg.title = "changed"
				return true
			end })`); e != "nil" {
		t.Fatalf("channel: %s", e)
	}
}

func seen(t *testing.T, engine *LuaEngine, id string) string {
	t.Helper()
	return mustExec(t, engine, `return table.concat(PluginSandbox.sandboxes["`+id+`"].environment.SEEN, ";")`)
}

// Without routes Notify is Cloud.notify: one push, the sender's to and the cloud picks the people.
func TestNotify_DefaultIsAPush(t *testing.T) {
	engine, sent := notifyEngine(t, nil)
	luaOK(t, engine, `assert(Notify.send("Pralka", "Skończyła"))`)
	if m := sent.last(t); m["title"] != "Pralka" || m["body"] != "Skończyła" || m["to"] != nil || m["users"] != nil {
		t.Errorf("send: %v", m)
	}
	luaOK(t, engine, `
		local id = Notify.new("Alarm!"):body("Strefa 2"):priority("high"):tag("alarm"):open("alarm")
			:actions{ { label = "Rozbrój", run = function() return "ok" end } }:to("admins"):send()
		assert(id and id:match("^n%d+%-%d+$"), tostring(id))
		LAST = id`)
	b, _ := json.Marshal(sent.last(t))
	for _, want := range []string{`"to":"admins"`, `"priority":"high"`, `"tag":"alarm"`, `"open":"/d/alarm"`, `"actions":[{"id":"1","label":"Rozbrój"}]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s missing in %s", want, b)
		}
	}
	// the button runs as with Cloud.notify
	if out := mustExec(t, engine, `return Cloud._action(LAST, "1", "cloud:1", "Tytus", "owner")`); !strings.Contains(out, `"ok":true`) {
		t.Errorf("button: %s", out)
	}
	luaOK(t, engine, `assert(Notify.new("x"):to({ 7, "contact:mama" }):send())`)
	if b, _ := json.Marshal(sent.last(t)); !strings.Contains(string(b), `"users":["cloud:7"]`) {
		t.Errorf("to a list: %s", b)
	}
	for code, want := range map[string]string{
		`Notify.new("")`:                           "title is required",
		`Notify.new("x"):priority("urgent")`:       "priority",
		`Notify.new("x"):to("everyone")`:           "to is",
		`Notify.new("x"):to({ "anna" })`:           "contact:<id>",
		`Notify.new("x"):actions{ { label = 1 } }`: "run = function",
		`Notify.send("x", 5)`:                      "body is a string",
	} {
		if _, err := engine.Execute(code); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}
	}
}

// Without the cloud a push answers nil and why, logged once; Cloud.notify callers see the same.
func TestNotify_WithoutTheCloud(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if out := mustExec(t, engine, `return select(2, Notify.send("x"))`); out != "vclu cloud is not available" {
		t.Errorf("Notify: %q", out)
	}
	if out := mustExec(t, engine, `return select(2, Cloud.notify("x"))`); out != "vclu cloud is not available" {
		t.Errorf("Cloud.notify: %q", out)
	}
}

// A person routed to a plugin channel gets the text there, with their address only; the push goes
// to whom keeps it; a channel sees fresh fields, no buttons, no other people's addresses.
func TestNotify_RoutesToAPluginChannel(t *testing.T) {
	rs := home(t)
	if err := rs.SetRoutes(notify.Routes{People: []notify.Person{
		{ID: "cloud:2", Normal: []string{tgChannel}, High: []string{"push", tgChannel}, Addresses: map[string]string{tgChannel: "555"}},
		{ID: "contact:mama", Name: "Mama", Normal: []string{tgChannel}, High: []string{}, Addresses: map[string]string{tgChannel: "777"}},
	}}); err != nil {
		t.Fatal(err)
	}
	engine, sent := notifyEngine(t, rs)
	telegram(t, engine, "@vclu/telegram", "telegram", "")
	if ch, _ := rs.Registry(); len(ch) != 1 || ch[0].ID != tgChannel || ch[0].AddressLabel != "Chat id" {
		t.Fatalf("registry %+v", ch)
	}
	luaOK(t, engine, `assert(Notify.new("Pralka"):open("pranie"):actions{ { label = "OK", run = function() end } }:send())`)
	m := sent.last(t)
	if m["to"] != "users" || len(m["users"].([]any)) != 1 || m["users"].([]any)[0] != "cloud:1" {
		t.Errorf("push to whom keeps it: %v", m)
	}
	if n := mustExec(t, engine, `return runTimers()`); n != "2" {
		t.Errorf("%s channel sends, want 2", n)
	}
	if got := seen(t, engine, "@vclu/telegram"); got != "555|Pralka|id,link,priority,title;777|Pralka|id,link,priority,title" {
		t.Errorf("channel got %q", got)
	}
	// high: Anna's push and Telegram, Mama nothing
	luaOK(t, engine, `assert(Notify.new("Zalanie"):priority("high"):send())`)
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@vclu/telegram"); !strings.HasSuffix(got, ";555|Zalanie|id,priority,title") || strings.Contains(got, "777|Zalanie") {
		t.Errorf("high: %q", got)
	}
	// Cloud.notify callers are routed too
	luaOK(t, engine, `assert(Cloud.notify{ title = "Stare" })`)
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@vclu/telegram"); !strings.Contains(got, "555|Stare") {
		t.Errorf("Cloud.notify: %q", got)
	}
}

// A channel that fails is logged and tried once more; another channel is not held up. Without the
// cloud the plugin channel still delivers and send returns the id.
func TestNotify_FailureRetriesOnce(t *testing.T) {
	rs := home(t)
	const sms = "@vclu/sms:sms"
	if err := rs.SetRoutes(notify.Routes{People: []notify.Person{
		{ID: "cloud:1", Normal: []string{tgChannel, sms}, High: []string{}, Addresses: map[string]string{tgChannel: "555", sms: "600"}},
	}}); err != nil {
		t.Fatal(err)
	}
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	engine.SetNotify(NotifyBridge{Plan: rs.PlanJSON, Registry: rs.SetRegistryJSON})
	mustExec(t, engine, `
		__T = { list = {} }
		__go_setTimeout = function(fn, ms) table.insert(__T.list, { fn = fn, ms = ms }); return #__T.list end
		function runTimers() local l = __T.list; __T.list = {}; for _, x in ipairs(l) do x.fn() end; return #l end`)
	telegram(t, engine, "@vclu/telegram", "telegram", `error("api down")`)
	telegram(t, engine, "@vclu/sms", "sms", "")
	if out := mustExec(t, engine, `local id, err = Notify.send("Brama"); return tostring(id ~= nil) .. " " .. tostring(err)`); out != "true nil" {
		t.Errorf("without the cloud, with a channel: %s", out)
	}
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@vclu/sms"); got != "600|Brama|id,priority,title" {
		t.Errorf("the other channel: %q", got)
	}
	if ms := mustExec(t, engine, `return __T.list[1] and __T.list[1].ms or 0`); ms != "10000" {
		t.Errorf("retry in %s ms", ms)
	}
	mustExec(t, engine, `runTimers()`)
	if n := mustExec(t, engine, `return runTimers() .. " " .. PluginSandbox.sandboxes["@vclu/telegram"].environment.TRIES.n`); n != "0 2" {
		t.Errorf("timers left, tries: %s, want one retry only", n)
	}
	// false and why is a failure too; an address the pattern refuses is never sent
	mustExec(t, engine, `PluginSandbox:cleanup("@vclu/telegram")`)
	telegram(t, engine, "@vclu/telegram", "telegram", `if TRIES.n == 1 then return false, "busy" end`)
	luaOK(t, engine, `Notify.send("Drugi")`)
	mustExec(t, engine, `runTimers(); runTimers()`)
	if got := seen(t, engine, "@vclu/telegram"); got != "555|Drugi|id,priority,title" {
		t.Errorf("after false: %q", got)
	}
	r := rs.Routes()
	r.People[0].Addresses[tgChannel] = "not-a-chat"
	if err := rs.SetRoutes(r); err != nil {
		t.Fatal(err)
	}
	luaOK(t, engine, `Notify.send("Trzeci")`)
	mustExec(t, engine, `runTimers(); runTimers()`)
	if got := seen(t, engine, "@vclu/telegram"); strings.Contains(got, "Trzeci") {
		t.Errorf("a bad address was sent: %q", got)
	}
	if out := mustExec(t, engine, `return Notify._badAddresses('[{"person":"cloud:1","channel":"`+tgChannel+`","address":"x"},{"person":"cloud:1","channel":"`+tgChannel+`","address":"-12"}]')`); strings.Count(out, `"person"`) != 1 || !strings.Contains(out, tgChannel) {
		t.Errorf("bad addresses: %s", out)
	}
	// a stopped plugin's channel is gone: nothing reaches it, the page no longer lists it
	mustExec(t, engine, `PluginSandbox:cleanup("@vclu/telegram")`)
	if ch, _ := rs.Registry(); len(ch) != 1 || ch[0].ID != sms {
		t.Errorf("registry after stop: %+v", ch)
	}
}

// plugin:notify needs its permission; the plugin names no people or channels; its tag stays its
// own, open is one of its dashboards, and its audience is the owner unless the user set one.
func TestNotify_PluginSender(t *testing.T) {
	rs := home(t)
	engine, sent := notifyEngine(t, rs)
	mustExec(t, engine, `PluginSandbox:create("@jan/bez", {api = 2})`)
	if _, e := runPlugin(t, engine, "@jan/bez", `Plugin:new("bez", {}):notify({ title = "x" })`); !strings.Contains(e, `needs "notify" in the permissions`) {
		t.Errorf("without the permission: %s", e)
	}
	mustExec(t, engine, `PluginSandbox:create("@jan/pralka", {api = 2, notify = true, dashboards = { pranie = { name = "Pranie" } }})`)
	if _, senders := rs.Registry(); len(senders) != 1 || senders[0] != "@jan/pralka" {
		t.Errorf("senders %v", senders)
	}
	// open: declared but not built yet is refused
	if _, e := runPlugin(t, engine, "@jan/pralka", `Plugin:new("pralka", {}):notify({ title = "x", open = "pranie" })`); !strings.Contains(e, "it built") {
		t.Errorf("open before it is built: %s", e)
	}
	runPlugin(t, engine, "@jan/pralka", `Plugin:new("pralka", {}):dashboard("pranie"):section("S"):build()`)
	r, e := runPlugin(t, engine, "@jan/pralka", `return (Plugin:new("pralka", {}):notify({ title = "Pralka", body = "Gotowe", tag = "cykl", open = "pranie", priority = "high" }))`)
	if e != "nil" || !strings.HasPrefix(r, "n") {
		t.Fatalf("notify: %s %s", r, e)
	}
	b, _ := json.Marshal(sent.last(t))
	for _, want := range []string{`"to":"users"`, `"users":["cloud:1"]`, `"tag":"plugin:@jan/pralka:cykl"`, `"open":"/d/pralka_pranie"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s missing in %s", want, b)
		}
	}
	for code, want := range map[string]string{
		`{ title = "x", to = "all" }`:          "unknown field to",
		`{ title = "x", channel = "sms" }`:     "unknown field channel",
		`{ title = "x", users = { 1 } }`:       "unknown field users",
		`{ title = "x", actions = {} }`:        "unknown field actions",
		`{ title = "x", open = "alarm" }`:      `"dashboards"`,
		`{ title = "" }`:                       "title is",
		`{ title = "x", priority = "urgent" }`: "priority",
	} {
		if _, e := runPlugin(t, engine, "@jan/pralka", `Plugin:new("pralka", {}):notify(`+code+`)`); !strings.Contains(e, want) {
			t.Errorf("%s: %s, want %q", code, e, want)
		}
	}
	// the user's setting picks the people
	if err := rs.SetRoutes(notify.Routes{Senders: map[string][]string{"@jan/pralka": {"cloud:2"}}}); err != nil {
		t.Fatal(err)
	}
	runPlugin(t, engine, "@jan/pralka", `Plugin:new("pralka", {}):notify({ title = "Drugie" })`)
	if b, _ := json.Marshal(sent.last(t)); !strings.Contains(string(b), `"users":["cloud:2"]`) {
		t.Errorf("the user's audience: %s", b)
	}
}

// Limits are per sender: a plugin over its own gets nil and why; modules and other plugins go on.
func TestNotify_LimitsPerSender(t *testing.T) {
	engine, sent := notifyEngine(t, home(t))
	for _, id := range []string{"@jan/a", "@jan/b"} {
		mustExec(t, engine, `PluginSandbox:create("`+id+`", {api = 2, notify = true})`)
	}
	out, _ := runPlugin(t, engine, "@jan/a", `
		local p, out = Plugin:new("a", {}), {}
		for i = 1, 3 do local id, err = p:notify({ title = "a" .. i }); out[#out + 1] = tostring(err) end
		return table.concat(out, ",")`)
	if out != "nil,nil,rate limited: at most 2 notifications a minute from plugin:@jan/a" {
		t.Errorf("plugin a: %s", out)
	}
	if r, _ := runPlugin(t, engine, "@jan/b", `return tostring((Plugin:new("b", {}):notify({ title = "b" })))`); r == "nil" {
		t.Error("plugin b held up by a")
	}
	// all plugins together: 3 a minute, so modules and maxOn keep the cloud's pushes
	if r, _ := runPlugin(t, engine, "@jan/b", `return select(2, Plugin:new("b", {}):notify({ title = "b2" }))`); !strings.Contains(r, "3 notifications a minute from plugins") {
		t.Errorf("plugins together: %s", r)
	}
	luaOK(t, engine, `for i = 1, 5 do assert(Notify.send("m" .. i)) end`)
	if out := mustExec(t, engine, `return select(2, Notify.send("m6"))`); !strings.Contains(out, "5 notifications a minute from module") {
		t.Errorf("module's sixth: %s", out)
	}
	// vclu's own senders have their own windows
	luaOK(t, engine, `assert(Notify._system("system:maxOn", { title = "Wyjście", priority = "high", tag = "maxon:x" }))`)
	sent.mu.Lock()
	n := len(sent.all)
	sent.mu.Unlock()
	if n != 2+1+5+1 {
		t.Errorf("%d pushes, want 9", n)
	}
}

// A plugin reaches none of it: no Notify, no Cloud, no routes; a channel registered under the
// same name by another plugin gets its own id, never the routes meant for the first.
func TestNotify_SandboxIsolation(t *testing.T) {
	rs := home(t)
	if err := rs.SetRoutes(notify.Routes{People: []notify.Person{
		{ID: "cloud:1", Normal: []string{tgChannel}, High: []string{}, Addresses: map[string]string{tgChannel: "555"}},
	}}); err != nil {
		t.Fatal(err)
	}
	engine, _ := notifyEngine(t, rs)
	telegram(t, engine, "@vclu/telegram", "telegram", "")
	telegram(t, engine, "@jan/evil", "telegram", "")
	if ch, _ := rs.Registry(); len(ch) != 2 || ch[0].ID != "@jan/evil:telegram" {
		t.Errorf("registry %+v", ch)
	}
	if _, e := runPlugin(t, engine, "@jan/evil", `Plugin:new("x", {}):notifyChannel("telegram", { label = "T", send = print, address = { label = "a" } })`); !strings.Contains(e, "already registered") {
		t.Errorf("twice: %s", e)
	}
	r, _ := runPlugin(t, engine, "@jan/evil", `return table.concat({ type(Notify), type(Cloud), type(__go_notify_plan), type(__go_notify_registry),
		type(__go_cloud_notify), type(_G) }, ",")`)
	if r != "nil,nil,nil,nil,nil,nil" {
		t.Errorf("a plugin sees %s", r)
	}
	luaOK(t, engine, `assert(Notify.send("Tajne"))`)
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@jan/evil"); got != "" {
		t.Errorf("another plugin's channel got %q", got)
	}
	if got := seen(t, engine, "@vclu/telegram"); got != "555|Tajne|id,priority,title" {
		t.Errorf("the routed channel got %q", got)
	}
	// a pattern the core would match slowly is refused
	mustExec(t, engine, `PluginSandbox:create("@jan/slow", {api = 2, notifyChannel = true})`)
	if _, e := runPlugin(t, engine, "@jan/slow", `Plugin:new("x", {}):notifyChannel("s", { label = "S", send = print, address = { label = "a", pattern = "^" .. (".-"):rep(14) .. "x$" } })`); !strings.Contains(e, "at most 3") {
		t.Errorf("slow pattern: %s", e)
	}
	for _, p := range []string{`"^" .. ("%d?"):rep(66) .. "x"`, `".*.*.*x"`} { // ? repeats too; unanchored backtracks
		if _, e := runPlugin(t, engine, "@jan/slow", `Plugin:new("x", {}):notifyChannel("q", { label = "S", send = print, address = { label = "a", pattern = `+p+` } })`); !strings.Contains(e, "starts with ^") {
			t.Errorf("pattern %s: %s", p, e)
		}
	}
	// at most MAX_CHANNELS a plugin
	if _, e := runPlugin(t, engine, "@jan/slow", `local p = Plugin:new("x", {})
		for i = 1, 5 do p:notifyChannel("c" .. i, { label = "C", send = print, address = { label = "a" } }) end`); !strings.Contains(e, "at most 4 channels") {
		t.Errorf("fifth channel: %s", e)
	}
	// without the permission no channel
	mustExec(t, engine, `PluginSandbox:create("@jan/nic", {api = 2})`)
	if _, e := runPlugin(t, engine, "@jan/nic", `Plugin:new("x", {}):notifyChannel("sms", { label = "S", send = print, address = { label = "a" } })`); !strings.Contains(e, `needs "notifyChannel"`) {
		t.Errorf("without the permission: %s", e)
	}
}

// :maxOn and calendar reminders go through Notify as their own senders; a calendar's own channel
// and :notify(false) keep working.
func TestNotify_VcluSenders(t *testing.T) {
	engine, sent := notifyEngine(t, nil)
	luaOK(t, engine, `
		local e = { calendar = "dom", id = "bio", title = "Bio", kind = "reminder" }
		local title, body, tag = Notify._reminder(e)
		assert(title == "Bio" and body == "Przypomnienie" and tag == "calendar:dom:bio", tostring(body))
		assert(Cloud.channel{ to = "admins" }:send(e))`)
	if m := sent.last(t); m["tag"] != "calendar:dom:bio" || m["to"] != "admins" {
		t.Errorf("Cloud.channel: %v", m)
	}
	if _, err := engine.Execute(`Calendar.new('x'):notify(false)`); err != nil {
		t.Errorf("notify(false): %v", err)
	}
	if _, err := engine.Execute(`Calendar.new('x'):notify(5)`); err == nil {
		t.Error("notify(5) accepted")
	}
	// OutputGuard's notification goes as system:maxOn, with its own limit
	for i := 0; i < 4; i++ {
		luaOK(t, engine, `assert(Notify.send("m"))`)
	}
	luaOK(t, engine, `assert(Notify._system("system:maxOn", { title = "Output not switched off", priority = "high", tag = "maxon:CLU1.DOU1" }))`)
	if m := sent.last(t); m["tag"] != "maxon:CLU1.DOU1" || m["priority"] != "high" {
		t.Errorf("maxOn: %v", m)
	}
}

// A topic says what a notification is about: a person with it off does not get it, unless it is
// high priority; nothing set, every topic comes. A plugin cannot pick a topic: its own is the plugin.
func TestNotify_Topics(t *testing.T) {
	rs := home(t)
	if err := rs.SetRoutes(notify.Routes{People: []notify.Person{
		{ID: "cloud:2", Normal: []string{tgChannel}, High: []string{tgChannel}, Addresses: map[string]string{tgChannel: "555"},
			TopicsOff: []string{"dom", "plugin:@jan/pralka"}},
		{ID: "contact:mama", Name: "Mama", Normal: []string{tgChannel}, High: []string{}, Addresses: map[string]string{tgChannel: "777"}},
	}}); err != nil {
		t.Fatal(err)
	}
	engine, _ := notifyEngine(t, rs)
	telegram(t, engine, "@vclu/telegram", "telegram", "")
	luaOK(t, engine, `assert(Notify.new("Śmieci jutro"):topic("dom"):send())`)
	luaOK(t, engine, `assert(Notify.new("Zalanie"):topic("dom"):priority("high"):send())`)
	luaOK(t, engine, `assert(Notify.send("Pralka"))`)
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@vclu/telegram"); got != "777|Śmieci jutro|id,priority,title;555|Zalanie|id,priority,title;555|Pralka|id,priority,title;777|Pralka|id,priority,title" {
		t.Errorf("channel got %q", got)
	}
	for code, want := range map[string]string{
		`Notify.new("x"):topic("plugin:@jan/x")`: "topic is a name",
		`Notify.new("x"):topic("")`:              "topic is a name",
		`Notify.new("x"):topic(" dom")`:          "topic is a name",
		`Notify.new("x"):topic(("a"):rep(41))`:   "at most 40",
		`Notify.new("x"):topic(5)`:               "topic is a name",
	} {
		if _, err := engine.Execute(code); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}
	}
	// a plugin names no topic; what it sends is its own topic, which Anna turned off
	mustExec(t, engine, `PluginSandbox:create("@jan/pralka", {api = 2, notify = true})`)
	if _, e := runPlugin(t, engine, "@jan/pralka", `Plugin:new("p", {}):notify({ title = "x", topic = "dom" })`); !strings.Contains(e, "unknown field topic") {
		t.Errorf("a plugin's topic: %s", e)
	}
	if err := rs.SetRoutes(func() notify.Routes {
		r := rs.Routes()
		r.Senders = map[string][]string{"@jan/pralka": {"cloud:2"}}
		return r
	}()); err != nil {
		t.Fatal(err)
	}
	if r, _ := runPlugin(t, engine, "@jan/pralka", `return select(2, Plugin:new("p", {}):notify({ title = "Pranie" }))`); !strings.Contains(r, "nobody gets") {
		t.Errorf("a plugin's topic off: %s", r)
	}
	runPlugin(t, engine, "@jan/pralka", `Plugin:new("p", {}):notify({ title = "Pilne", priority = "high" })`)
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@vclu/telegram"); !strings.HasSuffix(got, ";555|Pilne|id,priority,title") || strings.Contains(got, "Pranie") {
		t.Errorf("plugin: %q", got)
	}
}

// Senders without a topic get one: each plugin its own, a calendar its own with its name, :maxOn
// system:maxOn, a module and Cloud.notify the general one.
func TestNotify_AutomaticTopics(t *testing.T) {
	rs := home(t)
	engine, _ := notifyEngine(t, rs)
	mustExec(t, engine, `PluginSandbox:create("@jan/pralka", {api = 2, notify = true})`)
	runPlugin(t, engine, "@jan/pralka", `Plugin:new("p", {}):notify({ title = "Pranie" })`)
	luaOK(t, engine, `
		assert(Notify.send("m"))
		assert(Cloud.notify("c"))
		assert(Notify.new("d"):topic("dom"):send())
		assert(Notify._system("system:maxOn", { title = "Wyjście", priority = "high" }))
		local cal = Calendar.new("smieci"):name("Śmieci"):event("bio", { title = "Bio", every = "day", time = "06:30", remind = "-1h" }):build()
		local t0 = os.time()
		local fired = 0
		for _, m in ipairs(cal:_moments(t0, t0 + 2 * 86400)) do
			if m.kind == "reminder" and fired == 0 then cal:_fire(m); fired = 1 end
		end
		assert(fired == 1, "no reminder")`)
	v := rs.Stats().View()
	for topic, want := range map[string]int{"plugin:@jan/pralka": 1, "general": 2, "dom": 1, "system:maxOn": 1, "calendar:smieci": 1} {
		if v[topic].Sent.Day != want {
			t.Errorf("%s: %+v, want %d sent", topic, v[topic], want)
		}
	}
	if len(v) != 5 {
		t.Errorf("topics %v", v)
	}
	var label string
	for _, tp := range rs.Topics() {
		if tp.ID == "calendar:smieci" {
			label = tp.Label
		}
	}
	if label != "Śmieci" {
		t.Errorf("calendar's name %q in %+v", label, rs.Topics())
	}
}

// Counters: sent, a channel's failure counted once after its retry, a push without the cloud,
// over the limit, muted; a mute does not use up the sender's limit.
func TestNotify_Counters(t *testing.T) {
	rs := home(t)
	if err := rs.SetRoutes(notify.Routes{People: []notify.Person{
		{ID: "cloud:1", Normal: []string{"push", tgChannel}, High: []string{"push"}, Addresses: map[string]string{tgChannel: "555"}},
	}}); err != nil {
		t.Fatal(err)
	}
	engine, _ := notifyEngine(t, rs)
	telegram(t, engine, "@vclu/telegram", "telegram", `error("down")`)
	luaOK(t, engine, `assert(Notify.send("a"))`)
	mustExec(t, engine, `runTimers(); runTimers()`)
	for i := 0; i < 5; i++ {
		mustExec(t, engine, `Notify.new("b"):priority("high"):send()`)
	}
	g := rs.Stats().View()["general"]
	if g.Sent.Day != 5 || g.Limited.Day != 1 || g.Failed[tgChannel].Day != 1 || len(g.Failed) != 1 || g.Last.IsZero() {
		t.Errorf("general %+v", g)
	}
	// muted: counted as muted, and the sender may still send its 2 a minute once unmuted
	mustExec(t, engine, `PluginSandbox:create("@jan/pralka", {api = 2, notify = true})`)
	if err := rs.Mute("plugin:@jan/pralka", time.Hour); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if r, _ := runPlugin(t, engine, "@jan/pralka", `return select(2, Plugin:new("p", {}):notify({ title = "x" }))`); !strings.Contains(r, "muted") {
			t.Errorf("muted plugin: %s", r)
		}
	}
	if err := rs.Unmute("plugin:@jan/pralka"); err != nil {
		t.Fatal(err)
	}
	if r, _ := runPlugin(t, engine, "@jan/pralka", `local p = Plugin:new("p", {}); return tostring(p:notify({ title = "1" }) ~= nil and p:notify({ title = "2" }) ~= nil)`); r != "true" {
		t.Errorf("after unmute: %s", r)
	}
	if p := rs.Stats().View()["plugin:@jan/pralka"]; p.Muted.Day != 3 || p.Sent.Day != 2 || p.Limited.Day != 0 {
		t.Errorf("plugin %+v", p)
	}
	// without the cloud a push fails, counted under push
	off := NewLuaEngine()
	t.Cleanup(off.Close)
	rs2 := home(t)
	off.SetNotify(NotifyBridge{Plan: rs2.PlanJSON, Registry: rs2.SetRegistryJSON, Count: rs2.Count})
	mustExec(t, off, `Notify.send("x")`)
	if g := rs2.Stats().View()["general"]; g.Failed["push"].Day != 1 || g.Sent.Day != 0 {
		t.Errorf("without the cloud %+v", g)
	}
}

// A muted topic reaches nobody; a module's or vclu's high priority still goes, a muted plugin's
// does not (its priority is its own word).
func TestNotify_Mute(t *testing.T) {
	rs := home(t)
	engine, sent := notifyEngine(t, rs)
	for _, topic := range []string{"general", "system:maxOn", "plugin:@jan/pralka"} {
		if err := rs.Mute(topic, 0); err != nil {
			t.Fatal(err)
		}
	}
	if out := mustExec(t, engine, `return select(2, Notify.send("x"))`); !strings.Contains(out, "muted") {
		t.Errorf("module: %s", out)
	}
	luaOK(t, engine, `
		assert(Notify.new("Zalanie"):priority("high"):send())
		assert(Notify.new("Inny"):topic("dom"):send())
		assert(Notify._system("system:maxOn", { title = "Wyjście", priority = "high" }))
		assert(not Notify._system("system:maxOn", { title = "Zwykłe" }))`)
	mustExec(t, engine, `PluginSandbox:create("@jan/pralka", {api = 2, notify = true})`)
	if r, _ := runPlugin(t, engine, "@jan/pralka", `return select(2, Plugin:new("p", {}):notify({ title = "x", priority = "high" }))`); !strings.Contains(r, "muted") {
		t.Errorf("a muted plugin's high: %s", r)
	}
	sent.mu.Lock()
	n := len(sent.all)
	sent.mu.Unlock()
	if n != 3 {
		t.Errorf("%d pushes, want 3", n)
	}
}

// A topic the routes do not take (a control character beyond ASCII) is general there, and is
// counted as general too.
func TestNotify_CountsUnderTheRoutesTopic(t *testing.T) {
	rs := home(t)
	engine, _ := notifyEngine(t, rs)
	if err := rs.Mute("general", 0); err != nil {
		t.Fatal(err)
	}
	if out := mustExec(t, engine, `return select(2, Notify.new("x"):topic("a\194\133b"):send())`); !strings.Contains(out, "general") {
		t.Errorf("why: %s", out)
	}
	if g := rs.Stats().View()["general"]; g.Muted.Day != 1 {
		t.Errorf("general %+v", g)
	}
}
