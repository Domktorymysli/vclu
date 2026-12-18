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
	ID           uint16          `json:"id"`
	LongRange    bool            `json:"lr,omitempty"`
	Listening    bool            `json:"listening"`
	FLiRS        bool            `json:"flirs,omitempty"`
	Basic        byte            `json:"basic,omitempty"`
	Generic      byte            `json:"generic,omitempty"`
	Specific     byte            `json:"specific,omitempty"`
	Manufacturer uint16          `json:"manufacturerId,omitempty"`
	ProductType  uint16          `json:"productType,omitempty"`
	ProductID    uint16          `json:"productId,omitempty"`
	Classes      map[byte]byte   `json:"classes,omitempty"` // CC -> version (0 = not asked yet)
	Endpoints    map[byte][]byte `json:"endpoints,omitempty"`
	Security     string          `json:"security,omitempty"` // "", "s2_unauthenticated", "s2_authenticated", "s2_access"
	Granted      []string        `json:"granted,omitempty"`  // every S2 class granted, highest first
	// SecureClasses came in the S2 Commands Supported Report; InsecureClasses in the NIF.
	// A secure node's plain frames are accepted only for classes insecure and not secure.
	SecureClasses   []byte          `json:"secureClasses,omitempty"`
	InsecureClasses []byte          `json:"insecureClasses,omitempty"`
	ParamSizes      map[uint16]byte `json:"paramSizes,omitempty"`
	WakeUpSeconds   uint32          `json:"wakeUpSeconds,omitempty"`
	Interviewed     bool            `json:"interviewed"`
	// Partial: questions of the interview went unanswered; asked again up to maxInterviewTries times.
	Partial      bool       `json:"partial,omitempty"`
	PartialTries int        `json:"partialTries,omitempty"`
	Functions    []Function `json:"functions,omitempty"`
}

// maxInterviewTries bounds the interviews of a node that never answers some questions.
const maxInterviewTries = 5

// needsInterview reports whether the node is to be interviewed (again).
func (n *NodeState) needsInterview() bool {
	return !n.Interviewed || n.Partial && n.PartialTries < maxInterviewTries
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

// Keys are the S2 network keys of one network and the controller's X25519 private key:
// data/zwave/<homeId>.keys, mode 0600. They never leave Go; JSON is only their own file format.
// Long Range has its own Authenticated and Access Control keys.
type Keys struct {
	S2Unauthenticated [16]byte `json:"s2u"`
	S2Authenticated   [16]byte `json:"s2a"`
	S2AccessControl   [16]byte `json:"s2c"`
	LRAuthenticated   [16]byte `json:"lra"`
	LRAccessControl   [16]byte `json:"lrc"`
	Private           [32]byte `json:"x25519"`
}

// secrets lists every key, for generation and checks.
func (k *Keys) secrets() [][]byte {
	return [][]byte{k.S2Unauthenticated[:], k.S2Authenticated[:], k.S2AccessControl[:],
		k.LRAuthenticated[:], k.LRAccessControl[:], k.Private[:]}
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

// LoadOrCreateKeys returns the keys, generating and saving those missing; an existing key
// is never replaced.
func (s *Store) LoadOrCreateKeys(homeID uint32) (Keys, error) {
	var k Keys
	b, err := os.ReadFile(s.path(homeID, ".keys"))
	if err == nil {
		if err := json.Unmarshal(b, &k); err != nil {
			return Keys{}, fmt.Errorf("zwave: keys file of %08x unreadable", homeID)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Keys{}, err
	}
	missing := false
	for _, key := range k.secrets() {
		if allZero(key) {
			missing = true
			if _, err := rand.Read(key); err != nil {
				return Keys{}, err
			}
		}
	}
	if !missing {
		return k, nil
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

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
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
