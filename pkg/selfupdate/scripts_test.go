package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// These tests run deploy/update.sh and deploy/vclu-updater.sh against a fake system: curl,
// systemctl, journalctl, apt-get, id and uname are scripts on PATH, GitHub releases are files,
// and VCLU_TEST_ROOT moves /etc, /var/lib/dpkg and /opt/vclu into a temporary directory.

const repoReleases = "https://github.com/Domktorymysli/vclu/releases/download/"

type fakeSystem struct {
	t                          *testing.T
	root, inst, data, releases string
	bin, calls, broken, pool   string
	slow, state, outside       string
	deb                        bool
	env                        []string
}

func deployDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.Abs("../../deploy")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func fakeBinary(version string) string {
	return "#!/bin/sh\necho \"Virtual CLU version " + version + " (commit: test)\"\n"
}

// newFakeSystem is vclu 1.12.0 installed by install.sh (or the .deb) with the updater units.
func newFakeSystem(t *testing.T, deb bool) *fakeSystem {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	base := t.TempDir()
	f := &fakeSystem{t: t, root: filepath.Join(base, "root"), releases: filepath.Join(base, "releases"),
		bin: filepath.Join(base, "bin"), calls: filepath.Join(base, "calls"), broken: filepath.Join(base, "broken"),
		pool: filepath.Join(base, "pool"), slow: filepath.Join(base, "slow"), state: filepath.Join(base, "state"),
		outside: filepath.Join(base, "outside"), deb: deb}
	f.inst = filepath.Join(f.root, "opt/vclu")
	f.data = filepath.Join(f.inst, "data")
	write(t, filepath.Join(f.outside, "history/system.txt"), "outside", 0o644)
	for _, d := range []string{f.broken, f.pool, f.slow, f.state, filepath.Join(f.data, "update")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(f.inst, "vclu"), fakeBinary("1.12.0"), 0o755)
	write(t, filepath.Join(f.inst, "web/index.html"), "old web", 0o644)
	write(t, filepath.Join(f.data, "clu/config.json"), "old config", 0o644)
	write(t, filepath.Join(f.data, "clu/history/day.jsonl"), "history", 0o644)
	write(t, filepath.Join(f.data, "update/available"), "x\n", 0o644)
	unit := "[Service]\nWorkingDirectory=" + f.data + "\nExecStart=" + f.inst + "/vclu --auto --data-dir . --web-port 8080\n"
	write(t, filepath.Join(f.root, "etc/systemd/system/vclu.service"), unit, 0o644)
	if deb {
		write(t, filepath.Join(f.root, "var/lib/dpkg/info/vclu.list"), "/opt/vclu/vclu\n", 0o644)
	} else {
		src, err := os.ReadFile(filepath.Join(deployDir(t), "update.sh"))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(f.inst, "update.sh"), string(src), 0o755)
	}
	f.fakeTools()
	return f
}

func (f *fakeSystem) fakeTools() {
	t := f.t
	tool := func(name, body string) { write(t, filepath.Join(f.bin, name), "#!/bin/bash\n"+body, 0o755) }
	tool("id", "echo 0\n")
	tool("uname", "echo x86_64\n")
	tool("curl", `out=""; url=""
while [ $# -gt 0 ]; do case $1 in -o|--proto|--proto-redir) [ "$1" = -o ] && out=$2; shift 2 ;; -*) shift ;; *) url=$1; shift ;; esac; done
echo "curl $url" >>"$FAKE_CALLS"
p=${url#`+repoReleases+`}
{ [ "$p" != "$url" ] && [ -f "$FAKE_RELEASES/$p" ]; } || exit 22
cp "$FAKE_RELEASES/$p" "$out"
`)
	// start writes update/started as a vclu that came up would: at once, after 5 s for a slow
	// version, never for a broken one (which also never counts as active)
	tool("systemctl", `echo "systemctl $*" >>"$FAKE_CALLS"
args="$*"
case "$args" in
  "start vclu"|"restart vclu")
    v=$("$FAKE_BINARY" -version | sed -n 's/.*version \([^ ]*\).*/\1/p')
    [ -e "$FAKE_BROKEN/$v" ] && exit 0
    touch "$FAKE_STATE/active"
    if [ -e "$FAKE_SLOW/$v" ]; then
      ( sleep 5; echo "$v" >"$FAKE_DATA/update/started" ) >/dev/null 2>&1 </dev/null &
    elif [ -d "$FAKE_DATA/update" ]; then echo "$v" >"$FAKE_DATA/update/started"; fi ;;
  "stop vclu") rm -f "$FAKE_STATE/active" ;;
  "is-active --quiet vclu"|"is-active vclu") [ -e "$FAKE_STATE/active" ] || exit 3 ;;
  "show -p NRestarts --value vclu") echo 0 ;;
esac
exit 0
`)
	tool("journalctl", "echo 'vclu[1]: panic: \"test build\" exits\tat start \\ here'\n")
	tool("apt-get", `echo "apt-get $*" >>"$FAKE_CALLS"
case $1 in
  update) exit 0 ;;
  download) f="$FAKE_POOL/vclu_${2#vclu=}_amd64.deb"; [ -f "$f" ] || exit 100; cp "$f" . ;;
  install)
    shift; v=""
    for a in "$@"; do case $a in -y|--allow-downgrades) ;; vclu=*) v=${a#vclu=} ;; *) v=$(basename "$a" | sed 's/^vclu_\([^_]*\)_.*/\1/') ;; esac; done
    cur=$("$FAKE_BINARY" -version | sed -n 's/.*version \([^ ]*\).*/\1/p')
    systemctl stop vclu
    n=$(ls "$FAKE_INST" | grep -c '^backup-')
    tar -czf "$FAKE_INST/backup-$cur-$n.tar.gz" --exclude=data/clu/history --exclude=data/update -C "$FAKE_INST" data
    printf '#!/bin/sh\necho "Virtual CLU version %s (commit: test)"\n' "$v" >"$FAKE_BINARY"
    echo "new config $v" >"$FAKE_INST/data/clu/config.json"
    systemctl start vclu ;;
esac
`)
	if _, err := exec.LookPath("sha256sum"); err != nil {
		tool("sha256sum", "shasum -a 256 \"$@\"\n")
	}
}

// release publishes vX.Y.Z: the install.sh archive (or a .deb in the APT pool) and checksums.txt;
// bad gives checksums.txt a wrong sum.
func (f *fakeSystem) release(version string, bad bool) {
	t := f.t
	var asset string
	var content []byte
	if f.deb {
		asset = "vclu_" + strings.TrimPrefix(version, "v") + "_amd64.deb"
		content = []byte("package " + version)
		write(t, filepath.Join(f.pool, asset), string(content), 0o644)
	} else {
		asset = "vclu-linux-amd64.tar.gz"
		content = tarball(t, map[string]string{
			"vclu-linux-amd64/vclu": fakeBinary(strings.TrimPrefix(version, "v")),
			// install.sh as the archive has it, reduced to what the updater sees
			"vclu-linux-amd64/install.sh": `#!/bin/bash
d=$(cd "$(dirname "$0")" && pwd)
echo "Installing Virtual CLU"
svc() { if [ -n "${TERMUX_VERSION:-}" ]; then sv "$2" "$PREFIX/var/service/vclu"; else systemctl "$1" vclu; fi; }
svc stop down
cp "$d/vclu" "$1/vclu" && chmod 755 "$1/vclu"
echo "new web" >"$1/web/index.html"
echo "new config" >"$2/clu/config.json"
if [ -n "${FAKE_LINK_CLU:-}" ]; then mv "$2/clu" "$2/clu.real"; ln -s "$FAKE_OUTSIDE" "$2/clu"; fi
svc start up
`,
		})
		write(t, filepath.Join(f.releases, version, asset), string(content), 0o644)
	}
	sum := sha256.Sum256(content)
	if bad {
		sum[0] ^= 0xff
	}
	write(t, filepath.Join(f.releases, version, "checksums.txt"), hex.EncodeToString(sum[:])+"  "+asset+"\n", 0o644)
}

func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"vclu-linux-amd64/vclu", "vclu-linux-amd64/install.sh"} {
		body := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (f *fakeSystem) run(script string, args ...string) (string, error) {
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(),
		"PATH="+f.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"VCLU_TEST_ROOT="+f.root, "VCLU_START_TIMEOUT=3", "VCLU_START_MAX=12", "VCLU_POLL=1",
		"FAKE_SLOW="+f.slow, "FAKE_STATE="+f.state, "FAKE_OUTSIDE="+f.outside,
		"FAKE_CALLS="+f.calls, "FAKE_RELEASES="+f.releases, "FAKE_BROKEN="+f.broken, "FAKE_POOL="+f.pool,
		"FAKE_BINARY="+filepath.Join(f.inst, "vclu"), "FAKE_DATA="+f.data, "FAKE_INST="+f.inst)
	cmd.Env = append(cmd.Env, f.env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// update writes the request as the panel does (or raw) and runs the updater.
func (f *fakeSystem) update(request string) Status {
	t := f.t
	if request != "" {
		write(t, filepath.Join(f.data, "update/request"), request, 0o600)
	}
	out, err := f.run(filepath.Join(deployDir(t), "vclu-updater.sh"), f.data)
	if err != nil {
		t.Fatalf("updater: %v\n%s", err, out)
	}
	if _, err := os.Lstat(filepath.Join(f.data, "update/request")); err == nil {
		t.Fatalf("request left behind\n%s", out)
	}
	b, err := os.ReadFile(filepath.Join(f.data, "update/status.json"))
	if err != nil {
		t.Fatalf("no status.json: %v\n%s", err, out)
	}
	var st Status
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatalf("status.json is not JSON: %v\n%s", err, b)
	}
	t.Logf("updater output:\n%s", out)
	return st
}

func (f *fakeSystem) callLog() string {
	b, _ := os.ReadFile(f.calls)
	return string(b)
}

func (f *fakeSystem) file(rel string) string {
	b, _ := os.ReadFile(filepath.Join(f.inst, rel))
	return string(b)
}

func (f *fakeSystem) unchanged() {
	t := f.t
	t.Helper()
	if v := f.file("vclu"); v != fakeBinary("1.12.0") {
		t.Fatalf("binary changed: %q", v)
	}
	if c := f.file("data/clu/config.json"); c != "old config" {
		t.Fatalf("config changed: %q", c)
	}
	calls := f.callLog()
	for _, bad := range []string{"systemctl stop", "apt-get install"} {
		if strings.Contains(calls, bad) {
			t.Fatalf("%q was called:\n%s", bad, calls)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(f.inst, "backup-*")); len(m) != 0 {
		t.Fatalf("backups made: %v", m)
	}
}

func TestUpdaterRefusesWhatIsNotAVersion(t *testing.T) {
	for _, req := range []string{
		`{"version":"latest"}`,
		`{"version":"1.13.0"}`,
		`{"version":"v1.13.0","url":"https://example.com/x.tar.gz"}`,
		`{"version":"v1.13.0","downgrade":"yes"}`,
		`{"version":"v1.13.0;rm -rf /"}`,
		`v1.13.0`,
	} {
		t.Run(req, func(t *testing.T) {
			f := newFakeSystem(t, false)
			f.release("v1.13.0", false)
			st := f.update(req)
			if st.State != StateFailed || !strings.Contains(st.Error, "not a version") {
				t.Fatalf("status = %+v", st)
			}
			if c := f.callLog(); strings.Contains(c, "curl") {
				t.Fatalf("downloaded for a bad request:\n%s", c)
			}
			f.unchanged()
		})
	}
}

func TestUpdaterRefusesAVersionWithoutARelease(t *testing.T) {
	for _, deb := range []bool{false, true} {
		t.Run(fmt.Sprintf("deb=%v", deb), func(t *testing.T) {
			f := newFakeSystem(t, deb)
			st := f.update(`{"version":"v1.13.0"}`)
			if st.State != StateFailed || !strings.Contains(st.Error, "no release v1.13.0") {
				t.Fatalf("status = %+v", st)
			}
			f.unchanged()
		})
	}
}

func TestUpdaterRefusesABadChecksum(t *testing.T) {
	for _, deb := range []bool{false, true} {
		t.Run(fmt.Sprintf("deb=%v", deb), func(t *testing.T) {
			f := newFakeSystem(t, deb)
			f.release("v1.13.0", true)
			st := f.update(`{"version":"v1.13.0"}`)
			if st.State != StateFailed || st.From != "v1.12.0" || st.To != "v1.13.0" {
				t.Fatalf("status = %+v", st)
			}
			if !deb && !strings.Contains(st.Log, "does not match checksums.txt") {
				t.Fatalf("log = %q", st.Log)
			}
			f.unchanged()
		})
	}
}

func TestUpdaterRefusesAnOlderVersionWithoutTheFlag(t *testing.T) {
	f := newFakeSystem(t, false)
	f.release("v1.11.0", false)
	st := f.update(`{"version":"v1.11.0"}`)
	if st.State != StateFailed || !strings.Contains(st.Error, "older") {
		t.Fatalf("status = %+v", st)
	}
	f.unchanged()

	st = f.update(`{"version":"v1.11.0","downgrade":true}`)
	if st.State != StateDone || f.file("vclu") != fakeBinary("1.11.0") {
		t.Fatalf("confirmed downgrade: %+v", st)
	}
}

func TestUpdaterUpdates(t *testing.T) {
	for _, deb := range []bool{false, true} {
		t.Run(fmt.Sprintf("deb=%v", deb), func(t *testing.T) {
			f := newFakeSystem(t, deb)
			f.release("v1.13.0", false)
			st := f.update(`{"version":"v1.13.0"}`)
			if st.State != StateDone || st.Result != StateDone || st.From != "v1.12.0" || st.To != "v1.13.0" ||
				st.StartedAt == "" || st.FinishedAt == "" {
				t.Fatalf("status = %+v", st)
			}
			if f.file("vclu") != fakeBinary("1.13.0") {
				t.Fatalf("binary = %q", f.file("vclu"))
			}
			if deb && !regexp.MustCompile(`apt-get install -y /\S*/vclu_1\.13\.0_amd64\.deb`).MatchString(f.callLog()) {
				t.Fatalf("the verified package was not installed:\n%s", f.callLog())
			}
		})
	}
}

func TestUpdaterRollsBack(t *testing.T) {
	for _, deb := range []bool{false, true} {
		t.Run(fmt.Sprintf("deb=%v", deb), func(t *testing.T) {
			f := newFakeSystem(t, deb)
			f.release("v1.13.0", false)
			write(t, filepath.Join(f.broken, "1.13.0"), "", 0o644)
			st := f.update(`{"version":"v1.13.0"}`)
			if st.State != StateRolledBack || st.Result != StateRolledBack {
				t.Fatalf("status = %+v", st)
			}
			if !strings.Contains(st.Log, `panic: "test build" exits`+"\tat start \\ here") {
				t.Fatalf("log = %q", st.Log)
			}
			if f.file("vclu") != fakeBinary("1.12.0") {
				t.Fatalf("binary = %q", f.file("vclu"))
			}
			if c := f.file("data/clu/config.json"); c != "old config" {
				t.Fatalf("config = %q", c)
			}
			if h := f.file("data/clu/history/day.jsonl"); h != "history" {
				t.Fatalf("history = %q", h)
			}
			if !deb && f.file("web/index.html") != "old web" {
				t.Fatalf("web = %q", f.file("web/index.html"))
			}
			if s := f.file("data/update/started"); strings.TrimSpace(s) != "1.12.0" {
				t.Fatalf("started = %q", s)
			}
			// the data of the failed start is kept, and the status says so
			if st.DataKept == "" || !strings.Contains(st.Error, "discarded") {
				t.Fatalf("kept %q, error %q", st.DataKept, st.Error)
			}
			if b, _ := os.ReadFile(filepath.Join(st.DataKept, "clu/config.json")); !strings.HasPrefix(string(b), "new config") {
				t.Fatalf("kept config = %q", b)
			}
			// until the next good update
			_ = os.Remove(filepath.Join(f.broken, "1.13.0"))
			if st := f.update(`{"version":"v1.13.0"}`); st.State != StateDone {
				t.Fatalf("next update: %+v", st)
			}
			if _, err := os.Stat(st.DataKept); err == nil {
				t.Fatal("kept data left after a good update")
			}
		})
	}
}

// A start slower than 120 s by a vclu that runs and does not restart is waited for.
func TestUpdaterWaitsForASlowStart(t *testing.T) {
	f := newFakeSystem(t, false)
	f.release("v1.13.0", false)
	write(t, filepath.Join(f.slow, "1.13.0"), "", 0o644)
	if st := f.update(`{"version":"v1.13.0"}`); st.State != StateDone {
		t.Fatalf("status = %+v", st)
	}
}

func outsideUntouched(t *testing.T, f *fakeSystem) {
	t.Helper()
	if b, err := os.ReadFile(filepath.Join(f.outside, "history/system.txt")); err != nil || string(b) != "outside" {
		t.Fatalf("outside the data directory: %q %v", b, err)
	}
}

// A link in the data directory is never followed: what it points to stays where it is.
func TestUpdaterRollBackMovesNothingThroughALink(t *testing.T) {
	f := newFakeSystem(t, false)
	f.release("v1.13.0", false)
	write(t, filepath.Join(f.broken, "1.13.0"), "", 0o644)
	f.env = append(f.env, "FAKE_LINK_CLU=1") // the new version makes clu a link out of the data
	st := f.update(`{"version":"v1.13.0"}`)
	if st.State != StateRolledBack {
		t.Fatalf("status = %+v", st)
	}
	outsideUntouched(t, f)
	if c := f.file("data/clu/config.json"); c != "old config" {
		t.Fatalf("config = %q", c)
	}
}

// A backup with a link out of the data is not unpacked: the old program runs, the status says
// its configuration was not restored.
func TestUpdaterRestoreRefusesALinkOut(t *testing.T) {
	f := newFakeSystem(t, false)
	f.release("v1.13.0", false)
	write(t, filepath.Join(f.broken, "1.13.0"), "", 0o644)
	if err := os.Symlink(f.outside, filepath.Join(f.data, "clu/plugins")); err != nil {
		t.Fatal(err)
	}
	st := f.update(`{"version":"v1.13.0"}`)
	if st.State != StateRestoreFailed || f.file("vclu") != fakeBinary("1.12.0") {
		t.Fatalf("status = %+v", st)
	}
	outsideUntouched(t, f)
}

// Whatever the request is, it is gone when the updater exits, so the path unit does not loop.
func TestUpdaterRemovesAnyRequest(t *testing.T) {
	f := newFakeSystem(t, false)
	write(t, filepath.Join(f.data, "update/request/x"), "", 0o644)
	if st := f.update(""); st.State != StateFailed {
		t.Fatalf("a directory: %+v", st)
	}
	if err := os.Symlink(filepath.Join(f.outside, "history/system.txt"), filepath.Join(f.data, "update/request")); err != nil {
		t.Fatal(err)
	}
	if st := f.update(""); st.State != StateFailed {
		t.Fatalf("a link: %+v", st)
	}
	outsideUntouched(t, f)
}

// update/ as a link is removed, not followed.
func TestUpdaterRefusesALinkedUpdateDir(t *testing.T) {
	f := newFakeSystem(t, false)
	if err := os.RemoveAll(filepath.Join(f.data, "update")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.outside, "request"), `{"version":"v1.13.0"}`, 0o644)
	if err := os.Symlink(f.outside, filepath.Join(f.data, "update")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(filepath.Join(deployDir(t), "vclu-updater.sh"), f.data); err == nil {
		t.Fatal("ran through a linked update/")
	}
	if _, err := os.Lstat(filepath.Join(f.data, "update")); err == nil {
		t.Fatal("the link stayed")
	}
	if _, err := os.Stat(filepath.Join(f.outside, "request")); err != nil {
		t.Fatal("the target was touched")
	}
	outsideUntouched(t, f)
}

// update.sh checks the archive against checksums.txt before it stops or backs up anything.
func TestUpdateShChecksBeforeChanging(t *testing.T) {
	f := newFakeSystem(t, false)
	f.release("v1.13.0", true)
	out, err := f.run(filepath.Join(deployDir(t), "update.sh"), "--version", "v1.13.0")
	if err == nil || !strings.Contains(out, "does not match checksums.txt") {
		t.Fatalf("update.sh: %v\n%s", err, out)
	}
	f.unchanged()

	f.release("v1.13.0", false)
	if out, err := f.run(filepath.Join(deployDir(t), "update.sh"), "--version", "v1.13.0"); err != nil {
		t.Fatalf("good checksum: %v\n%s", err, out)
	}
	if f.file("vclu") != fakeBinary("1.13.0") {
		t.Fatal("not updated with a good checksum")
	}
}

// The program members of a backup are checked before the first one is unpacked.
func TestUpdaterRollBackChecksTheProgramFirst(t *testing.T) {
	f := newFakeSystem(t, false)
	f.release("v1.13.0", false)
	write(t, filepath.Join(f.broken, "1.13.0"), "", 0o644)
	if err := os.Symlink(f.outside, filepath.Join(f.inst, "web/out")); err != nil {
		t.Fatal(err)
	}
	st := f.update(`{"version":"v1.13.0"}`)
	if st.State != StateFailed || !strings.Contains(st.Error, "could not be restored") {
		t.Fatalf("status = %+v", st)
	}
	if strings.TrimSpace(f.file("web/index.html")) != "new web" || f.file("vclu") != fakeBinary("1.13.0") {
		t.Fatal("unpacked before the check")
	}
	outsideUntouched(t, f)
}

// An exit before update/ is entered removes the request too, so the path unit does not loop.
func TestUpdaterRemovesTheRequestOnAnEarlyExit(t *testing.T) {
	f := newFakeSystem(t, false)
	write(t, filepath.Join(f.data, "update/request"), `{"version":"v1.13.0"}`, 0o600)
	write(t, filepath.Join(f.outside, "request"), "keep", 0o644)
	// cd lands outside update/
	f.env = append(f.env, `BASH_FUNC_cd%%=() { builtin cd "$FAKE_OUTSIDE"; }`)
	if out, err := f.run(filepath.Join(deployDir(t), "vclu-updater.sh"), f.data); err == nil {
		t.Fatalf("went on outside update/:\n%s", out)
	}
	if _, err := os.Lstat(filepath.Join(f.data, "update/request")); err == nil {
		t.Fatal("request left behind")
	}
	if b, _ := os.ReadFile(filepath.Join(f.outside, "request")); string(b) != "keep" {
		t.Fatal("a file outside update/ was removed")
	}
}

// newFakeTermux is vclu 1.12.0 installed by install.sh in Termux (#414): $PREFIX is the fake root,
// termux-services runs it from $PREFIX/var/service/vclu/run, sv replaces systemctl.
func newFakeTermux(t *testing.T) *fakeSystem {
	t.Helper()
	f := newFakeSystem(t, false)
	if err := os.Remove(filepath.Join(f.root, "etc/systemd/system/vclu.service")); err != nil {
		t.Fatal(err)
	}
	tmpl, err := os.ReadFile(filepath.Join(deployDir(t), "termux/vclu.run"))
	if err != nil {
		t.Fatal(err)
	}
	r := strings.NewReplacer("@PREFIX@", f.root, "@INSTALL_DIR@", f.inst, "@DATA_DIR@", f.data, "@WEB_PORT@", "8080")
	write(t, filepath.Join(f.root, "var/service/vclu/run"), r.Replace(string(tmpl)), 0o755)
	write(t, filepath.Join(f.root, "var/log/sv/vclu/current"), "panic: \"test build\" exits\tat start \\ here\n", 0o644)
	write(t, filepath.Join(f.bin, "sv"), `#!/bin/bash
echo "sv $*" >>"$FAKE_CALLS"
[ "$1" = -w ] && shift 2
cmd=$1; shift
case $cmd in
  up)
    [ "$(basename "$1")" = vclu ] || exit 0
    v=$("$FAKE_BINARY" -version | sed -n 's/.*version \([^ ]*\).*/\1/p')
    [ -e "$FAKE_BROKEN/$v" ] && exit 0
    touch "$FAKE_STATE/active"
    [ -d "$FAKE_DATA/update" ] && echo "$v" >"$FAKE_DATA/update/started" ;;
  down|force-stop) rm -f "$FAKE_STATE/active" ;;
  status) if [ -e "$FAKE_STATE/active" ]; then echo "run: $1: (pid 42) 5s"; else echo "down: $1: 1s"; fi ;;
esac
exit 0
`, 0o755)
	f.env = append(f.env, "TERMUX_VERSION=0.118.3", "PREFIX="+f.root, "HOME="+filepath.Join(f.root, "home"))
	return f
}

func TestUpdaterUpdatesOnTermux(t *testing.T) {
	f := newFakeTermux(t)
	f.release("v1.13.0", false)
	st := f.update(`{"version":"v1.13.0"}`)
	if st.State != StateDone || st.From != "v1.12.0" || st.To != "v1.13.0" {
		t.Fatalf("status = %+v", st)
	}
	if f.file("vclu") != fakeBinary("1.13.0") {
		t.Fatalf("binary = %q", f.file("vclu"))
	}
	calls := f.callLog()
	if strings.Contains(calls, "systemctl") || !strings.Contains(calls, "sv -w 60 force-stop "+f.root+"/var/service/vclu") {
		t.Fatalf("calls:\n%s", calls)
	}
}

func TestUpdaterRollsBackOnTermux(t *testing.T) {
	f := newFakeTermux(t)
	f.release("v1.13.0", false)
	write(t, filepath.Join(f.broken, "1.13.0"), "", 0o644)
	st := f.update(`{"version":"v1.13.0"}`)
	if st.State != StateRolledBack {
		t.Fatalf("status = %+v", st)
	}
	if !strings.Contains(st.Log, `panic: "test build" exits`) {
		t.Fatalf("log = %q", st.Log)
	}
	if f.file("vclu") != fakeBinary("1.12.0") || f.file("data/clu/config.json") != "old config" {
		t.Fatalf("binary %q, config %q", f.file("vclu"), f.file("data/clu/config.json"))
	}
	run, _ := os.ReadFile(filepath.Join(f.root, "var/service/vclu/run"))
	if !strings.Contains(string(run), "exec "+f.inst+"/vclu --auto") {
		t.Fatalf("run script after the roll back:\n%s", run)
	}
}

// install.sh in Termux writes the services, the boot script and update/available, and starts vclu.
func TestInstallShOnTermux(t *testing.T) {
	f := newFakeTermux(t)
	pkg := filepath.Join(t.TempDir(), "vclu-linux-arm64")
	write(t, filepath.Join(pkg, "vclu"), fakeBinary("1.13.0"), 0o755)
	for _, name := range []string{"install.sh", "vclu-updater.sh", "update.sh", "termux/vclu.run", "termux/log.run", "termux/vclu-update.run", "termux/boot.sh"} {
		b, err := os.ReadFile(filepath.Join(deployDir(t), name))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(pkg, name), string(b), 0o755)
	}
	inst := filepath.Join(f.root, "opt/vclu")
	data := filepath.Join(inst, "data")
	if err := os.Remove(filepath.Join(data, "update/available")); err != nil {
		t.Fatal(err)
	}
	out, err := f.run(filepath.Join(pkg, "install.sh"))
	if err != nil {
		t.Fatalf("install.sh: %v\n%s", err, out)
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(f.root, rel))
		if err != nil {
			t.Fatalf("%s: %v\n%s", rel, err, out)
		}
		if strings.Contains(string(b), "@") {
			t.Errorf("%s keeps a placeholder:\n%s", rel, b)
		}
		return string(b)
	}
	run := read("var/service/vclu/run")
	for _, line := range []string{"#!" + f.root + "/bin/sh\n", "\ncd " + data + " || exit 1\n", "\nexec " + inst + "/vclu --auto --data-dir . --web-port 8080\n"} {
		if !strings.Contains(run, line) {
			t.Errorf("run lacks %q:\n%s", line, run)
		}
	}
	read("var/service/vclu/log/run")
	if u := read("var/service/vclu-update/run"); !strings.Contains(u, inst+"/vclu-updater.sh "+data) {
		t.Errorf("vclu-update/run:\n%s", u)
	}
	if b := read("home/.termux/boot/vclu"); !strings.Contains(b, "termux-wake-lock") {
		t.Errorf("boot script:\n%s", b)
	}
	read("opt/vclu/data/update/available")
	if c := f.callLog(); !strings.Contains(c, "sv up "+f.root+"/var/service/vclu "+f.root+"/var/service/vclu-update") || strings.Contains(c, "systemctl") {
		t.Errorf("calls:\n%s", c)
	}
	if f.file("vclu") != fakeBinary("1.13.0") {
		t.Errorf("binary = %q", f.file("vclu"))
	}
}
