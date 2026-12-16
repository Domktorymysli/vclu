package lua

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/dashspec"
)

// The devices plugin's widget, as a module's type standing in for it: one region per action,
// add sends the rule the scene holds (a binding), the others rule 1.
const schedulerWidgetType = `
Draw.widget("devices.event_scheduler", {
	options = { scheduler = { type = "object" } },
	draw = function(s, o)
		s:size(100, 40)
		s:rect{ w = 10, h = 10, fill = "#fff", tap = { action = "add", arg = Draw.bind("draft"), label = "Dodaj" } }
		for i, a in ipairs({ "delete", "enable", "disable" }) do
			s:rect{ x = 10 * i, w = 10, h = 10, fill = "#fff", tap = { action = a, arg = 1, label = a } }
		end
		s:rect{ x = 50, w = 10, h = 10, fill = "#fff", tap = { action = "start", label = "Start" } }
		s:rect{ x = 60, w = 10, h = 10, fill = "#fff", tap = { action = "stop", label = "Stop" } }
	end,
	values = function(o) return { draft = "30 6 * * 1" } end,
	actions = { add = "user", delete = "user", enable = "user", disable = "user", start = "user", stop = "user" },
})`

// The imported page's widget acts on the scheduler: a tap sends the method and the list is
// read again; a refused rule is the tap's error, with nothing sent.
func TestEventSchedulerImportedWidget(t *testing.T) {
	engine, _, cmds := newSchedulerEngine(t)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	in := dashspec.Interface{ID: "if-1", Label: "Dom", Source: "myGrenton", Pages: []dashspec.Page{{ID: "9", Label: "Plan",
		Widgets: []dashspec.Widget{{Kind: dashspec.EventScheduler, ID: "w50", Label: "Harmonogram",
			Read: &dashspec.Read{CLU: "CLU212345678", Object: "SCH0001", Feature: ip(0)}}}}}}
	// without the devices plugin the page loads, the tile says why
	mustExec(t, engine, dashspec.PageLua(in, in.Pages[0]))
	if w := sceneWidget(t, engine, "imported_9", "w50"); !strings.Contains(fmt.Sprint(w["error"]), "is not available") {
		t.Errorf("without the plugin: %v", w)
	}
	mustExec(t, engine, schedulerWidgetType)
	mustExec(t, engine, dashspec.PageLua(in, in.Pages[0]))
	for _, tc := range []struct{ action, value, sent, rules string }{
		{"add", `"30 6 * * 1"`, `SCH0001:execute(2, "30 6 * * 1")`, `1:true:30 6 * * 1`},
		{"disable", "1", `SCH0001:execute(6, 1)`, `1:false:30 6 * * 1`},
		{"enable", "1", `SCH0001:execute(5, 1)`, `1:true:30 6 * * 1`},
		{"stop", "nil", `SCH0001:execute(1)`, `1:true:30 6 * * 1`},
		{"start", "nil", `SCH0001:execute(0)`, `1:true:30 6 * * 1`},
		{"delete", "1", `SCH0001:execute(3, 1)`, ``},
	} {
		if r := widgetAction(t, engine, "imported_9", "w50", tc.action, tc.value, "{}"); r["success"] != true {
			t.Errorf("%s: %v", tc.action, r)
		}
		settled(t, engine)
		if got := cmds.take(); got != tc.sent {
			t.Errorf("%s sent %q, want %q", tc.action, got, tc.sent)
		}
		if got := mustExec(t, engine, `return `+rulesText); got != tc.rules {
			t.Errorf("%s: rules %q, want %q", tc.action, got, tc.rules)
		}
	}
	// a rule the scheduler refuses: the reason, nothing sent
	mustExec(t, engine, `Draw.widget("devices.event_scheduler", { options = { scheduler = { type = "object" } },
		draw = function(s) s:size(10, 10) s:rect{ w = 10, h = 10, fill = "#fff", tap = { action = "add", arg = "30 6 * * 1-5", label = "Dodaj" } } end,
		actions = { add = "user", delete = "user", enable = "user", disable = "user", start = "user", stop = "user" } })`)
	mustExec(t, engine, dashspec.PageLua(in, in.Pages[0]))
	r := widgetAction(t, engine, "imported_9", "w50", "add", `"30 6 * * 1-5"`, "{}")
	if msg, _ := r["error"].(string); !strings.HasPrefix(msg, "day ranges (1-5) are not supported") {
		t.Errorf("refused rule: %v", r)
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent %q", got)
	}
}
