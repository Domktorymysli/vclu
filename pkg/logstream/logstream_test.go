package logstream

import (
	"bytes"
	"io"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// lines logs each line through a LogStream at level and returns stdout and the buffered messages.
func lines(t *testing.T, level string, in ...string) (stdout string, buffered []string) {
	t.Helper()
	var out bytes.Buffer
	ls := NewLogStream(&out, 100)
	if level != "-" {
		if err := ls.SetLevel(level); err != nil {
			t.Fatal(err)
		}
	}
	l := log.New(ls, "", log.Ldate|log.Ltime)
	for _, s := range in {
		l.Println(s)
	}
	for _, e := range ls.GetHistory() {
		buffered = append(buffered, e.Message)
	}
	return out.String(), buffered
}

var sample = []string{
	"[DEBUG] MQTT[MQTT]:publish(x)",
	"[INFO] module loaded",
	"[WARN] sensor stale",
	"[ERROR] module broke",
	"[MQTT] connected",
	"plain print from a module",
}

func TestLevelDefaultHidesDebugFromStdout(t *testing.T) {
	stdout, buffered := lines(t, "-", sample...)
	if strings.Contains(stdout, "[DEBUG]") {
		t.Errorf("debug on stdout at the default level:\n%s", stdout)
	}
	for _, s := range sample[1:] {
		if !strings.Contains(stdout, s) {
			t.Errorf("%q missing from stdout:\n%s", s, stdout)
		}
	}
	if len(buffered) != len(sample)-1 || strings.Contains(strings.Join(buffered, "\n"), "[DEBUG]") || strings.Contains(strings.Join(buffered, "\n"), "publish") {
		t.Errorf("ring buffer at the default level %q, want all but the debug line", buffered)
	}
}

func TestLevelFiltersStdout(t *testing.T) {
	for _, c := range []struct {
		level string
		want  []string // sample lines on stdout, by their start
	}{
		{"debug", sample},
		{"info", sample[1:]},
		{"", sample[1:]},
		{"WARN", sample[2:4]},
		{"warning", sample[2:4]},
		{"error", sample[3:4]},
	} {
		stdout, buffered := lines(t, c.level, sample...)
		if got := strings.Count(stdout, "\n"); got != len(c.want) {
			t.Errorf("level %q: %d lines on stdout, want %d:\n%s", c.level, got, len(c.want), stdout)
		}
		for _, s := range c.want {
			if !strings.Contains(stdout, s) {
				t.Errorf("level %q: %q missing from stdout", c.level, s)
			}
		}
		// the buffer keeps info and above whatever the level; debug only at level debug
		want := len(sample) - 1
		if c.level == "debug" {
			want = len(sample)
		}
		if len(buffered) != want {
			t.Errorf("level %q: ring buffer has %d lines, want %d", c.level, len(buffered), want)
		}
	}
}

func TestLevelUnknownIsInfo(t *testing.T) {
	var out bytes.Buffer
	ls := NewLogStream(&out, 10)
	_ = ls.SetLevel("debug")
	if err := ls.SetLevel("verbose"); err == nil {
		t.Error("SetLevel(verbose): no error")
	}
	l := log.New(ls, "", log.Ldate|log.Ltime)
	l.Println("[DEBUG] hidden")
	l.Println("[INFO] shown")
	if strings.Contains(out.String(), "hidden") || !strings.Contains(out.String(), "shown") {
		t.Errorf("unknown level does not behave as info:\n%s", out.String())
	}
}

// An untagged line keeps what the text says: Go's "failed" lines pass a warn or error level.
func TestLevelUntaggedErrorPassesErrorLevel(t *testing.T) {
	stdout, _ := lines(t, "error", "[HomeKit] failed to start: boom", "Warning: no translations", "[MQTT] connected")
	if !strings.Contains(stdout, "failed to start") {
		t.Errorf("untagged error line missing at level error:\n%s", stdout)
	}
	if strings.Contains(stdout, "connected") || strings.Contains(stdout, "translations") {
		t.Errorf("info or warning line at level error:\n%s", stdout)
	}
}

// The level tag decides: a debug line that mentions an error stays off stdout.
func TestLevelTagWins(t *testing.T) {
	stdout, _ := lines(t, "info", "[DEBUG] [CLIENT-REPORT] from 10.0.0.2 values={1}", "[DEBUG] retry after error")
	if stdout != "" {
		t.Errorf("tagged debug on stdout:\n%s", stdout)
	}
}

// log.Lshortfile (--verbose) puts file:line before the tag.
func TestLevelWithShortfile(t *testing.T) {
	var out bytes.Buffer
	ls := NewLogStream(&out, 10)
	l := log.New(ls, "", log.Ldate|log.Ltime|log.Lshortfile)
	l.Println("[DEBUG] hidden")
	l.Println("[INFO] shown")
	if strings.Contains(out.String(), "hidden") || !strings.Contains(out.String(), "shown") {
		t.Errorf("Lshortfile line filtered wrong:\n%s", out.String())
	}
}

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]int32{"debug": LevelDebug, "": LevelInfo, " Info ": LevelInfo, "warn": LevelWarn, "warning": LevelWarn, "ERROR": LevelError} {
		got, err := ParseLevel(in)
		if err != nil || got != want {
			t.Errorf("ParseLevel(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if got, err := ParseLevel("trace"); err == nil || got != LevelInfo {
		t.Errorf("ParseLevel(trace) = %d, %v; want info and an error", got, err)
	}
}

// A recovered panic is logged untagged and without "error"; it must pass a warn or error level.
func TestLevelUntaggedPanicPassesErrorLevel(t *testing.T) {
	stdout, _ := lines(t, "error", "[RUNTIME] panic in work item \"tick\": boom\ngoroutine 1 [running]:")
	if !strings.Contains(stdout, "panic in work item") {
		t.Errorf("panic line missing at level error:\n%s", stdout)
	}
}

// A debug line kept off stdout still reaches the panel's live log while debug is kept.
func TestLevelFilteredLineStillBroadcast(t *testing.T) {
	var out bytes.Buffer
	ls := NewLogStream(&out, 10)
	ls.KeepDebug()
	ch := ls.Subscribe()
	defer ls.Unsubscribe(ch)
	log.New(ls, "", log.Ldate|log.Ltime).Println("[DEBUG] quiet")
	select {
	case e := <-ch:
		if !strings.Contains(e.Message, "quiet") {
			t.Errorf("broadcast %q", e.Message)
		}
	default:
		t.Error("debug line not broadcast")
	}
	if out.Len() != 0 {
		t.Errorf("debug on stdout: %q", out.String())
	}
}

// SetLevel while lines are written (run with -race).
func TestLevelSetWhileWriting(t *testing.T) {
	ls := NewLogStream(io.Discard, 50)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			_ = ls.SetLevel([]string{"debug", "info", "warn", "error"}[i%4])
		}
	}()
	l := log.New(ls, "", 0)
	for i := 0; i < 200; i++ {
		l.Println("[DEBUG] x")
		l.Println("[INFO] y")
	}
	<-done
	if got := ls.EntryCount(); got != 50 {
		t.Errorf("ring buffer has %d entries, want 50", got)
	}
}

// Every hook gets each entry; one stopped gets nothing more.
func TestAddHook(t *testing.T) {
	ls := NewLogStream(io.Discard, 10)
	var a, b []string
	stopA := ls.AddHook(func(e LogEntry) { a = append(a, e.Message) })
	ls.AddHook(func(e LogEntry) { b = append(b, e.TagLevel) })
	l := log.New(ls, "", 0)
	l.Printf("[ERROR] one")
	stopA()
	stopA()
	l.Printf("two")
	if len(a) != 1 || len(b) != 2 || b[0] != "error" || b[1] != "" {
		t.Errorf("a %q b %q", a, b)
	}
}

func withClock(ls *LogStream) *fakeClock {
	c := &fakeClock{t: time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC)}
	ls.now = c.now
	return c
}

func messages(ls *LogStream) []string {
	var out []string
	for _, e := range ls.GetHistory() {
		out = append(out, e.Message)
	}
	return out
}

// Without a request a debug line is neither buffered, broadcast, given to a hook nor on stdout.
func TestDebugDroppedByDefault(t *testing.T) {
	var out bytes.Buffer
	ls := NewLogStream(&out, 10)
	ch := ls.Subscribe()
	defer ls.Unsubscribe(ch)
	hooked := 0
	ls.AddHook(func(LogEntry) { hooked++ })
	l := log.New(ls, "", log.Ldate|log.Ltime)
	l.Println("[DEBUG] MQTT[MQTT]:publish(x)")
	l.Println("[DEBUG] retry after error")
	if ls.EntryCount() != 0 || len(ls.GetSources()) != 0 || out.Len() != 0 || hooked != 0 || len(ch) != 0 {
		t.Errorf("debug kept: buffer %q sources %v stdout %q hooks %d broadcast %d",
			messages(ls), ls.GetSources(), out.String(), hooked, len(ch))
	}
}

// KeepDebug keeps debug for 15 minutes, then it stops by itself; stdout stays at its level.
func TestKeepDebugWindow(t *testing.T) {
	var out bytes.Buffer
	ls := NewLogStream(&out, 10)
	clk := withClock(ls)
	l := log.New(ls, "", 0)

	if !ls.DebugUntil().IsZero() {
		t.Fatal("a window open before KeepDebug")
	}
	until, on := ls.KeepDebug()
	if on || !until.Equal(clk.t.Add(15*time.Minute)) || !ls.DebugUntil().Equal(until) {
		t.Fatalf("KeepDebug = %v, %v; DebugUntil %v", until, on, ls.DebugUntil())
	}
	l.Println("[DEBUG] one")
	clk.t = clk.t.Add(14*time.Minute + 59*time.Second)
	l.Println("[DEBUG] two")
	if _, on := ls.KeepDebug(); !on {
		t.Error("second KeepDebug: on false inside the window")
	}
	clk.t = clk.t.Add(15 * time.Minute)
	l.Println("[DEBUG] three")
	if !ls.DebugUntil().IsZero() {
		t.Errorf("window still open after 15 minutes: %v", ls.DebugUntil())
	}
	if _, on := ls.KeepDebug(); on {
		t.Error("KeepDebug after the window: on true")
	}
	ls.StopDebug()
	l.Println("[DEBUG] four")
	l.Println("[INFO] five")

	got := strings.Join(messages(ls), ",")
	if got != "[DEBUG] one,[DEBUG] two,[INFO] five" {
		t.Errorf("buffer %q", got)
	}
	if strings.Contains(out.String(), "DEBUG") || !strings.Contains(out.String(), "five") {
		t.Errorf("stdout %q", out.String())
	}
}

// At level debug every debug line is kept and KeepDebug says it was on.
func TestKeepDebugAtLevelDebug(t *testing.T) {
	ls := NewLogStream(io.Discard, 10)
	_ = ls.SetLevel("debug")
	if !ls.DebugAlways() {
		t.Error("DebugAlways false at level debug")
	}
	if _, on := ls.KeepDebug(); !on {
		t.Error("KeepDebug at level debug: on false")
	}
	ls.StopDebug()
	log.New(ls, "", 0).Println("[DEBUG] kept")
	if ls.EntryCount() != 1 {
		t.Errorf("buffer %q", messages(ls))
	}
}

// KeepDebug and StopDebug while lines are written (run with -race).
func TestKeepDebugWhileWriting(t *testing.T) {
	ls := NewLogStream(io.Discard, 50)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			if i%2 == 0 {
				ls.KeepDebug()
			} else {
				ls.StopDebug()
			}
			_ = ls.DebugUntil()
		}
	}()
	l := log.New(ls, "", 0)
	for i := 0; i < 200; i++ {
		l.Println("[DEBUG] x")
	}
	<-done
}

// Remaining counts down on the stream's clock.
func TestKeepDebugRemaining(t *testing.T) {
	ls := NewLogStream(io.Discard, 10)
	clk := withClock(ls)
	if ls.Remaining() != 0 {
		t.Fatal("time left without a window")
	}
	ls.KeepDebug()
	clk.t = clk.t.Add(5 * time.Minute)
	if got := ls.Remaining(); got != 10*time.Minute {
		t.Errorf("Remaining after 5 min = %v", got)
	}
	clk.t = clk.t.Add(10 * time.Minute)
	if got := ls.Remaining(); got != 0 {
		t.Errorf("Remaining after the window = %v", got)
	}
}

// Of calls at once only one finds no window before it.
func TestKeepDebugConcurrentOnce(t *testing.T) {
	ls := NewLogStream(io.Discard, 10)
	var wg sync.WaitGroup
	var first atomic.Int32
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, on := ls.KeepDebug(); !on {
				first.Add(1)
			}
		}()
	}
	wg.Wait()
	if first.Load() != 1 {
		t.Errorf("%d calls saw no window before them, want 1", first.Load())
	}
}
