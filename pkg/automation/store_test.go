package automation

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Saves from several places at once leave whole files and no temporary ones; an id deleted
// twice in one second keeps both in the trash.
func TestStoreWritesWhole(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Save(Meta{Spec: Spec{ID: "a", Code: "-- " + strconv.Itoa(i)}}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if en, err := s.Get("a"); err != nil || en.Changed {
		t.Fatalf("%v %+v", err, en)
	}
	files, _ := os.ReadDir(s.dir)
	for _, f := range files {
		if f.Name() != "a.lua" && f.Name() != "a.json" {
			t.Errorf("left behind: %s", f.Name())
		}
	}

	for range 2 {
		if err := s.Save(Meta{Spec: Spec{ID: "b", Code: "-- b"}}); err != nil {
			t.Fatal(err)
		}
		if err := s.Trash("b", "user:test", noon); err != nil {
			t.Fatal(err)
		}
	}
	if trash, _ := s.TrashList(); len(trash) != 2 {
		t.Fatalf("trash %+v", trash)
	}
}

// The trash keeps one author's latest maxTrashPerAuthor; another author's stay.
func TestTrashPerAuthor(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	put := func(id, author string) {
		t.Helper()
		if err := s.Save(Meta{Spec: Spec{ID: id, Code: "every(60, function() end)", Author: author}}); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Second)
		if err := s.Trash(id, author, at); err != nil {
			t.Fatal(err)
		}
	}
	put("cudza", "cloud:8")
	for i := range maxTrashPerAuthor + 5 {
		put("a"+strconv.Itoa(i), "cloud:7")
	}
	list, _ := s.TrashList()
	by := map[string]int{}
	for _, t := range list {
		by[t.Author]++
	}
	if by["cloud:7"] != maxTrashPerAuthor || by["cloud:8"] != 1 {
		t.Fatalf("%v", by)
	}
	if list[0].ID != "a"+strconv.Itoa(maxTrashPerAuthor+4) {
		t.Fatalf("newest %s", list[0].ID)
	}
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustSave(t *testing.T, s *Store, m Meta) {
	t.Helper()
	if err := s.Save(m); err != nil {
		t.Fatal(err)
	}
}

// A store needs a directory it can make.
func TestNewStoreUnderAFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(filepath.Join(f, "automations")); err == nil {
		t.Fatal("a store under a file")
	}
}

// A bad id, a missing automation and broken files are errors; List skips them.
func TestStoreBrokenFiles(t *testing.T) {
	s := newTestStore(t)
	mustSave(t, s, Meta{Spec: Spec{ID: "ok", Code: "-- ok"}})
	if _, err := s.Get("../ok"); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("bad id: %v", err)
	}
	if _, err := s.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "zly.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("zly"); err == nil || !strings.Contains(err.Error(), "zly.json") {
		t.Fatalf("corrupt meta: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "bezkodu.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("bezkodu"); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("meta without code: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "Zla.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].ID != "ok" {
		t.Fatalf("list %v %+v", err, list)
	}
	// A save over a broken one is refused by SaveIf, which cannot tell what is there.
	if err := s.SaveIf(Meta{Spec: Spec{ID: "zly", Code: "-- x"}}, func(*Entry) error { return nil }); err == nil {
		t.Fatal("SaveIf over a corrupt meta")
	}
	if err := s.Save(Meta{Spec: Spec{ID: "Zla", Code: "-- x"}}); err == nil {
		t.Fatal("saved a bad id")
	}
}

// A .lua edited outside vclu shows as changed; an update keeps it so unless it accepts it.
func TestStoreUpdateChangedOutside(t *testing.T) {
	s := newTestStore(t)
	mustSave(t, s, Meta{Spec: Spec{ID: "a", Code: "-- a"}})
	if err := os.WriteFile(filepath.Join(s.dir, "a.lua"), []byte("-- by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	if en, _ := s.Get("a"); !en.Changed {
		t.Fatal("an outside edit not seen")
	}
	set := func(en *Entry) (bool, error) { en.Enabled = true; return true, nil }
	if ok, err := s.Update("a", false, set); !ok || err != nil {
		t.Fatalf("update: %v %v", ok, err)
	}
	if en, _ := s.Get("a"); !en.Changed || !en.Enabled || en.Code != "-- by hand" {
		t.Fatalf("not accepted: %+v", en)
	}
	if _, err := s.Update("a", true, set); err != nil {
		t.Fatal(err)
	}
	if en, _ := s.Get("a"); en.Changed {
		t.Fatal("accepted still changed")
	}
}

// Update writes only when fn says so; fn's error and a missing id stop it.
func TestStoreUpdateRefusals(t *testing.T) {
	s := newTestStore(t)
	mustSave(t, s, Meta{Spec: Spec{ID: "a", Code: "-- a"}})
	if _, err := s.Update("nope", true, func(*Entry) (bool, error) { return true, nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	stop := errors.New("stop")
	if ok, err := s.Update("a", true, func(en *Entry) (bool, error) { en.Enabled = true; return true, stop }); ok || !errors.Is(err, stop) {
		t.Fatalf("fn error: %v %v", ok, err)
	}
	if ok, err := s.Update("a", true, func(en *Entry) (bool, error) { en.Enabled = true; return false, nil }); ok || err != nil {
		t.Fatalf("unchanged: %v %v", ok, err)
	}
	if en, _ := s.Get("a"); en.Enabled {
		t.Fatal("written without a change")
	}
}

// SaveIf saves nothing when the guard refuses; the guard sees nil for a new id.
func TestStoreSaveIfGuard(t *testing.T) {
	s := newTestStore(t)
	no := errors.New("no")
	var sawNil bool
	if err := s.SaveIf(Meta{Spec: Spec{ID: "a", Code: "-- a"}}, func(old *Entry) error { sawNil = old == nil; return no }); !errors.Is(err, no) || !sawNil {
		t.Fatalf("%v %v", err, sawNil)
	}
	if _, err := s.Get("a"); !errors.Is(err, ErrNotFound) {
		t.Fatal("saved past the guard")
	}
}

// The store holds at most maxAutomations; existing ones still save at the limit.
func TestStoreLimit(t *testing.T) {
	s := newTestStore(t)
	for i := range maxAutomations {
		mustSave(t, s, Meta{Spec: Spec{ID: "a" + strconv.Itoa(i), Code: "-- a"}})
	}
	if err := s.Save(Meta{Spec: Spec{ID: "nowa", Code: "-- a"}}); !errors.Is(err, ErrLimit) {
		t.Fatalf("past the limit: %v", err)
	}
	mustSave(t, s, Meta{Spec: Spec{ID: "a0", Code: "-- b"}})
}

// A one-off is marked ended once, and only for the code that ran unchanged.
func TestStoreMarkEnded(t *testing.T) {
	s := newTestStore(t)
	mustSave(t, s, Meta{Spec: Spec{ID: "a", Code: "-- a"}})
	if err := s.MarkEnded("nope", "-- a", "done", noon); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.MarkEnded("a", "-- older", "done", noon); err != nil {
		t.Fatal(err)
	}
	if en, _ := s.Get("a"); !en.Ended.IsZero() {
		t.Fatal("marked for other code")
	}
	if err := s.MarkEnded("a", "-- a", "done", noon); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkEnded("a", "-- a", "missed", noon.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if en, _ := s.Get("a"); !en.Ended.Equal(noon) || en.EndedAs != "done" {
		t.Fatalf("ended %+v", en.Meta)
	}
	mustSave(t, s, Meta{Spec: Spec{ID: "b", Code: "-- b"}})
	if err := os.WriteFile(filepath.Join(s.dir, "b.lua"), []byte("-- by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkEnded("b", "-- by hand", "done", noon); err != nil {
		t.Fatal(err)
	}
	if en, _ := s.Get("b"); !en.Ended.IsZero() {
		t.Fatal("marked a file changed outside")
	}
}

// TrashIf moves nothing when the guard refuses or the id is missing; versions go with it.
func TestStoreTrashIf(t *testing.T) {
	s := newTestStore(t)
	m := Meta{Spec: Spec{ID: "a", Code: "-- a", Author: "cloud:7"}, Version: 1}
	mustSave(t, s, m)
	if err := s.addVersion(m, "cloud:7", noon); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TrashIf("nope", "cloud:7", noon, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := s.TrashIf("a", "cloud:8", noon, func(en Entry) error {
		if en.Author != "cloud:8" {
			return ErrNotAuthor
		}
		return nil
	}); !errors.Is(err, ErrNotAuthor) {
		t.Fatalf("guard: %v", err)
	}
	if _, err := s.Get("a"); err != nil {
		t.Fatal("moved past the guard")
	}
	en, err := s.TrashIf("a", "cloud:7", noon, nil)
	if err != nil || en.Author != "cloud:7" {
		t.Fatalf("%v %+v", err, en)
	}
	if vs, _ := s.Versions("a"); len(vs) != 0 {
		t.Fatalf("versions left: %+v", vs)
	}
	trash, _ := s.TrashList()
	if len(trash) != 1 || trash[0].Code != "-- a" || trash[0].DeletedBy != "cloud:7" || trash[0].Enabled {
		t.Fatalf("trash %+v", trash)
	}
	if !fileExists(filepath.Join(s.dir, ".trash", trash[0].Name+".versions", "1.json")) {
		t.Fatal("versions not in the trash")
	}
}

// The trash list skips names and files it did not write.
func TestTrashListSkipsStrangers(t *testing.T) {
	s := newTestStore(t)
	mustSave(t, s, Meta{Spec: Spec{ID: "a", Code: "-- a"}})
	if err := s.Trash("a", "user:test", noon); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.dir, ".trash")
	for name, body := range map[string]string{"obcy.json": "{}", "b.20260101-000000.json": "{"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := s.TrashList(); err != nil || len(list) != 1 || list[0].ID != "a" {
		t.Fatalf("%v %+v", err, list)
	}
}

// PurgeTrash removes what was deleted before the time, with its versions; the rest stays.
func TestStorePurgeTrash(t *testing.T) {
	s := newTestStore(t)
	for i, id := range []string{"stara", "nowa"} {
		m := Meta{Spec: Spec{ID: id, Code: "-- " + id}, Version: 1}
		mustSave(t, s, m)
		if err := s.addVersion(m, "user:test", noon); err != nil {
			t.Fatal(err)
		}
		if err := s.Trash(id, "user:test", noon.Add(time.Duration(i)*48*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PurgeTrash(noon.Add(24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	list, _ := s.TrashList()
	if len(list) != 1 || list[0].ID != "nowa" {
		t.Fatalf("trash %+v", list)
	}
	left, _ := filepath.Glob(filepath.Join(s.dir, ".trash", "stara.*"))
	if len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

// Restore takes only trash names, refuses over a live id and broken files, and brings back
// the code, the versions and nothing of the end, turned off.
func TestStoreRestore(t *testing.T) {
	s := newTestStore(t)
	m := Meta{Spec: Spec{ID: "a", Code: "-- a", Author: "cloud:7"}, Enabled: true, Version: 1, Ended: noon, EndedAs: "done"}
	mustSave(t, s, m)
	if err := s.addVersion(m, "cloud:7", noon); err != nil {
		t.Fatal(err)
	}
	if err := s.Trash("a", "cloud:7", noon); err != nil {
		t.Fatal(err)
	}
	name := "a." + noon.UTC().Format("20060102-150405")

	for _, bad := range []string{"../a", "a", "a.20260101-000000"} {
		if _, err := s.Restore(bad, "user:test", noon); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	mustSave(t, s, Meta{Spec: Spec{ID: "a", Code: "-- new"}})
	if _, err := s.Restore(name, "user:test", noon); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("over a live id: %v", err)
	}
	if err := s.Trash("a", "user:test", noon.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	got, err := s.Restore(name, "user:test", noon.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || !got.Ended.IsZero() || got.EndedAs != "" || !got.Deleted.IsZero() || got.UpdatedBy != "user:test" || got.Author != "cloud:7" {
		t.Fatalf("restored %+v", got)
	}
	if en, _ := s.Get("a"); en.Code != "-- a" || en.Changed {
		t.Fatalf("code %+v", en)
	}
	if vs, _ := s.Versions("a"); len(vs) != 1 {
		t.Fatalf("versions %+v", vs)
	}
	if fileExists(filepath.Join(s.dir, ".trash", name+".json")) {
		t.Fatal("still in the trash")
	}

	dir := filepath.Join(s.dir, ".trash")
	if err := os.WriteFile(filepath.Join(dir, "zly.20260101-000000.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore("zly.20260101-000000", "user:test", noon); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("corrupt meta: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bez.20260101-000000.json"), []byte(`{"id":"bez"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore("bez.20260101-000000", "user:test", noon); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("meta without code: %v", err)
	}
	if _, err := s.Get("bez"); !errors.Is(err, ErrNotFound) {
		t.Fatal("half restored")
	}
}

// WriteFile replaces a file whole with the given mode and fails without its directory.
func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x")
	if err := WriteFile(p, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(p, []byte("2"), 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if raw, _ := os.ReadFile(p); err != nil || string(raw) != "2" || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %s %v", err, raw, fi.Mode())
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Fatalf("left behind %v", files)
	}
	if err := WriteFile(filepath.Join(dir, "nope", "x"), nil, 0o644); err == nil {
		t.Fatal("wrote without a directory")
	}
}

// Versions take a valid id; a broken version is an error alone and left out of the list.
func TestStoreBrokenVersions(t *testing.T) {
	s := newTestStore(t)
	for v := 1; v <= 2; v++ {
		if err := s.addVersion(Meta{Spec: Spec{ID: "a", Code: "-- " + strconv.Itoa(v)}, Version: v}, "user:test", noon); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.versionsDir("a"), "1.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Version("a", 1); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("broken version: %v", err)
	}
	if vs, err := s.Versions("a"); err != nil || len(vs) != 1 || vs[0].Version != 2 || vs[0].Code != "" {
		t.Fatalf("versions %v %+v", err, vs)
	}
	if _, err := s.Versions("../a"); err == nil {
		t.Fatal("versions of a bad id")
	}
	if _, err := s.Version("../a", 1); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("version of a bad id: %v", err)
	}
}
