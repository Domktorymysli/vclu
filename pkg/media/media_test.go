package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testImage(w, h int, alpha uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 128, alpha})
		}
	}
	return img
}

func jpegBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withExif puts an APP1 EXIF segment after SOI: orientation, and a GPS marker text a phone
// photo would carry.
func withExif(t *testing.T, jpg []byte, orientation uint16) []byte {
	t.Helper()
	var tiff bytes.Buffer
	tiff.WriteString("MM")
	_ = binary.Write(&tiff, binary.BigEndian, uint16(42))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(8))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(1))                          // one entry
	_ = binary.Write(&tiff, binary.BigEndian, []uint16{0x0112, 3})                // orientation, SHORT
	_ = binary.Write(&tiff, binary.BigEndian, uint32(1))                          // count
	_ = binary.Write(&tiff, binary.BigEndian, []uint16{orientation, 0})           // value
	_ = binary.Write(&tiff, binary.BigEndian, uint32(0))                          // next IFD
	tiff.WriteString("GPSLatitude 52.1234 N GPSLongitude 20.5678 E secret-house") // payload to find
	seg := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(seg)+2))
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func TestProcess_DropsExifAndGPS(t *testing.T) {
	src := withExif(t, jpegBytes(t, testImage(64, 32, 255)), 1)
	if !bytes.Contains(src, []byte("GPSLatitude")) || exifOrientation(src) != 1 {
		t.Fatal("test picture has no EXIF")
	}
	pic, err := Process(src)
	if err != nil {
		t.Fatal(err)
	}
	if pic.Type != "image/jpeg" || pic.Ext != "jpg" {
		t.Fatalf("type %s", pic.Type)
	}
	if bytes.Contains(pic.Data, []byte("Exif")) || bytes.Contains(pic.Data, []byte("GPS")) ||
		bytes.Contains(pic.Data, []byte("secret-house")) {
		t.Fatal("metadata kept")
	}
	for p := 2; p+4 <= len(pic.Data) && pic.Data[p] == 0xFF; {
		if pic.Data[p+1] == 0xE1 {
			t.Fatal("APP1 segment kept")
		}
		if pic.Data[p+1] == 0xDA {
			break
		}
		p += 2 + int(binary.BigEndian.Uint16(pic.Data[p+2:]))
	}
}

func TestProcess_TurnsUprightByOrientation(t *testing.T) {
	pic, err := Process(withExif(t, jpegBytes(t, testImage(64, 32, 255)), 6))
	if err != nil {
		t.Fatal(err)
	}
	if pic.Width != 32 || pic.Height != 64 {
		t.Fatalf("size %dx%d, want 32x64 (turned)", pic.Width, pic.Height)
	}
}

func TestProcess_RefusesSVGAndOthers(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	for name, data := range map[string][]byte{
		"svg":         svg,
		"svg+xml":     append([]byte(`<?xml version="1.0"?>`), svg...),
		"text":        []byte("hello"),
		"gif":         []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"broken jpeg": {0xFF, 0xD8, 0xFF, 0xE0, 0, 0},
	} {
		if _, err := Process(data); !errors.Is(err, ErrNotImage) {
			t.Errorf("%s: %v, want ErrNotImage", name, err)
		}
	}
}

func TestProcess_TooLargeRefusedBeforeDecoding(t *testing.T) {
	data := make([]byte, MaxUpload+1)
	copy(data, jpegBytes(t, testImage(8, 8, 255)))
	if _, err := Process(data); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v, want ErrTooLarge", err)
	}
}

func TestProcess_RefusesDecodeBomb(t *testing.T) {
	// a PNG header declaring 20000 x 20000 pixels, its data a few bytes
	small := pngBytes(t, testImage(1, 1, 255))
	bomb := append([]byte{}, small...)
	binary.BigEndian.PutUint32(bomb[16:], 20000)
	binary.BigEndian.PutUint32(bomb[20:], 20000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))
	if _, err := Process(bomb); !errors.Is(err, ErrTooManyPx) {
		t.Fatalf("%v, want ErrTooManyPx", err)
	}
}

func TestProcess_ScalesLongSide(t *testing.T) {
	pic, err := Process(jpegBytes(t, testImage(3000, 1500, 255)))
	if err != nil {
		t.Fatal(err)
	}
	if pic.Width != MaxSide || pic.Height != MaxSide/2 {
		t.Fatalf("size %dx%d", pic.Width, pic.Height)
	}
	if len(pic.Data) > TargetSize {
		t.Fatalf("%d bytes stored", len(pic.Data))
	}
}

func TestProcess_AlphaStaysPNG(t *testing.T) {
	pic, err := Process(pngBytes(t, testImage(20, 20, 100)))
	if err != nil {
		t.Fatal(err)
	}
	if pic.Type != "image/png" {
		t.Fatalf("type %s, want PNG", pic.Type)
	}
	// an opaque PNG becomes JPEG
	pic, err = Process(pngBytes(t, testImage(20, 20, 255)))
	if err != nil {
		t.Fatal(err)
	}
	if pic.Type != "image/jpeg" {
		t.Fatalf("opaque PNG: %s", pic.Type)
	}
}

func TestStore_SamePictureOneFile(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	data := jpegBytes(t, testImage(40, 40, 255))
	a, err := s.Put("salon", "Salon", "panel", data, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Put("kuchnia", "", "mcp", data, false)
	if err != nil {
		t.Fatal(err)
	}
	if a.Hash != b.Hash {
		t.Fatal("the same picture got two hashes")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if len(files) != 1 {
		t.Fatalf("files %v", files)
	}
	if s.Total() != a.Size {
		t.Fatalf("total %d, want %d", s.Total(), a.Size)
	}
	// deleting one name keeps the file the other uses
	if err := s.Delete("salon"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, a.File())); err != nil {
		t.Fatal("file removed while used")
	}
	if err := s.Delete("kuchnia"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, a.File())); !os.IsNotExist(err) {
		t.Fatal("file kept after its last name")
	}
}

func TestStore_ExistingNameNeedsReplace(t *testing.T) {
	s, _ := Open(t.TempDir())
	if _, err := s.Put("x", "", "", jpegBytes(t, testImage(10, 10, 255)), false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put("x", "", "", jpegBytes(t, testImage(12, 12, 255)), false); !errors.Is(err, ErrExists) {
		t.Fatalf("%v, want ErrExists", err)
	}
	it, err := s.Put("x", "", "", jpegBytes(t, testImage(12, 12, 255)), true)
	if err != nil || it.Width != 12 {
		t.Fatalf("%v %+v", err, it)
	}
	files, _ := filepath.Glob(filepath.Join(s.Dir(), "*.jpg"))
	if len(files) != 1 {
		t.Fatalf("replaced file kept: %v", files)
	}
}

func TestStore_TotalLimit(t *testing.T) {
	s, _ := Open(t.TempDir())
	// a library near the limit, as the index says
	s.items["big"] = Item{Name: "big", Hash: strings.Repeat("a", 64), Ext: "jpg", Size: MaxTotal - 100}
	if _, err := s.Put("more", "", "", jpegBytes(t, testImage(30, 30, 255)), false); !errors.Is(err, ErrLibraryFull) {
		t.Fatalf("%v, want ErrLibraryFull", err)
	}
	if _, ok := s.Get("more"); ok {
		t.Fatal("refused picture in the index")
	}
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"salon", "a", "rzut_parter-2", strings.Repeat("x", 64)} {
		if !ValidName(n) {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range []string{"", "Salon", "a b", "../x", "a.jpg", "łazienka", strings.Repeat("x", 65)} {
		if ValidName(n) {
			t.Errorf("%q taken", n)
		}
	}
	s, _ := Open(t.TempDir())
	if _, err := s.Put("Bad Name", "", "", jpegBytes(t, testImage(4, 4, 255)), false); !errors.Is(err, ErrName) {
		t.Fatalf("%v, want ErrName", err)
	}
}

func TestStore_IndexWrittenWholeAndReadBack(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	var wg sync.WaitGroup
	for i, n := range []string{"a", "b", "c", "d"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Put(n, "opis "+n, "panel", jpegBytes(t, testImage(8+i, 8, 255)), false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if _, err := s.Update("a", ptr("salon"), ptr("Salon od okna")); err != nil {
		t.Fatal(err)
	}
	if tmp, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")); len(tmp) > 0 {
		t.Fatalf("temporary files left: %v", tmp)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := again.List()
	if len(got) != 4 || got[3].Name != "salon" || got[3].Description != "Salon od okna" {
		t.Fatalf("read back %+v", got)
	}
	if url, ok := again.URL("salon"); !ok || !strings.HasPrefix(url, "/media/") || !strings.HasSuffix(url, ".jpg") {
		t.Fatalf("url %q", url)
	}
	path, ctype, names, ok := again.Lookup(got[3].File())
	if !ok || ctype != "image/jpeg" || len(names) != 1 || names[0] != "salon" || filepath.Dir(path) != dir {
		t.Fatalf("lookup %q %q %v %v", path, ctype, names, ok)
	}
	if _, _, _, ok := again.Lookup("../index.json"); ok {
		t.Fatal("lookup outside the hash names")
	}
}

func TestOpen_IgnoresEntriesOutsideTheRules(t *testing.T) {
	dir := t.TempDir()
	idx := `{"items":{"ok":{"hash":"` + strings.Repeat("b", 64) + `","ext":"jpg"},` +
		`"bad":{"hash":"../../etc/passwd","ext":"jpg"},"Upper":{"hash":"` + strings.Repeat("c", 64) + `","ext":"jpg"}}}`
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(idx), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if l := s.List(); len(l) != 1 || l[0].Name != "ok" {
		t.Fatalf("%+v", l)
	}
}

func ptr(s string) *string { return &s }

func TestProcess_LargePNGMadeSmaller(t *testing.T) {
	// noise with transparency does not compress: 1200x1200 is about 5.8 MB as PNG
	img := image.NewNRGBA(image.Rect(0, 0, 1200, 1200))
	seed := uint32(1)
	for i := range img.Pix {
		seed = seed*1664525 + 1013904223
		img.Pix[i] = uint8(seed >> 24)
	}
	src := pngBytes(t, img)
	if len(src) <= maxPNG {
		t.Skipf("noise compressed to %d", len(src))
	}
	pic, err := Process(src)
	if err != nil {
		t.Fatal(err)
	}
	if pic.Type != "image/png" || len(pic.Data) > maxPNG || pic.Width >= 1200 {
		t.Fatalf("%s %d bytes %dx%d", pic.Type, len(pic.Data), pic.Width, pic.Height)
	}
}

func TestStore_ReloadAfterRestore(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	if _, err := s.Put("salon", "", "", jpegBytes(t, testImage(10, 10, 255)), false); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(filepath.Join(dir, "index.json"))
	if _, err := s.Put("kuchnia", "", "", jpegBytes(t, testImage(12, 10, 255)), false); err != nil {
		t.Fatal(err)
	}
	// a backup puts the older index back
	if err := os.WriteFile(filepath.Join(dir, "index.json"), saved, 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.OnChange(func() { calls++ })
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	if l := s.List(); len(l) != 1 || l[0].Name != "salon" || calls != 1 {
		t.Fatalf("after reload %+v, %d changes", l, calls)
	}
}

func TestProcess_BrokenExifDoesNotStopIt(t *testing.T) {
	jpg := jpegBytes(t, testImage(16, 16, 255))
	app1 := func(payload []byte, size int) []byte {
		out := []byte{0xFF, 0xD8, 0xFF, 0xE1}
		out = binary.BigEndian.AppendUint16(out, uint16(size))
		out = append(out, payload...)
		return append(out, jpg[2:]...)
	}
	exif := func(tiff string) []byte { return append([]byte("Exif\x00\x00"), tiff...) }
	cases := map[string][]byte{
		"size past the end":      app1(exif("MM\x00\x2a\x00\x00\x00\x08"), 4000),
		"size below 2":           app1(nil, 1),
		"no byte order":          app1(exif("XX\x00\x2a\x00\x00\x00\x08\x00"), 17),
		"IFD past the end":       app1(exif("II\x2a\x00\xff\xff\xff\x7f\x00"), 17),
		"IFD before the header":  app1(exif("MM\x00\x2a\x00\x00\x00\x02\x00"), 17),
		"more entries than room": app1(exif("MM\x00\x2a\x00\x00\x00\x08\xff\xff\x01\x12"), 20),
		"orientation 99":         app1(exif("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x63\x00\x00"), 30),
		"only SOI":               {0xFF, 0xD8},
		"cut in the header":      {0xFF, 0xD8, 0xFF, 0xE1, 0x00},
	}
	for name, data := range cases {
		o := exifOrientation(data)
		if o != 1 && o != 99 {
			t.Errorf("%s: orientation %d", name, o)
		}
		_ = progressiveCoeffs(data, 1)
		_, _ = Process(data) // decodes or refuses, never panics
	}
}

func TestProcess_CMYKJPEG(t *testing.T) {
	data, err := os.ReadFile("testdata/cmyk.jpg")
	if err != nil {
		t.Fatal(err)
	}
	pic, err := Process(data)
	if err != nil {
		t.Fatal(err)
	}
	if pic.Type != "image/jpeg" || pic.Width != 150 || pic.Height != 103 {
		t.Fatalf("%s %dx%d", pic.Type, pic.Width, pic.Height)
	}
	if _, err := jpeg.Decode(bytes.NewReader(pic.Data)); err != nil {
		t.Fatal(err)
	}
}

func TestProcess_WebPWithAlphaBecomesPNG(t *testing.T) {
	data, err := os.ReadFile("testdata/alpha.webp")
	if err != nil {
		t.Fatal(err)
	}
	pic, err := Process(data)
	if err != nil {
		t.Fatal(err)
	}
	if pic.Type != "image/png" || pic.Ext != "png" {
		t.Fatalf("type %s", pic.Type)
	}
	if _, err := png.Decode(bytes.NewReader(pic.Data)); err != nil {
		t.Fatal(err)
	}
}

func TestMediaStore_ConcurrentPutDelete(t *testing.T) {
	s, _ := Open(t.TempDir())
	pics := [][]byte{jpegBytes(t, testImage(20, 10, 255)), jpegBytes(t, testImage(10, 20, 255))}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			name := []string{"salon", "kuchnia"}[g%2]
			for i := 0; i < 10; i++ {
				_, _ = s.Put(name, "", "", pics[(g+i)%2], true)
				_ = s.Delete(name)
				s.List()
				s.Lookup(strings.Repeat("0", 64) + ".jpg")
			}
		}(g)
	}
	wg.Wait()
	// what is left in the index has its file, and no file is left without an entry
	files, _ := filepath.Glob(filepath.Join(s.Dir(), "*.jpg"))
	if len(files) != len(s.List()) {
		t.Fatalf("%d files for %d pictures", len(files), len(s.List()))
	}
	for _, it := range s.List() {
		if _, err := os.Stat(filepath.Join(s.Dir(), it.File())); err != nil {
			t.Fatal(err)
		}
	}
}

// A picture put while a restore is reloaded is in the index or its file is gone, never a name
// without its file.
func TestMediaStore_ConcurrentPutReload(t *testing.T) {
	s, _ := Open(t.TempDir())
	var wg sync.WaitGroup
	put := map[string]Item{}
	var mu sync.Mutex
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 6; i++ {
				name := "p" + string(rune('a'+g)) + string(rune('a'+i))
				it, err := s.Put(name, "", "", jpegBytes(t, testImage(10+g, 10+i, 255)), false)
				if err == nil {
					mu.Lock()
					put[name] = it
					mu.Unlock()
				}
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = s.Reload()
		}
	}()
	wg.Wait()
	for _, it := range s.List() {
		if _, err := os.Stat(filepath.Join(s.Dir(), it.File())); err != nil {
			t.Fatalf("%s indexed without its file: %v", it.Name, err)
		}
	}
	for name, it := range put {
		_, indexed := s.Get(name)
		_, err := os.Stat(filepath.Join(s.Dir(), it.File()))
		if !indexed && err == nil {
			t.Fatalf("%s: not indexed, its file left", name)
		}
	}
}

func TestOpen_RemovesFilesTheIndexDoesNotName(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	it, err := s.Put("salon", "", "", jpegBytes(t, testImage(10, 10, 255)), false)
	if err != nil {
		t.Fatal(err)
	}
	orphan := strings.Repeat("a", 64) + ".png"
	for _, name := range []string{orphan, "notes.txt", strings.Repeat("b", 63) + ".jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, orphan)); !os.IsNotExist(err) {
		t.Fatal("orphan kept")
	}
	for _, kept := range []string{it.File(), "notes.txt", strings.Repeat("b", 63) + ".jpg", "index.json"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Fatalf("%s: %v", kept, err)
		}
	}
}

func TestLookup_TypeByExtension(t *testing.T) {
	dir := t.TempDir()
	hash := strings.Repeat("c", 64)
	idx := `{"items":{"a":{"hash":"` + hash + `","ext":"png","type":"text/html"}}}`
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(idx), 0o644); err != nil {
		t.Fatal(err)
	}
	s, _ := Open(dir)
	if _, ctype, _, ok := s.Lookup(hash + ".png"); !ok || ctype != "image/png" {
		t.Fatalf("%q %v", ctype, ok)
	}
}
