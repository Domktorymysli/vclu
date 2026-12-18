package mcp

import (
	"context"
	"time"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/Domktorymysli/vclu/pkg/matter"
)

// MatterBridge is what the vclu_matter tool reads of the Matter bridge (pkg/matter).
type MatterBridge interface {
	Status() matter.Status
}

// SetMatter connects the Matter bridge; without it vclu_matter says Matter is not available.
func (s *MCPServer) SetMatter(m MatterBridge) {
	s.matter = m
	s.addTool("vclu_matter", "Matter bridge status: on/off, devices, paired ecosystems, pairing window. "+
		"The pairing codes, opening the pairing window and removing an ecosystem are only on the panel's Matter page.",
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
	s.recordActivity("vclu_matter", "", true, start, "", ctx)
	return toolJSON(out)
}
