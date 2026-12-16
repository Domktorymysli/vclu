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
	Pairing() (matter.Pairing, error)
}

// SetMatter connects the Matter bridge; without it vclu_matter says Matter is not available.
func (s *MCPServer) SetMatter(m MatterBridge) {
	s.matter = m
	s.addTool("vclu_matter", "Matter bridge status: on/off, devices, paired ecosystems, pairing window. "+
		"With Dev Mode also the pairing codes (QR and manual), to add the house to Apple Home, Google Home, Alexa or Home Assistant. "+
		"Opening the pairing window and removing an ecosystem are done on the panel's Matter page.", s.handleMatter, nil, nil)
}

// handleMatter returns the status; the pairing codes only to a bot with Dev Mode, since a
// controller paired with them drives every device on the bridge. Never keys or the verifier.
func (s *MCPServer) handleMatter(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if s.matter == nil {
		return toolError("Matter is not available"), nil
	}
	out := map[string]any{"status": s.matter.Status()}
	if s.requireDevMode(ctx) == nil {
		if p, err := s.matter.Pairing(); err == nil {
			out["pairing"] = p
		}
	} else {
		out["pairing_hint"] = "the pairing codes need Dev Mode for this bot, or the panel's Matter page"
	}
	s.recordActivity("vclu_matter", "", true, start, "", ctx)
	return toolJSON(out)
}
