package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/config"
)

type automationHost struct{}

func (automationHost) Describe(paths []string) map[string]automation.DeviceInfo {
	out := map[string]automation.DeviceInfo{}
	for _, p := range paths {
		out[p] = automation.DeviceInfo{Value: 0.0, Methods: []string{"switchOn"}}
	}
	return out
}

func (automationHost) Apply(string, automation.Intent) error { return nil }

func newAutomationServer(t *testing.T) *MCPServer {
	t.Helper()
	e, err := automation.New(automation.Options{
		Dir: t.TempDir(), Host: automationHost{},
		Access: func(string, string) string { return automation.LevelFull },
	})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go e.Run(stop)
	t.Cleanup(func() { close(stop) })
	h := newTestHarness()
	h.server.SetAutomations(e)
	return h.server
}

var ganek = map[string]any{
	"id": "ganek",
	"code": `local lampa, czujnik = device("CLU1->DOU0001"), device("CLU1->DIN0001")
on(czujnik, function(v) if v == 1 then set(lampa, 1) end end)`,
	"text": "zapal ganek, gdy ruch",
}

func TestAutomationToolsPutAndList(t *testing.T) {
	srv := newAutomationServer(t)

	dry := map[string]any{"dry_run": true, "steps": []any{map[string]any{"after": 60.0, "path": "CLU1->DIN0001", "value": 1.0}}}
	for k, v := range ganek {
		dry[k] = v
	}
	out := callTool(t, srv.handleAutomationPut, dry)
	sim := out["simulation"].(map[string]any)
	if out["saved"] != false || len(sim["runs"].([]any)) != 1 {
		t.Fatalf("dry run: %v", out)
	}
	if list := callTool(t, srv.handleAutomations, nil)["automations"].([]any); len(list) != 0 {
		t.Fatalf("dry run saved: %v", list)
	}

	out = callTool(t, srv.handleAutomationPut, ganek)
	if out["saved"] != true || out["enabled"] != true {
		t.Fatalf("put: %v", out)
	}
	list := callTool(t, srv.handleAutomations, nil)["automations"].([]any)
	first := list[0].(map[string]any)
	if first["status"] != "on" || first["author"] != "agent:test-bot" {
		t.Fatalf("list: %v", first)
	}
	if d := callTool(t, srv.handleAutomations, map[string]any{"id": "ganek"}); !strings.Contains(d["code"].(string), "set(lampa, 1)") {
		t.Fatalf("detail: %v", d)
	}
}

func TestAutomationToolsOnlyOwn(t *testing.T) {
	srv := newAutomationServer(t)
	callTool(t, srv.handleAutomationPut, ganek)

	other := context.WithValue(context.Background(), botKey, &config.MCPBot{ID: "inny", Profiles: []string{"full-access"}})
	for name, call := range map[string]func() (bool, string){
		"put": func() (bool, string) {
			r, _ := srv.handleAutomationPut(other, makeCallRequest(ganek))
			return r.IsError, extractText(t, r)
		},
		"set": func() (bool, string) {
			r, _ := srv.handleAutomationSet(other, makeCallRequest(map[string]any{"id": "ganek", "enabled": false}))
			return r.IsError, extractText(t, r)
		},
		"delete": func() (bool, string) {
			r, _ := srv.handleAutomationDelete(other, makeCallRequest(map[string]any{"id": "ganek"}))
			return r.IsError, extractText(t, r)
		},
	} {
		if isErr, text := call(); !isErr || !strings.Contains(text, "written by agent:test-bot") {
			t.Errorf("%s by another bot: %s", name, text)
		}
	}

	r, _ := srv.handleAutomations(context.Background(), makeCallRequest(nil))
	if !r.IsError {
		t.Error("listed without a bot")
	}
}

func TestAutomationToolsSetAndDelete(t *testing.T) {
	srv := newAutomationServer(t)
	callTool(t, srv.handleAutomationPut, ganek)
	if out := callTool(t, srv.handleAutomationSet, map[string]any{"id": "ganek", "enabled": false}); out["status"] != "off" {
		t.Fatalf("set: %v", out)
	}
	// Pausing everyone's automations needs a bot trusted with the sandbox.
	if r, _ := srv.handleAutomationSet(botCtx(), makeCallRequest(map[string]any{"pause_all": true})); !r.IsError {
		t.Fatal("paused without Dev Mode")
	}
	srv.config.(*mockConfigProvider).devMode = true
	dev := context.WithValue(context.Background(), botKey, &config.MCPBot{ID: "test-bot", Profiles: []string{"full-access"}, DevMode: true})
	if r, _ := srv.handleAutomationSet(dev, makeCallRequest(map[string]any{"pause_all": true})); r.IsError {
		t.Fatalf("pause: %s", extractText(t, r))
	}
	if out := callTool(t, srv.handleAutomations, nil); out["paused_all"] != true {
		t.Fatalf("pause: %v", out)
	}
	callTool(t, srv.handleAutomationDelete, map[string]any{"id": "ganek"})
	if list := callTool(t, srv.handleAutomations, nil)["automations"].([]any); len(list) != 0 {
		t.Fatalf("after delete: %v", list)
	}
}

func TestAutomationToolsBadInput(t *testing.T) {
	srv := newAutomationServer(t)
	for name, args := range map[string]map[string]any{
		"bad id":    {"id": "../x", "code": "every(60, function() end)"},
		"ends_runs": {"id": "a", "code": "every(60, function() end)", "ends_runs": 0.5},
		"ends_at":   {"id": "a", "code": "every(60, function() end)", "ends_at": "jutro"},
		"step":      {"id": "a", "code": "every(60, function() end)", "steps": []any{map[string]any{"after": 1.0}}},
	} {
		r, _ := srv.handleAutomationPut(botCtx(), makeCallRequest(args))
		out := extractText(t, r)
		if !r.IsError && !strings.Contains(out, `"error"`) {
			t.Errorf("%s accepted: %s", name, out)
		}
	}
}

// A bot sees its own automations and those whose devices it may all read.
func TestAutomationToolsListByAccess(t *testing.T) {
	srv := newAutomationServer(t)
	callTool(t, srv.handleAutomationPut, ganek)
	hidden := map[string]any{"id": "ukryta", "code": `local z = device("CLU.HIDDEN")
on(z, function(v) end)`}
	callTool(t, srv.handleAutomationPut, hidden)

	other := context.WithValue(context.Background(), botKey, &config.MCPBot{ID: "inny", Profiles: []string{"full-access"}})
	r, _ := srv.handleAutomations(other, makeCallRequest(nil))
	text := extractText(t, r)
	if !strings.Contains(text, `"ganek"`) || strings.Contains(text, "ukryta") {
		t.Fatalf("another bot's list: %s", text)
	}
	if r, _ := srv.handleAutomations(other, makeCallRequest(map[string]any{"id": "ukryta"})); !r.IsError {
		t.Fatalf("detail of one it may not see: %s", extractText(t, r))
	}
	if list := callTool(t, srv.handleAutomations, nil)["automations"].([]any); len(list) != 2 {
		t.Fatalf("its author's list: %v", list)
	}
}

// rpc sends one JSON-RPC message through the MCP server, as a bot over HTTP would.
func rpc(t *testing.T, srv *MCPServer, bot *config.MCPBot, method string, params map[string]any) map[string]any {
	t.Helper()
	ctx := context.WithValue(context.Background(), botKey, bot)
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	out, _ := json.Marshal(srv.server.HandleMessage(ctx, raw))
	var res map[string]any
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func toolNames(t *testing.T, srv *MCPServer, bot *config.MCPBot) map[string]bool {
	t.Helper()
	res := rpc(t, srv, bot, "tools/list", map[string]any{})
	names := map[string]bool{}
	for _, tool := range res["result"].(map[string]any)["tools"].([]any) {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	return names
}

// callRefused: the gate refused the call, not the tool itself.
func callRefused(t *testing.T, srv *MCPServer, bot *config.MCPBot, name string, args map[string]any) bool {
	t.Helper()
	res := rpc(t, srv, bot, "tools/call", map[string]any{"name": name, "arguments": args})
	raw, _ := json.Marshal(res["result"])
	return strings.Contains(string(raw), "automations are off for this home or this bot") ||
		strings.Contains(string(raw), "this bot may only write automations")
}

// A bot set to off gets no automation tools, one set to only gets them and reading devices,
// nothing else; with the home's switch off nobody gets them.
func TestAutomationToolsPerBot(t *testing.T) {
	srv := newAutomationServer(t)
	on := &config.MCPBot{ID: "on", Profiles: []string{"full-access"}}
	off := &config.MCPBot{ID: "off", Profiles: []string{"full-access"}, Automations: config.BotAutomationsOff}
	only := &config.MCPBot{ID: "only", Profiles: []string{"full-access"}, Automations: config.BotAutomationsOnly, DevMode: true}

	if n := toolNames(t, srv, on); !n["vclu_automation_put"] || !n["vclu_device_set"] {
		t.Fatalf("on: %v", n)
	}
	if n := toolNames(t, srv, off); n["vclu_automation_put"] || n["vclu_automations"] || !n["vclu_device_set"] {
		t.Fatalf("off: %v", n)
	}
	n := toolNames(t, srv, only)
	for _, want := range []string{"vclu_automations", "vclu_automation_put", "vclu_automation_set", "vclu_automation_delete", "vclu_devices", "vclu_device_get", "vclu_device_history"} {
		if !n[want] {
			t.Errorf("only: no %s", want)
		}
	}
	if len(n) != 7 {
		t.Errorf("only: %d tools: %v", len(n), n)
	}
	// hidden from the list is not enough: a call is refused too
	if !callRefused(t, srv, only, "vclu_device_set", map[string]any{"path": "CLU1->DOU0001", "value": 1}) {
		t.Error("only: vclu_device_set went through")
	}
	if !callRefused(t, srv, off, "vclu_automation_put", ganek) {
		t.Error("off: vclu_automation_put went through")
	}
	if callRefused(t, srv, only, "vclu_automation_put", ganek) {
		t.Error("only: vclu_automation_put refused")
	}

	// resources too: the devices yes, files and notes no
	read := func(bot *config.MCPBot, uri string) string {
		raw, _ := json.Marshal(rpc(t, srv, bot, "resources/read", map[string]any{"uri": uri}))
		return string(raw)
	}
	for _, uri := range []string{"vclu://files/user.lua", "vclu://context/agent-notes", "vclu://incidents/latest"} {
		if !strings.Contains(read(only, uri), "may only write automations") {
			t.Errorf("only: %s read", uri)
		}
		if strings.Contains(read(on, uri), "may only write automations") {
			t.Errorf("on: %s refused", uri)
		}
	}
	if strings.Contains(read(only, "vclu://devices"), "may only write automations") {
		t.Error("only: vclu://devices refused")
	}

	srv.automations.SetOn(false, "user:test")
	if n := toolNames(t, srv, on); n["vclu_automations"] {
		t.Fatal("switch off: the tools are listed")
	}
	if !callRefused(t, srv, on, "vclu_automations", map[string]any{}) {
		t.Error("switch off: vclu_automations answered")
	}
}

// A taken phrase is refused; the automation that has it is named only to a bot that sees it.
func TestAutomationToolsPhraseTaken(t *testing.T) {
	srv := newAutomationServer(t)
	code := `local lampa = device("CLU1->DOU0001") phrase({"zapal kanapa"}, function() set(lampa, 1) end)`
	if out := callTool(t, srv.handleAutomationPut, map[string]any{"id": "kanapa", "code": code}); out["enabled"] != true {
		t.Fatalf("put: %v", out)
	}
	mine := callTool(t, srv.handleAutomationPut, map[string]any{"id": "sofa", "code": code})
	if text, _ := mine["error"].(string); mine["saved"] != false || !strings.Contains(text, "automation kanapa already") {
		t.Errorf("one it sees: %v", mine)
	}
	other := context.WithValue(context.Background(), botKey, &config.MCPBot{ID: "inny"})
	r, _ := srv.handleAutomationPut(other, makeCallRequest(map[string]any{"id": "sofa", "code": code}))
	if text := extractText(t, r); !strings.Contains(text, "already waits for the phrase") || strings.Contains(text, "automation kanapa") {
		t.Errorf("one it does not see: %s", text)
	}
}
