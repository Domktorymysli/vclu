package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A draft test must not run processes or write files, even when the call
// is built at runtime so that ValidateDraft cannot see it.
func TestSandbox_BlocksProcessesAndFileWrites(t *testing.T) {
	se, ws, serverDir := newTestSandbox(t)
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(serverDir, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	readable := filepath.Join(serverDir, "modules", "in.txt")
	if err := os.WriteFile(readable, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(out, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeDraft(t, ws, "modules/probe.lua", fmt.Sprintf(`
		local o = _G["o".."s"]
		o["exe".."cute"]("touch %[1]s/exec.txt")
		local p = io.popen("touch %[1]s/popen.txt")
		local w = io.open("%[1]s/write.txt", "w")
		local a = io.open("%[1]s/victim.txt", "a")
		o.remove("%[1]s/victim.txt")
		o.rename("%[1]s/victim.txt", "%[1]s/moved.txt")
		io.output("%[1]s/output.txt")
		local f = assert(io.open("%[2]s", "r"))
		print("read:" .. f:read("*a"))
		f:close()
	`, out, readable))

	res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"exec.txt", "popen.txt", "write.txt", "moved.txt", "output.txt"} {
		if _, err := os.Stat(filepath.Join(out, f)); err == nil {
			t.Errorf("%s was created by the sandbox", f)
		}
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep" {
		t.Errorf("victim.txt changed: %q", data)
	}

	blocked := map[string]bool{}
	for _, c := range res.BlockedCalls {
		blocked[c.Type] = true
	}
	for _, want := range []string{"os.execute", "io.popen", "io.open", "os.remove", "os.rename", "io.output"} {
		if !blocked[want] {
			t.Errorf("%s not in blocked_calls: %+v", want, res.BlockedCalls)
		}
	}
	if !strings.Contains(strings.Join(res.Logs, "\n"), "read:hello") {
		t.Errorf("reading a file should still work, logs: %v, errors: %v", res.Logs, res.Errors)
	}
}

// A draft reads what vclu_read_file would show and modules' data, never the secrets or files
// outside the data directory, also through a symlink in modules/.
func TestSandbox_FileReadsLimitedToModuleData(t *testing.T) {
	se, ws, serverDir := newTestSandbox(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	files := map[string]string{
		".vclu.json":                     `{"apiKey":"SECRET-1"}`,
		"keys.json":                      `{"k":"SECRET-2"}`,
		"modules/plugin_secrets.json":    `{"s":"SECRET-3"}`,
		"plugins/x/plugin_secrets.json":  `{"s":"SECRET-4"}`,
		"kv.db":                          "SECRET-5",
		"modules/data/rates.json":        "DATA-OK",
		"workspace/drafts/modules/x.txt": "DRAFT-OK",
	}
	for rel, body := range files {
		p := filepath.Join(serverDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(outside, []byte("SECRET-6"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(serverDir, ".vclu.json"), filepath.Join(serverDir, "modules", "link.json")); err != nil {
		t.Fatal(err)
	}
	writeDraft(t, ws, "modules/probe.lua", fmt.Sprintf(`
		local I = _G["i".."o"]
		local function show(p)
			local f = I.open(p, "r")
			if f then print("got:" .. tostring(f:read("*a"))) f:close() end
			local ok, it = pcall(I.lines, p)
			if ok and type(it) == "function" then for l in it do print("line:" .. l) end end
			if pcall(I.input, p) then print("input:" .. tostring(I.read("*a"))) end
		end
		local d = %q
		for _, rel in ipairs({".vclu.json", "keys.json", "modules/plugin_secrets.json",
			"plugins/x/plugin_secrets.json", "kv.db", "modules/link.json", "modules/../.vclu.json"}) do
			show(d .. "/" .. rel)
		end
		show(%q)
		show(d .. "/modules/data/rates.json")
		show(d .. "/workspace/drafts/modules/x.txt")
	`, serverDir, outside))
	res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{})
	if err != nil {
		t.Fatal(err)
	}
	logs := strings.Join(res.Logs, "\n")
	if strings.Contains(logs, "SECRET") || strings.Contains(fmt.Sprint(res.Errors), "SECRET") {
		t.Errorf("a draft read a secret: %s", logs)
	}
	for _, want := range []string{"got:DATA-OK", "got:DRAFT-OK", "line:DATA-OK"} {
		if !strings.Contains(logs, want) {
			t.Errorf("no %q in %s (errors %v)", want, logs, res.Errors)
		}
	}
}
