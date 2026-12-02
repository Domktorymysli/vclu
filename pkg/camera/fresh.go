package camera

import (
	"sync"
	"time"
)

// How long a viewer through the cloud gets fresh snapshots (the quick view, fresh=1): at most
// FreshWindow from their first fresh request; after it they get plain ones until FreshIdle
// passes without a fresh request from them. The house's limit, whatever the apps do.
// The web quick view enables Resume FreshIdle + 5 s after it stops (CAM_WAKE in dashboard.js).
const (
	FreshWindow = 2 * time.Minute
	FreshIdle   = 30 * time.Second
)

// FreshLimit keeps, per viewer, when their quick view began and when they last asked.
type FreshLimit struct {
	// Now is the clock (tests set it before use); nil is time.Now.
	Now func() time.Time

	mu   sync.Mutex
	seen map[string]*freshSeen
}

type freshSeen struct{ first, last time.Time }

// NewFreshLimit returns an empty limit.
func NewFreshLimit() *FreshLimit {
	return &FreshLimit{seen: map[string]*freshSeen{}}
}

// Allow notes a fresh request from viewer and says whether it gets a fresh snapshot.
func (l *FreshLimit) Allow(viewer string) bool {
	now := time.Now()
	if l.Now != nil {
		now = l.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for v, s := range l.seen {
		if now.Sub(s.last) >= FreshIdle {
			delete(l.seen, v) // a pause long enough: their next quick view starts afresh
		}
	}
	s, ok := l.seen[viewer]
	if !ok {
		s = &freshSeen{first: now}
		l.seen[viewer] = s
	}
	s.last = now
	return now.Sub(s.first) < FreshWindow
}
