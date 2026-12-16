package mcp

import "testing"

// :maxOn runs on the sandbox's virtual clock: an output switched on goes off once its
// time has passed, and not before.
func TestScenario_MaxOnSwitchesOffOnVirtualClock(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/probe.lua", `
		local sw = VirtualSwitch:new("pompa")
		expose(sw, "switch", { path = "test.pompa" }):maxOn(60)
		setTimeout(function() sw:switchOn() end, 1000)
	`)
	res := runScenario(t, se, []string{"modules/probe.lua"}, "2026-12-16T22:00:00+01:00", `[
		{"advance": 2},
		{"expect_state": {"test.pompa": 1}},
		{"advance": 30},
		{"expect_state": {"test.pompa": 1}},
		{"advance": 35},
		{"expect_state": {"test.pompa": 0}}
	]`)
	requireSuccess(t, res)
}
