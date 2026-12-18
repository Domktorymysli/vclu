// Package matter is vclu's Matter bridge: objects exposed with expose() become bridged
// devices of one Matter node (github.com/Domktorymysli/vclu-loom), so Apple Home, Google
// Home, Alexa and Home Assistant see them. It is off until turned on from the panel or
// with Matter.bridge():name(...); switched off on the panel, it stays off whatever code asks.
package matter

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Domktorymysli/vclu-loom/behaviors/root"
	"github.com/Domktorymysli/vclu-loom/bridge"
	"github.com/Domktorymysli/vclu-loom/clock"
	"github.com/Domktorymysli/vclu-loom/devcreds"
	"github.com/Domktorymysli/vclu-loom/fabric"
	"github.com/Domktorymysli/vclu-loom/mdns"
	"github.com/Domktorymysli/vclu-loom/node"
	"github.com/Domktorymysli/vclu-loom/storage"
	"github.com/Domktorymysli/vclu-loom/transport"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lanif"
)

// Defaults of the config section.
const (
	DefaultName = "vclu"
	DefaultPort = 5540
)

// InvokeTimeout: how long a Matter command waits for vclu before it is answered TIMEOUT.
// A busy Lua loop or a slow CLU needs more than the library's 5 s; CHIP controllers give
// up after about 10.5 s on a LAN, so it stays below that.
const InvokeTimeout = 10 * time.Second

// syncInterval: how often a running bridge picks up names and objects that changed without
// a Lua reload (Satel names read after start).
var syncInterval = time.Minute

// WindowTimeout is how long "open pairing window" keeps it open (the most Matter allows).
const WindowTimeout = 15 * time.Minute

// Lua runs scripts on vclu's Lua loop.
type Lua interface {
	Execute(code string) (string, error)
	ExecuteAs(origin, actor, correlationID, script string) (string, error)
}

// Access is the panel's access profiles (pkg/accesscontrol's Manager).
type Access interface {
	GetAccess(integration accesscontrol.Integration, path string) accesscontrol.AccessLevel
}

// Options configure a Server.
type Options struct {
	Dir     string // cluDir: .vclu.json; the bridge's state goes to Dir/matter
	Lua     Lua
	Access  Access // nil: every object full
	Version string // software version shown in Basic Information
	// Tests: Listen replaces [::]:port, NoMDNS skips advertising.
	Listen netip.AddrPort
	NoMDNS bool
}

// Server runs the bridge.
type Server struct {
	opts Options

	syncMu sync.Mutex // serializes Configure, Start, Stop and Sync

	// use guards the running node: holders may wait for the node loop, Stop waits for them.
	// Code on the Lua loop only TryRLocks it (Stop may be waiting for Lua).
	use sync.RWMutex
	run *running

	mu       sync.Mutex
	lastErr  string
	lastAddr netip.AddrPort // where the node listened last
	pending  map[string]float64
	states   map[string]string // a cover's, a thermostat's or a colour light's whole state, JSON
	clicks   []click
	wake     chan struct{}
	code     string // the name Matter.bridge():name() asked for since the last Lua reset

	// commands from ecosystems since vclu started; failures: refused, failed or timed out
	commands, failures, lastCommand atomic.Int64
}

type click struct {
	path string
	code int
}

// running is a started node and its bridge.
type running struct {
	cfg     config.VCLUMatterConfig
	store   storage.Store
	setup   setup
	code    pairingCode // this run's; offered in one window at most
	n       *node.Node
	br      *bridge.Bridge
	conn    *transport.UDPConn
	resp    *mdns.Responder
	unwatch func()
	loop    chan func()
	done    chan struct{} // closed when the loop ends
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	closed  atomic.Bool // the node is closed: packets still arriving are dropped

	mu         sync.Mutex
	devices    map[string]*device // path -> device on the bridge
	windowEnds time.Time
	codeUsed   bool // a window was opened with code: the next one needs a restart
	// values and states of paths not on the bridge (yet): a device added by Sync takes them
	late      map[string]float64
	lateState map[string]string
}

// New makes a stopped Server.
func New(opts Options) *Server {
	return &Server{opts: opts, pending: map[string]float64{}, states: map[string]string{}}
}

// Config reads the Matter section of .vclu.json with defaults filled in.
func (s *Server) Config() config.VCLUMatterConfig {
	var c config.VCLUMatterConfig
	if mc, _ := config.ReadMasterConfig(s.opts.Dir); mc != nil && mc.Matter != nil {
		c = *mc.Matter
	}
	return withDefaults(c)
}

func withDefaults(c config.VCLUMatterConfig) config.VCLUMatterConfig {
	c.Name = cmp.Or(cut(strings.TrimSpace(c.Name), 32), DefaultName)
	if c.Port <= 0 || c.Port > 65535 {
		c.Port = DefaultPort
	}
	return c
}

func logf(format string, args ...any) { log.Printf("[Matter] "+format, args...) }

// Start starts the bridge when it is turned on in the config.
func (s *Server) Start() error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	cfg := s.Config()
	if !cfg.Enabled {
		return nil
	}
	return s.startLocked(cfg)
}

// Stop stops the bridge; the config stays as it is.
func (s *Server) Stop() {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.stopLocked()
}

// Configure saves on/off, name and port and applies them: off stops, on starts or restarts.
func (s *Server) Configure(enabled bool, name string, port int) error {
	if port != 0 && (port < 1024 || port > 65535) {
		return fmt.Errorf("port %d: 1024 to 65535", port)
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if err := config.UpdateMasterConfig(s.opts.Dir, func(mc *config.VCLUConfig) error {
		c := config.VCLUMatterConfig{}
		if mc.Matter != nil {
			c = *mc.Matter
		}
		c.Enabled, c.Name, c.Port = enabled, strings.TrimSpace(name), port
		c.PanelOff = !enabled // off on the panel wins over Matter.bridge() in code
		mc.Matter = &c
		return nil
	}); err != nil {
		return err
	}
	return s.applyLocked()
}

// Enable is Matter.bridge():name(name) applied: on with that name; nothing when already so,
// when the bridge was switched off on the panel, or when it is off and not paired.
func (s *Server) Enable(name string) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	_, err := s.enableLocked(name)
	return err
}

// enableLocked turns the bridge on with name; false when there was nothing to do (off on the
// panel, off and not paired, or running so already). syncMu held.
func (s *Server) enableLocked(name string) (bool, error) {
	cfg := s.Config()
	if cfg.PanelOff {
		logf("Matter.bridge() in code: the bridge stays off (switched off on the Matter page)")
		return false, nil
	}
	if !cfg.Enabled { // a start without a fabric opens pairing: that is the panel's
		paired, err := s.pairedLocked()
		if err != nil {
			return false, err
		}
		if !paired {
			logf("Matter.bridge() in code: the bridge stays off until switched on on the Matter page (not paired)")
			return false, nil
		}
	}
	name = cmp.Or(cut(strings.TrimSpace(name), 32), DefaultName)
	if cfg.Enabled && cfg.Name == name && s.running() {
		return false, nil
	}
	if err := config.UpdateMasterConfig(s.opts.Dir, func(mc *config.VCLUConfig) error {
		c := config.VCLUMatterConfig{}
		if mc.Matter != nil {
			c = *mc.Matter
		}
		c.Enabled, c.Name = true, name
		mc.Matter = &c
		return nil
	}); err != nil {
		return false, err
	}
	return true, s.applyLocked()
}

// LuaEnable is Matter.bridge():name() on the Lua loop: it only notes the request. Loaded
// applies it once the load is complete: a start in the middle of it would prune the objects
// later modules and exposeRegistry expose.
func (s *Server) LuaEnable(name string) {
	s.mu.Lock()
	s.code = name
	s.mu.Unlock()
}

// Loaded is called once a Lua load is complete (after LoadInitialData and after every
// reload; never on the Lua loop): it applies what code asked with Matter.bridge():name(),
// starts a bridge turned on, or brings a running one in line with the exposed objects.
func (s *Server) Loaded() error {
	s.mu.Lock()
	name := s.code
	s.mu.Unlock()
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if name != "" {
		if applied, err := s.enableLocked(name); applied || err != nil {
			return err
		}
	}
	if s.running() {
		return s.syncLocked()
	}
	if cfg := s.Config(); cfg.Enabled {
		return s.startLocked(cfg)
	}
	return nil
}

// Paired reports whether an ecosystem is paired, also while the bridge is off.
func (s *Server) Paired() (bool, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	return s.pairedLocked()
}

// pairedLocked is Paired; syncMu held, so no node starts meanwhile.
func (s *Server) pairedLocked() (bool, error) {
	var n int
	if err := s.with(func(r *running) error {
		return r.n.Do(func() error { n = r.n.Fabrics().Len(); return nil })
	}); !errors.Is(err, ErrNotRunning) {
		return n > 0, err
	}
	dir := filepath.Join(s.opts.Dir, "matter")
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	st, err := storage.Dir(dir)
	if err != nil {
		return false, err
	}
	t, err := fabric.New(fabric.Config{Store: st}) // no build time: reads, writes nothing
	if err != nil {
		return false, err
	}
	return t.Len() > 0, nil
}

func (s *Server) running() bool {
	s.use.RLock()
	defer s.use.RUnlock()
	return s.run != nil
}

// LuaReset forgets code's request: a new Lua state asks again if its code still calls it.
func (s *Server) LuaReset() {
	s.mu.Lock()
	s.code = ""
	s.mu.Unlock()
}

// access is the object's level for Matter in the panel's access profiles.
func (s *Server) access(path string) accesscontrol.AccessLevel {
	if s.opts.Access == nil {
		return accesscontrol.AccessFull
	}
	return s.opts.Access.GetAccess(accesscontrol.IntegrationMatter, path)
}

// applyLocked brings the node in line with the saved config; syncMu held. A running node
// restarts only when its name, port or interface changed.
func (s *Server) applyLocked() error {
	cfg := s.Config()
	s.use.RLock()
	r := s.run
	s.use.RUnlock()
	if r != nil && cfg.Enabled && r.cfg.Name == cfg.Name && r.cfg.Port == cfg.Port && r.cfg.Interface == cfg.Interface {
		return nil
	}
	s.stopLocked()
	if !cfg.Enabled {
		return nil
	}
	return s.startLocked(cfg)
}

func (s *Server) setErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastErr = ""
	if err != nil {
		s.lastErr = err.Error()
	}
}

// startLocked starts the node, its bridge and the devices; syncMu held.
func (s *Server) startLocked(cfg config.VCLUMatterConfig) (err error) {
	if s.running() {
		return nil
	}
	defer func() {
		if err != nil { // nothing runs to take the queued changes
			s.mu.Lock()
			s.wake = nil
			s.mu.Unlock()
		}
		s.setErr(err)
	}()
	// queue from now on: a change while the objects are read reaches the devices after Add
	s.mu.Lock()
	s.wake = make(chan struct{}, 1)
	s.pending, s.states, s.clicks = map[string]float64{}, map[string]string{}, nil
	s.mu.Unlock()
	// read before anything listens: a busy Lua loop must not leave an empty bridge
	objs, err := s.fetchExposed()
	if err != nil {
		return err
	}
	r := &running{cfg: cfg, loop: make(chan func(), 256), done: make(chan struct{}), devices: map[string]*device{},
		late: map[string]float64{}, lateState: map[string]string{}}
	if r.store, err = storage.Dir(filepath.Join(s.opts.Dir, "matter")); err != nil {
		return err
	}
	if r.setup, err = loadSetup(r.store); err != nil {
		return err
	}
	if r.code, err = newPairingCode(rand.Reader); err != nil {
		return err
	}
	post := func(f func()) {
		select {
		case r.loop <- f:
		case <-r.done:
		}
	}
	var adv node.Advertiser = node.NopAdvertiser{}
	if !s.opts.NoMDNS {
		ucfg := mdns.UDPConfig{Skip: lanif.VirtualPrefixes(), IPv4: true}
		if cfg.Interface != "" {
			ucfg.Interfaces = []string{cfg.Interface}
		}
		r.resp, err = mdns.NewResponder(mdns.ResponderConfig{Network: mdns.NewUDPNetwork(ucfg), HostName: r.setup.HostName,
			OnConflict: func(old, renamed string) { logf("mDNS name conflict: %s renamed %q", old, renamed) }})
		if err != nil {
			return fmt.Errorf("mDNS: %w", err)
		}
		r.unwatch = r.resp.WatchInterfaces(30 * time.Second)
		adv = node.NewMDNS(r.resp, uint16(cfg.Port), nil)
	}
	fail := func(e error) error {
		if r.unwatch != nil {
			r.unwatch()
		}
		if r.resp != nil {
			_ = r.resp.Close()
		}
		return e
	}
	n, err := node.New(node.Config{Store: r.store, Clock: clock.Real(), Post: post, Advertiser: adv,
		Passcode: r.code.Passcode, Discriminator: r.code.Discriminator,
		Info: root.BasicInfo{VendorName: "vclu", VendorID: devcreds.VendorID, ProductName: cfg.Name, ProductID: devcreds.ProductID,
			HardwareVersionString: "1", SoftwareVersion: 1, SoftwareVersionString: cut(cmp.Or(s.opts.Version, "dev"), 64),
			UniqueID: r.setup.UniqueID},
		Att: devcreds.Attestation(), Interface: cmp.Or(cfg.Interface, "eth0"), BuildTime: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		InvokeTimeout: InvokeTimeout, Logf: logf})
	if err != nil {
		return fail(err)
	}
	r.n = n
	listen := s.opts.Listen
	if !listen.IsValid() {
		listen = netip.AddrPortFrom(netip.IPv6Unspecified(), uint16(cfg.Port))
	}
	r.conn, err = transport.ListenUDP(listen, func(p transport.Packet) {
		post(func() {
			if !r.closed.Load() {
				n.Receive(p)
			}
		})
	})
	if err != nil {
		return fail(fmt.Errorf("UDP port %d: %w", cfg.Port, err))
	}
	n.Bind(r.conn)
	s.mu.Lock()
	s.lastAddr = r.conn.LocalAddr()
	s.mu.Unlock()
	go func() {
		for {
			select {
			case f := <-r.loop:
				f()
			case <-r.done:
				return
			}
		}
	}()
	if r.br, err = bridge.New(n, bridge.Config{}); err != nil {
		r.close()
		return fail(err)
	}
	if n.WindowOpen() { // nothing paired: the node opened it with this run's code
		r.windowEnds, r.codeUsed = time.Now().Add(node.DefaultWindowTimeout), true
	}
	s.use.Lock()
	s.run = r
	s.use.Unlock()

	s.use.RLock()
	s.syncDevices(r, objs, true)
	s.use.RUnlock()

	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	s.mu.Lock()
	wake := s.wake
	s.mu.Unlock()
	select {
	case wake <- struct{}{}: // changes made while the devices were added
	default:
	}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		s.notifier(ctx, r, wake)
	}()
	// Detached: Sync waits for syncMu, which Stop holds while it waits for r.wg.
	go func() {
		t := time.NewTicker(syncInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := s.Sync(); err != nil {
					logf("periodic update: %v", err)
				}
			}
		}
	}()
	logf("bridge %q on UDP port %d with %d devices", cfg.Name, r.conn.LocalAddr().Port(), len(r.devices))
	return nil
}

// stopLocked stops a running node; syncMu held.
func (s *Server) stopLocked() {
	s.use.RLock()
	r := s.run
	s.use.RUnlock()
	if r == nil {
		return
	}
	r.cancel()
	r.wg.Wait()
	s.mu.Lock()
	s.wake = nil
	s.mu.Unlock()
	s.use.Lock() // waits for panel and MCP calls in progress on the node
	s.run = nil
	s.use.Unlock()
	r.close()
	if r.unwatch != nil {
		r.unwatch()
	}
	if r.resp != nil {
		_ = r.resp.Close()
	}
	logf("bridge stopped")
}

// close closes the node on its loop, then the transport: Close sends CloseSession to the
// controllers, so after a restart their next command opens a new session at once instead
// of timing out on one this node forgot.
func (r *running) close() {
	end := make(chan struct{})
	r.loop <- func() { r.n.Close(); r.closed.Store(true); close(end) }
	<-end
	_ = r.conn.Close()
	close(r.done)
}

// fetchExposed reads every exposed object from Lua.
func (s *Server) fetchExposed() ([]ExposedObject, error) {
	res, err := s.opts.Lua.Execute("return ExposedObjects:toJSON({})")
	if err != nil {
		return nil, fmt.Errorf("exposed objects not read: %w", err)
	}
	if res == "" || res == "nil" || res == "[]" {
		return nil, nil
	}
	var objs []ExposedObject
	if err := json.Unmarshal([]byte(res), &objs); err != nil {
		return nil, fmt.Errorf("exposed objects: %w", err)
	}
	sort.Slice(objs, func(i, j int) bool { return objs[i].Path < objs[j].Path })
	for i := range objs {
		objs[i].access = s.access(objs[i].Path)
	}
	return objs, nil
}

// Sync brings a running bridge in line with the exposed objects after a Lua reload or a change
// of the access profiles. An object missing now (a module that failed to load) stays, as in
// HomeKit: the ecosystems would drop its room and automations; it goes when hidden for Matter
// or at the next start.
func (s *Server) Sync() error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	return s.syncLocked()
}

// syncLocked is Sync; syncMu held (Stop waits for it, so the node stays).
func (s *Server) syncLocked() error {
	s.use.RLock()
	r := s.run
	s.use.RUnlock()
	if r == nil {
		return nil
	}
	// changes from now on are newer than what fetchExposed reads
	r.mu.Lock()
	r.late, r.lateState = map[string]float64{}, map[string]string{}
	r.mu.Unlock()
	objs, err := s.fetchExposed()
	if err != nil {
		return err
	}
	s.use.RLock()
	defer s.use.RUnlock()
	s.syncDevices(r, objs, false)
	return nil
}

// syncDevices adds, renames, rebuilds and removes devices; use held. At start, devices of an
// earlier run that are not exposed now are pruned (their endpoint numbers stay theirs).
func (s *Server) syncDevices(r *running, objs []ExposedObject, start bool) {
	seen := map[string]bool{}
	for _, o := range objs {
		seen[o.Path] = true
		k := kindOf(o)
		r.mu.Lock()
		cur := r.devices[o.Path]
		r.mu.Unlock()
		if k == kindNone || o.hidden() {
			if cur != nil {
				s.remove(r, cur)
			}
			continue
		}
		if cur != nil && cur.kind == k && cur.obj.readonly() == o.readonly() && cur.obj.variant() == o.variant() {
			if cur.obj.displayName() != o.displayName() {
				if err := r.br.Rename(uniqueID(o.Path), o.displayName()); err != nil {
					logf("%s not renamed: %v", o.Path, err)
				}
			}
			r.mu.Lock()
			cur.obj = o
			r.mu.Unlock()
			continue
		}
		if cur != nil { // another device type: the same endpoint, built again
			s.remove(r, cur)
		}
		if err := s.add(r, o, k); err != nil {
			logf("%s left out: %v", o.Path, err)
		}
	}
	r.mu.Lock()
	var missing []*device
	for path, cur := range r.devices {
		if !seen[path] {
			missing = append(missing, cur)
		}
	}
	r.mu.Unlock()
	for _, cur := range missing { // a missing object goes once hidden for Matter
		if s.access(cur.path) == accesscontrol.AccessHidden {
			s.remove(r, cur)
		}
	}
	if start {
		if gone, err := r.br.Prune(); err != nil {
			logf("prune: %v", err)
		} else if len(gone) > 0 {
			logf("%d devices of an earlier run are no longer exposed", len(gone))
		}
	}
}

// add builds and adds one device and shows its current state; an unknown one is unreachable.
func (s *Server) add(r *running, o ExposedObject, k kind) error {
	uid := uniqueID(o.Path)
	env, err := r.br.Env(uid)
	if err != nil {
		return err
	}
	path, ro := o.Path, o.readonly()
	d, e, err := build(env, o, k, func(call string) error {
		if ro { // exposed read-only in code
			return s.counted(time.Now(), errReadOnly)
		}
		return s.command(path, call)
	})
	if err != nil {
		return err
	}
	d.reachable = knownState(k, o)
	if d.bd, err = r.br.Add(bridge.Device{UniqueID: uid, Name: o.displayName(), VendorName: "vclu", ProductName: o.Type,
		Unreachable: !d.reachable}, e); err != nil {
		return err
	}
	d.ep, d.e = e.ID, e
	if d.state != nil {
		v, ok, err := d.state(o)
		if err != nil {
			logf("%s: %v", o.Path, err)
		}
		d.last, d.known = v, ok
	} else if v, ok := value(o.Value); (ok || k == kindScene) && d.report != nil { // a scene is always off
		d.last, d.known = v, ok
		if err := d.report(v); err != nil {
			logf("%s: %v", o.Path, err)
		}
	}
	r.mu.Lock()
	r.devices[o.Path] = d
	v, late := r.late[o.Path]
	st, lateSt := r.lateState[o.Path]
	delete(r.late, o.Path)
	delete(r.lateState, o.Path)
	r.mu.Unlock()
	if late || lateSt { // changed after fetchExposed read it, before the device was here
		s.requeue(o.Path, v, late, st, lateSt)
	}
	return nil
}

// requeue hands a change kept for a device not yet added back to the notifier (the one
// goroutine that shows states), unless a newer one is queued meanwhile.
func (s *Server) requeue(path string, v float64, value bool, st string, state bool) {
	s.mu.Lock()
	wake := s.wake
	if wake != nil {
		if _, newer := s.pending[path]; value && !newer {
			s.pending[path] = v
		}
		if _, newer := s.states[path]; state && !newer {
			s.states[path] = st
		}
	}
	s.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (s *Server) remove(r *running, d *device) {
	if err := r.br.Remove(uniqueID(d.path)); err != nil {
		logf("%s not removed: %v", d.path, err)
	}
	r.mu.Lock()
	delete(r.devices, d.path)
	r.mu.Unlock()
}

// reach marks a device reachable or not (the ecosystems show no response, commands fail at once).
func (s *Server) reach(r *running, d *device, ok bool) {
	r.mu.Lock()
	changed := d.reachable != ok
	d.reachable = ok
	r.mu.Unlock()
	if changed && d.bd != nil {
		if err := d.bd.SetReachable(ok); err != nil {
			logf("%s: %v", d.path, err)
		}
	}
}

// show reports a value; NaN (unknown, or its CLU does not answer) and a negative plug's (a GATE
// Alarm zone not known yet) make the device unreachable instead: unknown is not off.
func (s *Server) show(r *running, d *device, v float64) {
	if d.report == nil {
		return
	}
	known := !math.IsNaN(v)
	if d.kind == kindScene { // no state of its own: nothing to hide
		if known {
			_ = d.report(v)
		}
		return
	}
	r.mu.Lock()
	d.last, d.known = v, known
	r.mu.Unlock()
	if !known || (d.kind == kindPlug && v < 0) {
		s.reach(r, d, false)
		return
	}
	if err := d.report(v); err != nil {
		logf("%s: %v", d.path, err)
	}
	s.reach(r, d, true)
}

// command runs a command from a controller on the object; the library answers the
// controller with its result (FAILURE and the old value back on an error). A cover's, a
// thermostat's or a colour light's state as vclu has it then is queued: it is reported after
// the callback returns.
func (s *Server) command(path, call string) (err error) {
	defer func(start time.Time) { _ = s.counted(start, err) }(time.Now())
	// read again: the profile may have changed since the device was built
	switch s.access(path) {
	case accesscontrol.AccessFull:
	case accesscontrol.AccessReadonly:
		logf("command to %s refused: read-only for Matter", path)
		return errReadOnly
	default:
		logf("command to %s refused: hidden from Matter", path)
		return errHidden
	}
	script := commandLua + "\n" + fmt.Sprintf("return command(ExposedObjects:get(%s), function(h) %s end)", luaString(path), call)
	res, err := s.opts.Lua.ExecuteAs("matter", "service:matter", "", script)
	if err == nil && res == "missing" {
		err = errors.New("object no longer exposed")
	}
	if st, ok := strings.CutPrefix(res, "ok "); err == nil && ok {
		s.NotifyState(path, st)
	}
	if err != nil {
		logf("command to %s failed: %v", path, err)
	}
	return err
}

// counted counts a command and returns its error; one vclu ran past InvokeTimeout was answered TIMEOUT.
func (s *Server) counted(start time.Time, err error) error {
	s.commands.Add(1)
	if err != nil || time.Since(start) >= InvokeTimeout {
		s.failures.Add(1)
	}
	s.lastCommand.Store(time.Now().Unix())
	return err
}

// NotifyStateChange is called on the Lua loop (__go_matter_notify): it only queues the value,
// the latest one per object (NaN: unknown); a click (objType "click", value its code) is queued in order.
func (s *Server) NotifyStateChange(path string, value float64, objType string) {
	s.mu.Lock()
	if s.wake == nil { // off: the next start reads the objects' values
		s.mu.Unlock()
		return
	}
	if objType == "click" {
		if len(s.clicks) >= 64 {
			s.clicks = s.clicks[1:]
		}
		s.clicks = append(s.clicks, click{path, int(value)})
	} else {
		s.pending[path] = value
	}
	wake := s.wake
	s.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// NotifyState is called on the Lua loop (__go_matter_state): it queues a cover's, a
// thermostat's or a colour light's whole state (JSON fields as ExposedObjects:toJSON gives
// them), the latest per object.
func (s *Server) NotifyState(path, state string) {
	s.mu.Lock()
	if s.wake == nil {
		s.mu.Unlock()
		return
	}
	s.states[path] = state
	wake := s.wake
	s.mu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
}

// notifier sends queued changes to the devices until ctx ends.
func (s *Server) notifier(ctx context.Context, r *running, wake <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
		s.mu.Lock()
		batch, states, clicks := s.pending, s.states, s.clicks
		s.pending, s.states, s.clicks = map[string]float64{}, map[string]string{}, nil
		s.mu.Unlock()
		for path, js := range states {
			s.showState(r, path, js)
		}
		for path, v := range batch {
			r.mu.Lock()
			d := r.devices[path]
			if d == nil {
				r.late[path] = v
			}
			r.mu.Unlock()
			if d != nil {
				s.show(r, d, v)
			}
		}
		for _, c := range clicks {
			r.mu.Lock()
			d := r.devices[c.path]
			r.mu.Unlock()
			if d != nil && d.click != nil {
				if err := d.click(c.code); err != nil {
					logf("%s: %v", c.path, err)
				}
			}
		}
	}
}

// showState reports a queued whole state on its device.
func (s *Server) showState(r *running, path, js string) {
	r.mu.Lock()
	d := r.devices[path]
	if d == nil {
		r.lateState[path] = js
	}
	r.mu.Unlock()
	if d == nil || d.state == nil {
		return
	}
	var st ExposedObject
	if err := json.Unmarshal([]byte(js), &st); err != nil {
		logf("%s: state %v", path, err)
		return
	}
	v, ok, err := d.state(st)
	if err != nil {
		logf("%s: %v", path, err)
	}
	r.mu.Lock()
	d.last, d.known = v, ok
	r.mu.Unlock()
	s.reach(r, d, knownState(d.kind, st))
}

// luaString returns s as a Lua string literal for generated scripts.
func luaString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\x00", `\000`)
	return `"` + r.Replace(s) + `"`
}
