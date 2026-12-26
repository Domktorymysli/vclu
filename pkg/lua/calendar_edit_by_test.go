package lua

import (
	"strconv"
	"strings"
	"testing"
)

// #298: e.by of a calendar's edit event names who made the change; e.origin and e.actor stay.
func TestCalendarEditBy(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Call("Cloud._presence", `[{"user":"cloud:12","name":"Anna","state":"home","since":1},{"user":"cloud:5","state":"away","since":1}]`); err != nil {
		t.Fatal(err)
	}
	luaOK(t, engine, `
		dom = Calendar.new('dom'):editable():clock({ wait = false }):build()
		Dashboard.new('kuchnia'):name('Kuchnia'):section('S', 'calendar'):calendar('c', 'Dom', dom):build()
		Dashboard.new('bez'):section('S', 'calendar'):calendar('c', 'Dom', dom):build()
		edits = {}
		dom:on('edit', function(e)
			edits[#edits + 1] = tostring(e.by) .. ' ' .. tostring(e.origin) .. ' ' .. tostring(e.actor)
		end)`)

	add := `dom:add({ title = 'Dentysta', date = '2026-12-03' })`
	run := func(origin, actor string) {
		t.Helper()
		if _, err := engine.ExecuteAs(origin, actor, "", add); err != nil {
			t.Fatal(err)
		}
	}
	run("remote", "cloud:12")       // shares presence
	run("remote", "app:3@cloud:12") // a cloud app acting for them: their name, not the app's
	run("remote", "cloud:99")       // does not share it: nil, never the id
	run("remote", "cloud:5")        // shares it without a name
	run("web", "user:admin")        // the web panel
	run("web", "dashboard:kuchnia")
	run("web", "dashboard:bez") // a dashboard without :name() gives its id
	mustExec(t, engine, add)    // the module's own change
	// a callback bound to a cloud request keeps the name
	if _, err := engine.ExecuteAs("remote", "cloud:12", "", `later = StateContext.bind(function() `+add+` end)`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `later()`)
	// a name the entry point gives (the members list) wins over presence
	if _, err := engine.ExecuteWith(StateCause{Origin: "remote", Actor: "cloud:12", Name: "Ania"}, add); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"Anna remote cloud:12",
		"Anna remote app:3@cloud:12",
		"nil remote cloud:99",
		"nil remote cloud:5",
		"panel web user:admin",
		"Kuchnia web dashboard:kuchnia",
		"bez web dashboard:bez",
		"nil lua nil",
		"Anna remote cloud:12",
		"Ania remote cloud:12",
	}
	for i, w := range want {
		got := mustExec(t, engine, `return edits[`+strconv.Itoa(i+1)+`] or 'none'`)
		if got != w {
			t.Errorf("edit %d: got %q, want %q", i+1, got, w)
		}
	}
	if n := mustExec(t, engine, `return #edits`); n != strconv.Itoa(len(want)) {
		t.Errorf("%s edits, want %d", n, len(want))
	}
}

// An event from the cloud that cannot be added is a warning and a "failed" answer, not an error.
func TestCalendarRemoteAddFailureWarns(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	got := mustExec(t, engine, `
		local dom = Calendar.new('dom'):editable():remote():clock({ wait = false }):build()
		dom.add = function() error('disk full') end
		local warned = {}
		local logger = Logger:getShared()
		local warn = logger.warn
		logger.warn = function(self, msg, ...) warned[#warned + 1] = msg; return warn(self, msg, ...) end
		local ok, res = pcall(Calendar._callRemote, 'calendar/dom', 'add',
			JSON.encode({ title = 'Dentysta', date = dom:day().date }), true, '[]', 'owner')
		logger.warn = warn
		return tostring(ok) .. ' ' .. tostring(res) .. ' | ' .. table.concat(warned, ';')`)
	if !strings.HasPrefix(got, "true ") || !strings.Contains(got, `"code":"failed"`) {
		t.Fatalf("remote add failure: %s", got)
	}
	if !strings.Contains(got, "[CALENDAR] dom: an event from the cloud not added") {
		t.Errorf("want a warning naming the calendar: %s", got)
	}
}
