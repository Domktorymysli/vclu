package matter

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/Domktorymysli/vclu-loom/node"
	"github.com/Domktorymysli/vclu-loom/session"

	"github.com/Domktorymysli/vclu/pkg/stats"
)

// ErrNotRunning: the bridge is off (or stopping).
var ErrNotRunning = errors.New("the Matter bridge is not running")

// Status is what the panel, MCP and Lua show; never a key or the passcode.
type Status struct {
	Enabled    bool      `json:"enabled"`
	Running    bool      `json:"running"`
	Name       string    `json:"name"`
	Port       int       `json:"port"`
	Devices    int       `json:"devices"`
	Fabrics    int       `json:"fabrics"`
	WindowOpen bool      `json:"windowOpen"`
	WindowEnds time.Time `json:"windowEnds,omitzero"`
	Error      string    `json:"error,omitempty"`
	// KeptOff: Matter.bridge() in code asks for the bridge, but it was switched off on the panel.
	KeptOff bool `json:"keptOff,omitempty"`
	// Sessions: established CASE sessions of the ecosystems' controllers.
	Sessions int `json:"sessions"`
	// Commands from the ecosystems since vclu started; Failures: refused, failed or timed out.
	Commands    int64 `json:"commands"`
	Failures    int64 `json:"failures"`
	LastCommand int64 `json:"lastCommand,omitempty"` // unix seconds
}

// Snapshot is the status as /api/stats, /metrics and the dashboard metrics show it.
func (st Status) Snapshot() stats.MatterSnapshot {
	return stats.MatterSnapshot{Running: st.Running, Devices: st.Devices, Fabrics: st.Fabrics, Sessions: st.Sessions,
		Commands: st.Commands, Failures: st.Failures}
}

// Pairing holds the codes of the bridge's commissioning window.
type Pairing struct {
	QR         string    `json:"qr"`
	Manual     string    `json:"manual"`
	WindowOpen bool      `json:"windowOpen"`
	WindowEnds time.Time `json:"windowEnds,omitzero"`
}

// Fabric is a paired ecosystem.
type Fabric struct {
	Index    uint8     `json:"index"`
	Name     string    `json:"name"` // the controller's label, or its vendor's name
	VendorID uint16    `json:"vendorId"`
	Added    time.Time `json:"added,omitzero"` // first seen by this vclu
}

// Device is an exposed object as the Matter page lists it.
type Device struct {
	Path       string   `json:"path"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`                 // vclu type
	MatterType string   `json:"matterType,omitempty"` // empty: no Matter device for the type
	Endpoint   uint16   `json:"endpoint,omitempty"`
	Value      *float64 `json:"value,omitempty"`
	Reachable  bool     `json:"reachable"`
	Excluded   bool     `json:"excluded"`
	Hidden     bool     `json:"hidden,omitempty"` // hidden by the Matter access profile
	Readonly   bool     `json:"readonly,omitempty"`
	ReadonlyBy string   `json:"readonlyBy,omitempty"` // "code" (expose), "satel" or "profile"
}

// with runs f on the running bridge, holding it against Stop.
func (s *Server) with(f func(r *running) error) error {
	s.use.RLock()
	defer s.use.RUnlock()
	if s.run == nil {
		return ErrNotRunning
	}
	return f(s.run)
}

// withTry is with for the Lua loop: it never waits for a Stop (which may wait for Lua).
func (s *Server) withTry(f func(r *running) error) error {
	if !s.use.TryRLock() {
		return ErrNotRunning
	}
	defer s.use.RUnlock()
	if s.run == nil {
		return ErrNotRunning
	}
	return f(s.run)
}

func (s *Server) status(with func(func(*running) error) error) Status {
	cfg := s.Config()
	st := Status{Enabled: cfg.Enabled, Name: cfg.Name, Port: cfg.Port}
	s.mu.Lock()
	st.KeptOff = cfg.PanelOff && s.code != ""
	s.mu.Unlock()
	_ = with(func(r *running) error {
		st.Running = true
		st.Name, st.Port = r.cfg.Name, r.cfg.Port
		r.mu.Lock()
		st.Devices = len(r.devices)
		r.mu.Unlock()
		_ = r.n.Do(func() error {
			st.Fabrics = r.n.Fabrics().Len()
			st.Sessions = caseSessions(r.n.Sessions())
			return nil
		})
		st.WindowOpen, st.WindowEnds = r.window()
		return nil
	})
	s.mu.Lock()
	st.Error = s.lastErr
	s.mu.Unlock()
	st.Commands, st.Failures, st.LastCommand = s.commands.Load(), s.failures.Load(), s.lastCommand.Load()
	return st
}

// caseSessions counts the established CASE sessions; on the node loop. The manager lists none,
// so every session ID is looked up (65535 map reads).
func caseSessions(m *session.Manager) int {
	n := 0
	for id := 1; id <= 0xFFFF; id++ {
		if sc := m.Find(uint16(id)); sc != nil && sc.Kind() == session.CASE && sc.Active() {
			n++
		}
	}
	return n
}

// Status reports the bridge.
func (s *Server) Status() Status { return s.status(s.with) }

// window reports whether the commissioning window is open and, when vclu opened it, until when.
func (r *running) window() (bool, time.Time) {
	open := r.n.WindowOpen()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !open || time.Now().After(r.windowEnds) {
		return open, time.Time{}
	}
	return open, r.windowEnds
}

func (s *Server) pairing(with func(func(*running) error) error) (Pairing, error) {
	var p Pairing
	err := with(func(r *running) error {
		var err error
		if p.QR, p.Manual, err = r.setup.codes(); err != nil {
			return err
		}
		p.WindowOpen, p.WindowEnds = r.window()
		return nil
	})
	return p, err
}

// Pairing returns the QR and manual codes; they pair only while the window is open.
func (s *Server) Pairing() (Pairing, error) { return s.pairing(s.with) }

// OpenWindow opens the commissioning window for WindowTimeout, to add another ecosystem.
func (s *Server) OpenWindow() error {
	return s.with(func(r *running) error {
		err := r.n.OpenCommissioningWindow(WindowTimeout)
		if errors.Is(err, node.ErrWindowOpen) {
			err = nil
		}
		if err == nil {
			r.mu.Lock()
			r.windowEnds = time.Now().Add(WindowTimeout)
			r.mu.Unlock()
		}
		return err
	})
}

// keyFabricsAdded stores when vclu first saw each fabric (the library keeps no date).
const keyFabricsAdded = "vclu.fabrics-added"

func (s *Server) fabrics(with func(func(*running) error) error) ([]Fabric, error) {
	var out []Fabric
	err := with(func(r *running) error {
		added := map[string]int64{}
		if b, err := r.store.Get(keyFabricsAdded); err == nil {
			_ = json.Unmarshal(b, &added)
		}
		now, changed := time.Now().Unix(), false
		keep := map[string]int64{}
		err := r.n.Do(func() error {
			for _, f := range r.n.Fabrics().All() {
				if f == r.n.Fabrics().Pending() {
					continue
				}
				id := strconv.FormatUint(f.CompressedID(), 16) + "-" + strconv.FormatUint(f.NodeID(), 16)
				t, ok := added[id]
				if !ok {
					t, changed = now, true
				}
				keep[id] = t
				out = append(out, Fabric{Index: f.Index(), Name: fabricName(f.Label(), f.VendorID()), VendorID: f.VendorID(),
					Added: time.Unix(t, 0)})
			}
			return nil
		})
		if err != nil {
			return err
		}
		if changed || len(keep) != len(added) {
			if b, err := json.Marshal(keep); err == nil {
				_ = r.store.Set(keyFabricsAdded, b)
			}
		}
		return nil
	})
	slices.SortFunc(out, func(a, b Fabric) int { return int(a.Index) - int(b.Index) })
	return out, err
}

// Fabrics lists the paired ecosystems.
func (s *Server) Fabrics() ([]Fabric, error) { return s.fabrics(s.with) }

// vendors are the controller vendor IDs of the common ecosystems (CSA DCL).
var vendors = map[uint16]string{
	0x1349: "Apple Home",
	0x6006: "Google Home",
	0x1217: "Amazon Alexa",
	0x110A: "SmartThings",
	0x134B: "Home Assistant",
	0xFFF1: "test controller",
}

func fabricName(label string, vendor uint16) string {
	if label != "" {
		return label
	}
	if n, ok := vendors[vendor]; ok {
		return n
	}
	return fmt.Sprintf("0x%04X", vendor)
}

// RemoveFabric removes a paired ecosystem: its keys, access and sessions go; the others stay.
func (s *Server) RemoveFabric(index uint8) error {
	return s.with(func(r *running) error {
		return r.n.Do(func() error {
			if r.n.Fabrics().Get(index) == nil || r.n.Fabrics().Get(index) == r.n.Fabrics().Pending() {
				return fmt.Errorf("no paired ecosystem %d", index)
			}
			err := r.n.RemoveFabric(index) // on the loop: runs here
			if err == nil {
				logf("ecosystem %d removed from the panel", index)
			}
			return err
		})
	})
}

// Devices lists the exposed objects: on the bridge, left out, or without a Matter type.
func (s *Server) Devices() ([]Device, error) {
	objs, err := s.fetchExposed()
	if err != nil {
		return nil, err
	}
	excluded := map[string]bool{}
	for _, p := range s.Config().Excluded {
		excluded[p] = true
	}
	type shown struct {
		ep    uint16
		kind  kind
		last  float64
		known bool
	}
	var on map[string]shown
	_ = s.with(func(r *running) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		on = make(map[string]shown, len(r.devices))
		for p, d := range r.devices {
			on[p] = shown{d.ep, d.kind, d.last, d.known}
		}
		return nil
	})
	out := make([]Device, 0, len(objs))
	for _, o := range objs {
		d := Device{Path: o.Path, Name: o.displayName(), Type: o.Type, MatterType: string(kindOf(o)),
			Excluded: excluded[o.Path], Hidden: o.hidden(), Readonly: o.readonly(), ReadonlyBy: o.readonlyBy()}
		if b, ok := on[o.Path]; ok {
			d.Endpoint, d.Reachable = b.ep, true
			if b.known {
				v := b.last
				d.Value = &v
				d.Reachable = !(b.kind == kindPlug && v < 0)
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// LuaStatus, LuaPairing and LuaFabrics are Status, Pairing and Fabrics for the Lua loop, as JSON.
func (s *Server) LuaStatus() string {
	b, _ := json.Marshal(s.status(s.withTry))
	return string(b)
}

func (s *Server) LuaPairing() (string, error) {
	p, err := s.pairing(s.withTry)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(p)
	return string(b), err
}

func (s *Server) LuaFabrics() (string, error) {
	f, err := s.fabrics(s.withTry)
	if err != nil && !errors.Is(err, ErrNotRunning) {
		return "", err
	}
	if f == nil {
		f = []Fabric{}
	}
	b, err := json.Marshal(f)
	return string(b), err
}
