package mcp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/logstream"
	"github.com/Domktorymysli/vclu/pkg/lua"
	mcplib "github.com/mark3labs/mcp-go/mcp"
)

// Contract "MCP dev tool answers": what an agent gets from vclu_logs and vclu_dashboards
// without arguments, and how it asks for more (see CONTRIBUTING.md).

// devCall calls a dev tool as a bot with sandbox access and decodes the answer.
func devCall(t *testing.T, h func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error), args map[string]any) map[string]any {
	t.Helper()
	res, err := h(devBotCtx(false), makeCallRequest(args))
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("tool error: %s", extractText(t, res))
	}
	return parseJSON(t, res)
}

// newLogServer feeds lines through a real LogStream, as the log package parses them.
func newLogServer(t *testing.T, lines ...string) *MCPServer {
	t.Helper()
	ls := logstream.NewLogStream(io.Discard, 2000)
	for _, l := range lines {
		if _, err := ls.Write([]byte(l + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	srv := phase2Harness(nil, nil)
	srv.SetLogProvider(ls)
	return srv
}

func logEntries(t *testing.T, m map[string]any) []map[string]any {
	t.Helper()
	list, ok := m["logs"].([]any)
	if !ok {
		t.Fatalf("logs: want array, got %T", m["logs"])
	}
	out := make([]map[string]any, len(list))
	for i, e := range list {
		out[i] = e.(map[string]any)
	}
	return out
}

func TestContract_MCPLogs_DefaultHidesDebug(t *testing.T) {
	ls := logstream.NewLogStream(io.Discard, 2000)
	srv := phase2Harness(nil, nil)
	srv.SetLogProvider(ls)
	write := func() {
		for i := 0; i < 300; i++ {
			for _, l := range []string{
				fmt.Sprintf("2026/10/27 21:00:00 [DEBUG] MQTT publish vclu/state/x %d", i),
				fmt.Sprintf("2026/10/27 21:00:00 [INFO] module salon: tick %d", i),
			} {
				if _, err := ls.Write([]byte(l + "\n")); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	write()

	plain := devCall(t, srv.handleLogs, nil)
	got := logEntries(t, plain)
	if len(got) != defaultLogLimit {
		t.Errorf("default answer has %d entries, want %d", len(got), defaultLogLimit)
	}
	for _, e := range got {
		if e["level"] == "debug" || strings.Contains(e["message"].(string), "MQTT publish") {
			t.Fatalf("debug entry without level: debug: %v", e)
		}
	}
	if plain["note"] != nil || plain["debug_until"] != nil || !ls.DebugUntil().IsZero() {
		t.Errorf("an answer without level debug started the window: %v", plain)
	}

	// a refused call opens no window
	if res, err := srv.handleLogs(devBotCtx(false), makeCallRequest(map[string]any{"level": "debug", "filter": "("})); err != nil || !res.IsError || !ls.DebugUntil().IsZero() {
		t.Fatalf("invalid filter: %v, window %v", err, ls.DebugUntil())
	}

	// the first call with level debug has none yet and says it started them now
	first := devCall(t, srv.handleLogs, map[string]any{"level": "debug"})
	note, _ := first["note"].(string)
	if !strings.Contains(note, "15 minutes") || first["debug_until"] == nil || ls.DebugUntil().IsZero() {
		t.Errorf("first debug call: note %q, debug_until %v", note, first["debug_until"])
	}
	for _, e := range logEntries(t, first) {
		if e["level"] == "debug" {
			t.Fatalf("debug entry from before the request: %v", e)
		}
	}

	write()
	second := devCall(t, srv.handleLogs, map[string]any{"level": "debug"})
	if second["note"] != nil {
		t.Errorf("second debug call inside the window has a note: %v", second["note"])
	}
	found := false
	for _, e := range logEntries(t, second) {
		if e["level"] == "debug" {
			found = true
		}
	}
	if !found {
		t.Error(`level: "debug" returns no debug entries inside the window`)
	}
}

// At the default stdout level a debug line kept on request is off stdout but in vclu_logs.
func TestContract_MCPLogs_DebugOffStdout(t *testing.T) {
	var stdout bytes.Buffer
	ls := logstream.NewLogStream(&stdout, 100)
	ls.KeepDebug()
	for _, l := range []string{
		"2026/11/09 21:00:00 [DEBUG] [CLIENT-REPORT] from 10.0.0.2 session=5 values={1}",
		"2026/11/09 21:00:00 [INFO] module salon: tick",
	} {
		if _, err := ls.Write([]byte(l + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	srv := phase2Harness(nil, nil)
	srv.SetLogProvider(ls)

	if strings.Contains(stdout.String(), "CLIENT-REPORT") || !strings.Contains(stdout.String(), "tick") {
		t.Errorf("stdout at the default level:\n%s", stdout.String())
	}
	found := false
	for _, e := range logEntries(t, devCall(t, srv.handleLogs, map[string]any{"level": "debug"})) {
		if e["level"] == "debug" && strings.Contains(e["message"].(string), "CLIENT-REPORT") {
			found = true
		}
	}
	if !found {
		t.Error(`level: "debug" does not return the debug line kept off stdout`)
	}
}

// Identical consecutive lines come as one entry with the count of repeats.
func TestContract_MCPLogs_RepeatsCollapsed(t *testing.T) {
	var lines []string
	for i := 0; i < 12; i++ {
		lines = append(lines, "2026/10/27 21:00:00 [WARN] satel: ETHM-1 busy")
	}
	lines = append(lines, "2026/10/27 21:00:01 [INFO] module salon: started")
	srv := newLogServer(t, lines...)

	got := logEntries(t, devCall(t, srv.handleLogs, nil))
	if len(got) != 2 {
		t.Fatalf("want 2 entries, got %d: %v", len(got), got)
	}
	if got[1]["message"] != "satel: ETHM-1 busy" || got[1]["repeated"] != 12.0 {
		t.Errorf("collapsed entry = %v, want the message with repeated 12", got[1])
	}
	if _, ok := got[0]["repeated"]; ok {
		t.Errorf("a single line has repeated: %v", got[0])
	}
}

// newDashboardServer runs the real Lua runtime behind vclu_dashboards.
func newDashboardServer(t *testing.T) *MCPServer {
	t.Helper()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(`
		local lamp = VirtualSwitch:new("lamp")
		expose(lamp, "light", { path = "gab.l", name = "Lampa", area = "Gabinet" })
		Dashboard.new("biuro"):name("Biuro"):section("S")
			:room("gab", "Gabinet")
			:toggle("x", "X", "power", function() return false end, function() end)
			:build()
		Dashboard.new("start"):name("Start"):section("A")
			:toggle("y", "Y", "power", function() return false end, function() end)
			:build()
	`); err != nil {
		t.Fatal(err)
	}
	return phase2Harness(engine, nil)
}

func TestContract_MCPDashboards_ListWithoutWidgets(t *testing.T) {
	srv := newDashboardServer(t)
	m := devCall(t, srv.handleDashboards, nil)
	list, ok := m["dashboards"].([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("dashboards = %v", m["dashboards"])
	}
	first := list[0].(map[string]any)
	if first["id"] != "biuro" || first["name"] != "Biuro" || first["widgetCount"] != 2.0 {
		t.Errorf("first dashboard = %v", first)
	}
	if _, ok := first["auth"]; !ok {
		t.Errorf("no auth in %v", first)
	}
	for _, d := range list {
		if _, ok := d.(map[string]any)["widgets"]; ok {
			t.Errorf("list without id has widgets: %v", d)
		}
	}
}

func TestContract_MCPDashboards_ByID(t *testing.T) {
	srv := newDashboardServer(t)
	m := devCall(t, srv.handleDashboards, map[string]any{"id": "biuro"})
	d, ok := m["dashboard"].(map[string]any)
	if !ok {
		t.Fatalf("dashboard = %v", m["dashboard"])
	}
	widgets, _ := d["widgets"].([]any)
	var ids []string
	for _, w := range widgets {
		ids = append(ids, w.(map[string]any)["id"].(string))
	}
	// the room tile, not the room's own widgets
	if strings.Join(ids, ",") != "gab,x" {
		t.Errorf("widgets = %v, want gab,x", ids)
	}

	res, err := srv.handleDashboards(devBotCtx(false), makeCallRequest(map[string]any{"id": "nope"}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(extractText(t, res), "nope") {
		t.Errorf("unknown id: %s", extractText(t, res))
	}
}
