package automation

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

type applied struct {
	actor string
	in    Intent
}

// testCore is a core on a virtual clock that records what it applies.
type testCore struct {
	*core
	t       *testing.T
	clock   time.Time
	levels  map[string]string
	applied []applied
}

func newTestCore(t *testing.T) *testCore {
	tc := &testCore{t: t, clock: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), levels: map[string]string{}}
	tc.core = newCore(func() time.Time { return tc.clock }, func(_, p string) string {
		if l, ok := tc.levels[p]; ok {
			return l
		}
		return LevelFull
	}, func(actor string, in Intent) error {
		tc.applied = append(tc.applied, applied{actor, in})
		return nil
	})
	tc.loc = time.UTC
	tc.lat, tc.lon, tc.hasLocation = 52.23, 21.01, true
	return tc
}

var testInfos = map[string]DeviceInfo{
	"CLU1->DOU0001": {Name: "lampa", Value: 0.0, Methods: []string{"switchOn", "switchOff", "toggle"}, AppSwitch: true},
	"CLU1->DOU0002": {Value: 0.0, Methods: []string{"switchOn", "switchOff"}},
	"CLU1->DIN0001": {Name: "czujnik", Value: 0.0},
	"CLU1->ROL0001": {Name: "roleta", Value: 100.0, Methods: []string{"open", "close", "stop"}},
	"CLU1->DOU0009": {Name: "brama", Value: 0.0, Blocked: true},
}

func (tc *testCore) start(id, code string) error {
	tc.t.Helper()
	return tc.core.start(Spec{ID: id, Code: code}, testInfos)
}

func (tc *testCore) mustStart(id, code string) {
	tc.t.Helper()
	if err := tc.start(id, code); err != nil {
		tc.t.Fatal(err)
	}
}

// to moves the clock forward, firing what falls due on the way.
func (tc *testCore) to(d time.Duration) {
	end := tc.clock.Add(d)
	for {
		next, ok := tc.next()
		if !ok || next.After(end) {
			break
		}
		tc.clock = next
		tc.advance()
	}
	tc.clock = end
}

func (tc *testCore) lastRun(id string) Run {
	tc.t.Helper()
	l := tc.runLogs[id]
	if len(l) == 0 {
		tc.t.Fatalf("%s never ran", id)
	}
	return l[len(l)-1]
}

// roleta declares a cover and the sensor.
const roleta = `local roleta, czujnik = device("CLU1->ROL0001"), device("CLU1->DIN0001")
`

// lamp declares the devices most tests use.
const lamp = `local lampa, czujnik = device("CLU1->DOU0001"), device("CLU1->DIN0001")
`

func TestOnSetsAsTheAutomation(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("ganek", lamp+`on(czujnik, function(v) if v == 1 then set(lampa, 1) end end)`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if len(tc.applied) != 1 || tc.applied[0].actor != "automation:ganek" ||
		!reflect.DeepEqual(tc.applied[0].in, Intent{Kind: "set", Path: "CLU1->DOU0001", Value: 1.0}) {
		t.Fatalf("applied %+v", tc.applied)
	}
	if r := tc.lastRun("ganek"); r.Cause != "change: czujnik" || r.Effects[0].Result != "ok" {
		t.Fatalf("run %+v", r)
	}
	// The same value again is not a change.
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if len(tc.runLogs["ganek"]) != 1 {
		t.Fatal("ran without a change")
	}
}

func TestAccessLevels(t *testing.T) {
	tc := newTestCore(t)
	tc.levels["CLU1->DOU0001"] = LevelHidden
	err := tc.start("a", lamp+`on(czujnik, function() end)`)
	if _, ok := err.(*AccessError); !ok || tc.status["a"] != StatusNoAccess {
		t.Fatalf("hidden device loaded: %v %s", err, tc.status["a"])
	}

	tc.levels["CLU1->DOU0001"] = LevelReadonly
	tc.mustStart("b", lamp+`on(czujnik, function() set(lampa, 1) end)`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if len(tc.applied) != 0 || !strings.Contains(tc.lastRun("b").Error, "read-only") {
		t.Fatalf("readonly device set: %+v %+v", tc.applied, tc.lastRun("b"))
	}

	// Reading a readonly device and triggering on it is fine.
	tc.remove("b")
	tc.levels["CLU1->DIN0001"] = LevelReadonly
	tc.levels["CLU1->DOU0001"] = LevelFull
	tc.mustStart("c", lamp+`on(czujnik, function() if get(czujnik) == 1 then set(lampa, 1) end end)`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if len(tc.applied) != 1 {
		t.Fatalf("applied %+v", tc.applied)
	}

	// Hiding a device later stops the automation, with a reason.
	tc.levels["CLU1->DOU0001"] = LevelHidden
	tc.accessChanged()
	if tc.autos["c"] != nil || tc.status["c"] != StatusNoAccess || !strings.Contains(tc.reason["c"], "DOU0001") {
		t.Fatalf("still running after hiding: %s %s", tc.status["c"], tc.reason["c"])
	}
}

func TestAccessCheckedAgainWhenCarriedOut(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("a", lamp+`on(czujnik, function() set(lampa, 1) end)`)
	// Level drops between the check in set() and carrying it out.
	tc.apply = func(actor string, in Intent) error {
		t.Fatal("applied without access")
		return nil
	}
	tc.levels["CLU1->DOU0001"] = LevelReadonly
	effects := tc.carryOut(tc.autos["a"], []Intent{{Kind: "set", Path: "CLU1->DOU0001", Value: 1.0}})
	if effects[0].Result != "refused: no access" {
		t.Fatalf("%+v", effects)
	}
}

func TestAtRunsOnceAndEnds(t *testing.T) {
	tc := newTestCore(t)
	err := tc.core.start(Spec{ID: "noc", Code: lamp + `at("22:00", function() set(lampa, 1) end)`, Ends: Ends{Runs: 1}}, testInfos)
	if err != nil {
		t.Fatal(err)
	}
	tc.to(9*time.Hour + 59*time.Minute)
	if len(tc.applied) != 0 {
		t.Fatal("ran before 22:00")
	}
	tc.to(2 * time.Minute)
	if len(tc.applied) != 1 || tc.lastRun("noc").At.Hour() != 22 {
		t.Fatalf("applied %+v", tc.applied)
	}
	if tc.status["noc"] != StatusDone || tc.autos["noc"] != nil {
		t.Fatalf("status %s", tc.status["noc"])
	}
}

func TestEndsAtLetsTimersFinish(t *testing.T) {
	tc := newTestCore(t)
	code := `on(czujnik, function(v) if v == 1 then set(lampa, 1) after(600, function() restore(lampa) end) end end)`
	end := tc.clock.Add(time.Minute).Unix()
	if err := tc.core.start(Spec{ID: "a", Code: lamp + code, Ends: Ends{At: end}}, testInfos); err != nil {
		t.Fatal(err)
	}
	tc.stateChanged("CLU1->DIN0001", 1.0)
	tc.stateChanged("CLU1->DOU0001", 1.0) // the house reports the set back
	tc.to(2 * time.Minute)
	if tc.status["a"] != StatusOn {
		t.Fatalf("ended with a timer pending: %s", tc.status["a"])
	}
	tc.stateChanged("CLU1->DIN0001", 0.0)
	tc.stateChanged("CLU1->DIN0001", 1.0) // past ends.at: no new run
	tc.to(10 * time.Minute)
	if len(tc.applied) != 2 || tc.applied[1].in.Value != 0.0 {
		t.Fatalf("applied %+v", tc.applied)
	}
	if tc.status["a"] != StatusDone {
		t.Fatalf("status %s", tc.status["a"])
	}
}

func TestRestoreKeepsSomeoneElsesChange(t *testing.T) {
	tc := newTestCore(t)
	code := `on(czujnik, function(v) if v == 1 then set(lampa, 1) after(60, function() restore(lampa) end) end end)`
	tc.mustStart("a", lamp+code)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	tc.stateChanged("CLU1->DOU0001", 1.0)
	tc.stateChanged("CLU1->DOU0001", 0.5) // someone dimmed it meanwhile
	tc.to(2 * time.Minute)
	if len(tc.applied) != 1 {
		t.Fatalf("restore overrode a manual change: %+v", tc.applied)
	}

	tc.stateChanged("CLU1->DIN0001", 0.0)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	tc.stateChanged("CLU1->DOU0001", 1.0)
	tc.to(2 * time.Minute)
	if len(tc.applied) != 3 || tc.applied[2].in.Value != 0.5 {
		t.Fatalf("restore did not bring back 0.5: %+v", tc.applied)
	}
}

func TestFightPausesBoth(t *testing.T) {
	tc := newTestCore(t)
	var paused []string
	tc.onPause = func(ids []string, why string) { paused = ids }
	tc.mustStart("zapal", lamp+`on(lampa, function(v) if v == 0 then set(lampa, 1) end end)`)
	tc.mustStart("zgas", lamp+`on(lampa, function(v) if v == 1 then set(lampa, 0) end end)`)
	v := 1.0
	for i := 0; i < 30 && tc.autos["zapal"] != nil; i++ {
		tc.stateChanged("CLU1->DOU0001", v)
		v = 1 - v
	}
	if tc.status["zapal"] != StatusPaused || tc.status["zgas"] != StatusPaused {
		t.Fatalf("statuses %s %s", tc.status["zapal"], tc.status["zgas"])
	}
	if len(paused) != 2 || !strings.Contains(tc.reason["zgas"], "fight") {
		t.Fatalf("paused %v: %s", paused, tc.reason["zgas"])
	}
	if len(tc.applied) > maxDeviceActionsPerMin {
		t.Fatalf("%d actions got through", len(tc.applied))
	}
}

func TestTriggersOnlyAtTheTop(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("a", lamp+`on(czujnik, function() on(lampa, function() end) end)`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if !strings.Contains(tc.lastRun("a").Error, "top of the automation") {
		t.Fatalf("%+v", tc.lastRun("a"))
	}
	for code, want := range map[string]string{
		`set(lampa, 1)`: "belong inside",
		`local x = 1`:   "waits for nothing",
		`on(czujnik, function() end) set(lampa, 1)`:               "belong inside",
		`every(1, function() end)`:                                "at most once per",
		`at("25:00", function() end)`:                             "expected HH:MM",
		`on(lampa_x, function() end)`:                             "expected a device",
		`for i = 1, 21 do on(czujnik, function() end) end`:        "at most 20 on()",
		`local d = device on(d("CLU1->DOU0002"), function() end)`: "not declared",
	} {
		err := tc.start("b", lamp+code)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", code, err, want)
		}
	}
}

func TestAfterWaitsASecond(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("a", lamp+`on(czujnik, function() after(0.5, function() set(lampa, 1) end) end)`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if !strings.Contains(tc.lastRun("a").Error, "at least 1s") {
		t.Fatalf("%+v", tc.lastRun("a"))
	}
}

func TestKeepsFailingThenStops(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("a", lamp+`every(60, function() error("broken") end)`)
	tc.to(10 * time.Minute)
	if tc.status["a"] != StatusError || len(tc.runLogs["a"]) != maxConsecutiveErr {
		t.Fatalf("status %s after %d runs", tc.status["a"], len(tc.runLogs["a"]))
	}
	if !strings.Contains(tc.reason["a"], "broken") {
		t.Fatal(tc.reason["a"])
	}
}

func TestExecuteChecksMethods(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("a", roleta+`on(czujnik, function() execute(roleta, "close") end)`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if len(tc.applied) != 1 || tc.applied[0].in.Method != "close" {
		t.Fatalf("%+v", tc.applied)
	}
	tc.mustStart("b", roleta+`on(czujnik, function() execute(roleta, "reset") end)`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if !strings.Contains(tc.lastRun("b").Error, "no method reset") {
		t.Fatalf("%+v", tc.lastRun("b"))
	}
}

func TestSunAndBetween(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("a", lamp+`at("sunset", function() if isNight() and between("14:00", "06:00") then set(lampa, 1) end end)`)
	tc.to(12 * time.Hour)
	if len(tc.applied) != 1 {
		t.Fatalf("applied %+v", tc.applied)
	}
	// Warsaw, end of November: sunset before 15:00 UTC.
	if at := tc.lastRun("a").At; at.Hour() < 13 || at.Hour() > 15 {
		t.Fatalf("sunset at %s", at)
	}
	tc.hasLocation = false
	if err := tc.start("b", lamp+`at("sunset", function() end)`); err == nil || !strings.Contains(err.Error(), "location") {
		t.Fatalf("sun without a location: %v", err)
	}
}

// Asking for access may wait for the main Lua loop: that happens before a run, not within its
// time, and once per device, however many times the run sets it.
func TestAccessAskedBeforeTheRun(t *testing.T) {
	tc := newTestCore(t)
	asked := 0
	tc.access = func(string, string) string {
		asked++
		time.Sleep(maxRunTime + 50*time.Millisecond)
		return LevelFull
	}
	tc.mustStart("a", lamp+`on(czujnik, function() set(lampa, 1) set(lampa, 0) set(lampa, 1) end)`)
	asked = 0
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if r := tc.lastRun("a"); r.Error != "" || len(r.Effects) != 3 {
		t.Fatalf("run %+v", r)
	}
	if asked != 2 {
		t.Fatalf("asked %d times for 2 devices", asked)
	}
}

// A value the device never reported back counts as its own only for a while: a lost command
// is sent again.
func TestSentValueExpires(t *testing.T) {
	tc := newTestCore(t)
	tc.mustStart("a", lamp+`on(czujnik, function(v) if v == 1 then set(lampa, 1) end end)`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	tc.stateChanged("CLU1->DIN0001", 0.0)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if r := tc.lastRun("a"); r.Effects[0].Result != "unchanged" {
		t.Fatalf("right after: %+v", r)
	}
	tc.to(sentFor + time.Second)
	tc.stateChanged("CLU1->DIN0001", 0.0)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if r := tc.lastRun("a"); r.Effects[0].Result != "ok" || len(tc.applied) != 2 {
		t.Fatalf("never reported back: %+v, applied %d", r, len(tc.applied))
	}
}

// ends.runs counts every on() a change runs, also while an after() keeps it loaded.
func TestEndsRunsWithSeveralOn(t *testing.T) {
	tc := newTestCore(t)
	code := lamp + `on(czujnik, function() after(5, function() set(lampa, 1) end) end)
on(czujnik, function() set(lampa, 0.5) end)`
	if err := tc.core.start(Spec{ID: "a", Code: code, Ends: Ends{Runs: 1}}, testInfos); err != nil {
		t.Fatal(err)
	}
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if n := len(tc.runLogs["a"]); n != 1 || len(tc.applied) != 0 {
		t.Fatalf("%d runs, applied %+v", n, tc.applied)
	}
	tc.to(6 * time.Second)
	if tc.status["a"] != StatusDone || len(tc.applied) != 1 {
		t.Fatalf("status %s, applied %+v", tc.status["a"], tc.applied)
	}
}

// An automation with only an after() (the app's "in 10 minutes") is done once it ran.
func TestEndsAfterOnlyTimer(t *testing.T) {
	tc := newTestCore(t)
	code := lamp + `after(600, function() set(lampa, 1) end)`
	if err := tc.core.start(Spec{ID: "a", Code: code, Ends: Ends{Runs: 1}}, testInfos); err != nil {
		t.Fatal(err)
	}
	tc.to(599 * time.Second)
	if tc.status["a"] == StatusDone {
		t.Fatal("done before its timer")
	}
	tc.to(601 * time.Second)
	if tc.status["a"] != StatusDone || len(tc.applied) != 1 || tc.autos["a"] != nil {
		t.Fatalf("status %s, applied %+v", tc.status["a"], tc.applied)
	}
}

// An automation of a cloud member executes only what the app offers for the device; others
// whatever methods it has.
func TestCloudAuthorExecutesAppActions(t *testing.T) {
	tc := newTestCore(t)
	infos := map[string]DeviceInfo{}
	for p, info := range testInfos {
		infos[p] = info
	}
	r := infos["CLU1->ROL0001"]
	r.AppMethods = []string{"close", "open"}
	infos["CLU1->ROL0001"] = r
	start := func(id, author, method string) {
		t.Helper()
		code := roleta + `on(czujnik, function() execute(roleta, "` + method + `") end)`
		if err := tc.core.start(Spec{ID: id, Code: code, Author: author}, infos); err != nil {
			t.Fatal(err)
		}
	}
	start("app", "cloud:7", "close")
	start("more", "cloud:7", "stop")
	start("bot", "agent:bot1", "stop")
	tc.stateChanged("CLU1->DIN0001", 1.0)
	if r := tc.lastRun("app"); r.Error != "" {
		t.Fatalf("an app action: %+v", r)
	}
	if r := tc.lastRun("more"); !strings.Contains(r.Error, "only what the app offers (close, open)") {
		t.Fatalf("more than the app: %+v", r)
	}
	if r := tc.lastRun("bot"); r.Error != "" {
		t.Fatalf("a bot's: %+v", r)
	}
}

// A cloud member's set() is what the app could do: a level from 0 to 100 where the app sets
// one, on and off where it switches, nothing where it does neither.
func TestCloudAuthorSetsAppValues(t *testing.T) {
	tc := newTestCore(t)
	infos := map[string]DeviceInfo{}
	for p, info := range testInfos {
		infos[p] = info
	}
	l := infos["CLU1->DOU0001"]
	l.AppSwitch = true
	infos["CLU1->DOU0001"] = l
	r := infos["CLU1->ROL0001"]
	r.AppSetMax = 100
	infos["CLU1->ROL0001"] = r
	start := func(id, code string) {
		t.Helper()
		code = lamp + roletaOnly + `on(czujnik, function() ` + code + ` end)`
		if err := tc.core.start(Spec{ID: id, Code: code, Author: "cloud:7"}, infos); err != nil {
			t.Fatal(err)
		}
	}
	start("on", `set(lampa, 1)`)
	start("bool", `set(lampa, false)`)
	start("dim", `set(lampa, 0.5)`)
	start("level", `set(roleta, 40)`)
	start("huge", `set(roleta, 1e9)`)
	start("text", `set(roleta, "x")`)
	tc.stateChanged("CLU1->DIN0001", 1.0)
	for id, want := range map[string]string{
		"on": "", "bool": "", "level": "",
		"dim": "only switches", "huge": "from 0 to 100", "text": "from 0 to 100",
	} {
		r := tc.lastRun(id)
		if (want == "") != (r.Error == "") || !strings.Contains(r.Error, want) {
			t.Errorf("%s: %q", id, r.Error)
		}
	}
	// Without either, the app does not set it.
	if err := tc.core.start(Spec{ID: "none", Author: "cloud:7", Code: `local z, c = device("CLU1->DOU0002"), device("CLU1->DIN0001")
on(c, function() set(z, 1) end)`}, infos); err != nil {
		t.Fatal(err)
	}
	tc.stateChanged("CLU1->DIN0001", 2.0)
	if r := tc.lastRun("none"); !strings.Contains(r.Error, "does not set it") {
		t.Fatalf("none: %+v", r)
	}
}

const roletaOnly = `local roleta = device("CLU1->ROL0001")
`

// One that takes too long on every change is paused, though each run is under the limit.
func TestBusyAutomationPaused(t *testing.T) {
	old := maxBusyPerMin
	maxBusyPerMin = 300 * time.Millisecond
	t.Cleanup(func() { maxBusyPerMin = old })
	tc := newTestCore(t)
	code := lamp + `on(czujnik, function() local x = 0 for i = 1, 3e6 do x = x + 1 end end)`
	if err := tc.core.start(Spec{ID: "ciezka", Code: code}, testInfos); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 40 && tc.autos["ciezka"] != nil; i++ {
		tc.stateChanged("CLU1->DIN0001", float64(i))
	}
	if st := tc.status["ciezka"]; st != StatusPaused || !strings.Contains(tc.reason["ciezka"], "of the last minute") {
		t.Fatalf("%s: %s", st, tc.reason["ciezka"])
	}
	if r := tc.lastRun("ciezka"); !strings.HasPrefix(r.Error, "paused:") {
		t.Fatalf("the last run's log: %+v", r)
	}
}
