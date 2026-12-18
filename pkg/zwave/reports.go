package zwave

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/zwave/cc"
	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
)

// handleFrame takes one unsolicited frame from the stick; runs on the reader, never waits on it.
func (n *network) handleFrame(f sa.Frame) {
	conn := n.currentConn()
	if conn == nil {
		return
	}
	switch f.Func {
	case sa.FuncApplicationCommandHandler, sa.FuncApplicationCommandHandlerBridge:
		decode := sa.DecodeAppCommand
		if f.Func == sa.FuncApplicationCommandHandlerBridge {
			decode = sa.DecodeAppCommandBridge
		}
		a, err := decode(f.Payload, conn.NodeIDType())
		if err != nil {
			n.logf("command frame: %v", err)
			return
		}
		multicast := a.RxStatus&(sa.RxBroadcast|sa.RxMulticast) != 0
		if len(a.Command) > 0 && a.Command[0] == s2.CC {
			n.handleS2(a.Source, a.Command, multicast)
			return
		}
		n.handleCommand(a.Source, 0, a.Command, 0, multicast)
	case sa.FuncApplicationUpdate:
		u, err := sa.DecodeAppUpdate(f.Payload, conn.NodeIDType())
		if err != nil {
			n.logf("application update: %v", err)
			return
		}
		if u.Status == sa.UpdateNodeInfoReceived {
			n.mu.Lock()
			ch := n.nifWaiters[u.NodeID]
			delete(n.nifWaiters, u.NodeID)
			n.mu.Unlock()
			if ch != nil {
				ch <- u.Info
			}
		}
	case sa.FuncAddNodeToNetwork, sa.FuncRemoveNodeFromNetwork:
		n.handleLearn(f)
	case sa.FuncSerialAPIStarted:
		n.logf("controller restarted")
		n.restarted()
	}
}

// handleCommand unwraps encapsulation and turns a node's command into events. sec is the
// S2 class that authenticated it, 0 for a plain frame; multicast: received by broadcast or multicast.
func (n *network) handleCommand(src uint16, ep byte, cmd []byte, sec s2.Class, multicast bool) {
	if len(cmd) == 0 || cmd[0] == s2.CC {
		return // Security 2 inside other encapsulation is never valid
	}
	if sec == 0 && !n.acceptPlain(src, cmd[0]) {
		n.logf("node %d: unencrypted %s frame from a secure node dropped", src, cc.Name(cmd[0]))
		return
	}
	r, err := cc.Decode(cmd)
	if err != nil {
		n.logf("node %d: %v", src, err)
	}
	switch v := r.(type) {
	case cc.MultiChannelEncapsulation:
		n.handleCommand(src, v.Source, v.Command, sec, multicast)
		return
	case cc.SupervisionGetCommand:
		// a multicast Get is never answered; a repeated session (our report was lost) is answered again
		if !multicast {
			reply := cc.SupervisionReply(v.SessionID, false, cc.SupervisionSuccess, cc.Duration{})
			n.enqueue(func(ctx context.Context) { n.sendData(ctx, src, ep, reply) })
		}
		if !n.newSupervision(src, ep, v) {
			return
		}
		n.handleCommand(src, ep, v.Command, sec, multicast)
		return
	}
	if len(cmd) >= 2 {
		payload := make([]int, 0, len(cmd)-2)
		for _, b := range cmd[2:] {
			payload = append(payload, int(b))
		}
		n.emit("frame", map[string]any{"node": src, "ep": ep, "cc": cmd[0], "cmd": cmd[1], "payload": payload})
	}
	if r == nil {
		return
	}
	n.deliver(src, ep, r)
	if _, ok := r.(cc.WakeUpNotification); ok {
		n.mu.Lock()
		n.awake[src] = true
		n.mu.Unlock()
		n.enqueue(func(ctx context.Context) { n.wokeUp(ctx, src) })
		return
	}
	n.mu.Lock()
	if n.st == nil {
		n.mu.Unlock()
		return
	}
	node := n.node(src)
	fn, value, unit, ok := n.valueOf(node, src, r)
	added := ok && node.addFunction(ep, fn)
	var copied NodeState
	if added {
		copied = *node
	}
	n.mu.Unlock()
	if !ok {
		return
	}
	if added {
		n.save()
		n.emitNode(&copied)
	}
	ev := map[string]any{"node": src, "ep": ep, "fn": fn, "value": value}
	if unit != "" {
		ev["unit"] = unit
	}
	n.emit("value", ev)
}

// supSession is the last Supervision Get taken from a node.
type supSession struct {
	ep, id byte
	cmd    []byte
}

// newSupervision records a node's Supervision Get; false when it repeats the last one.
func (n *network) newSupervision(src uint16, ep byte, g cc.SupervisionGetCommand) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	last, seen := n.supervision[src]
	if seen && last.ep == ep && last.id == g.SessionID && bytes.Equal(last.cmd, g.Command) {
		return false
	}
	n.supervision[src] = supSession{ep: ep, id: g.SessionID, cmd: g.Command}
	return true
}

// deliver hands a report to the first waiter that wants it.
func (n *network) deliver(src uint16, ep byte, r cc.Report) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for w := range n.waiters {
		if w.node == src && w.match(ep, r) {
			delete(n.waiters, w)
			w.ch <- r
			return
		}
	}
}

var meterNames = map[string]string{
	"kWh": "energy", "W": "power", "V": "voltage", "A": "current", "kVAh": "apparent_energy",
	"kVar": "reactive_power", "kVarh": "reactive_energy", "PF": "power_factor",
}

// valueOf maps a report to an object's function and value; n.mu held.
func (n *network) valueOf(node *NodeState, src uint16, r cc.Report) (fn string, value any, unit string, ok bool) {
	switch v := r.(type) {
	case cc.BinarySwitchReport:
		if v.Current == cc.LevelUnknown {
			return
		}
		return "switch", boolNum(cc.IsOn(v.Current)), "", true
	case cc.MultilevelSwitchReport:
		if v.Current == cc.LevelUnknown {
			return
		}
		return "dimmer", float64(cc.LevelToPercent(v.Current)) / 100, "", true
	case cc.BasicReport:
		if v.Current == cc.LevelUnknown {
			return
		}
		if _, ok := node.Classes[cc.MultilevelSwitch]; ok {
			return "dimmer", float64(cc.LevelToPercent(v.Current)) / 100, "", true
		}
		if _, ok := node.Classes[cc.BinarySwitch]; ok {
			return "switch", boolNum(cc.IsOn(v.Current)), "", true
		}
	case cc.SensorReport:
		return "sensor." + cc.SensorTypeName(v.Type), v.Value, cc.SensorUnit(v.Type, v.Scale), true
	case cc.MeterReport:
		unit = cc.MeterUnit(v.Type, v.Scale)
		name := cc.MeterTypeName(v.Type)
		if v.Type == 0x01 {
			if m, ok := meterNames[unit]; ok {
				name = m
			}
		} else {
			name += "_" + strings.ToLower(unit)
		}
		return "meter." + name, v.Value, unit, true
	case cc.NotificationReport:
		if v.V1Only || v.Type == 0 {
			return
		}
		on := v.Event != 0
		if v.Type == 0x06 { // access control: door/window open 0x16, closed 0x17
			switch v.Event {
			case 0x16:
				on = true
			case 0x17:
				on = false
			case 0x00:
			default:
				return
			}
		}
		return "notification." + cc.NotificationTypeName(v.Type), boolNum(on), "", true
	case cc.BatteryReport:
		level := int(v.Level)
		if v.Level == 0xFF {
			level = 0
		}
		return "battery", level, "%", true
	case cc.CentralSceneNotification:
		if last, seen := n.lastScene[src]; seen && last == v.Sequence {
			return
		}
		n.lastScene[src] = v.Sequence
		action := map[byte]string{0x00: "pressed", 0x03: "double", 0x02: "held"}[v.KeyAttribute]
		if action == "" {
			return
		}
		return fmt.Sprintf("scene.%d", v.Scene), action, "", true
	}
	return
}

func boolNum(b bool) int {
	if b {
		return 1
	}
	return 0
}

// wokeUp runs what waited for the node, interviews it if needed and sends it back to sleep.
func (n *network) wokeUp(ctx context.Context, id uint16) {
	n.mu.Lock()
	node := n.st.Nodes[id]
	pending := n.asleep[id]
	delete(n.asleep, id)
	again := node == nil || node.needsInterview()
	n.mu.Unlock()
	if again {
		n.interview(ctx, id)
	}
	for _, f := range pending {
		f(ctx)
	}
	if err := n.sendData(ctx, id, 0, cc.WakeUpNoMoreInformation()); err != nil {
		n.logf("node %d: %v", id, err)
	}
	n.mu.Lock()
	delete(n.awake, id)
	n.mu.Unlock()
}
