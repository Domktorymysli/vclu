package omproject

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/dashspec"
)

// A week scheduler (class 16) next to the thermostat of twoCLUs.
var weekSchedulerCLUs = strings.Replace(twoCLUs, `</peripheryList>
      <modulesList class="linked-list" id="70">`, `<HardwarePeripheryCLU id="63"><clu reference="20"/><name>tydzien</name><nameOnCLU>SCH0001</nameOnCLU><typeName>Scheduler</typeName><isRemoved>false</isRemoved></HardwarePeripheryCLU>
      </peripheryList>
      <modulesList class="linked-list" id="70">`, 1)

// SCHEDULER widgets: the object's plan as a call; myGrenton's real keys are not known yet, so
// the plan may also come as the object's state or the widget's state.
func weekWidget(id int, label, key, object string) string {
	call := `{"callType": "ATTRIBUTE", "cluId": "CLU221000002", "objectName": "` + object + `", "index": "0"}`
	if key == "state" {
		return `{"id": ` + strconv.Itoa(id) + `, "type": "SCHEDULER", "label": "` + label + `", "state": ` + call + `}`
	}
	return `{"id": ` + strconv.Itoa(id) + `, "type": "SCHEDULER", "label": "` + label + `", "object": {"` + key + `": ` + call + `}}`
}

func TestReadInterfaceWeekScheduler(t *testing.T) {
	widgets := strings.Join([]string{
		weekWidget(60, "Ogrzewanie", "data", "SCH0001"),
		weekWidget(61, "Thermostat", "data", "THE0001"),
		weekWidget(62, "Gone", "data", "SCH0009"),
		`{"id": 63, "type": "SCHEDULER", "label": "Empty"}`,
		weekWidget(64, "", "state", "SCH0001"),
	}, ",")
	p := interfaceProject(t, map[string]string{
		"system.xml":          weekSchedulerCLUs,
		"nodes/174/data.json": strings.Replace(schedulerPage, "%s", widgets, 1),
	})
	var page *dashspec.Page
	for i := range p.Interfaces {
		if p.Interfaces[i].Label == "Plan" {
			page = &p.Interfaces[i].Pages[0]
		}
	}
	if page == nil {
		t.Fatalf("no interface; warnings %q", p.Warnings)
	}
	w := byID(page.Widgets)
	if got := w["w60"]; got.Kind != dashspec.Scheduler || got.Label != "Ogrzewanie" || got.Read == nil ||
		got.Read.CLU != "CLU221000002" || got.Read.Object != "SCH0001" || *got.Read.Feature != 0 {
		t.Errorf("scheduler %+v", got)
	}
	if got := w["w64"]; got.Kind != dashspec.Scheduler || got.Label != "SCH0001" {
		t.Errorf("unlabelled %+v", got)
	}
	if len(page.Widgets) != 2 {
		t.Errorf("widgets %+v", page.Widgets)
	}
	left := strings.Join(page.LeftOut, "\n")
	for _, want := range []string{
		`SCHEDULER "Thermostat": data: CLU221000002.THE0001 is not a scheduler`,
		`SCHEDULER "Gone": data: CLU221000002.SCH0009 is not in the project`,
		`SCHEDULER "Empty": no scheduler object`,
	} {
		if !strings.Contains(left, want) {
			t.Errorf("left out has no %q:\n%s", want, left)
		}
	}
	if strings.Contains(left, "no vclu widget") || strings.Contains(left, "not supported") {
		t.Errorf("left out:\n%s", left)
	}
	// the page places the week tile on the scheduler, read-only until the format is checked on a CLU
	lua := dashspec.PageLua(p.Interfaces[0], *page)
	for _, want := range []string{
		`s:schedule("w60", "Ogrzewanie", _:get("CLU221000002.SCH0001"):readonly())`,
		"-- remove :readonly() after _:get(...) in its s:schedule line.",
	} {
		if !strings.Contains(lua, want) {
			t.Errorf("page has no %s:\n%s", want, lua)
		}
	}
	if _, does := dashspec.Describe(page.Widgets[0]); len(does) != 0 {
		t.Errorf("an imported scheduler does %q", does)
	}
	for _, c := range p.CLUs {
		if c.ID == "CLU221000002" && !strings.Contains(p.OMLua(c), `SCH0001 = OBJECT:new(16, "SCH0001")`) {
			t.Errorf("om.lua:\n%s", p.OMLua(c))
		}
	}
}
