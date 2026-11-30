package mcp

import "testing"

// A draft binds a virtual dimmer to the CLU's switch and the switch to a user feature: the
// start and a change set on the dimmer reach the switch and the feature, recorded as CLU calls.
func TestScenario_Bind(t *testing.T) {
	se, ws, serverDir := newTestSandbox(t)
	writeProxy(t, serverDir)
	writeDraft(t, ws, "modules/bind.lua", `
		local relay = _:get("CLU220000592.DOU4992")
		local dim = VirtualDimmer:new("dim", { initial = 0 })
		registerObject("virtual.dim", dim)
		bind(dim, relay, { oneWay = true, map = function(v) if v > 0 then return 1 end return 0 end })
		CLU220000592:bind("ha_lampa", relay, { script = "Zmiana" })
	`)
	res, err := se.RunScenario([]string{"modules/bind.lua"}, SandboxScenario{
		At: mustTime(t, "2026-11-29T20:00:00+01:00"),
		Steps: mustSteps(t, `[
			{"advance": 1},
			{"set": "virtual.dim", "value": 0.5},
			{"advance": 1},
			{"expect_state": {"CLU220000592.DOU4992": 1, "CLU220000592.ha_lampa": 1}},
			{"expect_clu_calls": [
				{"script": "setVar(\"ha_lampa\", 0)"},
				{"script": "DOU4992:set(0, 1)"},
				{"script": "(function() setVar(\"ha_lampa\", 1) Zmiana() end)()"}
			]}
		]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSuccess(t, res)
}
