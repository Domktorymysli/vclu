package automation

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
)

const maxAutomations = 50

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ErrLimit is returned for a new automation past maxAutomations.
var ErrLimit = errors.New("too many automations")

// ErrNotAuthor is returned when someone who changes only their own puts over another's id.
var ErrNotAuthor = errors.New("only its author changes an automation")

// ErrChanged is returned when the automation changed between reading it and saving.
var ErrChanged = errors.New("the automation changed meanwhile: try again")

// ErrNotFound is returned for an id with no automation.
var ErrNotFound = errors.New("no such automation")

// Meta is the .json next to an automation's .lua.
type Meta struct {
	Spec
	Enabled   bool      `json:"enabled"`
	SHA256    string    `json:"sha256"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	// Problem is why a save left it off (the simulation's error); cleared when it runs.
	Problem string `json:"problem,omitempty"`
	// Version is the current version's number (versions.go); Note its note.
	Version   int       `json:"version,omitempty"`
	Deleted   time.Time `json:"deleted,omitzero"`
	DeletedBy string    `json:"deleted_by,omitempty"`
	// Ended is when a one-off finished (EndedAs "done") or was found past its time ("missed"):
	// it does not run again until turned on or saved anew, and goes to the trash a day later.
	// Only the end is kept: one with several runs or after() timers still waiting starts over
	// after a restart.
	Ended   time.Time `json:"ended,omitzero"`
	EndedAs string    `json:"ended_as,omitempty"`
}

// Store keeps automations as <dir>/<id>.lua and <dir>/<id>.json; deleted ones go to .trash/.
// Writes take mu, so the panel, the tunnel and the engine's clean-up never interleave; reads
// need no lock, every file is replaced whole.
type Store struct {
	dir string
	mu  sync.Mutex
}

func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func ValidID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("id %q: use a-z, 0-9, - and _ (at most 64)", id)
	}
	return nil
}

func hash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// Entry is a stored automation; Changed means its .lua no longer matches the hash vclu wrote.
type Entry struct {
	Meta
	Changed bool
}

// List reads every automation, sorted by id.
func (s *Store) List() ([]Entry, error) {
	files, err := filepath.Glob(filepath.Join(s.dir, "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []Entry
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".json")
		if ValidID(id) != nil {
			continue
		}
		e, err := s.Get(id)
		if err != nil {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *Store) Get(id string) (Entry, error) {
	if err := ValidID(id); err != nil {
		return Entry{}, err
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	var m Meta
	if err := json.Unmarshal(raw, &m); err != nil {
		return Entry{}, fmt.Errorf("%s.json: %w", id, err)
	}
	code, err := os.ReadFile(filepath.Join(s.dir, id+".lua"))
	if err != nil {
		return Entry{}, err
	}
	m.ID = id
	m.Code = string(code)
	return Entry{Meta: m, Changed: hash(m.Code) != m.SHA256}, nil
}

// Save writes the code and its meta; the hash makes outside edits visible.
func (s *Store) Save(m Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(m)
}

// Update changes id's meta with fn under the lock; fn says whether anything changed (then it is
// saved), its error stops it. A file changed outside vclu stays changed unless accept: only its
// meta is written, with the old hash.
func (s *Store) Update(id string, accept bool, fn func(en *Entry) (bool, error)) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	en, err := s.Get(id)
	if err != nil {
		return false, err
	}
	changed, err := fn(&en)
	if err != nil || !changed {
		return false, err
	}
	if en.Changed && !accept {
		raw, err := json.MarshalIndent(en.Meta, "", "  ")
		if err != nil {
			return false, err
		}
		return true, writeFile(filepath.Join(s.dir, id+".json"), raw)
	}
	return true, s.save(en.Meta)
}

// SaveIf is Save after guard accepts what is stored under m's id now (nil: nothing), both under
// the lock: a check and its save are one step.
func (s *Store) SaveIf(m Meta, guard func(old *Entry) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var old *Entry
	if en, err := s.Get(m.ID); err == nil {
		old = &en
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	if err := guard(old); err != nil {
		return err
	}
	return s.save(m)
}

func (s *Store) save(m Meta) error {
	if err := ValidID(m.ID); err != nil {
		return err
	}
	if _, err := s.Get(m.ID); errors.Is(err, ErrNotFound) {
		if list, _ := s.List(); len(list) >= maxAutomations {
			return fmt.Errorf("%w: at most %d", ErrLimit, maxAutomations)
		}
	}
	m.SHA256 = hash(m.Code)
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(s.dir, m.ID+".lua"), []byte(m.Code)); err != nil {
		return err
	}
	return writeFile(filepath.Join(s.dir, m.ID+".json"), raw)
}

// MarkEnded records that a one-off ended; its code stays as it is.
// code is what ran: a newer save of the id is not marked.
func (s *Store) MarkEnded(id, code, as string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	en, err := s.Get(id)
	if err != nil {
		return err
	}
	if en.Changed || !en.Ended.IsZero() || en.SHA256 != hash(code) {
		return nil
	}
	en.Ended, en.EndedAs = at, as
	raw, err := json.MarshalIndent(en.Meta, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(s.dir, id+".json"), raw)
}

// Trash moves an automation to .trash/, stamped so a later one with the same id fits; the
// meta keeps who deleted it and when.
func (s *Store) Trash(id, by string, at time.Time) error {
	_, err := s.TrashIf(id, by, at, nil)
	return err
}

// TrashIf is Trash when guard, under the lock, lets it (nil: always); it returns what it moved.
func (s *Store) TrashIf(id, by string, at time.Time, guard func(Entry) error) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	en, err := s.Get(id)
	if err != nil {
		return en, err
	}
	if guard != nil {
		if err := guard(en); err != nil {
			return en, err
		}
	}
	trash := filepath.Join(s.dir, ".trash")
	if err := os.MkdirAll(trash, 0o755); err != nil {
		return en, err
	}
	m := en.Meta
	m.Enabled, m.Deleted, m.DeletedBy = false, at, by
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return en, err
	}
	name := id + "." + at.UTC().Format("20060102-150405")
	for i := 1; fileExists(filepath.Join(trash, name+".json")); i++ { // deleted twice in a second
		name = id + "." + at.Add(time.Duration(i)*time.Second).UTC().Format("20060102-150405")
	}
	if err := writeFile(filepath.Join(trash, name+".json"), raw); err != nil {
		return en, err
	}
	if err := os.Rename(filepath.Join(s.dir, id+".lua"), filepath.Join(trash, name+".lua")); err != nil {
		return en, err
	}
	if err := s.moveVersions(s.versionsDir(id), filepath.Join(trash, name+".versions")); err != nil {
		return en, err
	}
	if err := os.Remove(filepath.Join(s.dir, id+".json")); err != nil {
		return en, err
	}
	return en, s.trimTrash(en.Author)
}

var trashName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}\.\d{8}-\d{6}$`)

// Trashed is an automation in the trash; Name restores it.
type Trashed struct {
	Meta
	Name string `json:"name"`
}

// TrashList reads the trash, newest first.
func (s *Store) TrashList() ([]Trashed, error) {
	files, err := filepath.Glob(filepath.Join(s.dir, ".trash", "*.json"))
	if err != nil {
		return nil, err
	}
	var out []Trashed
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if !trashName.MatchString(name) {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var m Meta
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		code, _ := os.ReadFile(filepath.Join(s.dir, ".trash", name+".lua"))
		m.Code = string(code)
		out = append(out, Trashed{Meta: m, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Deleted.After(out[j].Deleted) })
	return out, nil
}

// PurgeTrash removes from the trash what was deleted before.
func (s *Store) PurgeTrash(before time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.TrashList()
	if err != nil {
		return err
	}
	for _, t := range list {
		if t.Deleted.IsZero() || !t.Deleted.Before(before) {
			continue
		}
		if err := s.removeTrashed(t.Name); err != nil {
			return err
		}
	}
	return nil
}

// maxTrashPerAuthor is how many of one author's automations the trash keeps; older ones go
// first, so creating and deleting in a loop never fills the card.
const maxTrashPerAuthor = 20

// trimTrash drops author's oldest from the trash past maxTrashPerAuthor. mu held.
func (s *Store) trimTrash(author string) error {
	list, err := s.TrashList() // newest first
	if err != nil {
		return err
	}
	n := 0
	for _, t := range list {
		if t.Author != author {
			continue
		}
		if n++; n > maxTrashPerAuthor {
			if err := s.removeTrashed(t.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) removeTrashed(name string) error {
	dir := filepath.Join(s.dir, ".trash")
	for _, ext := range []string{".json", ".lua"} {
		if err := os.Remove(filepath.Join(dir, name+ext)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return os.RemoveAll(filepath.Join(dir, name+".versions"))
}

// Restore brings an automation back from the trash, turned off.
func (s *Store) Restore(name, by string, at time.Time) (Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !trashName.MatchString(name) {
		return Meta{}, ErrNotFound
	}
	dir := filepath.Join(s.dir, ".trash")
	raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		return Meta{}, ErrNotFound
	}
	var m Meta
	if err := json.Unmarshal(raw, &m); err != nil {
		return Meta{}, err
	}
	code, err := os.ReadFile(filepath.Join(dir, name+".lua"))
	if err != nil {
		return Meta{}, err
	}
	if _, err := s.Get(m.ID); err == nil {
		return Meta{}, fmt.Errorf("%s exists: delete or rename it first", m.ID)
	}
	m.Code = string(code)
	m.Enabled, m.Deleted, m.DeletedBy = false, time.Time{}, ""
	m.Ended, m.EndedAs = time.Time{}, ""
	m.Updated, m.UpdatedBy = at, by
	if err := s.save(m); err != nil {
		return Meta{}, err
	}
	_ = os.Remove(filepath.Join(dir, name+".json"))
	_ = os.Remove(filepath.Join(dir, name+".lua"))
	if err := s.moveVersions(filepath.Join(dir, name+".versions"), s.versionsDir(m.ID)); err != nil {
		return m, err
	}
	return m, nil
}

// writeFile replaces path whole: a temporary file of its own, synced, then renamed, so a power
// cut leaves the old file or the new one, never a cut one, and two writers never share it.
func writeFile(path string, data []byte) error { return WriteFile(path, data, 0o644) }

// WriteFile is writeFile with perm, for files next to the automations.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // nothing left after the rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
