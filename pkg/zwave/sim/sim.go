// Package sim is a fake 800-series Z-Wave controller speaking the stick side of the
// Serial API, with scripted nodes, for tests of the layers above serialapi.
package sim

import (
	"io"
	"log"
	"slices"
	"sort"
	"sync"
	"time"

	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
)

// ControllerID is the node id of the simulated controller.
const ControllerID = 1

// Payload limits the simulator reports and enforces when Config leaves them zero.
const (
	DefaultMaxPayload   = 46
	DefaultMaxLRPayload = 150
)

// NodeInfo is what a node announces in its node information frame.
type NodeInfo struct {
	Basic, Generic, Specific byte
	CommandClasses           []byte
	Listening                bool
}

// Node is a scripted Z-Wave node: Handle gets the raw command (CC, command, payload)
// and returns the commands it answers with.
type Node interface {
	NIF() NodeInfo
	Handle(cmd []byte) (replies [][]byte)
}

// Sleeper is a node that only receives frames while awake.
type Sleeper interface {
	Asleep() bool
}

// Waker is a battery node that can be woken up; WakeUp returns its notification.
type Waker interface {
	WakeUp() []byte
}

// Config describes the simulated controller.
type Config struct {
	HomeID         uint32
	Region         byte // initial RF region
	ManufacturerID uint16
	ProductType    uint16
	ProductID      uint16
	// MaxPayload and MaxLRPayload bound a SendData command (Serial API Setup reports them).
	MaxPayload, MaxLRPayload int
	Logf                     func(format string, args ...any)
}

// Sim is the fake controller. Create it with New over one end of a net.Pipe.
type Sim struct {
	rw  io.ReadWriteCloser
	cfg Config

	mu       sync.Mutex
	region   byte
	idType   sa.NodeIDType
	nodes    map[uint16]Node
	absent   map[uint16]bool
	nakNext  int
	dropNext int
	canNext  int
	holdCb   bool
	muted    map[uint16][]byte
	received []sa.Frame

	adding     bool
	addCb      byte
	addLR      bool
	inclQueue  []Node
	lastAdded  uint16
	removing   bool
	remCb      byte
	exclQueue  []uint16
	lastRemove uint16

	outMu  sync.Mutex
	outCnd *sync.Cond
	out    [][]byte
	closed bool
	done   chan struct{}
}

// New starts the simulator on rw.
func New(rw io.ReadWriteCloser, cfg Config) *Sim {
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	if cfg.MaxPayload == 0 {
		cfg.MaxPayload = DefaultMaxPayload
	}
	if cfg.MaxLRPayload == 0 {
		cfg.MaxLRPayload = DefaultMaxLRPayload
	}
	s := &Sim{
		rw:     rw,
		cfg:    cfg,
		region: cfg.Region,
		idType: sa.NodeID8,
		nodes:  map[uint16]Node{},
		absent: map[uint16]bool{},
		done:   make(chan struct{}),
	}
	s.outCnd = sync.NewCond(&s.outMu)
	go s.writeLoop()
	go s.readLoop()
	return s
}

// Close stops the simulator and closes its end of the link.
func (s *Sim) Close() error {
	s.outMu.Lock()
	s.closed = true
	s.outCnd.Broadcast()
	s.outMu.Unlock()
	err := s.rw.Close()
	<-s.done
	return err
}

// AddNode puts an already included node into the network.
func (s *Sim) AddNode(id uint16, n Node) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodes[id] = n
}

// Node returns the node with id, or nil.
func (s *Sim) Node(id uint16) Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nodes[id]
}

// NodeIDs lists the included nodes (without the controller).
func (s *Sim) NodeIDs() []uint16 {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]uint16, 0, len(s.nodes))
	for id := range s.nodes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// SetAbsent makes a node stop answering (dead or out of range).
func (s *Sim) SetAbsent(id uint16, absent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.absent[id] = absent
}

// Region returns the RF region the host last set.
func (s *Sim) Region() byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.region
}

// NodeIDType returns the node id width the host last set.
func (s *Sim) NodeIDType() sa.NodeIDType {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.idType
}

// Received returns the host's data frames accepted so far.
func (s *Sim) Received() []sa.Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sa.Frame(nil), s.received...)
}

// NAKNext answers the next n host data frames with NAK instead of processing them.
func (s *Sim) NAKNext(n int) { s.mu.Lock(); s.nakNext += n; s.mu.Unlock() }

// CANNext answers the next n host data frames with CAN.
func (s *Sim) CANNext(n int) { s.mu.Lock(); s.canNext += n; s.mu.Unlock() }

// DropNext ignores the next n host data frames (no ACK, as if lost).
func (s *Sim) DropNext(n int) { s.mu.Lock(); s.dropNext += n; s.mu.Unlock() }

// Mute makes plain node id take commands of class cc without ever answering them.
func (s *Sim) Mute(id uint16, cc byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.muted == nil {
		s.muted = map[uint16][]byte{}
	}
	s.muted[id] = append(s.muted[id], cc)
}

// HoldCallbacks makes SendData answer its response but never its callback, as a stick
// busy with a slow transmission; the held frames are not delivered.
func (s *Sim) HoldCallbacks(on bool) { s.mu.Lock(); s.holdCb = on; s.mu.Unlock() }

// InjectGarbage writes raw bytes to the host.
func (s *Sim) InjectGarbage(b []byte) { s.send(append([]byte(nil), b...)) }

// Inject sends an unsolicited command from node id to the host.
func (s *Sim) Inject(id uint16, cmd []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fromNode(id, cmd)
}

// InjectRaw sends a frame from node id to the host without S2 encapsulation: a plain
// frame from a secure node, or a replayed or forged one.
func (s *Sim) InjectRaw(id uint16, frame []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deliver(id, frame)
}

// InjectRx sends a plain frame from node id with the receive status rx (broadcast, multicast).
func (s *Sim) InjectRx(id uint16, rx byte, frame []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.req(sa.FuncApplicationCommandHandler, sa.EncodeAppCommand(sa.AppCommand{RxStatus: rx,
		Source: id, Command: frame, RSSI: -60, HasRSSI: true}, s.idType))
}

// WakeUp wakes a battery node; its Wake Up Notification goes to the host.
func (s *Sim) WakeUp(id uint16) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.nodes[id].(Waker)
	if !ok {
		return false
	}
	s.fromNode(id, w.WakeUp())
	return true
}

// Restart emits SerialAPIStarted, as after power-up or soft reset; node ids are 8-bit again.
func (s *Sim) Restart() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started()
}

// QueueInclusion queues a node that will join at the next (or current) AddNodeToNetwork.
func (s *Sim) QueueInclusion(n Node) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inclQueue = append(s.inclQueue, n)
	s.tryInclude()
}

// QueueExclusion queues a node that will leave at the next (or current) RemoveNodeFromNetwork.
func (s *Sim) QueueExclusion(id uint16) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exclQueue = append(s.exclQueue, id)
	s.tryExclude()
}

func (s *Sim) send(b []byte) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if s.closed {
		return
	}
	s.out = append(s.out, b)
	s.outCnd.Signal()
}

func (s *Sim) sendFrame(t sa.FrameType, fn byte, payload []byte) {
	raw, err := sa.Frame{Type: t, Func: fn, Payload: payload}.Encode()
	if err != nil {
		s.cfg.Logf("[ZWAVE-SIM] encode 0x%02x: %v", fn, err)
		return
	}
	s.send(raw)
}

func (s *Sim) res(fn byte, payload ...byte) { s.sendFrame(sa.TypeResponse, fn, payload) }
func (s *Sim) req(fn byte, payload []byte)  { s.sendFrame(sa.TypeRequest, fn, payload) }

func (s *Sim) writeLoop() {
	for {
		s.outMu.Lock()
		for len(s.out) == 0 && !s.closed {
			s.outCnd.Wait()
		}
		if s.closed {
			s.outMu.Unlock()
			return
		}
		b := s.out[0]
		s.out = s.out[1:]
		s.outMu.Unlock()
		if _, err := s.rw.Write(b); err != nil {
			return
		}
	}
}

func (s *Sim) readLoop() {
	defer close(s.done)
	var p sa.Parser
	buf := make([]byte, 512)
	for {
		n, err := s.rw.Read(buf)
		if n > 0 {
			p.Feed(time.Now(), buf[:n])
			for {
				ev, ok := p.Next()
				if !ok {
					break
				}
				switch ev.Kind {
				case sa.EventBadFrame:
					s.send([]byte{sa.NAK})
				case sa.EventFrame:
					s.onFrame(ev.Frame)
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *Sim) onFrame(f sa.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.dropNext > 0:
		s.dropNext--
		return
	case s.nakNext > 0:
		s.nakNext--
		s.send([]byte{sa.NAK})
		return
	case s.canNext > 0:
		s.canNext--
		s.send([]byte{sa.CAN})
		return
	}
	s.send([]byte{sa.ACK})
	if f.Type != sa.TypeRequest {
		return
	}
	s.received = append(s.received, f)
	s.handle(f)
}

var supportedFuncs = []byte{
	sa.FuncGetInitData, sa.FuncGetControllerCapabilities, sa.FuncGetCapabilities,
	sa.FuncSoftReset, sa.FuncGetProtocolVersion, sa.FuncSerialAPISetup, sa.FuncSendData,
	sa.FuncGetVersion, sa.FuncMemoryGetID, sa.FuncGetNodeProtocolInfo, sa.FuncSetDefault,
	sa.FuncAddNodeToNetwork, sa.FuncRemoveNodeFromNetwork, sa.FuncRequestNodeInfo,
	sa.FuncRemoveFailedNode, sa.FuncIsFailedNode, sa.FuncGetLongRangeNodes,
}

var supportedSetup = []byte{
	sa.SetupGetSupported, sa.SetupGetRFRegion, sa.SetupSetRFRegion, sa.SetupSetNodeIDType,
	sa.SetupGetMaxPayloadSize, sa.SetupGetLRMaxPayloadSize,
}

// handle answers one host request; s.mu is held.
func (s *Sim) handle(f sa.Frame) {
	p := f.Payload
	switch f.Func {
	case sa.FuncGetCapabilities:
		c := sa.Capabilities{AppVersion: 7, AppRevision: 22, ManufacturerID: s.cfg.ManufacturerID,
			ProductType: s.cfg.ProductType, ProductID: s.cfg.ProductID}
		for _, fn := range supportedFuncs {
			c.SetSupported(fn)
		}
		s.res(f.Func, sa.EncodeCapabilities(c)...)
	case sa.FuncGetInitData:
		ids := []uint16{ControllerID}
		for id := range s.nodes {
			if id < 256 {
				ids = append(ids, id)
			}
		}
		s.res(f.Func, sa.EncodeInitData(sa.InitData{APIVersion: 9, Capabilities: sa.InitSIS,
			Nodes: ids, ChipType: 0x08, ChipVersion: 0x00})...)
	case sa.FuncGetControllerCapabilities:
		s.res(f.Func, sa.CtrlSISPresent|sa.CtrlWasPrimary|sa.CtrlSUC)
	case sa.FuncMemoryGetID:
		s.res(f.Func, sa.EncodeMemoryID(s.cfg.HomeID, ControllerID, s.idType)...)
	case sa.FuncGetVersion:
		s.res(f.Func, sa.EncodeVersion("Z-Wave 7.22", 0x07)...)
	case sa.FuncGetProtocolVersion:
		s.res(f.Func, 0x00, 7, 22, 1, 0x01, 0x23)
	case sa.FuncSerialAPISetup:
		s.setup(p)
	case sa.FuncGetLongRangeNodes:
		var seg byte
		if len(p) > 0 {
			seg = p[0]
		}
		var ids []uint16
		for id := range s.nodes {
			if id >= 256 {
				ids = append(ids, id)
			}
		}
		s.res(f.Func, sa.EncodeLongRangeNodes(false, seg, ids)...)
	case sa.FuncGetNodeProtocolInfo:
		id, _, err := sa.ReadNodeID(p, s.idType)
		var info sa.NodeProtocolInfo
		if n := s.nodes[id]; err == nil && n != nil {
			nif := n.NIF()
			info = sa.NodeProtocolInfo{Capability: 0x40 | 0x10 | 0x08, Basic: nif.Basic,
				Generic: nif.Generic, Specific: nif.Specific, Properties: 0x01}
			if nif.Listening {
				info.Capability |= 0x80
			}
		} else if id == ControllerID {
			info = sa.NodeProtocolInfo{Capability: 0xD8, Security: 0x02, Basic: 0x02, Generic: 0x02, Specific: 0x07}
		}
		s.res(f.Func, sa.EncodeNodeProtocolInfo(info)...)
	case sa.FuncSendData:
		s.sendData(p)
	case sa.FuncRequestNodeInfo:
		id, _, err := sa.ReadNodeID(p, s.idType)
		if err != nil {
			s.res(f.Func, 0)
			return
		}
		s.res(f.Func, 1)
		n := s.nodes[id]
		if n == nil || !s.reachable(id) {
			s.req(sa.FuncApplicationUpdate, sa.EncodeAppUpdate(sa.AppUpdate{Status: sa.UpdateNodeInfoReqFail}, s.idType))
			return
		}
		s.req(sa.FuncApplicationUpdate, sa.EncodeAppUpdate(sa.AppUpdate{Status: sa.UpdateNodeInfoReceived,
			NodeID: id, Info: nifToInfo(n.NIF())}, s.idType))
	case sa.FuncIsFailedNode:
		id, _, _ := sa.ReadNodeID(p, s.idType)
		var failed byte
		if s.nodes[id] != nil && s.absent[id] {
			failed = 1
		}
		s.res(f.Func, failed)
	case sa.FuncRemoveFailedNode:
		id, n, err := sa.ReadNodeID(p, s.idType)
		if err != nil || len(p) <= n || s.nodes[id] == nil {
			s.res(f.Func, sa.RemoveFailedNotFound)
			return
		}
		cb := p[n]
		s.res(f.Func, sa.RemoveFailedStarted)
		status := byte(sa.RemoveFailedNodeOK)
		if s.absent[id] {
			delete(s.nodes, id)
			delete(s.absent, id)
			status = sa.RemoveFailedNodeRemoved
		}
		s.req(f.Func, []byte{cb, status})
	case sa.FuncAddNodeToNetwork:
		s.addNode(p)
	case sa.FuncRemoveNodeFromNetwork:
		s.removeNode(p)
	case sa.FuncSoftReset:
		s.started()
	case sa.FuncSetDefault:
		s.nodes = map[uint16]Node{}
		s.absent = map[uint16]bool{}
		if len(p) > 0 && p[0] != 0 {
			s.req(f.Func, []byte{p[0]})
		}
	default:
		s.cfg.Logf("[ZWAVE-SIM] unsupported function 0x%02x ignored", f.Func)
	}
}

func (s *Sim) setup(p []byte) {
	if len(p) == 0 {
		return
	}
	switch p[0] {
	case sa.SetupGetSupported:
		s.res(sa.FuncSerialAPISetup, sa.EncodeSetupSupported(supportedSetup)...)
	case sa.SetupGetRFRegion:
		s.res(sa.FuncSerialAPISetup, sa.SetupGetRFRegion, s.region)
	case sa.SetupGetMaxPayloadSize:
		s.res(sa.FuncSerialAPISetup, sa.SetupGetMaxPayloadSize, byte(s.cfg.MaxPayload))
	case sa.SetupGetLRMaxPayloadSize:
		s.res(sa.FuncSerialAPISetup, sa.SetupGetLRMaxPayloadSize, byte(s.cfg.MaxLRPayload))
	case sa.SetupSetRFRegion:
		ok := byte(0)
		if len(p) > 1 && validRegion(p[1]) {
			s.region = p[1]
			ok = 1
		}
		s.res(sa.FuncSerialAPISetup, sa.SetupSetRFRegion, ok)
	case sa.SetupSetNodeIDType:
		ok := byte(0)
		if len(p) > 1 && (sa.NodeIDType(p[1]) == sa.NodeID8 || sa.NodeIDType(p[1]) == sa.NodeID16) {
			ok = 1
		}
		// The answer still uses the old width; the new one applies to later frames.
		s.res(sa.FuncSerialAPISetup, sa.SetupSetNodeIDType, ok)
		if ok == 1 {
			s.idType = sa.NodeIDType(p[1])
		}
	default:
		s.res(sa.FuncSerialAPISetup, sa.SetupUnsupported, p[0])
	}
}

func validRegion(r byte) bool {
	switch r {
	case sa.RegionEU, sa.RegionUS, sa.RegionANZ, sa.RegionHK, sa.RegionIN, sa.RegionIL,
		sa.RegionRU, sa.RegionCN, sa.RegionUSLR, sa.RegionEULR, sa.RegionJP, sa.RegionKR:
		return true
	}
	return false
}

func (s *Sim) reachable(id uint16) bool {
	n := s.nodes[id]
	if n == nil || s.absent[id] {
		return false
	}
	if sl, ok := n.(Sleeper); ok && sl.Asleep() {
		return false
	}
	return true
}

func (s *Sim) sendData(p []byte) {
	r, err := sa.DecodeSendData(p, s.idType)
	max := s.cfg.MaxPayload
	if r.Node > 255 {
		max = s.cfg.MaxLRPayload
	}
	if err != nil || len(r.Command) > max {
		s.res(sa.FuncSendData, 0)
		return
	}
	s.res(sa.FuncSendData, 1)
	if s.holdCb {
		return
	}
	status, replies := byte(sa.TxStatusNoAck), [][]byte(nil)
	if s.reachable(r.Node) {
		status, replies = sa.TxStatusOK, s.toNode(r.Node, r.Command)
	}
	if r.CallbackID != 0 {
		s.req(sa.FuncSendData, sa.EncodeTxReport(sa.TxReport{CallbackID: r.CallbackID, Status: status, TransmitTicks: 2}))
	}
	for _, c := range replies {
		s.deliver(r.Node, c)
	}
}

// toNode is the only host-to-node command path; it returns the node's answers as sent on
// air (an S2 node decrypts and encrypts itself).
func (s *Sim) toNode(id uint16, cmd []byte) [][]byte {
	if sn, ok := s.nodes[id].(*SecureNode); ok {
		return sn.fromHost(s.cfg.HomeID, id, cmd)
	}
	if len(cmd) > 0 && slices.Contains(s.muted[id], cmd[0]) {
		return nil
	}
	return s.nodes[id].Handle(cmd)
}

// fromNode sends a command a node issues on its own, S2 encapsulated for a secure node.
func (s *Sim) fromNode(id uint16, cmd []byte) {
	if sn, ok := s.nodes[id].(*SecureNode); ok {
		for _, f := range sn.toHost(s.cfg.HomeID, id, cmd) {
			s.deliver(id, f)
		}
		return
	}
	s.deliver(id, cmd)
}

// deliver puts a frame from a node on the host link as it is.
func (s *Sim) deliver(id uint16, cmd []byte) {
	s.req(sa.FuncApplicationCommandHandler, sa.EncodeAppCommand(sa.AppCommand{
		Source: id, Command: cmd, RSSI: -60, HasRSSI: true}, s.idType))
}

func (s *Sim) started() {
	s.idType = sa.NodeID8
	var lr bool
	if s.region == sa.RegionEULR || s.region == sa.RegionUSLR {
		lr = true
	}
	s.req(sa.FuncSerialAPIStarted, sa.EncodeStarted(sa.Started{WakeUpReason: 0x00, Generic: 0x02,
		Specific: 0x07, CommandClasses: []byte{0x5E, 0x86, 0x72}, LongRange: lr}))
}

func nifToInfo(n NodeInfo) sa.NodeInfo {
	return sa.NodeInfo{Basic: n.Basic, Generic: n.Generic, Specific: n.Specific,
		Supported: append([]byte(nil), n.CommandClasses...)}
}

func (s *Sim) learn(fn, cb, status byte, id uint16, info *sa.NodeInfo) {
	if cb == 0 {
		return
	}
	s.req(fn, sa.EncodeLearnStatus(sa.LearnStatus{CallbackID: cb, Status: status, NodeID: id, Info: info}, s.idType))
}

func (s *Sim) addNode(p []byte) {
	if len(p) < 2 {
		return
	}
	mode, cb := p[0], p[1]
	if mode&0x0F == sa.AddNodeStop {
		s.adding = false
		s.learn(sa.FuncAddNodeToNetwork, cb, sa.LearnDone, s.lastAdded, nil)
		s.lastAdded = 0
		return
	}
	s.adding, s.addCb, s.addLR = true, cb, mode&sa.AddNodeFlagLR != 0
	s.learn(sa.FuncAddNodeToNetwork, cb, sa.LearnReady, 0, nil)
	s.tryInclude()
}

func (s *Sim) tryInclude() {
	if !s.adding || len(s.inclQueue) == 0 {
		return
	}
	n := s.inclQueue[0]
	s.inclQueue = s.inclQueue[1:]
	s.adding = false
	id := s.freeID(s.addLR)
	s.nodes[id] = n
	s.lastAdded = id
	info := nifToInfo(n.NIF())
	s.learn(sa.FuncAddNodeToNetwork, s.addCb, sa.LearnNodeFound, 0, nil)
	s.learn(sa.FuncAddNodeToNetwork, s.addCb, sa.LearnAddingEndDev, id, &info)
	s.learn(sa.FuncAddNodeToNetwork, s.addCb, sa.LearnProtocolDone, id, nil)
}

func (s *Sim) freeID(lr bool) uint16 {
	first, last := uint16(2), uint16(232)
	if lr {
		first, last = 256, 4000
	}
	for id := first; id <= last; id++ {
		if s.nodes[id] == nil {
			return id
		}
	}
	return 0
}

func (s *Sim) removeNode(p []byte) {
	if len(p) < 2 {
		return
	}
	mode, cb := p[0], p[1]
	if mode&0x0F == sa.RemoveNodeStop {
		s.removing = false
		s.learn(sa.FuncRemoveNodeFromNetwork, cb, sa.LearnDone, s.lastRemove, nil)
		s.lastRemove = 0
		return
	}
	s.removing, s.remCb = true, cb
	s.learn(sa.FuncRemoveNodeFromNetwork, cb, sa.LearnReady, 0, nil)
	s.tryExclude()
}

func (s *Sim) tryExclude() {
	if !s.removing || len(s.exclQueue) == 0 {
		return
	}
	id := s.exclQueue[0]
	s.exclQueue = s.exclQueue[1:]
	s.removing = false
	var info *sa.NodeInfo
	if n := s.nodes[id]; n != nil {
		ni := nifToInfo(n.NIF())
		info = &ni
	} else {
		// A node from another network: excluded (reset) but not ours.
		id = 0
		info = &sa.NodeInfo{}
	}
	delete(s.nodes, id)
	delete(s.absent, id)
	s.lastRemove = id
	s.learn(sa.FuncRemoveNodeFromNetwork, s.remCb, sa.LearnNodeFound, 0, nil)
	s.learn(sa.FuncRemoveNodeFromNetwork, s.remCb, sa.LearnAddingEndDev, id, info)
	s.learn(sa.FuncRemoveNodeFromNetwork, s.remCb, sa.LearnDone, id, nil)
}
