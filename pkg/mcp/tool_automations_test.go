package mcp

import (
	"context"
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
	callTool(t, srv.handleAutomationSet, map[string]any{"pause_all": true})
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
