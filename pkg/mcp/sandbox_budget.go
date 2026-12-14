package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// sandboxStartTimeout limits building the test environment; a var so tests can shorten it.
var sandboxStartTimeout = 15 * time.Second

var (
	errSandboxStart = errors.New("sandbox start timeout")
	errSandboxDraft = errors.New("sandbox timeout")
)

// sandboxPhase is where a draft test spends its time.
type sandboxPhase int

const (
	phaseGC      sandboxPhase = iota // runtime.GC before the memory guard's base
	phaseObjects                     // live object snapshot (waits for production) and loading it
	phaseRuntime                     // Lua state and bootstrap_go.lua
	phaseOM                          // user.lua, om.lua, SYSTEM.Init, proxies
	phaseDraft                       // the drafts, events and scenario steps
	phaseCount
)

// sandboxBudget runs one scenario's two clocks: every environment build (the
// first load and each reload, up to the drafts) shares sandboxStartTimeout,
// the drafts and steps share sandboxTimeout; running out cancels ctx.
type sandboxBudget struct {
	mu     sync.Mutex
	cancel context.CancelCauseFunc
	limits [2]time.Duration // start, draft
	spent  [phaseCount]time.Duration
	cur    sandboxPhase
	since  time.Time
	timer  *time.Timer
	builds int            // environment builds: the first load and each reload
	frozen *SandboxTiming // the timing when a limit ran out, kept from then on
}

func newSandboxBudget(cancel context.CancelCauseFunc) *sandboxBudget {
	b := &sandboxBudget{
		cancel: cancel,
		limits: [2]time.Duration{sandboxStartTimeout, sandboxTimeout},
		cur:    phaseGC,
		since:  time.Now(),
	}
	b.arm()
	return b
}

func clockOf(p sandboxPhase) int {
	if p == phaseDraft {
		return 1
	}
	return 0
}

// arm starts the timer of the current phase's clock with what is left of it.
func (b *sandboxBudget) arm() {
	c := clockOf(b.cur)
	left := b.limits[c]
	for p := range phaseCount {
		if clockOf(p) == c {
			left -= b.spent[p]
		}
	}
	cause := errSandboxStart
	if c == 1 {
		cause = errSandboxDraft
	}
	b.timer = time.AfterFunc(max(left, 0), func() {
		b.freeze()
		b.cancel(cause)
	})
}

// enter switches to phase p, moving the timer when the clock changes.
func (b *sandboxBudget) enter(p sandboxPhase) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.spent[b.cur] += now.Sub(b.since)
	b.since = now
	switched := clockOf(b.cur) != clockOf(p)
	b.cur = p
	if switched && b.timer.Stop() {
		b.arm()
	}
}

// startBuild begins an environment build on the start clock.
func (b *sandboxBudget) startBuild() {
	b.enter(phaseRuntime)
	b.mu.Lock()
	b.builds++
	b.mu.Unlock()
}

// stop ends the clocks; the timing stays readable.
func (b *sandboxBudget) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.timer.Stop()
}

// freeze keeps the timing of this moment, so the result and the error show
// the phases when a limit ran out, not after the grace wait.
func (b *sandboxBudget) freeze() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.frozen == nil {
		b.frozen = b.timingLocked()
	}
}

// timing is safe to call while the run is still going.
func (b *sandboxBudget) timing() *SandboxTiming {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.frozen != nil {
		t := *b.frozen
		return &t
	}
	return b.timingLocked()
}

func (b *sandboxBudget) timingLocked() *SandboxTiming {
	spent := b.spent
	spent[b.cur] += time.Since(b.since)
	t := &SandboxTiming{
		GCMs:      spent[phaseGC].Milliseconds(),
		ObjectsMs: spent[phaseObjects].Milliseconds(),
		RuntimeMs: spent[phaseRuntime].Milliseconds(),
		OMMs:      spent[phaseOM].Milliseconds(),
		DraftMs:   spent[phaseDraft].Milliseconds(),
	}
	t.StartMs = t.GCMs + t.ObjectsMs + t.RuntimeMs + t.OMMs // exactly the sum shown
	return t
}

// startError says the environment, not the draft, ran out of time.
func (b *sandboxBudget) startError() error {
	t := b.timing()
	b.mu.Lock()
	builds := b.builds
	b.mu.Unlock()
	sec := func(ms int64) string { return fmt.Sprintf("%.1fs", float64(ms)/1000) }
	why := "the machine or the live runtime is slow, the draft is not at fault"
	if builds > 1 {
		why = fmt.Sprintf("%d builds: the first and %d reload steps share this limit; use fewer reload steps", builds, builds-1)
	}
	return fmt.Errorf("%w: the test environment did not start within %s (runtime %s, live objects %s, om.lua and proxies %s, GC %s); %s",
		errSandboxStart, b.limits[0], sec(t.RuntimeMs), sec(t.ObjectsMs), sec(t.OMMs), sec(t.GCMs), why)
}
