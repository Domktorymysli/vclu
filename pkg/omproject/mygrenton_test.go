package omproject

import (
	"os"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/dashspec"
)

func interfaceProject(t *testing.T, extra map[string]string) *Project {
	t.Helper()
	data, err := os.ReadFile("testdata/mygrenton.json")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"system.xml":             twoCLUs,
		"properties.xml":         properties,
		"scripts/Home/setup.lua": "",
		"nodes/173/data.json":    string(data),
		"nodes/173/other.json":   "{}",
	}
	for k, v := range extra {
		files[k] = v
	}
	p, err := Read(projectZip(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func byID(ws []dashspec.Widget) map[string]dashspec.Widget {
	m := map[string]dashspec.Widget{}
	for _, w := range ws {
		m[w.ID] = w
	}
	return m
}

func TestReadInterface(t *testing.T) {
	p := interfaceProject(t, nil)
	if len(p.Interfaces) != 1 {
		t.Fatalf("%d interfaces, warnings %q", len(p.Interfaces), p.Warnings)
	}
	in := p.Interfaces[0]
	if in.ID != "0a1b2c3d-0000-4000-8000-000000000001" || in.Label != `Home "panel"` || in.Source != "myGrenton" || len(in.Pages) != 3 {
		t.Fatalf("%+v", in)
	}
	hall, climate := in.Pages[0], in.Pages[1]
	if hall.ID != "1700000000001" || len(hall.Widgets) != 11 || len(hall.LeftOut) != 0 {
		t.Errorf("hall: %d widgets, left out %q", len(hall.Widgets), hall.LeftOut)
	}
	h := byID(hall.Widgets)
	if hall.Widgets[0].Kind != dashspec.Group || hall.Widgets[0].Label != "Lights" {
		t.Errorf("header %+v", hall.Widgets[0])
	}
	if w := h["w2"]; w.Kind != dashspec.Toggle || *w.Read.Feature != 0 || w.Read.Object != "DOU0001" ||
		w.On.Op != dashspec.SetFeature || w.On.Value != 1.0 || w.Off.Value != 0.0 {
		t.Errorf("toggle %+v", w)
	}
	if w := h["w4"]; w.Kind != dashspec.Status || w.Read.Variable != "setpoint" || *w.Decimals != 1 || w.Unit != "°C" {
		t.Errorf("variable %+v", w)
	}
	if w := h["w6"]; w.OnText != "Open" || w.OffText != "Closed" || h["w6_click"].Do.Op != dashspec.Execute || h["w6_click"].Do.Value != 3000.0 {
		t.Errorf("contact %+v %+v", w, h["w6_click"])
	}
	if w := h["w7"]; w.Kind != dashspec.Button || w.Do.Script != "setup" || len(w.Do.Args) != 2 || w.Do.Args[0] != "evening" || w.Do.Args[1] != 2.0 {
		t.Errorf("scene %+v", w.Do)
	}
	if a := h["w8_1"].Do.Args; len(a) != 2 || a[1] != -1.0 || h["w8_2"].Label != "Down" || len(h["w8_2"].Do.Args) != 0 {
		t.Errorf("double %+v %+v", h["w8_1"], h["w8_2"])
	}
	if w := h["w9"]; w.Kind != dashspec.Slider || !w.Set.Input || *w.Min != 0 || *w.Max != 100 {
		t.Errorf("slider %+v", w)
	}

	c := byID(climate.Widgets)
	if w := c["w20"]; w.Kind != dashspec.Thermostat || *w.Current.Feature != 14 || !w.Set.Input || w.State == nil || *w.Max != 30 {
		t.Errorf("thermostat %+v", w)
	}
	// numbers where OM writes strings; with only actionOn no toggle: its state and a button
	if w := c["w28"]; w.Kind != dashspec.Status || *w.Read.Feature != 0 {
		t.Errorf("numbers %+v", w)
	}
	if w := c["w28_click"]; w.Kind != dashspec.Button || w.Do.Value != 1.0 {
		t.Errorf("numbers' action %+v", w)
	}
	// a second widget with the same id gets one of its own; a read of the CLU itself is kept
	if w := c["w28_2"]; w.Read == nil || w.Read.Object != "" || *w.Read.Feature != 9 {
		t.Errorf("same id %+v", w)
	}
	if w := c["w27"]; w.Label != "\"); os.exit(1) --]] \\ \x01" {
		t.Errorf("label %q", w.Label)
	}
	if len(climate.Widgets) != 5 {
		t.Errorf("climate: %d widgets %+v", len(climate.Widgets), climate.Widgets)
	}
	left := strings.Join(climate.LeftOut, "\n")
	for _, want := range []string{
		`THERMOSTAT "Heating": mode and schedule are not shown`,
		`SCHEDULER "Week": state: CLU221000002.THE0001 is not a scheduler`,
		`CLU221000002.DOU0009 is not in the project`,
		`script setup: arguments "1); os.exit(1" are not numbers and plain strings`,
		`user feature "x;os.exit(1)" is no Lua name`,
		`is no object ID`,
		`commands to the CLU itself are left out`,
		`script nosuch is not on CLU221000002`,
		`GAUGE_3D "Future": widget type not supported`,
	} {
		if !strings.Contains(left, want) {
			t.Errorf("left out has no %q:\n%s", want, left)
		}
	}
	// every widget kept is one the generator writes
	for _, pg := range in.Pages {
		for _, w := range pg.Widgets {
			if err := w.Check(); err != nil {
				t.Errorf("%s: %v", w.ID, err)
			}
		}
	}
}

func TestScriptArgs(t *testing.T) {
	for in, want := range map[string]int{`1,-1`: 2, `"on","2"`: 2, ` 1 , "a b" `: 2, ``: 0, `0.5`: 1} {
		if a, err := scriptArgs(in); err != nil || len(a) != want {
			t.Errorf("%q: %v %v", in, a, err)
		}
	}
	for _, in := range []string{`1,`, `x`, `"a\"b"`, `"a",os.exit(1)`, `1 2`, `"a"..b`, "\"a\nb\"", `{}`, "1" + strings.Repeat("0", 400)} {
		if a, err := scriptArgs(in); err == nil {
			t.Errorf("%q taken: %v", in, a)
		}
	}
}

// An interface or a page id seen before is left out: they name files and dashboards.
func TestReadInterfaceIDsOnce(t *testing.T) {
	data, _ := os.ReadFile("testdata/mygrenton.json")
	p := interfaceProject(t, map[string]string{"nodes/174/data.json": strings.Replace(string(data), "0a1b2c3d", "0A1B2C3D", 1)})
	w := strings.Join(p.Warnings, "\n")
	if len(p.Interfaces) != 1 || !strings.Contains(w, "is used twice, left out the second time") {
		t.Errorf("%d interfaces, warnings %q", len(p.Interfaces), w)
	}
	p = interfaceProject(t, map[string]string{"nodes/174/data.json": strings.Replace(string(data), "0a1b2c3d", "ffffffff", 1)})
	if len(p.Interfaces) != 2 || len(p.Interfaces[1].Pages) != 0 || !strings.Contains(strings.Join(p.Warnings, "\n"), "one already used") {
		t.Errorf("%+v %q", p.Interfaces, p.Warnings)
	}
}

func TestReadInterfaceNoInterface(t *testing.T) {
	p, err := Read(projectZip(t, map[string]string{"system.xml": twoCLUs, "nodes/1/data.json": `{"id":"../x","pages":[]}`}))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Interfaces) != 0 || !strings.Contains(strings.Join(p.Warnings, "\n"), `interface id "../x" is no id`) {
		t.Errorf("%+v %q", p.Interfaces, p.Warnings)
	}
}

// Dimmers, LEDs and roller shutters become toggles, sliders and buttons; units read as OM writes them.
func TestReadInterfaceDimmersAndShutters(t *testing.T) {
	p := interfaceProject(t, nil)
	pg := p.Interfaces[0].Pages[2]
	h := byID(pg.Widgets)
	kinds := map[string]string{}
	for _, w := range pg.Widgets {
		kinds[w.ID] = w.Kind
	}
	want := map[string]string{
		"w40": dashspec.Toggle, "w40_level": dashspec.Slider,
		"w41": dashspec.Toggle, "w41_brightness": dashspec.Slider, "w41_hue": dashspec.Slider, "w41_saturation": dashspec.Slider,
		"w42": dashspec.Button, "w42_position": dashspec.Status,
		"w43": dashspec.Button, "w43_up": dashspec.Button, "w43_down": dashspec.Button, "w43_position": dashspec.Slider, "w43_slats": dashspec.Slider,
		"w44": dashspec.Toggle, "w44_level": dashspec.Slider,
		// one action only: a button, the level shows the value
		"w46": dashspec.Button, "w46_level": dashspec.Status,
	}
	if len(kinds) != len(want) {
		t.Errorf("widgets %v", kinds)
	}
	for id, k := range want {
		if kinds[id] != k {
			t.Errorf("%s is %q, want %q", id, kinds[id], k)
		}
	}
	// 0-1 in %, as OM writes a dimmer's level: a slider of 0-100 that sends 0-1
	if w := h["w40_level"]; w.Label != "Lamp" || *w.Min != 0 || *w.Max != 100 || !w.Percent || w.Unit != "%" || !w.Set.Input || w.Set.Op != dashspec.Execute {
		t.Errorf("dimmer level %+v", w)
	}
	if w := h["w41_brightness"]; *w.Max != 100 || !w.Percent {
		t.Errorf("brightness %+v", w)
	}
	if w := h["w41_hue"]; w.Percent || *w.Max != 360 || w.Unit != "°" {
		t.Errorf("hue %+v", w)
	}
	if w := h["w43_position"]; w.Percent || *w.Max != 100 {
		t.Errorf("position %+v", w)
	}
	// DIMMER_V2 as Object Manager 1.8 writes it: one object, set by feature
	if w := h["w44"]; w.Kind != dashspec.Toggle || w.On.Op != dashspec.SetFeature || w.On.Value != 1.0 || w.Off.Value != 0.0 {
		t.Errorf("dimmer v2 %+v", w)
	}
	if w := h["w44_level"]; w.Label != "Hall" || !w.Percent || *w.Max != 100 || w.Set.Op != dashspec.SetFeature || !w.Set.Input || *w.Read.Feature != 0 {
		t.Errorf("dimmer v2 level %+v", w)
	}
	if w := h["w41_hue"]; w.Label != "Strip (hue)" || *w.Max != 360 || w.Set.Index != 10 {
		t.Errorf("hue %+v", w)
	}
	if w := h["w46"]; w.Label != "Stairs (off)" || w.Do.Index != 1 {
		t.Errorf("off only %+v", w)
	}
	if w := h["w43_up"]; w.Label != "Terrace ▲" || w.Do.Index != 3 {
		t.Errorf("up %+v", w)
	}
	if len(pg.LeftOut) != 1 || !strings.Contains(pg.LeftOut[0], "LED_CCT") {
		t.Errorf("left out %q", pg.LeftOut)
	}
	if w := byID(p.Interfaces[0].Pages[0].Widgets)["w9"]; w.Unit != "%" {
		t.Errorf("PERCENT reads as %q", w.Unit)
	}
}

// A GATE Alarm's objects only on a GATE Alarm: on another CLU their features are not
// guarded (the panel's passwords), so a widget reading one is left out.
func TestReadInterfaceAlarmObjectOnlyOnGateAlarm(t *testing.T) {
	page := `{"id":"if-1","label":"Home","pages":[{"id":1,"label":"Alarm","widgets":[
		{"id":1,"type":"VALUE_V2","label":"Zone","value":{"callType":"ATTRIBUTE","cluId":"CLU511000001","objectName":"SAT0001","index":"4"}}]}]}`
	for _, tc := range []struct {
		name, hw string
		kept     bool
	}{{"GATE Alarm", "00000012", true}, {"another GATE", "00000013", false}} {
		sys := strings.Replace(twoCLUs, "<hardwareType>00000012</hardwareType>", "<hardwareType>"+tc.hw+"</hardwareType>", 1)
		p, err := Read(projectZip(t, map[string]string{"system.xml": sys, "properties.xml": properties, "nodes/1/data.json": page}))
		if err != nil {
			t.Fatal(err)
		}
		pg := p.Interfaces[0].Pages[0]
		if kept := len(pg.Widgets) == 1; kept != tc.kept {
			t.Errorf("%s: widgets %+v left out %q", tc.name, pg.Widgets, pg.LeftOut)
		}
	}
}

// User features of a CLU: read, and set to a value or to what the user enters; a feature
// the project does not define on that CLU, or one of another object, is left out.
func TestReadInterfaceUserFeatures(t *testing.T) {
	features := `<definedFeaturesList id="90">
        <DefinedFeature id="91"><name>away</name><type id="92"><paramType>NUMBER</paramType></type><defaultValue>0</defaultValue></DefinedFeature>
        <DefinedFeature id="93"><name>setpoint</name><type reference="92"/><defaultValue>21</defaultValue></DefinedFeature>
        <DefinedFeature id="94"><name>night</name><type id="95"><paramType>BOOLEAN</paramType></type><defaultValue>false</defaultValue></DefinedFeature>
        <DefinedFeature id="96"><name>mode</name><type id="97"><paramType>STRING</paramType></type><defaultValue>a</defaultValue></DefinedFeature>
      </definedFeaturesList>
      <eventsList id="21">`
	sys := strings.Replace(twoCLUs, `<eventsList id="21">`, features, 1)
	v := func(name, value string) string {
		return `{"callType":"VARIABLE","cluId":"CLU221000002","objectName":"CLU221000002","index":"` + name + `","value":"` + value + `"}`
	}
	page := `{"id":"if-1","label":"Home","pages":[{"id":1,"label":"Home","widgets":[
		{"id":1,"type":"ON_OFF","buttonBistable":{"label":"Away","state":` + v("away", "") + `,"actionOn":` + v("away", "1") + `,"actionOff":` + v("away", "0") + `}},
		{"id":2,"type":"VALUE","label":"Setpoint","value":{"min":5,"max":30,"unit":"DEGREE","state":` + v("setpoint", "") + `,"actionClick":` + v("setpoint", "$value$") + `}},
		{"id":3,"type":"SCENE","buttonMonostable":{"label":"Evening","actionClick":` + v("eco", "2") + `}},
		{"id":4,"type":"SCENE","buttonMonostable":{"label":"Other","actionClick":{"callType":"VARIABLE","cluId":"CLU221000002","objectName":"DOU0001","index":"away","value":"1"}}},
		{"id":5,"type":"SCENE","buttonMonostable":{"label":"Code","actionClick":` + v("x;os.exit(1)", "1") + `}},
		{"id":6,"type":"SCENE","buttonMonostable":{"label":"Gate","actionClick":{"callType":"VARIABLE","cluId":"CLU511000001","objectName":"CLU511000001","index":"away","value":"1"}}},
		{"id":7,"type":"ON_OFF","buttonBistable":{"label":"Night","state":` + v("night", "") + `,"actionOn":` + v("night", "1") + `,"actionOff":` + v("night", "false") + `}},
		{"id":8,"type":"SCENE","buttonMonostable":{"label":"Mode","actionClick":` + v("mode", "2") + `}},
		{"id":9,"type":"VALUE","label":"Night level","value":{"min":0,"max":1,"state":` + v("night", "") + `,"actionClick":` + v("night", "$value$") + `}},
		{"id":10,"type":"SCENE","buttonMonostable":{"label":"Text","actionClick":` + v("away", "abc") + `}}]}]}`
	p, err := Read(projectZip(t, map[string]string{"system.xml": sys, "properties.xml": properties, "nodes/1/data.json": page}))
	if err != nil {
		t.Fatal(err)
	}
	pg := p.Interfaces[0].Pages[0]
	w := byID(pg.Widgets)
	if a := w["w1"]; a.Kind != dashspec.Toggle || a.Read.Variable != "away" ||
		a.On.Op != dashspec.SetVar || a.On.Variable != "away" || a.On.Value != 1.0 || a.Off.Value != 0.0 {
		t.Errorf("toggle %+v %+v %+v", a, a.On, a.Off)
	}
	if s := w["w2"]; s.Kind != dashspec.Slider || s.Set.Op != dashspec.SetVar || !s.Set.Input || s.Set.Variable != "setpoint" || *s.Max != 30 {
		t.Errorf("slider %+v %+v", s, s.Set)
	}
	// as the feature's type: 0 and "false" are true in the CLU's Lua
	if n := w["w7"]; n.On == nil || n.On.Value != true || n.Off.Value != false {
		t.Errorf("boolean %+v", n)
	}
	if m := w["w8"]; m.Do == nil || m.Do.Value != "2" {
		t.Errorf("string %+v", m)
	}
	for _, id := range []string{"w3", "w4", "w5", "w6", "w10"} {
		if x, ok := w[id]; ok && x.Do != nil {
			t.Errorf("%s kept: %+v", id, x.Do)
		}
	}
	left := strings.Join(pg.LeftOut, "\n")
	for _, want := range []string{
		`user feature eco is not on CLU221000002`,
		`user feature night: a boolean takes no entered value`,
		`user feature away: "abc" is no number`,
		`user feature of "DOU0001", not of its CLU`,
		`user feature x;os.exit(1) is not on CLU221000002`,
		`user feature away is not on CLU511000001`,
	} {
		if !strings.Contains(left, want) {
			t.Errorf("left out has no %q:\n%s", want, left)
		}
	}
	for _, x := range pg.Widgets {
		if err := x.Check(); err != nil {
			t.Errorf("%s: %v", x.ID, err)
		}
	}
}

// VALUE_DOUBLE shows two values on one tile: each half is a status with its own label, unit
// and decimals; a half left empty in OM gives no widget.
func TestReadInterfaceValueDouble(t *testing.T) {
	attr := func(obj, index string) string {
		return `{"callType":"ATTRIBUTE","cluId":"CLU221000002","objectName":"` + obj + `","index":"` + index + `"}`
	}
	page := `{"id":"if-1","label":"Home","pages":[{"id":1,"label":"Weather","widgets":[
		{"id":1,"type":"VALUE_DOUBLE","label":"","componentLeft":{"label":"Temperature","unit":"DEGREE","valueType":"NUMBER","precision":1,"value":` + attr("DOU0001", "0") + `},
			"componentRight":{"label":"Humidity","unit":"PERCENT","valueType":"INTEGER","precision":0,"value":` + attr("DOU0001", "1") + `}},
		{"id":2,"type":"VALUE_DOUBLE","label":"Wind","componentLeft":{"unit":"UNKNOWN","valueType":"STRING","precision":2,"value":` + attr("DOU0001", "2") + `},
			"componentRight":{"label":"","unit":"UNKNOWN","valueType":"STRING","precision":2,"value":{}}}]}]}`
	p, err := Read(projectZip(t, map[string]string{"system.xml": twoCLUs, "properties.xml": properties, "nodes/1/data.json": page}))
	if err != nil {
		t.Fatal(err)
	}
	pg := p.Interfaces[0].Pages[0]
	w := byID(pg.Widgets)
	if a := w["w1_1"]; a.Kind != dashspec.Status || a.Label != "Temperature" || a.Unit != "°C" || a.Decimals == nil || *a.Decimals != 1 ||
		a.Read == nil || a.Read.Feature == nil || *a.Read.Feature != 0 {
		t.Errorf("left half %+v", a)
	}
	if b := w["w1_2"]; b.Kind != dashspec.Status || b.Label != "Humidity" || b.Read == nil || b.Read.Feature == nil || *b.Read.Feature != 1 {
		t.Errorf("right half %+v", b)
	}
	if c := w["w2_1"]; c.Label != "Wind" || c.Decimals != nil {
		t.Errorf("a half without a label takes the widget's, a text no decimals: %+v", c)
	}
	if _, ok := w["w2_2"]; ok || len(pg.LeftOut) != 0 {
		t.Errorf("the empty half: widgets %v, left out %q", pg.Widgets, pg.LeftOut)
	}
}

// A contact sensor whose click action is unset in myGrenton (no CLU) gets no button
// and is not left out; a click action with a CLU that is no CLU ID still is.
func TestReadInterfaceContactSensorEmptyAction(t *testing.T) {
	value := `{"callType":"ATTRIBUTE","cluId":"CLU221000002","objectName":"DOU0001","index":"0"}`
	page := `{"id":"if-1","label":"Home","pages":[{"id":1,"label":"Yard","widgets":[
		{"id":1,"type":"CONTACT_SENSOR","label":"Gate","object":{"value":` + value + `,"clickAction":{"callType":"","cluId":"","objectName":"","index":""}}},
		{"id":2,"type":"CONTACT_SENSOR","label":"Garage","object":{"value":` + value + `,"clickAction":{"callType":"METHOD","cluId":"xyz","objectName":"DOU0001","index":"0"}}}]}]}`
	p, err := Read(projectZip(t, map[string]string{"system.xml": twoCLUs, "properties.xml": properties, "nodes/1/data.json": page}))
	if err != nil {
		t.Fatal(err)
	}
	pg := p.Interfaces[0].Pages[0]
	w := byID(pg.Widgets)
	if a, ok := w["w1"]; !ok || a.Kind != dashspec.Status {
		t.Errorf("the sensor: %+v", pg.Widgets)
	}
	if _, ok := w["w1_click"]; ok {
		t.Error("an unset click action made a button")
	}
	if len(pg.LeftOut) != 1 || !strings.Contains(pg.LeftOut[0], "Garage") || !strings.Contains(pg.LeftOut[0], "is no CLU ID") {
		t.Errorf("left out %q", pg.LeftOut)
	}
}
