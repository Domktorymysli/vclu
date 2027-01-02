package automation

import (
	"container/heap"
	"fmt"
	"sort"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/Domktorymysli/vclu/pkg/calendar"
)

// Access levels of the Automations column.
const (
	LevelFull     = "full"
	LevelReadonly = "readonly"
	LevelHidden   = "hidden"
)

// Limits shared by all automations.
const (
	maxDeviceActionsPerMin = 10
	maxRunLog              = 20
)

// Statuses of an automation.
const (
	StatusOn       = "on"
	StatusOff      = "off"
	StatusError    = "error"     // failed to load, or kept failing
	StatusNoAccess = "no_access" // a device became hidden or disappeared
	StatusPaused   = "paused"    // stopped by a safety limit (fight over a device, memory)
	StatusDone     = "done"      // ended (runs or time) and its timers finished
	StatusMissed   = "missed"    // a one-off whose time passed while vclu was off: never run late
	StatusChanged  = "changed"   // the file changed outside vclu: off until enabled again
)

// DeviceInfo is what the host knows about a device when an automation loads.
type DeviceInfo struct {
	Name    string
	Value   Value
	Methods []string
	// AppMethods are the methods the app offers too (on, off, open, ...): an automation of a
	// cloud member executes only these, no more than its author could do from the app.
	AppMethods []string
	// AppSetMax: the app sets its level, from 0 to this top of the device's own value (1 for a
	// dimmer, 100 for a position); AppSwitch: it switches it on and off. A cloud member's set()
	// is held to that.
	AppSetMax float64
	AppSwitch bool
	// Blocked: automations may read it but never control it (gates, locks, alarms, heating,
	// scenes), whatever the Automations column says.
	Blocked bool
}

// Run is one entry of an automation's log.
type Run struct {
	At      time.Time `json:"at"`
	Cause   string    `json:"cause"`
	Effects []Effect  `json:"effects,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// Effect is what one intent did.
type Effect struct {
	Intent
	Result string `json:"result"` // ok, unchanged, refused: <why>, failed: <why>
}

// applier carries out an intent that passed the checks; the simulation records instead.
type applier func(actor string, in Intent) error

// core holds the loaded automations, their timers and the device values they see. It is
// deterministic: only the engine goroutine (or a simulation) calls it.
type core struct {
	now         func() time.Time
	loc         *time.Location
	lat, lon    float64
	hasLocation bool
	access      func(author, path string) string
	apply       applier

	states map[string]Value
	sent   map[string]sentValue
	autos  map[string]*automation
	timers timerHeap
	seq    int

	// status of every known automation, loaded or not
	status  map[string]string
	reason  map[string]string
	runLogs map[string][]Run
	doneAt  map[string]time.Time // when each one-off ended, for the clean-up

	// recent actions per device, to stop two automations fighting over one
	actions map[string][]actionMark
	onPause func(ids []string, why string)
	onEnded func(id, code, status string, at time.Time) // a one-off became done or missed
	code    map[string]string                           // the code each one was last started with
	expired func() bool                                 // a simulation out of time: nothing runs any more
	gen     int                                         // changes of the loaded set, for the engine's watched list
	count   counts                                      // runs since vclu started, for the stats page
}

// sentValue is what an automation set and the device has not reported back yet.
type sentValue struct {
	v  Value
	at time.Time
}

// sentFor is how long a value sent and not reported back counts as the device's: after that the
// command was lost (the CLU offline, the object never reports) and the next set sends it again.
const sentFor = 5 * time.Second

type actionMark struct {
	at time.Time
	id string
}

func newCore(now func() time.Time, access func(author, path string) string, apply applier) *core {
	return &core{
		now: now, loc: time.Local, access: access, apply: apply,
		states: map[string]Value{}, sent: map[string]sentValue{}, autos: map[string]*automation{},
		status: map[string]string{}, reason: map[string]string{}, runLogs: map[string][]Run{},
		doneAt:  map[string]time.Time{},
		actions: map[string][]actionMark{}, code: map[string]string{},
	}
}

// current is the device value, or what was last sent to it and not yet reported back.
func (c *core) current(path string) Value {
	if s, ok := c.sent[path]; ok && c.now().Sub(s.at) < sentFor {
		return s.v
	}
	return c.states[path]
}

func (c *core) nextTimerID() int {
	c.seq++
	return c.seq
}

// start loads spec and runs it; a failure is recorded as the automation's status.
func (c *core) start(spec Spec, infos map[string]DeviceInfo) error {
	c.remove(spec.ID)
	c.code[spec.ID] = spec.Code
	for path, info := range infos {
		c.states[path] = info.Value
	}
	a, err := c.load(spec, infos)
	if err != nil {
		if _, ok := err.(*AccessError); ok {
			c.setStatus(spec.ID, StatusNoAccess, err.Error())
		} else {
			c.setStatus(spec.ID, StatusError, err.Error())
		}
		return err
	}
	c.autos[spec.ID] = a
	c.gen++
	c.setStatus(spec.ID, StatusOn, "")
	if spec.Ends.At > 0 && !c.now().Before(time.Unix(spec.Ends.At, 0)) {
		c.finishTriggers(a)
	}
	return nil
}

// remove unloads an automation, keeping its status and log.
func (c *core) remove(id string) {
	if a, ok := c.autos[id]; ok {
		a.stop()
		delete(c.autos, id)
		c.gen++
	}
}

func (c *core) forget(id string) {
	c.remove(id)
	delete(c.status, id)
	delete(c.reason, id)
	delete(c.runLogs, id)
	delete(c.doneAt, id)
	delete(c.code, id)
}

func (c *core) setStatus(id, status, reason string) {
	c.status[id] = status
	c.reason[id] = reason
	if status == StatusDone || status == StatusMissed {
		if _, ok := c.doneAt[id]; !ok {
			c.doneAt[id] = c.now()
			if c.onEnded != nil {
				c.onEnded(id, c.code[id], status, c.doneAt[id])
			}
		}
	} else {
		delete(c.doneAt, id)
	}
}

func (c *core) halt(a *automation, status, reason string) {
	c.remove(a.spec.ID)
	c.setStatus(a.spec.ID, status, reason)
}

// stateChanged updates the value automations see and runs their on() callbacks.
func (c *core) stateChanged(path string, value Value) {
	old, known := c.states[path]
	c.states[path] = value
	delete(c.sent, path)
	if known && equal(old, value) {
		return
	}
	for _, id := range c.sortedIDs() {
		a := c.autos[id]
		if a == nil || a.triggered {
			continue
		}
		for _, s := range a.subs {
			if s.h.path != path {
				continue
			}
			c.runTrigger(a, "change: "+s.h.name, s.fn, toLua(a.sb.L, value), toLua(a.sb.L, old))
			if c.autos[id] != a || a.triggered { // gone, or its ends reached: no more triggers
				break
			}
		}
	}
}

// accessChanged re-checks every loaded automation; one that lost a device stops.
func (c *core) accessChanged() {
	for _, id := range c.sortedIDs() {
		if a := c.autos[id]; a != nil {
			if denied := a.denied(); len(denied) > 0 {
				c.halt(a, StatusNoAccess, (&AccessError{Paths: denied}).Error())
			}
		}
	}
}

func (c *core) sortedIDs() []string {
	ids := make([]string, 0, len(c.autos))
	for id := range c.autos {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// runTrigger is a run of on(), at(), every() or phrase(): it counts towards ends.runs.
func (c *core) runTrigger(a *automation, cause string, fn *lua.LFunction, args ...lua.LValue) {
	c.runOnce(a, cause, fn, args...)
	if c.autos[a.spec.ID] != a {
		return
	}
	a.runs++
	if a.spec.Ends.Runs > 0 && a.runs >= a.spec.Ends.Runs {
		c.finishTriggers(a)
	}
}

func (c *core) runOnce(a *automation, cause string, fn *lua.LFunction, args ...lua.LValue) {
	if c.expired != nil && c.expired() {
		return
	}
	run := Run{At: c.now(), Cause: cause}
	if a.levels == nil { // a phrase asked already
		a.askLevels()
	}
	defer func() { a.levels = nil }()
	began := time.Now()
	err := a.call(fn, args...)
	if busy := a.addBusy(began); busy > maxBusyPerMin {
		why := fmt.Sprintf("its runs took %.1f s of the last minute", busy.Seconds())
		run.Error = "paused: " + why // the run's changes are not carried out
		a.intents = nil
		c.log(a.spec.ID, run)
		c.halt(a, StatusPaused, why)
		c.push(a, "Automatyzacja wstrzymana: za długo liczy", true)
		if c.onPause != nil {
			c.onPause([]string{a.spec.ID}, why)
		}
		return
	}
	if err != nil {
		run.Error = err.Error()
		a.errors++
	} else {
		a.errors = 0
		run.Effects = c.carryOut(a, a.intents)
	}
	a.intents = nil
	c.log(a.spec.ID, run)
	if a.errors >= maxConsecutiveErr {
		why := fmt.Sprintf("failed %d times in a row: %s", a.errors, run.Error)
		c.halt(a, StatusError, why)
		// Its author learns it stopped, whatever notify_on_run says.
		c.push(a, "Automatyzacja zatrzymana po błędach: "+run.Error, true)
		return
	}
	if a.spec.NotifyOnRun {
		if done := doneText(a, run.Effects); done != "" {
			c.push(a, done, false)
		}
	}
}

// addBusy counts a run that began at began, in real time (a simulation's clock is virtual), and
// returns the time its runs took in the current minute.
func (a *automation) addBusy(began time.Time) time.Duration {
	now := time.Now()
	if now.Sub(a.busyFrom) > time.Minute {
		a.busy, a.busyFrom = 0, began
	}
	a.busy += now.Sub(began)
	return a.busy
}

// push sends the author a notification from a, at most maxPushesPerDay a day unless always.
func (c *core) push(a *automation, text string, always bool) {
	day := c.now().In(c.loc).Format("2006-01-02")
	if a.pushDay != day {
		a.pushDay, a.pushes = day, 0
	}
	if !always && a.pushes >= maxPushesPerDay {
		return
	}
	a.pushes++
	_ = c.apply("automation:"+a.spec.ID, Intent{Kind: "notify", Text: text, Author: a.spec.Author, Title: a.spec.Text})
}

// doneText says what a run changed ("Światło nad blatem: 1, Roleta: close"), or "" for nothing.
func doneText(a *automation, effects []Effect) string {
	var parts []string
	for _, e := range effects {
		if e.Result != "ok" || (e.Kind != "set" && e.Kind != "execute") {
			continue
		}
		name := e.Path
		if h := a.byPath[e.Path]; h != nil {
			name = h.name
		}
		if e.Kind == "set" {
			parts = append(parts, fmt.Sprintf("%s: %v", name, e.Value))
		} else {
			parts = append(parts, name+": "+e.Method)
		}
	}
	return strings.Join(parts, ", ")
}

func (c *core) log(id string, r Run) {
	l := append(c.runLogs[id], r)
	if len(l) > maxRunLog {
		l = l[len(l)-maxRunLog:]
	}
	c.runLogs[id] = l
	c.count.add(r)
}

// carryOut checks each intent again (access may have changed) and applies it.
func (c *core) carryOut(a *automation, intents []Intent) []Effect {
	actor := "automation:" + a.spec.ID
	var out []Effect
	for _, in := range intents {
		e := Effect{Intent: in, Result: "ok"}
		switch in.Kind {
		case "set", "execute":
			if a.level(in.Path) != LevelFull {
				e.Result = "refused: no access"
				break
			}
			if in.Kind == "set" && equal(c.current(in.Path), in.Value) {
				e.Result = "unchanged"
				break
			}
			if ids := c.fight(in.Path, a.spec.ID); ids != nil {
				e.Result = "refused: too many changes"
				out = append(out, e)
				c.pauseFight(in.Path, ids)
				return out
			}
			// The new value comes back as a change, which other automations see too.
			if err := c.apply(actor, in); err != nil {
				e.Result = "failed: " + err.Error()
			} else if in.Kind == "set" {
				c.sent[in.Path] = sentValue{in.Value, c.now()}
			}
		case "notify":
			if !a.pushAllowed(c) {
				e.Result = "refused: too many notifications today"
				break
			}
			in.Author, in.Title = a.spec.Author, a.spec.Text
			if err := c.apply(actor, in); err != nil {
				e.Result = "failed: " + err.Error()
			}
		}
		out = append(out, e)
	}
	return out
}

// fight records an action on path and, past the limit, returns who acted on it lately.
func (c *core) fight(path, id string) []string {
	now := c.now()
	marks := c.actions[path][:0]
	for _, m := range c.actions[path] {
		if now.Sub(m.at) < time.Minute {
			marks = append(marks, m)
		}
	}
	marks = append(marks, actionMark{at: now, id: id})
	c.actions[path] = marks
	if len(marks) <= maxDeviceActionsPerMin {
		return nil
	}
	seen := map[string]bool{}
	var ids []string
	for _, m := range marks {
		if !seen[m.id] {
			seen[m.id] = true
			ids = append(ids, m.id)
		}
	}
	sort.Strings(ids)
	return ids
}

func (c *core) pauseFight(path string, ids []string) {
	why := fmt.Sprintf("more than %d changes of %s in a minute", maxDeviceActionsPerMin, path)
	if len(ids) > 1 {
		why = fmt.Sprintf("%s: automations %v fight over it", why, ids)
	}
	for _, id := range ids {
		if a := c.autos[id]; a != nil {
			c.halt(a, StatusPaused, why)
		}
	}
	delete(c.actions, path)
	if c.onPause != nil {
		c.onPause(ids, why)
	}
}

// finishTriggers stops on(), at(), every() and phrase(); after() timers run out, then it is done.
func (c *core) finishTriggers(a *automation) {
	a.triggered = true
	a.subs, a.phrases = nil, nil
	for id, t := range a.timers {
		if t.kind != timerAfter {
			c.unschedule(t)
			delete(a.timers, id)
		}
	}
	c.maybeDone(a)
}

// maybeDone halts a with nothing left to run: its triggers finished, or it had only after().
func (c *core) maybeDone(a *automation) {
	if (a.triggered || len(a.subs)+len(a.phrases) == 0) && len(a.timers) == 0 && c.autos[a.spec.ID] == a {
		c.halt(a, StatusDone, "")
	}
}

// --- time ---

func (c *core) schedule(t *timer) { heap.Push(&c.timers, t) }

func (c *core) unschedule(t *timer) {
	if t.index >= 0 && t.index < len(c.timers) && c.timers[t.index] == t {
		heap.Remove(&c.timers, t.index)
	}
}

// next is when the earliest timer or ends.at is due; ok is false when nothing waits.
func (c *core) next() (time.Time, bool) {
	var best time.Time
	if len(c.timers) > 0 {
		best = c.timers[0].due
	}
	for _, a := range c.autos {
		if a.spec.Ends.At > 0 && !a.triggered {
			if at := time.Unix(a.spec.Ends.At, 0); best.IsZero() || at.Before(best) {
				best = at
			}
		}
	}
	return best, !best.IsZero()
}

// advance fires everything due by now, in order.
func (c *core) advance() {
	now := c.now()
	for _, id := range c.sortedIDs() {
		a := c.autos[id]
		if a != nil && a.spec.Ends.At > 0 && !a.triggered && !now.Before(time.Unix(a.spec.Ends.At, 0)) {
			c.finishTriggers(a)
		}
	}
	for len(c.timers) > 0 && !c.timers[0].due.After(now) {
		t := heap.Pop(&c.timers).(*timer)
		a := t.auto
		if c.autos[a.spec.ID] != a {
			continue
		}
		switch t.kind {
		case timerAfter:
			delete(a.timers, t.id)
			c.runOnce(a, t.label, t.fn)
			if c.autos[a.spec.ID] == a {
				c.maybeDone(a)
			}
		case timerEvery:
			t.due = t.due.Add(t.every)
			if t.due.Before(now) {
				t.due = now.Add(t.every)
			}
			c.schedule(t)
			c.runTrigger(a, t.label, t.fn)
		case timerAt:
			due, ok := c.nextAt(t.at, t.due.Add(time.Second))
			if ok {
				t.due = due
				c.schedule(t)
			} else {
				delete(a.timers, t.id)
			}
			c.runTrigger(a, t.label, t.fn)
		}
	}
}

// nextAt is the first moment of tod after from, looking a few days ahead.
func (c *core) nextAt(tod calendar.TimeOfDay, from time.Time) (time.Time, bool) {
	d := calendar.DateOf(from.In(c.loc))
	for i := 0; i < 8; i++ {
		if t, ok := tod.On(d+calendar.Date(i), c.loc, c.lat, c.lon); ok && !t.Before(from) {
			return t, true
		}
	}
	return time.Time{}, false
}

// between reports whether now is within from..to of its day; from after to spans midnight.
func (c *core) between(from, to calendar.TimeOfDay, now time.Time) bool {
	d := calendar.DateOf(now.In(c.loc))
	f, ok1 := from.On(d, c.loc, c.lat, c.lon)
	t, ok2 := to.On(d, c.loc, c.lat, c.lon)
	if !ok1 || !ok2 {
		return false
	}
	if f.Before(t) {
		return !now.Before(f) && now.Before(t)
	}
	return !now.Before(f) || now.Before(t)
}

type timerHeap []*timer

func (h timerHeap) Len() int { return len(h) }
func (h timerHeap) Less(i, j int) bool {
	if h[i].due.Equal(h[j].due) {
		return h[i].id < h[j].id
	}
	return h[i].due.Before(h[j].due)
}
func (h timerHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}
func (h *timerHeap) Push(x any) {
	t := x.(*timer)
	t.index = len(*h)
	*h = append(*h, t)
}
func (h *timerHeap) Pop() any {
	old := *h
	t := old[len(old)-1]
	old[len(old)-1] = nil
	t.index = -1
	*h = old[:len(old)-1]
	return t
}

// pushAllowed counts a notify() call against maxPushesPerDay.
func (a *automation) pushAllowed(c *core) bool {
	day := c.now().In(c.loc).Format("2006-01-02")
	if a.pushDay != day {
		a.pushDay, a.pushes = day, 0
	}
	if a.pushes >= maxPushesPerDay {
		return false
	}
	a.pushes++
	return true
}
