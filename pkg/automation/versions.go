package automation

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Versions: every save of new code is kept as a version with its note, the last maxVersions of
// each automation, in <dir>/.versions/<id>/<n>.json; they go to the trash with the automation.

const maxVersions = 10

// Version is one saved state of an automation's code.
type Version struct {
	Version int       `json:"version"`
	At      time.Time `json:"at"`
	By      string    `json:"by"`
	Note    string    `json:"note,omitempty"`
	Text    string    `json:"text,omitempty"`
	Ends    Ends      `json:"ends,omitzero"`
	Code    string    `json:"code,omitempty"`
	// RestoredFrom is the version it was brought back from, 0 for new code.
	RestoredFrom int `json:"restored_from,omitempty"`
}

func (s *Store) versionsDir(id string) string { return filepath.Join(s.dir, ".versions", id) }

// addVersion keeps m's code as version m.Version and forgets the oldest past maxVersions.
func (s *Store) addVersion(m Meta, by string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := s.versionsDir(m.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	v := Version{Version: m.Version, At: at, By: by, Note: m.Note, Text: m.Text, Ends: m.Ends, Code: m.Code, RestoredFrom: m.RestoredFrom}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, strconv.Itoa(v.Version)+".json"), raw); err != nil {
		return err
	}
	ns, err := s.versionNumbers(m.ID)
	if err != nil {
		return err
	}
	for len(ns) > maxVersions {
		_ = os.Remove(filepath.Join(dir, strconv.Itoa(ns[0])+".json"))
		ns = ns[1:]
	}
	return nil
}

// versionNumbers lists the kept versions of id, oldest first.
func (s *Store) versionNumbers(id string) ([]int, error) {
	files, err := filepath.Glob(filepath.Join(s.versionsDir(id), "*.json"))
	if err != nil {
		return nil, err
	}
	var ns []int
	for _, f := range files {
		if n, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".json")); err == nil && n > 0 {
			ns = append(ns, n)
		}
	}
	sort.Ints(ns)
	return ns, nil
}

// Versions lists id's kept versions without their code, newest first.
func (s *Store) Versions(id string) ([]Version, error) {
	if err := ValidID(id); err != nil {
		return nil, err
	}
	ns, err := s.versionNumbers(id)
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(ns))
	for i := len(ns) - 1; i >= 0; i-- {
		v, err := s.Version(id, ns[i])
		if err != nil {
			continue
		}
		v.Code = ""
		out = append(out, v)
	}
	return out, nil
}

// Version returns one of id's versions with its code.
func (s *Store) Version(id string, n int) (Version, error) {
	if err := ValidID(id); err != nil {
		return Version{}, err
	}
	raw, err := os.ReadFile(filepath.Join(s.versionsDir(id), strconv.Itoa(n)+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, err
	}
	var v Version
	if err := json.Unmarshal(raw, &v); err != nil {
		return Version{}, fmt.Errorf("%s version %d: %w", id, n, err)
	}
	return v, nil
}

// moveVersions moves id's versions to to (a trash name, or back); none is fine.
func (s *Store) moveVersions(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
