package mcp

import (
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// Every name the MCP instructions call reserved is a global the runtime defines, so the list
// stays true as the runtime changes; the rule about _ and loop variables is in the text.
func TestReservedNamesAreGlobals(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	for _, name := range reservedNames {
		got, err := engine.Execute(`return type(rawget(_G, "` + name + `"))`)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got == "nil" {
			t.Errorf("%s is listed as reserved but the runtime does not define it", name)
		}
	}
	for _, want := range []string{"Reserved names:", `"for i, x in ipairs(t)", not "for _, x"`, "_:value"} {
		if !strings.Contains(mcpInstructionsBase, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
}
