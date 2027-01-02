package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/Domktorymysli/vclu/pkg/notify"
	"github.com/Domktorymysli/vclu/pkg/plugins"
	mcplib "github.com/mark3labs/mcp-go/mcp"
)

// registerDevTools registers Layer 2 (Development Pipeline) tools.
// Tools are always registered — devMode gate is checked per request.
func (s *MCPServer) registerDevTools() {
	s.addTool("vclu_read_file", "Read a file from the vCLU data directory (Lua code, documentation, modules). "+
		"offset/limit read only those lines and give total_lines; without them the whole file", s.handleReadFile,
		map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Relative file path (e.g., a/user.lua, modules/init.lua, docs/ai/house.md)",
			},
			"offset": map[string]any{
				"type":        "number",
				"description": "First line to read, 1-based (default: 1)",
			},
			"limit": map[string]any{
				"type":        "number",
				"description": "Number of lines to read (default: to the end)",
			},
		}, []string{"path"})

	s.addTool("vclu_list_files", "List files matching a glob pattern", s.handleListFiles,
		map[string]any{
			"pattern": map[string]any{
				"type":        "string",
				"description": "Glob pattern (e.g., modules/*.lua, docs/ai/*.md, a/*.lua)",
			},
		}, []string{"pattern"})

	s.addTool("vclu_grep", "Search for a regex pattern in files", s.handleGrep,
		map[string]any{
			"pattern": map[string]any{
				"type":        "string",
				"description": "Regex pattern to search for",
			},
			"glob": map[string]any{
				"type":        "string",
				"description": "File glob, matched against the file name or the path (default: *.lua; ** spans directories, e.g. modules/**/*.lua)",
			},
			"max_results": map[string]any{
				"type":        "number",
				"description": "Maximum number of results (default: 50, max: 200)",
			},
		}, []string{"pattern"})

	s.addTool("vclu_logs", "Get recent runtime logs, newest first. Without level DEBUG lines are left out: "+
		"vclu keeps them only on request. Level \"debug\" (with a filter) keeps them for 15 minutes from then; "+
		"when there were none yet the answer says so (note): reproduce and call again. "+
		"Identical lines in a row come as one entry with repeated.", s.handleLogs,
		map[string]any{
			"limit": map[string]any{
				"type":        "number",
				"description": "Number of log entries to return (default: 50, max: 1000)",
			},
			"filter": map[string]any{
				"type":        "string",
				"description": "Regex filter for log messages",
			},
			"level": map[string]any{
				"type":        "string",
				"description": "Minimum level: debug, info, warning, error (default: info). Use 'error' to find failures.",
			},
		}, nil)

	s.addTool("vclu_config", "Get system configuration (without secrets)", s.handleConfig, nil, nil)

	s.addTool("vclu_reload", "Reload the Lua runtime (apply code changes without restart)", s.handleReload, nil, nil)

	s.addTool("vclu_runtime_schema", "Get object types, dashboard widget API, plugin methods, and installed plugins with their sensors/controls", s.handleRuntimeSchema, nil, nil)

	s.addTool("vclu_exec", "Execute a Lua snippet on the live runtime (requires ExecMode)", s.handleExec,
		map[string]any{
			"script": map[string]any{
				"type":        "string",
				"description": "Lua code to execute (max 8KB). Use 'return expr' to get a result.",
			},
		}, []string{"script"})

	s.addTool("vclu_dashboards", "List registered dashboards (id, name, auth, widgetCount); pass id for that dashboard's widgets", s.handleDashboards,
		map[string]any{
			"id": map[string]any{
				"type":        "string",
				"description": "Dashboard id: returns its widgets (a room tile, not the room's widgets)",
			},
		}, nil)

	s.addTool("vclu_plugin_config", "Get plugin configuration (secrets redacted)", s.handlePluginConfig,
		map[string]any{
			"id": map[string]any{
				"type":        "string",
				"description": "Filter by plugin ID (optional)",
			},
		}, nil)

	s.addTool("vclu_device_history", "State changes of devices, newest first, with who made them (origin, actor). Older entries come from the daily files on disk (retention set in Tools -> History).", s.handleDeviceHistory,
		map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Filter by device path (optional)",
			},
			"limit": map[string]any{
				"type":        "number",
				"description": "Entries per page (default 50, max 1000)",
			},
			"since":  map[string]any{"type": "string", "description": "From this time, RFC 3339 (optional)"},
			"until":  map[string]any{"type": "string", "description": "Before this time, RFC 3339 (optional)"},
			"origin": map[string]any{"type": "string", "description": "grenton, mqtt, homekit, web, api, mcp, lua, physical, system (optional)"},
			"actor":  map[string]any{"type": "string", "description": "e.g. automation:wiatrolap, user:tytus, device:CLU220000592 (optional)"},
			"query":  map[string]any{"type": "string", "description": "Text in path, actor, values or correlation id (optional)"},
			"cursor": map[string]any{"type": "string", "description": "The next value of the previous page"},
		}, nil)

	s.addTool("vclu_registry", "Get full device registry with metadata (area, group, tags, description); not_exposed lists objects imported from Object Manager that nothing exposes (a thermostat), each with a line of Lua that exposes it", s.handleRegistry,
		map[string]any{
			"filter": map[string]any{
				"type":        "object",
				"description": "Filter object (all fields optional, combined with AND)",
				"properties": map[string]any{
					"type": map[string]any{
						"type":        "string",
						"description": "Device type (switch, dimmer, cover, sensor, scene, etc.)",
					},
					"area": map[string]any{
						"type":        "string",
						"description": "Physical area/room name",
					},
					"group": map[string]any{
						"type":        "string",
						"description": "Logical group name",
					},
					"tag": map[string]any{
						"type":        "string",
						"description": "Tag to match",
					},
					"text": map[string]any{
						"type":        "string",
						"description": "Free-text search in name, description, path",
					},
				},
			},
		}, nil)

	s.addTool("vclu_metrics", "List registered metrics and query time-series data for dashboard charts", s.handleMetrics,
		map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Metric path to query data for (e.g., temp:salon, salda:outsideAir). Omit to list all metrics.",
			},
			"range": map[string]any{
				"type":        "string",
				"description": "Time range for data query (e.g., 30m, 2h, 24h, 7d). Default: 2h. Only used when path is specified.",
			},
		}, nil)

	s.addTool("vclu_file_delete", "Delete a production file (modules/*.lua only). Use for cleanup — cannot delete system files.", s.handleFileDelete,
		map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Relative file path to delete (e.g., modules/old_dashboard.lua)",
			},
		}, []string{"path"})

	s.registerMQTTDiscoverTool()
	s.registerCalendarTool()
}

// requireDevMode checks if dev mode is enabled (global + per-bot). Returns an error result if disabled.
func (s *MCPServer) requireDevMode(ctx context.Context) *mcplib.CallToolResult {
	if !s.isDevModeEnabled() {
		return toolError("Dev Mode is disabled. Enable it in the MCP dashboard.")
	}
	if bot := botFromContext(ctx); bot != nil && !bot.DevMode {
		return toolError("Bot \"" + bot.Name + "\" does not have sandbox access. Enable it in MCP dashboard → Bots.")
	}
	return nil
}

// --- Layer 2 Tool Handlers ---

func (s *MCPServer) handleReadFile(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	path, _ := req.GetArguments()["path"].(string)
	if path == "" {
		return toolError("path is required"), nil
	}

	if s.files == nil {
		return toolError("file provider not configured"), nil
	}

	content, err := s.files.ReadFile(path)
	if err != nil {
		s.recordActivity("vclu_read_file", path, false, start, err.Error(), ctx)
		return toolError(err.Error()), nil
	}

	args := req.GetArguments()
	offset, hasOffset := args["offset"].(float64)
	limit, hasLimit := args["limit"].(float64)
	if !hasOffset && !hasLimit {
		s.recordActivity("vclu_read_file", path, true, start, "", ctx)
		return toolJSON(map[string]any{
			"env":     "runtime",
			"path":    path,
			"content": content,
		})
	}

	part, first, total, err := lineRange(content, lineArg(offset), lineArg(limit))
	if err != nil {
		s.recordActivity("vclu_read_file", path, false, start, err.Error(), ctx)
		return toolError(fmt.Sprintf("%s: %v", path, err)), nil
	}
	s.recordActivity("vclu_read_file", path, true, start, "", ctx)
	return toolJSON(map[string]any{
		"env":         "runtime",
		"path":        path,
		"content":     part,
		"offset":      first,
		"total_lines": total,
	})
}

// lineArg makes a line number an int; a float beyond int converts differently per platform.
func lineArg(f float64) int {
	return int(max(min(f, math.MaxInt32), math.MinInt32))
}

// lineRange returns limit lines from the 1-based line offset (0: from 1; limit 0: to the end),
// the first line returned and the file's line count.
func lineRange(content string, offset, limit int) (string, int, int, error) {
	lines := strings.SplitAfter(content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	total := len(lines)
	if offset <= 0 {
		offset = 1
	}
	if limit < 0 {
		return "", 0, total, fmt.Errorf("limit must be positive")
	}
	if offset > total && offset > 1 { // an empty file reads from line 1 as empty
		return "", 0, total, fmt.Errorf("offset %d is past the end (%d lines)", offset, total)
	}
	end := total
	if limit > 0 && limit < total-offset+1 { // not offset+limit: a huge limit overflows
		end = offset - 1 + limit
	}
	return strings.Join(lines[offset-1:end], ""), offset, total, nil
}

func (s *MCPServer) handleListFiles(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	pattern, _ := req.GetArguments()["pattern"].(string)
	if pattern == "" {
		return toolError("pattern is required"), nil
	}

	if s.files == nil {
		return toolError("file provider not configured"), nil
	}

	files, err := s.files.ListFiles(pattern)
	if err != nil {
		s.recordActivity("vclu_list_files", pattern, false, start, err.Error(), ctx)
		return toolError(err.Error()), nil
	}

	s.recordActivity("vclu_list_files", pattern, true, start, "", ctx)
	return toolJSON(map[string]any{
		"env":   "runtime",
		"files": files,
		"count": len(files),
	})
}

func (s *MCPServer) handleFileDelete(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	path, _ := req.GetArguments()["path"].(string)
	if path == "" {
		return toolError("path is required"), nil
	}

	if s.files == nil {
		return toolError("file provider not configured"), nil
	}

	if err := s.files.DeleteFile(path); err != nil {
		s.recordActivity("vclu_file_delete", path, false, start, err.Error(), ctx)
		return toolError(err.Error()), nil
	}

	s.addAudit(ctx, "file_delete", path, nil, "runtime", true, "")
	s.recordActivity("vclu_file_delete", path, true, start, "", ctx)
	return toolJSON(map[string]any{
		"env":  "runtime",
		"ok":   true,
		"path": path,
	})
}

func (s *MCPServer) handleGrep(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	args := req.GetArguments()
	pattern, _ := args["pattern"].(string)
	if pattern == "" {
		return toolError("pattern is required"), nil
	}

	glob, _ := args["glob"].(string)
	maxResults := 50
	if mr, ok := args["max_results"].(float64); ok {
		maxResults = int(mr)
	}

	if s.files == nil {
		return toolError("file provider not configured"), nil
	}

	results, err := s.files.Grep(pattern, glob, maxResults)
	if err != nil {
		s.recordActivity("vclu_grep", pattern, false, start, err.Error(), ctx)
		return toolError(err.Error()), nil
	}

	s.recordActivity("vclu_grep", pattern, true, start, "", ctx)
	return toolJSON(map[string]any{
		"env":     "runtime",
		"matches": results,
		"count":   len(results),
	})
}

// defaultLogLimit is the number of vclu_logs entries without a limit.
const defaultLogLimit = 50

// logLevelRank orders levels for minimum-level filtering.
var logLevelRank = map[string]int{
	"debug": 0, "info": 1, "warning": 2, "warn": 2, "error": 3,
}

// effectiveLogLevel resolves the real level of a log entry.
//
// Two independent signals carry level information and neither is authoritative
// on its own: LogStream.parseLine infers a level from the text (defaulting to
// "info"), while Lua's Logger writes "[DEBUG] ..." / "[WARN] ..." and that tag
// is captured as the *source*. A Lua debug line therefore arrives as
// level=info source=DEBUG, and would survive a min-level filter.
//
// The two are combined by taking the HIGHER severity, never by letting the
// source override. A line like "[DEBUG] ... failed to load ..." is tagged
// source=DEBUG but parsed as level=error; preferring the source would hide it
// from vclu_logs(level:"error") — exactly the failure this filter exists to
// surface. Over-reporting severity is the safe direction here.
func effectiveLogLevel(level, source string) string {
	// What the source tag claims, if it names a level at all.
	var fromSource string
	switch strings.ToUpper(source) {
	case "DEBUG":
		fromSource = "debug"
	case "WARN", "WARNING":
		fromSource = "warning"
	case "ERROR":
		fromSource = "error"
	}

	parsed := strings.ToLower(level)
	if parsed == "warn" {
		parsed = "warning"
	}
	if _, known := logLevelRank[parsed]; !known {
		parsed = ""
	}

	// parseLine returns "info" both for a line it judged informational and for one
	// it could not classify — "info" is its default, not a positive finding. So it
	// carries no severity evidence, and the source tag decides.
	if parsed == "" || parsed == "info" {
		if fromSource != "" {
			return fromSource
		}
		return "info"
	}

	// parseLine positively detected error/warning. Never let a source tag lower
	// that: "[DEBUG] ... failed to load ..." must stay findable at level:"error".
	if fromSource != "" && logLevelRank[fromSource] > logLevelRank[parsed] {
		return fromSource
	}
	return parsed
}

func (s *MCPServer) handleLogs(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	if s.logs == nil {
		return toolError("log provider not configured"), nil
	}

	args := req.GetArguments()
	limit := defaultLogLimit
	if l, ok := args["limit"].(float64); ok {
		limit = int(l)
	}
	if limit <= 0 {
		limit = defaultLogLimit
	}
	if limit > 1000 {
		limit = 1000
	}

	filterStr, _ := args["filter"].(string)
	var filterRe *regexp.Regexp
	if filterStr != "" {
		var err error
		filterRe, err = regexp.Compile(filterStr)
		if err != nil {
			return toolError(fmt.Sprintf("invalid filter regex: %v", err)), nil
		}
	}

	minRank := logLevelRank["info"] // Logger:debug only when asked
	if lvl, ok := args["level"].(string); ok && lvl != "" {
		r, known := logLevelRank[strings.ToLower(lvl)]
		if !known {
			return toolError(fmt.Sprintf("invalid level %q — use debug, info, warning or error", lvl)), nil
		}
		minRank = r
	}
	// after every argument is checked: a refused call opens no window
	answer := map[string]any{"env": "runtime"}
	if dk, ok := s.logs.(DebugKeeper); ok && minRank == logLevelRank["debug"] {
		until, on := dk.KeepDebug()
		answer["debug_until"] = until.Format(time.RFC3339)
		if !on {
			answer["note"] = "Debug lines were not kept until now: from now on they are, for 15 minutes (until " +
				until.Format("15:04") + "). Reproduce the problem and call again."
		}
	}

	history := s.logs.GetHistory()

	// Apply filter
	type logEntry struct {
		Time    string `json:"time"`
		Level   string `json:"level"`
		Source  string `json:"source,omitempty"`
		Message string `json:"message"`
		// Repeated counts identical lines in a row shown as this one (the newest)
		Repeated int `json:"repeated,omitempty"`
	}

	var entries []logEntry
	// Walk from newest to oldest (history is oldest-first, reverse it)
	for i := len(history) - 1; i >= 0; i-- {
		h := history[i]
		level := effectiveLogLevel(h.Level, h.Source)
		if logLevelRank[level] < minRank {
			continue
		}
		if filterRe != nil && !filterRe.MatchString(h.Message) && !filterRe.MatchString(h.Source) {
			continue
		}
		if n := len(entries); n > 0 {
			last := &entries[n-1]
			if last.Message == h.Message && last.Source == h.Source && last.Level == level {
				last.Repeated = max(last.Repeated, 1) + 1
				continue
			}
		}
		if len(entries) >= limit {
			break
		}
		entries = append(entries, logEntry{
			Time:    h.Time.Format(time.RFC3339),
			Level:   level,
			Source:  h.Source,
			Message: h.Message,
		})
	}

	s.recordActivity("vclu_logs", "", true, start, "", ctx)
	answer["logs"] = entries
	answer["count"] = len(entries)
	return toolJSON(answer)
}

func (s *MCPServer) handleConfig(ctx context.Context, _ mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	// Read config from disk — expose safe subset only
	cfg := s.config

	// Build safe config snapshot (no secrets)
	bots := cfg.GetMCPBots()
	var botNames []string
	for _, b := range bots {
		botNames = append(botNames, b.Name)
	}

	result := map[string]any{
		"env":            "runtime",
		"devModeEnabled": s.isDevModeEnabled(),
		"mcpBots":        botNames,
	}

	s.recordActivity("vclu_config", "", true, start, "", ctx)
	return toolJSON(result)
}

func (s *MCPServer) handleReload(ctx context.Context, _ mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	if s.reloader == nil {
		return toolError("reloader not configured"), nil
	}

	if err := s.reloader.Reload(); err != nil {
		s.recordActivity("vclu_reload", "", false, start, err.Error(), ctx)
		return toolError(fmt.Sprintf("reload failed: %v", err)), nil
	}

	// The runtime can reload cleanly while a user module still fails to load —
	// reporting a bare success there hides a broken runtime from the caller.
	if failed := moduleLoadFailures(s.reloader); len(failed) > 0 {
		errs := moduleLoadSummary(failed)
		msg := fmt.Sprintf("Lua runtime reloaded, but %d user module(s) FAILED to load", len(failed))
		s.addAudit(ctx, "reload", "", nil, "runtime", false, msg)
		s.recordActivity("vclu_reload", "", false, start, strings.Join(errs, "; "), ctx)
		return toolJSON(map[string]any{
			"ok":            false,
			"message":       msg,
			"module_errors": errs,
		})
	}

	s.addAudit(ctx, "reload", "", nil, "runtime", true, "Lua reload via MCP")
	s.recordActivity("vclu_reload", "", true, start, "", ctx)
	return toolJSON(map[string]any{"ok": true, "message": "Lua runtime reloaded"})
}

func (s *MCPServer) handleRuntimeSchema(ctx context.Context, _ mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	schema := map[string]any{
		"env": "runtime",
		"objects": map[string]any{
			"RemoteSwitch (DOUT)": map[string]any{
				"methods": []string{"get(feature)", "set(feature,value)", "switchOn()", "switchOff()", "toggle()", "getValue()"},
				"note":    "Remote CLU binary output",
			},
			"RemoteDimmer (DIMMER)": map[string]any{
				"methods": []string{"get(feature)", "set(feature,value)", "switchOn()", "switchOff()", "toggle()", "setValue(value)", "getValue()"},
				"note":    "Remote CLU dimmer",
			},
			"RemoteRoller (ROLLER_SHUTTER)": map[string]any{
				"methods": []string{"get(feature)", "set(feature,value)", "open()", "close()", "stop()", "setPosition(pos)", "getValue()"},
				"note":    "Remote CLU roller shutter / cover",
			},
			"RemoteThermostat (THERMOSTAT)": map[string]any{
				"methods": []string{"getValue()", "getTarget()", "getSetpoint()", "setSetpoint(v)", "getState()", "getMode()", "start()", "stop()", "setMode(0|1|2)", "heatUp(deltaC, minutes)", "onChange(cb)"},
				"note":    "A CLU's Thermostat (class 18, THE…): value = temperature at its sensor, getTarget() = target in effect (with auto/holiday mode), setSetpoint writes PointValue; mode 0 set point, 1 holiday, 2 auto, 3 heat-up; start/stop, setMode and heatUp send the CLU's Start/Stop, Holiday/AutoMode Start/Stop and HeatUp. In the registry (add it to Grenton → Sync for values); the OM import and exposeRegistry() do not expose it unless the owner switched on \"Expose CLU thermostats\" on the Grenton page (vclu_registry lists it under not_exposed): expose(_:get(\"CLU….THE…\"), \"climate\", {name=..., area=...}) shows it in Home Assistant and Apple Home",
			},
			"RemoteScheduler (SCHEDULER)": map[string]any{
				"methods": []string{"week()", "setWeek(week, {version})", "getValue()", "getMin()", "getMax()", "getData()", "isRunning()", "nextChange()", "label(value, name)", "start()", "stop()", "readonly()", "refresh()"},
				"note":    "A CLU's Scheduler (class 16): a week plan in 15-minute steps (Data, feature 0) that sets its value (feature 2) and fires OnHarmonogram every 15 minutes. week() = the plan as the week tile has it (format 1, days mo..su, values as text with Min and Max, default Min); setWeek writes Data in the background only onto the plan it was made on and reads it back; label(0, 'off') names a value; readonly() refuses every change. Not exposed; shown with section:schedule(id, label, scheduler), which the myGrenton import places on it. The Data format is Object Manager's editor's, not yet checked on a real CLU",
			},
			"RemoteEventScheduler (EVENT_SCHEDULER)": map[string]any{
				"methods": []string{"getRules()", "getNextRule()", "getState()", "isRunning()", "addRule(rule)", "deleteRule(id)", "enableRule(id)", "disableRule(id)", "start()", "stop()", "readonly()", "refresh()"},
				"note":    "A CLU's EventScheduler (class 43): up to 16 rules, ids 1-16, that the CLU fires itself (its OnEvent); a rule is \"minute hour * * days\" (days * or 0-6 comma list, no ranges, no date). getRules() = {id, enabled, rule, minute, hour, days (nil: every day)} as last read (nil until the first read, read again after 30 s); changes return true or nil, reason (nothing sent when refused) and read the list again; readonly() refuses every change. Not exposed; shown with section:eventScheduler, which the myGrenton import places on it",
			},
			"RemotePresenceSensor (PRESENCE_SENSOR)": map[string]any{
				"methods": []string{"getValue()", "isActive()", "onChange(cb)"},
				"note":    "A Z-Wave CLU's PresenceSensor (class 40, PRE…), read only: 1 presence, 0 none, nil until reported (add it to Grenton → Sync for values). Exposed as occupancy; its timeout is set in Object Manager",
			},
			"VirtualSwitch (DOUT)": map[string]any{
				"constructor": "VirtualSwitch:new(name, {initial=0, persist=true|'key'})",
				"methods":     []string{"switchOn()", "switchOff()", "toggle()", "getValue()", "setValue(v)", "onChange(cb)"},
				"note":        "Software-only switch (no hardware)",
			},
			"VirtualDimmer (DIMMER)": map[string]any{
				"constructor": "VirtualDimmer:new(name, {initial=0, persist=true|'key'})",
				"methods":     []string{"switchOn()", "switchOff()", "toggle()", "getBrightness()", "setBrightness(pct)", "getValue()", "setValue(v)", "onChange(cb)"},
				"note":        "Software-only dimmer, brightness 0.0-1.0",
			},
			"VirtualCover (ROLLER)": map[string]any{
				"constructor": "VirtualCover:new(name, {initial=0, persist=true|'key'})",
				"methods":     []string{"open()", "close()", "stop()", "up()", "down()", "getPosition()", "setPosition(pos)", "onChange(cb)"},
				"note":        "Software-only cover, position 0 = closed .. 100 = open",
			},
			"VirtualSensor (DIN)": map[string]any{
				"constructor": "VirtualSensor:new(name, {initial=0, persist=true|'key'})",
				"methods":     []string{"getValue()", "isActive()", "onChange(cb)"},
				"note":        "Software-only binary sensor (read-only, set via updateState())",
			},
			"VirtualNumber (AnalogOUT)": map[string]any{
				"methods":     []string{"getValue()", "setValue(v)", "getMeta()", "onChange(cb)"},
				"constructor": "VirtualNumber:new(name, {min=n, max=n, step=n, unit='str', initial=n, persist=true|'key'})",
				"note":        "Numeric value with optional range/step validation. setValue() auto-clamps.",
			},
			"VirtualText (TEXT)": map[string]any{
				"methods":     []string{"getValue()", "setValue(v)", "onChange(cb)"},
				"constructor": "VirtualText:new(name, {initial='str', maxLength=n, persist=true|'key'})",
				"note":        "Text value. Display with :status() dashboard widget.",
			},
			"VirtualThermostat (THERMOSTAT)": map[string]any{
				"constructor": "VirtualThermostat:new(name, {source=obj|path, output=obj|path, hysteresis=0.5, direction='heat'|'cool', setpoint=21, holiday=16, min=5, max=35, staleAfter=900, maxOn=s, lease=s, persist=true|'key'})",
				"methods":     []string{"getValue()", "getTarget()", "getSetpoint()", "setSetpoint(v)", "getState()", "start()", "stop()", "getMode()", "setMode(0|1)", "getFault()", "getDirection()", "onChange(cb)"},
				"note":        "Switches output (switchOn/switchOff) by source temperature at target ± hysteresis; no source change for staleAfter s or on longer than maxOn: output off (getFault 'stale'/'maxOn'). Mode 0 set point, 1 holiday. Output switched off before a reload or stop, and starts off. lease (>= 30 s, Grenton DOUT/dimmer only): switchOn(lease ms) renewed every quarter, so the CLU switches it off when vCLU stops. Comfort control, not a safety device: see ai/examples.md 'What happens when'. Same interface as RemoteThermostat: expose(th, \"climate\", {...}), lib/panel menu:add",
			},
			"VirtualPresence (DIN)": map[string]any{
				"constructor": "VirtualPresence:new(name, {trigger={obj|path,...}, keep={obj|path,...}, door=obj|path, hold=300, doorGrace=10})",
				"methods":     []string{"getValue()", "isActive()", "onSwitchOn(cb)", "onSwitchOff(cb)", "getReason()", "getRemaining()", "getDuration()", "trigger(sec?)", "setOverride(1|0|nil)", "setHold(sec)", "getHold()", "onChange(cb)"},
				"note":        "Room presence: on while a trigger is active (1/true), or a keep source is active after a start, or the door (1 = open) is closed with someone seen inside after it closed (a trigger went 0->1, or one on at closing still on doorGrace s later; until it opens); off hold s after the last ends. keep never starts it. Starts empty, also after a reload. A light switched by the presence must not be its own keep source. expose(p, \"occupancy\", {...})",
			},
			"VirtualClick (CLICK)": map[string]any{
				"constructor": "VirtualClick:new(name)",
				"methods":     []string{"click(kind)", "getValue()"},
				"note":        "A button's presses: click('single'|'double'|'long') fires OnClick, OnDoubleClick or OnLongPress; getValue() is the last kind. expose(btn, \"click\", {kinds={...}}) is an HA event entity and an Apple Home programmable switch. Any object firing those events can be exposed as click, e.g. a Grenton DIN whose OnClick/OnLongPress call _:event(\"CLU….DIN….OnClick\") on vCLU. Not the same as \"button\" (a button to press from HA)",
			},
			"PluginSensor": map[string]any{
				"methods": []string{"get()", "onChange(cb)"},
				"note":    "Created via plugin:sensor(). NOT getValue()!",
			},
			"PluginControl": map[string]any{
				"methods": []string{"get()", "set(value)", "onChange(cb)"},
				"note":    "Created via plugin:control(). NOT getValue/setValue!",
			},
			"RemotePanel (PANEL)": map[string]any{
				"methods": []string{"beep(freq, ms, volume)", "displayOn()", "getButton(index)"},
				"note":    "Grenton Smart Panel screen from the OM import; draw it with require('lib/panel'), not with execute()",
			},
		},
		"smartPanel": map[string]any{
			"library": "local Panel = require('lib/panel'); Panel.new('PAN…') — the panel from the OM import by object id or name (Panel.new asserts when it is missing; check Panel.find(id) first to skip the module); Panel.new also restores click(), which the user.lua from Object Manager hides with an empty one. Panel.lang('pl') sets Polish texts; Panel.strings = {noChanges, cleaning, thermostat, now, set, on, off, open, closed, openShort, closedShort, coverOpen, coverClose, coverStop} are the library's own texts (English), set them in the module's language",
			"builder": "Panel.new(panel):buttons{tl='btn1',tr='btn2',bl='btn3',br='btn4'}:back('tr'):home(page):idle(page):sleepAfter(s):onGesture('up', fn):onProximity(fn)",
			"pages": map[string]any{
				"devices":    "menu:add(label?, obj|path, {kind, format, chart=false, history=false}?) picks the row by what the object is (Panel.kind: its expose() type, else its Grenton type): switch/light switches, dimmer edits brightness, cover opens a cover page (up opens, down closes, OK stops), temperature/humidity show the value and open a chart, a binary sensor opens its history; no label: the expose() name. menu:gate(label, obj|path, {open=1}) open/closed with history. Panel.floor(floor, {order, titles, kinds, skip}) is a menu of the areas exposed with that floor (expose(..., {area=..., floor=...})), each a Panel.area, empty ones left out. expose(..., {panel=false}) keeps an object off panels, panel=true puts it on whatever its kind. Panel.area(area|{areas}, {title, kinds, skip}) is a menu of what expose() put in that area (lights, dimmers, covers, temperature, humidity by default; switches such as pumps, gates and door openers only through kinds), filled each time it opens (devices a plugin exposes later show up; rows added by hand come after the devices); a readonly expose() shows the state only. Prefer these to building rows by hand",
				"menu":       "Panel.menu(title, {submenus}?):toggle(label, obj|'CLU….DOU…') (a path not in the registry adds no row):dimmer(label, obj|path) (0-100 by 10, 0 = OFF):number(label, getFn, setFn, {step,min,max,format,watch}):choice(label, getFn, setFn, {options}):value(label, obj|fn, format, page?) (OK opens page, e.g. a chart):submenu(label?, menu) (an empty menu adds no row; no label: its name):action(label, fn|page, {confirm=text}); a format is a string, fn(value) or a table {[0]='closed', [1]='open'}",
				"value":      "Panel.value(title, obj|fn, format)",
				"chart":      "Panel.chart(title, obj with history | fn returning changes newest first, {hours=12, format}) — hourly bars (time-weighted mean), up/down pick an hour (up = back), its time and value on the right; nil without history, so the menu row gets no OK",
				"history":    "Panel.history(title, obj with history | fn returning changes newest first, {count=10, format}) — the last changes as a list, newest first: time and date left, value right (keep the value short, ~5 characters); e.g. when a gate opened, opened from a menu value row; nil without history",
				"corners":    "Panel.corners{tl={label, obj|path|fn(panel)}, tr=..., bl=..., br=..., clock=true, draw=fn(screen, panel), every=60} — each corner one button (a device does what its row would: a light switches, a cover opens or closes; Panel.press(obj)), clock draws the time in the middle, no back; e.g. home with a room's lights and Menu; a corner with only a label keeps its LED off",
				"toggle":     "Panel.toggle(obj, title)",
				"thermostat": "menu:thermostat(label, obj|path, {readonly=true, step=0.5, min, max, format}) — a Grenton thermostat (RemoteThermostat): the row shows the temperature, OK opens a page with the target; readonly shows them without + and -, otherwise + and - write the set point in manual mode only (holiday/auto: the page shows; min/max bound them). Panel.thermostat{name, current=obj|fn, get=fn, set=fn|nil, step, min, max, format} for any other source; without set it only shows",
				"idle":       "Panel.idle{ {label, obj|fn, format}, ... } — clock and up to 3 values; any button opens home",
				"cleaning":   "Panel.cleaning(seconds) — inputs ignored, countdown",
				"own":        "Panel.register(name, factory): a page is {draw=function(screen, panel), keys={up={label,fn},down=…,ok=…}|fn, input=function(role, panel), watch={objs}, every=s}",
			},
			"screen":        "screen:text(x, y, s, font 1-3), textRight, textCenter, line, rule(y), point, icon(x, y, 'name' of a .bmp on the panel) — 128x64, fonts 10/14/28 px, y is the top, 15 characters",
			"helpers":       "panel:notify(text, {seconds, beep}), panel:open(page), panel:goBack(), panel:goHome(), panel:redraw(), panel:debounce(key, s, fn)",
			"objectManager": "every button event (OnClick 'btn1'..'btn4', OnLongPress 'btn1:long') calls click(panel or button id, input) on vCLU; an empty click() from OM in user.lua hides the runtime one, so the module sets click = RemotePanel.click",
			"sandbox":       "vclu_draft_test steps {\"click\": \"PAN…\", \"input\": \"btn3\"} then {\"advance\": 1}: the frame drawn is in clu_calls",
		},
		"tasmota": map[string]any{
			"library":   "local tasmota = require('lib/tasmota'); the topic is the device's Topic (Tasmota: Configuration → MQTT, e.g. tasmota_75088A); the library binds objects to the default MQTT client, expose() stays in the module",
			"objects":   "tasmota.switch(topic, {relay=2}) → VirtualSwitch (POWER<n>); tasmota.dimmer(topic) → VirtualDimmer (Dimmer 0..100 ↔ 0..1, 0 = POWER OFF); tasmota.sensor(topic, 'ENERGY.Power', {unit='W'}) → read-only VirtualNumber from tele/<topic>/SENSOR and Status 10 (expose it with readonly=true); the device keeps Tasmota's default Full Topic %prefix%/%topic%/",
			"behaviour": "state from stat/<topic>/POWER<n>, RESULT and tele/<topic>/STATE; a state from the device is never sent back as a command; the state is asked for on start, on MQTT connect and on LWT Online; a change from the device is recorded with actor device:<topic>",
			"helpers":   "tasmota.online(topic) (LWT); tasmota.devices() lists {topic, name, device, relays, lights, ip, mac} from Tasmota's own discovery (tasmota/discovery/<mac>/config), nothing is created from it",
			"sandbox":   "vclu_draft_test step {\"mqtt\": \"stat/<topic>/POWER\", \"payload\": \"ON\"} delivers a message; commands show as mqtt.publish in blocked_calls",
		},
		"dashboard": map[string]any{
			"builder":  "Dashboard.new(id):name():icon():columns():auth():pin():poll():theme():width('full'|'normal')",
			"live":     "a page gets values at once over a WebSocket after a state change or an action (every widget function is read again); poll(n) (default 2 s) re-reads what no state change shows (the time, a plain Lua variable), so keep a value that should show at once in a Virtual* object",
			"theme":    "theme({accent, background, cardBg, text, wallpaper}) or theme(fn returning that table): a function is called each time the page or the definition is served (an open page keeps its look until refreshed); an error or no table opens it without a theme",
			"width":    "width('full'): tiles edge to edge with an 8 px gutter (wall tablets), the home-screen app opens full screen; 'normal' (default) keeps wide screens centred at 1100 px; :columns(n) still sets the columns",
			"app":      "every dashboard has a manifest (/d/<id>/manifest.webmanifest: name and theme background only, no auth needed) and meta tags: Safari Share → Add to Home Screen (iPad), Chrome menu → Add to Home screen / Install app (Android) opens it without browser bars",
			"sections": "dash:header() first, then dash:section(name, icon, {columns=n, covers=true, visible=fn}) — covers=true: the header counts the section's covers open, moving and closed; section:group(label, icon, {visible=fn}) is a label inside a section; section:part('half'|'third'|'quarter'|'full') sets the part of a wide screen it takes (side by side, stacked on a phone; a third or quarter has at most 2 columns unless {columns=n}; dash:floor(...):part(p) sets it for each of the floor's sections); dash:header():side() puts the header in a column on the left of a wide screen (wall tablets)",
			"visible":  "opts.visible = function() -> bool on any widget, chip, room tile, cover group, section:group, dash:section and dash:floor (each of its sections): read on every poll, false or nil hides it (an error shows it, logged once); a hidden tile takes no room, a hidden group hides its label and the widgets after it up to the next group, a section or group with none of its widgets shown goes with its header; a hidden widget is not read and its actions are refused, a hidden room tile takes its room's widgets along, a hidden chart or calendar gets no data. It hides from the page, it is not access control: the definition still names hidden widgets, so secrets need :auth('session') or 'pin'. when(periods, fn) is different: time of day only, decided when the dashboard is built",
			"header":   "header:status/toggle/button/link as small chips, and header:chip(id, icon, fn, {color=string|fn, link=URL|'/path'|dashboard id, disabled=fn}) — fn() -> text, nil (chip hidden) or {text, icon, color}; header only",
			"rooms":    "section:area(area|{areas}, {kinds, skip={paths}}) fills the section with a widget per device expose() put in that area (expose(..., {area=..., floor=...})): light/switch/lock a toggle, dimmer a dimmer, RGB light a colour widget, a light or dimmer with getColorTemp/setColorTemp (kelvin) a colour temperature (always 2700-6500 K in kelvin; another range or mireds: section:colorTemp directly), cover a cover, temperature/humidity a status; kinds default light, dimmer, cover, temperature, humidity (switch and lock only through kinds); lights first, then covers, then by name; widget ids 'area:'..path (stable; actions use them); filled on every read, so devices exposed later show up; widgets added by hand come after them; a readonly expose() makes the widget disabled; a thermostat (expose(th, 'climate', {min, max})) only through kinds={'climate', ...} or dashboard=true, with the expose min/max (default 5-35). dash:floor(floor, {order, titles={[area]=title}, kinds, skip}) adds one section per area of that floor, empty ones left out. expose(..., {dashboard=false}) keeps an object off dashboards, dashboard=true adds one of the kinds with a widget (light, switch, dimmer, RGB light, cover, temperature, humidity, lock, climate) even outside kinds; other kinds get none and a log warning (independent of panel=). A dashboard with rooms gives whoever opens it control of everything exposed into those areas later, and MQTT/HomeKit/MCP access profiles do not apply to dashboards: use :auth('session') or 'pin', not the default 'public'. After dash:floor() start a section() before adding widgets. Prefer these to building room widgets by hand",
			"room":     "section:room(id, area|{areas}, {title, temperature=path|fn, humidity=path|fn, kinds, skip, icon, link=dashboard id|'/path'|http(s) URL, disabled, span, size, color}) — one tile per room: its name, 'N włączone' (lights, dimmers above 0, switches when shown) and 'N otwarte' (covers above 0 or moving), its temperature and humidity (default: the area's devices of that kind, the average of several, none left out; a path or a function for others); a tap opens the room's widgets (as section:area: same kinds, skip and ids 'area:'..path, '#n' when the area is also shown elsewhere) over the page, the ‹ button, Escape, a tap outside or the system back button closes it, full screen on phones; link opens that page instead; disabled also disables the room's widgets. dash:floor(floor, {rooms=true, order, titles, kinds, skip}) makes one section named after the floor with a room tile per area (ids 'area:@'..area); filled again only when what is exposed changes",
			"widgets": map[string]any{
				"toggle":         "section:toggle(id, label, icon, getValueFn, onToggleFn, opts) — opts.hold as on button",
				"slider":         "section:slider(id, label, min, max, getValueFn, onSetFn, opts)",
				"status":         "section:status(id, label, icon, getValueFn, unit, opts) — return a number (nil shows --), not a formatted string: opts.decimals (0-6) rounds it on the page, with the viewer's decimal separator (21,4 in Polish); opts.color may be function() -> color|nil, re-read on every poll",
				"button":         "section:button(id, label, icon, onTapFn, opts) — opts.confirm='text' (browser dialog) or opts.hold=true (800 ms) | 300-5000 ms: runs only after a press that long (ring on the icon, early release cancels; not with confirm); the endpoint refuses the action without the page's held flag, which stops stray taps and naive scripts, not a deliberate caller (use auth pin/session)",
				"gate":           "section:gate(id, label, {open=fn (required), close=fn?, stop=fn?, state=fn -> 'open'|'closed'|'opening'|'closing'|'moving'|nil, hold=true (default, 800 ms)|false|300-5000 ms, icon='door-closed', disabled, visible, span}) — a gate or lock: the state word and colour (open yellow, closed green, moving cyan), Open and Close held, Stop a tap; a missing close/stop hides its button; unknown options fail the build",
				"link":           "section:link(id, label, icon, url, opts)",
				"chart":          "section:chart(id, label, metricPath, {range='2h' (any duration: '30m', '24h', '7d'), unit, min, max (Y axis), fill=true, refresh=seconds, color, visible, span}) — a line of a metric() series, read by the page from /api/metrics/data",
				"select":         "section:select(id, label, icon, options, getValueFn, onSelectFn, opts) — options = {'A', 'B'} or {{value, label}, ...} (a list, not a function); onSelectFn(value) may return a toast text",
				"image":          "section:image(id, label, url|'media:<name>'|fn, {refresh=seconds, height=px, align='center'|'right', visible, span}); media:<name> is a picture of vclu_media_list, also in :theme({wallpaper=...}) and a player's artwork",
				"frame":          "section:frame(id, label, 'http(s)://...', {height=px (50-2000, default 300) | aspect='16:9', fullscreen=true, visible, span}) — another page (a Grafana panel, a device's page) in a sandboxed frame, loaded by the viewer's browser, not by vclu; never sent through vclu cloud (remote viewers and the apps do not see it); an http:// page is only a link in a panel served over https; not on a plugin's dashboard",
				"cover":          "section:cover(id, label, icon, fns, opts) — fns={getPosition,getState,open,close,stop,set?,getTilt?,setTilt?} (slat slider 0-90° with both)",
				"covers":         "section:covers(id, label, list, {icon, disabled, visible, span, size, color}) — one tile for several covers: list = covers or paths, _:byTag(...), or a function returning one (read each time); up/stop/down/position on each, 50 ms apart (a new movement or slat command drops the rest of the previous one of its kind, stop ends both), slats only on covers reporting getTilt; shows the counts and the average position",
				"dimmer":         "section:dimmer(id, label, icon, fns, opts) — fns={get?,set,switchOn?,switchOff?,isOn?}",
				"thermostat":     "section:thermostat(id, label, icon|nil, fns, {min=5, max=35, step=0.5, unit='°C', readonly, modes, disabled, visible, span, size, color}) — fns={getCurrent, getTarget, setTarget?, getState? (1/true on, 0/false off), getMode? (0 manual, 1 holiday, 2 schedule, 3 heat-up), setMode? (with opts.modes)} or a RemoteThermostat/VirtualThermostat (temperature getValue, target getTarget, setSetpoint, state, mode); current and target large, '--' until reported; - and + change the target by step, setTarget is called once 1 s after the last tap and the chosen value shows until the thermostat reports a new target (at most 90 s); no buttons without setTarget, with readonly=true, while readonly (a function) returns true (the tile says locked; it unlocks when it returns false), or while getMode is not 0 (a Grenton thermostat on holiday or schedule follows its own target); the endpoint refuses a set that is not a number within min..max, read-only or outside manual mode. Modes: a switch under the target (action 'mode'); a VirtualThermostat brings manual (0), holiday (1, no + and -) and 'off' (stop; another mode starts it again), opts.modes relabels or narrows them ({ {value=0, label='Komfort'}, {value='off', label='Stop'} }), modes=false hides the switch; a RemoteThermostat brings manual, holiday, schedule (2) and 'off'. A table of functions gets a switch with fns.getMode, fns.setMode(value) and opts.modes = { {value=number|string, label, icon?, readonly? (no + and - in this mode)}, ... } (in this order) or {[value]=label} (ordered by value: numbers, then manual, schedule, holiday, off); getMode returns one of the values. A schedule is the module's: keep the mode in a persisted value and let the calendar set the target while it is 'schedule' (ai/examples.md). readonly locks the switch too; unknown keys, duplicate values, modes without getMode/setMode or setMode without modes are errors when the dashboard is built",
				"color":          "section:color(id, label, icon, fns, opts) — fns={getColor,setColor,get?,set?,switchOn?,switchOff?,isOn?,getWhite?,setWhite?} or a RemoteRGBLight object, opts.presets=[{label,r,g,b}]",
				"colorTemp":      "section:colorTemp(id, label, fns, {min=2700, max=6500, step=50, unit='kelvin'|'mired', icon, disabled, visible, span, size, color}) — fns={getKelvin, setKelvin, isOn?, switchOn?, switchOff?, getBrightness?, setBrightness? (0-100)} or an object with getColorTemp/setColorTemp in kelvin; unit='mired' when the functions speak mireds (Zigbee color_temp: converted 1e6/x); a warm-to-cool gradient slider, '3000 K · ciepła' on the tile, a toggle and a brightness slider when fns have them; a set outside min..max is clamped, a reading outside is shown as it is. Two Grenton dimmers as warm and cold white: require('lib/cct').mix(warm, cold, {warm=2700, cold=6500}) gives these fns (brightness = their sum, kelvin = their ratio; switchOn brings back the last level and kelvin; commands at least 50 ms apart)",
				"player":         "section:player(id, label, src, {icon, disabled, visible, span, size, color}) — src = a MusicCast device (Plugin.getPlugin('@vclu/musiccast'):create{...}) or {getState=fn -> {playing, title, artist, album, artwork (http(s) URL), volume 0-100, muted, power, online}, play, pause, next, previous, setVolume(p), setMute(b), on, off}; a missing function hides its button; artwork is loaded by the browser from the device (LAN only, a note icon otherwise); two columns wide by default",
				"forecast":       "section:forecast(id, label, src, {days=1-7 (5), hours=0-48 (24, 0 hides the chart), unit='°C', icon, disabled, visible, span, size, color}) — src = the Weather plugin (Plugin.getPlugin('@vclu/weather')) or fn -> {days={{date='YYYY-MM-DD', iconName|icon, min, max, rain (mm), pop 0-1 or a percent above 1}}, hours={{at (unix s), temp, rain}}, updated? (unix s, shown as 'odświeżono HH:MM')} or nil (shows 'brak prognozy'); past days dropped in the house's zone; hours is a count: the current hour and hours-1 after it; a row of days and a temperature line over rain bars; two columns wide by default",
				"table":          "section:table(id, label, rowsFn, {columns={{key, label?, unit?, decimals? 0-6, align? 'left'|'right'}, ...} (required), sort=column key, desc=true (descending; with limit: the highest N), limit=1-200, color=fn(row, key) -> colour name|#hex|rgb()|hsl()|nil, icon='table', disabled, visible, span, size}) — rowsFn() -> a list {{key=value, ...}, ...} (keys 1..n, a map or holes are the tile's error) read on every poll (nil or {} shows 'brak danych'); cells are numbers (rounded to decimals, with unit), text, booleans (✓/—) or nil (empty), anything else or a row that fails to read is the tile's error; decimal text ('21.5', not hex) in a column with decimals is read as a number; sort is ascending (desc: descending) and stable, empties last both ways, text case-insensitive with digit runs as numbers, before limit, so the server's sort decides which rows limit keeps; the first 1000 rows are read, at most 200 sent; a header tap sorts on the page; on a phone each row is a card (first column as its title); unknown option or column keys fail the build; two columns wide by default",
				"gauge":          "section:gauge(id, label, getValueFn, {min=0, max=100, unit, decimals=0-6, style='arc'|'bar', thresholds={{value, color}, ...}, target=n|fn, icon, disabled, visible, span, size, color}) — a read-only value on a 240° arc (the number in the middle) or a horizontal bar (the number at its right); return a finite number or a decimal string (nil shows —; an error, NaN or anything else is the tile's error); thresholds ascending, from each value on the fill and the tile take its colour (accent, success, warning, danger, info, primary, #hex, rgb(), hsl(); warning and danger make the tile an alarm), color is the fill below the first; target draws a marker (a function is re-read on every poll, nil hides it); a value outside min..max is drawn at the end and shown as it is; unknown options and min >= max fail at build",
				"bars":           "section:bars(id, label, metricPath, {range='7d' (a duration up to '366d'), bucket='1h'|'1d'|'1w'|'1mo' (default '1h' below 2 days, '1d' up to 62, '1w' up to 182, else '1mo'; at most 744 bars), agg='avg'|'sum'|'max'|'min'|'delta', unit, decimals=0-6, color, compare=metricPath2 or a function, compareLabel, visible, span, size, refresh=seconds (>= 30)}) — metricPath may also be a function returning {{t=unix s, v=n}, ...} (up to 10000 samples, aggregated the same way, kept as long as the function keeps them: manual readings, a plugin's own data); one bar per hour or day of the house's zone (midnight to midnight, a DST day is 23 or 25 h), aggregated by the server from metric() samples, kept metrics.retentionDays in .vclu.json (default 7; days before it show 'brak danych', older ones from the cloud for metrics with cloud = true); avg = mean of the samples, sum depends on the sampling interval; delta = what a growing counter (kWh meter) added in the bar: a single bad reading (down, or a spike up) adds nothing, a value lower for 3 samples or an hour is a reset and counting goes on from it, a rise between bars is split between them by time, one across a gap longer than 1.5 bars is left out; compare draws a second bar beside each; an hour or day without samples is a gap, not 0; the newest bar is marked as still filling; the page reads only the widget's own series (/api/dashboard/<id>/bars?widget=), not the raw metric",
				"energy":         "section:energy(id, label, {pv=fn, grid=fn, battery=fn, batterySoc=fn, home=fn, unit='W'|'kW', invert={grid, battery}, today={pv, grid_import, grid_export, home}, icon, disabled, visible, span}) — each fn returns the power now (W; kW with unit='kW') or nil; pv >= 0, grid + from the grid / - to it, battery + charging / - discharging (invert flips one that counts the other way); a node without its fn is left out; home without one is pv + grid - battery (at least 0; PV nil counts as 0), a measured home scales the lines into it; today fns give kWh shown under the nodes; a failing or non-number fn shows '—' on its node only; nodes with dots on the lines between them, faster and thicker with more power; two columns wide by default",
				"scene":          "section:scene(id, label, function(s) ... end, {values=fn -> {name=number|boolean|text}, actions={name=fn(value)}, icon, visible, span, size, remote}) — a drawing the panel and the apps draw and animate (docs/scene-contract.md): s:size(w, h), s:bg(c), s:fog(c), s:i18n{en={...}}, s:rect{}, s:ellipse{}, s:path{d}, s:text{}, s:icon{name}, s:image{href='media:<name>'}, s:symbol(name) + s:use{symbol, params}, s:group{...} returns the group whose methods add children; node keys are the contract's (x, y, w, h, fill, stroke, sw, opacity, show, z, clip, behave, tap, drag), colours #hex or theme tokens ($accent, $text/80); Draw.bind(var, {map|range+to|range+colors|format, tween}) binds a property to a variable of values(); drawn once per definition, values read every poll; tap {action, arg, label, state, area} and drag {bind, action, axis, range, step, label, area} run actions[action](value) only with a value a region sends; every region needs a label; a mistake is the tile's error with the node's line (logged once), not a failed module; not in plugins' dashboards",
				"input":          "section:input(id, label, icon?, onSubmitFn, {placeholder, button='text' (default a send icon), maxLength=1-1000 (200), disabled, visible, span}) — a text field: onSubmitFn(text) gets it trimmed (empty not sent, longer refused by vclu); return false, 'message' (or nil, 'message') to refuse: shown under the field, the text stays; otherwise the field clears (a returned string is a toast)",
				"list":           "section:list(id, label, getItemsFn, {onToggle=fn(itemId, done), onDelete=fn(itemId), onAdd=fn(text) (as input's onSubmit), onEdit=fn(itemId, text) (as onAdd), placeholder, empty='—', icon='list-check', maxItems=1-1000 (100 shown), maxLength, disabled, visible, span}) — an editable list (a shopping list): getItemsFn() -> {{id=string|number (unique), label, done=bool?, note=string?}, ...} read on every poll and after each change; a checkbox only with onToggle, a delete button only with onDelete, a field below only with onAdd, a tap on an item's text edits it only with onEdit; an item id from the page must be one getItems gives now (compared as text), the function gets it as getItems gave it; done items struck through, order as given; keep the items in persist() to survive a restart",
				"latency":        "section:latency(id, label, icon?, {span, size}) — the page's round trip to vCLU, measured by the page (WebSocket ping, or a poll's time while it polls): '24 ms', red over 300 ms, 'offline' without a connection; no function, nothing in getValues; also in the header as a chip",
				"calendar":       "section:calendar(id, label, calendar or its id, {view='month'|'day', tags, schedules={ids} or true for all, holidays=true, namedays=false, sun=true, visible}) (what is off is not sent; a viewer hides the rest) — month grid, a tapped day shows the day with a 24 h bar per schedule; full width; on a calendar built with Calendar.new(id):editable():roles(...) who the roles allow (the same rules as a schedule widget) adds their own events in the day view (title, all day or from-to, once, every day or every week), changes and removes them, and skips or brings back a day of any event; an event added on a widget with tags gets them",
				"eventScheduler": "section:eventScheduler(id, label, scheduler, {span, visible, disabled, remote}) — the rules of a CLU's EventScheduler (_:get('CLU212345678.SCH0001'), a RemoteEventScheduler): time, days, a switch and a delete each, adding a rule (time and days), a switch for the whole scheduler; the rule that just fired is marked; refused input shows the reason, nothing sent; remote = 'readonly' or the object's readonly() hides the controls; two columns wide; not in the header nor a plugin's dashboard",
				"schedule":       "section:schedule(id, label, calendar or its id, scheduleId, {span, visible, disabled, remote, step}), or section:schedule(id, label, scheduler, {span, visible, disabled, remote}) on a CLU's RemoteScheduler (15-minute steps, a start/stop switch) — the week of an editable schedule (:schedule(...):editable()): seven rows of 24 h; who :roles() allows (and the cloud's owner and admins) taps Edit, paints values in steps of step minutes (5, 10, 15, 30 (default) or 60: 10 for watering) and saves; the house on a public page cannot edit a schedule with roles (auth('pin') or 'session' can); a device API client never; a save from another tab is a conflict, the page loads the current week; the module's other windows are listed as fixed; full width",
			},
			"opts":       "{ span=n, size='lg', color='#hex', disabled=function(), visible=function() }",
			"auth_types": "public | pin | session",
		},
		"calendar": map[string]any{
			"builder":  "Calendar.new(id):editable():roles('rodzice') (optional, right after new(): people may add their own events and skip days from a dashboard):name():holidays('pl'):location(lat, lon):notify(fn | obj with :send(e) | true: through Notify, sender calendar:<id> | false; none: reminders only fire on('reminder')):clock({wait=false}):daylight({from='sunrise', to='sunset', fallback={from='06:00', to='20:00'}}):event(id, opts):schedule(id, {default=v (required), values={v, ...} (required when the values are text; a window value not listed fails build()), title, colors={value=color}, {window, value=v}, ...}):build(); :schedule(...):editable():roles('rodzice') (or editable=true, roles={...} in its table) lets a dashboard change its weekly windows (every = weekdays, 'day' or 'weekend', hours 'HH:MM-HH:MM', value; first, then the fixed ones like every='holiday'; 'workday' is refused: use the weekdays and a holiday window; values required); remind needs a sign ('-12h' before, '+1h' after); workday/holiday need :holidays(); daylight's from/to are times as in rules ('sunrise+30m', 'dusk', '07:00'), the fallback fixed hours used without :location()",
			"rules":    "every='day'|'workday'|'weekend'|'holiday'|'mo'..'su'|{'mo','we'}|'month' (day=10|-1, on='first mo'|'last workday')|'year' (date='MM-DD', or month=10 with on='last su'); dates={'YYYY-MM-DD',...} (a published list of days); weeks|months|years=n with from; from, to, times; one-off date='YYYY-MM-DD' or 'a..b' (all day); time='HH:MM' | 'sunset-30m' | 'sunrise+15m' | 'dawn' | 'dusk' (needs location; none: all day), duration='6h' or hours='13:00-15:00' | {'sunset','sunrise'}; sun={azimuth={135,225}, elevation=15 | {low,high}} = the hours the sun stands there (shading by facade); except={dates or ranges}; moves={['date']='date'}",
			"event":    "opts: title, icon, tags, remind='-12h'|{...}, notify, catchup=true (start again after a restart or clock jump during it), jitter='15m'",
			"handlers": "cal:on('start'|'end'|'reminder'|'change'|'ready'|'edit', [id], fn) → unsubscribe; change gives (value, old), old nil the first time; edit fires after a change made while running: e = {calendar, id, kind='schedule'|'event', action='set'|'reset'|'add'|'update'|'remove'|'skip'|'unskip'|'pause'|'resume', version (schedules), date, from, to, title, origin, actor (who: cloud:<id>, user:<login>, dashboard:<id>, automation:module:<name>)} — e.g. a push with Cloud.notify",
			"queries":  "Calendar.get(id), cal:value(schedule), cal:nextChange(schedule) → {value, at}, cal:color(schedule[, value]), cal:segments(schedule, date | from, to), cal:between(from, to, {tags}) (dates or timestamps), cal:day(date) → {date, weekday, workday, holiday, holidayName, namedays, starts, ends}, cal:sun(date) → {sunrise, sunset, dawn, dusk, noon, dayLength} | {polar}, cal:sunPosition([ts]) → {azimuth, elevation}, cal:isActive(event), cal:isDay([ts]) / cal:isNight([ts]) (between daylight's from and to; polar day or night all day; from at or after to: night; nil until the clock is trusted), cal:next(event), cal:today({tags}), cal:upcoming(days, {tags}), cal:isWorkday(date), cal:isHoliday(date), cal:isReady(), cal:info()",
			"runtime":  "cal:add(opts) → id (saved), cal:update(id, opts) (a user event's fields again), cal:remove(id), cal:skip(id, date), cal:unskip(id, date), cal:pause('a..b', {tags}), cal:resume(), cal:paused(); editable schedules: cal:week(id) → {format=1, version, edited, by, at, week={mo={{from='06:00', to='08:00', value}}, ..., su}, fixed, values, default, colors, title, roles}, cal:setWeek(id, week, {version=n}) → new version (intervals in order, not overlapping, not the default, to up to '24:00', 48 a day; raises on a bad week or another version), cal:resetWeek(id, {version=n}) (back to the module's hours); saved in Persist, the value applies at once",
			"clock":    "nothing fires until NTP synchronised the clock (10 min at most, never before 2025); moments skipped by a clock jump do not fire; the sandbox's virtual clock drives it on advance",
		},
		"notifications": map[string]any{
			"on":      "Notifications.on(function(n) ... end) → unsubscribe; n = {id, kind 'state'|'event', source " + luaNotifySources() + ", level 'info'|'warning'|'error', key, msg, params (msg and params are stable: e.g. 'notify.login.failed' with params.ip), title, body (English), detail (raw text or nil), count, first, last (RFC 3339), link, resolved}",
			"when":    "a new entry of the panel's bell, its count reaching 10 or 100, a state that is over (resolved=true); never errors from the log, nothing from before a reload; runs as origin 'system'",
			"forward": "Notifications.on(function(n) if not n.resolved and n.level ~= 'info' then Cloud.notify{title=n.title, body=n.body, tag=n.key} end end)",
			"sandbox": "vclu_draft_test delivers no notifications",
			"send":    "Notify.send(title, body) (sender 'general') or Notify.new(title):body(s):priority('normal'|'high'):tag(t):open(dashboardId):actions{{label, run=function(who) end, roles}} (push only):from('alarm'):send() → id | nil, why; a sender never names a channel; Cloud.notify is the sender 'general' (its to narrows the push); 5 a minute, 30 an hour per sender",
			"channel": "Notify.channel('email_jan', {label='E-mail Jana', send=function(msg) ... return true end}) → id; msg = {id, title, body, priority, tag, link ('/d/<id>'), from (the sender)}; return true when delivered, or false and why; anything but true (nil too) is a failure, tried once more after 10 s; a channel knows where it delivers: one recipient more is one channel more; built in: 'push' (every member in the app), 'push:admins'; plugins' channels are '<plugin id>:<name>'",
			"route":   "Notify.route(sender, {'push', '@vclu/telegram:rodzina', {'email_jan', high=true}}) — sender 'general', a :from() id, 'plugin:<id>', 'calendar:<id>', 'system:maxOn'; high=true: high priority only; a route set on the Powiadomienia page wins over the code's; no route: a push to every member (a plugin: 'push:admins'); the user may mute a sender there (silent, high priority too); the live part of this schema, 'notify', has the routes in effect",
			"test":    "vclu_draft_test sends nothing: blocked_calls has a 'notify' entry per notification with the channels it would go to by the code's route or the default (the page's routes are not seen there)",
		},
		"crypto": map[string]any{
			"Crypto": "binary in and out as Lua strings: sha256(s), sha1(s), md5(s), hmac('sha256'|'sha1'|'md5', key, s); aesGcmEncrypt(key, nonce12, plain[, aad]) → cipher..tag16, aesGcmDecrypt(...) → plain | nil, err; aesEcbEncrypt/Decrypt(key, s[, 'pkcs7'|'none']), aesCbcEncrypt/Decrypt(key, iv16, s[, padding]) (bad padding raises; it does not detect a wrong key); random(1..1024); toHex, fromHex, toBase64(s[, urlSafe]), fromBase64 → nil, err on bad input; keys 16/24/32 bytes",
			"bit":    "subset of LuaJIT BitOp, 32-bit signed: band, bor, bxor, bnot, lshift, rshift, arshift, tohex(x[, n]); no tobit/rol/ror/bswap",
			"note":   "modules and plugins (API 1 and 2), no permission",
		},
		"pluginAPI": map[string]any{
			"getPlugin": "Plugin.getPlugin('@vclu/name')",
			"sensors":   "plugin:get('id') → obj with :get()",
			"controls":  "plugin:get('id') → obj with :get() and :set(value)",
			"expose":    "expose(obj, type, { name, path, area, description }); a meter reading as power (W, kW), energy (kWh, Wh, MWh), voltage (V, mV, kV) or current (A, mA), unit = one of them, else the object's: a read-only HA sensor with device_class and state_class (the Energy dashboard), not in HomeKit; a button's presses as click (kinds = {'single','double','long'}, a subset): an HA event entity and an Apple Home programmable switch, no state, no commands",
			"apps": "in a plugin (no permission): plugin:dashboard(id) → the builder of Dashboard.new at /d/<shortId>_<id> ('-' as '_'), " +
				"id declared in plugin.json \"dashboards\" (API 2), auth 'session' or 'pin' only (no public, pin code, remote or roles: those are the user's, pluginDashboards), " +
				"its callbacks run as the plugin, no area/floor/room/covers/calendar/schedule/chart/bars, an id taken by a module or another plugin is refused; " +
				"plugin:action(name, fn(params) → result | nil, err) for an action declared in plugin.json \"actions\" ({name, description = text|{pl, en}, " +
				"params = {p = {type = 'string'|'number'|'boolean', description, required}}, confirm}), at most 32, params checked (unknown refused, strings up to 1000 characters); " +
				"confirm: true runs only once the user agreed (vclu_app_action confirmed); agents call them with vclu_app_actions / vclu_app_action, " +
				"HTTP GET /api/plugins/actions, POST /api/plugins/:id/actions/:name. Both go when the plugin stops",
			"login": "in a plugin (no permission): plugin:login(function(cfg, show, done) ... end) gives the wizard a Sign in button; " +
				"show{qr = text} (≤1024 bytes, vclu draws the QR) or show{code = 'ABCD-1234', url = 'https://...'} (OAuth device code, RFC 8628), optional hint; " +
				"a later show replaces it; done({name = 'text', ...}) saves up to 16 secrets, read with plugin:secret(name), never shown; done(nil, err) shows err; " +
				"one at a time, 5 minutes, cancel or a stopped plugin ends it and later calls change nothing",
			"pluginDashboards": "in a module (never a plugin), the chain of Dashboard.new for who opens a dashboard the plugin declares (plugins[].dashboards below): " +
				"Plugin.getPlugin('@vclu/zakupy'):dashboard('lista'):name('Zakupy'):icon('cart'):auth('session'|'pin'|'public'|'off'):pin('1234')" +
				":remote({pin = bool, lan = true (only at home; the only lan for now)}):roles('domownicy', ...) — no widgets, no :build(); each call applies at once, a new chain replaces the last; " +
				"'off' = not served, not listed; a PIN asked for and not given keeps it closed; without :roles() every member sees it in the app; " +
				"kept over a plugin reload, gone on Lua reload (the module runs it again); the plugin wizard's Dashboards step writes it to modules/plugins/<ns>__<id>.lua",
		},
		"filesystem": map[string]any{
			"autoLoaded":     "modules/*.lua flat files only",
			"subdirectories": "Must add require('subdir/file') to modules/init.lua",
			"plugins":        "plugins/{safe-name}/init.lua — read-only via vclu_read_file",
		},
	}

	// Dynamic: build plugins array from config + plugin.json
	installed := s.config.GetInstalledPlugins()
	actions := s.appActionsByPlugin()
	if len(installed) > 0 {
		var pluginsInfo []map[string]any
		for _, p := range installed {
			info := map[string]any{
				"id":      p.ID,
				"version": p.Version,
				"enabled": p.Enabled,
			}

			// Try to read exports from plugin.json
			if s.files != nil {
				safeName := safePluginDirName(p.ID)
				content, err := s.files.ReadFile("plugins/" + safeName + "/plugin.json")
				if err == nil {
					var manifest map[string]any
					if json.Unmarshal([]byte(content), &manifest) == nil {
						if d, ok := manifest["dashboards"].([]any); ok && len(d) > 0 {
							info["dashboards"] = d // ids for Plugin.getPlugin(id):dashboard(id) in a module
						}
						if exports, ok := manifest["exports"].(map[string]any); ok {
							if sensors, ok := exports["sensors"]; ok {
								info["sensors"] = sensors
							}
							if controls, ok := exports["controls"]; ok {
								info["controls"] = controls
							}
						}
					}
				}
			}

			if a := actions[p.ID]; len(a) > 0 {
				info["actions"] = a
			}
			pluginsInfo = append(pluginsInfo, info)
		}
		schema["plugins"] = pluginsInfo
	}

	if live := s.notifyLive(); live != nil {
		schema["notify"] = live
	}

	s.recordActivity("vclu_runtime_schema", "", true, start, "", ctx)
	return toolJSON(schema)
}

// appActionsByPlugin: the running plugins' actions by plugin id (vclu_app_actions has them too)
func (s *MCPServer) appActionsByPlugin() map[string][]plugins.Action {
	out := map[string][]plugins.Action{}
	if s.executor == nil {
		return out
	}
	raw, err := s.executor.Execute(plugins.ListActionsScript(""))
	if err != nil {
		return out
	}
	list, _ := plugins.ParseActions(raw)
	for _, a := range list {
		out[a.Plugin] = append(out[a.Plugin], a)
	}
	return out
}

// safePluginDirName converts a plugin ID to its safe directory name.
// "@vclu/weather" -> "vclu--weather", "weather" -> "weather"
func safePluginDirName(fullID string) string {
	fullID = strings.TrimPrefix(fullID, "@")
	parts := strings.SplitN(fullID, "/", 2)
	if len(parts) == 2 {
		return parts[0] + "--" + parts[1]
	}
	return fullID
}

func (s *MCPServer) handleRegistry(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}

	// Pass full filter object as JSON to Lua
	args := req.GetArguments()
	filterJSON := ""
	if filter, ok := args["filter"].(map[string]any); ok {
		if b, err := json.Marshal(filter); err == nil {
			filterJSON = string(b)
		}
	}

	devices, err := s.devices.ListDevices(ctx, filterJSON)
	if err != nil {
		s.recordActivity("vclu_registry", "", false, start, err.Error(), ctx)
		return toolError(err.Error()), nil
	}

	// Filter by ACL
	var visible []Device
	for _, d := range devices {
		if s.botCanRead(ctx, d.Path) {
			if !s.botCanControl(ctx, d.Path) {
				d.Readonly = true
			}
			visible = append(visible, d)
		}
	}

	out := map[string]any{
		"env":     "runtime",
		"devices": visible,
		"count":   len(visible),
	}
	if list, n := s.notExposed(ctx, args["filter"]); n > 0 {
		out["not_exposed"] = list
		out["not_exposed_count"] = n
	}

	s.recordActivity("vclu_registry", "", true, start, "", ctx)
	return toolJSON(out)
}

// maxNotExposed caps vclu_registry's not_exposed list; not_exposed_count gives them all.
const maxNotExposed = 100

// notExposed lists the OM objects nothing exposes that the bot may read, with a line of Lua
// exposing each, and their count. Filtered like the devices: area, group and tag match none.
func (s *MCPServer) notExposed(ctx context.Context, filterArg any) ([]NotExposed, int) {
	filter, _ := filterArg.(map[string]any)
	if strArg(filter["area"]) != "" || strArg(filter["group"]) != "" || strArg(filter["tag"]) != "" {
		return nil, 0
	}
	all, err := s.devices.ListNotExposed(ctx)
	if err != nil {
		return nil, 0
	}
	typ, text := strArg(filter["type"]), strings.ToLower(strArg(filter["text"]))
	var list []NotExposed
	n := 0
	for _, o := range all {
		if typ != "" && o.Type != typ {
			continue
		}
		if text != "" && !strings.Contains(strings.ToLower(o.Path+" "+o.Name), text) {
			continue
		}
		// the path it will have once exposed: the profile judges it as it will then
		if !s.botCanRead(ctx, o.Path) {
			continue
		}
		n++
		if len(list) < maxNotExposed {
			o.Hint = exposeHint(o)
			list = append(list, o)
		}
	}
	return list, n
}

// exposeHint is a line of Lua that exposes o under its registry path.
func exposeHint(o NotExposed) string {
	if o.Type == "" {
		return fmt.Sprintf("no expose type; use it from a module: _:get(%q)", o.Path)
	}
	name := o.Name
	if name == "" {
		name = o.Path
	}
	return fmt.Sprintf(`expose(_:get(%q), %q, { name = %q, area = "<room>" })`, o.Path, o.Type, name)
}

func strArg(v any) string {
	s, _ := v.(string)
	return s
}

// luaNotifySources are the sources Notifications.on handlers get, as 'a'|'b'.
func luaNotifySources() string {
	ids := notify.LuaSources()
	for i, id := range ids {
		ids[i] = "'" + id + "'"
	}
	return strings.Join(ids, "|")
}
