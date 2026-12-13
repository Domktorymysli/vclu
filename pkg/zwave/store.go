package zwave

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// NetworkState is what the controller and the interviews told us about one network.
// It is runtime state, never user configuration: data/zwave/<homeId>.json.
type NetworkState struct {
	HomeID uint32                `json:"homeId"`
	OwnID  uint16                `json:"ownNodeId"`
	Nodes  map[uint16]*NodeState `json:"nodes"`
}

// NodeState is one node's interview result.
type NodeState struct {
	ID            uint16          `json:"id"`
	LongRange     bool            `json:"lr,omitempty"`
	Listening     bool            `json:"listening"`
	FLiRS         bool            `json:"flirs,omitempty"`
	Basic         byte            `json:"basic,omitempty"`
	Generic       byte            `json:"generic,omitempty"`
	Specific      byte            `json:"specific,omitempty"`
	Manufacturer  uint16          `json:"manufacturerId,omitempty"`
	ProductType   uint16          `json:"productType,omitempty"`
	ProductID     uint16          `json:"productId,omitempty"`
	Classes       map[byte]byte   `json:"classes,omitempty"` // CC -> version (0 = not asked yet)
	Endpoints     map[byte][]byte `json:"endpoints,omitempty"`
	Security      string          `json:"security,omitempty"` // "", "s2_unauthenticated", "s2_authenticated", "s2_access"
	ParamSizes    map[uint16]byte `json:"paramSizes,omitempty"`
	WakeUpSeconds uint32          `json:"wakeUpSeconds,omitempty"`
	Interviewed   bool            `json:"interviewed"`
	Functions     []Function      `json:"functions,omitempty"`
}

// Function is one object a node gives Lua: "switch", "dimmer", "sensor.temperature", ...
type Function struct {
	EP byte   `json:"ep"`
	Fn string `json:"fn"`
}

// addFunction records fn once; it reports whether it was new.
func (n *NodeState) addFunction(ep byte, fn string) bool {
	for _, f := range n.Functions {
		if f.EP == ep && f.Fn == fn {
			return false
		}
	}
	n.Functions = append(n.Functions, Function{EP: ep, Fn: fn})
	return true
}

// Keys are the S2 network keys of one network: data/zwave/<homeId>.keys, mode 0600.
// They never leave Go; JSON is only their own file format.
type Keys struct {
	S2Unauthenticated [16]byte `json:"s2u"`
	S2Authenticated   [16]byte `json:"s2a"`
	S2AccessControl   [16]byte `json:"s2c"`
}

// String hides the keys from logs and %v.
func (Keys) String() string { return "[redacted]" }

// GoString hides the keys from %#v.
func (Keys) GoString() string { return "[redacted]" }

// Store reads and writes network state under one directory.
type Store struct{ dir string }

// NewStore returns a store rooted at dir (created on first write).
func NewStore(dir string) *Store { return &Store{dir: dir} }

func (s *Store) path(homeID uint32, ext string) string {
	return filepath.Join(s.dir, fmt.Sprintf("%08x%s", homeID, ext))
}

// LoadState returns the saved state, or an empty one for a new network.
func (s *Store) LoadState(homeID uint32) (*NetworkState, error) {
	st := &NetworkState{HomeID: homeID, Nodes: map[uint16]*NodeState{}}
	b, err := os.ReadFile(s.path(homeID, ".json"))
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, fmt.Errorf("zwave: %s: %w", s.path(homeID, ".json"), err)
	}
	if st.Nodes == nil {
		st.Nodes = map[uint16]*NodeState{}
	}
	return st, nil
}

// SaveState writes the state atomically.
func (s *Store) SaveState(st *NetworkState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return s.write(s.path(st.HomeID, ".json"), b, 0o644)
}

// LoadOrCreateKeys returns the network keys, generating and saving them on first use.
func (s *Store) LoadOrCreateKeys(homeID uint32) (Keys, error) {
	var k Keys
	b, err := os.ReadFile(s.path(homeID, ".keys"))
	if err == nil {
		if err := json.Unmarshal(b, &k); err != nil {
			return Keys{}, fmt.Errorf("zwave: keys file of %08x unreadable", homeID)
		}
		return k, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Keys{}, err
	}
	for _, key := range []*[16]byte{&k.S2Unauthenticated, &k.S2Authenticated, &k.S2AccessControl} {
		if _, err := rand.Read(key[:]); err != nil {
			return Keys{}, err
		}
	}
	b, err = json.Marshal(k)
	if err != nil {
		return Keys{}, err
	}
	if err := s.write(s.path(homeID, ".keys"), b, 0o600); err != nil {
		return Keys{}, err
	}
	return k, nil
}

func (s *Store) write(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
