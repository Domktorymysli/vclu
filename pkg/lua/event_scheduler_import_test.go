package lua

import (
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/dashspec"
)

// The imported page's tile is the native event scheduler widget on the object: each action
// sends its method and the list is read again; a refused rule is the reason, nothing sent.
func TestEventSchedulerImportedWidget(t *testing.T) {
	engine, _, cmds := newSchedulerEngine(t)
	mustExec(t, engine, `_dashboards = {}; _dashboardOrder = {}`)
	in := dashspec.Interface{ID: "if-1", Label: "Dom", Source: "myGrenton", Pages: []dashspec.Page{{ID: "9", Label: "Plan",
		Widgets: []dashspec.Widget{{Kind: dashspec.EventScheduler, ID: "w50", Label: "Harmonogram",
			Read: &dashspec.Read{CLU: "CLU212345678", Object: "SCH0001", Feature: ip(0)}}}}}}
	mustExec(t, engine, dashspec.PageLua(in, in.Pages[0]))
	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("imported_9")`, &def)
	if w := def.widget("w50"); w == nil || w["type"] != "event_scheduler" {
		t.Fatalf("imported widget %v", w)
	}
	for _, tc := range []struct{ action, value, sent, rules string }{
		{"add", `{ hour = 6, minute = 30, days = { 0 } }`, `SCH0001:execute(2, "30 6 * * 0")`, `1:true:30 6 * * 0`},
		{"disable", `{ id = 1 }`, `SCH0001:execute(6, 1)`, `1:false:30 6 * * 0`},
		{"enable", `{ id = 1 }`, `SCH0001:execute(5, 1)`, `1:true:30 6 * * 0`},
		{"stop", "nil", `SCH0001:execute(1)`, `1:true:30 6 * * 0`},
		{"start", "nil", `SCH0001:execute(0)`, `1:true:30 6 * * 0`},
		{"delete", `{ id = 1 }`, `SCH0001:execute(3, 1)`, ``},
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
	r := widgetAction(t, engine, "imported_9", "w50", "add", `{ hour = 24, minute = 0 }`, "{}")
	if msg, _ := r["error"].(string); !strings.HasPrefix(msg, "hour is 0-23") || r["status"] != 400.0 {
		t.Errorf("refused rule: %v", r)
	}
	if got := cmds.take(); got != "" {
		t.Errorf("sent %q", got)
	}
}
