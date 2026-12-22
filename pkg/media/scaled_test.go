package media

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The copies at the fixed widths (#441): made at upload, counted in the total, gone with the
// picture, and made in the background for pictures stored before them.

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	return err == nil
}

func TestStore_CopiesMadeAtUpload(t *testing.T) {
	s, _ := Open(t.TempDir())
	it, err := s.Put("salon", "", "test", jpegBytes(t, testImage(1200, 800, 255)), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Scaled) != 3 {
		t.Fatalf("copies %+v, want 320, 640 and 1080", it.Scaled)
	}
	var sum int64
	for _, sc := range it.Scaled {
		data, err := os.ReadFile(filepath.Join(s.Dir(), it.ScaledFile(sc.Width)))
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != "jpeg" || cfg.Width != sc.Width || cfg.Height != sc.Width*800/1200 || int64(len(data)) != sc.Size {
			t.Errorf("copy %d: %s %dx%d, %d B (%v)", sc.Width, format, cfg.Width, cfg.Height, len(data), err)
		}
		sum += sc.Size
	}
	if s.Total() != it.Size+sum {
		t.Errorf("total %d, want %d with the copies", s.Total(), it.Size+sum)
	}
	if exists(t, filepath.Join(s.Dir(), it.ScaledFile(2048))) {
		t.Error("a copy as wide as the picture or wider")
	}

	// a picture with transparency keeps its format in the copies
	png, err := s.Put("logo", "", "test", pngBytes(t, testImage(700, 300, 100)), false)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(s.Dir(), png.ScaledFile(320)))
	if _, format, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || format != "png" || len(png.Scaled) != 2 {
		t.Errorf("PNG copy: %s %v, %+v", format, err, png.Scaled)
	}

	// narrower than every width: no copies
	small, _ := s.Put("mala", "", "test", jpegBytes(t, testImage(300, 200, 255)), false)
	if len(small.Scaled) != 0 {
		t.Errorf("copies of a narrow picture: %+v", small.Scaled)
	}

	// deleted with the picture
	if err := s.Delete("salon"); err != nil {
		t.Fatal(err)
	}
	for _, w := range Widths {
		if exists(t, filepath.Join(s.Dir(), it.ScaledFile(w))) {
			t.Errorf("copy %d kept after delete", w)
		}
	}
}

func TestStore_CopiesCountTowardTheLimit(t *testing.T) {
	s, _ := Open(t.TempDir())
	it, err := s.Put("a", "", "test", jpegBytes(t, testImage(1200, 800, 255)), false)
	if err != nil {
		t.Fatal(err)
	}
	next := jpegBytes(t, testImage(1200, 801, 255))
	pic, err := Process(next)
	if err != nil {
		t.Fatal(err)
	}
	// room for exactly the next picture, not its copies
	s.mu.Lock()
	filler := it
	filler.Name, filler.Hash, filler.Scaled = "filler", strings.Repeat("b", 64), nil
	filler.Size = MaxTotal - it.bytes() - int64(len(pic.Data))
	s.items["filler"] = filler
	s.mu.Unlock()
	if _, err := s.Put("c", "", "test", next, false); !errors.Is(err, ErrLibraryFull) {
		t.Errorf("the picture fits, its copies do not: %v", err)
	}
	s.mu.Lock()
	filler.Size -= 400 << 10
	s.items["filler"] = filler
	s.mu.Unlock()
	if _, err := s.Put("c", "", "test", next, false); err != nil {
		t.Errorf("with room for the copies: %v", err)
	}
}

func TestLookupWidth(t *testing.T) {
	s, _ := Open(t.TempDir())
	it, _ := s.Put("salon", "", "test", jpegBytes(t, testImage(1200, 800, 255)), false)
	for w, want := range map[int]string{0: it.File(), 320: it.ScaledFile(320), 1080: it.ScaledFile(1080), 2048: it.File()} {
		got, ok := s.LookupWidth(it.File(), w)
		if !ok || filepath.Base(got.Path) != want || got.Pending || got.Type != "image/jpeg" || got.Names[0] != "salon" {
			t.Errorf("w=%d: %+v %v, want %s", w, got, ok, want)
		}
	}
	for _, bad := range []string{it.ScaledFile(320), "../" + it.File(), it.Hash + ".gif"} {
		if _, ok := s.LookupWidth(bad, 0); ok {
			t.Errorf("%s looked up", bad)
		}
	}
	if _, ok := s.LookupWidth(it.File(), 500); ok {
		t.Error("a width outside the fixed ones")
	}
}

// Pictures stored before the copies get them in the background; until then the original goes.
func TestStore_ScaleMissing(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	it, _ := s.Put("salon", "", "test", jpegBytes(t, testImage(1200, 800, 255)), false)
	_, _ = s.Put("kopia", "", "test", jpegBytes(t, testImage(1200, 800, 255)), false) // the same file
	// as an index from before #441 has it
	s.removeCopies(it)
	raw, _ := os.ReadFile(filepath.Join(dir, "index.json"))
	var idx map[string]map[string]map[string]any
	_ = json.Unmarshal(raw, &idx)
	for _, v := range idx["items"] {
		delete(v, "scaled")
	}
	raw, _ = json.Marshal(idx)
	_ = os.WriteFile(filepath.Join(dir, "index.json"), raw, 0o644)

	s, _ = Open(dir)
	got, _ := s.LookupWidth(it.File(), 640)
	if !got.Pending || filepath.Base(got.Path) != it.File() {
		t.Fatalf("before the copies: %+v", got)
	}
	s.ScaleMissing()
	got, _ = s.LookupWidth(it.File(), 640)
	if got.Pending || filepath.Base(got.Path) != it.ScaledFile(640) || !exists(t, got.Path) {
		t.Fatalf("after: %+v", got)
	}
	for _, name := range []string{"salon", "kopia"} {
		if x, _ := s.Get(name); len(x.Scaled) != 3 {
			t.Errorf("%s: %+v", name, x.Scaled)
		}
	}
	// kept in the index
	s, _ = Open(dir)
	if x, _ := s.Get("salon"); len(x.Scaled) != 3 || !exists(t, filepath.Join(dir, it.ScaledFile(320))) {
		t.Errorf("after reopening: %+v", x.Scaled)
	}
}

// A copy the index does not name is removed on start; the ones it names stay.
func TestOpen_CopiesTheIndexDoesNotName(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	it, _ := s.Put("salon", "", "test", jpegBytes(t, testImage(700, 500, 255)), false)
	stray := filepath.Join(dir, strings.Repeat("c", 64)+"-320.jpg")
	wide := filepath.Join(dir, it.ScaledFile(1080)) // wider than the picture
	for _, p := range []string{stray, wide} {
		_ = os.WriteFile(p, []byte("x"), 0o644)
	}
	_, _ = Open(dir)
	if exists(t, stray) || exists(t, wide) {
		t.Error("copies the index does not name kept")
	}
	if !exists(t, filepath.Join(dir, it.ScaledFile(320))) || !exists(t, filepath.Join(dir, it.ScaledFile(640))) {
		t.Error("named copies removed")
	}
}

func TestStore_OpenRefusesLinks(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	it, _ := s.Put("salon", "", "test", jpegBytes(t, testImage(700, 500, 255)), false)
	path := filepath.Join(dir, it.ScaledFile(320))
	if f, _, err := s.Open(path); err != nil {
		t.Fatal(err)
	} else {
		_ = f.Close()
	}
	outside := filepath.Join(t.TempDir(), "x.jpg")
	_ = os.Rename(path, outside)
	_ = os.Symlink(outside, path)
	if _, _, err := s.Open(path); err == nil {
		t.Error("opened through a link")
	}
	if _, _, err := s.Open(outside); err == nil {
		t.Error("opened outside the directory")
	}
	if _, _, err := s.Open(filepath.Join(dir, "index.json")); err == nil {
		t.Error("opened the index")
	}
}

// Names of one file that an edited index gives different widths do not keep ScaleMissing going.
func TestStore_ScaleMissingEnds(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	it, _ := s.Put("a", "", "test", jpegBytes(t, testImage(700, 500, 255)), false)
	s.mu.Lock()
	b := it
	b.Name, b.Width, b.Scaled = "b", 1200, nil
	s.items["b"] = b
	a := s.items["a"]
	a.Scaled = nil
	s.items["a"] = a
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.ScaleMissing(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second): // scaling takes seconds under -race; a loop never ends
		t.Fatal("ScaleMissing did not end")
	}
}

// noisePNG is a picture PNG cannot make smaller, with transparency so it stays PNG.
func noisePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	x := uint32(12345)
	for i := range img.Pix {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		img.Pix[i] = byte(x)
	}
	return pngBytes(t, img)
}

// A picture above MaxServed goes remotely as its largest copy within it; the panel keeps it.
func TestStore_RemoteWithinMaxServed(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	it, err := s.Put("duza", "", "test", noisePNG(t, 1000, 1000), false)
	if err != nil {
		t.Fatal(err)
	}
	if it.Ext != "png" || it.Size <= MaxServed {
		t.Fatalf("test picture %s, %d B: want a PNG above %d", it.Ext, it.Size, MaxServed)
	}
	check := func(stage string) {
		t.Helper()
		sc640, _ := it.scaledAt(640)
		if x, _ := s.Get("duza"); len(x.Scaled) != 3 {
			t.Fatalf("%s: copies %+v, want 320, 640 and 1080 (over)", stage, x.Scaled)
		} else if sc, _ := x.scaledAt(1080); !sc.Over || exists(t, filepath.Join(dir, it.ScaledFile(1080))) {
			t.Errorf("%s: the copy at its own size is above the limit and not stored: %+v", stage, sc)
		} else {
			sc640, _ = x.scaledAt(640)
		}
		for w, want := range map[int]string{0: it.ScaledFile(640), 2048: it.ScaledFile(640), 1080: it.ScaledFile(640),
			640: it.ScaledFile(640), 320: it.ScaledFile(320)} {
			got, ok := s.LookupRemote(it.File(), w)
			if !ok || filepath.Base(got.Path) != want || got.Size > MaxServed || got.Pending {
				t.Errorf("%s: remote w=%d: %+v %v, want %s", stage, w, got, ok, want)
			}
		}
		if sc640.Size == 0 || sc640.Size > MaxServed {
			t.Errorf("%s: copy at 640: %+v", stage, sc640)
		}
		if got, ok := s.LookupWidth(it.File(), 0); !ok || filepath.Base(got.Path) != it.File() {
			t.Errorf("%s: the panel's original: %+v", stage, got)
		}
	}
	check("upload")

	// stored before the copies: nothing remotely until they are made, then the same
	s.mu.Lock()
	x := s.items["duza"]
	x.Scaled = nil
	s.items["duza"] = x
	s.mu.Unlock()
	s.removeCopies(it)
	for _, w := range []int{0, 320, 2048} {
		if got, ok := s.LookupRemote(it.File(), w); ok {
			t.Errorf("before the copies, w=%d: %+v", w, got)
		}
	}
	s.ScaleMissing()
	check("background")
	s, _ = Open(dir)
	check("reopened")
}
