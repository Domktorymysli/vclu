package automation

import (
	"strings"
	"time"
)

// counts are the runs since vclu started.
type counts struct {
	runs, failed            int64
	effects, refused, fails int64
}

func (n *counts) add(r Run) {
	n.runs++
	if r.Error != "" {
		n.failed++
	}
	for _, e := range r.Effects {
		switch {
		case strings.HasPrefix(e.Result, "refused"):
			n.refused++
		case strings.HasPrefix(e.Result, "failed"):
			n.fails++
		case e.Result == "ok":
			n.effects++
		}
	}
}

// Stats is what the stats page shows about automations.
type Stats struct {
	Total     int            `json:"total"`
	Statuses  map[string]int `json:"statuses"`
	Timers    int            `json:"timers"`
	Devices   int            `json:"devices"` // devices the running automations use
	Runs      int64          `json:"runs"`
	RunErrors int64          `json:"run_errors"`
	Effects   int64          `json:"effects"` // device changes and notifications done
	Refused   int64          `json:"refused"`
	Failed    int64          `json:"failed"`
	Dropped   int64          `json:"dropped"` // device changes the engine had no room for
	Paused    bool           `json:"paused"`
}

// Stats counts the automations; ok is false when the engine did not answer within a second,
// so the stats page never waits for a busy engine.
func (e *Engine) Stats() (s Stats, ok bool) {
	done := make(chan Stats, 1)
	t := time.NewTimer(time.Second)
	defer t.Stop()
	select {
	case e.work <- func() { done <- e.stats() }:
	case <-e.stopped:
		return s, false
	case <-t.C:
		return s, false
	}
	return <-done, true
}

func (e *Engine) stats() Stats {
	c := e.core
	s := Stats{
		Statuses: map[string]int{}, Timers: len(c.timers),
		Runs: c.count.runs, RunErrors: c.count.failed,
		Effects: c.count.effects, Refused: c.count.refused, Failed: c.count.fails,
		Dropped: e.dropped.Load(), Paused: e.paused != nil,
	}
	for _, st := range c.status {
		s.Total++
		s.Statuses[st]++
	}
	e.mu.RLock()
	s.Devices = len(e.watched)
	e.mu.RUnlock()
	return s
}
