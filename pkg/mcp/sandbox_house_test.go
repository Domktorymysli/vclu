package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// a live snapshot with only the house part
func houseSource(house string) func() (string, error) {
	return func() (string, error) {
		return `{"version": 1, "timezone": "", "objects": [], "house": ` + house + `}`, nil
	}
}

func logsOf(res *SandboxResult) string { return strings.Join(res.Logs, "\n") }

// An installed plugin is a stand-in: its methods are blocked calls returning nil, dashboard()
// and action() check what it declares as production does; one not running on the house is nil.
func TestSandboxPlugins_StandInsFromTheHouse(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	se.SetObjectSource(houseSource(`{"plugins": [{"id": "@vclu/weather", "shortId": "weather",
		"namespace": "vclu", "api": 2, "methods": ["forecast"], "dashboards": ["pogoda"],
		"declaredActions": ["refresh"], "actions": {}, "objects": ["weather.temp"]}]}`))
	writeDraft(t, ws, "modules/probe.lua", `
		local w = Plugin.getPlugin("weather")
		if not w then error("no stand-in") end
		if w:forecast(3) ~= nil then error("a stand-in returns nil") end
		if w.id ~= "@vclu/weather" then error("id " .. tostring(w.id)) end
		w:action("*"):remote()
		local ok, err = pcall(function() w:dashboard("nope") end)
		if ok or not tostring(err):find("declares no dashboard") then error("dashboard: " .. tostring(err)) end
		if Plugin.getPlugin("@vclu/missing") ~= nil then error("a missing plugin must be nil") end
		if _:get("weather.temp") ~= nil then error("plugin objects are not rebuilt") end
		if Plugin.allStats().totals.count ~= 1 or #Plugin.list() ~= 1 then error("Plugin.list/allStats") end
	`)
	res, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireSuccess(t, res)
	found := false
	for _, c := range res.BlockedCalls {
		if c.Type == "plugin:@vclu/weather:forecast" && jsonText(c.Args) == `{"arg1":3}` {
			found = true
		}
	}
	if !found {
		t.Errorf("plugin call not in blocked_calls: %+v", res.BlockedCalls)
	}
	logs := logsOf(res)
	for _, want := range []string{"plugin weather does not run in the sandbox", "@vclu/missing is not running on the house",
		"'weather.temp': on the house it is plugin @vclu/weather's"} {
		if !strings.Contains(logs, want) {
			t.Errorf("no warning %q in %s", want, logs)
		}
	}
}

// The export lists a running plugin's public methods and its objects, never its config.
func TestSandboxPlugins_ExportFromProduction(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	out, err := engine.Execute(`
		Plugin.instances["@x/lamp"] = { _isPlugin = true, id = "@x/lamp", shortId = "lamp", namespace = "x",
			config = { token = "secret" }, toggle = function() end, _private = function() end,
			_sandbox = { apiVersion = 2, declaredDashboards = { d = { name = "D" } } } }
		_FIRMWARE_VERSION = "5.15.24"
		return SandboxObjects.export()`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "secret") || strings.Contains(out, "_private") {
		t.Fatalf("export leaks plugin internals: %s", out)
	}
	var snap struct {
		House *sandboxHouse `json:"house"`
	}
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	h := snap.House
	if h == nil || h.Firmware != "5.15.24" || len(h.Plugins) != 1 {
		t.Fatalf("house = %+v (%s)", h, out)
	}
	if p := h.Plugins[0]; p["id"] != "@x/lamp" || jsonText(p["methods"]) != `["toggle"]` || jsonText(p["dashboards"]) != `["d"]` {
		t.Errorf("plugin = %v", p)
	}
}

// User features of the Grenton page, CLUs that do not answer, the firmware string and the
// access rules come from the house, as production sets them up around om.lua and the proxies.
func TestSandboxHouse_FeaturesOfflineFirmware(t *testing.T) {
	se, ws, serverDir := newTestSandbox(t)
	writeProxy(t, serverDir)
	se.SetObjectSource(houseSource(`{"firmware": "9.9.9", "offline": ["CLU220000592"],
		"features": [{"clu": "CLU220000592", "name": "ha_test", "type": "number"}], "plugins": {},
		"access": {"map": {"CLU220000592.DOU4992": {"homekit": "hidden"}}, "profiles": {}, "assignments": {}, "mqtt": "readonly"}}`))
	writeDraft(t, ws, "modules/probe.lua", `
		if not _:get("CLU220000592.ha_test") then error("user feature missing") end
		if CLU220000592._available ~= false then error("the CLU answers on the house") end
		if _FIRMWARE_VERSION ~= "9.9.9" then error("firmware " .. tostring(_FIRMWARE_VERSION)) end
		if not AccessControl.isHidden("homekit", "CLU220000592.DOU4992") then error("access rules missing") end
		if AccessControl.DEFAULT_MQTT ~= "readonly" then error("mqtt default missing") end
	`)
	res, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireSuccess(t, res)
}

// HTTP fails as an unreachable host does on the house: status 0 and an error, also for a
// request read later; never a value the caller cannot compare.
func TestSandboxHTTP_RefusedInProductionShape(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/probe.lua", `
		local s, body, headers, err = __go_http_request("m", "GET", "http://example.com")
		if s ~= 0 or body ~= "" or headers ~= "{}" or err ~= "blocked: sandbox mode" then
			error("sync " .. tostring(s) .. " " .. tostring(err))
		end
		__go_http_async_request("m", "r1", "GET", "http://example.com")
		local s2, _b, _h, err2 = __go_http_get_async_response("r1")
		if s2 ~= 0 or err2 ~= "blocked: sandbox mode" then error("async " .. tostring(s2)) end
		if __go_http_get_async_response("r1") ~= nil then error("answered twice") end
		local ok, cerr = Cloud.notify("x")
		if ok ~= nil or not cerr then error("cloud " .. tostring(ok)) end
	`)
	res, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireSuccess(t, res)
}

// Drafts load in production's order whatever order the call names them in.
func TestSandboxDrafts_ProductionOrder(t *testing.T) {
	got := productionOrder([]string{"modules/dashboards/a.lua", "modules/b.lua", "modules/init.lua", "modules/a.lua"})
	if strings.Join(got, ",") != "modules/init.lua,modules/a.lua,modules/b.lua,modules/dashboards/a.lua" {
		t.Errorf("order = %v", got)
	}
}

// After the drafts load, exposeRegistry() exposes what no module exposed, as on the house.
func TestSandboxDrafts_ExposeRegistryAfterLoad(t *testing.T) {
	se, ws, serverDir := newTestSandbox(t)
	writeProxy(t, serverDir)
	writeDraft(t, ws, "modules/probe.lua", `
		if ExposedObjects:get("CLU220000592.DOU4992") then error("exposed before the modules loaded") end
		setTimeout(function()
			if not ExposedObjects:get("CLU220000592.DOU4992") then error("exposeRegistry did not run") end
			print("exposed")
		end, 1000)
	`)
	res := runScenario(t, se, []string{"modules/probe.lua"}, "2026-10-04T23:00:00+02:00", `[{"advance": 2}]`)
	requireSuccess(t, res)
	if !strings.Contains(logsOf(res), "exposed") {
		t.Errorf("timer did not run: %v", res.Logs)
	}
	// the runtime's line per object stays out of logs, as its start-up does (500 lines with a
	// house's objects, which crowded out the drafts' own)
	if strings.Contains(logsOf(res), "[ExposedObjects] Exposed:") {
		t.Errorf("exposeRegistry's lines in logs: %v", res.Logs)
	}
}

// expect_dashboard reads the dashboard as the panel does: values by widget id, a tile's error fails.
func TestScenario_ExpectDashboard(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/dash.lua", `
		G = { power = 7.5 }
		Dashboard.new('energia')
			:section('Energia', 'lightning')
				:gauge('power', 'Moc', function() return G.power end, { unit = 'kW' })
				:gauge('fail', 'Fail', function() if G.fail then error('meter gone') end return 1 end)
			:build()
	`)
	res := runScenario(t, se, []string{"modules/dash.lua"}, "2026-10-04T23:00:00+02:00", `[
		{"expect_dashboard": {"id": "energia", "values": {"power": {"value": 7.5}}}},
		{"emit": "x"},
		{"expect_dashboard": {"id": "energia", "values": {"power": {"value": 8}}}},
		{"expect_dashboard": {"id": "nope"}}
	]`)
	errs := strings.Join(res.Errors, "\n")
	if res.Success || strings.Contains(errs, "step 1 ") || !strings.Contains(errs, `step 3 (expect_dashboard): widget power = {`) ||
		!strings.Contains(errs, "step 4 (expect_dashboard): nope: Dashboard not found") {
		t.Fatalf("errors: %s", errs)
	}

	writeDraft(t, ws, "modules/dash.lua", `
		Dashboard.new('energia'):section('E', 'lightning')
			:gauge('fail', 'Fail', function() error('meter gone') end):build()
	`)
	res = runScenario(t, se, []string{"modules/dash.lua"}, "2026-10-04T23:00:00+02:00", `[{"expect_dashboard": {"id": "energia"}}]`)
	if res.Success || !strings.Contains(strings.Join(res.Errors, "\n"), "tile fail: meter gone") {
		t.Fatalf("a tile's error must fail the step: %v", res.Errors)
	}
}

// Live objects and plugin objects the bot may not read stay out of the sandbox: their state
// and their paths would reach the bot through the draft's output.
func TestSandboxHouse_HiddenFromTheBot(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	se.SetObjectSource(func() (string, error) {
		return `{"version": 1, "timezone": "", "objects": [
			{"path": "satel.zone.1", "kind": "satel_zone", "state": 1, "config": {"number": 1, "name": "Salon"}},
			{"path": "satel.zone.2", "kind": "satel_zone", "state": 1, "config": {"number": 2, "name": "Sypialnia"}}],
			"house": {"plugins": [{"id": "@x/cam", "shortId": "cam", "objects": ["cam.garden", "cam.bedroom"]}]}}`, nil
	})
	writeDraft(t, ws, "modules/probe.lua", `
		if not _:get("satel.zone.1") then error("a visible zone is missing") end
		if _:get("satel.zone.2") ~= nil then error("a hidden zone reached the sandbox") end
		if __sandbox_plugin_object("cam.garden") ~= "@x/cam" then error("a visible plugin object is missing") end
		if __sandbox_plugin_object("cam.bedroom") ~= nil then error("a hidden plugin object reached the sandbox") end
	`)
	res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{
		CanRead: func(p string) bool { return p != "satel.zone.2" && p != "cam.bedroom" },
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSuccess(t, res)
	if out := jsonText(res); strings.Contains(out, "Sypialnia") || strings.Contains(out, "cam.bedroom") {
		t.Errorf("hidden objects in the result: %s", out)
	}
}

// A plugin's own fields go out only as strings: a table it stores there stays in the house.
func TestSandboxPlugins_ExportOnlyText(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	out, err := engine.Execute(`
		Plugin.instances["@x/lamp"] = { _isPlugin = true, id = "@x/lamp", shortId = "lamp",
			name = { token = "secret" }, version = { "secret" }, namespace = 7,
			_sandbox = { apiVersion = { "secret" } } }
		return SandboxObjects.export()`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "secret") || !strings.Contains(out, `"shortId":"lamp"`) {
		t.Fatalf("export = %s", out)
	}
}
