package camera

import (
	"testing"
	"time"
)

// Through the cloud a viewer gets fresh snapshots for 2 minutes from their first fresh request,
// then plain ones until 30 s pass without a fresh request from them; each viewer on their own.
func TestFreshLimit(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewFreshLimit()
	l.Now = func() time.Time { return now }
	step := func(d time.Duration) { now = now.Add(d) }

	if !l.Allow("cloud:1") {
		t.Fatal("first fresh request refused")
	}
	for range 119 { // one a second, as the apps ask
		step(time.Second)
		if !l.Allow("cloud:1") {
			t.Fatalf("refused %v after the first", now.Sub(time.Unix(1000, 0)))
		}
	}
	step(time.Second)
	if l.Allow("cloud:1") {
		t.Error("fresh after 2 minutes")
	}
	if !l.Allow("cloud:2") {
		t.Error("another viewer refused: the window is per viewer")
	}
	// asking on keeps it closed: the 30 s count from the last fresh request
	for range 5 {
		step(20 * time.Second)
		if l.Allow("cloud:1") {
			t.Fatal("fresh while asking every 20 s after the window")
		}
	}
	step(29 * time.Second)
	if l.Allow("cloud:1") {
		t.Error("fresh 29 s after the last request")
	}
	step(30 * time.Second)
	if !l.Allow("cloud:1") {
		t.Error("not fresh again after a 30 s pause")
	}
	step(time.Minute)
	if !l.Allow("cloud:1") {
		t.Error("new window shorter than 2 minutes")
	}
	if len(l.seen) != 1 {
		t.Errorf("viewers kept after their pause: %d", len(l.seen))
	}
}
