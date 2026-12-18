package zwave

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/cc"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
)

// versioned are the classes whose version changes what the interview asks.
var versioned = []byte{cc.MultilevelSensor, cc.Meter, cc.Notification, cc.MultiChannel, cc.Configuration,
	cc.CentralScene, cc.WakeUp, cc.BinarySwitch, cc.MultilevelSwitch}

// interview learns what a node is and creates its functions; a sleeping node is
// interviewed at its next wake-up.
func (n *network) interview(ctx context.Context, id uint16) {
	n.mu.Lock()
	if n.interviewing[id] || n.st == nil {
		n.mu.Unlock()
		return
	}
	n.interviewing[id] = true
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(n.interviewing, id)
		n.mu.Unlock()
	}()
	if err := n.doInterview(ctx, id); err != nil {
		n.logf("interview of node %d: %v", id, err)
	}
}

func (n *network) doInterview(ctx context.Context, id uint16) error {
	conn := n.currentConn()
	if conn == nil {
		return errNotConnected
	}
	res, err := conn.Request(ctx, sa.FuncGetNodeProtocolInfo, sa.EncodeNodeID(id, conn.NodeIDType()))
	if err != nil {
		return err
	}
	info, err := sa.DecodeNodeProtocolInfo(res.Payload)
	if err != nil {
		return err
	}
	n.mu.Lock()
	node := n.node(id)
	node.Listening, node.FLiRS = info.Listening(), info.FLiRS()
	if info.Generic != 0 {
		node.Basic, node.Generic, node.Specific = info.Basic, info.Generic, info.Specific
	}
	needNIF := len(node.Classes) == 0
	asleep := !node.Listening && !node.FLiRS && !n.awake[id]
	n.mu.Unlock()
	if asleep {
		n.logf("node %d sleeps, interview at its next wake-up", id)
		return nil
	}
	if needNIF {
		nif, err := n.requestNIF(ctx, id)
		if err != nil {
			return err
		}
		n.mu.Lock()
		node.Classes = map[byte]byte{}
		for _, c := range nif.Supported {
			node.Classes[c] = 0
		}
		n.mu.Unlock()
	}
	// a node that stops acknowledging (asleep, away) ends the interview, which then runs
	// again; a question it acks but never answers leaves the interview partial
	var lost error
	missing := 0
	answered := func(err error) bool {
		var te txError
		switch {
		case err == nil:
			return true
		case errors.As(err, &te):
			if lost == nil {
				lost = err
			}
		default:
			missing++
		}
		return false
	}
	has := func(c byte) bool {
		n.mu.Lock()
		defer n.mu.Unlock()
		_, ok := node.Classes[c]
		return ok
	}
	version := func(c byte) byte {
		n.mu.Lock()
		defer n.mu.Unlock()
		if v := node.Classes[c]; v > 0 {
			return v
		}
		return 1
	}

	known := func(c byte) bool {
		n.mu.Lock()
		defer n.mu.Unlock()
		return node.Classes[c] > 0
	}
	if has(cc.Version) {
		for _, c := range versioned {
			if !has(c) || known(c) {
				continue
			}
			r, err := n.ask(ctx, id, 0, cc.VersionCommandClassGet(c), func(r cc.Report) bool {
				v, ok := r.(cc.VersionCommandClassReport)
				return ok && v.Class == c
			})
			if answered(err) {
				n.mu.Lock()
				node.Classes[c] = r.(cc.VersionCommandClassReport).Version
				n.mu.Unlock()
			}
			if lost != nil {
				return lost
			}
		}
	}
	n.mu.Lock()
	needMfr := node.Manufacturer == 0 && node.ProductType == 0 && node.ProductID == 0
	n.mu.Unlock()
	if has(cc.ManufacturerSpecific) && needMfr {
		r, err := n.ask(ctx, id, 0, cc.ManufacturerSpecificGet(), isType[cc.ManufacturerSpecificReport])
		if answered(err) {
			m := r.(cc.ManufacturerSpecificReport)
			n.mu.Lock()
			node.Manufacturer, node.ProductType, node.ProductID = m.Manufacturer, m.ProductType, m.ProductID
			n.mu.Unlock()
		}
		if lost != nil {
			return lost
		}
	}

	eps := map[byte][]byte{0: n.classList(node)}
	if has(cc.MultiChannel) && version(cc.MultiChannel) >= 3 {
		r, err := n.ask(ctx, id, 0, cc.MultiChannelEndPointGet(), isType[cc.MultiChannelEndPointReport])
		if answered(err) {
			count := r.(cc.MultiChannelEndPointReport).Individual
			for ep := byte(1); ep <= count && ep <= 127 && lost == nil; ep++ {
				r, err := n.ask(ctx, id, 0, cc.MultiChannelCapabilityGet(ep), func(r cc.Report) bool {
					c, ok := r.(cc.MultiChannelCapabilityReport)
					return ok && c.EndPoint == ep
				})
				if answered(err) {
					eps[ep] = r.(cc.MultiChannelCapabilityReport).Supported
				}
			}
		}
		if lost != nil {
			return lost
		}
	}
	n.mu.Lock()
	own := n.st.OwnID
	n.mu.Unlock()
	// lifeline: reports go to the controller
	if has(cc.Association) && own <= 232 {
		if err := n.sendData(ctx, id, 0, cc.AssociationSet(1, byte(own))); !answered(err) {
			n.logf("node %d lifeline: %v", id, err)
		}
	}
	if has(cc.WakeUp) && own <= 232 {
		if err := n.sendData(ctx, id, 0, cc.WakeUpIntervalSet(3600, byte(own))); !answered(err) {
			n.logf("node %d wake-up interval: %v", id, err)
		} else {
			n.mu.Lock()
			node.WakeUpSeconds = 3600
			n.mu.Unlock()
		}
	}
	if lost != nil {
		return lost
	}

	var fns []Function
	for ep, classes := range eps {
		fns = append(fns, n.functionsOf(ctx, id, ep, classes, answered)...)
	}
	if lost != nil {
		return lost
	}
	n.mu.Lock()
	if len(eps) > 1 {
		node.Endpoints = map[byte][]byte{}
		for ep, classes := range eps {
			if ep > 0 {
				node.Endpoints[ep] = classes
			}
		}
	}
	for _, f := range fns {
		node.addFunction(f.EP, f.Fn)
	}
	node.Interviewed = true
	// usable now; what went unanswered is asked again at the next start or wake-up
	node.Partial = missing > 0
	if node.Partial {
		node.PartialTries++
	} else {
		node.PartialTries = 0
	}
	copied := *node
	n.mu.Unlock()
	n.save()
	n.emitNode(&copied)
	// first values: reports come back through handleCommand
	for ep, classes := range eps {
		n.readValues(ctx, id, ep, classes)
	}
	return nil
}

func isType[T cc.Report](r cc.Report) bool {
	_, ok := r.(T)
	return ok
}

func (n *network) classList(node *NodeState) []byte {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]byte, 0, len(node.Classes))
	for c := range node.Classes {
		out = append(out, c)
	}
	return out
}

// functionsOf names the objects an endpoint's classes give; answered takes each question's outcome.
func (n *network) functionsOf(ctx context.Context, id uint16, ep byte, classes []byte, answered func(error) bool) []Function {
	has := map[byte]bool{}
	for _, c := range classes {
		has[c] = true
	}
	var out []Function
	switch {
	case has[cc.MultilevelSwitch]:
		out = append(out, Function{EP: ep, Fn: "dimmer"})
	case has[cc.BinarySwitch]:
		out = append(out, Function{EP: ep, Fn: "switch"})
	}
	if has[cc.Battery] && ep == 0 {
		out = append(out, Function{EP: ep, Fn: "battery"})
	}
	if has[cc.CentralScene] {
		r, err := n.ask(ctx, id, ep, cc.CentralSceneSupportedGet(), isType[cc.CentralSceneSupportedReport])
		if answered(err) {
			for s := 1; s <= int(r.(cc.CentralSceneSupportedReport).Scenes); s++ {
				out = append(out, Function{EP: ep, Fn: fmt.Sprintf("scene.%d", s)})
			}
		}
	}
	// sensors, meters and notifications appear with their first report
	return out
}

// readValues asks for the current state of what the endpoint has.
func (n *network) readValues(ctx context.Context, id uint16, ep byte, classes []byte) {
	for _, c := range classes {
		var cmd []byte
		switch c {
		case cc.BinarySwitch:
			cmd = cc.BinarySwitchGet()
		case cc.MultilevelSwitch:
			cmd = cc.MultilevelSwitchGet()
		case cc.Battery:
			cmd = cc.BatteryGet()
		case cc.Meter:
			cmd = cc.MeterGetDefault()
		case cc.MultilevelSensor:
			cmd = cc.MultilevelSensorGet(0, 0)
		default:
			continue
		}
		if err := n.sendData(ctx, id, ep, cmd); err != nil {
			n.logf("node %d: read %s: %v", id, cc.Name(c), err)
		}
	}
}

// requestNIF asks the node for its node information frame.
func (n *network) requestNIF(ctx context.Context, id uint16) (sa.NodeInfo, error) {
	conn := n.currentConn()
	if conn == nil {
		return sa.NodeInfo{}, errNotConnected
	}
	ch := make(chan sa.NodeInfo, 1)
	n.mu.Lock()
	n.nifWaiters[id] = ch
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		if n.nifWaiters[id] == ch {
			delete(n.nifWaiters, id)
		}
		n.mu.Unlock()
	}()
	if _, _, err := conn.Do(ctx, sa.Call{Func: sa.FuncRequestNodeInfo, Payload: sa.EncodeNodeID(id, conn.NodeIDType()),
		WantResponse: true, ResponseOK: sa.ResponseTrue}); err != nil {
		return sa.NodeInfo{}, fmt.Errorf("node %d: request node info: %w", id, err)
	}
	t := time.NewTimer(n.m.opts.ReportTimeout)
	defer t.Stop()
	select {
	case info := <-ch:
		return info, nil
	case <-t.C:
		return sa.NodeInfo{}, fmt.Errorf("node %d did not send its node info", id)
	case <-ctx.Done():
		return sa.NodeInfo{}, ctx.Err()
	}
}
