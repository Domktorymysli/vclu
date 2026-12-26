package lua

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/dashspec"
)

// The week tile on a CLU's scheduler (#445): section:schedule(id, label, scheduler), the same
// /schedule answer and set action as a calendar's schedule, with running, start and stop.

const weekDash = `_dashboards = {}; _dashboardOrder = {}
Dashboard.new('plan'):remote(true):section('S')
	:schedule('w', 'Ogrzewanie', _:get('CLU212345678.SCH0001'))
	:schedule('ro', 'RO', _:get('CLU212345678.SCH0001'), { remote = 'readonly' })
	:build()`

func TestWeekSchedulerWidgetBuilder(t *testing.T) {
	engine, _, _ := newWeekEngine(t)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	for _, tc := range []struct{ code, want string }{
		{`:schedule('w', 'W', WEEK, { step = 30 })`, `unknown option "step"`},
		{`:schedule('w', 'W', WEEK, { icon = 'x' })`, `unknown option "icon"`},
		{`:schedule('w', 'W', WEEK, { disabled = true })`, `opts.disabled must be a function`},
		{`:schedule('w', 'W', WEEK, 'x')`, `opts must be a table`},
	} {
		e := inModule(t, engine, "plan", `Dashboard.new('x'):section('S')`+tc.code+`:build()`)
		if !strings.Contains(e, tc.want) || !strings.Contains(e, "modules/plan.lua:1:") {
			t.Errorf("%s: %q, want %q at the module's line", tc.code, e, tc.want)
		}
	}
	if e := inModule(t, engine, "plan", `local d = Dashboard.new('y') d:section('S'):schedule('w', 'W', WEEK, { span = 2 }) d:build()`); e != "" {
		t.Errorf("section handle: %s", e)
	}
}

func TestWeekSchedulerWidget(t *testing.T) {
	engine, clu, cmds := newWeekEngine(t)
	readWeek(t, engine)
	mustExec(t, engine, weekDash)
	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("plan")`, &def)
	if w := def.widget("w"); w["type"] != "schedule" || w["step"] != 15.0 || w["format"] != 1.0 || w["calendar"] != nil {
		t.Errorf("definition %v", w)
	}

	// values: the value now with the next change, the version, running
	v := schedulerValues(t, engine, "w", "")
	if v["version"] != 1.0 || v["running"] != true || v["now"] != "18" || !strings.HasPrefix(v["value"].(string), "18") || v["error"] != nil {
		t.Errorf("values %v", v)
	}

	// /schedule: the week as for a calendar's schedule, editable at home, not for a read-only remote viewer
	var wk map[string]any
	dashJSON(t, engine, `Dashboard.API.scheduleWeek("plan", "w", {})`, &wk)
	if wk["editable"] != true || wk["default"] != "0" || wk["step"] != 15.0 || wk["now"] != "18" || wk["version"] != 1.0 {
		t.Errorf("week %v", wk)
	}
	mo := wk["week"].(map[string]any)["mo"].([]any)
	if len(mo) != 5 || mo[1].(map[string]any)["value"] != "21" || mo[1].(map[string]any)["from"] != "06:00" {
		t.Errorf("monday %v", mo)
	}
	dashJSON(t, engine, `Dashboard.API.scheduleWeek("plan", "ro", { role = "member" })`, &wk)
	if wk["editable"] != false {
		t.Errorf("read-only remote %v", wk)
	}

	// set: the page's edit as valueJSON (all 7 days, as the panel sends) is written to Data and read back
	edit := weekEdit(t, engine, 1, `w.mo = { { from = "00:00", to = "06:00", value = "18" }, { from = "06:00", to = "09:00", value = "21" },
		{ from = "09:00", to = "24:00", value = "18" } }`)
	r := widgetAction(t, engine, "plan", "w", "set", "nil", "{ valueJSON = '"+edit+"' }")
	if r["success"] != true {
		t.Fatalf("set %v", r)
	}
	weekSettled(t, engine)
	if got := clu.planWrites(); got != "1" {
		t.Errorf("writes %s", got)
	}
	// Monday changed, every other day as it was
	want := strings.Replace(sampleWeekText(), "mo "+sampleWorkday, "mo 00:00-06:00=18 06:00-09:00=21 09:00-24:00=18", 1)
	if got := mustExec(t, engine, `return `+weekText+`(WEEK:week())`); got != want {
		t.Errorf("after set:\n got %s\nwant %s", got, want)
	}
	if v := schedulerValues(t, engine, "w", ""); v["write"] == nil || v["write"].(map[string]any)["ok"] != true || v["version"] != 2.0 {
		t.Errorf("values after the write %v", v)
	}
	// a stale version: 409 with the current week
	r = widgetAction(t, engine, "plan", "w", "set", "nil", "{ valueJSON = '"+edit+"' }")
	if r["status"] != 409.0 || r["week"] == nil {
		t.Errorf("stale %v", r)
	}
	// reset is a calendar's: refused
	if r = widgetAction(t, engine, "plan", "w", "reset", "nil", `{ valueJSON = '{"version":2}' }`); r["status"] != 400.0 {
		t.Errorf("reset %v", r)
	}

	// start and stop send execute 1 and 0
	if r = widgetAction(t, engine, "plan", "w", "stop", "nil", "{}"); r["success"] != true {
		t.Errorf("stop %v", r)
	}
	weekSettled(t, engine)
	if got := cmds.take(); got != "SCH0001:execute(1)" {
		t.Errorf("stop sent %q", got)
	}
	if v = schedulerValues(t, engine, "w", ""); v["running"] != false {
		t.Errorf("stopped %v", v)
	}
	widgetAction(t, engine, "plan", "w", "start", "nil", "{}")
	weekSettled(t, engine)
	if got := cmds.take(); got != "SCH0001:execute(0)" {
		t.Errorf("start sent %q", got)
	}

	// a read-only remote viewer: 403, nothing sent
	for _, a := range []string{"stop", "set"} {
		if r = widgetAction(t, engine, "plan", "ro", a, "nil", `{ role = "member", valueJSON = '{"version":2,"week":{}}' }`); r["status"] != 403.0 {
			t.Errorf("remote read-only %s: %v", a, r)
		}
	}
	// a readonly() object: shown, not editable, every change 403
	mustExec(t, engine, `WEEK:readonly()`)
	dashJSON(t, engine, `Dashboard.API.scheduleWeek("plan", "w", {})`, &wk)
	if wk["editable"] != false || wk["week"] == nil {
		t.Errorf("readonly object %v", wk)
	}
	if v = schedulerValues(t, engine, "w", ""); v["readonly"] != true {
		t.Errorf("readonly values %v", v)
	}
	for _, a := range []string{"stop", "start", "set"} {
		if r = widgetAction(t, engine, "plan", "w", a, "nil", `{ valueJSON = '{"version":2,"week":{}}' }`); r["status"] != 403.0 || r["error"] != "readonly" {
			t.Errorf("readonly %s: %v", a, r)
		}
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent %q", got)
	}
	if got := clu.planWrites(); got != "1" {
		t.Errorf("writes %s", got)
	}
}

// weekEdit is the set action's valueJSON: the week now with change applied to w (its days), at version.
func weekEdit(t *testing.T, engine *LuaEngine, version int, change string) string {
	t.Helper()
	return mustExec(t, engine, `local w = WEEK:week().week `+change+`
		return JSON.encode({ version = `+strconv.Itoa(version)+`, week = w })`)
}

// A week without all 7 days is refused (400) and nothing is written: a day left out is not
// cleared to Min.
func TestWeekSchedulerPartialWeekRefused(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	readWeek(t, engine)
	mustExec(t, engine, weekDash)
	for _, tc := range []struct{ edit, want string }{
		{`{"version":1,"week":{"mo":[{"from":"00:00","to":"06:00","value":"18"},{"from":"06:00","to":"09:00","value":"21"},` +
			`{"from":"09:00","to":"24:00","value":"18"}]}}`, "missing: tu, we, th, fr, sa, su"},
		{`{"version":1,"week":{}}`, "missing: mo, tu, we, th, fr, sa, su"},
		{`{"version":1,"week":{"mo":[],"tu":[],"we":[],"th":[],"fr":[],"sa":[]}}`, "missing: su"},
	} {
		r := widgetAction(t, engine, "plan", "w", "set", "nil", "{ valueJSON = '"+tc.edit+"' }")
		if msg, _ := r["error"].(string); r["status"] != 400.0 || !strings.Contains(msg, "all 7 days") || !strings.Contains(msg, tc.want) {
			t.Errorf("%s: %v, want 400 with %q", tc.edit, r, tc.want)
		}
	}
	weekSettled(t, engine)
	for _, s := range clu.sentScripts() {
		if strings.Contains(s, ":set(") {
			t.Errorf("sent %q", s)
		}
	}
	if got := clu.planWrites() + " " + mustExec(t, engine, `return `+weekText+`(WEEK:week())`); got != "0 "+sampleWeekText() {
		t.Errorf("after the refusals: %s", got)
	}
	// all 7 days with some empty: the empty ones are Min, on purpose
	edit := weekEdit(t, engine, 1, `w.sa = {}`)
	if r := widgetAction(t, engine, "plan", "w", "set", "nil", "{ valueJSON = '"+edit+"' }"); r["success"] != true {
		t.Fatalf("a whole week %v", r)
	}
	weekSettled(t, engine)
	if got := mustExec(t, engine, `return `+weekText+`(WEEK:week())`); got != strings.Replace(sampleWeekText(), "sa "+sampleWeekend, "sa", 1) {
		t.Errorf("an empty Saturday: %s", got)
	}
}

// A plan changed on the CLU after the read: the save answers 200 (it is checked in the
// background), nothing is written, the tile's values say why, and the next save is a conflict.
func TestWeekSchedulerSaveChangedOnCLU(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	readWeek(t, engine)
	mustExec(t, engine, weekDash)
	logs := captureLog(t)
	other := samplePlan()
	other[3][0] = 0
	clu.setPlan(planData(other, "+00:30"))
	edit := weekEdit(t, engine, 1, `w.mo[2].to = "09:00"; w.mo[3].from = "09:00"`)
	r := widgetAction(t, engine, "plan", "w", "set", "nil", "{ valueJSON = '"+edit+"' }")
	if r["success"] != true {
		t.Fatalf("set %v", r)
	}
	id := r["value"].(map[string]any)["write"]
	if id == nil {
		t.Fatalf("no write id in %v", r)
	}
	weekSettled(t, engine)
	v := schedulerValues(t, engine, "w", "")
	if wr, _ := v["write"].(map[string]any); wr == nil || wr["id"] != id || wr["ok"] != false || wr["why"] != "changed" || v["version"] != 2.0 {
		t.Errorf("values %v", v)
	}
	if got := clu.planWrites(); got != "0" {
		t.Errorf("written %s", got)
	}
	if l := logs.String(); !strings.Contains(l, "the plan changed on the CLU") || strings.Contains(l, "no answer") {
		t.Errorf("log:\n%s", l)
	}
	if r = widgetAction(t, engine, "plan", "w", "set", "nil", "{ valueJSON = '"+edit+"' }"); r["status"] != 409.0 || r["week"] == nil {
		t.Errorf("next save %v", r)
	}
	if got := clu.planWrites(); got != "0" {
		t.Errorf("written %s", got)
	}
}

// The check read before the write gets no answer: nothing is written, the values say "no
// answer", the log says so (not "changed"), and a save on the same version may go again.
func TestWeekSchedulerSaveNoAnswer(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	readWeek(t, engine)
	mustExec(t, engine, weekDash)
	logs := captureLog(t)
	mustExec(t, engine, `local orig = CLU212345678.executeAsync
		CLU212345678.executeAsync = function(self, s, done)
			if s == "SCH0001:get(0)" and not SILENT.done then SILENT.done = true return done(nil, "timeout") end
			return orig(self, s, done)
		end
		SILENT = {}`)
	edit := weekEdit(t, engine, 1, `w.mo[2].to = "09:00"; w.mo[3].from = "09:00"`)
	if r := widgetAction(t, engine, "plan", "w", "set", "nil", "{ valueJSON = '"+edit+"' }"); r["success"] != true {
		t.Fatalf("set %v", r)
	}
	weekSettled(t, engine)
	v := schedulerValues(t, engine, "w", "")
	if wr, _ := v["write"].(map[string]any); wr == nil || wr["ok"] != false || wr["why"] != "no answer" || v["version"] != 1.0 {
		t.Errorf("values %v", v)
	}
	if got := clu.planWrites(); got != "0" {
		t.Errorf("written %s", got)
	}
	if l := logs.String(); !strings.Contains(l, "no answer from the CLU, the edit is not written") || strings.Contains(l, "the plan changed on the CLU") {
		t.Errorf("log:\n%s", l)
	}
	// the plan did not change: the same save goes now
	r := widgetAction(t, engine, "plan", "w", "set", "nil", "{ valueJSON = '"+edit+"' }")
	weekSettled(t, engine)
	if wr, _ := schedulerValues(t, engine, "w", "")["write"].(map[string]any); r["success"] != true || clu.planWrites() != "1" || wr["ok"] != true {
		t.Errorf("again %v, writes %s, outcome %v", r, clu.planWrites(), wr)
	}
}

// A malformed Data is the tile's error, the rest of the dashboard works.
func TestWeekSchedulerWidgetMalformed(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	clu.setPlan("{1,2,3}")
	readWeek(t, engine)
	mustExec(t, engine, weekDash)
	v := schedulerValues(t, engine, "w", "")
	if msg, _ := v["error"].(string); !strings.Contains(msg, "the plan has 7 characters") {
		t.Errorf("values %v", v)
	}
	var wk map[string]any
	dashJSON(t, engine, `Dashboard.API.scheduleWeek("plan", "w", {})`, &wk)
	if msg, _ := wk["error"].(string); !strings.Contains(msg, "the plan has 7 characters") || wk["status"] != 404.0 {
		t.Errorf("week %v", wk)
	}
	if r := widgetAction(t, engine, "plan", "w", "set", "nil", `{ valueJSON = '{"version":1,"week":{}}' }`); r["status"] != 404.0 {
		t.Errorf("set on a malformed plan %v", r)
	}
}

// The imported page's SCHEDULER is this tile on the object.
func TestWeekSchedulerImportedWidget(t *testing.T) {
	engine, clu, _ := newWeekEngine(t)
	readWeek(t, engine)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	in := dashspec.Interface{ID: "if-1", Label: "Dom", Source: "myGrenton", Pages: []dashspec.Page{{ID: "9", Label: "Plan",
		Widgets: []dashspec.Widget{{Kind: dashspec.Scheduler, ID: "w60", Label: "Ogrzewanie",
			Read: &dashspec.Read{CLU: "CLU212345678", Object: "SCH0001", Feature: ip(0)}}}}}}
	mustExec(t, engine, dashspec.PageLua(in, in.Pages[0]))
	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("imported_9")`, &def)
	if w := def.widget("w60"); w == nil || w["type"] != "schedule" || w["step"] != 15.0 {
		t.Fatalf("imported widget %v", w)
	}
	var wk map[string]any
	dashJSON(t, engine, `Dashboard.API.scheduleWeek("imported_9", "w60", {})`, &wk)
	if wk["week"] == nil || wk["error"] != nil || wk["editable"] != false {
		t.Errorf("imported week %v", wk)
	}
	// read-only until the format is checked on a CLU: a save is refused, nothing written
	edit := weekEdit(t, engine, 1, `w.mo = {}`)
	if r := widgetAction(t, engine, "imported_9", "w60", "set", "nil", "{ valueJSON = '"+edit+"' }"); r["status"] != 403.0 || r["error"] != "readonly" {
		t.Errorf("save on the imported tile %v", r)
	}
	if r := widgetAction(t, engine, "imported_9", "w60", "stop", "nil", "{}"); r["status"] != 403.0 {
		t.Errorf("stop on the imported tile %v", r)
	}
	if got := clu.planWrites(); got != "0" {
		t.Errorf("written %s", got)
	}
}
