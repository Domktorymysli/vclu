package mcp

import (
	"context"
	"errors"
	"fmt"
	"time"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/Domktorymysli/vclu/pkg/automation"
)

// SetAutomations gives the tools the automations engine; without it they answer that
// automations are off.
func (s *MCPServer) SetAutomations(e *automation.Engine) {
	s.automations = e
}

const automationAPI = "Code is Lua 5.1 in a sandbox: no os/io/require/pcall, no while/repeat/goto. " +
	`Declare devices at the top: local lamp = device("CLU212345678.DOU0001") (a path in quotes, as vclu_devices gives it). ` +
	"Triggers, only at the top level: on(dev, function(value, old) end), " +
	`at("22:00" | "sunset+30m", fn), every(seconds >= 5, fn), phrase({"good night", "goodnight"}, fn) (someone says exactly ` +
	`one of these to the app; list the word forms, at most 10 of 3-80 characters; a phrase belongs to one automation in the home). In callbacks: get(dev), set(dev, value), ` +
	"execute(dev, method, ...), restore(dev) (back to the value before this automation changed it, unless someone " +
	"changed it since), notify(text), after(seconds, fn) -> id, cancel(id), between(from, to), isDay(), isNight(). " +
	"Strings: len, sub, upper, lower, find (plain), rep, format (%s %d %f %.Nf); table: insert, remove, concat; math basics."

func (s *MCPServer) registerAutomationTools() {
	s.addTool("vclu_automations", "Sandboxed automations: the list (status, triggers, next run, last run), or one with its "+
		"code and run log when id is given. Status: on, off, error, no_access (a device is hidden for automations or gone), "+
		"paused (a safety limit), done (it ended), changed (its file was edited outside vclu: off until enabled again).",
		s.handleAutomations,
		map[string]any{
			"id": map[string]any{"type": "string", "description": "One automation (optional)"},
		}, nil)

	s.addTool("vclu_automation_put", "Only when the owner asks for an automation or a short-lived rule of their own; the "+
		"house's logic goes in modules (see the instructions, point 9). "+
		"Creates or replaces a sandboxed automation you wrote, after running it on a virtual "+
		"clock (24 h, or until its time triggers fired twice, at most 8 days; steps feed device changes). Returns the "+
		"simulation: runs with what each would do, waits (changes it waits for), conflicts (another automation setting "+
		"a device the other way). dry_run only simulates. A device needs the Automations column on the Access page: "+
		"full to control, readonly to trigger on and read; your own access limits it too. "+automationAPI,
		s.handleAutomationPut,
		map[string]any{
			"id":   map[string]any{"type": "string", "description": "a-z, 0-9, - and _"},
			"code": map[string]any{"type": "string", "description": "Lua code (max 16 KB)"},
			"text": map[string]any{"type": "string", "description": "What it does, in the owner's words"},
			"ends_runs": map[string]any{"type": "integer",
				"description": "Stop after this many trigger runs (1 = one-off); its after() timers still finish"},
			"ends_at": map[string]any{"type": "string", "description": "Stop waiting at this time (RFC3339)"},
			"enable":  map[string]any{"type": "boolean", "description": "Turn it on after saving (default true)"},
			"dry_run": map[string]any{"type": "boolean", "description": "Only simulate, save nothing"},
			"steps": map[string]any{"type": "array", "description": "Device changes during the simulation",
				"items": map[string]any{"type": "object", "properties": map[string]any{
					"after": map[string]any{"type": "number", "description": "Seconds from the start"},
					"path":  map[string]any{"type": "string"},
					"value": map[string]any{"description": "number, string or boolean"},
				}}},
		}, []string{"id", "code"})

	s.addTool("vclu_automation_set", "Turns one automation you wrote on or off, or pauses / resumes all automations "+
		"(pause_all, needs Dev Mode); you resume only a pause you made.",
		s.handleAutomationSet,
		map[string]any{
			"id":        map[string]any{"type": "string"},
			"enabled":   map[string]any{"type": "boolean"},
			"pause_all": map[string]any{"type": "boolean"},
		}, nil)

	s.addTool("vclu_automation_delete", "Deletes an automation you wrote (it goes to the trash).",
		s.handleAutomationDelete,
		map[string]any{"id": map[string]any{"type": "string"}}, []string{"id"})
}

func (s *MCPServer) automationsReady(ctx context.Context) *mcplib.CallToolResult {
	if s.automations == nil || !s.automations.On() {
		return toolError("automations are off")
	}
	if botFromContext(ctx) == nil {
		return toolError("automations need an authenticated bot")
	}
	return nil
}

// ownAutomation refuses to change one another author wrote.
func (s *MCPServer) ownAutomation(ctx context.Context, id string) error {
	d, err := s.automations.Get(id)
	if errors.Is(err, automation.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if d.Author != botActor(ctx) {
		return fmt.Errorf("%s was written by %s: change it on the panel", id, d.Author)
	}
	return nil
}

// automationVisible: a bot sees its own automations and those whose devices it all may read.
func (s *MCPServer) automationVisible(ctx context.Context, a automation.Summary) bool {
	if a.Author == botActor(ctx) {
		return true
	}
	for _, path := range a.Devices {
		if !s.botCanRead(ctx, path) {
			return false
		}
	}
	return true
}

// automationErrText is err for the bot: a taken phrase names the automation that has it only
// when the bot sees that one.
func (s *MCPServer) automationErrText(ctx context.Context, err error) string {
	var taken *automation.PhraseTakenError
	if errors.As(err, &taken) && s.automationVisible(ctx, taken.By) {
		return taken.Named()
	}
	return err.Error()
}

func (s *MCPServer) handleAutomations(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	if res := s.automationsReady(ctx); res != nil {
		return res, nil
	}
	if id, _ := req.GetArguments()["id"].(string); id != "" {
		d, err := s.automations.Get(id)
		if err == nil && !s.automationVisible(ctx, d.Summary) {
			err = automation.ErrNotFound
		}
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolJSON(d)
	}
	list, err := s.automations.List()
	if err != nil {
		return toolError(err.Error()), nil
	}
	seen := list[:0]
	for _, a := range list {
		if s.automationVisible(ctx, a) {
			seen = append(seen, a)
		}
	}
	return toolJSON(map[string]any{"automations": seen, "paused_all": s.automations.Paused() != nil})
}

func (s *MCPServer) handleAutomationPut(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if res := s.automationsReady(ctx); res != nil {
		return res, nil
	}
	args := req.GetArguments()
	spec, err := automationSpec(args)
	if err != nil {
		return toolError(err.Error()), nil
	}
	if err := s.ownAutomation(ctx, spec.ID); err != nil {
		return toolError(err.Error()), nil
	}
	enable := true
	if v, ok := args["enable"].(bool); ok {
		enable = v
	}
	dry, _ := args["dry_run"].(bool)
	steps, err := automationSteps(args["steps"])
	if err != nil {
		return toolError(err.Error()), nil
	}
	sim, err := s.automations.PutOwn(spec, botActor(ctx), -1, enable, dry, steps)
	on := err == nil && !dry && enable && sim != nil && sim.Error == ""
	out := map[string]any{"id": spec.ID, "simulation": sim, "saved": err == nil && !dry, "enabled": on}
	if err != nil {
		out["error"] = s.automationErrText(ctx, err)
	}
	if !dry {
		s.addAudit(ctx, "vclu_automation_put", "automations/"+spec.ID+".lua", nil, "runtime", err == nil, fmt.Sprint(out["error"]))
	}
	s.recordActivity("vclu_automation_put", spec.ID, err == nil, start, fmt.Sprint(out["error"]), ctx)
	return toolJSON(out)
}

func automationSpec(args map[string]any) (automation.Spec, error) {
	id, _ := args["id"].(string)
	code, _ := args["code"].(string)
	text, _ := args["text"].(string)
	spec := automation.Spec{ID: id, Code: code, Text: text}
	if len([]rune(text)) > 500 {
		return spec, errors.New("text: at most 500 characters")
	}
	if v, ok := args["ends_runs"].(float64); ok {
		if v < 1 || v > 1000 || v != float64(int(v)) {
			return spec, errors.New("ends_runs: 1..1000")
		}
		spec.Ends.Runs = int(v)
	}
	if v, _ := args["ends_at"].(string); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return spec, fmt.Errorf("ends_at: %v", err)
		}
		spec.Ends.At = t.Unix()
	}
	return spec, nil
}

func automationSteps(raw any) ([]automation.SimStep, error) {
	list, _ := raw.([]any)
	if len(list) > 50 {
		return nil, errors.New("steps: at most 50")
	}
	var steps []automation.SimStep
	for i, r := range list {
		m, ok := r.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("steps[%d]: an object", i)
		}
		after, _ := m["after"].(float64)
		path, _ := m["path"].(string)
		if path == "" || after < 0 {
			return nil, fmt.Errorf("steps[%d]: after (seconds) and path", i)
		}
		v := m["value"]
		switch v.(type) {
		case nil, bool, float64, string:
		default:
			return nil, fmt.Errorf("steps[%d].value: a number, string or boolean", i)
		}
		steps = append(steps, automation.SimStep{After: time.Duration(after * float64(time.Second)), Path: path, Value: v})
	}
	return steps, nil
}

func (s *MCPServer) handleAutomationSet(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	if res := s.automationsReady(ctx); res != nil {
		return res, nil
	}
	args := req.GetArguments()
	if p, ok := args["pause_all"].(bool); ok {
		// It stops everyone's automations: only a bot trusted with the sandbox.
		if res := s.requireDevMode(ctx); res != nil {
			return res, nil
		}
		if err := s.automations.PauseAll(p, botActor(ctx)); err != nil {
			return mcplib.NewToolResultError(err.Error()), nil
		}
		s.addAudit(ctx, "vclu_automation_set", "automations", nil, "runtime", true, fmt.Sprintf("pause_all=%v", p))
		return toolJSON(map[string]any{"paused_all": p})
	}
	id, _ := args["id"].(string)
	on, ok := args["enabled"].(bool)
	if id == "" || !ok {
		return toolError("give id and enabled, or pause_all"), nil
	}
	if err := s.ownAutomation(ctx, id); err != nil {
		return toolError(err.Error()), nil
	}
	err := s.automations.SetEnabledOwn(id, on, botActor(ctx))
	s.addAudit(ctx, "vclu_automation_set", "automations/"+id+".lua", nil, "runtime", err == nil, fmt.Sprintf("enabled=%v", on))
	if err != nil {
		return toolError(s.automationErrText(ctx, err)), nil
	}
	d, _ := s.automations.Get(id)
	return toolJSON(d.Summary)
}

func (s *MCPServer) handleAutomationDelete(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	if res := s.automationsReady(ctx); res != nil {
		return res, nil
	}
	id, _ := req.GetArguments()["id"].(string)
	if err := s.ownAutomation(ctx, id); err != nil {
		return toolError(err.Error()), nil
	}
	err := s.automations.DeleteOwn(id, botActor(ctx))
	s.addAudit(ctx, "vclu_automation_delete", "automations/"+id+".lua", nil, "runtime", err == nil, "")
	if err != nil {
		return toolError(err.Error()), nil
	}
	return toolJSON(map[string]any{"deleted": id})
}
