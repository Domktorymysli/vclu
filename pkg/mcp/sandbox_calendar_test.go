package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// houseCalendarModule is what a production module builds; the house then changes it at runtime.
const houseCalendarModule = `
	datetime.setTimezone("Europe/Warsaw")
	Calendar.new('dom'):name('Dom'):icon('calendar'):editable():holidays('pl'):location(52.23, 21.01)
		:clock({ wait = false }):daylight({ from = 'sunrise+30m', to = 'sunset', fallback = { from = '07:00', to = '19:00' } })
		:event('bio', { title = 'Bio', every = 'tu', time = '06:30', duration = '30m', tags = { 'smieci' },
			notify = { send = function() end, token = 'notify-secret' } })
		:event('urlop', { title = 'Urlop', date = '2027-02-01..2027-02-05' })
		:schedule('taryfa', { default = 'droga', values = { 'droga', 'tania' }, colors = { tania = 'green' },
			{ every = 'workday', hours = '13:00-15:00', value = 'tania' } })
		:schedule('temp', { default = 19, values = { 19, 21 }, colors = { [21] = 'red' },
			{ every = { 'mo', 'tu', 'we', 'th', 'fr' }, hours = '06:00-08:00', value = 21 } }):editable()
		:build()
	local dom = Calendar.get('dom')
	dom:_check()
	StateContext.with({ origin = 'web', actor = 'user:actor-secret' }, function()
		dom:add({ id = 'dentysta', title = 'Dentysta', date = '2027-01-07', time = '09:00', duration = '1h' })
	end)
	dom:skip('bio', '2027-01-12')
	dom:pause('2027-01-19..2027-01-20', { tags = { 'smieci' } })
	dom:setWeek('temp', { mo = { { from = '05:00', to = '09:00', value = 21 } } })
`

// houseEngine is a production runtime with the calendar of houseCalendarModule.
func houseEngine(t *testing.T) *lua.LuaEngine {
	t.Helper()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(houseCalendarModule); err != nil {
		t.Fatal(err)
	}
	return engine
}

func liveSource(engine *lua.LuaEngine) func() (string, error) {
	return func() (string, error) { return engine.Execute(`return SandboxObjects.export()`) }
}

func runCalendarDraft(t *testing.T, se *SandboxEngine, draft string, sc SandboxScenario) *SandboxResult {
	t.Helper()
	ws := se.ws
	writeDraft(t, ws, "modules/probe.lua", draft)
	res, err := se.RunScenario([]string{"modules/probe.lua"}, sc)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// The export carries the definition and saved state, never a notify channel or who changed it.
func TestSandboxCalendars_ExportLeavesOutChannelsAndActors(t *testing.T) {
	out, err := houseEngine(t).Execute(`return SandboxObjects.export()`)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"notify-secret", "actor-secret", "notify"} {
		if strings.Contains(out, leak) {
			t.Errorf("export has %q: %s", leak, out)
		}
	}
	for _, want := range []string{`"dentysta"`, `"bio@2027-01-12"`, `"sunrise+30m"`, `"Urlop"`} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %s: %s", want, out)
		}
	}
}

// A week saved from a page keeps its actor on the house; the export leaves it out.
func TestSandboxCalendars_ExportLeavesOutTheActorOfASavedWeek(t *testing.T) {
	engine := houseEngine(t)
	if _, err := engine.Execute(`StateContext.with({ origin = 'web', actor = 'user:week-secret' }, function()
		Calendar.get('dom'):setWeek('temp', { tu = { { from = '06:00', to = '07:00', value = 21 } } })
	end)`); err != nil {
		t.Fatal(err)
	}
	out, err := engine.Execute(`return SandboxObjects.export()`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "week-secret") {
		t.Errorf("export has the actor of a saved week: %s", out)
	}
}

// A draft reads the house's calendar as on the house: events (also one added from a page),
// skips, pauses, saved weeks, location and holidays; on the scenario's clock.
func TestSandboxCalendars_DraftReadsTheHousesCalendar(t *testing.T) {
	se, _, _ := newTestSandbox(t)
	se.SetObjectSource(liveSource(houseEngine(t)))
	at, _ := time.Parse(time.RFC3339, "2027-01-05T06:15:00+01:00") // a Tuesday
	res := runCalendarDraft(t, se, `
		local dom = Calendar.get('dom')
		if not dom then error("no copy of the house's calendar") end
		if dom.name ~= 'Dom' or dom.icon ~= 'calendar' or not dom.editable then error("definition") end
		local today = dom:today()
		if #today ~= 1 or today[1].id ~= 'bio' then error("today " .. JSON:encode(today)) end
		local jan = {}
		for _, e in ipairs(dom:between('2027-01-06', '2027-01-20', { skipped = true })) do
			jan[#jan + 1] = e.id .. ' ' .. e.date .. (e.skipped and ' skipped' or '') .. (e.paused and ' paused' or '')
		end
		local got = table.concat(jan, ', ')
		if got ~= 'dentysta 2027-01-07, bio 2027-01-12 skipped, bio 2027-01-19 paused' then error("between " .. got) end
		if dom:isWorkday('2027-01-06') then error("Epiphany is a holiday") end
		if not dom:sun('2027-01-05').sunrise then error("no location") end
		local wk = dom:week('temp')
		if not wk.edited or wk.week.mo[1].from ~= '05:00' or wk.version ~= 1 then error("saved week " .. JSON:encode(wk)) end
		if dom:color('temp', 21) ~= 'red' or dom:color('taryfa', 'tania') ~= 'green' then error("colors") end
		if dom:value('temp') ~= 19 then error("the saved week, not the code, at 06:15 on a Tuesday: " .. tostring(dom:value('temp'))) end
		if dom:isReady() ~= true then error("the house's calendar is ready") end
		if #Calendar.list() ~= 1 then error("list") end
		local fired = { n = 0 }
		dom:on('start', 'bio', function() fired.n = fired.n + 1 end)
		EventBus:getShared():setTimeout(function() print('BIO ' .. fired.n) end, 2 * 3600 * 1000)
	`, SandboxScenario{At: at, Steps: []SandboxStep{{Advance: ptrFloat(3 * 3600)}}})
	requireSuccess(t, res)
	if logs := logsOf(res); !strings.Contains(logs, "BIO 1") {
		t.Errorf("bio did not start on the virtual clock: %s", logs)
	}
}

// A draft's change to a copy stays in the sandbox and is listed; the house keeps its calendar.
func TestSandboxCalendars_ChangesStayInTheSandbox(t *testing.T) {
	engine := houseEngine(t)
	se, _, _ := newTestSandbox(t)
	se.SetObjectSource(liveSource(engine))
	res := runCalendarDraft(t, se, `
		local dom = Calendar.get('dom')
		local id = dom:add({ title = 'Nowe', date = '2027-03-01' })
		dom:setWeek('temp', { tu = { { from = '06:00', to = '07:00', value = 21 } } })
		dom:resume()
		if dom:week('temp').version ~= 2 then error("the sandbox keeps the change") end
		if #dom:between('2027-03-01', '2027-03-01') ~= 1 then error("the added event is there in the sandbox") end
	`, SandboxScenario{Steps: []SandboxStep{{Advance: ptrFloat(5)}}})
	requireSuccess(t, res)
	var types []string
	for _, c := range res.BlockedCalls {
		types = append(types, c.Type)
	}
	if got := strings.Join(types, ","); got != "calendar:dom:add,calendar:dom:setWeek,calendar:dom:resume" {
		t.Errorf("blocked_calls = %s", got)
	}
	if jsonText(res.BlockedCalls[0].Args) != `{"arg1":{"date":"2027-03-01","title":"Nowe"}}` {
		t.Errorf("add args = %s", jsonText(res.BlockedCalls[0].Args))
	}
	if !strings.Contains(logsOf(res), "calendar dom is a copy of the house's") {
		t.Errorf("no warning: %s", logsOf(res))
	}
	got, err := engine.Execute(`local dom = Calendar.get('dom')
		return dom:week('temp').version .. ' ' .. #dom:between('2027-03-01', '2027-03-01') .. ' ' .. #dom:paused()`)
	if err != nil || got != "1 0 1" {
		t.Errorf("the house's calendar changed: %q %v", got, err)
	}
}

// A reload step rebuilds the copies with what the draft changed, as the house keeps it.
func TestSandboxCalendars_ReloadKeepsTheDraftsChange(t *testing.T) {
	se, _, _ := newTestSandbox(t)
	se.SetObjectSource(liveSource(houseEngine(t)))
	reload := true
	res := runCalendarDraft(t, se, `
		local dom = Calendar.get('dom')
		print('MARCH ' .. #dom:between('2027-03-01', '2027-03-01'))
		if #dom:between('2027-03-01', '2027-03-01') == 0 then dom:add({ title = 'Nowe', date = '2027-03-01' }) end
	`, SandboxScenario{Steps: []SandboxStep{{Reload: &reload}}})
	requireSuccess(t, res)
	if logs := logsOf(res); !strings.Contains(logs, "MARCH 0") || !strings.Contains(logs, "MARCH 1") {
		t.Errorf("the added event is not kept over a reload: %s", logs)
	}
	if len(res.BlockedCalls) != 1 {
		t.Errorf("blocked_calls = %+v", res.BlockedCalls)
	}
}

// A draft that builds the same id replaces the copy without the "built again" warning, and gets
// the saved state as the module does after a promote.
func TestSandboxCalendars_DraftReplacesTheCopy(t *testing.T) {
	se, _, _ := newTestSandbox(t)
	se.SetObjectSource(liveSource(houseEngine(t)))
	res := runCalendarDraft(t, se, `
		local copy = Calendar.get('dom')
		local dom = Calendar.new('dom'):editable():holidays('pl')
			:event('bio', { title = 'Bio nowe', every = 'we', time = '07:00' }):build()
		if Calendar.get('dom') ~= dom or #Calendar.list() ~= 1 then error("the draft's calendar replaces the copy") end
		if #dom:between('2027-01-07', '2027-01-07') ~= 1 then error("saved user event kept") end
		dom:add({ title = 'Mine', date = '2027-03-01' })
		copy:add({ title = 'Old', date = '2027-03-02' })
	`, SandboxScenario{})
	requireSuccess(t, res)
	if strings.Contains(logsOf(res), "built again") {
		t.Errorf("replacing a copy warned: %s", logsOf(res))
	}
	// only the stopped copy's change is listed: the draft's own calendar is the draft's
	if len(res.BlockedCalls) != 1 || res.BlockedCalls[0].Type != "calendar:dom:add" {
		t.Errorf("blocked_calls = %+v", res.BlockedCalls)
	}
}

// Without a live runtime the test says the calendars are not there, instead of a bare nil.
func TestSandboxCalendars_NoLiveRuntime(t *testing.T) {
	se, _, _ := newTestSandbox(t)
	res := runCalendarDraft(t, se, `
		if Calendar.get('dom') ~= nil then error("no calendar without the house") end
	`, SandboxScenario{})
	requireSuccess(t, res)
	if !strings.Contains(logsOf(res), "Calendar.get('dom'): no live runtime, the house's calendars are not available") {
		t.Errorf("no warning: %s", logsOf(res))
	}

	se.SetObjectSource(houseSource(`{"calendars": {}}`))
	res = runCalendarDraft(t, se, `if Calendar.get('dom') ~= nil then error("none on the house") end`, SandboxScenario{})
	requireSuccess(t, res)
	if !strings.Contains(logsOf(res), "the house has no calendar dom either") {
		t.Errorf("no warning: %s", logsOf(res))
	}
}

// A calendar the sandbox cannot rebuild is a warning; the other calendars and objects stay.
func TestSandboxCalendars_BadCopyIsAWarning(t *testing.T) {
	se, _, _ := newTestSandbox(t)
	se.SetObjectSource(houseSource(`{"calendars": [
		{"id": "zly", "events": [{"id": "x", "opts": {"every": "nope"}}]},
		{"id": "../etc", "events": []},
		{"id": "ok", "events": [{"id": "e", "opts": {"date": "2027-01-01"}}], "state": {"events": {}}}]}`))
	res := runCalendarDraft(t, se, `
		if Calendar.get('zly') ~= nil or Calendar.get('../etc') ~= nil then error("bad copies") end
		if not Calendar.get('ok') then error("the good one is copied") end
	`, SandboxScenario{})
	requireSuccess(t, res)
	if !strings.Contains(logsOf(res), "calendar zly of the house not copied") {
		t.Errorf("no warning: %s", logsOf(res))
	}
}

func ptrFloat(f float64) *float64 { return &f }
