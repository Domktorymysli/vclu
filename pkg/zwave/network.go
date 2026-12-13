package zwave

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/cc"
	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
)

var errNotConnected = errors.New("zwave: controller not connected")

// network is one controller and its nodes. Lua's operations run one at a time on the
// worker; frames from the stick are handled on the reader and never block on the stick.
type network struct {
	m                *Manager
	name, kind, addr string
	region           string
	ctx              context.Context
	cancel           context.CancelFunc
	done             chan struct{}
	work             chan func(context.Context)
	workerDone       chan struct{}
	mu               sync.Mutex
	conn             *sa.Conn
	st               *NetworkState
	waiters          map[*waiter]struct{}
	awake            map[uint16]bool
	asleep           map[uint16][]func(context.Context)
	learn            *learning
	lastScene        map[uint16]byte
	supervision      map[uint16]supSession // n.mu
	interviewing     map[uint16]bool
	nifWaiters       map[uint16]chan sa.NodeInfo
	maxPayload       [2]int     // n.mu; longest command the stick sends (mesh, Long Range), 0: unknown
	s2               *s2.Engine // n.mu; replaced at every connection
	s2mu             sync.Mutex // one S2 frame (and its delivery check) at a time
	s2watch          map[uint16]chan s2signal
	s2rs             map[uint16]*s2resync // n.mu
	boots            map[uint16]*boot
	async            chan struct{} // bounds transmitAsync's frames in flight
}

func newNetwork(m *Manager, name, kind, addr, region string) *network {
	ctx, cancel := context.WithCancel(context.Background())
	return &network{m: m, name: name, kind: kind, addr: addr, region: region, ctx: ctx, cancel: cancel,
		done: make(chan struct{}), work: make(chan func(context.Context), 256), workerDone: make(chan struct{}),
		waiters: map[*waiter]struct{}{}, awake: map[uint16]bool{}, asleep: map[uint16][]func(context.Context){},
		lastScene: map[uint16]byte{}, supervision: map[uint16]supSession{}, interviewing: map[uint16]bool{}, nifWaiters: map[uint16]chan sa.NodeInfo{},
		s2watch: map[uint16]chan s2signal{}, s2rs: map[uint16]*s2resync{}, boots: map[uint16]*boot{},
		async: make(chan struct{}, maxAsync)}
}

func (n *network) logf(format string, args ...any) {
	n.m.opts.Logf("[ZWAVE] "+n.name+": "+format, args...)
}

func (n *network) emit(typ string, fields map[string]any) { n.m.emit(n.name, typ, fields) }

func (n *network) start() {
	go n.worker()
	go n.run()
}

func (n *network) stop() {
	n.cancel()
	<-n.done
	<-n.workerDone
}

func (n *network) worker() {
	defer close(n.workerDone)
	for {
		select {
		case <-n.ctx.Done():
			return
		case f := <-n.work:
			n.runJob(f)
		}
	}
}

// safeHandleFrame keeps a bad frame from a node from taking vclu down.
func (n *network) safeHandleFrame(f sa.Frame) {
	defer func() {
		if r := recover(); r != nil {
			n.logf("frame 0x%02x: internal error: %v\n%s", f.Func, r, debug.Stack())
		}
	}()
	n.handleFrame(f)
}

// runJob runs one job; a panic is logged and the worker goes on.
func (n *network) runJob(f func(context.Context)) {
	defer func() {
		if r := recover(); r != nil {
			n.logf("internal error: %v\n%s", r, debug.Stack())
		}
	}()
	f(n.ctx)
}

// enqueue runs f on the worker; false when the queue is full.
func (n *network) enqueue(f func(context.Context)) bool {
	select {
	case n.work <- f:
		return true
	default:
		n.logf("work queue full")
		return false
	}
}

func (n *network) run() {
	defer close(n.done)
	pause := n.m.opts.Reconnect
	for n.ctx.Err() == nil {
		err := n.session()
		if n.ctx.Err() != nil {
			return
		}
		msg := "connection closed"
		if err != nil {
			msg = err.Error()
		}
		n.emit("disconnected", map[string]any{"message": msg})
		n.logf("%s, retrying in %s", msg, pause)
		select {
		case <-n.ctx.Done():
			return
		case <-time.After(pause):
		}
		if pause *= 2; pause > time.Minute {
			pause = time.Minute
		}
	}
}

// session connects, starts the controller and serves it until the link drops.
func (n *network) session() error {
	rw, err := n.m.opts.Dial(n.ctx, n.kind, n.addr)
	if err != nil {
		return err
	}
	conn := sa.NewConn(rw, n.m.opts.Serial)
	defer conn.Close()
	if err := n.startController(conn); err != nil {
		return err
	}
	n.mu.Lock()
	n.conn = conn
	nodes := n.nodeList()
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		n.conn = nil
		n.mu.Unlock()
	}()
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for f := range conn.Unsolicited() {
			n.safeHandleFrame(f)
		}
	}()
	n.emit("connected", map[string]any{"homeId": fmt.Sprintf("%08x", n.st.HomeID), "region": n.region})
	for _, node := range nodes {
		n.emitNode(node)
		if node.needsInterview() {
			id := node.ID
			n.enqueue(func(ctx context.Context) { n.interview(ctx, id) })
		}
	}
	select {
	case <-n.ctx.Done():
	case <-conn.Done():
	}
	conn.Close()
	<-readerDone
	return conn.Err()
}

// startController reads the stick, sets the region and loads the node table.
func (n *network) startController(conn *sa.Conn) error {
	ctx, cancel := context.WithTimeout(n.ctx, 30*time.Second)
	defer cancel()
	want := regions[n.region]
	res, err := conn.Request(ctx, sa.FuncSerialAPISetup, sa.EncodeSetupGetRegion())
	if err != nil {
		return fmt.Errorf("zwave: read RF region: %w", err)
	}
	if got, err := sa.DecodeSetupGetRegion(res.Payload); err != nil || got != want {
		res, err := conn.Request(ctx, sa.FuncSerialAPISetup, sa.EncodeSetupSetRegion(want))
		if err != nil {
			return fmt.Errorf("zwave: set RF region: %w", err)
		}
		if ok, err := sa.DecodeSetupSet(res.Payload, sa.SetupSetRFRegion); err != nil || !ok {
			return fmt.Errorf("zwave: controller refused region %s", n.region)
		}
		// a new region takes effect after a soft reset
		if err := conn.SoftReset(ctx); err != nil {
			return fmt.Errorf("zwave: soft reset: %w", err)
		}
		if err := waitStarted(ctx, conn); err != nil {
			return err
		}
		n.logf("RF region set to %s", n.region)
	}
	lr := want == sa.RegionEULR || want == sa.RegionUSLR
	if lr {
		if err := useNodeID16(ctx, conn); err != nil {
			return err
		}
	}
	maxPayload := readMaxPayload(ctx, conn)
	res, err = conn.Request(ctx, sa.FuncMemoryGetID, nil)
	if err != nil {
		return fmt.Errorf("zwave: read home id: %w", err)
	}
	homeID, own, err := sa.DecodeMemoryID(res.Payload, conn.NodeIDType())
	if err != nil {
		return err
	}
	res, err = conn.Request(ctx, sa.FuncGetInitData, nil)
	if err != nil {
		return fmt.Errorf("zwave: read node list: %w", err)
	}
	init, err := sa.DecodeInitData(res.Payload)
	if err != nil {
		return err
	}
	ids := append([]uint16(nil), init.Nodes...)
	if lr {
		for seg := byte(0); seg < 4; seg++ {
			res, err := conn.Request(ctx, sa.FuncGetLongRangeNodes, sa.EncodeGetLongRangeNodes(seg))
			if err != nil {
				break
			}
			more, _, nodes, err := sa.DecodeLongRangeNodes(res.Payload)
			if err != nil {
				break
			}
			ids = append(ids, nodes...)
			if !more {
				break
			}
		}
	}
	st, err := n.m.store.LoadState(homeID)
	if err != nil {
		return err
	}
	st.OwnID = own
	keys, err := n.m.store.LoadOrCreateKeys(homeID)
	if err != nil {
		return fmt.Errorf("zwave: S2 keys: %w", err)
	}
	eng := newEngine(homeID, own, &keys)
	present := map[uint16]bool{}
	for _, id := range ids {
		if id == own {
			continue
		}
		present[id] = true
		if st.Nodes[id] == nil {
			st.Nodes[id] = &NodeState{ID: id, LongRange: id > 255}
		}
	}
	for id := range st.Nodes {
		if !present[id] {
			delete(st.Nodes, id)
		}
	}
	for id, node := range st.Nodes {
		eng.SetGranted(id, grantedOf(node))
	}
	n.mu.Lock()
	n.st = st
	n.s2 = eng
	n.maxPayload = maxPayload
	n.mu.Unlock()
	return n.save()
}

// readMaxPayload asks the stick for the longest command it sends, mesh and Long Range;
// 0 where it cannot tell (the stick then rejects what is too long).
func readMaxPayload(ctx context.Context, conn *sa.Conn) [2]int {
	var out [2]int
	res, err := conn.Request(ctx, sa.FuncGetCapabilities, nil)
	if err != nil {
		return out
	}
	caps, err := sa.DecodeCapabilities(res.Payload)
	if err != nil || !caps.Supports(sa.FuncSerialAPISetup) {
		return out
	}
	pre7191 := true
	if caps.Supports(sa.FuncGetProtocolVersion) {
		if res, err := conn.Request(ctx, sa.FuncGetProtocolVersion, nil); err == nil {
			if v, err := sa.DecodeProtocolVersion(res.Payload); err == nil {
				pre7191 = v.Pre7191()
			}
		}
	}
	res, err = conn.Request(ctx, sa.FuncSerialAPISetup, sa.EncodeSetupGetSupported())
	if err != nil {
		return out
	}
	subs, err := sa.DecodeSetupSupported(res.Payload, pre7191)
	if err != nil {
		return out
	}
	for i, lr := range []bool{false, true} {
		if !slices.Contains(subs, sa.EncodeSetupGetMaxPayload(lr)[0]) {
			continue
		}
		if res, err := conn.Request(ctx, sa.FuncSerialAPISetup, sa.EncodeSetupGetMaxPayload(lr)); err == nil {
			out[i], _ = sa.DecodeSetupMaxPayload(res.Payload, lr)
		}
	}
	return out
}

// tooLong refuses a frame for node id longer than the stick sends.
func (n *network) tooLong(id uint16, frame []byte) error {
	n.mu.Lock()
	max := n.maxPayload[0]
	if id > 255 {
		max = n.maxPayload[1]
	}
	n.mu.Unlock()
	if max > 0 && len(frame) > max {
		return fmt.Errorf("zwave: node %d: command too long: %d bytes encapsulated, the controller sends at most %d", id, len(frame), max)
	}
	return nil
}

// useNodeID16 switches the stick to 16-bit node ids, needed for Long Range.
func useNodeID16(ctx context.Context, conn *sa.Conn) error {
	res, err := conn.Request(ctx, sa.FuncSerialAPISetup, sa.EncodeSetupSetNodeIDType(sa.NodeID16))
	if err != nil {
		return fmt.Errorf("zwave: 16-bit node ids: %w", err)
	}
	if ok, err := sa.DecodeSetupSet(res.Payload, sa.SetupSetNodeIDType); err == nil && ok {
		conn.SetNodeIDType(sa.NodeID16)
	}
	return nil
}

// restarted handles a stick that restarted on its own; runs on the reader. Its call in
// progress already failed (serialapi). What it kept (region, home id, nodes) stays; what it
// lost is undone here: the inclusion mode, and 16-bit node ids are set again on the worker.
func (n *network) restarted() {
	n.mu.Lock()
	l := n.learn
	n.learn = nil
	n.mu.Unlock()
	if l != nil {
		if l.timer != nil {
			l.timer.Stop()
		}
		n.emit("inclusion", map[string]any{"state": "stopped"})
	}
	if want := regions[n.region]; want == sa.RegionEULR || want == sa.RegionUSLR {
		n.enqueue(func(ctx context.Context) {
			if conn := n.currentConn(); conn != nil {
				if err := useNodeID16(ctx, conn); err != nil {
					n.logf("after the restart: %v", err)
				}
			}
		})
	}
}

func waitStarted(ctx context.Context, conn *sa.Conn) error {
	for {
		select {
		case f, ok := <-conn.Unsolicited():
			if !ok {
				return errors.New("zwave: controller closed during reset")
			}
			if f.Func == sa.FuncSerialAPIStarted {
				return nil
			}
		case <-time.After(5 * time.Second):
			return nil // older firmware does not announce the restart
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// nodeList copies the node table; n.mu held.
func (n *network) nodeList() []*NodeState {
	if n.st == nil {
		return nil
	}
	out := make([]*NodeState, 0, len(n.st.Nodes))
	for _, node := range n.st.Nodes {
		c := *node
		out = append(out, &c)
	}
	return out
}

func (n *network) save() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.st == nil {
		return nil
	}
	if err := n.m.store.SaveState(n.st); err != nil {
		n.logf("save: %v", err)
		return err
	}
	return nil
}

// node returns the node's state under n.mu, creating it; before the first connection a
// detached state, so a caller that did not check ready cannot crash.
func (n *network) node(id uint16) *NodeState {
	if n.st == nil {
		return &NodeState{ID: id, LongRange: id > 255}
	}
	if n.st.Nodes[id] == nil {
		n.st.Nodes[id] = &NodeState{ID: id, LongRange: id > 255}
	}
	return n.st.Nodes[id]
}

// ready reports whether the controller is connected and its node table loaded.
func (n *network) ready() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.st != nil && n.conn != nil
}

func (n *network) currentConn() *sa.Conn {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.conn
}

func (n *network) emitNode(node *NodeState) {
	classes := []string{}
	unsupported := []string{}
	for c := range node.Classes {
		classes = append(classes, cc.Name(c))
		if !cc.Supports(c) {
			unsupported = append(unsupported, cc.Name(c))
		}
	}
	fns := []map[string]any{}
	for _, f := range node.Functions {
		fns = append(fns, map[string]any{"ep": f.EP, "fn": f.Fn})
	}
	n.emit("node", map[string]any{"node": map[string]any{
		"id": node.ID, "manufacturerId": node.Manufacturer, "productType": node.ProductType,
		"productId": node.ProductID, "classes": classes, "unsupported": unsupported,
		"security": node.Security, "listening": node.Listening || node.FLiRS, "lr": node.LongRange,
		"interviewed": node.Interviewed, "functions": fns,
	}})
}

// sleeps reports whether frames to the node must wait for its Wake Up Notification.
func (n *network) sleeps(id uint16) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.st == nil || n.awake[id] {
		return false
	}
	node := n.st.Nodes[id]
	// Generic is set once the stick told us the node's protocol info
	return node != nil && node.Generic != 0 && !node.Listening && !node.FLiRS
}

// maxAsleep bounds the work queued for one sleeping node.
const maxAsleep = 16

// whenAwake runs f now for a listening node, or after the node's next wake-up; false when
// the node's queue is full.
func (n *network) whenAwake(ctx context.Context, id uint16, f func(context.Context)) bool {
	if !n.sleeps(id) {
		f(ctx)
		return true
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.asleep[id]) >= maxAsleep {
		return false
	}
	n.asleep[id] = append(n.asleep[id], f)
	return true
}

// sendData sends one command to a node (endpoint 0 = the node itself), S2 encapsulated
// with the node's highest class when it has one; Multi Channel goes inside S2.
func (n *network) sendData(ctx context.Context, id uint16, ep byte, cmd []byte) error {
	if ep > 0 {
		cmd = cc.MultiChannelEncap(0, ep, cmd)
	}
	if n.granted(id) != 0 && !s2.MustBePlain(cmd) {
		return n.s2Send(ctx, id, cmd)
	}
	return n.transmit(ctx, id, cmd)
}

// transmit sends a command as it is.
func (n *network) transmit(ctx context.Context, id uint16, cmd []byte) error {
	conn := n.currentConn()
	if conn == nil {
		return errNotConnected
	}
	if err := n.tooLong(id, cmd); err != nil {
		return err
	}
	cid := conn.NextCallbackID()
	payload, err := sa.EncodeSendData(id, conn.NodeIDType(), cmd, sa.TxDefault, cid)
	if err != nil {
		return err
	}
	_, cb, err := conn.Do(ctx, sa.Call{Func: sa.FuncSendData, Payload: payload, WantResponse: true,
		ResponseOK: sa.ResponseTrue, Callback: sa.MatchCallback(sa.FuncSendData, cid)})
	if err != nil {
		return fmt.Errorf("zwave: node %d: %w", id, err)
	}
	tx, err := sa.DecodeTxReport(cb.Payload)
	if err != nil {
		return err
	}
	if tx.Status != sa.TxStatusOK {
		return txError{node: id, status: tx.Status}
	}
	return nil
}

// txError is a frame the node did not acknowledge: asleep, away or dead.
type txError struct {
	node   uint16
	status byte
}

func (e txError) Error() string {
	return fmt.Sprintf("zwave: node %d did not answer (tx status %d)", e.node, e.status)
}

// waiter takes the first report from a node that match accepts.
type waiter struct {
	node  uint16
	match func(ep byte, r cc.Report) bool
	ch    chan cc.Report
}

func (n *network) addWaiter(id uint16, match func(byte, cc.Report) bool) *waiter {
	w := &waiter{node: id, match: match, ch: make(chan cc.Report, 1)}
	n.mu.Lock()
	n.waiters[w] = struct{}{}
	n.mu.Unlock()
	return w
}

func (n *network) removeWaiter(w *waiter) {
	n.mu.Lock()
	delete(n.waiters, w)
	n.mu.Unlock()
}

// ask sends a Get and waits for the report match accepts.
func (n *network) ask(ctx context.Context, id uint16, ep byte, cmd []byte, match func(cc.Report) bool) (cc.Report, error) {
	w := n.addWaiter(id, func(rep byte, r cc.Report) bool { return rep == ep && match(r) })
	defer n.removeWaiter(w)
	if err := n.sendData(ctx, id, ep, cmd); err != nil {
		return nil, err
	}
	t := time.NewTimer(n.m.opts.ReportTimeout)
	defer t.Stop()
	select {
	case r := <-w.ch:
		return r, nil
	case <-t.C:
		return nil, fmt.Errorf("zwave: node %d did not report", id)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// args is what Lua sends with an operation.
type args struct {
	Node    uint16   `json:"node"`
	EP      byte     `json:"ep"`
	Fn      string   `json:"fn"`
	Value   *float64 `json:"value"`
	Mode    string   `json:"mode"`
	Param   *int     `json:"param"`
	Size    int      `json:"size"`
	CC      int      `json:"cc"`
	Cmd     int      `json:"cmd"`
	Payload []int    `json:"payload"`
	Req     string   `json:"req"`
	PIN     string   `json:"pin"`
	Reject  bool     `json:"reject"`
}

func (n *network) call(op string, raw []byte, req string) error {
	var a args
	if err := json.Unmarshal(raw, &a); err != nil {
		return fmt.Errorf("zwave: %s: bad arguments: %w", op, err)
	}
	var f func(ctx context.Context) (any, error)
	needsNode := func() error {
		if a.Node == 0 {
			return fmt.Errorf("zwave: %s needs a node", op)
		}
		return nil
	}
	switch op {
	case "include":
		f = func(ctx context.Context) (any, error) { return nil, n.include(ctx, a.Mode) }
	case "exclude":
		f = func(ctx context.Context) (any, error) { return nil, n.exclude(ctx) }
	case "stop":
		f = func(ctx context.Context) (any, error) { return nil, n.stopLearn(ctx) }
	case "removeFailed":
		f = func(ctx context.Context) (any, error) { return nil, n.removeFailed(ctx, a.Node) }
	case "dsk":
		return n.answerDSK(a)
	case "refresh":
		f = func(ctx context.Context) (any, error) {
			if !n.ready() {
				return nil, errNotConnected
			}
			n.mu.Lock()
			if node := n.st.Nodes[a.Node]; node != nil {
				node.Interviewed = false
			}
			n.mu.Unlock()
			n.interview(ctx, a.Node)
			return nil, nil
		}
	case "command", "setParam", "getParam", "send":
		if err := needsNode(); err != nil {
			return err
		}
		inner, err := n.nodeOp(op, a)
		if err != nil {
			return err
		}
		ok := n.enqueue(func(ctx context.Context) {
			if !n.ready() {
				n.finish(req, nil, errNotConnected)
				return
			}
			queued := n.whenAwake(ctx, a.Node, func(ctx context.Context) {
				defer n.recoverOp(op, req)
				v, err := inner(ctx)
				n.finish(req, v, err)
			})
			if !queued {
				n.finish(req, nil, fmt.Errorf("zwave: node %d asleep, queue full", a.Node))
			}
		})
		if !ok {
			return errors.New("zwave: busy")
		}
		return nil
	default:
		return fmt.Errorf("zwave: unknown operation %q", op)
	}
	if !n.enqueue(func(ctx context.Context) {
		defer n.recoverOp(op, req)
		v, err := f(ctx)
		n.finish(req, v, err)
	}) {
		return errors.New("zwave: busy")
	}
	return nil
}

// recoverOp turns a panic in an operation into its error result.
func (n *network) recoverOp(op, req string) {
	if r := recover(); r != nil {
		n.logf("%s: internal error: %v\n%s", op, r, debug.Stack())
		n.finish(req, nil, fmt.Errorf("zwave: %s failed: internal error", op))
	}
}

func (n *network) finish(req string, value any, err error) {
	if err != nil {
		n.logf("%v", err)
	}
	if req == "" {
		return
	}
	ev := map[string]any{"req": req, "ok": err == nil}
	if err != nil {
		ev["err"] = err.Error()
	} else if value != nil {
		ev["value"] = value
	}
	n.emit("result", ev)
}

// nodeOp builds an operation on one node; argument errors are returned at once.
func (n *network) nodeOp(op string, a args) (func(context.Context) (any, error), error) {
	switch op {
	case "command":
		if a.Value == nil {
			return nil, errors.New("zwave: command needs a value")
		}
		v := *a.Value
		return func(ctx context.Context) (any, error) { return nil, n.command(ctx, a.Node, a.EP, a.Fn, v) }, nil
	case "setParam":
		if a.Param == nil || a.Value == nil || *a.Param < 1 || *a.Param > 255 {
			return nil, errors.New("zwave: setParam needs a parameter 1-255 and a value")
		}
		p, v := byte(*a.Param), int64(*a.Value)
		return func(ctx context.Context) (any, error) { return nil, n.setParam(ctx, a.Node, p, v, a.Size) }, nil
	case "getParam":
		if a.Param == nil || *a.Param < 1 || *a.Param > 255 {
			return nil, errors.New("zwave: getParam needs a parameter 1-255")
		}
		p := byte(*a.Param)
		return func(ctx context.Context) (any, error) { return n.getParam(ctx, a.Node, p) }, nil
	case "send":
		if a.CC < 1 || a.CC > 255 || a.Cmd < 0 || a.Cmd > 255 {
			return nil, errors.New("zwave: send needs a class 1-255 and a command 0-255")
		}
		if byte(a.CC) == s2.CC {
			return nil, errors.New("zwave: Security 2 is handled by the controller")
		}
		cmd := []byte{byte(a.CC), byte(a.Cmd)}
		for _, b := range a.Payload {
			if b < 0 || b > 255 {
				return nil, errors.New("zwave: send payload bytes must be 0-255")
			}
			cmd = append(cmd, byte(b))
		}
		return func(ctx context.Context) (any, error) { return nil, n.sendData(ctx, a.Node, a.EP, cmd) }, nil
	}
	return nil, fmt.Errorf("zwave: unknown operation %q", op)
}

// command drives a switch or dimmer and reads back its state.
func (n *network) command(ctx context.Context, id uint16, ep byte, fn string, v float64) error {
	switch fn {
	case "switch":
		n.mu.Lock()
		_, binary := n.node(id).Classes[cc.BinarySwitch]
		n.mu.Unlock()
		if !binary {
			return n.sendData(ctx, id, ep, cc.BasicSet(onOffLevel(v > 0)))
		}
		if err := n.sendData(ctx, id, ep, cc.BinarySwitchSet(v > 0, cc.DurationDefault)); err != nil {
			return err
		}
		return n.sendData(ctx, id, ep, cc.BinarySwitchGet())
	case "dimmer":
		if err := n.sendData(ctx, id, ep, cc.MultilevelSwitchSet(cc.PercentToLevel(int(v*100+0.5)), cc.DurationDefault)); err != nil {
			return err
		}
		return n.sendData(ctx, id, ep, cc.MultilevelSwitchGet())
	}
	return fmt.Errorf("zwave: %s cannot be commanded", fn)
}

func onOffLevel(on bool) byte {
	if on {
		return cc.LevelOn
	}
	return cc.LevelOff
}

func (n *network) setParam(ctx context.Context, id uint16, p byte, v int64, size int) error {
	if size == 0 {
		n.mu.Lock()
		size = int(n.node(id).ParamSizes[uint16(p)])
		n.mu.Unlock()
		if size == 0 {
			r, err := n.getParamReport(ctx, id, p)
			if err != nil {
				return fmt.Errorf("zwave: size of parameter %d unknown, give it: %w", p, err)
			}
			size = r.Size
		}
	}
	cmd, err := cc.ConfigurationSet(p, v, size)
	if err != nil {
		return err
	}
	if err := n.sendData(ctx, id, 0, cmd); err != nil {
		return err
	}
	n.mu.Lock()
	node := n.node(id)
	if node.ParamSizes == nil {
		node.ParamSizes = map[uint16]byte{}
	}
	node.ParamSizes[uint16(p)] = byte(size)
	n.mu.Unlock()
	return n.save()
}

func (n *network) getParamReport(ctx context.Context, id uint16, p byte) (cc.ConfigurationReport, error) {
	r, err := n.ask(ctx, id, 0, cc.ConfigurationGet(p), func(r cc.Report) bool {
		c, ok := r.(cc.ConfigurationReport)
		return ok && c.Param == p
	})
	if err != nil {
		return cc.ConfigurationReport{}, err
	}
	return r.(cc.ConfigurationReport), nil
}

func (n *network) getParam(ctx context.Context, id uint16, p byte) (any, error) {
	r, err := n.getParamReport(ctx, id, p)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	node := n.node(id)
	if node.ParamSizes == nil {
		node.ParamSizes = map[uint16]byte{}
	}
	node.ParamSizes[uint16(p)] = byte(r.Size)
	n.mu.Unlock()
	n.save()
	return r.Value, nil
}
