package cloud

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"time"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
)

// Plugin actions the user lets the cloud call (a module's Plugin.getPlugin(id):action(...)
// :remote()): the list goes out like the dashboards, a call is checked and run like a cmd.

// appActionBytesMax bounds the app_actions list and one action's answer, encoded, below
// proto.MaxMessageSize: a bigger one is not sent cut, it is refused whole.
const appActionBytesMax = 60 << 10

var (
	appPluginRe = regexp.MustCompile(`^[@a-z0-9][a-z0-9@/._-]{0,127}$`)
	appNameRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

func (c *Client) offersAppActions() bool {
	return c.opts.AppActions != nil && c.opts.AppAction != nil
}

// appActionsMessage: the list to send; false when it could not be made (a Lua reload), not empty.
func (c *Client) appActionsMessage() (proto.AppActions, bool) {
	list := c.opts.AppActions()
	if list == nil {
		return proto.AppActions{}, false
	}
	if len(list) > proto.MaxAppActions {
		log.Printf("[Cloud] %d plugin actions for the cloud, it gets the first %d", len(list), proto.MaxAppActions)
		list = list[:proto.MaxAppActions]
	}
	// whole actions, in order: one that does not fit is left out, the next may still fit
	size := len(`{"type":"","actions":[]}`) + len(proto.TypeAppActions)
	fit := make([]proto.AppActionInfo, 0, len(list))
	for _, a := range list {
		b, err := json.Marshal(a)
		if err != nil || size+len(b)+1 > appActionBytesMax {
			log.Printf("[Cloud] plugin action %s %s left out of the cloud's list: over %d KB with the rest", a.Plugin, a.Name, appActionBytesMax>>10)
			continue
		}
		size += len(b) + 1
		fit = append(fit, a)
	}
	return proto.AppActions{Type: proto.TypeAppActions, Actions: fit}, true
}

// fitAppActionResult refuses an answer too big for one message, rather than send it cut.
func fitAppActionResult(a proto.AppAction, res proto.AppActionResult) proto.AppActionResult {
	res.Type, res.ID = proto.TypeAppActionResult, a.ID
	b, err := json.Marshal(res)
	if err == nil && len(b) <= appActionBytesMax {
		return res
	}
	log.Printf("[Cloud] plugin action %s %s: the answer is over %d KB, not sent", a.Plugin, a.Name, appActionBytesMax>>10)
	return proto.AppActionResult{Type: proto.TypeAppActionResult, ID: a.ID, Reason: proto.ReasonError,
		Message: fmt.Sprintf("Wynik akcji jest za duży (ponad %d KB).", appActionBytesMax>>10)}
}

// sendAppActionsIf sends the list, when changed is true only if it differs from the one last sent.
func (c *Client) sendAppActionsIf(t *tunnel, changed bool) {
	// made under the lock: two senders never send an older list after a newer one
	t.appActMu.Lock()
	defer t.appActMu.Unlock()
	m, ok := c.appActionsMessage()
	if !ok {
		return
	}
	b, _ := json.Marshal(m)
	if changed && bytes.Equal(b, t.appActOld) {
		return
	}
	if err := t.send(m); err != nil {
		log.Printf("[Cloud] plugin actions not sent: %v", err)
		return
	}
	t.appActOld = b
}

// watchAppActions sends the list again when it changed without a Lua reload (a plugin reloaded,
// an action allowed in its settings).
func (c *Client) watchAppActions(t *tunnel, done <-chan struct{}) {
	tick := time.NewTicker(c.opts.DashboardsEvery)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			c.sendAppActionsIf(t, true)
		}
	}
}

// AppActionsChanged sends the list of plugin actions again (after a Lua reload) when it changed.
func (c *Client) AppActionsChanged() {
	c.mu.Lock()
	t := c.tun
	c.mu.Unlock()
	if t != nil && t.appActs {
		c.sendAppActionsIf(t, true)
	}
}

// appAction answers one app_action. Like a cmd it runs on the read loop for the quick checks,
// counts against the connection's rate and commands in flight, and runs once per id.
func (c *Client) appAction(t *tunnel, a proto.AppAction, done <-chan struct{}) {
	send := func(res proto.AppActionResult) {
		res.Type = proto.TypeAppActionResult
		if err := t.send(res); err != nil {
			log.Printf("[Cloud] app_action_result %.64q not sent: %v", res.ID, err)
		}
	}
	answer := func(reason string) {
		id := a.ID
		if len(id) > cmdIDMax {
			id = id[:cmdIDMax]
		}
		send(proto.AppActionResult{ID: id, Reason: reason})
	}
	switch {
	case !cmdIDRe.MatchString(a.ID):
		answer(proto.ReasonInvalid)
		return
	case !cmdActorRe.MatchString(a.Actor.User) || !c.isMember(a.Actor.User):
		answer(proto.ReasonUnknownActor)
		return
	case !t.appActs || !appPluginRe.MatchString(a.Plugin) || !appNameRe.MatchString(a.Name):
		answer(proto.ReasonInvalid)
		return
	}
	now := c.clock()
	timeout := time.Duration(a.TimeoutMs) * time.Millisecond
	if a.TimeoutMs <= 0 {
		timeout = cmdTimeoutDefault
	}
	deadline := now.Add(min(timeout, cmdTimeoutMax))

	e, first := c.appActs.claim(a.ID)
	if !first {
		go func() { // a repeat: the first answer, once there is one
			select {
			case <-e.done:
				send(e.res)
			case <-done:
			}
		}()
		return
	}
	refuse := func(reason string) {
		res := proto.AppActionResult{Type: proto.TypeAppActionResult, ID: a.ID, Reason: reason}
		c.appActs.finish(a.ID, e, res, false)
		send(res)
	}
	if !t.cmdRate.allow(now) {
		refuse(proto.ReasonRateLimited)
		return
	}
	if t.cmdRunning.Add(1) > cmdInFlight {
		t.cmdRunning.Add(-1)
		refuse(proto.ReasonRateLimited)
		return
	}
	go func() {
		defer t.cmdRunning.Add(-1)
		var res proto.AppActionResult
		if !c.clock().Before(deadline) {
			res = proto.AppActionResult{Reason: proto.ReasonExpired}
		} else {
			res = c.opts.AppAction(a, deadline)
		}
		res = fitAppActionResult(a, res)
		c.appActs.finish(a.ID, e, res, true)
		send(res)
	}()
}
