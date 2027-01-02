package automation

import (
	"fmt"
	"sort"
	"time"
)

// Limits of a simulation.
const (
	simDefaultWindow = 24 * time.Hour
	simMaxWindow     = 8 * 24 * time.Hour
	simMaxRuns       = 500
	simTriggerRuns   = 2
	simMaxAtOnce     = 2  // more wait for a free one
	simMaxNeighbours = 10 // automations sharing a device loaded with it
)

// simMaxTime is the real time a whole simulation may take (a variable for the tests).
var simMaxTime = 3 * time.Second

// SimStep is a device change during the simulation, After from its start.
type SimStep struct {
	After time.Duration `json:"after"`
	Path  string        `json:"path"`
	Value Value         `json:"value"`
}

// Simulation is what an automation would do, run on a virtual clock with nothing carried out.
type Simulation struct {
	From      time.Time  `json:"from"`
	To        time.Time  `json:"to"`
	Runs      []Run      `json:"runs"`
	Waits     []string   `json:"waits,omitempty"` // device changes it waits for, none simulated
	Conflicts []Conflict `json:"conflicts,omitempty"`
	Status    string     `json:"status"`
	Error     string     `json:"error,omitempty"`
}

// Conflict is another automation that changed the same device the other way.
type Conflict struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	At   string `json:"at"`
}

// Simulate loads spec next to the enabled automations that share its devices, feeds steps and
// runs the clock until the triggers fired twice, the window ends or nothing waits any more.
// Nobody says a phrase meanwhile: each phrase() callback runs once on its own (simulatePhrases).
func (e *Engine) Simulate(spec Spec, steps []SimStep) (*Simulation, error) {
	e.sims <- struct{}{}
	defer func() { <-e.sims }()
	began := time.Now()
	start := e.opts.Now()
	now := start
	var actions []simAction
	var echoes []SimStep // what the house would report back after a set
	c := e.newCore(func() time.Time { return now }, func(actor string, in Intent) error {
		actions = append(actions, simAction{at: now, actor: actor, in: in})
		if in.Kind == "set" {
			echoes = append(echoes, SimStep{Path: in.Path, Value: in.Value})
		}
		return nil
	})
	for _, s := range steps {
		if s.After < 0 || s.After > simMaxWindow {
			return nil, fmt.Errorf("steps happen within %s", simMaxWindow)
		}
	}
	sim := &Simulation{From: start}
	// Checked before every run, not only between steps: one change may run many callbacks.
	c.expired = func() bool { return time.Since(began) > simMaxTime }

	infos := e.describe(spec)
	if err := c.start(spec, infos); err != nil {
		sim.Status, sim.Error = c.status[spec.ID], err.Error()
		return sim, nil
	}
	others := e.neighbours(spec)
	if len(others) > simMaxNeighbours {
		others = others[:simMaxNeighbours]
	}
	for _, o := range others {
		if c.expired() {
			break
		}
		_ = c.start(o.Spec, e.describe(o.Spec))
	}

	phrases := 0
	window := simDefaultWindow
	for _, s := range steps {
		window = max(window, s.After+time.Hour)
	}
	if a := c.autos[spec.ID]; a != nil {
		phrases = len(a.phrases)
		for _, t := range a.timers {
			if t.kind != timerAfter {
				window = max(window, t.due.Sub(start)+time.Second)
			}
		}
		for _, s := range a.subs {
			if !stepFor(steps, s.h.path) {
				sim.Waits = append(sim.Waits, "change of "+s.h.name)
			}
		}
	}
	window = min(window, simMaxWindow)
	end := start.Add(window)
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].After < steps[j].After })

	runs := func() int { return len(c.runLogs[spec.ID]) }
	for runs() < simMaxRuns {
		if time.Since(began) > simMaxTime {
			sim.To, sim.Runs, sim.Status = now, c.runLogs[spec.ID], c.status[spec.ID]
			sim.Error = tooSlow()
			for _, id := range c.sortedIDs() {
				c.remove(id)
			}
			return sim, nil
		}
		if len(echoes) > 0 {
			ev := echoes[0]
			echoes = echoes[1:]
			c.stateChanged(ev.Path, ev.Value)
			continue
		}
		next, ok := c.next()
		if len(steps) > 0 {
			at := start.Add(steps[0].After)
			if !ok || !at.After(next) {
				now = at
				c.stateChanged(steps[0].Path, steps[0].Value)
				steps = steps[1:]
				continue
			}
		}
		if !ok || next.After(end) {
			break
		}
		now = next
		c.advance()
		if a := c.autos[spec.ID]; a == nil || (a.runs >= simTriggerRuns && len(steps) == 0 && !a.hasAfter()) {
			break
		}
	}
	sim.To = now
	sim.Runs = append([]Run(nil), c.runLogs[spec.ID]...)
	e.simulatePhrases(sim, spec, infos, phrases, c.expired)
	sim.Status = c.status[spec.ID]
	if sim.Status == StatusError || sim.Status == StatusPaused {
		sim.Error = c.reason[spec.ID]
	} else if last := lastError(sim.Runs); last != "" {
		sim.Error = last
	} else if phrases > 0 && c.expired() {
		sim.Error = tooSlow()
	}
	sim.Conflicts = conflicts(spec.ID, actions)
	for _, id := range c.sortedIDs() {
		c.remove(id)
	}
	return sim, nil
}

func tooSlow() string {
	return fmt.Sprintf("the simulation took more than %s: the automation does too much", simMaxTime)
}

func (a *automation) hasAfter() bool {
	for _, t := range a.timers {
		if t.kind == timerAfter {
			return true
		}
	}
	return false
}

func stepFor(steps []SimStep, path string) bool {
	for _, s := range steps {
		if s.Path == path {
			return true
		}
	}
	return false
}

func lastError(runs []Run) string {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Error != "" {
			return runs[i].Error
		}
	}
	return ""
}

// neighbours are the enabled automations that use a device spec uses.
func (e *Engine) neighbours(spec Spec) []Entry {
	mine, _ := Devices(spec.Code)
	paths := map[string]bool{}
	for _, p := range mine {
		paths[p] = true
	}
	list, _ := e.store.List()
	var out []Entry
	for _, en := range list {
		if en.ID == spec.ID || !en.Enabled || en.Changed {
			continue
		}
		theirs, _ := Devices(en.Code)
		for _, p := range theirs {
			if paths[p] {
				out = append(out, en)
				break
			}
		}
	}
	return out
}

type simAction struct {
	at    time.Time
	actor string
	in    Intent
}

// conflicts finds another automation setting a device id also set, to a different value,
// within a minute of it.
func conflicts(id string, actions []simAction) []Conflict {
	self := "automation:" + id
	seen := map[string]bool{}
	var out []Conflict
	for _, a := range actions {
		if a.actor != self || a.in.Kind != "set" {
			continue
		}
		for _, b := range actions {
			if b.actor == self || b.in.Kind != "set" || b.in.Path != a.in.Path || equal(a.in.Value, b.in.Value) {
				continue
			}
			if d := a.at.Sub(b.at); d < -time.Minute || d > time.Minute {
				continue
			}
			other := b.actor[len("automation:"):]
			if key := other + "|" + a.in.Path; !seen[key] {
				seen[key] = true
				out = append(out, Conflict{ID: other, Path: a.in.Path, At: a.at.Format(time.RFC3339)})
			}
		}
	}
	return out
}
