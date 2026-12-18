package lua

import "testing"

// A tile's error starts with what happened; the module's file is shortened to modules/... and
// comes after it with its line, so a narrow tile still shows the useful part.
func TestDashboardErrorText(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	cases := map[string]string{
		`"/opt/vclu/data/clu/modules/dashboards/start_tablet.lua:42: attempt to index a nil value (field 'salon')"`: `attempt to index a nil value (field 'salon') (modules/dashboards/start_tablet.lua:42)`,
		`"/opt/vclu/runtime/core/Dashboard.lua:7: boom"`:                                                            `boom (Dashboard.lua:7)`,
		`"no file here"`: `no file here`,
		`nil`:            `nil`,
	}
	for in, want := range cases {
		if got := mustExec(t, engine, `return __dash_error_text(`+in+`)`); got != want {
			t.Errorf("%s -> %q, want %q", in, got, want)
		}
	}
}

// A status tile whose getValue fails shows the shortened error.
func TestDashboardTileErrorShortened(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, `Dashboard.new('errt'):section('S', 'i'):status('s', 'S', 'x', function()
		error('/opt/vclu/data/clu/modules/dashboards/x.lua:42: boom', 0) end):build()`)
	var vals map[string]map[string]interface{}
	dashJSON(t, engine, `Dashboard.API.getValues("errt")`, &vals)
	if got := vals["s"]["error"]; got != "boom (modules/dashboards/x.lua:42)" {
		t.Errorf("error = %v (%v)", got, vals)
	}
}
