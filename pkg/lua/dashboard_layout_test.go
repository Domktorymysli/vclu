package lua

import (
	"strings"
	"testing"
)

// section:part and header:side (#401): sections side by side and the header in a side column.
// The definition says "part" and "side" only when a module set them, so dashboards without
// them keep their definition (TestDashboardDefinitionAllWidgetTypes).
func TestDashboardLayout(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		_dashboards = {}
		expose(VirtualSwitch:new("sufit"), "light", { path = "salon.sufit", name = "Sufit", area = "Salon" })
		expose(VirtualSwitch:new("lampa"), "light", { path = "biuro.lampa", name = "Lampa", area = "Biuro", floor = "Pietro" })
		expose(VirtualSwitch:new("kinkiet"), "light", { path = "hol.kinkiet", name = "Kinkiet", area = "Hol", floor = "Pietro" })
		Dashboard.new('tablet'):name('Tablet'):width('full'):remote()
			:header():side()
				:status('h_temp', 'Outside', 'thermometer-half', function() return 3 end, '°C')
			:section('Salon', 'sofa'):area('Salon'):part('third')
			:section('Kuchnia', 'cup-hot', { columns = 3 }):part('third')
				:toggle('k1', 'Sufit', 'lightbulb', function() return true end, function() end)
			:section('Sypialnia', 'moon'):part('quarter'):part('half')
				:toggle('s1', 'Lampa', 'lamp', function() return false end, function() end)
			:section('Wszystko', 'grid'):part('third'):part('full')
				:button('b1', 'Off', 'power', function() end)
			:floor('Pietro'):part('quarter')
			:build()
		Dashboard.new('right')
			:header():side('right'):status('h', 'Outside', 'thermometer-half', function() return 3 end, '°C')
			:section('S', 'grid'):part('half'):toggle('t', 'T', 'lamp', function() return true end, function() end)
			:build()
		Dashboard.new('plain')
			:header():status('h', 'Outside', 'thermometer-half', function() return 3 end, '°C')
			:section('S', 'grid'):toggle('t', 'T', 'lamp', function() return true end, function() end)
			:build()
	`); err != nil {
		t.Fatal(err)
	}

	sections := func(call string) []map[string]any {
		var def struct {
			Sections []map[string]any `json:"sections"`
		}
		dashJSON(t, engine, call, &def)
		return def.Sections
	}

	for _, call := range []string{`Dashboard.API.getDefinition("tablet")`, `Dashboard.API.getDefinition("tablet", "member")`} {
		secs := sections(call)
		if len(secs) != 7 {
			t.Fatalf("%s: %d sections, want 7: %v", call, len(secs), secs)
		}
		want := []map[string]any{
			{"isHeader": true, "side": "left"},                          // :side() with no argument
			{"name": "Salon", "part": "third"},                          // section:area keeps it
			{"name": "Kuchnia", "part": "third", "columns": float64(3)}, // columns stay the section's
			{"name": "Sypialnia", "part": "half"},                       // the last call wins
			{"name": "Wszystko"},                                        // 'full' takes the part back
			{"name": "Biuro", "part": "quarter"},                        // dash:floor: each of its sections
			{"name": "Hol", "part": "quarter"},
		}
		for i, w := range want {
			for k, v := range w {
				if secs[i][k] != v {
					t.Errorf("%s: section %d %s = %v, want %v", call, i, k, secs[i][k], v)
				}
			}
			for _, k := range []string{"part", "side", "columns"} {
				if _, set := w[k]; !set {
					if v, got := secs[i][k]; got {
						t.Errorf("%s: section %d has %s = %v, want none", call, i, k, v)
					}
				}
			}
		}
	}

	if secs := sections(`Dashboard.API.getDefinition("right")`); len(secs) != 2 || secs[0]["side"] != "right" {
		t.Errorf("right: sections %v, want the header with side = right", secs)
	}

	for _, sec := range sections(`Dashboard.API.getDefinition("plain")`) {
		for _, k := range []string{"part", "side", "columns"} {
			if v, set := sec[k]; set {
				t.Errorf("plain: section %v has %s = %v", sec["name"], k, v)
			}
		}
	}
}

func TestDashboardLayoutBadUse(t *testing.T) {
	for call, msg := range map[string]string{
		`:section('S', 'grid'):part('wide')`:    "expected 'full', 'half', 'third' or 'quarter', got 'wide'",
		`:section('S', 'grid'):part()`:          "got nil",
		`:section('S', 'grid'):part(3)`:         "got number",
		`:section('S', 'grid'):part('Third')`:   "got 'Third'",
		`:header():part('third')`:               "the header is not a section",
		`:section('S', 'grid'):side()`:          "only the header goes to the side",
		`:header():section('S', 'grid'):side()`: "only the header goes to the side",
		`:header():side('top')`:                 "expected 'left' or 'right', got 'top'",
		`:header():side(true)`:                  "got boolean",
		`:floor('P'):part('wide')`:              "got 'wide'",
		`:part('half')`:                         "call it after dash:section() or dash:floor()",
		`:section('S', 'grid'):width('third')`:  "a section's part of the page is :part('third')",
	} {
		engine := NewLuaEngine()
		_, err := engine.Execute("_dashboards = {}\nlocal ok, err = pcall(function()\n  Dashboard.new('e')" + call + "\nend)\nerror(err, 0)")
		engine.Close()
		if err == nil {
			t.Errorf("%s: no error", call)
			continue
		}
		// the error names the module's line
		if got := err.Error(); !strings.Contains(got, "<string>:3: ") || !strings.Contains(got, msg) {
			t.Errorf("%s: %s, want %q", call, got, msg)
		}
	}
}
