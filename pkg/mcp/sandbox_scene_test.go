package mcp

import (
	"strings"
	"testing"
)

// A dashboard with a :scene() loads in the sandbox as it does in production: the scene's drawing
// is checked by the same Go functions (__go_scene_check, __go_scene_color, __go_scene_max_nodes).
func TestSandboxDashboardScene(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/dashboards/rzut.lua", `
		assert(type(__go_scene_check) == "function", "__go_scene_check missing")
		assert(type(__go_scene_color) == "function", "__go_scene_color missing")
		assert(type(__go_scene_max_nodes) == "number", "__go_scene_max_nodes missing")
		Dashboard.new('rzut'):section('Dom', 'house')
			:scene('plan', 'Plan', function(s)
				s:size(100, 50)
				s:rect{ w = 10, h = 10, fill = '#fff' }
			end)
			:build()
	`)
	result, err := se.RunDraft([]string{"modules/dashboards/rzut.lua"}, nil)
	if err != nil {
		t.Fatalf("RunDraft: %v", err)
	}
	if !result.Success {
		t.Fatalf("a dashboard with a scene failed in the sandbox: %v", result.Errors)
	}
	for _, l := range result.Logs {
		if strings.Contains(l, "__go_scene") {
			t.Errorf("log: %s", l)
		}
	}
}
