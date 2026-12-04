package mcp

import (
	"context"
	"errors"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/Domktorymysli/vclu/pkg/config"
)

// automationTools need the home's switch on and a bot allowed to write automations.
var automationTools = map[string]bool{
	"vclu_automations": true, "vclu_automation_put": true, "vclu_automation_set": true, "vclu_automation_delete": true,
}

// onlyAutomationsTools are what a bot set to automations only gets: the automation tools and
// reading devices, for the paths and values its automations use.
var onlyAutomationsTools = map[string]bool{
	"vclu_devices": true, "vclu_device_get": true, "vclu_device_history": true,
}

// toolAllowed: whether the caller gets tool name, in the list and when calling it.
func (s *MCPServer) toolAllowed(ctx context.Context, name string) bool {
	mode := config.BotAutomationsOn
	if bot := botFromContext(ctx); bot != nil {
		mode = bot.AutomationsMode()
	}
	if automationTools[name] {
		return mode != config.BotAutomationsOff && s.automations != nil && s.automations.On()
	}
	return mode != config.BotAutomationsOnly || onlyAutomationsTools[name]
}

func (s *MCPServer) toolFilter(ctx context.Context, tools []mcplib.Tool) []mcplib.Tool {
	out := tools[:0:0]
	for _, t := range tools {
		if s.toolAllowed(ctx, t.Name) {
			out = append(out, t)
		}
	}
	return out
}

func (s *MCPServer) toolGate(next mcpserver.ToolHandlerFunc) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		if !s.toolAllowed(ctx, req.Params.Name) {
			if automationTools[req.Params.Name] {
				return toolError("automations are off for this home or this bot"), nil
			}
			return toolError("this bot may only write automations and read devices"), nil
		}
		return next(ctx, req)
	}
}

// onlyAutomationsResources: what a bot set to automations only may read besides its tools,
// the devices and the house's documentation; not files, notes or incidents.
var onlyAutomationsResources = []string{"vclu://devices", "vclu://device/", "vclu://docs/"}

func (s *MCPServer) resourceGate(next mcpserver.ResourceHandlerFunc) mcpserver.ResourceHandlerFunc {
	return func(ctx context.Context, req mcplib.ReadResourceRequest) ([]mcplib.ResourceContents, error) {
		if bot := botFromContext(ctx); bot != nil && bot.AutomationsMode() == config.BotAutomationsOnly {
			ok := false
			for _, p := range onlyAutomationsResources {
				ok = ok || strings.HasPrefix(req.Params.URI, p)
			}
			if !ok {
				return nil, errors.New("this bot may only write automations and read devices")
			}
		}
		return next(ctx, req)
	}
}
