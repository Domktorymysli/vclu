package controller

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/Domktorymysli/vclu-loom/client"
	cc "github.com/Domktorymysli/vclu-loom/clusters/colorcontrol"
	"github.com/Domktorymysli/vclu-loom/clusters/descriptor"
	"github.com/Domktorymysli/vclu-loom/dm"
	"github.com/Domktorymysli/vclu-loom/im"
	"github.com/Domktorymysli/vclu-loom/tlv"
)

func decodeDeviceType(r *tlv.Reader) (uint32, error) {
	var s descriptor.DeviceTypeStruct
	if err := s.DecodeTLV(r); err != nil {
		return 0, err
	}
	return uint32(s.DeviceType), nil
}

// attr is an attribute a function reads.
type attr struct {
	cluster, id uint32
}

// attrsOf are the attributes a function is subscribed to.
func attrsOf(f Function) []attr {
	switch f.Kind {
	case KindSwitch, KindLight:
		return []attr{{clusterOnOff, 0}}
	case KindDimmer:
		return []attr{{clusterOnOff, 0}, {clusterLevel, 0}}
	case KindContact:
		return []attr{{clusterBoolean, 0}}
	case KindMotion:
		return []attr{{clusterOccupancy, 0}}
	case KindTemperature:
		return []attr{{clusterTemperature, 0}}
	case KindHumidity:
		return []attr{{clusterHumidity, 0}}
	case KindIlluminance:
		return []attr{{clusterIlluminance, 0}}
	case KindPower:
		return []attr{{clusterPowerMeas, 0x0008}} // ActivePower, mW
	case KindEnergy:
		return []attr{{clusterEnergyMeas, 0x0001}} // CumulativeEnergyImported, mWh
	}
	return nil
}

func subscribeRequest(rec Device) im.SubscribeRequest {
	// one path per attribute on every endpoint: devices promise only 3 paths a subscription
	paths := []im.AttributePath{client.Path(0, clusterOpCreds, 0x0003)} // CommissionedFabrics
	seen := map[attr]bool{}
	for _, f := range rec.Functions {
		for _, a := range attrsOf(f) {
			if !seen[a] {
				seen[a] = true
				paths = append(paths, im.AttributePath{Cluster: dm.Some(a.cluster), Attribute: dm.Some(a.id)})
			}
		}
	}
	return im.SubscribeRequest{MinIntervalFloor: 1, MaxIntervalCeiling: maxInterval,
		ReadRequest: im.ReadRequest{AttributeRequests: paths, FabricFiltered: true}}
}

// watch keeps the device subscribed and runs its commands in order; mu held.
func (m *Manager) watch(d *device) {
	ctx, cancel := context.WithCancel(m.ctx)
	d.stop = cancel
	id := d.rec.ID
	m.wg.Add(2)
	go func() {
		defer m.wg.Done()
		for {
			select {
			case f := <-d.cmds:
				f()
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		defer m.wg.Done()
		m.subscribe(ctx, id, d.rec)
	}()
}

// subscribe subscribes until ctx ends, starting again (with backoff) when the library gives up.
func (m *Manager) subscribe(ctx context.Context, id string, rec Device) {
	wait := m.opts.Retry
	for ctx.Err() == nil {
		ctl, err := m.controller()
		if err != nil {
			return
		}
		n, err := ctl.Node(rec.NodeID)
		if err != nil {
			return
		}
		lost := make(chan struct{}, 1)
		sctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
		sub, err := n.Subscribe(sctx, subscribeRequest(rec), client.SubscribeOptions{Resubscribe: true,
			OnReport:      func(r client.Report) { m.report(id, rec.NodeID, r) },
			OnEstablished: func(uint32, time.Duration) { m.setOnline(id, rec.NodeID, true) },
			OnError: func(err error, retryIn time.Duration) {
				m.setOnline(id, rec.NodeID, false)
				if retryIn < 0 {
					select {
					case lost <- struct{}{}:
					default:
					}
				}
			}})
		cancel()
		if err == nil {
			wait = m.opts.Retry
			m.setOnline(id, rec.NodeID, true)
			select {
			case <-ctx.Done():
				sub.Close()
				return
			case <-lost:
				sub.Close()
			}
		} else if ctx.Err() == nil {
			m.setOnline(id, rec.NodeID, false)
			m.logf("device %s: %v; again in %v", id, err, wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, retryMax)
	}
}

func (m *Manager) setOnline(id string, node uint64, on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devs[id]
	if !ok || d.rec.NodeID != node { // an old node's subscription after a pairing again
		return
	}
	if on {
		d.lastSeen = m.opts.Now()
	}
	if d.online == on {
		return
	}
	d.online = on
	m.emit(event{Type: "online", ID: id, Online: &on})
}

// report applies a subscription report: values to the functions, the fabric count.
func (m *Manager) report(id string, node uint64, r client.Report) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devs[id]
	if !ok || d.rec.NodeID != node {
		return
	}
	d.lastSeen = m.opts.Now()
	if !d.online {
		on := true
		d.online = true
		m.emit(event{Type: "online", ID: id, Online: &on})
	}
	for _, v := range r.Attributes {
		if v.Status != nil {
			continue
		}
		p := v.Path
		if p.Endpoint == 0 && p.Cluster == clusterOpCreds && p.Attribute == 0x0003 {
			if n, err := client.Decode(v, client.DecodeUint8); err == nil {
				d.fabrics = int(n)
			}
			continue
		}
		val, known := decodeValue(v)
		for _, f := range d.rec.Functions {
			if f.Endpoint != p.Endpoint || !uses(f, p.Cluster, p.Attribute) {
				continue
			}
			var out *float64
			switch f.Kind {
			case KindDimmer:
				if p.Cluster == clusterOnOff {
					d.onOff[f.Endpoint] = known && val != 0
				} else if known {
					d.level[f.Endpoint] = val
				}
				x := 0.0
				if d.onOff[f.Endpoint] {
					x = math.Round(math.Max(d.level[f.Endpoint], 1)/254*1000) / 1000
				}
				out = &x
			default:
				if known {
					x := convert(f.Kind, val)
					out = &x
				}
			}
			if !sameValue(d.values[f.Key], out) {
				d.values[f.Key] = out
				m.emit(event{Type: "state", ID: id, Key: f.Key, Value: out, Known: out != nil})
			}
		}
	}
}

func uses(f Function, cluster, id uint32) bool {
	for _, a := range attrsOf(f) {
		if a.cluster == cluster && a.id == id {
			return true
		}
	}
	return false
}

func sameValue(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// decodeValue reads a number from a value: a bool, an integer, a bitmap, or field 0 of a
// structure (an energy measurement); false for null or anything else.
func decodeValue(v client.AttributeValue) (float64, bool) {
	vals, err := tlv.Decode(v.Data)
	if err != nil || len(vals) != 1 {
		return 0, false
	}
	return number(vals[0])
}

func number(t tlv.Value) (float64, bool) {
	switch t.Kind {
	case tlv.KindBool:
		if t.Bool {
			return 1, true
		}
		return 0, true
	case tlv.KindInt:
		return float64(t.Int), true
	case tlv.KindUint:
		return float64(t.Uint), true
	case tlv.KindStruct:
		for _, c := range t.Children {
			if c.Tag == tlv.Context(0) {
				return number(c)
			}
		}
	}
	return 0, false
}

// convert turns a Matter value into vclu's: 1/0, °C, %, lx, W, kWh.
func convert(kind string, v float64) float64 {
	switch kind {
	case KindSwitch, KindLight, KindMotion:
		if kind == KindMotion {
			v = float64(int64(v) & 1) // Occupancy bit 0
		}
		if v != 0 {
			return 1
		}
		return 0
	case KindContact:
		if v != 0 { // StateValue true: in contact, closed
			return 0
		}
		return 1
	case KindTemperature, KindHumidity:
		return v / 100
	case KindIlluminance:
		if v <= 0 {
			return 0
		}
		return math.Round(math.Pow(10, (v-1)/10000)*10) / 10
	case KindPower:
		return math.Round(v) / 1000
	case KindEnergy:
		return math.Round(v/1000) / 1000
	}
	return v
}

// Command operations from Lua.
const (
	OpOn    = "on"
	OpOff   = "off"
	OpLevel = "level" // 0..1
	OpHS    = "hs"    // hue 0..360, saturation 0..1
	OpCT    = "ct"    // colour temperature, kelvin
)

// Command queues a command for a device's function; the result comes as an event (a failed
// one makes Lua show the device's last reported state again). It never waits for the device.
func (m *Manager) Command(id, key, op string, args ...float64) error {
	m.mu.Lock()
	d, ok := m.devs[id]
	var fn *Function
	if ok {
		for i := range d.rec.Functions {
			if d.rec.Functions[i].Key == key {
				fn = &d.rec.Functions[i]
			}
		}
	}
	m.mu.Unlock()
	if fn == nil {
		return ErrUnknownDevice
	}
	if err := checkOp(*fn, op, args); err != nil {
		return err
	}
	f := *fn
	node := d.rec.NodeID
	run := func() {
		ctx, cancel := context.WithTimeout(m.ctx, commandTimeout)
		defer cancel()
		err := m.run(ctx, node, f, op, args)
		ok := err == nil
		ev := event{Type: "result", ID: id, Key: key, Op: op, OK: &ok}
		if err != nil {
			ev.Error = "failed"
			if errors.Is(err, context.DeadlineExceeded) {
				ev.Error = CodeTimeout
			}
			m.logf("device %s %s: %v", id, op, err)
		}
		m.mu.Lock()
		m.emit(ev)
		m.mu.Unlock()
	}
	select {
	case d.cmds <- run:
		return nil
	default:
		return codeErr(CodeBusy, errors.New("too many commands waiting"))
	}
}

func checkOp(f Function, op string, args []float64) error {
	bad := errors.New("matter controller: command not for this function")
	finite := func(n int) bool {
		if len(args) < n {
			return false
		}
		for _, a := range args[:n] {
			if math.IsNaN(a) || math.IsInf(a, 0) {
				return false
			}
		}
		return true
	}
	switch op {
	case OpOn, OpOff:
		if f.Kind == KindSwitch || f.Kind == KindLight || f.Kind == KindDimmer {
			return nil
		}
	case OpLevel:
		if f.Kind == KindDimmer && finite(1) {
			return nil
		}
	case OpHS, OpCT:
		if f.Kind == KindDimmer && f.Color && finite(map[string]int{OpHS: 2, OpCT: 1}[op]) {
			return nil
		}
	}
	return bad
}

func (m *Manager) run(ctx context.Context, node uint64, f Function, op string, args []float64) error {
	ctl, err := m.controller()
	if err != nil {
		return err
	}
	n, err := ctl.Node(node)
	if err != nil {
		return err
	}
	ep := f.Endpoint
	switch op {
	case OpOn:
		return n.On(ctx, ep)
	case OpOff:
		return n.Off(ctx, ep)
	case OpLevel:
		l := math.Max(0, math.Min(1, args[0]))
		if l == 0 {
			return n.Off(ctx, ep)
		}
		return n.MoveToLevel(ctx, ep, uint8(math.Max(1, math.Round(l*254))), dm.NonNull[uint16](0), true)
	case OpHS:
		hue := math.Mod(math.Max(0, args[0]), 360)
		sat := math.Max(0, math.Min(1, args[1]))
		_, err := n.Invoke(ctx, client.Command{Endpoint: ep, Cluster: clusterColor, Command: uint32(cc.CommandMoveToHueAndSaturation),
			Fields: &cc.MoveToHueAndSaturationRequest{Hue: uint8(math.Round(hue / 360 * 254)), Saturation: uint8(math.Round(sat * 254))}})
		return err
	case OpCT:
		k := math.Max(1000, math.Min(10000, args[0]))
		_, err := n.Invoke(ctx, client.Command{Endpoint: ep, Cluster: clusterColor, Command: uint32(cc.CommandMoveToColorTemperature),
			Fields: &cc.MoveToColorTemperatureRequest{ColorTemperatureMireds: uint16(math.Round(1e6 / k))}})
		return err
	}
	return errors.New("unknown command")
}

// event goes to Lua (PollEvent) as JSON.
type event struct {
	Type   string   `json:"type"` // state, online, result, meta
	ID     string   `json:"id"`
	Key    string   `json:"key,omitempty"`
	Value  *float64 `json:"value,omitempty"`
	Known  bool     `json:"known,omitempty"` // state: false is unknown (value nil)
	Online *bool    `json:"online,omitempty"`
	Op     string   `json:"op,omitempty"`
	OK     *bool    `json:"ok,omitempty"`
	Error  string   `json:"error,omitempty"`
	Name   string   `json:"name,omitempty"`
	Area   *string  `json:"area,omitempty"`
}

// emit queues an event for Lua, dropping the oldest past maxEvents; mu held.
func (m *Manager) emit(e event) {
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	if len(m.events) >= maxEvents {
		m.events = m.events[1:]
		m.dropped++
	}
	m.events = append(m.events, string(b))
}

// PollEvent returns the next event for Lua; false when there is none. Called on the Lua loop.
func (m *Manager) PollEvent() (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.events) == 0 {
		return "", false
	}
	e := m.events[0]
	m.events = m.events[1:]
	if len(m.events) == 0 {
		m.events = nil
	}
	return e, true
}

// luaFunction is a function as Lua makes an object of it.
type luaFunction struct {
	Function
	Path  string   `json:"path"`
	Value *float64 `json:"value"`
}

type luaDevice struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Area      string        `json:"area,omitempty"`
	Vendor    string        `json:"vendor,omitempty"`
	Product   string        `json:"product,omitempty"`
	Online    bool          `json:"online"`
	Functions []luaFunction `json:"functions"`
}

// LuaDevices is the device list for Lua (MatterDevices.setup), JSON. Called on the Lua loop.
func (m *Manager) LuaDevices() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]luaDevice, 0, len(m.devs))
	for _, d := range m.devs {
		ld := luaDevice{ID: d.rec.ID, Name: d.rec.Name, Area: d.rec.Area, Vendor: d.rec.VendorName, Product: d.rec.ProductName,
			Online: d.online, Functions: []luaFunction{}}
		for _, f := range d.rec.Functions {
			ld.Functions = append(ld.Functions, luaFunction{Function: f, Path: f.Path(d.rec.ID), Value: d.values[f.Key]})
		}
		out = append(out, ld)
	}
	b, _ := json.Marshal(out)
	return string(b)
}
