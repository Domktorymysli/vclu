// Package zwave drives Z-Wave networks through Silicon Labs Serial API controllers.
// Manager is the Go side of ZWave.lua: Open and Call return at once, the work runs on the
// network's own goroutines and its outcome comes back as JSON events (PollEvent).
package zwave

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
)

// Options tune a Manager; zero values take the defaults.
type Options struct {
	// Dial opens the controller; default: serial port or raw TCP.
	Dial func(ctx context.Context, kind, addr string) (io.ReadWriteCloser, error)
	// Serial is the frame layer's timing.
	Serial serialapi.Config
	// ReportTimeout bounds the wait for a node's answer to a Get.
	ReportTimeout time.Duration
	// Reconnect is the first pause after a lost controller; it doubles up to a minute.
	Reconnect time.Duration
	// DSKTimeout bounds the wait for the user's S2 PIN (TAI2, 240 s).
	DSKTimeout time.Duration
	// S2Timeout bounds each step of S2 bootstrapping (TA1-TA5, 10 s).
	S2Timeout time.Duration
	// S2Verify is how long an S2 command is kept for one resend after a Nonce Report SOS
	// says the node could not decrypt it (500 ms). Sending never waits for it.
	S2Verify time.Duration
	Logf     func(format string, args ...any)
}

const maxEvents = 4096

// Manager owns the open networks; it outlives Lua engine reloads.
type Manager struct {
	store *Store
	opts  Options

	mu   sync.Mutex
	nets map[string]*network

	evMu    sync.Mutex
	events  [][]byte
	dropped uint64
}

// NewManager keeps network state in dir.
func NewManager(dir string, opts Options) *Manager {
	if opts.Dial == nil {
		opts.Dial = dial
	}
	if opts.Serial.AckTimeout == 0 {
		opts.Serial = serialapi.DefaultConfig()
	}
	if opts.ReportTimeout == 0 {
		opts.ReportTimeout = 5 * time.Second
	}
	if opts.Reconnect == 0 {
		opts.Reconnect = 2 * time.Second
	}
	if opts.DSKTimeout == 0 {
		opts.DSKTimeout = 240 * time.Second
	}
	if opts.S2Timeout == 0 {
		opts.S2Timeout = 10 * time.Second
	}
	if opts.S2Verify == 0 {
		opts.S2Verify = 500 * time.Millisecond
	}
	if opts.Logf == nil {
		opts.Logf = log.Printf
	}
	if opts.Serial.Logf == nil {
		opts.Serial.Logf = opts.Logf
	}
	return &Manager{store: NewStore(dir), opts: opts, nets: map[string]*network{}}
}

func dial(ctx context.Context, kind, addr string) (io.ReadWriteCloser, error) {
	switch kind {
	case "serial":
		return serialapi.OpenSerial(addr)
	case "tcp":
		return serialapi.DialTCP(ctx, addr)
	}
	return nil, fmt.Errorf("zwave: unknown transport %q", kind)
}

var regions = map[string]byte{
	"eu": serialapi.RegionEU, "eu_lr": serialapi.RegionEULR, "us": serialapi.RegionUS,
	"us_lr": serialapi.RegionUSLR, "anz": serialapi.RegionANZ, "hk": serialapi.RegionHK,
	"india": serialapi.RegionIN, "israel": serialapi.RegionIL, "russia": serialapi.RegionRU,
	"china": serialapi.RegionCN, "japan": serialapi.RegionJP, "korea": serialapi.RegionKR,
}

// Open starts the network, or keeps it when nothing changed; a new address or region reconnects.
func (m *Manager) Open(name, kind, addr, region string) error {
	if _, ok := regions[region]; !ok {
		return fmt.Errorf("zwave: unknown region %q", region)
	}
	if kind != "serial" && kind != "tcp" {
		return fmt.Errorf("zwave: unknown transport %q", kind)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if n := m.nets[name]; n != nil {
		if n.kind == kind && n.addr == addr && n.region == region {
			return nil
		}
		n.stop()
	}
	n := newNetwork(m, name, kind, addr, region)
	m.nets[name] = n
	n.start()
	return nil
}

// Call queues an operation from Lua; req names its result event ("" = no result wanted).
func (m *Manager) Call(name, op string, args []byte, req string) error {
	m.mu.Lock()
	n := m.nets[name]
	m.mu.Unlock()
	if n == nil {
		return fmt.Errorf("zwave: network %q is not open", name)
	}
	return n.call(op, args, req)
}

// PollEvent returns the next event, or nil.
func (m *Manager) PollEvent() []byte {
	m.evMu.Lock()
	defer m.evMu.Unlock()
	if len(m.events) == 0 {
		return nil
	}
	ev := m.events[0]
	m.events = m.events[1:]
	return ev
}

// Close stops every network.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, n := range m.nets {
		n.stop()
		delete(m.nets, name)
	}
}

func (m *Manager) emit(net, typ string, fields map[string]any) {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["net"] = net
	fields["type"] = typ
	b, err := json.Marshal(fields)
	if err != nil {
		m.opts.Logf("[ZWAVE] event %s: %v", typ, err)
		return
	}
	m.evMu.Lock()
	defer m.evMu.Unlock()
	if len(m.events) >= maxEvents {
		m.events = m.events[1:]
		m.dropped++
		if m.dropped%100 == 1 {
			m.opts.Logf("[ZWAVE] event queue full, %d events dropped", m.dropped)
		}
	}
	m.events = append(m.events, b)
}
