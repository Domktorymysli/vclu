package automation

import (
	"testing"
	"time"
)

func TestEngineStatsCountRuns(t *testing.T) {
	e, host := newTestEngine(t, noon)
	if s, ok := e.Stats(); !ok || s.Total != 0 || s.Runs != 0 {
		t.Fatalf("empty: %v %+v", ok, s)
	}
	spec := Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}
	if _, err := e.Put(spec, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Put(Spec{ID: "wylaczona", Code: lamp + `on(czujnik, function(v) end)`}, "user:test", false, false, nil); err != nil {
		t.Fatal(err)
	}
	e.StateChanged("CLU1->DIN0001", 1.0)
	select {
	case <-host.applied:
	case <-time.After(5 * time.Second):
		t.Fatal("event did not reach the automation")
	}
	s, ok := e.Stats()
	if !ok || s.Total != 2 || s.Statuses[StatusOn] != 1 || s.Statuses[StatusOff] != 1 {
		t.Fatalf("statuses: %+v", s)
	}
	if s.Runs != 1 || s.Effects != 1 || s.RunErrors != 0 || s.Devices != 2 || s.Paused {
		t.Fatalf("counts: %+v", s)
	}
}

// A simulation runs on its own core: it does not count as a run.
func TestEngineStatsSkipSimulations(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	spec := Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}
	steps := []SimStep{{After: time.Minute, Path: "CLU1->DIN0001", Value: 1.0}}
	if _, err := e.Put(spec, "user:test", true, true, steps); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.Stats(); s.Runs != 0 || s.Total != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestEngineStatsAfterStop(t *testing.T) {
	e, err := New(Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { e.Run(stop); close(done) }()
	close(stop)
	<-done
	if _, ok := e.Stats(); ok {
		t.Fatal("a stopped engine answered")
	}
}
