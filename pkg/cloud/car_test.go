package cloud

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
)

// Car dashboards (#468): hello offers car; car and items go only when welcome enables it, on a
// PIN dashboard too, with pin: true (#510).
func TestCarDashboardsOnlyWhenEnabled(t *testing.T) {
	items := []proto.CarItem{{ID: "gate", Name: "Brama", Type: "gate", Close: true}}
	list := func() []proto.DashboardInfo {
		return []proto.DashboardInfo{
			{ID: "auto", Name: "Auto", Roles: []string{}, Car: true, Items: slices.Clone(items)},
			{ID: "alarm", Name: "Alarm", Roles: []string{}, Pin: true, Car: true, Items: slices.Clone(items)},
			{ID: "home", Name: "Dom", Roles: []string{}},
		}
	}
	for _, enabled := range []bool{true, false} {
		f := newFakeCloud(t)
		if !enabled {
			f.enable = func(caps []string) []string {
				return slices.DeleteFunc(slices.Clone(caps), func(c string) bool { return c == proto.CapCar })
			}
		}
		c, _ := newTestClient(t, f)
		c.opts.Dashboards = list
		c.opts.Tunnel = http.NotFoundHandler()
		if _, err := c.Pair(context.Background()); err != nil {
			t.Fatal(err)
		}
		f.decide("approve")
		conn := f.nextConn(t)
		if !slices.Contains(conn.hello.Caps, proto.CapCar) {
			t.Errorf("hello caps %v, want %s", conn.hello.Caps, proto.CapCar)
		}
		m := conn.read(t, proto.TypeDashboards)
		var d proto.Dashboards
		if err := m.Decode(&d); err != nil || len(d.Dashboards) != 3 {
			t.Fatalf("dashboards %+v %v", d, err)
		}
		auto, alarm := d.Dashboards[0], d.Dashboards[1]
		if enabled && (!auto.Car || len(auto.Items) != 1 || auto.Items[0] != items[0]) {
			t.Errorf("enabled: auto %+v", auto)
		}
		if !enabled && (auto.Car || auto.Items != nil) {
			t.Errorf("not enabled: auto %+v", auto)
		}
		if !alarm.Pin || alarm.Car != enabled || (enabled && len(alarm.Items) != 1) || (!enabled && alarm.Items != nil) {
			t.Errorf("enabled %v: a PIN car dashboard %+v", enabled, alarm)
		}
	}
}

// The JSON names are the cloud's: a missing boolean is false and left out.
func TestCarItemJSON(t *testing.T) {
	b, err := json.Marshal(proto.DashboardInfo{ID: "auto", Name: "Auto", Roles: []string{"owner"}, Car: true,
		Items: []proto.CarItem{{ID: "garage", Name: "Garaż", Icon: "door-closed", Type: "gate", Close: true, Stop: true},
			{ID: "porch", Name: "Światło", Type: "toggle", Readonly: true, Confirm: true}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"auto","name":"Auto","roles":["owner"],"car":true,"items":[` +
		`{"id":"garage","name":"Garaż","icon":"door-closed","type":"gate","close":true,"stop":true},` +
		`{"id":"porch","name":"Światło","type":"toggle","confirm":true,"readonly":true}]}`
	if strings.TrimSpace(string(b)) != want {
		t.Errorf("JSON\n %s\nwant\n %s", b, want)
	}
	if b, _ := json.Marshal(proto.DashboardInfo{ID: "home", Name: "Dom", Roles: []string{}}); strings.Contains(string(b), "car") || strings.Contains(string(b), "items") {
		t.Errorf("an ordinary dashboard: %s", b)
	}
}
