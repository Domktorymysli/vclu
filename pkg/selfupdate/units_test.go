package selfupdate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The units as install.sh and the .deb render them with the default directories.
func TestUnitsGolden(t *testing.T) {
	r := strings.NewReplacer("@INSTALL_DIR@", "/opt/vclu", "@DATA_DIR@", "/opt/vclu/data")
	for _, u := range []string{"vclu-update.path", "vclu-update.service"} {
		src, err := os.ReadFile(filepath.Join(deployDir(t), u))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("testdata", u+".golden"))
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Replace(string(src)); got != string(want) {
			t.Errorf("%s:\n%s\nwant (testdata/%s.golden):\n%s", u, got, u, want)
		}
	}
}

// vclu's sandbox stays: the updater is what runs outside it.
func TestVCLUServiceKeepsItsSandbox(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(deployDir(t), "vclu.service"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"ProtectSystem=strict", "ReadWritePaths=@DATA_DIR@"} {
		if !strings.Contains(string(b), "\n"+line+"\n") {
			t.Errorf("vclu.service lost %q", line)
		}
	}
	svc, _ := os.ReadFile(filepath.Join(deployDir(t), "vclu-update.service"))
	if strings.Contains(string(svc), "ProtectSystem") {
		t.Error("the updater cannot replace vclu inside ProtectSystem")
	}
}

// Every install carries the units and the updater, and both sides use the same file names.
func TestUnitsShipped(t *testing.T) {
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(deployDir(t), rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	gr := read("../.goreleaser.yml")
	for _, s := range []string{"src: deploy/update.sh", "src: deploy/vclu-updater.sh", "src: deploy/vclu-update.path",
		"src: deploy/vclu-update.service", "dst: /usr/lib/systemd/system/vclu-update.path",
		"dst: /usr/lib/systemd/system/vclu-update.service", "dst: /opt/vclu/vclu-updater.sh", "src: deploy/termux/*"} {
		if !strings.Contains(gr, s) {
			t.Errorf(".goreleaser.yml lacks %q", s)
		}
	}
	install := read("install.sh")
	for _, s := range []string{"vclu-update.path vclu-update.service", "enable --now vclu-update.path", "update/available"} {
		if !strings.Contains(install, s) {
			t.Errorf("install.sh lacks %q", s)
		}
	}
	if !strings.Contains(read("deb/postinst"), "enable --now vclu-update.path") {
		t.Error("postinst does not enable vclu-update.path")
	}
	if !strings.Contains(read("vclu-update.path"), "/"+DirName+"/"+RequestFile+"\n") {
		t.Error("the path unit does not watch update/request")
	}
	for _, sh := range []string{"update.sh", "vclu-updater.sh"} {
		if !strings.Contains(read(sh), "--proto '=https' --proto-redir '=https'") {
			t.Errorf("%s downloads without --proto =https", sh)
		}
	}
	if !strings.Contains(read("vclu-update.service"), "\nStartLimitIntervalSec=0\n") {
		t.Error("vclu-update.service without StartLimitIntervalSec=0")
	}
	updater := read("vclu-updater.sh")
	for _, f := range []string{RequestFile, StatusFile, StartedFile} {
		if !strings.Contains(updater, `./`+f) {
			t.Errorf("vclu-updater.sh does not use update/%s", f)
		}
	}
}
