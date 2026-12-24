package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// probeLogs runs one draft and returns its print output.
func probeLogs(t *testing.T, se *SandboxEngine, path string) string {
	t.Helper()
	res, err := se.RunDraft([]string{path}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Success {
		t.Fatalf("draft failed: %v", res.Errors)
	}
	return strings.Join(res.Logs, "\n")
}

// A draft that uses most of its limit passes after a start longer than that limit
// (#431: a 4 s draft after a 3 s start, scaled down).
func TestSandbox_LongDraftAfterSlowStart(t *testing.T) {
	withLimits(t, 2*time.Second, 20*time.Second)
	se, ws, _ := newTestSandbox(t)
	slowObjects(se, 1500*time.Millisecond)
	writeDraft(t, ws, "modules/probe.lua", `local t0 = os.clock() while os.clock() - t0 < 1.2 do end`)

	res, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Success {
		t.Fatalf("a 1.2 s draft with a 2 s limit failed after a 1.5 s start: %v", res.Errors)
	}
	if tm := res.Timing; tm == nil || tm.StartMs < 1500 || tm.DraftMs < 1000 {
		t.Errorf("timing %+v", tm)
	}
}

// Runs share compiled runtime files, not their tables: what one draft changes in a
// runtime module or a global is gone in the next run.
func TestSandbox_CompiledRuntimeSharesNoState(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/a.lua", `Persist.__leak_431 = true; __leak_431 = 1; JSON.encode = nil`)
	writeDraft(t, ws, "modules/b.lua", `print("probe=" .. tostring(Persist.__leak_431) .. "," .. tostring(__leak_431) .. "," .. type(JSON.encode))`)

	probeLogs(t, se, "modules/a.lua")
	if logs := probeLogs(t, se, "modules/b.lua"); !strings.Contains(logs, "probe=nil,nil,function") {
		t.Fatalf("the second run saw the first run's changes: %s", logs)
	}
}

// A runtime file changed on disk is compiled again on the next test.
func TestSandbox_ChangedRuntimeFileCompiledAgain(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	rt := filepath.Join(t.TempDir(), "runtime")
	if err := os.CopyFS(rt, os.DirFS(se.runtimePath)); err != nil {
		t.Fatal(err)
	}
	se.runtimePath = rt
	writeDraft(t, ws, "modules/probe.lua", `print("probe=" .. tostring(__probe_431))`)

	if logs := probeLogs(t, se, "modules/probe.lua"); !strings.Contains(logs, "probe=nil") {
		t.Fatalf("before the change: %s", logs)
	}
	for _, f := range []string{"core/Persist.lua", "bootstrap_go.lua"} { // a required file and bootstrap
		path := filepath.Join(rt, f)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		probe := `__probe_431 = (__probe_431 or "") .. "` + filepath.Base(f) + `;"` + "\n"
		if err := os.WriteFile(path, append([]byte(probe), src...), 0o644); err != nil {
			t.Fatal(err)
		}
		later := time.Now().Add(time.Minute)
		if err := os.Chtimes(path, later, later); err != nil {
			t.Fatal(err)
		}
	}
	if logs := probeLogs(t, se, "modules/probe.lua"); !strings.Contains(logs, "probe=bootstrap_go.lua;Persist.lua;") {
		t.Fatalf("the changed runtime files did not run: %s", logs)
	}
}

// The compiled runtime files are dropped once no draft test ran for runtimeChunksIdle.
func TestSandbox_RuntimeChunksDroppedWhenIdle(t *testing.T) {
	oldIdle, oldDrop := runtimeChunksIdle, dropRuntimeChunks
	t.Cleanup(func() { runtimeChunksIdle, dropRuntimeChunks = oldIdle, oldDrop })
	var drops atomic.Int32
	runtimeChunksIdle, dropRuntimeChunks = 300*time.Millisecond, func() { drops.Add(1) }

	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/probe.lua", `local x = 1`)
	probeLogs(t, se, "modules/probe.lua")
	probeLogs(t, se, "modules/probe.lua")
	if n := drops.Load(); n != 0 {
		t.Fatalf("dropped %d times between draft tests", n)
	}
	time.Sleep(600 * time.Millisecond)
	if n := drops.Load(); n != 1 {
		t.Fatalf("dropped %d times after the idle wait, want 1", n)
	}
}
