package automation

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeHost struct {
	applied chan applied
}

func (h *fakeHost) Describe(paths []string) map[string]DeviceInfo {
	out := map[string]DeviceInfo{}
	for _, p := range paths {
		if info, ok := testInfos[p]; ok {
			out[p] = info
		}
	}
	return out
}

func (h *fakeHost) Apply(actor string, in Intent) error {
	h.applied <- applied{actor, in}
	return nil
}

func newTestEngine(t *testing.T, now time.Time) (*Engine, *fakeHost) {
	t.Helper()
	host := &fakeHost{applied: make(chan applied, 100)}
	e, err := New(Options{
		Dir: t.TempDir(), Host: host, Access: func(string, string) string { return LevelFull },
		Now: func() time.Time { return now }, Loc: time.UTC,
	})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { e.Run(stop); close(done) }()
	t.Cleanup(func() { close(stop); <-done })
	return e, host
}

var noon = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func TestEnginePutRunsAndLists(t *testing.T) {
	e, host := newTestEngine(t, noon)
	spec := Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`, Text: "zapal ganek"}

	sim, err := e.Put(spec, "user:test", true, true, nil)
	if err != nil || sim.Error != "" || len(sim.Waits) != 1 {
		t.Fatalf("dry run: %v %+v", err, sim)
	}
	if list, _ := e.List(); len(list) != 0 {
		t.Fatal("dry run saved")
	}

	if _, err := e.Put(spec, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	e.StateChanged("CLU1->DIN0001", 1.0)
	select {
	case a := <-host.applied:
		if a.actor != "automation:ganek" || a.in.Value != 1.0 {
			t.Fatalf("%+v", a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("event did not reach the automation")
	}
	list, _ := e.List()
	if len(list) != 1 || list[0].Status != StatusOn || list[0].Text != "zapal ganek" || list[0].LastRun == nil {
		t.Fatalf("%+v", list)
	}

	if err := e.SetEnabled("ganek", false, "user:test"); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.Get("ganek"); d.Status != StatusOff || e.Watches("CLU1->DIN0001") {
		t.Fatalf("still on: %+v", d.Summary)
	}
}

func TestEngineWatchesOnceSaved(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	spec := Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}
	for i := range 20 { // under the limit of saves a minute
		if _, err := e.Put(spec, "user:test", true, false, nil); err != nil {
			t.Fatal(err)
		}
		if !e.Watches("CLU1->DIN0001") {
			t.Fatalf("round %d: not watched right after the save", i)
		}
		if err := e.SetEnabled("ganek", false, "user:test"); err != nil {
			t.Fatal(err)
		}
		if e.Watches("CLU1->DIN0001") {
			t.Fatalf("round %d: still watched right after switching off", i)
		}
	}
}

func TestEngineFileChangedOutside(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	spec := Spec{ID: "a", Code: lamp + `on(czujnik, function() end)`}
	if _, err := e.Put(spec, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.opts.Dir, "a.lua")
	if err := os.WriteFile(path, []byte(lamp+`on(czujnik, function() set(lampa, 1) end)`), 0o644); err != nil {
		t.Fatal(err)
	}
	e.restart("a")
	if d, _ := e.Get("a"); d.Status != StatusChanged || e.Watches("CLU1->DIN0001") {
		t.Fatalf("changed file runs: %s", d.Status)
	}
	if err := e.SetNotifyOnRun("a", true, "user:test"); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.Get("a"); d.Status != StatusChanged {
		t.Fatalf("the push switch accepted the changed file: %s", d.Status)
	}
	if err := e.SetEnabled("a", true, "user:test"); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.Get("a"); d.Status != StatusOn {
		t.Fatalf("enabling again: %s %s", d.Status, d.Reason)
	}
}

func TestEngineDeleteToTrash(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	if _, err := e.Put(Spec{ID: "a", Code: lamp + `every(60, function() end)`}, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.Delete("a", "user:test"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Get("a"); err != ErrNotFound {
		t.Fatal(err)
	}
	trash, _ := filepath.Glob(filepath.Join(e.opts.Dir, ".trash", "a.*"))
	if len(trash) != 3 { // .json, .lua and its .versions
		t.Fatalf("trash %v", trash)
	}
}

func TestEngineSavesBrokenOff(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	sim, err := e.Put(Spec{ID: "a", Code: lamp + `every(60, function() error("x") end)`}, "user:test", true, false, nil)
	if err != nil || sim.Error == "" {
		t.Fatalf("%v %+v", err, sim)
	}
	if d, _ := e.Get("a"); d.Enabled || d.Status != StatusOff {
		t.Fatalf("a failing automation is on: %+v", d.Summary)
	}
	if _, err := e.Put(Spec{ID: "../a", Code: `every(60, function() end)`}, "user:test", false, false, nil); err == nil {
		t.Fatal("bad id saved")
	}
}

func TestEngineEventsAndTrash(t *testing.T) {
	var events []Event
	host := &fakeHost{applied: make(chan applied, 100)}
	e, err := New(Options{
		Dir: t.TempDir(), Host: host, Access: func(string, string) string { return LevelFull },
		Now: func() time.Time { return noon }, Loc: time.UTC,
		OnEvent: func(ev Event) { events = append(events, ev) },
	})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go e.Run(stop)
	defer close(stop)

	code := lamp + `on(czujnik, function() end)`
	if _, err := e.Put(Spec{ID: "a", Code: code, Text: "ganek"}, "user:ania", true, false, nil); err != nil {
		t.Fatal(err)
	}
	// The editor changes the code: still on, still Ania's.
	if _, err := e.SaveCode("a", code+"\n-- poprawka", "user:tytus"); err != nil {
		t.Fatal(err)
	}
	d, _ := e.Get("a")
	if !d.Enabled || d.Author != "user:ania" || d.UpdatedBy != "user:tytus" || d.Text != "ganek" {
		t.Fatalf("after the editor: %+v", d.Summary)
	}
	if err := e.SetEnabled("a", false, "user:tytus"); err != nil {
		t.Fatal(err)
	}
	if err := e.Delete("a", "user:tytus"); err != nil {
		t.Fatal(err)
	}
	trash, _ := e.Trash()
	if len(trash) != 1 || trash[0].ID != "a" || trash[0].DeletedBy != "user:tytus" || trash[0].Author != "user:ania" {
		t.Fatalf("trash %+v", trash)
	}
	id, err := e.Restore(trash[0].Name, "user:ania")
	if err != nil || id != "a" {
		t.Fatal(id, err)
	}
	if d, _ := e.Get("a"); d.Enabled || d.Author != "user:ania" {
		t.Fatalf("restored: %+v", d.Summary)
	}
	if trash, _ := e.Trash(); len(trash) != 0 {
		t.Fatalf("still in the trash: %+v", trash)
	}
	// A new one from the editor starts off.
	if _, err := e.SaveCode("b", code, "user:tytus"); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.Get("b"); d.Enabled || d.Author != "user:tytus" {
		t.Fatalf("new from the editor: %+v", d.Summary)
	}

	var got []string
	for _, ev := range events {
		got = append(got, ev.ID+" "+ev.Action+" "+ev.Actor)
	}
	want := []string{
		"a created user:ania", "a enabled user:ania", "a changed user:tytus", "a disabled user:tytus",
		"a deleted user:tytus", "a restored user:ania", "b created user:tytus",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("events\n got %v\nwant %v", got, want)
	}
}

func TestSimulateTimeAndConflicts(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	if _, err := e.Put(Spec{ID: "ania", Code: lamp + `at("22:00", function() set(lampa, 1) end)`}, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	sim, err := e.Simulate(Spec{ID: "tytus", Code: lamp + `at("22:00", function() set(lampa, 0) end) at("21:59", function() set(lampa, 1) end)`}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(sim.Runs) < 2 || sim.Runs[0].At.Hour() != 21 {
		t.Fatalf("runs %+v", sim.Runs)
	}
	if len(sim.Conflicts) != 1 || sim.Conflicts[0].ID != "ania" {
		t.Fatalf("conflicts %+v", sim.Conflicts)
	}
	if list, _ := e.List(); len(list) != 1 || list[0].Status != StatusOn {
		t.Fatal("simulation touched the running ones")
	}
}

func TestSimulateSteps(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	code := `on(czujnik, function(v) if v == 1 then set(lampa, 1) after(600, function() restore(lampa) end) end end)`
	sim, err := e.Simulate(Spec{ID: "a", Code: lamp + code}, []SimStep{{After: time.Hour, Path: "CLU1->DIN0001", Value: 1.0}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sim.Waits) != 0 || len(sim.Runs) != 2 {
		t.Fatalf("%+v", sim)
	}
	if r := sim.Runs[1]; r.Cause != "after" || r.Effects[0].Value != 0.0 || r.At.Sub(noon) != time.Hour+10*time.Minute {
		t.Fatalf("restore run %+v", r)
	}
}

// A blocked device (a gate) may trigger an automation but never be controlled by one.
func TestBlockedDeviceOnlyTriggers(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	gate := `local brama, lampa = device("CLU1->DOU0009"), device("CLU1->DOU0001")
`
	sim, err := e.Simulate(Spec{ID: "a", Code: gate + `on(brama, function(v) set(lampa, v) end)`}, []SimStep{{After: time.Minute, Path: "CLU1->DOU0009", Value: 1.0}})
	if err != nil || sim.Error != "" {
		t.Fatalf("a gate as a trigger: %v %+v", err, sim)
	}
	sim, err = e.Simulate(Spec{ID: "b", Code: gate + `at("23:00", function() set(brama, 1) end)`}, nil)
	if err != nil || !strings.Contains(sim.Error, "may not control brama") {
		t.Fatalf("set a gate: %v %+v", err, sim)
	}
}

// A person's pause outlives a restart and says who paused; resuming starts them again.
func TestPauseAllIsKept(t *testing.T) {
	dir := t.TempDir()
	start := func() *Engine {
		e, err := New(Options{Dir: dir, Host: &fakeHost{applied: make(chan applied, 10)}, Access: func(string, string) string { return LevelFull },
			Now: func() time.Time { return noon }, Loc: time.UTC})
		if err != nil {
			t.Fatal(err)
		}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() { e.Run(stop); close(done) }()
		t.Cleanup(func() { close(stop); <-done })
		return e
	}
	e := start()
	if _, err := e.Put(Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}, "cloud:7", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.PauseAll(true, "user:tytus"); err != nil {
		t.Fatal(err)
	}
	again := start()
	p := again.Paused()
	if p == nil || p.By != "user:tytus" || !p.At.Equal(noon) {
		t.Fatalf("after a restart: %+v", p)
	}
	if list, _ := again.List(); list[0].Status != StatusPaused {
		t.Fatalf("status %s", list[0].Status)
	}
	if err := again.PauseAll(false, "agent:bot1"); !errors.Is(err, ErrNotYourPause) || again.Paused() == nil {
		t.Fatalf("a bot resumed a person's pause: %v", err)
	}
	if err := again.PauseAll(false, "user:tytus"); err != nil || again.Paused() != nil {
		t.Fatal(err)
	}
	if list, _ := again.List(); list[0].Status != StatusOn {
		t.Fatalf("after resuming: %s", list[0].Status)
	}
}

// A one-off that ended goes to the trash a day later, the trash forgets it after 30 days, and
// one whose time passed while vclu was off is missed, not run late.
func TestOneOffCleanUp(t *testing.T) {
	now := noon
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	set := func(t time.Time) { mu.Lock(); now = t; mu.Unlock() }
	e, err := New(Options{Dir: t.TempDir(), Host: &fakeHost{applied: make(chan applied, 10)},
		Access: func(string, string) string { return LevelFull }, Now: clock, Loc: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { e.Run(stop); close(done) }()
	t.Cleanup(func() { close(stop); <-done })

	once := Spec{ID: "dzis", Code: lamp + `at("23:00", function() set(lampa, 0) end)`, Ends: Ends{Runs: 1, At: noon.Add(36 * time.Hour).Unix()}}
	if _, err := e.Put(once, "cloud:7", true, false, nil); err != nil {
		t.Fatal(err)
	}
	e.do(func() { e.core.setStatus("dzis", StatusDone, "") })
	set(noon.Add(23 * time.Hour))
	e.do(e.cleanUp)
	if list, _ := e.List(); len(list) != 1 {
		t.Fatal("trashed before a day passed")
	}
	set(noon.Add(25 * time.Hour))
	e.do(e.cleanUp)
	if list, _ := e.List(); len(list) != 0 {
		t.Fatalf("still listed: %+v", list)
	}
	if trash, _ := e.Trash(); len(trash) != 1 || trash[0].DeletedBy != "vclu" {
		t.Fatalf("trash %+v", trash)
	}
	set(noon.Add(32 * 24 * time.Hour))
	e.do(e.cleanUp)
	if trash, _ := e.Trash(); len(trash) != 0 {
		t.Fatalf("trash kept past 30 days: %+v", trash)
	}

	// Saved while vclu ran, and vclu was off past its time: it starts again missed.
	late := Spec{ID: "wczoraj", Code: lamp + `at("23:00", function() set(lampa, 0) end)`, Ends: Ends{Runs: 1, At: noon.Add(time.Hour).Unix()}}
	if err := e.store.Save(Meta{Spec: late, Enabled: true, Created: noon, Updated: noon}); err != nil {
		t.Fatal(err)
	}
	set(noon.Add(2 * time.Hour))
	e.restart("wczoraj")
	if d, _ := e.Get("wczoraj"); d.Status != StatusMissed {
		t.Fatalf("status %s", d.Status)
	}
}

// Each new code is a version with its note, at most 10 kept; switching it on or off
// is none; the versions go to the trash and come back with the automation.
func TestVersions(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	code := func(i int) string {
		return lamp + `on(czujnik, function(v) set(lampa, ` + strconv.Itoa(i%2) + `) end) -- ` + strconv.Itoa(i)
	}
	if _, err := e.Put(Spec{ID: "a", Code: code(1), Text: "pierwsza", Note: "v1"}, "cloud:7", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.SetEnabled("a", false, "cloud:7"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Put(Spec{ID: "a", Code: code(1), Text: "pierwsza"}, "cloud:7", true, false, nil); err != nil { // the same code: no version
		t.Fatal(err)
	}
	if vs, _ := e.Versions("a"); len(vs) != 1 || vs[0].Note != "v1" || vs[0].By != "cloud:7" || vs[0].Code != "" {
		t.Fatalf("one version: %+v", vs)
	}
	if _, err := e.SaveCode("a", code(2), "user:tytus"); err != nil { // by hand
		t.Fatal(err)
	}
	for i := 3; i <= 12; i++ {
		if _, err := e.Put(Spec{ID: "a", Code: code(i), Text: "wersja " + strconv.Itoa(i), Note: "note " + strconv.Itoa(i)}, "cloud:7", true, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	vs, _ := e.Versions("a")
	if len(vs) != maxVersions || vs[0].Version != 12 || vs[len(vs)-1].Version != 3 {
		t.Fatalf("kept %d, newest %d, oldest %d", len(vs), vs[0].Version, vs[len(vs)-1].Version)
	}
	if d, _ := e.Get("a"); d.Version != 12 || d.Note != "note 12" {
		t.Fatalf("current %d %q", d.Version, d.Note)
	}
	v, err := e.Version("a", 5)
	if err != nil || v.Code != code(5) || v.Text != "wersja 5" {
		t.Fatalf("version 5: %+v %v", v, err)
	}
	if _, err := e.Version("a", 1); err != ErrNotFound {
		t.Fatalf("a forgotten version: %v", err)
	}

	if err := e.Delete("a", "cloud:7"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Versions("a"); err != ErrNotFound {
		t.Fatalf("versions of a deleted one: %v", err)
	}
	trash, _ := e.Trash()
	if _, err := e.Restore(trash[0].Name, "cloud:7"); err != nil {
		t.Fatal(err)
	}
	if vs, _ := e.Versions("a"); len(vs) != maxVersions {
		t.Fatalf("after restoring: %d versions", len(vs))
	}
}

// A one-off that ran stays ended across a restart of vclu: it never runs again, and its day
// before the trash counts from when it ended.
func TestOneOffEndedSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	start := func(now time.Time) (*Engine, *fakeHost, func()) {
		host := &fakeHost{applied: make(chan applied, 10)}
		e, err := New(Options{Dir: dir, Host: host, Access: func(string, string) string { return LevelFull },
			Now: func() time.Time { return now }, Loc: time.UTC})
		if err != nil {
			t.Fatal(err)
		}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() { e.Run(stop); close(done) }()
		return e, host, func() { close(stop); <-done }
	}

	e, host, stop := start(noon)
	once := Spec{ID: "raz", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`, Ends: Ends{Runs: 1, At: noon.Add(36 * time.Hour).Unix()}}
	if _, err := e.Put(once, "cloud:7", true, false, nil); err != nil {
		t.Fatal(err)
	}
	e.do(func() {}) // the engine watches its devices after the put's own step
	e.StateChanged("CLU1->DIN0001", 1.0)
	select {
	case <-host.applied:
	case <-time.After(5 * time.Second):
		t.Fatal("the one-off did not run")
	}
	if d, _ := e.Get("raz"); d.Status != StatusDone {
		t.Fatalf("status %s", d.Status)
	}
	stop()

	e, host, stop = start(noon.Add(time.Hour))
	defer stop()
	e.StateChanged("CLU1->DIN0001", 0.0)
	e.do(func() {}) // the event, if it were watched, is handled by now
	select {
	case a := <-host.applied:
		t.Fatalf("ran again after a restart: %+v", a)
	default:
	}
	if d, _ := e.Get("raz"); d.Status != StatusDone {
		t.Fatalf("status after a restart %s", d.Status)
	}
	e.do(func() {
		if at := e.core.doneAt["raz"]; !at.Equal(noon) {
			t.Errorf("ended at %v, want %v", at, noon)
		}
	})
	if err := e.SetEnabled("raz", true, "cloud:7"); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.Get("raz"); d.Status != StatusOn {
		t.Fatalf("turned on again: %s", d.Status)
	}
}

func TestSimulationTimeLimit(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	defer func(d time.Duration) { simMaxTime = d }(simMaxTime)
	simMaxTime = 0
	sim, err := e.Put(Spec{ID: "ciezka", Code: lamp + `every(5, function() set(lampa, 1) end)`}, "user:test", true, false, nil)
	if err != nil || !strings.Contains(sim.Error, "took more than") {
		t.Fatalf("%v %+v", err, sim)
	}
	if d, _ := e.Get("ciezka"); d.Enabled {
		t.Fatal("saved on")
	}
}

// After vclu stops the engine, a late call returns instead of hanging; someone who changes
// only their own never saves over another's id, even when both create it at once.
func TestEngineStoppedAndOwn(t *testing.T) {
	e, err := New(Options{Dir: t.TempDir(), Host: &fakeHost{applied: make(chan applied, 10)},
		Access: func(string, string) string { return LevelFull }, Now: func() time.Time { return noon }, Loc: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { e.Run(stop); close(done) }()

	spec := Spec{ID: "wspolna", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}
	if _, err := e.PutOwn(spec, "cloud:7", 10, true, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PutOwn(spec, "agent:bot1", -1, true, false, nil); !errors.Is(err, ErrNotAuthor) {
		t.Fatalf("over another's id: %v", err)
	}
	// both saw the id free: the second one's save is refused, not made under the first's name
	m := Meta{Spec: spec}
	if err := e.store.SaveIf(m, e.own(m, "agent:bot1", true, -1)); !errors.Is(err, ErrNotAuthor) {
		t.Fatalf("a race for a new id: %v", err)
	}
	if d, _ := e.Get("wspolna"); d.Author != "cloud:7" {
		t.Fatalf("author %s", d.Author)
	}

	close(stop)
	<-done
	finished := make(chan struct{})
	go func() { e.AccessChanged(); e.Refresh(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("a call after the stop hangs")
	}
}

// A simulation stops on time even when the automations sharing its device each take long.
func TestSimulationTimeLimitWithNeighbours(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	busy := lamp + strings.Repeat(`on(czujnik, function() for i = 1, 1e9 do end end)
`, 5)
	for i := 0; i < 6; i++ {
		if _, err := e.Put(Spec{ID: "busy" + strconv.Itoa(i), Code: busy}, "user:test", true, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	defer func(d time.Duration) { simMaxTime = d }(simMaxTime)
	simMaxTime = 300 * time.Millisecond
	began := time.Now()
	sim, err := e.Simulate(Spec{ID: "nowa", Code: lamp + `on(czujnik, function() set(lampa, 1) end)`},
		[]SimStep{{After: time.Minute, Path: "CLU1->DIN0001", Value: 1.0}})
	if err != nil || !strings.Contains(sim.Error, "took more than") {
		t.Fatalf("%v %+v", err, sim)
	}
	if d := time.Since(began); d > simMaxTime+3*maxRunTime {
		t.Fatalf("took %s", d)
	}
}

// Automations watch their devices from the start, not only after the first event.
func TestWatchesRightAfterTheStart(t *testing.T) {
	dir := t.TempDir()
	opts := Options{Dir: dir, Host: &fakeHost{applied: make(chan applied, 10)}, Access: func(string, string) string { return LevelFull },
		Now: func() time.Time { return noon }, Loc: time.UTC}
	store, _ := NewStore(dir)
	if err := store.Save(Meta{Spec: Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	e, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { e.Run(stop); close(done) }()
	t.Cleanup(func() { close(stop); <-done })
	for end := time.Now().Add(2 * time.Second); !e.Watches("CLU1->DIN0001"); {
		if time.Now().After(end) {
			t.Fatal("not watched after the start")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// vclu's own pause: a bot cannot take it over to lift it, and it ends when memory is back.
func TestSafetyPause(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	if _, err := e.Put(Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	e.do(func() { e.pauseAll(&Pause{By: "vclu", At: noon, Reason: "memory"}) })
	if err := e.PauseAll(true, "agent:bot1"); err != nil {
		t.Fatal(err)
	}
	if p := e.Paused(); p == nil || p.By != "vclu" {
		t.Fatalf("a bot took the pause over: %+v", p)
	}
	if err := e.PauseAll(false, "agent:bot1"); !errors.Is(err, ErrNotYourPause) {
		t.Fatalf("a bot lifted it: %v", err)
	}
	e.do(func() { e.opts.HeapLimit = 1 << 50; e.checkHeap() })
	if e.Paused() == nil {
		t.Fatal("resumed at once: it would flap")
	}
	e.do(func() { e.paused.At = noon.Add(-resumeAfter); e.checkHeap() })
	if p := e.Paused(); p != nil {
		t.Fatalf("still paused: %+v", p)
	}
	if list, _ := e.List(); list[0].Status != StatusOn {
		t.Fatalf("status %s", list[0].Status)
	}
	if err := e.PauseAll(true, "user:test"); err != nil {
		t.Fatal(err)
	}
	e.do(e.checkHeap)
	if p := e.Paused(); p == nil {
		t.Fatal("a person's pause ended by itself")
	}
}

// Saving from the editor keeps an automation that was off off, also after an outside edit; a
// version it never had is not where the code came from.
func TestEditorSaveKeepsOff(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	code := lamp + `on(czujnik, function(v) set(lampa, v) end)`
	if _, err := e.Put(Spec{ID: "ganek", Code: code, RestoredFrom: 7}, "user:test", false, false, nil); err != nil {
		t.Fatal(err)
	}
	if vs, _ := e.Versions("ganek"); vs[0].RestoredFrom != 0 {
		t.Fatalf("restored from %d", vs[0].RestoredFrom)
	}
	if err := os.WriteFile(filepath.Join(e.opts.Dir, "ganek.lua"), []byte(code+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SaveCode("ganek", code+"\n-- changed\n", "user:test"); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.Get("ganek"); d.Enabled {
		t.Fatal("an editor save turned it on")
	}
}

// A dry run sees only what its author may: a member without access to a device learns
// nothing about it from the simulation.
func TestEngineSimulatesAsAuthor(t *testing.T) {
	e, err := New(Options{Dir: t.TempDir(), Host: &fakeHost{applied: make(chan applied, 10)},
		Access: func(author, path string) string {
			if author == "cloud:9" {
				return LevelHidden
			}
			return LevelFull
		},
		Now: func() time.Time { return noon }, Loc: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { e.Run(stop); close(done) }()
	t.Cleanup(func() { close(stop); <-done })

	spec := Spec{ID: "sonda", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}
	sim, err := e.PutOwn(spec, "cloud:9", -1, true, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sim.Error == "" || sim.Status == StatusOn {
		t.Fatalf("member simulated with the owner's access: %+v", sim)
	}
	// The panel simulates an existing one as its author, not as whoever edits it.
	if _, err := e.Put(spec, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if sim, _ := e.Put(spec, "user:test", true, true, nil); sim.Error != "" {
		t.Fatalf("author's own access: %+v", sim)
	}
}

// Access changes never wait for the engine, and a burst of them is one check.
func TestEngineAccessChangedBurst(t *testing.T) {
	var level atomic.Value
	level.Store(LevelFull)
	e, err := New(Options{Dir: t.TempDir(), Host: &fakeHost{applied: make(chan applied, 10)},
		Access: func(string, string) string { return level.Load().(string) },
		Now:    func() time.Time { return noon }, Loc: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { e.Run(stop); close(done) }()
	t.Cleanup(func() { close(stop); <-done })
	if _, err := e.Put(Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	level.Store(LevelHidden)
	start := time.Now()
	for range 10000 {
		e.AccessChanged()
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("access changes waited: %s", d)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if d, _ := e.Get("ganek"); d.Status == StatusNoAccess {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the change was not checked")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A small board pauses automations at a quarter of its RAM; a large one at 512 MB.
func TestDefaultHeapLimit(t *testing.T) {
	for ram, want := range map[uint64]uint64{
		0:         512 << 20,
		1 << 30:   256 << 20,
		8 << 30:   512 << 20,
		128 << 20: 64 << 20,
	} {
		if got := defaultHeapLimit(ram); got != want {
			t.Errorf("%d MB of RAM: %d MB", ram>>20, got>>20)
		}
	}
}

// A busy engine answers a question with ErrBusy instead of holding the panel; whether all are
// paused is known without it.
func TestEngineBusyRead(t *testing.T) {
	old := readWait
	readWait = 50 * time.Millisecond
	t.Cleanup(func() { readWait = old })
	e, _ := newTestEngine(t, noon)
	release := make(chan struct{})
	go e.do(func() { <-release })
	time.Sleep(20 * time.Millisecond)
	if _, err := e.List(); !errors.Is(err, ErrBusy) {
		t.Fatalf("list on a busy engine: %v", err)
	}
	start := time.Now()
	if e.Paused() != nil || time.Since(start) > 10*time.Millisecond {
		t.Fatal("Paused waited")
	}
	close(release)
	if _, err := e.List(); err != nil {
		t.Fatal(err)
	}
}

// One person tries at most maxSimsPerMin times a minute and keeps at most maxPerPerson
// automations, one-offs included; others are not held up by it.
func TestEnginePerPersonLimits(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	once := func(id string) Spec {
		return Spec{ID: id, Code: lamp + `on(czujnik, function(v) end)`, Ends: Ends{Runs: 1, At: noon.Add(time.Hour).Unix()}}
	}
	for i := range maxPerPerson {
		if _, err := e.PutOwn(once("raz"+strconv.Itoa(i)), "cloud:7", 10, true, false, nil); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := e.PutOwn(once("za-duzo"), "cloud:7", 10, true, false, nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("past %d: %v", maxPerPerson, err)
	}
	if _, err := e.PutOwn(once("raz0"), "cloud:7", 10, true, false, nil); err != nil {
		t.Fatalf("changing one of theirs: %v", err)
	}
	var err error
	for i := 0; i < maxSimsPerMin && err == nil; i++ {
		_, err = e.PutOwn(once("proba"), "cloud:8", 10, true, true, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.PutOwn(once("proba"), "cloud:8", 10, true, true, nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("past %d tries: %v", maxSimsPerMin, err)
	}
	if _, err := e.PutOwn(once("proba"), "cloud:9", 10, true, true, nil); err != nil {
		t.Fatalf("someone else: %v", err)
	}
}

// Whoever changes only their own is checked as the change is saved, not before.
func TestEngineOwnChanges(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	spec := Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}
	if _, err := e.PutOwn(spec, "cloud:7", 10, true, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.SetEnabledOwn("ganek", false, "cloud:8"); !errors.Is(err, ErrNotAuthor) {
		t.Fatalf("switched by another: %v", err)
	}
	if err := e.SetNotifyOnRunOwn("ganek", true, "cloud:8"); !errors.Is(err, ErrNotAuthor) {
		t.Fatalf("notify by another: %v", err)
	}
	if err := e.DeleteOwn("ganek", "cloud:8"); !errors.Is(err, ErrNotAuthor) {
		t.Fatalf("deleted by another: %v", err)
	}
	if d, err := e.Get("ganek"); err != nil || d.Status != StatusOn {
		t.Fatalf("after others tried: %v %+v", err, d.Summary)
	}
	if err := e.SetEnabledOwn("ganek", false, "cloud:7"); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteOwn("ganek", "cloud:7"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Get("ganek"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after its author deleted it: %v", err)
	}
}

// The home's switch: off, none is loaded and each keeps its own on or off; on again, the
// enabled ones run. A start with the switch off loads none.
func TestEngineHomeSwitch(t *testing.T) {
	dir := t.TempDir()
	var events []Event
	var mu sync.Mutex
	start := func(off bool) *Engine {
		e, err := New(Options{Dir: dir, Host: &fakeHost{applied: make(chan applied, 10)}, Access: func(string, string) string { return LevelFull },
			Now: func() time.Time { return noon }, Loc: time.UTC, Off: off,
			OnEvent: func(ev Event) { mu.Lock(); events = append(events, ev); mu.Unlock() }})
		if err != nil {
			t.Fatal(err)
		}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() { e.Run(stop); close(done) }()
		t.Cleanup(func() { close(stop); <-done })
		return e
	}
	e := start(false)
	if _, err := e.Put(Spec{ID: "ganek", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Put(Spec{ID: "wylaczona", Code: lamp + `on(czujnik, function(v) set(lampa, v) end)`}, "user:test", false, false, nil); err != nil {
		t.Fatal(err)
	}
	e.SetOn(false, "user:tytus")
	if e.On() || e.Watches("CLU1->DIN0001") {
		t.Fatal("still loaded with the switch off")
	}
	e.SetOn(true, "user:tytus")
	if !e.On() || !e.Watches("CLU1->DIN0001") {
		t.Fatal("not loaded again")
	}
	list, _ := e.List()
	for _, a := range list {
		if want := map[string]string{"ganek": StatusOn, "wylaczona": StatusOff}[a.ID]; a.Status != want {
			t.Errorf("%s: %s, want %s", a.ID, a.Status, want)
		}
	}
	mu.Lock()
	var got []string
	for _, ev := range events {
		if ev.ID == "" {
			got = append(got, ev.Action+" "+ev.Actor)
		}
	}
	mu.Unlock()
	if strings.Join(got, ",") != "disabled user:tytus,enabled user:tytus" {
		t.Errorf("events: %v", got)
	}

	off := start(true)
	if off.On() || off.Watches("CLU1->DIN0001") {
		t.Fatal("a start with the switch off loaded them")
	}
	off.SetOn(true, "user:tytus")
	if !off.Watches("CLU1->DIN0001") {
		t.Fatal("not loaded after switching on")
	}
}
