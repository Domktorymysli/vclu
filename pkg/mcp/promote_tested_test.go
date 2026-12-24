package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mcplib "github.com/mark3labs/mcp-go/mcp"
)

// newTestedPromoteHarness is a server with a real workspace, sandbox and audit log.
func newTestedPromoteHarness(t *testing.T) *MCPServer {
	t.Helper()
	cluDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cluDir, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cluDir, "a", "om.lua"), []byte("-- empty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := NewMCPServer(&mockDeviceProvider{}, newMockAccessChecker(), &mockConfigProvider{devMode: true}, &mockMetrics{})
	srv.SetEnabled(true)
	srv.InitWorkspace(cluDir, findRuntimePath(t), &scriptedReloader{})
	return srv
}

func callText(t *testing.T, res *mcplib.CallToolResult, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return res.Content[0].(mcplib.TextContent).Text
}

func draftTestCall(t *testing.T, srv *MCPServer, path any) SandboxResult {
	t.Helper()
	res, err := srv.handleDraftTest(devBotCtx(false), makeCallRequest(map[string]any{"path": path}))
	text := callText(t, res, err)
	var out SandboxResult
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("draft test said %s", text)
	}
	return out
}

// promoteCall returns the result as a map: a PromoteResult, a rejection, or {"error": text}.
func promoteCall(t *testing.T, srv *MCPServer, args map[string]any) map[string]any {
	t.Helper()
	res, err := srv.handleDraftPromote(devBotCtx(false), makeCallRequest(args))
	text := callText(t, res, err)
	if res.IsError {
		return map[string]any{"error": text}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("promote said %s", text)
	}
	return out
}

// untestedOf is path -> why of a promote's untested list.
func untestedOf(out map[string]any) map[string]string {
	got := map[string]string{}
	list, _ := out["untested"].([]any)
	for _, item := range list {
		m := item.(map[string]any)
		got[m["path"].(string)] = m["why"].(string)
	}
	return got
}

func mustDraft(t *testing.T, srv *MCPServer, path, content string) {
	t.Helper()
	if err := srv.workspace.CreateDraft(path, content); err != nil {
		t.Fatal(err)
	}
}

func inProduction(srv *MCPServer, path string) bool {
	content, err := srv.workspace.GetProductionContent(path)
	return err == nil && content != ""
}

// A draft whose current content passed its test is promoted.
func TestPromote_AfterPassingTest(t *testing.T) {
	srv := newTestedPromoteHarness(t)
	mustDraft(t, srv, "modules/ok.lua", `local x = 1`)
	if res := draftTestCall(t, srv, "modules/ok.lua"); !res.Success {
		t.Fatalf("test failed: %v", res.Errors)
	}
	out := promoteCall(t, srv, map[string]any{"path": "modules/ok.lua"})
	if out["ok"] != true || out["untested"] != nil || !inProduction(srv, "modules/ok.lua") {
		t.Fatalf("promote after a passing test: %v", out)
	}
}

// Without a passing test of the current content the promote is refused, saying why.
func TestPromote_RefusedWithReason(t *testing.T) {
	srv := newTestedPromoteHarness(t)
	mustDraft(t, srv, "modules/none.lua", `local x = 1`)
	mustDraft(t, srv, "modules/bad.lua", `error("boom")`)
	mustDraft(t, srv, "modules/slow.lua", `while true do end`)
	mustDraft(t, srv, "modules/edited.lua", `local x = 1`)
	func() {
		old := sandboxTimeout
		defer func() { sandboxTimeout = old }()
		sandboxTimeout = 300 * time.Millisecond
		draftTestCall(t, srv, "modules/slow.lua")
	}()
	for _, p := range []string{"modules/bad.lua", "modules/edited.lua"} {
		draftTestCall(t, srv, p)
	}
	mustDraft(t, srv, "modules/edited.lua", `local x = 2`)

	want := map[string]string{
		"modules/none.lua":   "no test",
		"modules/bad.lua":    "the last test failed",
		"modules/slow.lua":   "the last test timed out",
		"modules/edited.lua": "the draft changed after its last test",
	}
	for p, why := range want {
		out := promoteCall(t, srv, map[string]any{"path": p})
		if out["status"] != "rejected" || untestedOf(out)[p] != why || !strings.Contains(out["hint"].(string), "ask before") {
			t.Errorf("%s: %v, want rejected with %q", p, out, why)
		}
		if inProduction(srv, p) {
			t.Errorf("%s reached production", p)
		}
	}
	// a refusal is in the audit log and does not use one of the hour's promotes
	if e := srv.audit.GetRecent(1); len(e) != 1 || e[0].Success || !strings.Contains(e[0].Details, "refused, not tested") {
		t.Errorf("audit %+v", e)
	}
	if n := len(srv.promoteLimiter.history); n != 0 {
		t.Errorf("refusals used %d promotes", n)
	}

	// a test that passes after the edit clears it
	if res := draftTestCall(t, srv, "modules/edited.lua"); !res.Success {
		t.Fatal(res.Errors)
	}
	if out := promoteCall(t, srv, map[string]any{"path": "modules/edited.lua"}); out["ok"] != true {
		t.Fatalf("promote after a new passing test: %v", out)
	}
}

// untested: true with a reason promotes, says so, and logs an untested promote.
func TestPromote_UntestedWithReason(t *testing.T) {
	srv := newTestedPromoteHarness(t)
	mustDraft(t, srv, "modules/u.lua", `local x = 1`)

	if out := promoteCall(t, srv, map[string]any{"path": "modules/u.lua", "untested": true, "reason": "  "}); !strings.Contains(fmtAny(out["error"]), "needs a reason") {
		t.Fatalf("untested without a reason: %v", out)
	}
	if inProduction(srv, "modules/u.lua") {
		t.Fatal("promoted without a reason")
	}

	out := promoteCall(t, srv, map[string]any{"path": "modules/u.lua", "untested": true, "reason": "sandbox times out, user agreed"})
	if out["ok"] != true || untestedOf(out)["modules/u.lua"] != "no test" || out["untested_reason"] != "sandbox times out, user agreed" ||
		!strings.Contains(fmtAny(out["note"]), "tell the user") || !inProduction(srv, "modules/u.lua") {
		t.Fatalf("untested promote: %v", out)
	}
	var found bool
	for _, e := range srv.audit.GetAll() {
		if e.Tool == "promote_untested" {
			found = strings.Contains(e.Details, "reason: sandbox times out, user agreed") && strings.Contains(e.Details, "modules/u.lua (no test)") &&
				e.BotName == "Dev Bot"
		}
	}
	if !found {
		t.Errorf("no untested promote in the audit log: %+v", srv.audit.GetAll())
	}
}

// promote "all" checks every draft: only the untested ones are listed, and untested: true covers them.
func TestPromote_AllChecksEachDraft(t *testing.T) {
	srv := newTestedPromoteHarness(t)
	mustDraft(t, srv, "modules/a.lua", `local a = 1`)
	mustDraft(t, srv, "modules/b.lua", `local b = 1`)
	mustDraft(t, srv, "modules/c.lua", `local c = 1`)
	if res := draftTestCall(t, srv, []any{"modules/a.lua", "modules/b.lua"}); !res.Success {
		t.Fatal(res.Errors)
	}

	for _, args := range []map[string]any{{"path": "all"}, {}, {"path": []any{"modules/a.lua", "modules/c.lua"}}} {
		out := promoteCall(t, srv, args)
		if got := untestedOf(out); out["status"] != "rejected" || len(got) != 1 || got["modules/c.lua"] != "no test" {
			t.Errorf("%v: %v, want only modules/c.lua untested", args, out)
		}
	}
	out := promoteCall(t, srv, map[string]any{"path": "all", "untested": true, "reason": "user agreed"})
	if got := untestedOf(out); out["ok"] != true || len(got) != 1 || got["modules/c.lua"] == "" {
		t.Fatalf("untested promote of all: %v", out)
	}
	for _, p := range []string{"modules/a.lua", "modules/b.lua", "modules/c.lua"} {
		if !inProduction(srv, p) {
			t.Errorf("%s not promoted", p)
		}
	}

	// a new draft at a promoted path needs its own test
	mustDraft(t, srv, "modules/a.lua", `local a = 1`)
	if out := promoteCall(t, srv, map[string]any{"path": "modules/a.lua"}); untestedOf(out)["modules/a.lua"] != "no test" {
		t.Errorf("a new draft at a promoted path: %v", out)
	}
}

func fmtAny(v any) string {
	s, _ := v.(string)
	return s
}

// A missing draft is reported after the rate limit, as before (#432 review).
func TestPromote_MissingDraftUsesAPromote(t *testing.T) {
	srv := newTestedPromoteHarness(t)
	out := promoteCall(t, srv, map[string]any{"path": "modules/no_such_draft.lua"})
	if !strings.Contains(fmtAny(out["error"]), "not found") {
		t.Fatalf("missing draft: %v", out)
	}
	if n := len(srv.promoteLimiter.history); n != 1 {
		t.Errorf("a missing draft used %d promotes, want 1", n)
	}
}

// The content written is checked again: a draft edited after the check is not promoted untested.
func TestPromote_CheckAtWrite(t *testing.T) {
	srv := newTestedPromoteHarness(t)
	srv.draftTests.record("modules/x.lua", "local x = 1", testPassed)
	check := srv.promoteCheck("modules/x.lua", nil)
	if err := check("local x = 1"); err != nil {
		t.Errorf("tested content refused: %v", err)
	}
	if err := check("local x = 2"); err == nil || !strings.Contains(err.Error(), "changed after its last test") {
		t.Errorf("edited content: %v", err)
	}
	allowed := srv.promoteCheck("modules/x.lua", []UntestedDraft{{"modules/x.lua", "no test"}})
	if err := allowed("local x = 2"); err != nil {
		t.Errorf("a draft promoted with untested: true refused: %v", err)
	}
	if err := srv.promoteCheck("modules/x.css", nil)("a {}"); err != nil {
		t.Errorf("a non-Lua draft refused: %v", err)
	}
}
