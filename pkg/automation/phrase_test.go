package automation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const kanapa = lamp + `phrase({"zapal kanapa", "zapal kanapę"}, function() set(lampa, 1) end)
phrase({"zgaś kanapę"}, function() set(lampa, 0) end)
`

func anyone(string, bool) bool { return true }

func putOn(t *testing.T, e *Engine, id, code string) {
	t.Helper()
	sim, err := e.Put(Spec{ID: id, Code: code, Text: "text of " + id}, "user:test", true, false, nil)
	if err != nil || sim.Error != "" {
		t.Fatalf("put %s: %v %+v", id, err, sim)
	}
}

func say(t *testing.T, e *Engine, text string) PhraseRun {
	t.Helper()
	res, err := e.RunPhrase(t.Context(), text, "cloud:7", anyone)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func status(t *testing.T, e *Engine, id string) Summary {
	t.Helper()
	d, err := e.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return d.Summary
}

// restarted is a new engine on e's files, as after a restart of vclu.
func restarted(t *testing.T, e *Engine) *Engine {
	t.Helper()
	opts := e.opts
	opts.Host = &fakeHost{applied: make(chan applied, 100)}
	e2, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { e2.Run(stop); close(done) }()
	t.Cleanup(func() { close(stop); <-done })
	return e2
}

// An automation with only phrases stays on after loading, a run and a restart.
func TestPhraseOnlyStaysOn(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	putOn(t, e, "kanapa", lamp+`phrase({"zapal kanapa"}, function() set(lampa, 1) after(5, function() set(lampa, 0) end) end)`)
	say(t, e, "zapal kanapa")
	if s := status(t, e, "kanapa"); s.Status != StatusOn || len(s.Phrases) != 1 || s.Triggers[0] != "phrase zapal kanapa" {
		t.Fatalf("%+v", s)
	}
	e = restarted(t, e)
	if s := status(t, e, "kanapa"); s.Status != StatusOn {
		t.Fatalf("after a restart: %+v", s)
	}
	if res := say(t, e, "zapal kanapa"); !res.Matched {
		t.Fatal("does not run after a restart")
	}
}

// after() timers of a phrase running out do not end the automation.
func TestPhraseOutlivesItsTimers(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("a", lamp+`phrase({"zapal kanapa"}, function() after(5, function() set(lampa, 1) end) end)`)
	a, p, text := tc.findPhrase("zapal kanapa", nil)
	tc.runPhrase(a, p, text)
	tc.to(time.Minute)
	if len(tc.applied) != 1 || tc.status["a"] != StatusOn {
		t.Fatalf("%v, %s", tc.applied, tc.status["a"])
	}
}

// The whole text matches, but for case, punctuation, spaces and how letters are composed.
func TestPhraseMatching(t *testing.T) {
	e, host := newTestEngine(t, noon)
	putOn(t, e, "kanapa", kanapa)
	for _, said := range []string{"Zapal kanapę!", "  ZAPAL,  KANAPĘ ", "zapal kanape\u0328", "zapal kanapa."} {
		res := say(t, e, said)
		if !res.Matched || res.ID != "kanapa" || res.Text != "text of kanapa" || res.Run == nil || len(res.Run.Effects) != 1 {
			t.Fatalf("%q: %+v", said, res)
		}
	}
	if a := <-host.applied; a.actor != "automation:kanapa" || a.in.Value != 1.0 {
		t.Fatalf("applied %+v", a)
	}
	for _, said := range []string{"zapal kanapę w salonie", "zapal", "zapal kanape", "zapalkanapę", "", "?!"} {
		if res := say(t, e, said); res != (PhraseRun{}) {
			t.Errorf("%q matched: %+v", said, res)
		}
	}
	if res := say(t, e, "zgaś kanapę"); res.Run == nil || res.Run.Effects[0].Value != 0.0 {
		t.Fatalf("the other callback: %+v", res)
	}
}

func TestPhraseRefused(t *testing.T) {
	list := func(n int) string {
		var out []string
		for i := range n {
			out = append(out, `"zdanie `+strings.Repeat("x", i+1)+`"`)
		}
		return "{" + strings.Join(out, ", ") + "}"
	}
	const fn = `, function() end)`
	for code, want := range map[string]string{
		`on(czujnik, function() phrase({"zapal kanapa"}` + fn + ` end)`:            "not inside a callback",
		`local p = phrase on(czujnik, function() p({"zapal kanapa"}` + fn + `end)`: "",
		`local p = phrase p({"zapal kanapa"}` + fn:                                 "in quotes",
		`phrase({""}` + fn:                                       "3 to 80 characters",
		`phrase({"a!!!!"}` + fn:                                  "3 to 80 characters",
		`phrase({"` + strings.Repeat("ą", 81) + `"}` + fn:        "3 to 80 characters",
		`phrase({"abc` + strings.Repeat("!", 500) + `"}` + fn:    "3 to 80 characters",
		`phrase({}` + fn:                                         "in quotes",
		`phrase("zapal kanapa"` + fn:                             "in quotes",
		`local s = "zapal kanapa" phrase({s}` + fn:               "in quotes",
		`phrase({"zapal kanapa"})`:                               "and a function",
		`phrase({"zapal kanapa"}, 5)`:                            "function",
		`phrase(` + list(11) + fn:                                "at most 10 phrases",
		`phrase(` + list(9) + fn + ` phrase({"aaa", "bbb"}` + fn: "at most 10 phrases",
		`phrase({"zapal"}` + fn + ` phrase({"Zapal!"}` + fn:      "two phrase()",
		`phrase(` + list(10) + fn:                                "",
		`phrase({"` + strings.Repeat("ą", 80) + `"}` + fn:        "",
		// A function of its own by that name is no trigger: older code keeps working.
		`local function phrase(x) return x end on(czujnik, function() phrase(1) end)`: "",
	} {
		err := newTestCore(t).start("a", lamp+code)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}
	}
	if p := Phrases(`local function phrase(x) end phrase({"zapal kanapa"})`); p != nil {
		t.Errorf("phrases of its own function: %v", p)
	}
}

// One phrase belongs to one automation: a save, a dry run and enabling are refused, while the
// one that has it is enabled; the refusal does not name it.
func TestPhraseTaken(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	putOn(t, e, "kanapa", kanapa)
	other := Spec{ID: "sofa", Code: lamp + `phrase({"Zapal KANAPĘ."}, function() end)`}
	refused := func(what string, err error) {
		t.Helper()
		var taken *PhraseTakenError
		if !errors.As(err, &taken) || taken.By.ID != "kanapa" || taken.By.Author != "user:test" || len(taken.By.Devices) != 2 {
			t.Fatalf("%s: %v", what, err)
		}
		if strings.Contains(err.Error(), "text of") || !strings.Contains(taken.Named(), "text of kanapa") {
			t.Fatalf("%s: %q, %q", what, err, taken.Named())
		}
	}
	_, err := e.Put(other, "user:test", true, true, nil)
	refused("dry run", err)
	_, err = e.Put(other, "user:test", true, false, nil)
	refused("save", err)
	_, err = e.PutOwn(other, "cloud:8", 10, true, false, nil)
	refused("a member's save", err)
	if _, err := e.Stored("sofa"); !errors.Is(err, ErrNotFound) {
		t.Fatal("a refused one was saved")
	}
	putOn(t, e, "kanapa", kanapa+"-- its own phrases are not taken\n")

	if err := e.SetEnabled("kanapa", false, "user:test"); err != nil {
		t.Fatal(err)
	}
	putOn(t, e, "sofa", other.Code)
	if err := e.SetEnabled("sofa", false, "user:test"); err != nil {
		t.Fatal(err)
	}
	if err := e.SetEnabled("kanapa", true, "user:test"); err != nil {
		t.Fatal(err)
	}
	refused("enable", e.SetEnabled("sofa", true, "user:test"))
	if s := status(t, e, "sofa"); s.Enabled {
		t.Fatal("enabled")
	}
	// Paused, it keeps its phrases.
	if err := e.PauseAll(true, "user:test"); err != nil {
		t.Fatal(err)
	}
	refused("enable while paused", e.SetEnabled("sofa", true, "user:test"))
}

// Many saves of one phrase at once: one gets it.
func TestPhraseTakenAtOnce(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.Put(Spec{ID: "a" + string(rune('0'+i)), Code: kanapa}, "user:test", true, false, nil)
		}()
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		var taken *PhraseTakenError
		if err == nil {
			saved++
		} else if !errors.As(err, &taken) {
			t.Error(err)
		}
	}
	if saved != 1 || !say(t, e, "zapal kanapa").Matched {
		t.Fatalf("%d saved", saved)
	}
}

// Two with one phrase, from files copied by hand: neither runs, both say why without naming the
// other; with one off, the other runs again.
func TestPhraseClash(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	putOn(t, e, "kanapa", kanapa)
	for _, ext := range []string{".lua", ".json"} {
		raw, err := os.ReadFile(filepath.Join(e.opts.Dir, "kanapa"+ext))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(e.opts.Dir, "sofa"+ext), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	neither := func(what string, e *Engine) {
		t.Helper()
		for id, other := range map[string]string{"kanapa": "sofa", "sofa": "kanapa"} {
			if s := status(t, e, id); s.Status != StatusError || !strings.Contains(s.Reason, "same phrase") || strings.Contains(s.Reason, other+" ") {
				t.Fatalf("%s, %s: %+v", what, id, s)
			}
		}
		if res := say(t, e, "zapal kanapa"); res.Matched {
			t.Fatalf("%s: ran %+v", what, res)
		}
	}
	e = restarted(t, e)
	neither("restart", e)
	if err := e.PauseAll(true, "user:test"); err != nil {
		t.Fatal(err)
	}
	if err := e.PauseAll(false, "user:test"); err != nil {
		t.Fatal(err)
	}
	neither("resume", e)

	if err := e.SetEnabled("sofa", false, "user:test"); err != nil {
		t.Fatal(err)
	}
	if res := say(t, e, "zapal kanapa"); res.ID != "kanapa" {
		t.Fatalf("with the other off: %+v", res)
	}
}

// The old code of a file changed by hand still runs when another takes its phrase: the phrase
// runs the one that has it now, and stops neither.
func TestPhraseClashLoaded(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	putOn(t, e, "a", kanapa)
	if err := os.WriteFile(filepath.Join(e.opts.Dir, "a.lua"), []byte(kanapa+"-- by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	putOn(t, e, "b", kanapa)
	for range 2 {
		if res := say(t, e, "zapal kanapa"); res.ID != "b" || res.Run == nil {
			t.Fatalf("%+v", res)
		}
	}
	if s := status(t, e, "b"); s.Status != StatusOn {
		t.Fatalf("%+v", s)
	}
}

// The author's access that could not be read for a moment (hidden) does not let someone with
// read-only access control the device, and the run goes by the levels the check saw.
func TestPhraseAccessFlaps(t *testing.T) {
	for _, first := range []string{LevelHidden, LevelReadonly} {
		e, host := newTestEngine(t, noon)
		putOn(t, e, "kanapa", kanapa+`on(czujnik, function() set(lampa, 0.5) end)`)
		asked := map[string]bool{}
		e.do(func() {
			e.core.access = func(_, path string) string {
				if !asked[path] {
					asked[path] = true
					return first
				}
				return LevelFull
			}
		})
		res, err := e.RunPhrase(t.Context(), "zapal kanapa", "cloud:7", func(_ string, control bool) bool { return !control })
		if err != nil || len(host.applied) != 0 || (first == LevelHidden && res.Matched) {
			t.Fatalf("%s: %+v %v, applied %d", first, res, err, len(host.applied))
		}
		// The next run asks again.
		e.StateChanged("CLU1->DIN0001", 1.0)
		select {
		case <-host.applied:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the next run kept the old levels", first)
		}
	}
}

// Someone who gave up before the engine took the phrase, or during the access check, does not
// get it run later.
func TestPhraseGivenUp(t *testing.T) {
	e, host := newTestEngine(t, noon)
	putOn(t, e, "kanapa", kanapa)
	ctx, cancel := context.WithCancel(t.Context())
	during := func(string, bool) bool { cancel(); return true }
	for range 2 { // the second is done before the engine takes it
		if res, err := e.RunPhrase(ctx, "zapal kanapa", "cloud:7", during); !errors.Is(err, context.Canceled) || res.Matched {
			t.Fatalf("%+v %v", res, err)
		}
	}
	if len(host.applied) != 0 || status(t, e, "kanapa").LastRun != nil {
		t.Fatal("it ran")
	}
}

// An automation whose time passed no longer has its phrase, also while all are paused.
func TestPhraseTimePassed(t *testing.T) {
	en := Entry{Meta: Meta{Enabled: true}}
	en.Ends.At = noon.Unix()
	if en.holdsPhrases(noon) || !en.holdsPhrases(noon.Add(-time.Second)) {
		t.Fatal("ends.at")
	}
}

// Someone without full access to a device it controls, or who does not see another it uses,
// gets the answer to an unknown phrase; a device the automation only reads need not be full.
func TestPhraseWhoMay(t *testing.T) {
	e, host := newTestEngine(t, noon)
	e.opts.Access = func(_, path string) string {
		if path == "CLU1->DIN0001" {
			return LevelReadonly
		}
		return LevelFull
	}
	e.core.access = e.opts.Access
	putOn(t, e, "kanapa", `local lampa, czujnik, brama = device("CLU1->DOU0001"), device("CLU1->DIN0001"), device("CLU1->DOU0009")
phrase({"zapal kanapa"}, function() set(lampa, 1) end)`)
	as := func(levels map[string]string) PhraseRun {
		res, err := e.RunPhrase(t.Context(), "zapal kanapa", "cloud:7", func(path string, control bool) bool {
			return levels[path] == LevelFull || (!control && levels[path] == LevelReadonly)
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	const lampa, czujnik, brama = "CLU1->DOU0001", "CLU1->DIN0001", "CLU1->DOU0009"
	check := func(what string) {
		t.Helper()
		if res := as(map[string]string{lampa: LevelReadonly, czujnik: LevelFull, brama: LevelFull}); res != (PhraseRun{}) {
			t.Errorf("%s: read-only on the lamp: %+v", what, res)
		}
		if res := as(map[string]string{lampa: LevelFull, brama: LevelFull}); res != (PhraseRun{}) {
			t.Errorf("%s: the sensor hidden: %+v", what, res)
		}
	}
	check("on")
	if len(host.applied) != 0 || status(t, e, "kanapa").LastRun != nil {
		t.Fatal("it ran")
	}
	enough := map[string]string{lampa: LevelFull, czujnik: LevelReadonly, brama: LevelReadonly}
	if err := e.PauseAll(true, "user:test"); err != nil {
		t.Fatal(err)
	}
	check("paused")
	if res := as(enough); !res.Matched || !res.Paused {
		t.Fatalf("paused, enough access: %+v", res)
	}
	if err := e.PauseAll(false, "user:test"); err != nil {
		t.Fatal(err)
	}
	if res := as(enough); !res.Matched || res.Run == nil {
		t.Fatalf("enough access: %+v", res)
	}
}

// Paused, by a person (also over a restart) or alone by a safety limit: matched, nothing runs.
func TestPhrasePaused(t *testing.T) {
	e, host := newTestEngine(t, noon)
	putOn(t, e, "kanapa", kanapa)
	paused := func(what string, e *Engine) {
		t.Helper()
		if res := say(t, e, "zapal kanapa"); !res.Matched || !res.Paused || res.Run != nil || res.ID != "kanapa" {
			t.Fatalf("%s: %+v", what, res)
		}
		if res := say(t, e, "zapal lampę"); res.Matched {
			t.Fatalf("%s: unknown phrase %+v", what, res)
		}
	}
	for i := range maxDeviceActionsPerMin + 1 { // on and off, past the limit
		say(t, e, []string{"zapal kanapa", "zgaś kanapę"}[i%2])
	}
	if s := status(t, e, "kanapa"); s.Status != StatusPaused {
		t.Fatalf("%+v", s)
	}
	for len(host.applied) > 0 {
		<-host.applied
	}
	paused("safety limit", e)
	if err := e.PauseAll(true, "user:test"); err != nil {
		t.Fatal(err)
	}
	paused("everything", e)
	paused("after a restart", restarted(t, e))
	if len(host.applied) != 0 {
		t.Fatal("something ran")
	}
}

// The simulation runs every phrase() once, each from the state at the start, with its timers.
func TestPhraseSimulation(t *testing.T) {
	e, host := newTestEngine(t, noon)
	spec := Spec{ID: "kanapa", Ends: Ends{Runs: 1}, Code: lamp + `
phrase({"zapal kanapa"}, function() set(lampa, 1) after(3600, function() restore(lampa) end) end)
phrase({"zgaś kanapę"}, function() if get(lampa) == 0 then notify("nie świeci") else notify("świeci") end end)`}
	sim, err := e.Simulate(spec, nil)
	if err != nil || sim.Error != "" || sim.Status != StatusOn || len(sim.Runs) != 3 {
		t.Fatalf("%v %+v", err, sim)
	}
	if r := sim.Runs[0]; r.Cause != "phrase zapal kanapa" || r.Effects[0].Value != 1.0 {
		t.Errorf("first %+v", r)
	}
	if r := sim.Runs[1]; r.Cause != "after" || r.Effects[0].Value != 0.0 {
		t.Errorf("its timer %+v", r)
	}
	if r := sim.Runs[2]; r.Cause != "phrase zgaś kanapę" || r.Effects[0].Text != "nie świeci" {
		t.Errorf("second %+v", r)
	}
	if !sim.To.Equal(noon.Add(time.Hour)) || len(host.applied) != 0 {
		t.Errorf("to %s, %d applied", sim.To, len(host.applied))
	}
	// A callback that fails leaves the save off.
	bad, err := e.Put(Spec{ID: "zla", Code: lamp + `phrase({"dobranoc"}, function() error("zle") end) phrase({"dzień dobry"}, function() end)`}, "user:test", true, false, nil)
	if err != nil || !strings.Contains(bad.Error, "zle") || status(t, e, "zla").Enabled {
		t.Fatalf("%v %+v", err, bad)
	}
}

func TestPhraseEndsAfterOneRun(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	if _, err := e.Put(Spec{ID: "raz", Code: kanapa, Ends: Ends{Runs: 1}}, "user:test", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if !say(t, e, "zapal kanapa").Matched || status(t, e, "raz").Status != StatusDone {
		t.Fatal("not done after its run")
	}
	if say(t, e, "zgaś kanapę").Matched {
		t.Fatal("ran again")
	}
	putOn(t, e, "nowa", kanapa) // an ended one frees its phrases

	// Its timer still waits, but it no longer hears.
	tc := newTestCore(t)
	if err := tc.core.start(Spec{ID: "a", Ends: Ends{Runs: 1}, Code: lamp + `phrase({"zapal kanapa"}, function() after(60, function() end) end)`}, testInfos); err != nil {
		t.Fatal(err)
	}
	a, p, text := tc.findPhrase("zapal kanapa", nil)
	tc.runPhrase(a, p, text)
	if a, _, _ := tc.findPhrase("zapal kanapa", nil); a != nil || tc.status["a"] != StatusOn {
		t.Fatalf("after its one run: %v, %s", a, tc.status["a"])
	}
}

// The run log names the phrase; the event for the house history names who said it.
func TestPhraseLogged(t *testing.T) {
	var mu sync.Mutex
	var events []Event
	e, _ := newTestEngine(t, noon)
	e.opts.OnEvent = func(ev Event) { mu.Lock(); events = append(events, ev); mu.Unlock() }
	putOn(t, e, "kanapa", kanapa)
	res := say(t, e, "ZAPAL kanapę!")
	d, _ := e.Get("kanapa")
	if len(d.Runs) != 1 || d.Runs[0].Cause != "phrase zapal kanapę" || res.Run.Cause != d.Runs[0].Cause {
		t.Fatalf("runs %+v, answer %+v", d.Runs, res.Run)
	}
	mu.Lock()
	defer mu.Unlock()
	if last := events[len(events)-1]; last.ID != "kanapa" || last.Action != "ran" || last.Actor != "cloud:7" {
		t.Fatalf("events %+v", events)
	}
}

// Off or stopped, nothing runs; stopped is an error, not an unknown phrase.
func TestPhraseOffAndStopped(t *testing.T) {
	e, _ := newTestEngine(t, noon)
	putOn(t, e, "kanapa", kanapa)
	e.SetOn(false, "user:test")
	if say(t, e, "zapal kanapa").Matched {
		t.Fatal("ran while off")
	}
	idle, err := New(Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	close(stop)
	idle.Run(stop)
	if _, err := idle.RunPhrase(t.Context(), "zapal kanapa", "cloud:7", anyone); !errors.Is(err, ErrBusy) {
		t.Fatalf("stopped: %v", err)
	}
}
