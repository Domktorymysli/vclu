package lua

import (
	"strings"
	"testing"
	"time"
)

// A module lets the cloud call a plugin's actions: Plugin.getPlugin(id):action(...):remote().

const remotePlugin = `
local p = Plugin:new("zakupy-dom", {})
p:action("add", function(a) return {added = a.item} end)
p:action("clear_all", function() return "cleared" end)
p:action("none", function() end)
p:action("later", function() return "ran" end)
`

func remoteEngine(t *testing.T) *LuaEngine {
	t.Helper()
	engine := sandboxEngine(t, "@jan/zakupy-dom", appsDeclared)
	if _, e := runPlugin(t, engine, "@jan/zakupy-dom", remotePlugin); e != "nil" {
		t.Fatalf("plugin: %s", e)
	}
	return engine
}

// grantedActions is the plugin's actions the cloud list holds, as "name:roles" sorted
func grantedActions(t *testing.T, engine *LuaEngine) string {
	t.Helper()
	return luaOut(t, engine, `(function()
		local out = {}
		for _, a in ipairs(JSON:decode(PluginSandbox:remoteActions())) do
			out[#out + 1] = a.name .. ":" .. table.concat(a.roles or {}, "+")
		end
		return table.concat(out, ",")
	end)()`)
}

func callRemote(t *testing.T, engine *LuaEngine, name, params, roles string, confirmed bool) string {
	t.Helper()
	c := "false"
	if confirmed {
		c = "true"
	}
	return luaOut(t, engine, `PluginSandbox._callRemote("@jan/zakupy-dom", "`+name+`", [==[`+params+`]==], `+c+`, [==[`+roles+`]==], nil)`)
}

func TestPluginActionRemoteNothingWithoutGrant(t *testing.T) {
	engine := remoteEngine(t)
	mustLua(t, engine, `PluginSandbox:remoteActions()`, "[]")
	if got := callRemote(t, engine, "add", `{"item":"mleko"}`, `[]`, false); !strings.Contains(got, `"code":"forbidden"`) {
		t.Errorf("no grant: %s", got)
	}
	// still callable at home
	if got := luaOut(t, engine, `PluginSandbox:callAction("@jan/zakupy-dom", "add", '{"item":"mleko"}')`); !strings.Contains(got, `"added":"mleko"`) {
		t.Errorf("local call: %s", got)
	}
}

func TestPluginActionRemoteGrants(t *testing.T) {
	engine := remoteEngine(t)
	g := `local z = Plugin.getPlugin("@jan/zakupy-dom")
	`
	// "*" grants every allowed action; one not allowed in the plugin's settings stays out
	if e := module(t, engine, g+`z:action("*"):remote()`); e != "" {
		t.Fatal(e)
	}
	if got := grantedActions(t, engine); got != "add:,clear_all:,none:" {
		t.Errorf("star: %s", got)
	}
	// a name wins over "*", whichever line comes first
	if e := module(t, engine, g+`z:action("clear_all"):remote(false)`); e != "" {
		t.Fatal(e)
	}
	if got := grantedActions(t, engine); got != "add:,none:" {
		t.Errorf("star then name: %s", got)
	}
	if e := module(t, engine, g+`z:action("*"):remote()`); e != "" {
		t.Fatal(e)
	}
	if got := grantedActions(t, engine); got != "add:,none:" {
		t.Errorf("name then star again: %s", got)
	}
	// roles for one action; several names in one call; a later chain replaces the earlier
	if e := module(t, engine, g+`z:action("clear_all"):remote():roles("admin", "rodzice")`); e != "" {
		t.Fatal(e)
	}
	if got := grantedActions(t, engine); got != "add:,clear_all:admin+rodzice,none:" {
		t.Errorf("roles: %s", got)
	}
	if e := module(t, engine, g+`z:action("*"):remote(false)
		z:action("add", "none"):remote():roles("domownicy")`); e != "" {
		t.Fatal(e)
	}
	if got := grantedActions(t, engine); got != "add:domownicy,clear_all:admin+rodzice,none:domownicy" {
		t.Errorf("names: %s", got)
	}
	// a param plugin.json marks ask is listed with it, the others without
	params := luaOut(t, engine, `(function()
		local p = JSON:decode(PluginSandbox:remoteActions())[1].params
		return tostring(p.qty.ask) .. "," .. tostring(p.item.ask) .. "," .. tostring(p.urgent.ask)
	end)()`)
	if params != "true,nil,nil" {
		t.Errorf("ask: %s", params)
	}
	// :remote(false) drops the roles it had
	if e := module(t, engine, g+`z:action("add"):remote(false)`); e != "" {
		t.Fatal(e)
	}
	if got := grantedActions(t, engine); got != "clear_all:admin+rodzice,none:domownicy" {
		t.Errorf("off: %s", got)
	}
	// what the list says about an action
	list := luaOut(t, engine, `PluginSandbox:remoteActions()`)
	for _, want := range []string{`"plugin":"@jan/zakupy-dom"`, `"confirm":true`, `"description":"Clear"`} {
		if !strings.Contains(list, want) {
			t.Errorf("list %s: no %s", list, want)
		}
	}
	// a plugin reload keeps the grant; a stopped plugin lists nothing
	runPlugin(t, engine, "@jan/zakupy-dom", `Plugin.getPlugin("@jan/zakupy-dom"):action("none", function() return 1 end)`)
	if got := grantedActions(t, engine); got != "clear_all:admin+rodzice,none:domownicy" {
		t.Errorf("after the plugin re-registered: %s", got)
	}
	luaOut(t, engine, `PluginSandbox:cleanup("@jan/zakupy-dom")`)
	mustLua(t, engine, `PluginSandbox:remoteActions()`, "[]")
}

func TestPluginActionRemoteCall(t *testing.T) {
	engine := remoteEngine(t)
	if e := module(t, engine, `local z = Plugin.getPlugin("@jan/zakupy-dom")
		z:action("add", "clear_all"):remote()
		z:action("none"):remote():roles("admin")`); e != "" {
		t.Fatal(e)
	}
	for what, c := range map[string]struct {
		name, params, roles string
		confirmed           bool
		want                string
	}{
		"granted":        {"add", `{"item":"mleko"}`, `[]`, false, `{"result":{"added":"mleko"}}`},
		"params checked": {"add", `{}`, `[]`, false, `"code":"invalid"`},
		"unknown param":  {"add", `{"item":"x","qty":"2"}`, `[]`, false, `"code":"invalid"`},
		"confirm asked":  {"clear_all", `{}`, `[]`, false, `"code":"confirm"`},
		"confirmed":      {"clear_all", `{}`, `[]`, true, `{"result":"cleared"}`},
		"role reaches":   {"none", `{}`, `["domownicy","admin"]`, false, `{"result":null}`},
		"role does not":  {"none", `{}`, `["domownicy"]`, false, `"code":"forbidden"`},
		"no roles":       {"none", `{}`, `[]`, false, `"code":"forbidden"`},
		"bad roles":      {"none", `{}`, `nope`, false, `"code":"forbidden"`},
		// one answer for missing and not granted: the cloud learns nothing it was not given
		"not allowed":       {"later", `{}`, `[]`, false, `"code":"forbidden"`},
		"no such action":    {"drop", `{}`, `[]`, false, `"code":"forbidden"`},
		"declared, no line": {"leak", `{}`, `[]`, false, `"code":"forbidden"`}, // declared, never registered
	} {
		if got := callRemote(t, engine, c.name, c.params, c.roles, c.confirmed); !strings.Contains(got, c.want) {
			t.Errorf("%s: %s, want %s", what, got, c.want)
		}
	}
	// past the deadline nothing runs
	got := luaOut(t, engine, `PluginSandbox._callRemote("@jan/zakupy-dom", "add", '{"item":"x"}', false, "[]", 1)`)
	if !strings.Contains(got, `"code":"expired"`) {
		t.Errorf("deadline: %s", got)
	}
}

func TestPluginActionRemoteErrors(t *testing.T) {
	engine := remoteEngine(t)
	for code, want := range map[string]string{
		`Plugin.getPlugin("@jan/zakupy-dom"):action()`:                              `expects action names or "*"`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("clear_al")`:                    `has no action clear_al (actions: add, clear_all, echo, later, leak, none)`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("*", "-clear_all"):remote()`:    `use :action("clear_all"):remote(false)`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action(5)`:                             `action names are text`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):roles("admin")`:          `call :remote() first`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():roles()`:        `at least one role`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():roles("A B")`:   `invalid role "A B"`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote("yes")`:           `expects nothing`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add").remote = 1`:              `nothing else`,
		`local b = Plugin.getPlugin("@jan/zakupy-dom"):action("add"); b.remote({})`: `as a method`,
	} {
		e := module(t, engine, code)
		if !strings.Contains(e, want) {
			t.Errorf("%s: %q, want %q", code, e, want)
		}
		if strings.Contains(e, "PluginSandbox.lua") {
			t.Errorf("%s: the error names the core: %s", code, e)
		}
	}
	// a refused line grants nothing
	mustLua(t, engine, `PluginSandbox:remoteActions()`, "[]")
	// refused roles close an action the same chain opened, also one opened before
	if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote()`); e != "" {
		t.Fatal(e)
	}
	if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():roles("admin", "Zła rola")`); !strings.Contains(e, "invalid role") {
		t.Fatalf("bad role: %s", e)
	}
	mustLua(t, engine, `PluginSandbox:remoteActions()`, "[]")
}

// A plugin on API 1 gives a module its own instance, not the facade: no grant reaches the cloud.
func TestPluginActionRemoteAPI1Closed(t *testing.T) {
	engine := sandboxEngine(t, "@jan/stary", "{api = 1}")
	if _, e := runPlugin(t, engine, "@jan/stary", `local p = Plugin:new("stary", {})
		p:action("add", {description = "Dodaj"}, function() return 1 end)`); e != "nil" {
		t.Fatalf("plugin: %s", e)
	}
	if e := module(t, engine, `Plugin.getPlugin("@jan/stary"):action("*"):remote()`); e == "" {
		t.Error("star on API 1 went through")
	}
	mustLua(t, engine, `PluginSandbox:remoteActions()`, "[]")
	if got := luaOut(t, engine, `PluginSandbox._callRemote("@jan/stary", "add", "{}", false, "[]", nil)`); !strings.Contains(got, `"forbidden"`) {
		t.Errorf("call: %s", got)
	}
}

// No plugin grants its own actions or another's, nor uses a builder a module made.
func TestPluginActionRemoteNotFromPlugin(t *testing.T) {
	engine := remoteEngine(t)
	r, e := runPlugin(t, engine, "@jan/zakupy-dom", `Plugin.getPlugin("@jan/zakupy-dom").action = function() end`)
	wantRefused(t, "replace action", r, e)

	luaOut(t, engine, `PluginSandbox:create("@ola/inny", nil)`)
	r, e = runPlugin(t, engine, "@ola/inny", `Plugin:new("inny", {})
		Plugin.getPlugin("@jan/zakupy-dom"):action("*"):remote()`)
	wantRefused(t, "another plugin", r, e)

	if e := module(t, engine, `__b = Plugin.getPlugin("@jan/zakupy-dom"):action("add")`); e != "" {
		t.Fatal(e)
	}
	luaOut(t, engine, `PluginSandbox.sandboxes["@ola/inny"].environment.__b = __b`)
	luaOut(t, engine, `PluginSandbox.sandboxes["@jan/zakupy-dom"].environment.__b = __b`)
	for _, id := range []string{"@ola/inny", "@jan/zakupy-dom"} {
		for what, code := range map[string]string{
			"method":    `__b:remote()`,
			"pcall":     `local ok = pcall(__b.remote, __b); if ok then return "through" end; error("refused")`,
			"roles":     `__b:roles("admin")`,
			"metatable": `if getmetatable and getmetatable(__b) ~= false then return "metatable" end; error("refused")`,
		} {
			r, e := runPlugin(t, engine, id, code)
			wantRefused(t, id+" with a module's builder: "+what, r, e)
		}
	}
	mustLua(t, engine, `PluginSandbox:remoteActions()`, "[]")
}

func callRemotePin(t *testing.T, engine *LuaEngine, name, pin string) string {
	t.Helper()
	params := `{}`
	if name == "add" {
		params = `{"item":"mleko"}`
	}
	return luaOut(t, engine, `PluginSandbox._callRemote("@jan/zakupy-dom", "`+name+`", '`+params+`', true, "[]", nil, `+pin+`)`)
}

// :pin(...) after :remote(): each call from the cloud needs that PIN; the list says only that
// one is needed, wrong ones lock the action as they lock a device.
func TestPluginActionRemotePin(t *testing.T) {
	engine := remoteEngine(t)
	if e := module(t, engine, `local z = Plugin.getPlugin("@jan/zakupy-dom")
		z:action("add"):remote():roles("admin"):pin("0420")
		z:action("clear_all"):remote():pin(4321)
		z:action("none"):remote()`); e != "" {
		t.Fatal(e)
	}
	list := luaOut(t, engine, `PluginSandbox:remoteActions()`)
	if strings.Contains(list, "0420") || strings.Contains(list, "4321") || strings.Count(list, `"pin":true`) != 2 {
		t.Errorf("list: %s", list)
	}
	add := func(pin string) string {
		t.Helper()
		return luaOut(t, engine, `PluginSandbox._callRemote("@jan/zakupy-dom", "add", '{"item":"mleko"}', false, '["admin"]', nil, `+pin+`)`)
	}
	for what, c := range map[string]struct{ got, want string }{
		"no PIN":             {add(`nil`), `"code":"pin_required"`},
		"empty PIN":          {add(`""`), `"code":"pin_required"`},
		"wrong PIN":          {add(`"1111"`), `"code":"pin_wrong"`},
		"right PIN":          {add(`"0420"`), `"added":"mleko"`},
		"a number PIN":       {callRemotePin(t, engine, "clear_all", `"4321"`), `{"result":"cleared"}`},
		"PIN before confirm": {luaOut(t, engine, `PluginSandbox._callRemote("@jan/zakupy-dom", "clear_all", "{}", false, "[]", nil, nil)`), `"code":"pin_required"`},
		"without :pin()":     {callRemotePin(t, engine, "none", `nil`), `{"result":null}`},
		// the role first: who is not let in learns nothing about the PIN
		"role does not reach": {luaOut(t, engine, `PluginSandbox._callRemote("@jan/zakupy-dom", "add", "{}", false, "[]", nil, "1111")`), `"code":"forbidden"`},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("%s: %s, want %s", what, c.got, c.want)
		}
	}

	// five wrong in a row lock the action, reported once; the other action is not locked
	var locked []PINLock
	engine.SetCloud(CloudBridge{PINLocked: func(l PINLock) { locked = append(locked, l) }})
	for i := 0; i < 5; i++ {
		add(`"1111"`)
	}
	if got := add(`"0420"`); !strings.Contains(got, `"code":"rate_limited"`) {
		t.Errorf("locked: %s", got)
	}
	if len(locked) != 1 || locked[0] != (PINLock{Kind: "action", Plugin: "@jan/zakupy-dom", Action: "add", Wait: 30 * time.Second}) {
		t.Errorf("locks reported: %+v", locked)
	}
	if got := callRemotePin(t, engine, "clear_all", `"4321"`); !strings.Contains(got, `"result"`) {
		t.Errorf("the other action: %s", got)
	}

	// a name wins over "*" whole: its line without :pin calls without a PIN
	if e := module(t, engine, `local z = Plugin.getPlugin("@jan/zakupy-dom")
		z:action("*"):remote():pin("9999")
		z:action("none"):remote()`); e != "" {
		t.Fatal(e)
	}
	if got := callRemotePin(t, engine, "none", `nil`); !strings.Contains(got, `{"result":null}`) {
		t.Errorf("a name without :pin under a \"*\" with one: %s", got)
	}
	// :remote(false) drops the PIN with the roles; :remote() again opens without one
	if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):action("clear_all"):remote():pin("4321"):remote(false):remote()`); e != "" {
		t.Fatal(e)
	}
	if got := callRemotePin(t, engine, "clear_all", `nil`); !strings.Contains(got, `{"result":"cleared"}`) {
		t.Errorf("after remote(false): %s", got)
	}
}

func TestPluginActionRemotePinErrors(t *testing.T) {
	engine := remoteEngine(t)
	for code, want := range map[string]string{
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):pin("0420")`:          `call :remote() first`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():pin("12")`:   `4 to 8 digits`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():pin("12ab")`: `4 to 8 digits`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():pin()`:       `4 to 8 digits`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():pin(-1234)`:  `4 to 8 digits`,
		`Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():pin(0420)`:   `goes as text, :pin("0420")`,
		`local b = Plugin.getPlugin("@jan/zakupy-dom"):action("add"); b.pin(1)`:  `as a method`,
	} {
		e := module(t, engine, code)
		if !strings.Contains(e, want) {
			t.Errorf("%s: %q, want %q", code, e, want)
		}
		if strings.Contains(e, "PluginSandbox.lua") {
			t.Errorf("%s: the error names the core: %s", code, e)
		}
	}
	// a refused PIN closes what the chain opened: not open without the PIN asked for
	mustLua(t, engine, `PluginSandbox:remoteActions()`, "[]")

	// no plugin sets a PIN with a builder a module made
	if e := module(t, engine, `__b = Plugin.getPlugin("@jan/zakupy-dom"):action("add"):remote():pin("0420")`); e != "" {
		t.Fatal(e)
	}
	luaOut(t, engine, `PluginSandbox.sandboxes["@jan/zakupy-dom"].environment.__b = __b`)
	r, e := runPlugin(t, engine, "@jan/zakupy-dom", `__b:pin("1111")`)
	wantRefused(t, "pin from the plugin", r, e)
	if got := callRemotePin(t, engine, "add", `"0420"`); !strings.Contains(got, `"added":"mleko"`) {
		t.Errorf("the module's PIN after the plugin tried: %s", got)
	}
	// nor reaches the PIN check of the core
	r, e = runPlugin(t, engine, "@jan/zakupy-dom", `return Cloud._checkPin("action", "x", "1", "2")`)
	wantRefused(t, "Cloud._checkPin from the plugin", r, e)
}

// A "*" grant made before a new version of the plugin adds an action: the new one stays out of
// the cloud until the user allows it in the plugin's settings, then "*" reaches it (spec #317).
func TestPluginActionRemoteStarAndNewAction(t *testing.T) {
	engine := remoteEngine(t)
	if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):action("*"):remote()`); e != "" {
		t.Fatal(e)
	}
	newVersion := func(allowed string) {
		t.Helper()
		perms := strings.Replace(appsDeclared, `later = {allowed = false, description = "Waits"},`,
			`later = {allowed = false, description = "Waits"}, nowa = {allowed = `+allowed+`, description = "Nowa"},`, 1)
		luaOut(t, engine, `PluginSandbox:create("@jan/zakupy-dom", `+perms+`)`)
		if _, e := runPlugin(t, engine, "@jan/zakupy-dom", remotePlugin+`p:action("nowa", function() return "nowa" end)`); e != "nil" {
			t.Fatalf("plugin: %s", e)
		}
	}
	newVersion("false")
	if got := grantedActions(t, engine); got != "add:,clear_all:,none:" {
		t.Errorf("new action waiting: %s", got)
	}
	if got := callRemote(t, engine, "nowa", `{}`, `[]`, false); !strings.Contains(got, `"code":"forbidden"`) {
		t.Errorf("call while waiting: %s", got)
	}
	newVersion("true")
	if got := grantedActions(t, engine); got != "add:,clear_all:,none:,nowa:" {
		t.Errorf("new action allowed: %s", got)
	}
	if got := callRemote(t, engine, "nowa", `{}`, `[]`, false); !strings.Contains(got, `{"result":"nowa"}`) {
		t.Errorf("call once allowed: %s", got)
	}
}
