package omproject

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/dashspec"
)

// An event scheduler (class 43) next to the thermostat of twoCLUs.
var schedulerCLUs = strings.Replace(twoCLUs, `</peripheryList>
      <modulesList class="linked-list" id="70">`, `<HardwarePeripheryCLU id="62"><clu reference="20"/><name>harmonogram</name><nameOnCLU>SCH0001</nameOnCLU><typeName>EventScheduler</typeName><isRemoved>false</isRemoved></HardwarePeripheryCLU>
      </peripheryList>
      <modulesList class="linked-list" id="70">`, 1)

// EVENT_SCHEDULER widgets as myGrenton writes them: the object's features and methods as calls.
func schedulerWidget(id int, label, object string) string {
	call := func(kind, index, value string) string {
		return `{"callType": "` + kind + `", "cluId": "CLU221000002", "objectName": "` + object + `", "index": "` + index + `"` + value + `}`
	}
	return `{"id": ` + strconv.Itoa(id) + `, "type": "EVENT_SCHEDULER", "label": "` + label + `", "icon": "scheduler", "object": {
		"ruleList": ` + call("ATTRIBUTE", "0", "") + `, "currentRule": ` + call("ATTRIBUTE", "1", "") + `,
		"nextRule": ` + call("ATTRIBUTE", "2", "") + `, "state": ` + call("ATTRIBUTE", "5", "") + `,
		"start": ` + call("METHOD", "0", `, "value": ""`) + `, "addRule": ` + call("METHOD", "2", `, "value": "$value$"`) + `}}`
}

const schedulerPage = `{"id": "0a1b2c3d-0000-4000-8000-0000000000aa", "label": "Plan", "pages": [
	{"id": 1700000000009, "label": "Plan", "widgets": [%s]}]}`

func TestReadInterfaceEventScheduler(t *testing.T) {
	widgets := strings.Join([]string{
		schedulerWidget(50, "Harmonogram", "SCH0001"),
		schedulerWidget(51, "Thermostat", "THE0001"),
		schedulerWidget(52, "Gone", "SCH0009"),
		`{"id": 53, "type": "EVENT_SCHEDULER", "label": "Empty"}`,
		schedulerWidget(54, "", "SCH0001"),
	}, ",")
	p := interfaceProject(t, map[string]string{
		"system.xml":          schedulerCLUs,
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
	if got := w["w50"]; got.Kind != dashspec.EventScheduler || got.Label != "Harmonogram" || got.Read == nil ||
		got.Read.CLU != "CLU221000002" || got.Read.Object != "SCH0001" || *got.Read.Feature != 0 {
		t.Errorf("scheduler %+v", got)
	}
	// no label: the object's id
	if got := w["w54"]; got.Kind != dashspec.EventScheduler || got.Label != "SCH0001" {
		t.Errorf("unlabelled %+v", got)
	}
	if len(page.Widgets) != 2 {
		t.Errorf("widgets %+v", page.Widgets)
	}
	left := strings.Join(page.LeftOut, "\n")
	for _, want := range []string{
		`EVENT_SCHEDULER "Thermostat": ruleList: CLU221000002.THE0001 is not an event scheduler`,
		`EVENT_SCHEDULER "Gone": ruleList: CLU221000002.SCH0009 is not in the project`,
		`EVENT_SCHEDULER "Empty": no event scheduler object`,
	} {
		if !strings.Contains(left, want) {
			t.Errorf("left out has no %q:\n%s", want, left)
		}
	}
	if strings.Contains(left, "not supported") {
		t.Errorf("not supported:\n%s", left)
	}
	// the page places the devices plugin's widget on the scheduler, its actions on the object
	lua := dashspec.PageLua(p.Interfaces[0], *page)
	for _, want := range []string{
		`local sch = _:get("CLU221000002.SCH0001")`,
		`s:widget("devices.event_scheduler", "w50", "Harmonogram", { scheduler = sch }`,
		`add = function(rule) done(sch:addRule(rule)) end`,
	} {
		if !strings.Contains(lua, want) {
			t.Errorf("page has no %s:\n%s", want, lua)
		}
	}
	// om.lua declares the scheduler for the proxies
	for _, c := range p.CLUs {
		if c.ID == "CLU221000002" && !strings.Contains(p.OMLua(c), `SCH0001 = OBJECT:new(43, "SCH0001")`) {
			t.Errorf("om.lua:\n%s", p.OMLua(c))
		}
	}
}
