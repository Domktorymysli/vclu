package automation

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/metrics"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Domktorymysli/vclu/pkg/stats"
)

// Host is the house as automations reach it: the main engine, from outside its Lua state.
type Host interface {
	// Describe returns the value and methods of each known path; unknown paths are left out.
	Describe(paths []string) map[string]DeviceInfo
	// Apply carries out a set, execute or notify as actor.
	Apply(actor string, in Intent) error
}

// Options configure an Engine.
type Options struct {
	Dir  string
	Host Host
	// Access is the level an automation by author has to path: the Automations column, and for
	// one written by an agent no more than the agent may.
	Access func(author, path string) string
	Now    func() time.Time
	Loc    *time.Location
	// Lat and Lon place the house for sun times; without them at("sunset") is refused.
	Lat, Lon    float64
	HasLocation bool
	// HeapLimit pauses every automation when the process heap passes it; 0 means 512 MB.
	HeapLimit uint64
	// OnPause is told when automations stop on a safety limit.
	OnPause func(ids []string, why string)
	// OnEvent is told who created, changed, switched, deleted or restored one (house history).
	OnEvent func(Event)
	// Off starts with the home's switch off (SetOn).
	Off bool
}

// Event is a change made to an automation by someone.
type Event struct {
	ID     string `json:"id"`
	Action string `json:"action"` // created, changed, enabled, disabled, deleted, restored, ran (by a phrase); paused, resumed, enabled, disabled (ID "")
	Actor  string `json:"actor"`
	Text   string `json:"text,omitempty"`
}

func (e *Engine) emit(id, action, actor, text string) {
	if e.opts.OnEvent != nil {
		e.opts.OnEvent(Event{ID: id, Action: action, Actor: actor, Text: text})
	}
}

// Engine runs automations on its own goroutine, away from the main Lua state.
type Engine struct {
	opts  Options
	store *Store
	core  *core

	work   chan func()
	events chan stateEvent
	access chan struct{} // access changed: one check waits, however many changes came

	mu         sync.RWMutex
	watched    map[string]int // path → automations that use it
	watchedGen int            // the core's gen watched was made for; only the engine goroutine

	dropped atomic.Int64
	paused  *Pause                // all automations paused; only the engine goroutine touches it
	shown   atomic.Pointer[Pause] // a copy of paused for Paused, which never waits
	off     atomic.Bool           // the home's switch is off: none is loaded
	clash   map[string]string     // enabled ones that share a phrase, so do not run: id → it; only the engine goroutine

	saving  sync.Mutex // one put at a time from reading the old one to its version
	simsMu  sync.Mutex
	simsBy  map[string][]time.Time // each actor's simulations in the last minute
	sims    chan struct{}          // simulations running at once, each up to simMaxTime of CPU
	stopped chan struct{}          // closed when Run returns: do no longer waits
}

// defaultHeapLimit is 512 MB, or a quarter of the RAM on smaller boards, so on a Pi the
// automations pause well before the system runs out of memory; not below 64 MB.
func defaultHeapLimit(ram uint64) uint64 {
	limit := uint64(512 << 20)
	if ram > 0 && ram/4 < limit {
		limit = max(ram/4, 64<<20)
	}
	return limit
}

// maxPerPerson is how many automations one person or agent who changes only their own may have,
// one-offs included; maxSimsPerMin how many saves and tries (each a simulation) a minute.
const (
	maxPerPerson  = 20
	maxSimsPerMin = 30
)

// simAllowed counts a simulation for actor, false past maxSimsPerMin in the last minute.
func (e *Engine) simAllowed(actor string) bool {
	e.simsMu.Lock()
	defer e.simsMu.Unlock()
	now := time.Now()
	if e.simsBy == nil {
		e.simsBy = map[string][]time.Time{}
	}
	for a, ts := range e.simsBy { // drop what is older than a minute, and actors with nothing left
		i := 0
		for i < len(ts) && now.Sub(ts[i]) > time.Minute {
			i++
		}
		if i == len(ts) {
			delete(e.simsBy, a)
		} else {
			e.simsBy[a] = ts[i:]
		}
	}
	if len(e.simsBy[actor]) >= maxSimsPerMin {
		return false
	}
	e.simsBy[actor] = append(e.simsBy[actor], now)
	return true
}

// Pause says who paused all automations and since when. A person's pause is kept across
// restarts (<dir>/.paused.json), like turning the cloud off; a safety limit's (By "vclu") is not.
type Pause struct {
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason,omitempty"`
}

const pauseFile = ".paused.json"

type stateEvent struct {
	path  string
	value Value
}

func New(opts Options) (*Engine, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Loc == nil {
		opts.Loc = time.Local
	}
	if opts.HeapLimit == 0 {
		opts.HeapLimit = defaultHeapLimit(stats.TotalRAM())
	}
	if opts.Access == nil {
		opts.Access = func(string, string) string { return LevelHidden }
	}
	store, err := NewStore(opts.Dir)
	if err != nil {
		return nil, err
	}
	e := &Engine{
		opts: opts, store: store,
		work: make(chan func()), events: make(chan stateEvent, 4096), access: make(chan struct{}, 1),
		watched: map[string]int{}, sims: make(chan struct{}, simMaxAtOnce), stopped: make(chan struct{}),
	}
	// A person's pause is known from the start, before Run.
	if raw, err := os.ReadFile(filepath.Join(opts.Dir, pauseFile)); err == nil {
		var p Pause
		if json.Unmarshal(raw, &p) == nil && p.By != "" {
			e.setPaused(&p)
		}
	}
	e.off.Store(opts.Off)
	e.core = e.newCore(opts.Now, e.applyHost)
	e.core.onPause = opts.OnPause
	e.core.onEnded = func(id, code, status string, at time.Time) {
		if err := e.store.MarkEnded(id, code, status, at); err != nil && !errors.Is(err, ErrNotFound) {
			log.Printf("automation %s: %v", id, err)
		}
	}
	return e, nil
}

func (e *Engine) newCore(now func() time.Time, apply applier) *core {
	c := newCore(now, e.opts.Access, apply)
	c.loc, c.lat, c.lon, c.hasLocation = e.opts.Loc, e.opts.Lat, e.opts.Lon, e.opts.HasLocation
	return c
}

func (e *Engine) applyHost(actor string, in Intent) error {
	if e.opts.Host == nil {
		return errors.New("no host")
	}
	return e.opts.Host.Apply(actor, in)
}

// Run loads the enabled automations and serves until stop is closed.
func (e *Engine) Run(stop <-chan struct{}) {
	e.loadAll()
	e.syncWatched() // before the first event: a change right after the start counts
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	heapTick := time.NewTicker(10 * time.Second)
	defer heapTick.Stop()
	cleanTick := time.NewTicker(time.Hour)
	defer cleanTick.Stop()
	e.cleanUp()
	for {
		timer.Stop()
		var due <-chan time.Time
		if next, ok := e.core.next(); ok {
			timer.Reset(max(time.Until(next), 0))
			due = timer.C
		}
		select {
		case <-stop:
			for _, id := range e.core.sortedIDs() {
				e.core.remove(id)
			}
			close(e.stopped)
			return
		case f := <-e.work:
			f()
		case ev := <-e.events:
			e.core.stateChanged(ev.path, ev.value)
		case <-e.access:
			e.core.accessChanged()
			// One that had no access may have it now.
			e.retryNoAccess()
		case <-due:
			e.core.advance()
		case <-heapTick.C:
			e.checkHeap()
		case <-cleanTick.C:
			e.cleanUp()
		}
		e.syncWatched()
	}
}

// ErrBusy: the engine did not take a question in time (a long run, the main Lua loop busy).
var ErrBusy = errors.New("automations are busy: try again in a moment")

// readWait is how long a read (List, Get) waits for the engine to take it.
var readWait = 10 * time.Second

// read is do for a question: it gives up with ErrBusy when the engine does not take it within
// readWait, so the panel and agents never hang on a busy engine. Changes use do: once saved,
// the engine must follow.
func (e *Engine) read(f func()) error {
	done := make(chan struct{})
	t := time.NewTimer(readWait)
	defer t.Stop()
	select {
	case e.work <- func() { f(); close(done) }:
		<-done
		return nil
	case <-e.stopped:
		return nil
	case <-t.C:
		return ErrBusy
	}
}

// do runs f on the engine goroutine and waits; after Run returned, f does not run (vclu is
// shutting down: a late call from the cloud or the panel must not hang it). The watched
// devices follow before it returns: an event right after a save reaches the automation.
func (e *Engine) do(f func()) {
	done := make(chan struct{})
	select {
	case e.work <- func() { f(); e.syncWatched(); close(done) }:
		<-done
	case <-e.stopped:
	}
}

func (e *Engine) loadAll() {
	list, err := e.store.List()
	if err != nil {
		log.Printf("automations: %v", err)
		return
	}
	e.clash = clashes(list, e.opts.Now())
	for _, en := range list {
		e.startEntry(en)
	}
}

func (e *Engine) startEntry(en Entry) {
	if e.off.Load() {
		return
	}
	switch {
	case en.Changed:
		e.core.setStatus(en.ID, StatusChanged, "the file changed outside vclu")
	case en.Enabled && !en.Ended.IsZero(): // a one-off that ended before: never again
		e.core.status[en.ID], e.core.doneAt[en.ID] = en.EndedAs, en.Ended
		if en.EndedAs == StatusMissed {
			e.core.reason[en.ID] = "its time passed while vclu was off"
		}
	case !en.Enabled:
		e.core.setStatus(en.ID, StatusOff, "")
	case en.Ends.At > 0 && !e.opts.Now().Before(time.Unix(en.Ends.At, 0)):
		e.core.code[en.ID] = en.Code
		e.core.setStatus(en.ID, StatusMissed, "its time passed while vclu was off")
	case e.clash[en.ID] != "":
		e.core.setStatus(en.ID, StatusError, clashReason(e.clash[en.ID]))
	case e.paused != nil:
		e.core.setStatus(en.ID, StatusPaused, e.paused.reason())
	default:
		infos := e.describe(en.Spec)
		if err := e.core.start(en.Spec, infos); err != nil {
			log.Printf("automation %s: %v", en.ID, err)
		}
	}
}

func (e *Engine) describe(spec Spec) map[string]DeviceInfo {
	paths, err := Devices(spec.Code)
	if e.opts.Host == nil || err != nil || len(paths) == 0 {
		return map[string]DeviceInfo{}
	}
	return e.opts.Host.Describe(paths)
}

// StateChanged feeds a device value; it never blocks the caller (the main Lua loop).
func (e *Engine) StateChanged(path string, value Value) {
	e.mu.RLock()
	n := e.watched[path]
	e.mu.RUnlock()
	if n == 0 {
		return
	}
	select {
	case e.events <- stateEvent{path, value}:
	default:
		e.dropped.Add(1)
	}
}

// Watches reports whether any loaded automation uses path.
func (e *Engine) Watches(path string) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.watched[path] > 0
}

func (e *Engine) syncWatched() {
	if e.watchedGen == e.core.gen && e.watched != nil {
		return // the same automations: the same devices
	}
	e.watchedGen = e.core.gen
	w := map[string]int{}
	for _, a := range e.core.autos {
		for _, h := range a.byPath {
			w[h.path]++
		}
	}
	e.mu.Lock()
	e.watched = w
	e.mu.Unlock()
}

// Refresh reads the devices again after the main engine reloaded: values may have moved and
// a device may be gone. Automations that could not load get another try.
func (e *Engine) Refresh() {
	e.do(func() {
		for _, id := range e.core.sortedIDs() {
			a := e.core.autos[id]
			infos := e.describe(a.spec)
			var missing []string
			for _, h := range a.byPath {
				info, ok := infos[h.path]
				if !ok {
					missing = append(missing, h.path)
					continue
				}
				e.core.states[h.path] = info.Value
			}
			if len(missing) > 0 {
				sort.Strings(missing)
				e.core.halt(a, StatusNoAccess, (&AccessError{Paths: missing, Missing: true}).Error())
			}
		}
		e.core.accessChanged() // a reload may change who may do what, too
		e.retryNoAccess()
	})
}

func (e *Engine) retryNoAccess() {
	list, _ := e.store.List()
	for _, en := range list {
		if e.core.status[en.ID] == StatusNoAccess {
			e.startEntry(en)
		}
	}
}

// AccessChanged asks for loaded automations to be checked again after access changed (the
// Automations column, a bot's profiles, the cloud's members). It does not wait: changes that
// come while a check waits are covered by it.
func (e *Engine) AccessChanged() {
	select {
	case e.access <- struct{}{}:
	default:
	}
}

// How long an ended one-off stays listed, and how long the trash keeps anything.
const (
	keepDone  = 24 * time.Hour
	keepTrash = 30 * 24 * time.Hour
)

// cleanUp moves one-offs that ended a day ago to the trash and empties the trash of what is
// older than 30 days.
func (e *Engine) cleanUp() {
	now := e.opts.Now()
	for id, at := range e.core.doneAt {
		if now.Sub(at) < keepDone {
			continue
		}
		if err := e.store.Trash(id, "vclu", now); err != nil && !errors.Is(err, ErrNotFound) {
			log.Printf("automation %s: %v", id, err)
			continue
		}
		e.core.forget(id)
		e.emit(id, "deleted", "vclu", "")
	}
	if err := e.store.PurgeTrash(now.Add(-keepTrash)); err != nil {
		log.Printf("automations: trash: %v", err)
	}
}

// resumeAfter is the least time vclu's own memory pause lasts.
const resumeAfter = 5 * time.Minute

func (e *Engine) checkHeap() {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return
	}
	heap := s[0].Value.Uint64()
	if e.paused != nil {
		// vclu's own pause ends when memory is well under the limit again; a person's stays.
		// Not sooner than resumeAfter, so automations that fill memory themselves do not flap.
		if e.paused.By == "vclu" && heap < e.opts.HeapLimit/4*3 && e.opts.Now().Sub(e.paused.At) >= resumeAfter {
			e.setPaused(nil)
			e.loadAll()
			e.emit("", "resumed", "vclu", "")
		}
		return
	}
	if heap < e.opts.HeapLimit {
		return
	}
	why := fmt.Sprintf("vclu uses more than %d MB of memory", e.opts.HeapLimit>>20)
	ids := e.core.sortedIDs()
	e.pauseAll(&Pause{By: "vclu", At: e.opts.Now(), Reason: why})
	if e.opts.OnPause != nil {
		e.opts.OnPause(ids, why)
	}
}

func (p *Pause) reason() string {
	if p.Reason != "" {
		return p.Reason
	}
	return "all automations are paused"
}

func (e *Engine) pauseAll(p *Pause) {
	e.setPaused(p)
	for _, id := range e.core.sortedIDs() {
		e.core.remove(id)
		e.core.setStatus(id, StatusPaused, p.reason())
	}
}

// PauseAll stops every automation (on) or loads the enabled ones again (off), as actor; the
// house history records it, and a pause is kept across restarts.
// ErrNotYourPause: a bot resumes only a pause it made; a person's (or a safety limit's) waits
// for a person.
var ErrNotYourPause = errors.New("automations were paused by someone else: only a person can resume them")

func (e *Engine) PauseAll(on bool, actor string) error {
	file := filepath.Join(e.opts.Dir, pauseFile)
	var err error
	e.do(func() {
		if on {
			// A person may turn a safety pause into their own; a bot never takes one over.
			if e.paused != nil && (e.paused.By != "vclu" || strings.HasPrefix(actor, "agent:")) {
				return
			}
			p := &Pause{By: actor, At: e.opts.Now()}
			raw, _ := json.Marshal(p)
			if err = writeFile(file, raw); err != nil {
				return
			}
			e.pauseAll(p)
			e.emit("", "paused", actor, "")
			return
		}
		if e.paused == nil {
			return
		}
		if strings.HasPrefix(actor, "agent:") && e.paused.By != actor {
			err = ErrNotYourPause
			return
		}
		if err = os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return
		}
		err = nil
		e.setPaused(nil)
		e.loadAll()
		e.emit("", "resumed", actor, "")
	})
	return err
}

// SetOn is the home's switch, as actor. Off, no automation is loaded and the panel, the agents
// and the cloud treat them as absent; the files and each one's own on or off stay.
func (e *Engine) SetOn(on bool, actor string) {
	e.do(func() {
		if e.off.Load() == !on {
			return
		}
		e.off.Store(!on)
		if on {
			e.loadAll()
			e.emit("", "enabled", actor, "")
			return
		}
		for _, id := range e.core.sortedIDs() {
			e.core.remove(id)
		}
		e.emit("", "disabled", actor, "")
	})
}

// On reports the home's switch. It does not wait for the engine.
func (e *Engine) On() bool { return !e.off.Load() }

// Paused says who paused all automations and when; nil while they run. It does not wait for
// the engine.
func (e *Engine) Paused() *Pause {
	if p := e.shown.Load(); p != nil {
		c := *p
		return &c
	}
	return nil
}

func (e *Engine) setPaused(p *Pause) {
	e.paused = p
	if p == nil {
		e.shown.Store(nil)
		return
	}
	c := *p
	e.shown.Store(&c)
}

// Put saves spec as actor after running it on a virtual clock; dryRun only simulates. A new
// one is actor's; enable turns it on only when the simulation found no error, else it is
// saved off and the simulation says why.
func (e *Engine) Put(spec Spec, actor string, enable, dryRun bool, steps []SimStep) (*Simulation, error) {
	return e.put(spec, actor, enable, dryRun, steps, false, 0)
}

// PutOwn is Put for someone who changes only their own: the id is free or theirs, and a new
// standing one (or a one-off made standing) fits maxStanding of theirs (-1: no limit), checked
// when it is saved.
func (e *Engine) PutOwn(spec Spec, actor string, maxStanding int, enable, dryRun bool, steps []SimStep) (*Simulation, error) {
	return e.put(spec, actor, enable, dryRun, steps, true, maxStanding)
}

// own is the guard of PutOwn; wasNew is what the put saw before simulating.
func (e *Engine) own(m Meta, actor string, wasNew bool, maxStanding int) func(old *Entry) error {
	return func(old *Entry) error {
		if old != nil && old.Author != actor {
			return ErrNotAuthor
		}
		if (old == nil) != wasNew {
			return ErrChanged
		}
		list, err := e.store.List()
		if err != nil {
			return err
		}
		n, all := 0, 0
		for _, en := range list {
			if en.Author == actor && en.ID != m.ID {
				all++
				if en.Ends == (Ends{}) {
					n++
				}
			}
		}
		// One-offs count too: no one fills every place there is.
		if old == nil && all >= maxPerPerson {
			return fmt.Errorf("%w: at most %d automations per person", ErrLimit, maxPerPerson)
		}
		if maxStanding < 0 || m.Ends != (Ends{}) || (old != nil && old.Ends == (Ends{})) {
			return nil
		}
		if n >= maxStanding {
			return fmt.Errorf("%w: at most %d standing automations per person", ErrLimit, maxStanding)
		}
		return nil
	}
}

func (e *Engine) put(spec Spec, actor string, enable, dryRun bool, steps []SimStep, own bool, maxStanding int) (*Simulation, error) {
	if err := ValidID(spec.ID); err != nil {
		return nil, err
	}
	if !e.simAllowed(actor) {
		return nil, fmt.Errorf("%w: at most %d tries a minute, wait a moment", ErrLimit, maxSimsPerMin)
	}
	if len(spec.Code) > maxCodeBytes {
		return nil, fmt.Errorf("code is %d bytes, the limit is %d", len(spec.Code), maxCodeBytes)
	}
	// The simulation sees what the author may: whoever changes only their own simulates as
	// themselves, a person in the panel as the one who wrote it.
	spec.Author = actor
	if old, err := e.store.Get(spec.ID); err == nil && !own {
		spec.Author = old.Author
	}
	if err := e.phrasesFree(spec.ID, spec.Code); err != nil {
		return nil, err
	}
	sim, err := e.Simulate(spec, steps)
	if err != nil || dryRun {
		return sim, err
	}
	e.saving.Lock()
	defer e.saving.Unlock()
	now := e.opts.Now()
	m := Meta{Spec: spec, Enabled: enable && sim.Error == "", Created: now, Updated: now, UpdatedBy: actor, Problem: sim.Error}
	old, err := e.store.Get(spec.ID)
	isNew := errors.Is(err, ErrNotFound)
	newVersion := isNew
	if isNew || m.RestoredFrom < 0 || (err == nil && m.RestoredFrom > old.Version) {
		m.RestoredFrom = 0 // only a version it had
	}
	if isNew {
		m.Author, m.Version = actor, 1
	} else if err == nil {
		m.Author, m.Created = old.Author, old.Created
		if m.Text == "" {
			m.Text = old.Text
		}
		m.Version = old.Version
		if old.Code != spec.Code || old.Changed || old.Text != m.Text {
			if old.Version == 0 { // saved before versions: it becomes the first
				old.Version = 1
				if err := e.store.addVersion(old.Meta, old.UpdatedBy, old.Updated); err != nil {
					return sim, err
				}
			}
			m.Version, newVersion = old.Version+1, true
		} else {
			m.Note = old.Note
		}
	} else {
		return sim, err
	}
	err = e.store.SaveIf(m, func(old *Entry) error {
		if own {
			if err := e.own(m, actor, isNew, maxStanding)(old); err != nil {
				return err
			}
		}
		return e.phrasesFree(m.ID, m.Code)
	})
	if err != nil {
		return sim, err
	}
	if newVersion {
		if err := e.store.addVersion(m, actor, now); err != nil {
			return sim, err
		}
	}
	switch {
	case isNew:
		e.emit(spec.ID, "created", actor, m.Text)
	case old.Code != spec.Code || old.Changed:
		e.emit(spec.ID, "changed", actor, m.Text)
	}
	if !isNew && old.Enabled != m.Enabled {
		e.emit(spec.ID, onOff(m.Enabled), actor, m.Text)
	} else if isNew && m.Enabled {
		e.emit(spec.ID, "enabled", actor, m.Text)
	}
	e.restart(spec.ID)
	return sim, nil
}

// SaveCode is a save from the editor: the code changes, the rest stays; a new file starts off.
func (e *Engine) SaveCode(id, code, actor string) (*Simulation, error) {
	spec, enable := Spec{ID: id, Code: code}, false
	if old, err := e.store.Get(id); err == nil {
		spec.Ends, spec.Text, spec.NotifyOnRun = old.Ends, old.Text, old.NotifyOnRun
		enable = old.Enabled
	}
	return e.Put(spec, actor, enable, false, nil)
}

func onOff(on bool) string {
	if on {
		return "enabled"
	}
	return "disabled"
}

func (e *Engine) restart(id string) {
	e.do(func() {
		e.core.remove(id)
		e.syncClashes(id)
		en, err := e.store.Get(id)
		if err != nil {
			e.core.forget(id)
			return
		}
		e.startEntry(en)
	})
}

// SetEnabled turns an automation on or off; on also accepts a file changed outside vclu.
func (e *Engine) SetEnabled(id string, on bool, actor string) error {
	return e.setEnabled(id, on, actor, false)
}

// SetEnabledOwn is SetEnabled for someone who changes only their own: checked as it is saved.
func (e *Engine) SetEnabledOwn(id string, on bool, actor string) error {
	return e.setEnabled(id, on, actor, true)
}

func (e *Engine) setEnabled(id string, on bool, actor string, own bool) error {
	var text string
	changed, err := e.store.Update(id, on, func(en *Entry) (bool, error) {
		if own && en.Author != actor {
			return false, ErrNotAuthor
		}
		if on && en.Changed {
			if _, _, err := compile(en.Code, id); err != nil {
				return false, err
			}
		}
		if en.Enabled == on && !en.Changed && (!on || en.Ended.IsZero()) {
			return false, nil
		}
		if on {
			if err := e.phrasesFree(id, en.Code); err != nil {
				return false, err
			}
		}
		en.Enabled, text = on, en.Text
		if on { // a one-off that ended runs again
			en.Ended, en.EndedAs, en.Problem = time.Time{}, "", ""
		}
		en.Updated, en.UpdatedBy = e.opts.Now(), actor
		return true, nil
	})
	if err != nil || !changed {
		return err
	}
	e.emit(id, onOff(on), actor, text)
	e.restart(id)
	return nil
}

// SetNotifyOnRun turns the push after each run on or off; the code and its state stay.
func (e *Engine) SetNotifyOnRun(id string, on bool, actor string) error {
	return e.setNotifyOnRun(id, on, actor, false)
}

// SetNotifyOnRunOwn is SetNotifyOnRun for someone who changes only their own.
func (e *Engine) SetNotifyOnRunOwn(id string, on bool, actor string) error {
	return e.setNotifyOnRun(id, on, actor, true)
}

func (e *Engine) setNotifyOnRun(id string, on bool, actor string, own bool) error {
	changed, err := e.store.Update(id, false, func(en *Entry) (bool, error) {
		if own && en.Author != actor {
			return false, ErrNotAuthor
		}
		if en.NotifyOnRun == on {
			return false, nil
		}
		en.NotifyOnRun = on
		en.Updated, en.UpdatedBy = e.opts.Now(), actor
		return true, nil
	})
	if err != nil || !changed {
		return err
	}
	e.restart(id)
	return nil
}

// Names gives the devices' own names, for people; unknown paths are left out.
func (e *Engine) Names(paths []string) map[string]string {
	out := map[string]string{}
	for p, info := range e.opts.Host.Describe(paths) {
		out[p] = info.Name
	}
	return out
}

// Versions lists an automation's kept versions, newest first, without code.
func (e *Engine) Versions(id string) ([]Version, error) {
	if _, err := e.store.Get(id); err != nil {
		return nil, err
	}
	return e.store.Versions(id)
}

// Version returns one kept version with its code.
func (e *Engine) Version(id string, n int) (Version, error) {
	return e.store.Version(id, n)
}

// Delete moves an automation to the trash.
func (e *Engine) Delete(id, actor string) error {
	return e.delete(id, actor, false)
}

// DeleteOwn is Delete for someone who changes only their own: checked as it moves to the trash.
func (e *Engine) DeleteOwn(id, actor string) error {
	return e.delete(id, actor, true)
}

func (e *Engine) delete(id, actor string, own bool) error {
	var guard func(Entry) error
	if own {
		guard = func(en Entry) error {
			if en.Author != actor {
				return ErrNotAuthor
			}
			return nil
		}
	}
	en, err := e.store.TrashIf(id, actor, e.opts.Now(), guard)
	if err != nil {
		return err
	}
	e.do(func() { e.core.forget(id); e.syncClashes(id) })
	e.emit(id, "deleted", actor, en.Text)
	return nil
}

// Trash lists deleted automations, newest first.
func (e *Engine) Trash() ([]Trashed, error) {
	return e.store.TrashList()
}

// Restore brings one back from the trash, turned off.
func (e *Engine) Restore(name, actor string) (string, error) {
	m, err := e.store.Restore(name, actor, e.opts.Now())
	if err != nil {
		return "", err
	}
	e.emit(m.ID, "restored", actor, m.Text)
	e.restart(m.ID)
	return m.ID, nil
}

// Summary is an automation as a list shows it.
type Summary struct {
	ID        string    `json:"id"`
	Text      string    `json:"text,omitempty"`
	Author    string    `json:"author,omitempty"`
	Created   time.Time `json:"created"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	Version   int       `json:"version,omitempty"`
	Note      string    `json:"note,omitempty"` // the current version's note
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	Enabled   bool      `json:"enabled"`
	// NotifyOnRun: a push to the author after each run that changed a device.
	NotifyOnRun bool       `json:"notify_on_run,omitempty"`
	Ends        Ends       `json:"ends,omitzero"`
	Devices     []string   `json:"devices"`
	Next        *time.Time `json:"next,omitempty"`
	LastRun     *Run       `json:"last_run,omitempty"`
	Updated     time.Time  `json:"updated"`
	Triggers    []string   `json:"triggers,omitempty"`
	Phrases     []string   `json:"phrases,omitempty"` // as the author wrote them, loaded or not
}

// Detail adds the code and the run log.
type Detail struct {
	Summary
	Code string `json:"code"`
	Runs []Run  `json:"runs"`
}

func (e *Engine) List() ([]Summary, error) {
	list, err := e.store.List()
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(list))
	err = e.read(func() {
		for _, en := range list {
			out = append(out, e.summary(en))
		}
	})
	return out, err
}

// Stored is what is saved for id (author, code, settings), read without the engine: for
// whether it exists and whose it is, which never waits for a busy engine.
func (e *Engine) Stored(id string) (Entry, error) {
	return e.store.Get(id)
}

func (e *Engine) Get(id string) (Detail, error) {
	en, err := e.store.Get(id)
	if err != nil {
		return Detail{}, err
	}
	var d Detail
	err = e.read(func() {
		d = Detail{Summary: e.summary(en), Code: en.Code, Runs: append([]Run(nil), e.core.runLogs[id]...)}
	})
	return d, err
}

func (e *Engine) summary(en Entry) Summary {
	s := Summary{
		ID: en.ID, Text: en.Text, Author: en.Author, Created: en.Created, UpdatedBy: en.UpdatedBy,
		Enabled: en.Enabled, Ends: en.Ends, NotifyOnRun: en.NotifyOnRun, Version: en.Version, Note: en.Note,
		Updated: en.Updated, Status: e.core.status[en.ID], Reason: e.core.reason[en.ID],
	}
	if s.Status == "" {
		s.Status = StatusOff
	}
	if s.Status == StatusOff && s.Reason == "" {
		s.Reason = en.Problem
	}
	s.Devices, _ = Devices(en.Code)
	s.Phrases = Phrases(en.Code)
	if l := e.core.runLogs[en.ID]; len(l) > 0 {
		last := l[len(l)-1]
		s.LastRun = &last
	}
	if a := e.core.autos[en.ID]; a != nil {
		var next time.Time
		for _, t := range a.timers {
			if next.IsZero() || t.due.Before(next) {
				next = t.due
			}
		}
		if !next.IsZero() {
			s.Next = &next
		}
		s.Triggers = a.triggers()
	}
	return s
}

func (a *automation) triggers() []string {
	var out []string
	for _, s := range a.subs {
		out = append(out, "change of "+s.h.name)
	}
	for _, p := range a.phrases {
		for _, t := range p.texts {
			out = append(out, "phrase "+t)
		}
	}
	for _, t := range a.timers {
		if t.kind != timerAfter {
			out = append(out, t.label)
		}
	}
	sort.Strings(out)
	return out
}
