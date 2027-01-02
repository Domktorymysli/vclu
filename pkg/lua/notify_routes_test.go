package lua

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/notify"
)

const tgChannel = "@vclu/telegram:rodzina"

// notifyEngine: an engine with the cloud's pushes recorded, the routes of rs and timers run by hand
// (runTimers() in Lua runs what is due and returns how many ran; __T.list has their ms).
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

func (s *sentNotifications) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.all)
}

// moduleChannel registers a module's channel that records what reaches it in MSGS[name]
// (title|from|fields), failing with fail (Lua) before it records.
func moduleChannel(t *testing.T, engine *LuaEngine, name, fail string) {
	t.Helper()
	luaOK(t, engine, `
		MSGS = MSGS or {}
		MSGS["`+name+`"] = {}
		Notify.channel("`+name+`", { label = "`+name+` label", send = function(msg)
			`+fail+`
			local keys = {}
			for k in pairs(msg) do keys[#keys + 1] = k end
			table.sort(keys)
			table.insert(MSGS["`+name+`"], msg.title .. "|" .. tostring(msg.from) .. "|" .. table.concat(keys, ","))
			msg.title = "changed"
			return true
		end })`)
}

func msgs(t *testing.T, engine *LuaEngine, name string) string {
	t.Helper()
	return mustExec(t, engine, `return table.concat(MSGS["`+name+`"] or {}, ";")`)
}

// telegram starts a plugin with a channel name that records what reaches it in SEEN
// (title|from|fields), failing with fail (Lua) before it records.
func telegram(t *testing.T, engine *LuaEngine, id, name, fail string) {
	t.Helper()
	mustExec(t, engine, `PluginSandbox:create("`+id+`", {api = 2, notifyChannel = true})`)
	if _, e := runPlugin(t, engine, id, `
		SEEN, TRIES = SEEN or {}, TRIES or { n = 0 }
		local p = Plugin:new("tg", {})
		p:notifyChannel("`+name+`", { label = "Telegram: `+name+`",
			send = function(msg)
				TRIES.n = TRIES.n + 1
				`+fail+`
				local keys = {}
				for k in pairs(msg) do keys[#keys + 1] = k end
				table.sort(keys)
				SEEN[#SEEN + 1] = msg.title .. "|" .. tostring(msg.from) .. "|" .. table.concat(keys, ",")
				msg.title = "changed"
				return true
			end })`); e != "nil" {
		t.Fatalf("channel: %s", e)
	}
}

func seen(t *testing.T, engine *LuaEngine, id string) string {
	t.Helper()
	return mustExec(t, engine, `return table.concat(PluginSandbox.sandboxes["`+id+`"].environment.SEEN or {}, ";")`)
}

func setRoutes(t *testing.T, rs *notify.RouteStore, senders map[string][]notify.Route) {
	t.Helper()
	if err := rs.SetRoutes(notify.Routes{Senders: senders}); err != nil {
		t.Fatal(err)
	}
}

// Without routes Notify is Cloud.notify: one push to every member; buttons go with the push.
func TestNotify_DefaultIsAPush(t *testing.T) {
	engine, sent := notifyEngine(t, nil)
	luaOK(t, engine, `assert(Notify.send("Pralka", "Skończyła"))`)
	if m := sent.last(t); m["title"] != "Pralka" || m["body"] != "Skończyła" || m["to"] != nil || m["users"] != nil {
		t.Errorf("send: %v", m)
	}
	luaOK(t, engine, `
		local id = Notify.new("Alarm!"):body("Strefa 2"):priority("high"):tag("alarm"):open("alarm")
			:actions{ { label = "Rozbrój", run = function() return "ok" end } }:from("alarm"):send()
		assert(id and id:match("^n%d+%-%d+$"), tostring(id))
		LAST = id`)
	b, _ := json.Marshal(sent.last(t))
	for _, want := range []string{`"priority":"high"`, `"tag":"alarm"`, `"open":"/d/alarm"`, `"actions":[{"id":"1","label":"Rozbrój"}]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s missing in %s", want, b)
		}
	}
	if strings.Contains(string(b), `"to"`) {
		t.Errorf("a push to every member names nobody: %s", b)
	}
	if out := mustExec(t, engine, `return Cloud._action(LAST, "1", "cloud:1", "Tytus", "owner")`); !strings.Contains(out, `"ok":true`) {
		t.Errorf("button: %s", out)
	}
	for code, want := range map[string]string{
		`Notify.new("")`:                           "title is required",
		`Notify.new("x"):priority("urgent")`:       "priority",
		`Notify.new("x"):from("plugin:@jan/x")`:    "from is a name",
		`Notify.new("x"):from(" a")`:               "from is a name",
		`Notify.new("x"):from(("a"):rep(41))`:      "at most 40",
		`Notify.new("x"):to("admins")`:             "non-function",
		`Notify.new("x"):topic("dom")`:             "non-function",
		`Notify.new("x"):actions{ { label = 1 } }`: "run = function",
		`Notify.send("x", 5)`:                      "body is a string",
	} {
		if _, err := engine.Execute(code); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}
	}
}

// Without the cloud a push answers nil and why; Cloud.notify callers see the same.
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

// A module's channel and a route in code: the sender's notifications reach the channel with fresh
// fields and no buttons; a channel marked high gets high priority only; Go hears of both.
func TestNotify_ModuleChannelAndCodeRoute(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	moduleChannel(t, engine, "email_jan", "")
	moduleChannel(t, engine, "sms", "")
	luaOK(t, engine, `Notify.route("alarm", { "email_jan", { "sms", high = true } })`)
	luaOK(t, engine, `assert(Notify.new("Ruch"):from("alarm"):open("alarm"):actions{ { label = "OK", run = function() end } }:send())`)
	if sent.count() != 0 {
		t.Errorf("no push in the route, %d sent", sent.count())
	}
	if n := mustExec(t, engine, `return runTimers()`); n != "1" {
		t.Errorf("%s channel sends, want 1", n)
	}
	if got := msgs(t, engine, "email_jan"); got != "Ruch|alarm|from,id,link,priority,title" {
		t.Errorf("email got %q", got)
	}
	luaOK(t, engine, `assert(Notify.new("Zalanie"):from("alarm"):priority("high"):send())`)
	mustExec(t, engine, `runTimers()`)
	if got := msgs(t, engine, "sms"); got != "Zalanie|alarm|from,id,priority,title" {
		t.Errorf("sms (high only) got %q", got)
	}
	if got := msgs(t, engine, "email_jan"); !strings.HasSuffix(got, ";Zalanie|alarm|from,id,priority,title") {
		t.Errorf("email got %q", got)
	}
	// a route with only high channels has nothing for normal priority
	luaOK(t, engine, `Notify.route("pompa", { { "sms", high = true } })`)
	if out := mustExec(t, engine, `return select(2, Notify.new("x"):from("pompa"):send())`); !strings.Contains(out, "no channel for pompa") {
		t.Errorf("normal to high-only: %s", out)
	}
	o := rs.Overview()
	var email notify.ChannelInfo
	for _, ch := range o.Channels {
		if ch.ID == "email_jan" {
			email = ch
		}
	}
	if email.Owner != notify.OwnerModule || email.Label != "email_jan label" || !email.Running {
		t.Errorf("channel %+v in %+v", email, o.Channels)
	}
	if r, src := rs.Effective("alarm"); src != notify.RouteCode || len(r) != 2 || r[1].Channel != "sms" || !r[1].High {
		t.Errorf("code's route %v %s", r, src)
	}
	for code, want := range map[string]string{
		`Notify.channel("push", { send = print })`:             "not \"push\"",
		`Notify.channel("Bad", { send = print })`:              "lower-case",
		`Notify.channel("x", { label = "X" })`:                 "send = function",
		`Notify.channel("x", { send = print, address = "1" })`: "unknown field address",
		`Notify.channel("sms", { send = print })`:              "already registered",
		`Notify.route("a:b", { "push" })`:                      "is not a sender",
		`Notify.route("alarm", { "Push" })`:                    "is not a channel id",
		`Notify.route("alarm", { "push", "push" })`:            "twice",
		`Notify.route("alarm", { { "push", high = "yes" } })`:  "high is true or false",
		`Notify.route("alarm", "push")`:                        "list of channel ids",
		`Notify.route("plugin:x", { "push:admins:x" })`:        "is not a channel id",
	} {
		if _, err := engine.Execute(code); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}
	}
}

// A route set on the page wins over the code's, an empty one sends nowhere, and leaving the sender
// out of the page's routes brings the code's back.
func TestNotify_PageRouteWins(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	moduleChannel(t, engine, "email_jan", "")
	telegram(t, engine, "@vclu/telegram", "rodzina", "")
	luaOK(t, engine, `Notify.route("pralka", { "email_jan" })`)
	setRoutes(t, rs, map[string][]notify.Route{"pralka": {{Channel: tgChannel}, {Channel: "push", High: true}}})
	luaOK(t, engine, `assert(Notify.new("Pranie"):from("pralka"):send())`)
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@vclu/telegram"); got != "Pranie|pralka|from,id,priority,title" || msgs(t, engine, "email_jan") != "" || sent.count() != 0 {
		t.Errorf("page's route: telegram %q, email %q, %d pushes", got, msgs(t, engine, "email_jan"), sent.count())
	}
	luaOK(t, engine, `assert(Notify.new("Pilne"):from("pralka"):priority("high"):send())`)
	if sent.count() != 1 {
		t.Errorf("high goes with push too: %d", sent.count())
	}
	setRoutes(t, rs, map[string][]notify.Route{"pralka": {}})
	if out := mustExec(t, engine, `return select(2, Notify.new("x"):from("pralka"):send())`); !strings.Contains(out, "no channel") {
		t.Errorf("empty page route: %s", out)
	}
	setRoutes(t, rs, nil)
	luaOK(t, engine, `assert(Notify.new("Znów"):from("pralka"):send())`)
	mustExec(t, engine, `runTimers()`)
	if got := msgs(t, engine, "email_jan"); got != "Znów|pralka|from,id,priority,title" {
		t.Errorf("as in code: %q", got)
	}
}

// Defaults: a sender with no route sends a push to every member, a plugin to the admins; push and
// push:admins in one route make one push; Cloud.notify's to narrows the push.
func TestNotify_Defaults(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	luaOK(t, engine, `assert(Notify.new("m"):from("pranie"):send())`)
	if m := sent.last(t); m["to"] != nil {
		t.Errorf("a module's default: %v", m)
	}
	mustExec(t, engine, `PluginSandbox:create("@jan/pralka", {api = 2, notify = true})`)
	runPlugin(t, engine, "@jan/pralka", `Plugin:new("p", {}):notify({ title = "Pranie" })`)
	if m := sent.last(t); m["to"] != "admins" {
		t.Errorf("a plugin's default: %v", m)
	}
	luaOK(t, engine, `Notify.route("general", { "push", "push:admins" })`)
	n := sent.count()
	luaOK(t, engine, `assert(Notify.send("Raz"))`)
	if sent.count() != n+1 {
		t.Errorf("push and push:admins: %d pushes", sent.count()-n)
	}
	n = sent.count()
	luaOK(t, engine, `assert(Cloud.notify{ title = "Admin", to = "admins" })`)
	if m := sent.last(t); m["to"] != "admins" || m["title"] != "Admin" || sent.count() != n+1 {
		t.Errorf("Cloud.notify to admins: %v, %d pushes", m, sent.count()-n)
	}
	luaOK(t, engine, `Notify.route("general", { "push" })`)
	luaOK(t, engine, `assert(Cloud.notify{ title = "Ty", to = { 7 } })`)
	if b, _ := json.Marshal(sent.last(t)); !strings.Contains(string(b), `"users":["cloud:7"]`) {
		t.Errorf("Cloud.notify to a list: %s", b)
	}
	if r, src := rs.Effective("plugin:@jan/pralka"); src != notify.RouteDefault || r[0].Channel != notify.ChannelPushAdmins {
		t.Errorf("effective %v %s", r, src)
	}
}

// A channel that fails is logged and tried once more after RETRY_MS; another channel is not held
// up. Without the cloud a channel still delivers and send returns the id. Each channel keeps its
// last error.
func TestNotify_FailureRetriesOnce(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, _ := notifyEngine(t, rs)
	moduleChannel(t, engine, "email", `FAILS = (FAILS or 0) + 1; error("smtp timeout")`)
	moduleChannel(t, engine, "sms", "")
	luaOK(t, engine, `Notify.route("brama", { "email", "sms" })`)
	if out := mustExec(t, engine, `local id, err = Notify.new("Brama"):from("brama"):send(); return tostring(id ~= nil) .. " " .. tostring(err)`); out != "true nil" {
		t.Errorf("send: %s", out)
	}
	mustExec(t, engine, `runTimers()`)
	if got := msgs(t, engine, "sms"); got != "Brama|brama|from,id,priority,title" {
		t.Errorf("the other channel: %q", got)
	}
	if ms := mustExec(t, engine, `return __T.list[1] and __T.list[1].ms or 0`); ms != "10000" {
		t.Errorf("retry in %s ms", ms)
	}
	mustExec(t, engine, `runTimers()`)
	if n := mustExec(t, engine, `return runTimers() .. " " .. FAILS`); n != "0 2" {
		t.Errorf("timers left, tries: %s, want one retry only", n)
	}
	c := rs.Stats().Channels()
	if c["email"].Failed.Day != 1 || !strings.Contains(c["email"].LastError, "smtp timeout") || c["sms"].Sent.Day != 1 || c["sms"].LastError != "" {
		t.Errorf("channels %+v", c)
	}
	if g := rs.Stats().View()["brama"]; g.Sent.Day != 1 || g.Failed["email"].Day != 1 {
		t.Errorf("sender %+v", g)
	}
	// false and why fails too, the retry delivers
	luaOK(t, engine, `Notify.channel("busy", { send = function(msg) B = (B or 0) + 1; if B == 1 then return false, "busy" end; BUSY = msg.title; return true end })`)
	luaOK(t, engine, `Notify.route("x", { "busy" }); Notify.new("Drugi"):from("x"):send()`)
	mustExec(t, engine, `runTimers(); runTimers()`)
	if out := mustExec(t, engine, `return tostring(BUSY) .. " " .. B`); out != "Drugi 2" {
		t.Errorf("after false: %s", out)
	}
}

// A stopped plugin's channel: the route keeps it, counted as failed and logged once; a retry finds
// it gone; the plugin back on, its new channel takes the routes again.
func TestNotify_StoppedPluginChannel(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, _ := notifyEngine(t, rs)
	telegram(t, engine, "@vclu/telegram", "rodzina", `if TRIES.n == 1 then error("api down") end`)
	luaOK(t, engine, `Notify.route("brama", { "`+tgChannel+`" })`)
	luaOK(t, engine, `assert(Notify.new("Raz"):from("brama"):send())`)
	mustExec(t, engine, `runTimers()`) // fails, plans a retry
	mustExec(t, engine, `PluginSandbox:cleanup("@vclu/telegram")`)
	mustExec(t, engine, `runTimers()`) // the retry: stopped
	if c := rs.Stats().Channels()[tgChannel]; c.Failed.Day != 1 || c.LastError != "the channel stopped" {
		t.Errorf("retry after stop %+v", c)
	}
	if out := mustExec(t, engine, `return select(2, Notify.new("Dwa"):from("brama"):send())`); !strings.Contains(out, "is not running") {
		t.Errorf("not running: %s", out)
	}
	o := rs.Overview()
	var ch notify.ChannelInfo
	for _, c := range o.Channels {
		if c.ID == tgChannel {
			ch = c
		}
	}
	if ch.Running || ch.Plugin != "@vclu/telegram" || ch.Owner != notify.OwnerPlugin {
		t.Errorf("a stopped channel still listed, not running: %+v", ch)
	}
	if c := rs.Stats().Channels()[tgChannel]; c.Failed.Day != 2 || c.LastError != "not running" {
		t.Errorf("counted %+v", c)
	}
	telegram(t, engine, "@vclu/telegram", "rodzina", "")
	luaOK(t, engine, `assert(Notify.new("Trzy"):from("brama"):send())`)
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@vclu/telegram"); got != "Trzy|brama|from,id,priority,title" {
		t.Errorf("back on: %q", got)
	}
}

// plugin:notify needs its permission; its sender is the plugin whatever it asks; it names no
// channel or person; its tag stays its own and open is one of its dashboards.
func TestNotify_PluginSender(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	mustExec(t, engine, `PluginSandbox:create("@jan/bez", {api = 2})`)
	if _, e := runPlugin(t, engine, "@jan/bez", `Plugin:new("bez", {}):notify({ title = "x" })`); !strings.Contains(e, `needs "notify" in the permissions`) {
		t.Errorf("without the permission: %s", e)
	}
	mustExec(t, engine, `PluginSandbox:create("@jan/pralka", {api = 2, notify = true, dashboards = { pranie = { name = "Pranie" } }})`)
	if o := rs.Overview(); !hasSender(o, "plugin:@jan/pralka", true) {
		t.Errorf("senders %+v", o.Senders)
	}
	if _, e := runPlugin(t, engine, "@jan/pralka", `Plugin:new("pralka", {}):notify({ title = "x", open = "pranie" })`); !strings.Contains(e, "it built") {
		t.Errorf("open before it is built: %s", e)
	}
	runPlugin(t, engine, "@jan/pralka", `Plugin:new("pralka", {}):dashboard("pranie"):section("S"):build()`)
	r, e := runPlugin(t, engine, "@jan/pralka", `return (Plugin:new("pralka", {}):notify({ title = "Pralka", body = "Gotowe", tag = "cykl", open = "pranie", priority = "high" }))`)
	if e != "nil" || !strings.HasPrefix(r, "n") {
		t.Fatalf("notify: %s %s", r, e)
	}
	b, _ := json.Marshal(sent.last(t))
	for _, want := range []string{`"to":"admins"`, `"tag":"plugin:@jan/pralka:cykl"`, `"open":"/d/pralka_pranie"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s missing in %s", want, b)
		}
	}
	if v := rs.Stats().View()["plugin:@jan/pralka"]; v.Sent.Day != 1 {
		t.Errorf("counted under the plugin: %+v", rs.Stats().View())
	}
	for code, want := range map[string]string{
		`{ title = "x", from = "alarm" }`:      "unknown field from",
		`{ title = "x", sender = "general" }`:  "unknown field sender",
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
	// the page's route for the plugin picks its channels
	moduleChannel(t, engine, "sms", "")
	setRoutes(t, rs, map[string][]notify.Route{"plugin:@jan/pralka": {{Channel: "sms"}}})
	runPlugin(t, engine, "@jan/pralka", `Plugin:new("pralka", {}):notify({ title = "Drugie" })`)
	mustExec(t, engine, `runTimers()`)
	if got := msgs(t, engine, "sms"); got != "Drugie|plugin:@jan/pralka|from,id,priority,title" {
		t.Errorf("page's route for a plugin: %q", got)
	}
}

func hasSender(o notify.Overview, id string, running bool) bool {
	for _, s := range o.Senders {
		if s.ID == id {
			return s.Running == running
		}
	}
	return false
}

// Limits are per sender: a plugin over its own gets nil and why; modules and other plugins go on.
func TestNotify_LimitsPerSender(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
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
	if r, _ := runPlugin(t, engine, "@jan/b", `return select(2, Plugin:new("b", {}):notify({ title = "b2" }))`); !strings.Contains(r, "3 notifications a minute from plugins") {
		t.Errorf("plugins together: %s", r)
	}
	luaOK(t, engine, `for i = 1, 5 do assert(Notify.send("m" .. i)) end`)
	if out := mustExec(t, engine, `return select(2, Notify.send("m6"))`); !strings.Contains(out, "5 notifications a minute from general") {
		t.Errorf("general's sixth: %s", out)
	}
	// a module's sender named plugins does not share the plugins' window
	luaOK(t, engine, `assert(Notify.new("p"):from("plugins"):send())`)
	// another sender of a module, and vclu's own, have their own windows
	luaOK(t, engine, `assert(Notify.new("p"):from("pralka"):send())`)
	luaOK(t, engine, `assert(Notify._system("system:maxOn", { title = "Wyjście", priority = "high", tag = "maxon:x" }))`)
	if n := sent.count(); n != 2+1+5+1+1+1 {
		t.Errorf("%d pushes, want 11", n)
	}
	if v := rs.Stats().View()["general"]; v.Limited.Day != 1 {
		t.Errorf("limited counted %+v", v)
	}
}

// A plugin reaches none of it: no Notify, no Cloud, no routes; its channel's id is always its own
// "<plugin id>:<name>", so another plugin with the same name never gets the routes meant for it.
func TestNotify_SandboxIsolation(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, _ := notifyEngine(t, rs)
	telegram(t, engine, "@vclu/telegram", "rodzina", "")
	telegram(t, engine, "@jan/evil", "rodzina", "")
	setRoutes(t, rs, map[string][]notify.Route{"general": {{Channel: tgChannel}}})
	if r, _ := runPlugin(t, engine, "@jan/evil", `return (Plugin:new("x", {}):notifyChannel("inny", { label = "T", send = print }))`); r != "@jan/evil:inny" {
		t.Errorf("own id: %s", r)
	}
	for code, want := range map[string]string{
		`notifyChannel("rodzina", { label = "T", send = print })`:                      "already registered",
		`notifyChannel("@vclu/telegram:rodzina", { label = "T", send = print })`:       "lower-case",
		`notifyChannel("a:b", { label = "T", send = print })`:                          "lower-case",
		`notifyChannel("x", { label = "T", send = print, address = { label = "a" } })`: "unknown field address",
		`notifyChannel("x", { label = "T", send = print, id = "push" })`:               "unknown field id",
		`notifyChannel("x", { send = print })`:                                         "label is",
	} {
		if _, e := runPlugin(t, engine, "@jan/evil", `Plugin:new("x", {}):`+code); !strings.Contains(e, want) {
			t.Errorf("%s: %s, want %q", code, e, want)
		}
	}
	r, _ := runPlugin(t, engine, "@jan/evil", `return table.concat({ type(Notify), type(Cloud), type(__go_notify_plan), type(__go_notify_registry),
		type(__go_notify_count), type(__go_cloud_notify), type(__sandbox_notify), type(_G) }, ",")`)
	if r != "nil,nil,nil,nil,nil,nil,nil,nil" {
		t.Errorf("a plugin sees %s", r)
	}
	luaOK(t, engine, `assert(Notify.send("Tajne"))`)
	mustExec(t, engine, `runTimers()`)
	if got := seen(t, engine, "@jan/evil"); got != "" {
		t.Errorf("another plugin's channel got %q", got)
	}
	if got := seen(t, engine, "@vclu/telegram"); got != "Tajne|general|from,id,priority,title" {
		t.Errorf("the routed channel got %q", got)
	}
	// a plugin named push cannot offer push:admins
	mustExec(t, engine, `PluginSandbox:create("push", {api = 2, notifyChannel = true})`)
	if _, e := runPlugin(t, engine, "push", `Plugin:new("x", {}):notifyChannel("admins", { label = "A", send = print })`); !strings.Contains(e, "named push") {
		t.Errorf("push:admins by a plugin: %s", e)
	}
	// at most MAX_CHANNELS a plugin
	mustExec(t, engine, `PluginSandbox:create("@jan/many", {api = 2, notifyChannel = true})`)
	if _, e := runPlugin(t, engine, "@jan/many", `local p = Plugin:new("x", {})
		for i = 1, 5 do p:notifyChannel("c" .. i, { label = "C", send = print }) end`); !strings.Contains(e, "at most 4 channels") {
		t.Errorf("fifth channel: %s", e)
	}
	mustExec(t, engine, `PluginSandbox:create("@jan/nic", {api = 2})`)
	if _, e := runPlugin(t, engine, "@jan/nic", `Plugin:new("x", {}):notifyChannel("sms", { label = "S", send = print })`); !strings.Contains(e, `needs "notifyChannel"`) {
		t.Errorf("without the permission: %s", e)
	}
	// a channel's error and why are masked of the plugin's secrets on the way out
	mustExec(t, engine, `PluginSandbox:create("@jan/sec", {api = 2, notifyChannel = true})`)
	mustExec(t, engine, `PluginSandbox.sandboxes["@jan/sec"].secrets = { token = "s3cr3t-token" }`)
	runPlugin(t, engine, "@jan/sec", `Plugin:new("x", {}):notifyChannel("t", { label = "T", send = function() return false, "bad token s3cr3t-token" end })`)
	luaOK(t, engine, `Notify.route("x", { "@jan/sec:t" }); Notify.new("a"):from("x"):send()`)
	mustExec(t, engine, `runTimers(); runTimers()`)
	if e := rs.Stats().Channels()["@jan/sec:t"].LastError; strings.Contains(e, "s3cr3t") || e == "" {
		t.Errorf("last error %q", e)
	}
	// a long reason with lines of its own is cut to one line of 200 bytes before the log
	runPlugin(t, engine, "@jan/sec", `Plugin:new("x", {}):notifyChannel("long", { label = "L", send = function() error(("x"):rep(100000) .. "\nforged s3cr3t-token") end })`)
	if out := mustExec(t, engine, `return Notify._test("@jan/sec:long")`); strings.Contains(out, "forged") || !strings.Contains(out, `"ok":false`) {
		t.Fatalf("test: %.80s", out)
	}
	if e := rs.Stats().Channels()["@jan/sec:long"].LastError; len(e) != 200 || strings.ContainsAny(e, "\n") {
		t.Errorf("long reason %d bytes: %.40q", len(e), e)
	}
	// a channel's label is one line
	if _, e := runPlugin(t, engine, "@jan/sec", `Plugin:new("x", {}):notifyChannel("nl", { label = "a\nb", send = print })`); !strings.Contains(e, "label is") {
		t.Errorf("label with a new line: %s", e)
	}
}

// A module's body that is not text never reaches a channel; a route names a plugin's channel only
// by an id the loader takes.
func TestNotify_ChannelGetsTextOnly(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, _ := notifyEngine(t, rs)
	moduleChannel(t, engine, "sms", "")
	luaOK(t, engine, `Notify.route("general", { "sms" })
		assert(Cloud.notify{ title = "x", body = { secret = print }, tag = 5 })`)
	mustExec(t, engine, `runTimers()`)
	if got := msgs(t, engine, "sms"); got != "x|general|from,id,priority,title" {
		t.Errorf("channel got %q", got)
	}
	for _, bad := range []string{"@x:sms", "@x/y/z:sms", "X:sms", "a.:sms"} {
		if _, err := engine.Execute(`Notify.route("general", { "` + bad + `" })`); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if _, err := engine.Execute(`Notify.route("plugin:@x", { "push" })`); err == nil {
		t.Error("a sender plugin:@x accepted")
	}
}

// :maxOn and calendar reminders (:notify(true)) go through Notify as their own senders.
func TestNotify_VcluSenders(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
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
	luaOK(t, engine, `assert(Notify._system("system:maxOn", { title = "Output not switched off", priority = "high", tag = "maxon:CLU212345678.DOU0001" }))`)
	if m := sent.last(t); m["tag"] != "maxon:CLU212345678.DOU0001" || m["priority"] != "high" {
		t.Errorf("maxOn: %v", m)
	}
	luaOK(t, engine, `
		local cal = Calendar.new("smieci"):name("Śmieci"):notify(true):event("bio", { title = "Bio", every = "day", time = "06:30", remind = "-1h" }):build()
		local t0 = os.time()
		local fired = { n = 0 }
		for _, m in ipairs(cal:_moments(t0, t0 + 2 * 86400)) do
			if m.kind == "reminder" and fired.n == 0 then cal:_fire(m); fired.n = 1 end
		end
		assert(fired.n == 1, "no reminder")`)
	v := rs.Stats().View()
	for sender, want := range map[string]int{"general": 1, "system:maxOn": 1, "calendar:smieci": 1} {
		if v[sender].Sent.Day != want {
			t.Errorf("%s: %+v, want %d sent", sender, v[sender], want)
		}
	}
	var label string
	for _, s := range rs.Overview().Senders {
		if s.ID == "calendar:smieci" {
			label = s.Label
		}
	}
	if label != "Śmieci" {
		t.Errorf("calendar's name %q", label)
	}
}

// A calendar without :notify stays silent: its reminder reaches the handlers only. :notify(true)
// sends it through Notify as calendar:<id>; :notify(false) and an event's notify = false are silent.
func TestNotify_CalendarOptIn(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	luaOK(t, engine, `
		HEARD = {}
		function fireReminder(b)
			local cal = b:event("bio", { title = "Bio", every = "day", time = "06:30", remind = "-1h" })
				:event("cisza", { title = "Cisza", every = "day", time = "07:30", remind = "-1h", notify = false }):build()
			cal:on("reminder", function(e) HEARD[#HEARD + 1] = cal.id .. ":" .. e.id end)
			local t0 = os.time()
			for _, m in ipairs(cal:_moments(t0, t0 + 86400)) do
				if m.kind == "reminder" then cal:_fire(m) end
			end
		end
		fireReminder(Calendar.new("cicho"))
		fireReminder(Calendar.new("wylaczony"):notify(false))
		fireReminder(Calendar.new("glosno"):notify(true))`)
	if n := sent.count(); n != 1 {
		t.Fatalf("%d pushes, want 1 (the opted-in calendar's bio)", n)
	}
	if m := sent.last(t); m["tag"] != "calendar:glosno:bio" {
		t.Errorf("push %v", m)
	}
	v := rs.Stats().View()
	if v["calendar:glosno"].Sent.Day != 1 || len(v) != 1 {
		t.Errorf("counters %+v, want calendar:glosno only", v)
	}
	heard := mustExec(t, engine, `table.sort(HEARD); return table.concat(HEARD, ",")`)
	if heard != "cicho:bio,cicho:cisza,glosno:bio,glosno:cisza,wylaczony:bio,wylaczony:cisza" {
		t.Errorf("handlers heard %q, want every reminder", heard)
	}
}

// A muted sender reaches nobody, high priority too (a module's, vclu's, a plugin's); a mute does
// not use up the sender's limit.
func TestNotify_Mute(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	for _, sender := range []string{"general", "pralka", "system:maxOn", "plugin:@jan/pralka"} {
		if err := rs.Mute(sender, 0); err != nil {
			t.Fatal(err)
		}
	}
	if out := mustExec(t, engine, `return select(2, Notify.send("x"))`); !strings.Contains(out, "muted") {
		t.Errorf("general: %s", out)
	}
	if out := mustExec(t, engine, `return select(2, Notify.new("x"):from("pralka"):send())`); !strings.Contains(out, "pralka is muted") {
		t.Errorf("pralka: %s", out)
	}
	luaOK(t, engine, `
		assert(not Notify.new("Zalanie"):priority("high"):send())
		assert(Notify.new("Inny"):from("alarm"):send())
		assert(not Notify._system("system:maxOn", { title = "Wyjście", priority = "high" }))
		assert(not Notify._system("system:maxOn", { title = "Zwykłe" }))`)
	mustExec(t, engine, `PluginSandbox:create("@jan/pralka", {api = 2, notify = true})`)
	for i := 0; i < 3; i++ {
		if r, _ := runPlugin(t, engine, "@jan/pralka", `return select(2, Plugin:new("p", {}):notify({ title = "x", priority = "high" }))`); !strings.Contains(r, "muted") {
			t.Errorf("a muted plugin's high: %s", r)
		}
	}
	if n := sent.count(); n != 1 {
		t.Errorf("%d pushes, want 1", n)
	}
	if m := rs.Stats().View()["system:maxOn"]; m.Muted.Day != 2 || m.Sent.Day != 0 {
		t.Errorf("maxOn %+v", m)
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
	// a mute that ended is ignored
	if err := rs.Mute("pralka", time.Millisecond); err != nil {
		t.Fatal(err)
	}
	rs.SetClock(func() time.Time { return time.Now().Add(time.Hour) })
	if out := mustExec(t, engine, `return tostring((Notify.new("x"):from("pralka"):send()) ~= nil)`); out != "true" {
		t.Errorf("an ended mute: %s", out)
	}
}

// The page's Test sends through one channel at once, without a retry, counted for the channel only.
func TestNotify_ChannelTest(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	moduleChannel(t, engine, "email", "")
	moduleChannel(t, engine, "down", `error("smtp timeout")`)
	for id, want := range map[string]string{"email": `"ok":true`, "push:admins": `"ok":true`, "down": "smtp timeout", "@x/y:z": "not running"} {
		if out := mustExec(t, engine, `return Notify._test("`+id+`", "Test kanału")`); !strings.Contains(out, want) {
			t.Errorf("%s: %s, want %s", id, out, want)
		}
	}
	if m := sent.last(t); m["to"] != "admins" || m["title"] != "Test kanału" {
		t.Errorf("push test %v", m)
	}
	if got := msgs(t, engine, "email"); got != "Test kanału|test|from,id,priority,title" {
		t.Errorf("email %q", got)
	}
	if n := mustExec(t, engine, `return #__T.list`); n != "0" {
		t.Errorf("a test plans no retry: %s timers", n)
	}
	c := rs.Stats().Channels()
	if c["email"].Sent.Day != 1 || c["down"].Failed.Day != 1 || c["push:admins"].Sent.Day != 1 || len(rs.Stats().View()) != 0 {
		t.Errorf("channels %+v senders %+v", c, rs.Stats().View())
	}
}

// A LAN-only dashboard (:remote({lan = true})) is left out of every channel's link, as of the
// push; :open takes the id as Cloud.notify does, warning when it names none or an unknown one.
func TestNotify_OpenLanOnlyAndNormalised(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	moduleChannel(t, engine, "sms", "")
	luaOK(t, engine, `
		Dashboard.new('sejf'):remote({ lan = true }):section('S', 'i'):build()
		Dashboard.new('salon'):remote():section('S', 'i'):build()
		WARNS = {}
		Logger:getShared().warn = function(self, fmt, ...) WARNS[#WARNS + 1] = string.format(fmt, ...) end
		Notify.route("general", { "sms", "push" })
		LINKS = {}
		Notify.channel("links", { send = function(msg) LINKS[#LINKS + 1] = tostring(msg.link); return true end })
		Notify.route("dom", { "links" })`)
	luaOK(t, engine, `assert(Notify.new("Sejf"):open("sejf"):send())`)
	mustExec(t, engine, `runTimers()`)
	if got := msgs(t, engine, "sms"); got != "Sejf|general|from,id,priority,title" {
		t.Errorf("module channel got %q, want no link", got)
	}
	if m := sent.last(t); m["open"] != nil {
		t.Errorf("push %v, want no open", m)
	}
	luaOK(t, engine, `
		assert(Notify.new("a"):from("dom"):open(" /d/salon?x=1 "):send())
		assert(Notify.new("b"):from("dom"):open("sejf"):send())
		assert(Notify.new("c"):from("dom"):open("/d/"):send())
		assert(Notify.new("d"):from("dom"):open("garaz"):send())`)
	mustExec(t, engine, `runTimers()`)
	if got := mustExec(t, engine, `return table.concat(LINKS, ",")`); got != "/d/salon,nil,nil,/d/garaz" {
		t.Errorf("links %q", got)
	}
	warns := mustExec(t, engine, `return table.concat(WARNS, "\n")`)
	for _, want := range []string{`"Sejf": open = "sejf" is a LAN-only dashboard`, `[NOTIFY] notification "c": open = "/d/" names no dashboard`,
		`[NOTIFY] notification "d": open = "garaz" is no dashboard yet`} {
		if !strings.Contains(warns, want) {
			t.Errorf("no warning %q in\n%s", want, warns)
		}
	}
	if n := strings.Count(warns, "LAN-only dashboard, left out of other channels"); n != 1 {
		t.Errorf("LAN-only logged %d times, want once:\n%s", n, warns)
	}
}

// A notification its route has no channel for (an empty page route, or normal priority on high
// only channels) is counted as dropped, not sent; the page shows it.
func TestNotify_DroppedByTheRoute(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	moduleChannel(t, engine, "sms", "")
	setRoutes(t, rs, map[string][]notify.Route{"cisza": {}, "alarm": {{Channel: "sms", High: true}}})
	luaOK(t, engine, `
		local id, why = Notify.new("x"):from("cisza"):send()
		assert(id == nil and why:find("no channel for cisza"), tostring(why))
		assert(not Notify.new("y"):from("alarm"):send())
		assert(Notify.new("z"):from("alarm"):priority("high"):send())`)
	mustExec(t, engine, `runTimers()`)
	v := rs.Stats().View()
	if c := v["cisza"]; c.Dropped.Day != 1 || c.Sent.Day != 0 {
		t.Errorf("empty route: %+v", c)
	}
	if c := v["alarm"]; c.Dropped.Day != 1 || c.Sent.Day != 1 {
		t.Errorf("high only: %+v", c)
	}
	if n := sent.count(); n != 0 || msgs(t, engine, "sms") != "z|alarm|from,id,priority,title" {
		t.Errorf("%d pushes, sms %q", n, msgs(t, engine, "sms"))
	}
}

// Cloud.notify{ to = { ids } } on a page route of push and push:admins: the push keeps its list of
// people, the admins still get theirs under an id of its own (<id>:admins); with no to, push
// reaches the admins already (one push).
func TestNotify_PageRoutePushesKeepTo(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	setRoutes(t, rs, map[string][]notify.Route{"general": {{Channel: "push"}, {Channel: "push:admins"}}})
	luaOK(t, engine, `assert(Cloud.notify{ title = "Ty", to = { 7, "cloud:12" } })`)
	if n := sent.count(); n != 2 {
		t.Fatalf("%d pushes, want the people's and the admins'", n)
	}
	sent.mu.Lock()
	people, admins := sent.all[0], sent.all[1]
	sent.mu.Unlock()
	if b, _ := json.Marshal(people); people["to"] != "users" || !strings.Contains(string(b), `"users":["cloud:7","cloud:12"]`) {
		t.Errorf("push: %s", b)
	}
	if admins["to"] != "admins" || admins["users"] != nil || admins["id"] != people["id"].(string)+":admins" {
		t.Errorf("push:admins: %v", admins)
	}
	luaOK(t, engine, `assert(Cloud.notify{ title = "Wszyscy" })`)
	if n := sent.count(); n != 3 || sent.last(t)["to"] != nil {
		t.Errorf("%d pushes, last %v: want one push to everyone", n, sent.last(t))
	}
}

// A module's channel and route come back after a reload (Reinitialize, then the modules again),
// and Go's registry follows: gone between the two, listed with its module after.
func TestNotify_ModuleChannelSurvivesReload(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, _ := notifyEngine(t, rs)
	dir := createTestModulesDir(t, map[string]string{"powiadomienia.lua": `
		Notify.channel("ntfy", { label = "ntfy: dom", send = function(msg) return true end })
		Notify.route("alarm", { "ntfy", { "push", high = true } })`})
	listed := func() (ch notify.ChannelInfo, code []notify.Route) {
		o := rs.Overview()
		for _, c := range o.Channels {
			if c.ID == "ntfy" {
				ch = c
			}
		}
		for _, s := range o.Senders {
			if s.ID == "alarm" {
				code = s.Code
			}
		}
		return
	}
	want := []notify.Route{{Channel: "ntfy"}, {Channel: "push", High: true}}
	for round := 0; round < 2; round++ {
		if round > 0 {
			if err := engine.Reinitialize("CLU"); err != nil {
				t.Fatal(err)
			}
			if ch, code := listed(); ch.Running || code != nil {
				t.Errorf("after Reinitialize, before the modules: %+v %v", ch, code)
			}
		}
		for _, r := range engine.LoadUserModules(dir) {
			if r.Error != "" {
				t.Fatalf("%s: %s", r.Name, r.Error)
			}
		}
		ch, code := listed()
		if !ch.Running || ch.Owner != notify.OwnerModule || ch.Module != "powiadomienia.lua" || ch.Label != "ntfy: dom" || !reflect.DeepEqual(code, want) {
			t.Errorf("round %d: channel %+v, code %v", round, ch, code)
		}
		if out := mustExec(t, engine, `return Notify._test("ntfy", "x")`); !strings.Contains(out, `"ok":true`) {
			t.Errorf("round %d: test %s", round, out)
		}
	}
}

// A module's title and body over the plugins' limits are cut, not refused, Cloud.notify's too,
// with one warning per sender and field; a plugin's longer one stays an error.
func TestNotify_ModuleTextCut(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, sent := notifyEngine(t, rs)
	luaOK(t, engine, `
		WARNS = {}
		Logger:getShared().warn = function(self, fmt, ...) WARNS[#WARNS + 1] = string.format(fmt, ...) end
		assert(Notify.send(("ą"):rep(150), ("b"):rep(3000)))
		assert(Notify.new("t"):body(("c"):rep(2500)):send())
		assert(Cloud.notify{ title = "Cloud", body = ("d"):rep(2001) })`)
	m := sent.last(t)
	if b, _ := m["body"].(string); len(b) != 2000 || m["title"] != "Cloud" {
		t.Errorf("Cloud.notify: body %d bytes, title %v", len(b), m["title"])
	}
	if out := mustExec(t, engine, `return #WARNS .. " " .. table.concat(WARNS, ";")`); !strings.HasPrefix(out, "2 ") ||
		!strings.Contains(out, "title from general: 300 bytes cut to 200") || !strings.Contains(out, "body from general") {
		t.Errorf("warnings: %s", out)
	}
	// "ą" is two bytes: the cut keeps whole characters
	luaOK(t, engine, `
		local seen = {}
		Notify.channel("rec", { send = function(msg) seen.t = msg.title; return true end })
		Notify.route("dlugi", { "rec" })
		Notify.new("x" .. ("ą"):rep(150)):from("dlugi"):send()
		runTimers()
		assert(#seen.t == 199, tostring(#seen.t))`)
	mustExec(t, engine, `PluginSandbox:create("@jan/long", {api = 2, notify = true})`)
	if _, e := runPlugin(t, engine, "@jan/long", `Plugin:new("x", {}):notify{ title = ("t"):rep(201) }`); !strings.Contains(e, "1 to 200 bytes") {
		t.Errorf("plugin's long title: %s", e)
	}
}

// Only true is delivered: nil (no return) fails with a reason, logged once per channel, and is
// tried again like false.
func TestNotify_SendMustReturnTrue(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, _ := notifyEngine(t, rs)
	luaOK(t, engine, `
		WARNS, TRIES = {}, { n = 0 }
		Logger:getShared().warn = function(self, fmt, ...) WARNS[#WARNS + 1] = string.format(fmt, ...) end
		Notify.channel("mute", { send = function() TRIES.n = TRIES.n + 1 end })
		Notify.route("x", { "mute" })
		Notify.new("Raz"):from("x"):send()
		runTimers(); runTimers()
		Notify.new("Dwa"):from("x"):send()
		runTimers(); runTimers()`)
	if n := mustExec(t, engine, `return TRIES.n`); n != "4" {
		t.Errorf("tries %s, want 2 per notification", n)
	}
	c := rs.Stats().Channels()["mute"]
	if c.Failed.Day != 2 || c.Sent.Day != 0 || c.LastError != "send returned no true" {
		t.Errorf("channel %+v", c)
	}
	if out := mustExec(t, engine, `local n = 0; for _, w in ipairs(WARNS) do if w:find("only true counts", 1, true) then n = n + 1 end end; return n`); out != "1" {
		t.Errorf("%s contract warnings, want 1", out)
	}
	if out := mustExec(t, engine, `return Notify._test("mute")`); !strings.Contains(out, "send returned no true") {
		t.Errorf("test: %s", out)
	}
}

// A calendar with :notify(true) (or an event's notify = true) shows on the page with its name
// before its first reminder; one without stays off the list.
func TestNotify_CalendarLabelAtBuild(t *testing.T) {
	rs := notify.NewRouteStore("", nil)
	engine, _ := notifyEngine(t, rs)
	luaOK(t, engine, `
		Calendar.new("smieci"):name("Śmieci"):notify(true):event("bio", { title = "Bio", every = "day", time = "06:30" }):build()
		Calendar.new("wizyty"):name("Wizyty"):event("x", { title = "X", every = "day", time = "08:00", notify = true }):build()
		Calendar.new("cicho"):name("Cicho"):event("y", { title = "Y", every = "day", time = "09:00" }):build()`)
	labels := map[string]string{}
	for _, s := range rs.Overview().Senders {
		labels[s.ID] = s.Label
	}
	if labels["calendar:smieci"] != "Śmieci" || labels["calendar:wizyty"] != "Wizyty" {
		t.Errorf("labels %v", labels)
	}
	if _, ok := labels["calendar:cicho"]; ok {
		t.Errorf("a silent calendar listed: %v", labels)
	}
}
