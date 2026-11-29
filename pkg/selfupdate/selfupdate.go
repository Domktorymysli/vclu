// Package selfupdate is vclu's side of updating from the panel. vclu never replaces itself:
// it writes a request holding only a version to <data dir>/update/request, and
// vclu-update.service (deploy/vclu-updater.sh, outside vclu's sandbox) does the update and
// writes status.json. vclu reads the status and marks a good start in update/started.
package selfupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Files in <data dir>/update; the updater (deploy/vclu-updater.sh) uses the same names.
const (
	DirName       = "update"
	RequestFile   = "request"
	StatusFile    = "status.json"
	AvailableFile = "available" // written when the updater units are installed
	StartedFile   = "started"   // the version that loaded its modules and answers on the web port
	reportedFile  = "reported"  // finished_at of the last result written to the audit log
)

// Install types.
const (
	TypeInstallSh = "install.sh"
	TypeDeb       = "deb"
	TypeDocker    = "docker"
	TypeOther     = "other"
)

// States of status.json; the last three are results.
const (
	StateIdle       = "idle"
	StateQueued     = "queued"
	StateDone       = "done"
	StateRolledBack = "rolled_back"
	// StateRestoreFailed: the old version is back, its configuration from the backup is not
	StateRestoreFailed = "restore_failed"
	StateFailed        = "failed"
)

// staleAfter: an updater that wrote a running state and nothing since is taken as gone;
// requestStale: a request no updater took (no units running) no longer blocks a new one.
const (
	staleAfter   = 30 * time.Minute
	requestStale = 10 * time.Minute
)

var (
	// ErrBadVersion: the version is not vX.Y.Z.
	ErrBadVersion = errors.New("version must be vX.Y.Z")
	// ErrBusy: a request is waiting or an update runs.
	ErrBusy = errors.New("an update is in progress")
	// ErrUnavailable: this install has no updater.
	ErrUnavailable = errors.New("updating from the panel is not available on this install")
)

var reVersion = regexp.MustCompile(`^v(0|[1-9]\d{0,3})\.(0|[1-9]\d{0,3})\.(0|[1-9]\d{0,3})$`)

// Options configure an Updater; DataDir and Version are required.
type Options struct {
	DataDir string // the directory vclu runs in (--data-dir), not clu/
	Version string // the build's version, "1.13.0"
	Root    string // "/" when empty; tests pass a fake file system
	Getenv  func(string) string
	Now     func() time.Time
}

// Updater answers what the panel needs; its state is the files in update/.
type Updater struct {
	opts     Options
	reportMu sync.Mutex // one TakeResult at a time
}

// New returns an Updater.
func New(opts Options) *Updater {
	if opts.Root == "" {
		opts.Root = "/"
	}
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Updater{opts: opts}
}

// Install is what the panel offers: Updater true shows the "Update" button.
type Install struct {
	Type    string `json:"type"`
	Updater bool   `json:"updater"`
}

// Status is status.json as the updater writes it, or idle/queued.
type Status struct {
	State      string `json:"state"`
	Result     string `json:"result,omitempty"`
	From       string `json:"from,omitempty"`
	To         string `json:"to,omitempty"`
	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
	Error      string `json:"error,omitempty"`
	Log        string `json:"log,omitempty"`
	DataKept   string `json:"data_kept,omitempty"` // the data directory a roll back set aside
}

// Final says the status is a result.
func (s Status) Final() bool {
	switch s.State {
	case StateDone, StateRolledBack, StateRestoreFailed, StateFailed:
		return true
	}
	return false
}

// Request is the request file; nothing else is ever written to it. The updater also takes
// "downgrade": true, which only a request written by hand carries.
type Request struct {
	Version string `json:"version"`
}

func (u *Updater) dir() string { return filepath.Join(u.opts.DataDir, DirName) }

func (u *Updater) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(u.opts.Root, rel))
	return err == nil
}

// Detect tells the install type; a dev build or an unknown install gets no updater.
func (u *Updater) Detect() Install {
	if u.exists(".dockerenv") || u.opts.Getenv("VCLU_DOCKER") != "" {
		return Install{Type: TypeDocker}
	}
	if !reVersion.MatchString("v" + u.opts.Version) {
		return Install{Type: TypeOther}
	}
	t := TypeOther
	switch {
	case u.exists("var/lib/dpkg/info/vclu.list"):
		t = TypeDeb
	case u.exists("etc/systemd/system/vclu.service"):
		t = TypeInstallSh
	default:
		return Install{Type: t}
	}
	_, err := os.Stat(filepath.Join(u.dir(), AvailableFile))
	return Install{Type: t, Updater: err == nil}
}

// Current is the running version as vX.Y.Z, "" for a dev build.
func (u *Updater) Current() string {
	if v := "v" + u.opts.Version; reVersion.MatchString(v) {
		return v
	}
	return ""
}

// ValidVersion says whether v is vX.Y.Z.
func ValidVersion(v string) bool { return reVersion.MatchString(v) }

// Compare compares two vX.Y.Z versions: -1, 0 or 1.
func Compare(a, b string) int {
	pa, pb := parts(a), parts(b)
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parts(v string) [3]int {
	var p [3]int
	for i, s := range strings.SplitN(strings.TrimPrefix(v, "v"), ".", 3) {
		p[i], _ = strconv.Atoi(s)
	}
	return p
}

// Ask writes the request for the updater. The caller checks the version against the releases.
func (u *Updater) Ask(r Request) error {
	if !reVersion.MatchString(r.Version) {
		return ErrBadVersion
	}
	if !u.Detect().Updater {
		return ErrUnavailable
	}
	if u.Busy() {
		return ErrBusy
	}
	if err := os.MkdirAll(u.dir(), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(r)
	tmp, err := os.CreateTemp(u.dir(), ".request-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(b, '\n'))
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return werr
	}
	// rename: the path unit sees a whole file
	if err := os.Rename(tmp.Name(), filepath.Join(u.dir(), RequestFile)); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Busy says a request waits or the updater runs.
func (u *Updater) Busy() bool {
	if u.requestWaiting() {
		return true
	}
	st, err := u.readStatus()
	if err != nil || st.State == "" || st.State == StateIdle || st.Final() {
		return false
	}
	at, err := time.Parse(time.RFC3339, st.StartedAt)
	return err == nil && u.opts.Now().Sub(at) < staleAfter
}

// Status reads status.json; a waiting request is "queued", nothing at all "idle".
func (u *Updater) Status() Status {
	st, err := u.readStatus()
	idle := err != nil || st.State == "" || st.Final() || st.State == StateIdle
	if idle && u.requestWaiting() {
		var r Request
		if b, rerr := readSmall(filepath.Join(u.dir(), RequestFile)); rerr == nil {
			_ = json.Unmarshal(b, &r)
		}
		return Status{State: StateQueued, From: u.Current(), To: r.Version}
	}
	if err != nil || st.State == "" {
		return Status{State: StateIdle}
	}
	return st
}

// requestWaiting: a request file younger than requestStale.
func (u *Updater) requestWaiting() bool {
	fi, err := os.Lstat(filepath.Join(u.dir(), RequestFile))
	return err == nil && u.opts.Now().Sub(fi.ModTime()) < requestStale
}

func (u *Updater) readStatus() (Status, error) {
	var st Status
	b, err := readSmall(filepath.Join(u.dir(), StatusFile))
	if err != nil {
		return st, err
	}
	err = json.Unmarshal(b, &st)
	return st, err
}

// TakeResult returns a result not handed out before (for the audit log), once.
func (u *Updater) TakeResult() (Status, bool) {
	u.reportMu.Lock()
	defer u.reportMu.Unlock()
	st, err := u.readStatus()
	if err != nil || !st.Final() || st.FinishedAt == "" {
		return st, false
	}
	p := filepath.Join(u.dir(), reportedFile)
	if b, _ := readSmall(p); strings.TrimSpace(string(b)) == st.FinishedAt {
		return st, false
	}
	if err := os.WriteFile(p, []byte(st.FinishedAt+"\n"), 0o600); err != nil {
		return st, false // reported on the next try rather than twice
	}
	return st, true
}

// MarkStarted tells the updater this version started; only where an updater is installed.
func (u *Updater) MarkStarted() error {
	if _, err := os.Stat(u.dir()); err != nil {
		return nil
	}
	return os.WriteFile(filepath.Join(u.dir(), StartedFile), []byte(u.opts.Version+"\n"), 0o600)
}

// readSmall reads at most 1 MB: status.json carries 200 journal lines.
func readSmall(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return b, nil
}
