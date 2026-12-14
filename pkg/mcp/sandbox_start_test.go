package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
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
	if sum := tm.GCMs + tm.ObjectsMs + tm.RuntimeMs + tm.OMMs; tm.StartMs < sum || tm.StartMs > sum+4 {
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
	if res.Timing == nil || res.Timing.ObjectsMs < 300 || res.Timing.DraftMs != 0 {
		t.Errorf("timing %+v", res.Timing)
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

// Reloads share the start limit: each build counts toward the same 15 s.
func TestSandbox_ReloadsShareStartLimit(t *testing.T) {
	withLimits(t, 30*time.Second, 30*time.Second)
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/probe.lua", `local x = 1`)
	var res *SandboxResult
	var err error
	for range 2 { // the second build, with the files cached
		if res, err = se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{}); err != nil || !res.Success {
			t.Fatal(err, res.Errors)
		}
	}
	one := time.Duration(res.Timing.StartMs-res.Timing.GCMs) * time.Millisecond

	// enough for about three builds, not for ten
	withLimits(t, 30*time.Second, max(3*one, 30*time.Millisecond))
	steps := strings.Repeat(`{"reload": true},`, 9)
	res, err = se.RunScenario([]string{"modules/probe.lua"}, SandboxScenario{Steps: mustSteps(t, "["+strings.TrimSuffix(steps, ",")+"]")})
	if err != nil {
		t.Fatal(err)
	}
	if errs := strings.Join(res.Errors, "\n"); res.Success || !strings.Contains(errs, "did not start") || !strings.Contains(errs, "reload steps share") {
		t.Fatalf("want the start limit error after reloads, got %v", res.Errors)
	}
}
