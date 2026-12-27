package web

import (
	"archive/zip"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
)

// One click on a Backup page button sends one request (#102).

var (
	buttonTagRe = regexp.MustCompile(`(?s)<button\b[^>]*>`)
	idAttrRe    = regexp.MustCompile(`\bid="([^"]*)"`)
	onclickRe   = regexp.MustCompile(`\bonclick="([^"]*)"`)
)

type pageButton struct {
	ID      string `json:"id"`
	Onclick string `json:"onclick"`
}

func backupPageButtons(t *testing.T) []pageButton {
	t.Helper()
	html, err := os.ReadFile("../../web/templates/backup.html")
	if err != nil {
		t.Fatal(err)
	}
	var buttons []pageButton
	for _, tag := range buttonTagRe.FindAll(html, -1) {
		var b pageButton
		if m := idAttrRe.FindSubmatch(tag); m != nil {
			b.ID = string(m[1])
		}
		if m := onclickRe.FindSubmatch(tag); m != nil {
			b.Onclick = string(m[1])
		}
		buttons = append(buttons, b)
	}
	return buttons
}

func TestBackupPageOneRequestPerClick(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	data, err := json.Marshal(backupPageButtons(t))
	if err != nil {
		t.Fatal(err)
	}
	buttonsFile := filepath.Join(t.TempDir(), "buttons.json")
	if err := os.WriteFile(buttonsFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/backup_clicks.js", "../../web/static/js/backup.js", buttonsFile).Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got map[string][]string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	count := func(scenario, request string) int {
		n := 0
		for _, r := range got[scenario] {
			if r == request {
				n++
			}
		}
		return n
	}
	cases := []struct{ scenario, request string }{
		{"create", "POST /api/backup/create"},
		{"createTwice", "POST /api/backup/create"},
		{"createLegacyTwice", "POST /api/backup/create"},
		{"save", "POST /api/backup/settings"},
		{"refresh", "GET /api/backup/list"},
	}
	for _, c := range cases {
		if n := count(c.scenario, c.request); n != 1 {
			t.Errorf("%s: %d x %s, want 1 (requests %v)", c.scenario, n, c.request, got[c.scenario])
		}
	}
}

// A backup leaves out the LAN listener's certificate and key: with them it could stand in for
// this vCLU on the LAN. Everything else is in it, the Matter bridge's and controller's state too.
func TestBackupLeavesOutLANCertificate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "clu")
	writeMatterState(t, dir, "x")
	for _, f := range []string{localKeyFile, localCertFile, localStateFile, "init.lua"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	zipPath := filepath.Join(t.TempDir(), "b.zip")
	if err := createBackupZip(zipPath, dir); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	got := map[string]bool{}
	for _, f := range zr.File {
		got[filepath.ToSlash(f.Name)] = true
	}
	for _, f := range []string{"clu/" + localStateFile, "clu/init.lua", "clu/matter/vclu.setup", "clu/matter/node.fabrics",
		"clu/matter-controller/ctrl-ca", "clu/matter-controller/vclu-devices"} {
		if !got[f] {
			t.Errorf("backup lacks %s (has %v)", f, got)
		}
	}
	if got["clu/"+localKeyFile] || got["clu/"+localCertFile] {
		t.Errorf("backup has the LAN certificate: %v", got)
	}
}

// writeMatterState writes the Matter bridge's and controller's files, each with content v.
func writeMatterState(t *testing.T, dir, v string) {
	t.Helper()
	for _, d := range []string{"matter", "matter-controller"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"matter/vclu.setup", "matter/node.fabrics", "matter-controller/ctrl-ca", "matter-controller/vclu-devices"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A restore brings Matter's state back in place of the running one: the bridge and the controller
// stop first, the directories are replaced, the bridge starts again, the controller asks for a restart.
func TestBackupRestoreMatter(t *testing.T) {
	e := newHistoryEnv(t)
	bridge := &fakeMatter{cfg: config.VCLUMatterConfig{Enabled: true, Name: "vclu", Port: 5540}, running: true}
	ctl := &fakeMatterCtl{}
	e.s.SetMatterServer(bridge)
	e.s.SetMatterController(ctl)
	writeMatterState(t, e.dir, "backed up")
	backupDir := filepath.Join(filepath.Dir(e.dir), "backup")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createBackupZip(filepath.Join(backupDir, "b.zip"), e.dir); err != nil {
		t.Fatal(err)
	}
	writeMatterState(t, e.dir, "later")
	if err := os.WriteFile(filepath.Join(e.dir, "matter-controller", "node-later"), []byte("later"), 0o600); err != nil {
		t.Fatal(err)
	}

	w := e.do(t, "POST", "/api/backup/restore", `{"filename":"b.zip"}`, "session")
	var res struct {
		Success         bool `json:"success"`
		RestartRequired bool `json:"restartRequired"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != 200 || !res.Success || !res.RestartRequired {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	for _, f := range []string{"matter/vclu.setup", "matter/node.fabrics", "matter-controller/ctrl-ca", "matter-controller/vclu-devices"} {
		p := filepath.Join(e.dir, f)
		b, err := os.ReadFile(p)
		if err != nil || string(b) != "backed up" {
			t.Errorf("%s: %q %v", f, b, err)
		}
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v", f, st.Mode())
		}
	}
	if _, err := os.Stat(filepath.Join(e.dir, "matter-controller", "node-later")); !os.IsNotExist(err) {
		t.Errorf("a file the backup has not stayed: %v", err)
	}
	if st, err := os.Stat(filepath.Join(e.dir, "matter")); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("matter dir: %v %v", st.Mode(), err)
	}
	if bridge.stops != 1 || bridge.starts != 1 || !ctl.stopped {
		t.Errorf("bridge stopped %d, started %d; controller stopped %v", bridge.stops, bridge.starts, ctl.stopped)
	}

	// a backup without Matter (one from before) leaves the running state alone
	e2 := newHistoryEnv(t)
	bridge2, ctl2 := &fakeMatter{running: true}, &fakeMatterCtl{}
	e2.s.SetMatterServer(bridge2)
	e2.s.SetMatterController(ctl2)
	backupDir2 := filepath.Join(filepath.Dir(e2.dir), "backup")
	if err := os.MkdirAll(backupDir2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createBackupZip(filepath.Join(backupDir2, "old.zip"), e2.dir); err != nil {
		t.Fatal(err)
	}
	writeMatterState(t, e2.dir, "paired")
	w = e2.do(t, "POST", "/api/backup/restore", `{"filename":"old.zip"}`, "session")
	if w.Code != 200 || strings.Contains(w.Body.String(), `"restartRequired":true`) {
		t.Fatalf("restore without Matter: %d %s", w.Code, w.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(e2.dir, "matter-controller", "vclu-devices")); string(b) != "paired" {
		t.Errorf("restore without Matter changed the controller's devices: %q", b)
	}
	if bridge2.stops != 0 || ctl2.stopped {
		t.Error("restore without Matter stopped it")
	}
}
