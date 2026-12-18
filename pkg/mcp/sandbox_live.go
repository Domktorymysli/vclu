package mcp

import (
	"sync"
	"time"
)

// liveSnapshotWait is how long a draft test waits for the live runtime's answer before it
// takes the previous snapshot; a var so tests can shorten it.
var liveSnapshotWait = 300 * time.Millisecond

// liveSnapshotMaxAge: an older snapshot is not used, the test waits for the runtime.
const liveSnapshotMaxAge = 5 * time.Minute

// liveSnapshot is the last SandboxObjects.export() the live runtime answered.
type liveSnapshot struct {
	mu  sync.Mutex
	raw string
	at  time.Time
}

func (s *liveSnapshot) store(raw string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.raw, s.at = raw, time.Now()
}

func (s *liveSnapshot) recent() (string, time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	age := time.Since(s.at)
	return s.raw, age, !s.at.IsZero() && age < liveSnapshotMaxAge
}

// liveObjects asks the live runtime for SandboxObjects.export(). The export waits for the
// runtime's loop; while a long callback or a CLU call keeps it busy past liveSnapshotWait,
// the last snapshot (up to liveSnapshotMaxAge old) is used and logged. Without one the
// test keeps waiting, within the start time limit.
func (run *sandboxRun) liveObjects() (string, error) {
	type answer struct {
		raw string
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		raw, err := run.se.objectSource()
		if err == nil {
			run.se.live.store(raw)
		}
		ch <- answer{raw, err}
	}()
	wait := time.NewTimer(liveSnapshotWait)
	defer wait.Stop()
	select {
	case a := <-ch:
		return a.raw, a.err
	case <-wait.C:
	}
	if raw, age, ok := run.se.live.recent(); ok {
		run.warn("the live runtime did not answer within %s (its loop is busy): objects from its snapshot of %s ago",
			liveSnapshotWait, age.Round(time.Second))
		return raw, nil
	}
	select {
	case a := <-ch:
		return a.raw, a.err
	case <-run.ctx.Done():
		return "", errSandboxStart
	}
}
