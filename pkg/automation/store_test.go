package automation

import (
	"os"
	"strconv"
	"sync"
	"testing"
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
