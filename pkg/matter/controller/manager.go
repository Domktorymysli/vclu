// Package controller is vclu's Matter controller: it commissions other vendors' Matter devices
// that are already on the network (by their QR or manual code) onto vclu's own fabric, keeps
// them subscribed and turns their functions into vclu objects (matter.<id>). The Matter stack
// is vclu-loom's controller and client packages.
package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu-loom/cert"
	loomctl "github.com/Domktorymysli/vclu-loom/controller"
	"github.com/Domktorymysli/vclu-loom/mdns"
	"github.com/Domktorymysli/vclu-loom/onboarding"
	"github.com/Domktorymysli/vclu-loom/storage"

	"github.com/Domktorymysli/vclu/pkg/lanif"
	"github.com/Domktorymysli/vclu/pkg/matter/controller/paa"
)

// DirName is the controller's directory in vclu's data directory; backups have it.
const DirName = "matter-controller"

// Keys of vclu's own records in the library's store.
const (
	keyDevices = "vclu-devices"
	keyPAAs    = "vclu-paa-dcl" // a newer DCL download than the embedded snapshot
)

// Timings.
const (
	commandTimeout   = 10 * time.Second
	subscribeTimeout = time.Minute
	maxInterval      = 60 // seconds, the subscriptions' max interval ceiling
	retryMin         = 5 * time.Second
	retryMax         = 5 * time.Minute
	refreshEvery     = 6 * time.Hour // the DCL is asked at most this often, after an unknown PAA
	maxEvents        = 2000
)

var (
	// ErrUnknownDevice is an id vclu has no device for.
	ErrUnknownDevice = errors.New("matter controller: unknown device")
	// ErrClosed is returned after Stop.
	ErrClosed = errors.New("matter controller: stopped")
)

// Options configure a Manager.
type Options struct {
	Dir              string // vclu's data directory; the state goes to Dir/matter-controller
	Interface        string // mDNS only on this interface; empty: every LAN one
	AllowTestDevices bool   // also trust CHIP's test PAAs and development CDs (a dev option)
	// OnDevicesChanged: a device was added or removed (vclu reloads Lua so its objects follow).
	OnDevicesChanged func()

	// Tests
	PAAs        loomctl.TrustStore                          // nil: the DCL snapshot, plus a refreshed copy
	RefreshPAAs func(ctx context.Context) ([][]byte, error) // nil: download from the DCL
	Listen      netip.AddrPort                              // UDP; zero: [::]:0
	NoDiscovery bool                                        // no mDNS: devices by Address only
	Address     func(p onboarding.Payload) netip.AddrPort   // where a device waits in pairing mode
	Logf        func(format string, args ...any)            // default log.Printf
	Now         func() time.Time                            // default time.Now
	Retry       time.Duration                               // first resubscribe wait; 0: retryMin
	// WebDial checks a device's web page (tests); nil: net.Dialer.
	WebDial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Manager is the controller with vclu's devices.
type Manager struct {
	opts  Options
	trust *trust

	startMu sync.Mutex // held while the library's controller starts
	mu      sync.Mutex
	store   storage.Store
	ctl     *loomctl.Controller
	devs    map[string]*device
	jobs    []*Job
	running *Job
	runKey  []byte // HMAC of the running job's device (pendingKey), under runSalt; nil once it ends
	runSalt []byte
	starts  []time.Time // pairings started in the last hour
	events  []string
	dropped int
	lastErr string
	closed  bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// device is a Device with what vclu knows of it now.
type device struct {
	rec      Device
	online   bool
	lastSeen time.Time
	fabrics  int
	values   map[string]*float64 // by Function.Key
	onOff    map[uint16]bool     // a dimmer's on/off and level, by endpoint
	level    map[uint16]float64
	cmds     chan func()
	stop     context.CancelFunc
	webAddr  netip.Addr // the address webURL was checked on
	webAt    time.Time
	webURL   string
}

// New makes a Manager; Start loads it.
func New(o Options) *Manager {
	if o.Logf == nil {
		o.Logf = log.Printf
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Retry == 0 {
		o.Retry = retryMin
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{opts: o, devs: map[string]*device{}, ctx: ctx, cancel: cancel}
}

func (m *Manager) logf(format string, args ...any) {
	m.opts.Logf("[Matter controller] "+format, args...)
}

// Start opens the store and, when there are devices, the controller and their subscriptions.
func (m *Manager) Start() error {
	st, err := storage.Dir(filepath.Join(m.opts.Dir, DirName))
	if err != nil {
		return fmt.Errorf("matter controller: %w", err)
	}
	m.trust = newTrust(m.opts.PAAs, st)
	var recs []Device
	if b, err := st.Get(keyDevices); err == nil {
		if err := json.Unmarshal(b, &recs); err != nil {
			return fmt.Errorf("matter controller: device list unreadable: %w", err)
		}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	m.mu.Lock()
	m.store = st
	for _, r := range recs {
		if ValidID(r.ID) {
			m.devs[r.ID] = newDevice(r)
		}
	}
	n := len(m.devs)
	m.mu.Unlock()
	if m.opts.AllowTestDevices {
		m.logf("test devices are trusted (matter.controllerTestDevices): only for development")
	}
	if n == 0 {
		return nil
	}
	if _, err := m.controller(); err != nil {
		return err
	}
	m.logf("%d devices", n)
	return nil
}

func newDevice(r Device) *device {
	return &device{rec: r, values: map[string]*float64{}, onOff: map[uint16]bool{}, level: map[uint16]float64{},
		cmds: make(chan func(), 16)}
}

// controller returns the library's controller, starting it on first use.
func (m *Manager) controller() (*loomctl.Controller, error) {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	ctl, closed, st := m.ctl, m.closed, m.store
	m.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}
	if ctl != nil {
		return ctl, nil
	}
	if st == nil {
		return nil, errors.New("matter controller: not started")
	}
	cfg := loomctl.Config{Store: st, Listen: m.opts.Listen, NoDiscovery: m.opts.NoDiscovery,
		Attestation: loomctl.AttestationConfig{PAAs: m.trust, AllowTestDevices: m.opts.AllowTestDevices},
		Logf:        func(f string, a ...any) { m.logf(f, a...) }}
	if !cfg.Listen.IsValid() {
		cfg.Listen = netip.AddrPortFrom(netip.IPv6Unspecified(), 0)
	}
	if !m.opts.NoDiscovery {
		ucfg := mdns.UDPConfig{Skip: lanif.VirtualPrefixes(), IPv4: true}
		if m.opts.Interface != "" {
			ucfg.Interfaces = []string{m.opts.Interface}
		}
		d, err := loomctl.NewMDNSDiscovery(mdns.NewUDPNetwork(ucfg), nil, nil)
		if err != nil {
			return nil, m.fail(fmt.Errorf("matter controller: mDNS: %w", err))
		}
		cfg.Discovery = d
	}
	ctl, err := loomctl.New(cfg)
	if err != nil {
		return nil, m.fail(fmt.Errorf("matter controller: %w", err))
	}
	m.mu.Lock()
	m.ctl, m.lastErr = ctl, ""
	for _, d := range m.devs {
		if d.stop == nil { // also those a failed start left unwatched
			m.watch(d)
		}
	}
	m.wg.Add(1)
	go m.webLoop(ctl, cfg.Discovery)
	m.mu.Unlock()
	return ctl, nil
}

func (m *Manager) fail(err error) error {
	m.mu.Lock()
	m.lastErr = err.Error()
	m.mu.Unlock()
	return err
}

// Stop ends the subscriptions and closes the controller.
func (m *Manager) Stop() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	m.mu.Unlock()
	m.cancel()
	m.wg.Wait()
	m.startMu.Lock()
	m.mu.Lock()
	ctl := m.ctl
	m.ctl = nil
	m.mu.Unlock()
	m.startMu.Unlock()
	if ctl != nil {
		_ = ctl.Close()
	}
}

// save writes the device list; mu held.
func (m *Manager) save() error {
	recs := make([]Device, 0, len(m.devs))
	for _, d := range m.devs {
		recs = append(recs, d.rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].ID < recs[j].ID })
	b, err := json.Marshal(recs)
	if err != nil {
		return err
	}
	return m.store.Set(keyDevices, b)
}

// DeviceStatus is a device as the panel, the API and MCP show it.
type DeviceStatus struct {
	Device
	Online   bool                `json:"online"`
	LastSeen *time.Time          `json:"lastSeen,omitempty"`
	Fabrics  int                 `json:"fabrics,omitempty"` // controllers the device has (vclu among them), 0 unknown
	Values   map[string]*float64 `json:"values"`            // by function key, null while unknown
	WebURL   string              `json:"webUrl,omitempty"`  // the device's own web page, when it serves one
}

func (d *device) status() DeviceStatus {
	s := DeviceStatus{Device: d.rec, Online: d.online, Fabrics: d.fabrics, Values: map[string]*float64{}, WebURL: d.webURL}
	s.Functions = append([]Function(nil), d.rec.Functions...)
	if !d.lastSeen.IsZero() {
		t := d.lastSeen
		s.LastSeen = &t
	}
	for _, f := range d.rec.Functions {
		s.Values[f.Key] = d.values[f.Key]
	}
	return s
}

// Devices lists the devices, by name.
func (m *Manager) Devices() []DeviceStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]DeviceStatus, 0, len(m.devs))
	for _, d := range m.devs {
		out = append(out, d.status())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Device returns one device.
func (m *Manager) Device(id string) (DeviceStatus, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devs[id]
	if !ok {
		return DeviceStatus{}, false
	}
	return d.status(), true
}

// Status is the controller as a whole; never a code or a key.
type Status struct {
	Running     bool   `json:"running"`
	Ready       bool   `json:"ready"` // pairing possible (the controller starts with the first one)
	Devices     int    `json:"devices"`
	Online      int    `json:"online"`
	Pairing     bool   `json:"pairing"`              // a commissioning is running
	TestDevices bool   `json:"testDevices"`          // CHIP test devices trusted
	PAAs        int    `json:"paas"`                 // trusted production roots
	PAASnapshot string `json:"paaSnapshot"`          // date of the embedded DCL snapshot
	PAARefresh  string `json:"paaRefresh,omitempty"` // date of a later DCL download
	Error       string `json:"error,omitempty"`
}

// Status returns the controller's status.
func (m *Manager) Status() Status {
	m.mu.Lock()
	s := Status{Running: m.ctl != nil, Ready: m.store != nil && !m.closed, Devices: len(m.devs), Pairing: m.running != nil,
		TestDevices: m.opts.AllowTestDevices, PAASnapshot: paa.SnapshotDate(), Error: m.lastErr}
	for _, d := range m.devs {
		if d.online {
			s.Online++
		}
	}
	m.mu.Unlock()
	if m.trust != nil {
		s.PAAs, s.PAARefresh = m.trust.count()
	}
	return s
}

// Update renames a device or moves it to another area; the id stays.
func (m *Manager) Update(id, name, area string) (DeviceStatus, error) {
	name, area = CleanText(name), CleanText(area)
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devs[id]
	if !ok {
		return DeviceStatus{}, ErrUnknownDevice
	}
	if name != "" {
		d.rec.Name = name
	}
	d.rec.Area = area
	if err := m.save(); err != nil {
		return DeviceStatus{}, err
	}
	m.emit(event{Type: "meta", ID: id, Name: d.rec.Name, Area: &d.rec.Area})
	return d.status(), nil
}

// Remove takes vclu's fabric off the device (RemoveFabric) and forgets it. A device that does
// not answer is kept unless force: then vclu forgets it and the device keeps a stale entry
// until it is reset or removed in another app.
func (m *Manager) Remove(ctx context.Context, id string, force bool) error {
	m.mu.Lock()
	d, ok := m.devs[id]
	m.mu.Unlock()
	if !ok {
		return ErrUnknownDevice
	}
	ctl, err := m.controller()
	if err != nil {
		return err
	}
	if err := ctl.RemoveNode(ctx, d.rec.NodeID, loomctl.RemoveOptions{Force: force}); err != nil &&
		!errors.Is(err, loomctl.ErrUnknownNode) {
		return codeErr(CodeUnreachable, err)
	}
	m.mu.Lock()
	if cur := m.devs[id]; cur != nil && cur.rec.NodeID == d.rec.NodeID {
		if cur.stop != nil {
			cur.stop()
		}
		delete(m.devs, id)
		err = m.save()
	}
	m.mu.Unlock()
	m.logf("device %s removed", id)
	m.devicesChanged()
	return err
}

func (m *Manager) devicesChanged() {
	if m.opts.OnDevicesChanged != nil {
		go m.opts.OnDevicesChanged()
	}
}

// trust is the attestation trust store: the DCL snapshot, a later download, and the SKIDs
// asked for and not found (so a commissioning that failed on one can refresh).
type trust struct {
	mu      sync.Mutex
	fixed   loomctl.TrustStore // tests
	base    cert.PAAStore
	extra   cert.PAAStore
	refresh time.Time // of extra
	missed  map[string]bool
	last    map[string]bool // what takeMissed last took
	asked   time.Time       // last DCL download attempt
	st      storage.Store
}

func newTrust(fixed loomctl.TrustStore, st storage.Store) *trust {
	t := &trust{fixed: fixed, st: st, missed: map[string]bool{}}
	if fixed != nil {
		return t
	}
	var err error
	if t.base, err = paa.Embedded(); err != nil {
		log.Printf("[Matter controller] DCL snapshot not loaded: %v", err)
		t.base = cert.PAAStore{}
	}
	if b, err := st.Get(keyPAAs); err == nil {
		var rec struct {
			At  time.Time `json:"at"`
			PEM string    `json:"pem"`
		}
		if json.Unmarshal(b, &rec) == nil {
			if s, _, err := paa.Parse([]byte(rec.PEM)); err == nil {
				t.extra, t.refresh = s, rec.At
			}
		}
	}
	return t
}

// PAA is controller.TrustStore; it runs on the library's loop and never waits.
func (t *trust) PAA(skid []byte) ([]byte, error) {
	if t.fixed != nil {
		return t.fixed.PAA(skid)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range []cert.PAAStore{t.base, t.extra} {
		if a, err := s.Lookup(skid); err == nil {
			return a.X509.Raw, nil
		}
	}
	if len(t.missed) < 64 {
		t.missed[string(skid)] = true
	}
	return nil, cert.ErrCANotFound
}

func (t *trust) count() (int, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(paa.Merge(t.base, t.extra))
	if t.refresh.IsZero() {
		return n, ""
	}
	return n, t.refresh.UTC().Format("2006-01-02")
}

// takeMissed reports whether a PAA was asked for and not found since the last call.
func (t *trust) takeMissed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(t.missed)
	t.last, t.missed = t.missed, map[string]bool{}
	return n > 0
}

// refreshFrom downloads the DCL's roots, at most every refreshEvery, and keeps them.
func (t *trust) refreshFrom(ctx context.Context, fetch func(context.Context) ([][]byte, error), now time.Time) (bool, error) {
	t.mu.Lock()
	if t.fixed != nil || (!t.asked.IsZero() && now.Sub(t.asked) < refreshEvery) {
		t.mu.Unlock()
		return false, nil
	}
	missed := t.last
	t.mu.Unlock()
	ders, err := fetch(ctx)
	if ctx.Err() == nil { // a fetch cut by the pairing's timeout may be tried again
		t.mu.Lock()
		t.asked = now
		t.mu.Unlock()
	}
	if err != nil {
		return false, err
	}
	b := paa.Bundle(ders, paa.DefaultBase, now.UTC().Format("2006-01-02"))
	s, _, err := paa.Parse(b)
	if err != nil {
		return false, err
	}
	rec, _ := json.Marshal(struct {
		At  time.Time `json:"at"`
		PEM string    `json:"pem"`
	}{now, string(b)})
	if err := t.st.Set(keyPAAs, rec); err != nil {
		return false, err
	}
	t.mu.Lock()
	t.extra, t.refresh = s, now
	t.mu.Unlock()
	for skid := range missed { // pair again only when the unknown PAA is known now
		if _, err := s.Lookup([]byte(skid)); err == nil {
			return true, nil
		}
	}
	return false, nil
}

func dclFetch(ctx context.Context) ([][]byte, error) {
	return paa.Fetch(ctx, &http.Client{Timeout: 30 * time.Second}, paa.DefaultBase)
}
