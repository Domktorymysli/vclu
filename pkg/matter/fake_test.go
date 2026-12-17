package matter

import (
	"encoding/json"
	"errors"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/config"
)

// fakeLua plays vclu's Lua loop: the exposed objects and the commands the bridge runs.
type fakeLua struct {
	mu    sync.Mutex
	objs  []ExposedObject
	calls []string // "path call"
	fail  error    // commands fail with it
	busy  error    // the exposed objects are not read
	read  func()   // runs once right after the next read of the exposed objects
}

var commandRe = regexp.MustCompile(`return command\(ExposedObjects:get\("([^"]*)"\), function\(h\) (.*) end\)$`)

func (f *fakeLua) Execute(code string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code != "return ExposedObjects:toJSON({})" {
		return "", errors.New("fakeLua: unexpected " + code)
	}
	if f.busy != nil {
		return "", f.busy
	}
	b, _ := json.Marshal(f.objs)
	if read := f.read; read != nil {
		f.read = nil
		read()
	}
	return string(b), nil
}

func (f *fakeLua) ExecuteAs(origin, actor, _, script string) (string, error) {
	if origin != "matter" || actor != "service:matter" {
		return "", errors.New("fakeLua: wrong origin " + origin + " " + actor)
	}
	if !strings.HasPrefix(script, commandLua) {
		return "", errors.New("fakeLua: no command.lua")
	}
	m := commandRe.FindStringSubmatch(strings.TrimPrefix(script, commandLua))
	if m == nil {
		return "", errors.New("fakeLua: unexpected script")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	found := false
	for _, o := range f.objs {
		found = found || o.Path == m[1]
	}
	if !found {
		return "missing", nil
	}
	f.calls = append(f.calls, m[1]+" "+m[2])
	if f.fail != nil {
		return "", f.fail
	}
	return "ok", nil
}

func (f *fakeLua) set(objs ...ExposedObject) {
	f.mu.Lock()
	f.objs = objs
	f.mu.Unlock()
}

func (f *fakeLua) setFail(err error) {
	f.mu.Lock()
	f.fail = err
	f.mu.Unlock()
}

func (f *fakeLua) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// enabledDir is a vclu directory with the bridge turned on; excluded is the old leave-out list.
func enabledDir(t *testing.T, excluded ...string) string {
	t.Helper()
	dir := t.TempDir()
	if err := config.UpdateMasterConfig(dir, func(mc *config.VCLUConfig) error {
		mc.Matter = &config.VCLUMatterConfig{Enabled: true, Name: "vclu test", Excluded: excluded}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fakeAccess is the panel's access profiles: a Matter level per path, full otherwise.
type fakeAccess struct {
	mu     sync.Mutex
	levels map[string]accesscontrol.AccessLevel
}

func (f *fakeAccess) GetAccess(intg accesscontrol.Integration, path string) accesscontrol.AccessLevel {
	if intg != accesscontrol.IntegrationMatter {
		return accesscontrol.AccessHidden // asked for the wrong integration: nothing goes in
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if l, ok := f.levels[path]; ok {
		return l
	}
	return accesscontrol.AccessFull
}

func (f *fakeAccess) set(path string, l accesscontrol.AccessLevel) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.levels == nil {
		f.levels = map[string]accesscontrol.AccessLevel{}
	}
	f.levels[path] = l
}

// newTestServer starts a bridge on loopback without mDNS.
func newTestServer(t *testing.T, dir string, lua *fakeLua) *Server {
	t.Helper()
	return startServer(t, Options{Dir: dir, Lua: lua})
}

// startServer starts a bridge with these options on loopback without mDNS.
func startServer(t *testing.T, opts Options) *Server {
	t.Helper()
	opts.Listen, opts.NoMDNS = netip.MustParseAddrPort("[::1]:0"), true
	s := New(opts)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s
}

// addr is where the running node listens.
func (s *Server) addr(t *testing.T) netip.AddrPort {
	t.Helper()
	s.use.RLock()
	defer s.use.RUnlock()
	if s.run == nil {
		t.Fatal("not running")
	}
	return s.run.conn.LocalAddr()
}

func (s *Server) endpointOf(path string) uint16 {
	s.use.RLock()
	defer s.use.RUnlock()
	if s.run == nil {
		return 0
	}
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	if d := s.run.devices[path]; d != nil {
		return d.ep
	}
	return 0
}

// device is the bridge's device of path, nil when it is not on the bridge.
func (s *Server) device(path string) *device {
	s.use.RLock()
	defer s.use.RUnlock()
	if s.run == nil {
		return nil
	}
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	return s.run.devices[path]
}

func mustAddr(s string) netip.AddrPort { return netip.MustParseAddrPort(s) }
