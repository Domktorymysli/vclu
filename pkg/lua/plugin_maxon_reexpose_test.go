package lua

import "testing"

// A plugin that unexposes its device and exposes it again (or is reloaded) keeps the maxOn the
// user set on it, and the window started; a maxOn the user cleared does not come back.
func TestPluginReexposeKeepsUsersMaxOn(t *testing.T) {
	for _, id := range []string{"@t/a", "@t/old"} {
		engine := sandboxEngine(t, "@t/a", "")
		mustLua(t, engine, `PluginSandbox:create("@t/old", {api = 1, lan = true}) and "ok"`, "ok")
		if r, e := runPlugin(t, engine, id, `
			p = Plugin:new("p", {name = "P"})
			C = p:control("x", function() return 1 end, function(v) end)
			C.switchOff = function() end
			H = p:expose(C, "switch", { id = "x" })
			return "ok"`); r != "ok" || e != "nil" {
			t.Fatalf("%s expose: %s %s", id, r, e)
		}
		mustLua(t, engine, `local h = Plugin.getPlugin("`+id+`"):getExposed()[1]; h:maxOn(60); return tostring(h._maxOn)`, "60")
		for _, how := range []string{`p:unexpose(H)`, `H:unexpose()`} {
			r, e := runPlugin(t, engine, id, how+`
				H = p:expose(C, "switch", { id = "x" })
				return "re"`)
			if r != "re" || e != "nil" {
				t.Fatalf("%s %s: %s %s", id, how, r, e)
			}
			mustLua(t, engine, `local h = Plugin.getPlugin("`+id+`"):getExposed()[1]; return tostring(h._maxOn)`, "60")
		}
		// the user clears it: a re-expose brings nothing back
		mustLua(t, engine, `local h = Plugin.getPlugin("`+id+`"):getExposed()[1]; h:maxOn(false); return tostring(h._maxOn)`, "nil")
		runPlugin(t, engine, id, `H:unexpose(); H = p:expose(C, "switch", { id = "x" }); return 1`)
		mustLua(t, engine, `local h = Plugin.getPlugin("`+id+`"):getExposed()[1]; return tostring(h._maxOn)`, "nil")
	}
}
