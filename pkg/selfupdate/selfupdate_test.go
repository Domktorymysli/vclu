package selfupdate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

type env struct {
	root, data string
	vars       map[string]string
	now        time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	base := t.TempDir()
	e := &env{root: filepath.Join(base, "root"), data: filepath.Join(base, "data"), vars: map[string]string{},
		now: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	for _, d := range []string{e.root, e.data} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *env) touch(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *env) updater(version string) *Updater {
	return New(Options{DataDir: e.data, Version: version, Root: e.root,
		Getenv: func(k string) string { return e.vars[k] }, Now: func() time.Time { return e.now }})
}

// an install.sh setup with the updater units
func (e *env) installSh(t *testing.T) {
	e.touch(t, filepath.Join(e.root, "etc/systemd/system/vclu.service"), "[Service]\n")
	e.touch(t, filepath.Join(e.data, "update/available"), "install.sh\n")
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name    string
		version string
		setup   func(*testing.T, *env)
		want    Install
	}{
		{"nothing", "1.13.0", func(*testing.T, *env) {}, Install{Type: TypeOther}},
		{"dockerenv", "1.13.0", func(t *testing.T, e *env) {
			e.touch(t, filepath.Join(e.root, ".dockerenv"), "")
			e.installSh(t)
		}, Install{Type: TypeDocker}},
		{"image env", "1.13.0", func(t *testing.T, e *env) { e.vars["VCLU_DOCKER"] = "1" }, Install{Type: TypeDocker}},
		{"install.sh without units", "1.13.0", func(t *testing.T, e *env) {
			e.touch(t, filepath.Join(e.root, "etc/systemd/system/vclu.service"), "")
		}, Install{Type: TypeInstallSh}},
		{"install.sh", "1.13.0", func(t *testing.T, e *env) { e.installSh(t) }, Install{Type: TypeInstallSh, Updater: true}},
		{"deb over install.sh", "1.13.0", func(t *testing.T, e *env) {
			e.installSh(t)
			e.touch(t, filepath.Join(e.root, "var/lib/dpkg/info/vclu.list"), "/opt/vclu/vclu\n")
		}, Install{Type: TypeDeb, Updater: true}},
		{"dev build", "dev", func(t *testing.T, e *env) { e.installSh(t) }, Install{Type: TypeOther}},
		{"git build", "1.13.0-3-gabcdef", func(t *testing.T, e *env) { e.installSh(t) }, Install{Type: TypeOther}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			tc.setup(t, e)
			if got := e.updater(tc.version).Detect(); got != tc.want {
				t.Fatalf("Detect = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func listFiles(t *testing.T, dirs ...string) []string {
	t.Helper()
	var out []string
	for _, d := range dirs {
		_ = filepath.WalkDir(d, func(p string, de fs.DirEntry, err error) error {
			if err == nil && !de.IsDir() {
				out = append(out, p)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

// The request is the only file vclu writes, inside the data directory, and holds only a version.
func TestAskWritesOnlyTheVersion(t *testing.T) {
	e := newEnv(t)
	e.installSh(t)
	before := listFiles(t, e.root, e.data)
	u := e.updater("1.12.0")
	if err := u.Ask(Request{Version: "v1.13.0"}); err != nil {
		t.Fatal(err)
	}
	req := filepath.Join(e.data, "update", "request")
	after := listFiles(t, e.root, e.data)
	if len(after) != len(before)+1 || !contains(after, req) {
		t.Fatalf("files before %v, after %v", before, after)
	}
	if b, _ := os.ReadFile(req); string(b) != "{\"version\":\"v1.13.0\"}\n" {
		t.Fatalf("request = %q", b)
	}
	if st := u.Status(); st.State != StateQueued || st.To != "v1.13.0" || st.From != "v1.12.0" {
		t.Fatalf("status = %+v", st)
	}
	if err := u.Ask(Request{Version: "v1.13.0"}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second request: %v", err)
	}

	// a request no updater took for 10 minutes no longer blocks
	old := e.now.Add(-11 * time.Minute)
	if err := os.Chtimes(req, old, old); err != nil {
		t.Fatal(err)
	}
	if u.Busy() || u.Status().State != StateIdle {
		t.Fatalf("a stale request: busy %v, %+v", u.Busy(), u.Status())
	}
	if err := u.Ask(Request{Version: "v1.13.0"}); err != nil {
		t.Fatalf("over a stale request: %v", err)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestAskRefuses(t *testing.T) {
	e := newEnv(t)
	u := e.updater("1.12.0")
	if err := u.Ask(Request{Version: "v1.13.0"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no updater: %v", err)
	}
	e.installSh(t)
	for _, v := range []string{"1.13.0", "v1.13", "v1.13.0-rc1", "latest", "v1.13.0\n", "../x", "https://example.com/vclu.tar.gz", "v01.2.3"} {
		if err := u.Ask(Request{Version: v}); !errors.Is(err, ErrBadVersion) {
			t.Fatalf("%q: %v", v, err)
		}
	}
	if _, err := os.Stat(filepath.Join(e.data, "update", "request")); err == nil {
		t.Fatal("a refused request was written")
	}
}

func TestBusyWhileTheUpdaterRuns(t *testing.T) {
	e := newEnv(t)
	e.installSh(t)
	u := e.updater("1.12.0")
	status := filepath.Join(e.data, "update", "status.json")
	e.touch(t, status, `{"state":"download","from":"v1.12.0","to":"v1.13.0","started_at":"2026-11-29T11:55:00Z"}`)
	if !u.Busy() || !errors.Is(u.Ask(Request{Version: "v1.13.0"}), ErrBusy) {
		t.Fatal("not busy while downloading")
	}
	if st := u.Status(); st.State != "download" {
		t.Fatalf("status = %+v", st)
	}
	e.now = e.now.Add(time.Hour) // the updater died without a result
	if u.Busy() {
		t.Fatal("busy after an hour without progress")
	}
	e.touch(t, status, `{"state":"done","result":"done","from":"v1.12.0","to":"v1.13.0","finished_at":"2026-11-29T11:57:00Z"}`)
	if u.Busy() {
		t.Fatal("busy after a result")
	}
}

func TestTakeResultOnce(t *testing.T) {
	e := newEnv(t)
	e.installSh(t)
	u := e.updater("1.13.0")
	if _, ok := u.TakeResult(); ok {
		t.Fatal("a result without status.json")
	}
	e.touch(t, filepath.Join(e.data, "update", "status.json"),
		`{"state":"rolled_back","result":"rolled_back","from":"v1.12.0","to":"v1.13.0","finished_at":"2026-11-29T11:57:00Z","log":"a\nb"}`)
	st, ok := u.TakeResult()
	if !ok || st.State != StateRolledBack || st.Log != "a\nb" {
		t.Fatalf("first: %+v %v", st, ok)
	}
	if _, ok := u.TakeResult(); ok {
		t.Fatal("the same result twice")
	}
}

func TestMarkStarted(t *testing.T) {
	e := newEnv(t)
	u := e.updater("1.13.0")
	if err := u.MarkStarted(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.data, "update")); err == nil {
		t.Fatal("update/ made without an updater")
	}
	e.installSh(t)
	if err := u.MarkStarted(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.data, "update", "started")); string(b) != "1.13.0\n" {
		t.Fatalf("started = %q", b)
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"v1.13.0", "v1.12.9", 1}, {"v1.9.0", "v1.10.0", -1}, {"v2.0.0", "v2.0.0", 0}} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Fatalf("Compare(%s, %s) = %d", c.a, c.b, got)
		}
	}
}
