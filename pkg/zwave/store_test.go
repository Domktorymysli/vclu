package zwave

import (
	"fmt"
	"os"
	"testing"
)

func TestStoreStateRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	st, err := s.LoadState(0xC0FFEE01)
	if err != nil || len(st.Nodes) != 0 {
		t.Fatalf("new network: %v %v", st, err)
	}
	st.OwnID = 1
	st.Nodes[5] = &NodeState{ID: 5, Listening: true, Classes: map[byte]byte{0x25: 2}, ParamSizes: map[uint16]byte{3: 2}, Interviewed: true}
	if err := s.SaveState(st); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(0xC0FFEE01)
	if err != nil {
		t.Fatal(err)
	}
	n := got.Nodes[5]
	if got.OwnID != 1 || n == nil || n.Classes[0x25] != 2 || n.ParamSizes[3] != 2 || !n.Interviewed {
		t.Fatalf("round trip = %+v", got)
	}
}

func TestStoreKeysCreatedOncePrivateAndRedacted(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	k1, err := s.LoadOrCreateKeys(0xC0FFEE01)
	if err != nil {
		t.Fatal(err)
	}
	if k1.S2AccessControl == [16]byte{} || k1.S2Authenticated == k1.S2Unauthenticated {
		t.Fatal("keys not random")
	}
	k2, err := s.LoadOrCreateKeys(0xC0FFEE01)
	if err != nil || k1 != k2 {
		t.Fatalf("keys changed on second load: %v", err)
	}
	fi, err := os.Stat(s.path(0xC0FFEE01, ".keys"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("keys file mode = %v %v", fi.Mode().Perm(), err)
	}
	for _, f := range []string{"%v", "%s", "%+v", "%#v"} {
		if out := fmt.Sprintf(f, k1); out != "[redacted]" {
			t.Fatalf("%s printed the keys: %q", f, out)
		}
	}
}

func TestStoreKeysCompletedNeverReplaced(t *testing.T) {
	s := NewStore(t.TempDir())
	// a keys file from before Long Range keys and the controller's key pair
	old := `{"s2u":[1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1],"s2a":[2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2],"s2c":[3,3,3,3,3,3,3,3,3,3,3,3,3,3,3,3]}`
	if err := s.write(s.path(0xC0FFEE01, ".keys"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := s.LoadOrCreateKeys(0xC0FFEE01)
	if err != nil {
		t.Fatal(err)
	}
	if k.S2Unauthenticated[0] != 1 || k.S2Authenticated[0] != 2 || k.S2AccessControl[0] != 3 {
		t.Fatal("existing keys replaced")
	}
	if k.LRAuthenticated == [16]byte{} || k.LRAccessControl == [16]byte{} || k.Private == [32]byte{} {
		t.Fatal("missing keys not generated")
	}
	if k2, err := s.LoadOrCreateKeys(0xC0FFEE01); err != nil || k2 != k {
		t.Fatalf("completed keys not saved: %v", err)
	}
}
