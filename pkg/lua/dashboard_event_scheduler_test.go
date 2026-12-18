package lua

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The native event scheduler widget (#438): section:eventScheduler on a RemoteEventScheduler,
// its values from what the object read, its actions through the object.

const schedulerDash = `_dashboards = {}; _dashboardOrder = {}
Dashboard.new('plan'):remote(true):section('S')
	:eventScheduler('h', 'Harmonogram', _:get('CLU212345678.SCH0001'))
	:eventScheduler('ro', 'RO', _:get('CLU212345678.SCH0001'), { remote = 'readonly' })
	:eventScheduler('off', 'Off', _:get('CLU212345678.SCH0001'), { disabled = function() return true end })
	:build()`

// schedulerValues reads the widget's entry in a poll, as the house (role "") or a cloud role.
func schedulerValues(t *testing.T, engine *LuaEngine, widget, role string) map[string]any {
	t.Helper()
	var vals map[string]map[string]any
	call := `Dashboard.API.getValues("plan")`
	if role != "" {
		call = `Dashboard.API.getValues("plan", "` + role + `")`
	}
	dashJSON(t, engine, call, &vals)
	return vals[widget]
}

func readScheduler(t *testing.T, engine *LuaEngine) {
	t.Helper()
	mustExec(t, engine, `SCH:refresh()`)
	settled(t, engine)
}

func TestEventSchedulerWidgetBuilder(t *testing.T) {
	engine, _, _ := newSchedulerEngine(t)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	for _, tc := range []struct{ code, want string }{
		{`:eventScheduler('h', 'H', nil)`, `no event scheduler (nil)`},
		{`:eventScheduler('h', 'H', {})`, `expected an event scheduler (RemoteEventScheduler), got table`},
		{`:eventScheduler('h', 'H', 'CLU212345678.SCH0001')`, `expected an event scheduler (RemoteEventScheduler), got string`},
		{`:eventScheduler('h', 'H', SCH, { icon = 'x' })`, `unknown option "icon"`},
		{`:eventScheduler('h', 'H', SCH, { disabled = true })`, `opts.disabled must be a function`},
		{`:eventScheduler('h', 'H', SCH, { remote = 'yes' })`, `opts.remote is false, "readonly" or { confirm = true }`},
		{`:eventScheduler('h', 'H', SCH, { remote = { confirm = true } })`, `is for buttons and scenes`},
		{`:eventScheduler('', 'H', SCH)`, `id must be a non-empty string`},
	} {
		e := inModule(t, engine, "plan", `Dashboard.new('x'):section('S')`+tc.code+`:build()`)
		if !strings.Contains(e, tc.want) || !strings.Contains(e, "modules/plan.lua:1:") {
			t.Errorf("%s: %q, want %q at the module's line", tc.code, e, tc.want)
		}
	}
	if e := inModule(t, engine, "plan", `Dashboard.new('x'):header():eventScheduler('h', 'H', SCH):build()`); !strings.Contains(e, "not the header") {
		t.Errorf("in the header: %q", e)
	}
	if e := inModule(t, engine, "plan", `Dashboard.new('x'):section('S'):eventScheduler('h', 'H', SCH, { span = 2, visible = function() return true end, remote = false }):build()`); e != "" {
		t.Errorf("valid opts: %s", e)
	}
	// the section handle too
	if e := inModule(t, engine, "plan", `local d = Dashboard.new('y') d:section('S'):eventScheduler('h', 'H', SCH) d:build()`); e != "" {
		t.Errorf("section handle: %s", e)
	}
}

// The definition: the type and the values of the moment; a remote read-only viewer gets
// readonly, not a greyed tile.
func TestEventSchedulerWidgetDefinition(t *testing.T) {
	engine, clu, _ := newSchedulerEngine(t)
	if err := clu.L.DoString(`SCH0001.rules = { [1] = { on = 1, rule = "30 6 * * 0,1,2,3,4" } }`); err != nil {
		t.Fatal(err)
	}
	readScheduler(t, engine)
	mustExec(t, engine, schedulerDash)
	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("plan")`, &def)
	w := def.widget("h")
	if w["type"] != "event_scheduler" || w["label"] != "Harmonogram" || w["icon"] != "clock" || w["count"] != 1.0 || w["readonly"] != false ||
		w["zone"] == nil {
		t.Errorf("definition %v", w)
	}
	dashJSON(t, engine, `Dashboard.API.getDefinition("plan", "member")`, &def)
	if w := def.widget("ro"); w["readonly"] != true || w["disabled"] == true {
		t.Errorf("remote read-only %v", w)
	}
	if w := def.widget("h"); w["readonly"] != false {
		t.Errorf("remote %v", w)
	}
}

// Values: nothing read is loading; then the rules (days a list, none for every day), the
// next rule and the one that just fired by id, the count and the limit.
func TestEventSchedulerWidgetValues(t *testing.T) {
	engine, clu, _ := newSchedulerEngine(t)
	mustExec(t, engine, `RemoteEventScheduler.timer = { after = function(ms, fn) LATER = fn end }`)
	mustExec(t, engine, schedulerDash)

	v := schedulerValues(t, engine, "h", "")
	if !reflect.DeepEqual(v, map[string]any{"loading": true, "max": 16.0, "readonly": false, "disabled": false}) {
		t.Errorf("before the first read: %v", v)
	}
	// empty
	mustExec(t, engine, `LATER()`)
	settled(t, engine)
	v = schedulerValues(t, engine, "h", "")
	if v["loading"] != nil || v["count"] != 0.0 || !reflect.DeepEqual(v["rules"], []any{}) || v["running"] != true || v["next"] != nil {
		t.Errorf("empty: %v", v)
	}

	if err := clu.L.DoString(`SCH0001.rules = {
		[2] = { on = 1, rule = "30 6 * * 0,1,2,3,4" },
		[3] = { on = 0, rule = "15 20 * * *" },
		[5] = { on = 1, rule = "0 7 * * 5,6" } }
		SCH0001.current = '{5,1,"0 7 * * 5,6"}'
		SCH0001.state = 0`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `SCH:refresh() LATER()`)
	settled(t, engine)
	v = schedulerValues(t, engine, "h", "")
	b, _ := json.Marshal(v["rules"])
	if want := `[{"days":[0,1,2,3,4],"enabled":true,"hour":6,"id":2,"minute":30,"rule":"30 6 * * 0,1,2,3,4"},` +
		`{"enabled":false,"hour":20,"id":3,"minute":15,"rule":"15 20 * * *"},` +
		`{"days":[5,6],"enabled":true,"hour":7,"id":5,"minute":0,"rule":"0 7 * * 5,6"}]`; string(b) != want {
		t.Errorf("rules\n got %s\nwant %s", b, want)
	}
	if v["count"] != 3.0 || v["next"] != 2.0 || v["current"] != 5.0 || v["running"] != false || v["max"] != 16.0 {
		t.Errorf("values %v", v)
	}
	// disabled() is the tile's
	if v := schedulerValues(t, engine, "off", ""); v["disabled"] != true || v["count"] != 3.0 {
		t.Errorf("disabled %v", v)
	}

	// 16 rules
	if err := clu.L.DoString(`for id = 1, 16 do SCH0001.rules[id] = { on = 1, rule = "0 " .. (id % 24) .. " * * *" } end`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `SCH:refresh() LATER()`)
	settled(t, engine)
	v = schedulerValues(t, engine, "h", "")
	if rules, _ := v["rules"].([]any); v["count"] != 16.0 || len(rules) != 16 {
		t.Errorf("16 rules: count %v, %d rules", v["count"], len(rules))
	}
}

// Who sees it read-only: a remote viewer of a remote = 'readonly' widget, anyone when the
// object is readonly(); the house never by the remote option.
func TestEventSchedulerWidgetReadOnlyValues(t *testing.T) {
	engine, _, _ := newSchedulerEngine(t)
	readScheduler(t, engine)
	mustExec(t, engine, schedulerDash)
	for _, c := range []struct {
		widget, role string
		want         bool
	}{
		{"h", "", false}, {"ro", "", false}, {"h", "member", false}, {"ro", "member", true},
	} {
		v := schedulerValues(t, engine, c.widget, c.role)
		if v["readonly"] != c.want || v["disabled"] == true {
			t.Errorf("%s as %q: %v", c.widget, c.role, v)
		}
	}
	mustExec(t, engine, `SCH:readonly()`)
	if v := schedulerValues(t, engine, "h", ""); v["readonly"] != true {
		t.Errorf("readonly object: %v", v)
	}
}

// Each action sends its method; the value is checked first and a refusal has its reason and 400.
func TestEventSchedulerWidgetActions(t *testing.T) {
	engine, clu, cmds := newSchedulerEngine(t)
	readScheduler(t, engine)
	mustExec(t, engine, schedulerDash)
	for _, tc := range []struct{ action, value, sent string }{
		{"add", `{ hour = 6, minute = 30, days = { 4, 0, 2, 0 } }`, `SCH0001:execute(2, "30 6 * * 0,2,4")`},
		{"add", `{ hour = 20, minute = 5 }`, `SCH0001:execute(2, "5 20 * * *")`},
		{"add", `{ hour = 7, minute = 0, days = { 0, 1, 2, 3, 4, 5, 6 } }`, `SCH0001:execute(2, "0 7 * * *")`},
		{"disable", `{ id = 1 }`, `SCH0001:execute(6, 1)`},
		{"enable", `{ id = 1 }`, `SCH0001:execute(5, 1)`},
		{"delete", `{ id = 2 }`, `SCH0001:execute(3, 2)`},
		{"stop", "nil", `SCH0001:execute(1)`},
		{"start", "nil", `SCH0001:execute(0)`},
	} {
		r := widgetAction(t, engine, "plan", "h", tc.action, tc.value, "{}")
		if r["success"] != true {
			t.Errorf("%s %s: %v", tc.action, tc.value, r)
		}
		settled(t, engine)
		if got := cmds.take(); got != tc.sent {
			t.Errorf("%s %s sent %q, want %q", tc.action, tc.value, got, tc.sent)
		}
	}
	if got := mustExec(t, engine, `return `+rulesText); got != "1:true:30 6 * * 0,2,4|3:true:0 7 * * *" {
		t.Errorf("rules after the actions: %s", got)
	}
	// the page's JSON value (days as a nested list) comes as valueJSON
	r := widgetAction(t, engine, "plan", "h", "add", "nil", `{ valueJSON = '{"hour":8,"minute":15,"days":[5,6]}' }`)
	settled(t, engine)
	if got := cmds.take(); r["success"] != true || got != `SCH0001:execute(2, "15 8 * * 5,6")` {
		t.Errorf("valueJSON: %v, sent %q", r, got)
	}

	for _, tc := range []struct{ action, value, want string }{
		{"add", `{ hour = 24, minute = 0 }`, "hour is 0-23"},
		{"add", `{ hour = 6, minute = 60 }`, "minute is 0-59"},
		{"add", `{ hour = 6.5, minute = 0 }`, "hour is 0-23"},
		{"add", `{ hour = 6, minute = 0, days = { 7 } }`, "a day of the week is 0-6"},
		{"add", `{ hour = 6, minute = 0, days = {} }`, "choose at least one day"},
		{"add", `{ hour = 6, minute = 0, days = 'mo' }`, "days expected"},
		{"add", `"30 6 * * 1"`, "value expected as { hour, minute, days }"},
		{"delete", `{ id = 17 }`, "rule id 1-16"},
		{"enable", `3`, "value expected as { id }"},
		{"disable", `{ id = 'x' }`, "rule id 1-16"},
		{"toggle", `{ id = 1 }`, "Invalid action for event_scheduler"},
	} {
		r := widgetAction(t, engine, "plan", "h", tc.action, tc.value, "{}")
		if msg, _ := r["error"].(string); !strings.Contains(msg, tc.want) || r["status"] != 400.0 {
			t.Errorf("%s %s: %v, want 400 %q", tc.action, tc.value, r, tc.want)
		}
	}
	// a full scheduler: the object's reason
	if err := clu.L.DoString(`for id = 1, 16 do SCH0001.rules[id] = SCH0001.rules[id] or { on = 1, rule = "0 1 * * *" } end`); err != nil {
		t.Fatal(err)
	}
	readScheduler(t, engine)
	r = widgetAction(t, engine, "plan", "h", "add", `{ hour = 9, minute = 0 }`, "{}")
	if msg, _ := r["error"].(string); !strings.Contains(msg, "full") || r["status"] != 400.0 {
		t.Errorf("full: %v", r)
	}
	if got := cmds.take(); got != "" {
		t.Errorf("refused actions sent %q", got)
	}
}

// Who may not change it: a remote viewer of remote = 'readonly' (403), a disabled tile, a
// readonly() object (403) for everyone; nothing is sent.
func TestEventSchedulerWidgetActionRefusals(t *testing.T) {
	engine, _, cmds := newSchedulerEngine(t)
	readScheduler(t, engine)
	mustExec(t, engine, schedulerDash)
	actions := []struct{ action, value string }{
		{"add", `{ hour = 6, minute = 0 }`}, {"delete", `{ id = 1 }`}, {"enable", `{ id = 1 }`},
		{"disable", `{ id = 1 }`}, {"start", "nil"}, {"stop", "nil"},
	}
	for _, a := range actions {
		if r := widgetAction(t, engine, "plan", "ro", a.action, a.value, `{ role = "member" }`); r["error"] != "readonly" || r["status"] != 403.0 {
			t.Errorf("remote read-only %s: %v", a.action, r)
		}
		if r := widgetAction(t, engine, "plan", "off", a.action, a.value, "{}"); r["error"] != "Widget is disabled" {
			t.Errorf("disabled %s: %v", a.action, r)
		}
	}
	// the house acts on the remote read-only widget
	if r := widgetAction(t, engine, "plan", "ro", "stop", "nil", "{}"); r["success"] != true {
		t.Errorf("the house: %v", r)
	}
	settled(t, engine)
	cmds.take()
	mustExec(t, engine, `SCH:readonly()`)
	for _, a := range actions {
		if r := widgetAction(t, engine, "plan", "h", a.action, a.value, "{}"); r["error"] != "readonly" || r["status"] != 403.0 {
			t.Errorf("readonly object %s: %v", a.action, r)
		}
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent %q", got)
	}
}

// A plugin's dashboard cannot place it: the scheduler is the house's.
func TestEventSchedulerWidgetNotInPluginDashboards(t *testing.T) {
	engine := sandboxEngine(t, "@jan/a", `{dashboards = {lista = {name = "Lista"}}}`)
	for _, code := range []string{
		`Plugin:new("a", {}):dashboard("lista"):section("S"):eventScheduler("h", "H", nil)`,
		`local d = Plugin:new("a", {}):dashboard("lista") d:section("S") d:eventScheduler("h", "H", nil)`,
	} {
		if _, e := runPlugin(t, engine, "@jan/a", code); !strings.Contains(e, "dashboard:eventScheduler is not available in a plugin's dashboard") {
			t.Errorf("%s: %s", code, e)
		}
	}
}

// nextIn: whole days from the house's today to the next rule's run, in the house's zone, not
// the viewer's; a time passed today is the next matching day.
func TestEventSchedulerWidgetNextIn(t *testing.T) {
	engine, _, _ := newSchedulerEngine(t)
	mustExec(t, engine, `datetime.setTimezone('Europe/Warsaw')
		SCH._readAt, SCH._lastState = os.time() + 86400 * 365, 1
		function SCH:refresh() return self end
		function setNext(hour, minute, days)
			SCH._rules = { { id = 1, enabled = true, hour = hour, minute = minute, days = days, rule = "x" } }
			SCH._next = hour and SCH._rules[1] or nil
		end`)
	mustExec(t, engine, schedulerDash)
	// Saturday 19 December 2026, 12:00 in Warsaw
	sat := time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		at   time.Time
		rule string
		want any
	}{
		{"later today", sat, `13, 0, { 5 }`, 0.0},
		{"passed today, next matching day", sat, `10, 0, { 0, 5 }`, 2.0},
		{"passed today, only today", sat, `10, 0, { 5 }`, 7.0},
		{"every day after its time", sat, `10, 0, nil`, 1.0},
		{"every day before its time", sat, `12, 1, nil`, 0.0},
		{"a Sunday rule on Saturday", sat, `8, 0, { 6 }`, 1.0},
		{"Sunday already in Warsaw, Saturday in UTC", time.Date(2026, 12, 19, 23, 30, 0, 0, time.UTC), `8, 0, { 6 }`, 0.0},
		{"no next", sat, `nil`, nil},
	} {
		SetClock(engine.state, fixedClock{c.at})
		mustExec(t, engine, `setNext(`+c.rule+`)`)
		v := schedulerValues(t, engine, "h", "")
		if v["nextIn"] != c.want {
			t.Errorf("%s: nextIn %v, want %v (%v)", c.name, v["nextIn"], c.want, v)
		}
	}
}

// A read that brought no rule list shows the tile as unknown, not loading forever.
func TestEventSchedulerWidgetNoList(t *testing.T) {
	engine, clu, _ := newSchedulerEngine(t)
	if err := clu.L.DoString(`function SCH0001:get(i) return "error" end`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, schedulerDash)
	readScheduler(t, engine)
	v := schedulerValues(t, engine, "h", "")
	if v["loading"] != nil || v["error"] == nil || v["rules"] != nil {
		t.Errorf("no list: %v", v)
	}
}
