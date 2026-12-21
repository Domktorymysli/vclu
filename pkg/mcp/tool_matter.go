package mcp

import (
	"context"
	"time"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/Domktorymysli/vclu/pkg/matter"
	mc "github.com/Domktorymysli/vclu/pkg/matter/controller"
)

// MatterBridge is what the vclu_matter tool reads of the Matter bridge (pkg/matter).
type MatterBridge interface {
	Status() matter.Status
}

// MatterDevices is what vclu_matter reads of the Matter controller (pkg/matter/controller).
type MatterDevices interface {
	Status() mc.Status
	Devices() []mc.DeviceStatus
}

// SetMatterController adds the devices vclu paired to vclu_matter (read only).
func (s *MCPServer) SetMatterController(m MatterDevices) { s.matterCtl = m }

// SetMatter connects the Matter bridge; without it vclu_matter says Matter is not available.
func (s *MCPServer) SetMatter(m MatterBridge) {
	s.matter = m
	s.addTool("vclu_matter", "Matter bridge status: on/off, devices, paired ecosystems, pairing window; and the Matter "+
		"devices vclu itself paired (controller): their ids (objects matter.<id>, Matter.device(id) in Lua), functions, "+
		"values and online state. The pairing codes, opening the pairing window, removing an ecosystem and pairing or "+
		"removing a device are only on the panel's Matter pages.",
		s.handleMatter, nil, nil)
}

// handleMatter returns the status, never the pairing codes (also not with Dev Mode): a controller
// paired with them drives every device on the bridge.
func (s *MCPServer) handleMatter(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if s.matter == nil {
		return toolError("Matter is not available"), nil
	}
	out := map[string]any{"status": s.matter.Status(),
		"pairing_hint": "the pairing codes are shown only on the panel's Matter page, to a person logged in"}
	if s.matterCtl != nil {
		out["controller"] = map[string]any{"status": s.matterCtl.Status(), "devices": s.matterCtl.Devices(),
			"hint": "devices are paired and removed on the panel's Matter devices page (/matter/devices), never through MCP"}
	}
	s.recordActivity("vclu_matter", "", true, start, "", ctx)
	return toolJSON(out)
}
