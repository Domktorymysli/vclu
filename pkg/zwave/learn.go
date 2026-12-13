package zwave

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/cc"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
)

// learnTimeout ends an inclusion or exclusion nobody finished.
const learnTimeout = 60 * time.Second

// learning is an inclusion or exclusion in progress; n.mu guards it.
type learning struct {
	exclude bool
	mode    string
	node    uint16
	info    *sa.NodeInfo
	timer   *time.Timer
}

func (n *network) include(ctx context.Context, mode string) error {
	flags := byte(sa.AddNodeAny | sa.AddNodeFlagNWI)
	switch mode {
	case "", "default", "insecure":
	case "lr":
		if n.region != "eu_lr" && n.region != "us_lr" {
			return errors.New("zwave: Long Range inclusion needs region eu_lr or us_lr")
		}
		flags = sa.AddNodeAny | sa.AddNodeFlagLR
	default:
		return fmt.Errorf("zwave: unknown inclusion mode %q", mode)
	}
	return n.startLearn(ctx, &learning{mode: mode}, sa.FuncAddNodeToNetwork, flags)
}

func (n *network) exclude(ctx context.Context) error {
	return n.startLearn(ctx, &learning{exclude: true}, sa.FuncRemoveNodeFromNetwork, sa.RemoveNodeAny|sa.RemoveNodeFlagNWE)
}

func (n *network) startLearn(ctx context.Context, l *learning, fn, mode byte) error {
	conn := n.currentConn()
	if conn == nil {
		return errNotConnected
	}
	n.mu.Lock()
	busy := n.learn != nil
	if !busy {
		n.learn = l
	}
	n.mu.Unlock()
	if busy {
		return errors.New("zwave: inclusion or exclusion already running")
	}
	cid := conn.NextCallbackID()
	_, cb, err := conn.Do(ctx, sa.Call{Func: fn, Payload: sa.EncodeLearnMode(mode, cid),
		Callback: sa.MatchCallback(fn, cid), CallbackTimeout: 10 * time.Second})
	if err == nil {
		var st sa.LearnStatus
		if st, err = sa.DecodeLearnStatus(cb.Payload, conn.NodeIDType()); err == nil && st.Status != sa.LearnReady {
			err = fmt.Errorf("zwave: controller not ready (status %d)", st.Status)
		}
	}
	if err != nil {
		n.mu.Lock()
		n.learn = nil
		n.mu.Unlock()
		return err
	}
	l.timer = time.AfterFunc(learnTimeout, func() {
		n.enqueue(func(ctx context.Context) {
			n.mu.Lock()
			stale := n.learn == l && l.node == 0
			n.mu.Unlock()
			if stale {
				n.stopLearn(ctx)
			}
		})
	})
	state := "including"
	if l.exclude {
		state = "excluding"
	}
	n.emit("inclusion", map[string]any{"state": state})
	return nil
}

// stopLearn ends inclusion or exclusion mode on the stick.
func (n *network) stopLearn(ctx context.Context) error {
	n.mu.Lock()
	l := n.learn
	n.learn = nil
	n.mu.Unlock()
	if l == nil {
		return nil
	}
	if l.timer != nil {
		l.timer.Stop()
	}
	conn := n.currentConn()
	if conn == nil {
		return errNotConnected
	}
	fn, stop := byte(sa.FuncAddNodeToNetwork), byte(sa.AddNodeStop)
	if l.exclude {
		fn, stop = sa.FuncRemoveNodeFromNetwork, sa.RemoveNodeStop
	}
	err := conn.Send(ctx, fn, sa.EncodeLearnMode(stop, 0))
	n.emit("inclusion", map[string]any{"state": "stopped"})
	return err
}

// handleLearn takes the statuses the stick sends after Ready; runs on the reader.
func (n *network) handleLearn(f sa.Frame) {
	conn := n.currentConn()
	if conn == nil {
		return
	}
	st, err := sa.DecodeLearnStatus(f.Payload, conn.NodeIDType())
	if err != nil {
		n.logf("learn status: %v", err)
		return
	}
	n.mu.Lock()
	l := n.learn
	if l == nil {
		n.mu.Unlock()
		return
	}
	if (st.Status == sa.LearnAddingEndDev || st.Status == sa.LearnAddingCtrl) && st.NodeID != 0 {
		l.node, l.info = st.NodeID, st.Info
	}
	node := l.node
	n.mu.Unlock()

	switch {
	case st.Status == sa.LearnFailed:
		n.logf("inclusion or exclusion failed")
		n.enqueue(func(ctx context.Context) { n.stopLearn(ctx) })
	case !l.exclude && (st.Status == sa.LearnProtocolDone || st.Status == sa.LearnDone) && node != 0:
		n.enqueue(func(ctx context.Context) { n.finishInclusion(ctx, l) })
	case l.exclude && st.Status == sa.LearnDone:
		n.enqueue(func(ctx context.Context) { n.finishExclusion(ctx, l) })
	}
}

func (n *network) finishInclusion(ctx context.Context, l *learning) {
	n.mu.Lock()
	if n.learn != l {
		n.mu.Unlock()
		return
	}
	id, info := l.node, l.info
	node := n.node(id)
	node.Interviewed = false
	if info != nil {
		node.Basic, node.Generic, node.Specific = info.Basic, info.Generic, info.Specific
		node.Classes = map[byte]byte{}
		for _, c := range info.Supported {
			node.Classes[c] = 0
		}
	}
	_, s2 := node.Classes[cc.Security2]
	// a device answers during its inclusion, sleeping or not
	n.awake[id] = true
	n.mu.Unlock()
	n.stopLearn(ctx)
	n.save()
	n.logf("node %d included", id)
	if s2 && l.mode != "insecure" {
		// TODO(#411 S2): bootstrapping; until then the device joins without keys
		n.logf("node %d asks for S2, not supported yet: included without security", id)
	}
	n.emit("included", map[string]any{"node": id})
	n.interview(ctx, id)
	n.mu.Lock()
	delete(n.awake, id)
	n.mu.Unlock()
}

func (n *network) finishExclusion(ctx context.Context, l *learning) {
	n.mu.Lock()
	if n.learn != l {
		n.mu.Unlock()
		return
	}
	id := l.node
	n.mu.Unlock()
	n.stopLearn(ctx)
	if id == 0 {
		return
	}
	n.forget(id)
	n.logf("node %d excluded", id)
}

// forget drops a node that left the network.
func (n *network) forget(id uint16) {
	n.mu.Lock()
	delete(n.st.Nodes, id)
	delete(n.asleep, id)
	delete(n.awake, id)
	n.mu.Unlock()
	n.save()
	n.emit("excluded", map[string]any{"node": id})
}

func (n *network) removeFailed(ctx context.Context, id uint16) error {
	conn := n.currentConn()
	if conn == nil {
		return errNotConnected
	}
	cid := conn.NextCallbackID()
	_, cb, err := conn.Do(ctx, sa.Call{Func: sa.FuncRemoveFailedNode,
		Payload: sa.EncodeRemoveFailedNode(id, conn.NodeIDType(), cid), WantResponse: true,
		ResponseOK: func(f sa.Frame) bool { return len(f.Payload) > 0 && f.Payload[0] == sa.RemoveFailedStarted },
		Callback:   sa.MatchCallback(sa.FuncRemoveFailedNode, cid)})
	if errors.Is(err, sa.ErrRejected) {
		return fmt.Errorf("zwave: node %d is not failed (it still answers) or unknown", id)
	}
	if err != nil {
		return err
	}
	if len(cb.Payload) < 2 || cb.Payload[1] != sa.RemoveFailedNodeRemoved {
		return fmt.Errorf("zwave: node %d not removed", id)
	}
	n.forget(id)
	return nil
}

// answerDSK takes the user's PIN for an S2 inclusion.
func (n *network) answerDSK(a args) error {
	// TODO(#411 S2): hand the PIN to the bootstrapping in progress
	return errors.New("zwave: S2 inclusion is not supported yet")
}
