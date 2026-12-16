// Package media keeps the pictures dashboards use: each one is decoded and written again
// (no metadata, at most MaxSide px), stored once under the hash of its content and named in
// an index (#372).
package media

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Limits of the library.
const (
	MaxUpload      = 10 << 20  // bytes of one upload, checked before decoding
	MaxPixels      = 24 << 20  // width × height a picture may declare (about 24 megapixels)
	MaxSide        = 2048      // the long side of a stored picture
	TargetSize     = 1 << 20   // a JPEG above it is written again at a lower quality
	MaxTotal       = 200 << 20 // all stored pictures together
	MaxDescription = 500       // characters
)

var (
	ErrName        = errors.New("name: 1-64 lowercase letters, digits, _ or -")
	ErrNotFound    = errors.New("no picture of that name")
	ErrExists      = errors.New("a picture of that name exists")
	ErrNotImage    = errors.New("only JPEG, PNG and WebP pictures are taken")
	ErrTooLarge    = fmt.Errorf("a picture is at most %d MB", MaxUpload>>20)
	ErrTooManyPx   = fmt.Errorf("picture too large: at most %d megapixels; make it smaller", MaxPixels>>20)
	ErrLibraryFull = fmt.Errorf("the pictures together take at most %d MB: delete some first", MaxTotal>>20)
	ErrDescription = fmt.Errorf("description: at most %d characters of text", MaxDescription)
)

var nameRe = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// fileRe is the name of a stored file, as /media/ serves it.
var fileRe = regexp.MustCompile(`^([0-9a-f]{64})\.(jpg|png)$`)

// ValidName says whether name may name a picture.
func ValidName(name string) bool { return nameRe.MatchString(name) }

// Item is one named picture of the index.
type Item struct {
	Name        string    `json:"name"`
	Hash        string    `json:"hash"`
	Ext         string    `json:"ext"`
	Type        string    `json:"type"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Size        int64     `json:"size"`
	Description string    `json:"description,omitempty"`
	UploadedBy  string    `json:"uploadedBy,omitempty"`
	UploadedAt  time.Time `json:"uploadedAt"`
	Scaled      []Scaled  `json:"scaled,omitempty"` // copies at the fixed widths, counted in the total
}

// File is the stored file's name, <hash>.<ext>.
func (it Item) File() string { return it.Hash + "." + it.Ext }

// URL is the address the dashboards use.
func (it Item) URL() string { return "/media/" + it.File() }

// Store is the library in one directory: the files and index.json.
type Store struct {
	dir      string
	mu       sync.Mutex
	items    map[string]Item
	onChange func()
	process  sync.Mutex // one picture decoded at a time: each may take MaxDecoded
	fill     sync.Mutex // one ScaleMissing at a time
}

type indexFile struct {
	Items map[string]Item `json:"items"`
}

// Open reads the library in dir; a missing directory is an empty library.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, items: map[string]Item{}}
	items, err := readIndex(dir)
	s.items = items
	if err == nil {
		s.mu.Lock()
		s.dropOrphansLocked()
		s.mu.Unlock()
	}
	return s, err
}

// Reload reads the index again, after a backup was restored over the directory. It holds the
// lock throughout: a picture put meanwhile is in the index read or its file is gone.
func (s *Store) Reload() error {
	s.mu.Lock()
	items, err := readIndex(s.dir)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.items = items
	s.dropOrphansLocked()
	s.mu.Unlock()
	s.changed()
	return nil
}

// dropOrphansLocked removes stored files the index does not name, left by a stop between
// writing a file and the index. Other files in the directory are not touched.
func (s *Store) dropOrphansLocked() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	kept := map[string]bool{}
	for _, it := range s.items {
		kept[it.File()] = true
		for _, sc := range it.Scaled {
			if !sc.Over {
				kept[it.ScaledFile(sc.Width)] = true
			}
		}
	}
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && (fileRe.MatchString(n) || scaledRe.MatchString(n)) && !kept[n] {
			_ = os.Remove(filepath.Join(s.dir, n))
		}
	}
}

func readIndex(dir string) (map[string]Item, error) {
	items := map[string]Item{}
	data, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if errors.Is(err, os.ErrNotExist) {
		return items, nil
	}
	if err != nil {
		return items, err
	}
	var idx indexFile
	if err := json.Unmarshal(data, &idx); err != nil {
		return items, fmt.Errorf("media/index.json: %w", err)
	}
	for name, it := range idx.Items {
		// an entry edited by hand must not point outside the directory
		if ValidName(name) && fileRe.MatchString(it.File()) {
			it.Name = name
			it.Scaled = cleanScaled(it)
			items[name] = it
		}
	}
	return items, nil
}

// OnChange sets what runs after a picture was added, renamed or removed (the dashboards'
// cached definitions hold the addresses).
func (s *Store) OnChange(f func()) {
	s.mu.Lock()
	s.onChange = f
	s.mu.Unlock()
}

func (s *Store) changed() {
	s.mu.Lock()
	f := s.onChange
	s.mu.Unlock()
	if f != nil {
		f()
	}
}

// Dir is the library's directory.
func (s *Store) Dir() string { return s.dir }

// List gives the pictures by name.
func (s *Store) List() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Item, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get gives the picture named name.
func (s *Store) Get(name string) (Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[name]
	return it, ok
}

// URL is the /media/ address of the picture named name; false when there is none.
func (s *Store) URL(name string) (string, bool) {
	it, ok := s.Get(name)
	if !ok {
		return "", false
	}
	return it.URL(), true
}

// Lookup gives the stored file's path, its content type (by the extension) and the names that use it,
// for a file name as /media/ serves it.
func (s *Store) Lookup(file string) (path, ctype string, names []string, ok bool) {
	m := fileRe.FindStringSubmatch(file)
	if m == nil {
		return "", "", nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, it := range s.items {
		if it.Hash == m[1] && it.Ext == m[2] {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "", "", nil, false
	}
	sort.Strings(names)
	ctype = "image/png"
	if m[2] == "jpg" {
		ctype = "image/jpeg"
	}
	return filepath.Join(s.dir, file), ctype, names, true
}

// Total is the bytes of the stored files, each counted once.
func (s *Store) Total() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.totalLocked()
}

func (s *Store) totalLocked() int64 {
	seen := map[string]bool{}
	var n int64
	for _, it := range s.items {
		if !seen[it.File()] {
			seen[it.File()] = true
			n += it.bytes()
		}
	}
	return n
}

// Put processes data (see Process) and stores it as name; replace lets it take the place of a
// picture of that name. The same picture uploaded twice is one file.
func (s *Store) Put(name, description, by string, data []byte, replace bool) (Item, error) {
	it, err := s.put(name, description, by, data, replace)
	if err == nil {
		s.changed()
	}
	return it, err
}

func (s *Store) put(name, description, by string, data []byte, replace bool) (Item, error) {
	if !ValidName(name) {
		return Item{}, ErrName
	}
	description, err := cleanDescription(description)
	if err != nil {
		return Item{}, err
	}
	if !replace {
		if _, ok := s.Get(name); ok {
			return Item{}, ErrExists
		}
	}
	s.process.Lock()
	pic, err := Process(data)
	var copies map[int][]byte
	if err == nil {
		copies, err = scaleCopies(pic)
	}
	s.process.Unlock()
	if err != nil {
		return Item{}, err
	}
	sum := sha256.Sum256(pic.Data)
	it := Item{Name: name, Hash: hex.EncodeToString(sum[:]), Ext: pic.Ext, Type: pic.Type,
		Width: pic.Width, Height: pic.Height, Size: int64(len(pic.Data)),
		Description: description, UploadedBy: by, UploadedAt: time.Now().UTC().Truncate(time.Second)}

	s.mu.Lock()
	defer s.mu.Unlock()
	old, had := s.items[name]
	if had && !replace {
		return Item{}, ErrExists
	}
	stored, isStored := s.itemOfFileLocked(it.File())
	if isStored && stored.scaledDone() {
		it.Scaled = stored.Scaled
	} else {
		total := s.totalLocked()
		if had && s.usersLocked(old.File()) == 1 && old.File() != it.File() {
			total -= old.bytes() // replaced: its files go
		}
		if isStored {
			total -= stored.bytes() // the same picture, stored before its copies were made
		}
		if total+it.Size+copiesSize(copies) > MaxTotal {
			return Item{}, ErrLibraryFull
		}
		if err := os.MkdirAll(s.dir, 0o755); err != nil {
			return Item{}, err
		}
		sc, err := s.writeCopiesLocked(it, copies)
		if err != nil {
			return Item{}, err
		}
		if !isStored {
			if err := writeAtomic(filepath.Join(s.dir, it.File()), pic.Data); err != nil {
				s.removeCopies(it)
				return Item{}, err
			}
		}
		it.Scaled = sc
		s.setScaledLocked(it.File(), sc)
	}
	s.items[name] = it
	if err := s.saveLocked(); err != nil {
		if had {
			s.items[name] = old
		} else {
			delete(s.items, name)
		}
		s.dropUnusedLocked(it)
		return Item{}, err
	}
	if had {
		s.dropUnusedLocked(old)
	}
	return it, nil
}

// Update renames a picture and sets its description; nil leaves either as it is.
func (s *Store) Update(name string, newName, description *string) (Item, error) {
	it, err := s.update(name, newName, description)
	if err == nil {
		s.changed()
	}
	return it, err
}

func (s *Store) update(name string, newName, description *string) (Item, error) {
	var desc string
	if description != nil {
		d, err := cleanDescription(*description)
		if err != nil {
			return Item{}, err
		}
		desc = d
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[name]
	if !ok {
		return Item{}, ErrNotFound
	}
	prev := it
	if description != nil {
		it.Description = desc
	}
	if newName != nil && *newName != name {
		if !ValidName(*newName) {
			return Item{}, ErrName
		}
		if _, taken := s.items[*newName]; taken {
			return Item{}, ErrExists
		}
		delete(s.items, name)
		it.Name = *newName
	}
	s.items[it.Name] = it
	if err := s.saveLocked(); err != nil {
		delete(s.items, it.Name)
		s.items[name] = prev
		return Item{}, err
	}
	return it, nil
}

// Delete removes the name; the file goes when no other name uses it.
func (s *Store) Delete(name string) error {
	err := s.delete(name)
	if err == nil {
		s.changed()
	}
	return err
}

func (s *Store) delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[name]
	if !ok {
		return ErrNotFound
	}
	delete(s.items, name)
	if err := s.saveLocked(); err != nil {
		s.items[name] = it
		return err
	}
	s.dropUnusedLocked(it)
	return nil
}

func (s *Store) storedLocked(file string) bool {
	return s.usersLocked(file) > 0
}

func (s *Store) usersLocked(file string) int {
	n := 0
	for _, it := range s.items {
		if it.File() == file {
			n++
		}
	}
	return n
}

func (s *Store) dropUnusedLocked(it Item) {
	if !s.storedLocked(it.File()) {
		_ = os.Remove(filepath.Join(s.dir, it.File()))
		s.removeCopies(it)
	}
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(indexFile{Items: s.items}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.dir, "index.json"), data)
}

// writeAtomic writes a temporary file next to path and renames it: a reader sees the old
// content or the new, never half of it.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

func cleanDescription(d string) (string, error) {
	d = strings.TrimSpace(d)
	if !utf8.ValidString(d) || utf8.RuneCountInString(d) > MaxDescription {
		return "", ErrDescription
	}
	return d, nil
}
