package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
)

// withLimits sets the draft and start limits for one test.
func withLimits(t *testing.T, draft, start time.Duration) {
	t.Helper()
	oldDraft, oldStart := sandboxTimeout, sandboxStartTimeout
	sandboxTimeout, sandboxStartTimeout = draft, start
	t.Cleanup(func() { sandboxTimeout, sandboxStartTimeout = oldDraft, oldStart })
}

// slowObjects stands in for a busy production runtime: the snapshot comes after d.
func slowObjects(se *SandboxEngine, d time.Duration) {
	se.SetObjectSource(func() (string, error) {
		time.Sleep(d)
		return `{"version": 1, "objects": []}`, nil
	})
}

// A slow start does not take the draft's time.
func TestSandbox_SlowStartLeavesDraftTime(t *testing.T) {
	withLimits(t, time.Second, 20*time.Second)
	se, ws, _ := newTestSandbox(t)
	slowObjects(se, 1500*time.Millisecond)
	writeDraft(t, ws, "modules/probe.lua", `local x = 1`)

	res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{Steps: mustSteps(t, `[{"advance": 60}, {"reload": true}]`)})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Success {
		t.Fatalf("draft failed after a slow start: %v", res.Errors)
	}
	tm := res.Timing
	if tm == nil || tm.ObjectsMs < 1500 || tm.StartMs < tm.ObjectsMs || tm.RuntimeMs <= 0 || tm.DraftMs >= 1000 {
		t.Fatalf("timing %+v", tm)
	}
	if sum := tm.GCMs + tm.ObjectsMs + tm.RuntimeMs + tm.OMMs; tm.StartMs != sum {
		t.Errorf("start_ms is not the sum of its phases: %+v", tm)
	}
	if tm.StartMs+tm.DraftMs > res.DurationMs+1 {
		t.Errorf("phases %+v longer than duration_ms %d", tm, res.DurationMs)
	}
	// what vclu_draft_test returns
	data, _ := json.Marshal(res)
	if !strings.Contains(string(data), `"timing":{"start_ms":`) {
		t.Errorf("no timing in %s", data)
	}
}

// A start over its limit is reported as the environment's, not the draft's.
func TestSandbox_StartLimit(t *testing.T) {
	withLimits(t, 30*time.Second, 300*time.Millisecond)
	se, ws, _ := newTestSandbox(t)
	slowObjects(se, 800*time.Millisecond)
	writeDraft(t, ws, "modules/probe.lua", `local x = 1`)

	res, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	errs := strings.Join(res.Errors, "\n")
	if res.Success || !strings.Contains(errs, "the test environment did not start within 300ms (") ||
		!strings.Contains(errs, "live objects") || strings.Contains(errs, "draft probe") {
		t.Fatalf("want the start limit error, got %v", res.Errors)
	}
	if res.Timing == nil || res.Timing.StartMs < 300-4 || res.Timing.DraftMs != 0 { // each phase is cut to whole ms
		t.Errorf("timing %+v", res.Timing)
	}
}

// The timing shows the phases when the limit ran out, not after the grace wait.
func TestSandbox_TimingStopsAtLimit(t *testing.T) {
	withLimits(t, 30*time.Second, 300*time.Millisecond)
	se, ws, _ := newTestSandbox(t)
	slowObjects(se, 2500*time.Millisecond) // past the limit and the 1 s grace
	writeDraft(t, ws, "modules/probe.lua", `local x = 1`)

	res, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tm := res.Timing
	if tm == nil || tm.StartMs < 300-4 || tm.StartMs > 800 { // each phase is cut to whole ms
		t.Fatalf("timing %+v, want the phases at the 300ms limit", tm)
	}
	if errs := strings.Join(res.Errors, "\n"); !strings.Contains(errs, fmt.Sprintf("live objects %.1fs", float64(tm.ObjectsMs)/1000)) {
		t.Errorf("error and timing disagree: %v, %+v", res.Errors, tm)
	}
}

// A draft looping at its top level after a slow start stops on the draft limit.
func TestSandbox_LoopingDraftAfterSlowStart(t *testing.T) {
	withLimits(t, 300*time.Millisecond, 20*time.Second)
	se, ws, _ := newTestSandbox(t)
	slowObjects(se, 600*time.Millisecond)
	writeDraft(t, ws, "modules/probe.lua", `while true do end`)

	res, err := se.RunDraft([]string{"modules/probe.lua"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	errs := strings.Join(res.Errors, "\n")
	if res.Success || !strings.Contains(errs, "sandbox timeout (300ms)") || strings.Contains(errs, "did not start") {
		t.Fatalf("want the draft limit error, got %v", res.Errors)
	}
	if tm := res.Timing; tm == nil || tm.ObjectsMs < 600 || tm.DraftMs < 300 || tm.DraftMs > 3000 {
		t.Errorf("timing %+v", tm)
	}
}

// Reloads share the start limit. Every build is made at least buildDelay long
// (a proxy file that waits), so ten builds always pass a limit a few fit in.
func TestSandbox_ReloadsShareStartLimit(t *testing.T) {
	const buildDelay = 300 * time.Millisecond
	withLimits(t, 30*time.Second, 30*time.Second)
	se, ws, serverDir := newTestSandbox(t)
	writeDraft(t, ws, "modules/probe.lua", `local x = 1`)
	imports := config.GetOMFilesDir(serverDir)
	if err := os.MkdirAll(imports, 0o755); err != nil {
		t.Fatal(err)
	}
	wait := fmt.Sprintf("local t0 = os.clock() while os.clock() - t0 < %g do end\n", buildDelay.Seconds())
	if err := os.WriteFile(filepath.Join(imports, "proxy_slow.lua"), []byte(wait), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{})
	if err != nil || !res.Success {
		t.Fatal(err, res.Errors)
	}
	one := time.Duration(res.Timing.StartMs) * time.Millisecond
	limit := 2*one + one/2
	if limit >= 10*buildDelay {
		t.Skipf("one build takes %s here: ten builds might fit in %s", one, limit)
	}

	withLimits(t, 30*time.Second, limit)
	steps := strings.Repeat(`{"reload": true},`, 9)
	res, err = se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{Steps: mustSteps(t, "["+strings.TrimSuffix(steps, ",")+"]")})
	if err != nil {
		t.Fatal(err)
	}
	if errs := strings.Join(res.Errors, "\n"); res.Success || !strings.Contains(errs, "did not start") || !strings.Contains(errs, "reload steps share") {
		t.Fatalf("want the start limit error after reloads, got %v", res.Errors)
	}
}
