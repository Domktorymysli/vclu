package lua

import (
	"strings"
	"testing"
)

// A CLU's PresenceSensor: the value is feature 2 (0 is its timeout, 60 by default), the features
// only v2 has are never asked for (that can reset a CLU), and nothing is written.
func TestRemotePresenceSensor(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, `
		SENT = {}
		local clu = {}
		function clu:execute(_s, script) SENT[#SENT + 1] = script return 1 end
		function clu:executeNoReply(_s, script) SENT[#SENT + 1] = script end
		PRE = RemotePresenceSensor:new(clu, "PRE0001", "ruch")
		registerObject("CLU212345678.PRE0001", PRE)`)
	for _, tc := range []struct{ code, want string }{
		{`table.concat(PRE:subscribeFeatures(), ",")`, "2"},
		{`tostring(PRE:fromFeature(0, 60))`, "nil"},
		{`tostring(PRE:fromFeature(2, "1"))`, "1"},
		{`tostring(PRE:getValue()) .. tostring(PRE:isActive())`, "nilfalse"},
	} {
		if got := mustExec(t, engine, `return `+tc.code); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.code, got, tc.want)
		}
	}
	mustExec(t, engine, `CHANGES = 0; PRE:onChange(function() CHANGES = CHANGES + 1 end); PRE:updateState(0); PRE:updateState(1)`)
	if got := mustExec(t, engine, `return PRE:getValue() .. tostring(PRE:isActive()) .. CHANGES`); got != "1true1" {
		t.Errorf("after a report: %q", got)
	}

	for _, call := range []string{`PRE:set(0, 0)`, `PRE:set(1, 0)`, `PRE:execute(2)`, `PRE:get(4)`, `PRE:get(6)`} {
		if got := mustExec(t, engine, `local ok = pcall(function() `+call+` end) return tostring(ok) .. #SENT`); got != "false0" {
			t.Errorf("%s: %q, want refused and nothing sent", call, got)
		}
	}
	if got := mustExec(t, engine, `PRE:get(2) return SENT[1]`); got != "PRE0001:get(2)" {
		t.Errorf("read sent %q", got)
	}

	got := mustExec(t, engine, `exposeRegistry()
		local h = ExposedObjects:get("CLU212345678.PRE0001")
		return h.type .. " " .. tostring(h:getValue()) .. " " .. tostring(h:setValue(0)) .. " " .. PRE:getValue() .. " " .. #SENT`)
	if !strings.HasPrefix(got, "occupancy 1 false 1 1") {
		t.Errorf("exposed: %q", got)
	}
}
