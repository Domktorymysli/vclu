package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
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

// Runtime files run from the cache, and one changed on disk is compiled again on the next test.
func TestSandbox_ChangedRuntimeFileCompiledAgain(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	rt := filepath.Join(t.TempDir(), "runtime")
	if err := os.CopyFS(rt, os.DirFS(se.runtimePath)); err != nil {
		t.Fatal(err)
	}
	se.runtimePath = rt
	t.Cleanup(vclulua.DropRuntimeChunks) // the copy's chunks would stay for the other tests
	writeDraft(t, ws, "modules/probe.lua", `print("probe=" .. tostring(__probe_431))`)

	// the same probe line in a required file and in bootstrap, with the value v
	at := time.Now().Add(-time.Hour)
	orig := map[string][]byte{}
	write := func(v string, mtime time.Time) {
		t.Helper()
		for _, f := range []string{"core/Persist.lua", "bootstrap_go.lua"} {
			path := filepath.Join(rt, f)
			if orig[f] == nil {
				src, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				orig[f] = src
			}
			probe := `__probe_431 = (__probe_431 or "") .. "` + v + filepath.Base(f) + `;"` + "\n"
			if err := os.WriteFile(path, append([]byte(probe), orig[f]...), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, mtime, mtime); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("A", at)
	if logs := probeLogs(t, se, "modules/probe.lua"); !strings.Contains(logs, "probe=Abootstrap_go.lua;APersist.lua;") {
		t.Fatalf("first test: %s", logs)
	}
	write("B", at) // same size and mtime: the compiled chunks stay
	if logs := probeLogs(t, se, "modules/probe.lua"); !strings.Contains(logs, "probe=Abootstrap_go.lua;APersist.lua;") {
		t.Fatalf("the runtime files did not run from the cache: %s", logs)
	}
	write("B", at.Add(time.Second))
	if logs := probeLogs(t, se, "modules/probe.lua"); !strings.Contains(logs, "probe=Bbootstrap_go.lua;BPersist.lua;") {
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
	t.Cleanup(func() {
		se.chunksMu.Lock()
		defer se.chunksMu.Unlock()
		se.chunksIdle.Stop()
	})
	// a run longer than the idle wait keeps them
	writeDraft(t, ws, "modules/probe.lua", `local t0 = os.clock() while os.clock() - t0 < 0.5 do end`)
	probeLogs(t, se, "modules/probe.lua")
	probeLogs(t, se, "modules/probe.lua")
	if n := drops.Load(); n != 0 {
		t.Fatalf("dropped %d times during or between draft tests", n)
	}
	time.Sleep(600 * time.Millisecond)
	if n := drops.Load(); n != 1 {
		t.Fatalf("dropped %d times after the idle wait, want 1", n)
	}
}
