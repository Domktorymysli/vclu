package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
)

// Widths are the only widths ?w= takes; a copy is made at upload for each one narrower than
// the picture, so serving never scales (#441).
var Widths = []int{320, 640, 1080, 2048}

// ValidWidth says whether w is one of Widths.
func ValidWidth(w int) bool { return slices.Contains(Widths, w) }

// scaledRe is the name of a stored copy: <hash>-<width>.<ext>.
var scaledRe = regexp.MustCompile(`^([0-9a-f]{64})-(320|640|1080|2048)\.(jpg|png)$`)

// ValidFile says whether file may name a stored picture (as /media/ serves it).
func ValidFile(file string) bool { return fileRe.MatchString(file) }

// Scaled is a copy of a picture at one of Widths.
type Scaled struct {
	Width int   `json:"w"`
	Size  int64 `json:"size"`
}

// ScaledFile is the stored name of the copy at width w.
func (it Item) ScaledFile(w int) string { return it.Hash + "-" + strconv.Itoa(w) + "." + it.Ext }

// wantWidths are the widths the picture needs a copy at: the ones narrower than it.
func (it Item) wantWidths() []int {
	var out []int
	for _, w := range Widths {
		if w < it.Width {
			out = append(out, w)
		}
	}
	return out
}

// scaledDone says whether every copy the picture needs is stored.
func (it Item) scaledDone() bool { return len(it.Scaled) == len(it.wantWidths()) }

func (it Item) scaledAt(w int) (Scaled, bool) {
	for _, sc := range it.Scaled {
		if sc.Width == w {
			return sc, true
		}
	}
	return Scaled{}, false
}

// bytes is the stored size of the picture with its copies.
func (it Item) bytes() int64 {
	n := it.Size
	for _, sc := range it.Scaled {
		n += sc.Size
	}
	return n
}

// cleanScaled keeps the copies an index may name: widths the picture needs, once each.
func cleanScaled(it Item) []Scaled {
	var out []Scaled
	for _, w := range it.wantWidths() {
		for _, sc := range it.Scaled {
			if sc.Width == w && sc.Size > 0 {
				out = append(out, sc)
				break
			}
		}
	}
	return out
}

// scaleCopies makes the copies of a processed picture at the widths narrower than it, in its
// own format.
func scaleCopies(pic Picture) (map[int][]byte, error) {
	it := Item{Width: pic.Width}
	widths := it.wantWidths()
	if len(widths) == 0 {
		return nil, nil
	}
	img, _, err := image.Decode(bytes.NewReader(pic.Data))
	if err != nil {
		return nil, err
	}
	out := map[int][]byte{}
	b := img.Bounds()
	for _, w := range widths {
		h := max(1, b.Dy()*w/b.Dx())
		small := resize(img, w, h)
		var buf bytes.Buffer
		if pic.Ext == "png" {
			err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, small)
		} else {
			err = jpeg.Encode(&buf, small, &jpeg.Options{Quality: 80})
		}
		if err != nil {
			return nil, err
		}
		out[w] = buf.Bytes()
	}
	return out, nil
}

// writeCopiesLocked stores copies of it's file; the caller has checked the library's room.
func (s *Store) writeCopiesLocked(it Item, copies map[int][]byte) ([]Scaled, error) {
	var out []Scaled
	for _, w := range it.wantWidths() {
		data, ok := copies[w]
		if !ok {
			continue
		}
		if err := writeAtomic(filepath.Join(s.dir, it.ScaledFile(w)), data); err != nil {
			s.removeCopies(it)
			return nil, err
		}
		out = append(out, Scaled{Width: w, Size: int64(len(data))})
	}
	return out, nil
}

func (s *Store) removeCopies(it Item) {
	for _, w := range Widths {
		_ = os.Remove(filepath.Join(s.dir, it.ScaledFile(w)))
	}
}

func copiesSize(copies map[int][]byte) int64 {
	var n int64
	for _, d := range copies {
		n += int64(len(d))
	}
	return n
}

// setScaledLocked gives every name of file the copies.
func (s *Store) setScaledLocked(file string, sc []Scaled) {
	for name, it := range s.items {
		if it.File() == file {
			it.Scaled = sc
			s.items[name] = it
		}
	}
}

// ScaleMissing makes the copies of pictures stored without them (uploaded before #441, or
// restored from such a backup), one at a time. It runs in the background, never in a request.
func (s *Store) ScaleMissing() {
	s.fill.Lock()
	defer s.fill.Unlock()
	failed := map[string]bool{}
	for {
		it, ok := s.nextUnscaled(failed)
		if !ok {
			return
		}
		if err := s.scaleOne(it); err != nil {
			failed[it.File()] = true
			log.Printf("[MEDIA] %s: scaled copies not made: %v", it.Name, err)
		}
	}
}

func (s *Store) nextUnscaled(skip map[string]bool) (Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.items))
	for name := range s.items {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		it := s.items[name]
		if !it.scaledDone() && !skip[it.File()] {
			return it, true
		}
	}
	return Item{}, false
}

func (s *Store) scaleOne(it Item) error {
	f, _, err := s.openStored(filepath.Join(s.dir, it.File()))
	if err != nil {
		return err
	}
	data, err := readAllLimit(f, MaxUpload)
	_ = f.Close()
	if err != nil {
		return err
	}
	s.process.Lock()
	copies, err := scaleCopies(Picture{Data: data, Ext: it.Ext, Width: it.Width, Height: it.Height})
	s.process.Unlock()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.itemOfFileLocked(it.File())
	if !ok || cur.scaledDone() {
		return nil // deleted or done meanwhile
	}
	if s.totalLocked()-cur.bytes()+it.Size+copiesSize(copies) > MaxTotal {
		return ErrLibraryFull
	}
	sc, err := s.writeCopiesLocked(cur, copies)
	if err != nil {
		return err
	}
	prev := cur.Scaled
	s.setScaledLocked(cur.File(), sc)
	if err := s.saveLocked(); err != nil {
		s.setScaledLocked(cur.File(), prev)
		return err
	}
	if after, _ := s.itemOfFileLocked(cur.File()); !after.scaledDone() {
		return errors.New("names of one file disagree on its width") // an index edited by hand
	}
	return nil
}

func (s *Store) itemOfFileLocked(file string) (Item, bool) {
	for _, it := range s.items {
		if it.File() == file {
			return it, true
		}
	}
	return Item{}, false
}

func readAllLimit(f *os.File, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}

// Served is what /media/ sends for a picture at a width.
type Served struct {
	Path    string
	Type    string
	Size    int64
	Names   []string // the names using the picture
	Pending bool     // its copy at that width is not made yet: the original goes instead
}

// LookupWidth is Lookup for width w (0: the original): the copy at w when the picture is wider,
// else the original as it is. It touches no disk.
func (s *Store) LookupWidth(file string, w int) (Served, bool) {
	m := fileRe.FindStringSubmatch(file)
	if m == nil || (w != 0 && !ValidWidth(w)) {
		return Served{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out Served
	var it Item
	for name, x := range s.items {
		if x.Hash == m[1] && x.Ext == m[2] {
			out.Names = append(out.Names, name)
			it = x
		}
	}
	if len(out.Names) == 0 {
		return Served{}, false
	}
	slices.Sort(out.Names)
	out.Type = "image/png"
	if it.Ext == "jpg" {
		out.Type = "image/jpeg"
	}
	out.Path, out.Size = filepath.Join(s.dir, it.File()), it.Size
	if w != 0 && w < it.Width {
		if sc, ok := it.scaledAt(w); ok {
			out.Path, out.Size = filepath.Join(s.dir, it.ScaledFile(w)), sc.Size
		} else {
			out.Pending = true
		}
	}
	return out, true
}

// Open opens a file LookupWidth gave: only a regular file in the library's directory, never
// through a symbolic link.
func (s *Store) Open(path string) (*os.File, os.FileInfo, error) {
	if filepath.Dir(path) != filepath.Clean(s.dir) {
		return nil, nil, os.ErrNotExist
	}
	base := filepath.Base(path)
	if !fileRe.MatchString(base) && !scaledRe.MatchString(base) {
		return nil, nil, os.ErrNotExist
	}
	return s.openStored(path)
}

func (s *Store) openStored(path string) (*os.File, os.FileInfo, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(path), errNotRegular)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		_ = f.Close()
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(path), errNotRegular)
	}
	return f, after, nil
}

var errNotRegular = errors.New("not a regular file")
