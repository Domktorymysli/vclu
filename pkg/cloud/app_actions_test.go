package cloud

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
)

// fakeActions stands in for PluginSandbox:remoteActions() and _callRemote.
type fakeActions struct {
	mu     sync.Mutex
	list   []proto.AppActionInfo
	got    []proto.AppAction
	runs   atomic.Int32
	listed atomic.Int32
	block  chan struct{} // when set, a call waits for it
}

func (a *fakeActions) actions() []proto.AppActionInfo {
	a.listed.Add(1)
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.list)
}

func (a *fakeActions) set(list []proto.AppActionInfo) {
	a.mu.Lock()
	a.list = list
	a.mu.Unlock()
}

func (a *fakeActions) call(act proto.AppAction, _ time.Time) proto.AppActionResult {
	a.runs.Add(1)
	if a.block != nil {
		<-a.block
	}
	a.mu.Lock()
	a.got = append(a.got, act)
	a.mu.Unlock()
	if act.Name == "big" {
		return proto.AppActionResult{OK: true, Result: map[string]any{"text": strings.Repeat("x", appActionBytesMax)}}
	}
	if act.Name == "clear_all" && !act.Confirmed {
		return proto.AppActionResult{Reason: proto.ReasonConfirm, Message: "Potwierdź polecenie."}
	}
	return proto.AppActionResult{OK: true, Result: map[string]any{"text": "Dodano " + act.Params["item"].(string)}}
}

func withActions(a *fakeActions) func(c *Client) {
	return func(c *Client) {
		c.opts.AppActions = a.actions
		c.opts.AppAction = a.call
		c.opts.DashboardsEvery = 20 * time.Millisecond
	}
}

func readActions(t *testing.T, conn *fakeConn) proto.AppActions {
	t.Helper()
	var m proto.AppActions
	if err := conn.read(t, proto.TypeAppActions).Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func sendAppAction(t *testing.T, conn *fakeConn, a proto.AppAction) {
	t.Helper()
	a.Type = proto.TypeAppAction
	if a.Actor.User == "" {
		a.Actor.User = "cloud:7"
	}
	if a.Plugin == "" {
		a.Plugin = "@vclu/zakupy"
	}
	if a.Name == "" {
		a.Name = "add"
	}
	if err := proto.Write(conn.ctrl, a); err != nil {
		t.Fatal(err)
	}
}

func readAppResult(t *testing.T, conn *fakeConn) proto.AppActionResult {
	t.Helper()
	var r proto.AppActionResult
	if err := conn.read(t, proto.TypeAppActionResult).Decode(&r); err != nil {
		t.Fatal(err)
	}
	return r
}

var zakupyAdd = proto.AppActionInfo{Plugin: "@vclu/zakupy", Name: "add", Description: map[string]any{"pl": "Dodaj"},
	Params: map[string]proto.AppActionParam{"item": {Type: "string", Required: true}}}

func TestAppActionsListAfterWelcomeAndOnChange(t *testing.T) {
	f := newFakeCloud(t)
	acts := &fakeActions{list: []proto.AppActionInfo{zakupyAdd}}
	c, conn := connectWith(t, f, withActions(acts))
	if !slices.Contains(conn.hello.Caps, proto.CapAppActions) {
		t.Fatalf("hello caps %v, no %s", conn.hello.Caps, proto.CapAppActions)
	}
	if m := readActions(t, conn); len(m.Actions) != 1 || m.Actions[0].Name != "add" || !m.Actions[0].Params["item"].Required {
		t.Fatalf("list after welcome = %+v", m)
	}
	// a change without a reload goes out on its own; after a reload too
	acts.set([]proto.AppActionInfo{zakupyAdd, {Plugin: "@vclu/zakupy", Name: "clear_all", Description: "Wyczyść", Confirm: true, Roles: []string{"admin"}}})
	if m := readActions(t, conn); len(m.Actions) != 2 || !m.Actions[1].Confirm || m.Actions[1].Roles[0] != "admin" {
		t.Fatalf("changed list = %+v", m)
	}
	acts.set([]proto.AppActionInfo{})
	c.AppActionsChanged()
	if m := readActions(t, conn); m.Actions == nil || len(m.Actions) != 0 {
		t.Fatalf("emptied list = %+v (an empty list, not null)", m)
	}
	// a list that could not be made (a Lua reload) is not sent as empty
	acts.set(nil)
	n := acts.listed.Load()
	c.AppActionsChanged()
	eventually(t, "the list asked again", func() bool { return acts.listed.Load() > n })
	acts.set([]proto.AppActionInfo{zakupyAdd})
	if m := readActions(t, conn); len(m.Actions) != 1 {
		t.Fatalf("after a failed list = %+v, want the next good one", m)
	}
}

func TestAppActionsNotOffered(t *testing.T) {
	// only one of the two options: nothing offered
	f := newFakeCloud(t)
	_, conn := connectWith(t, f, func(c *Client) {
		c.opts.AppActions = func() []proto.AppActionInfo { return []proto.AppActionInfo{zakupyAdd} }
	})
	if slices.Contains(conn.hello.Caps, proto.CapAppActions) {
		t.Errorf("offered without AppAction: %v", conn.hello.Caps)
	}

	// offered, not enabled by the cloud: no list, a call is refused
	f = newFakeCloud(t)
	f.enable = func(caps []string) []string {
		return slices.DeleteFunc(slices.Clone(caps), func(c string) bool { return c == proto.CapAppActions })
	}
	acts := &fakeActions{list: []proto.AppActionInfo{zakupyAdd}}
	_, conn = connectWith(t, f, withActions(acts))
	sendAppAction(t, conn, proto.AppAction{ID: "a1", Params: map[string]any{"item": "mleko"}})
	if r := readAppResult(t, conn); r.OK || r.Reason != proto.ReasonInvalid || acts.runs.Load() != 0 {
		t.Errorf("not enabled = %+v, runs %d", r, acts.runs.Load())
	}
	roundTrip(t, conn)
	time.Sleep(50 * time.Millisecond) // a few of the watch's ticks, had it started
	if n := acts.listed.Load(); n != 0 {
		t.Errorf("the list was made %d times although the cloud did not enable it", n)
	}
}

func TestAppActionChecksAndResult(t *testing.T) {
	f := newFakeCloud(t)
	acts := &fakeActions{list: []proto.AppActionInfo{zakupyAdd}}
	_, conn := connectWith(t, f, withActions(acts))
	readActions(t, conn)
	for _, tc := range []struct {
		a    proto.AppAction
		want string
	}{
		{proto.AppAction{ID: ""}, proto.ReasonInvalid},
		{proto.AppAction{ID: strings.Repeat("x", 65)}, proto.ReasonInvalid},
		{proto.AppAction{ID: "b1", Actor: proto.Actor{User: "anna"}}, proto.ReasonUnknownActor},
		{proto.AppAction{ID: "b2", Plugin: "Zakupy!"}, proto.ReasonInvalid},
		{proto.AppAction{ID: "b3", Name: "Add"}, proto.ReasonInvalid},
		{proto.AppAction{ID: "b4", Name: strings.Repeat("a", 65)}, proto.ReasonInvalid},
	} {
		sendAppAction(t, conn, tc.a)
		if r := readAppResult(t, conn); r.OK || r.Reason != tc.want {
			t.Errorf("%+v = %+v, want %s", tc.a, r, tc.want)
		}
	}
	if acts.runs.Load() != 0 {
		t.Fatalf("refused calls ran: %d", acts.runs.Load())
	}

	sendAppAction(t, conn, proto.AppAction{ID: "ok-1", Params: map[string]any{"item": "mleko"},
		Actor: proto.Actor{User: "cloud:7", Roles: []string{"domownicy"}}})
	r := readAppResult(t, conn)
	if !r.OK || r.ID != "ok-1" || r.Result.(map[string]any)["text"] != "Dodano mleko" {
		t.Errorf("result = %+v", r)
	}
	sendAppAction(t, conn, proto.AppAction{ID: "ok-2", Name: "clear_all"})
	if r := readAppResult(t, conn); r.OK || r.Reason != proto.ReasonConfirm || r.Message == "" {
		t.Errorf("confirm = %+v", r)
	}
	acts.mu.Lock()
	if len(acts.got) != 2 || acts.got[0].Actor.Roles[0] != "domownicy" || acts.got[0].Params["item"] != "mleko" {
		t.Errorf("AppAction got %+v", acts.got)
	}
	acts.mu.Unlock()
}

func TestAppActionOncePerID(t *testing.T) {
	f := newFakeCloud(t)
	acts := &fakeActions{list: []proto.AppActionInfo{zakupyAdd}, block: make(chan struct{})}
	_, conn := connectWith(t, f, withActions(acts))
	readActions(t, conn)
	sendAppAction(t, conn, proto.AppAction{ID: "dup", Params: map[string]any{"item": "mleko"}})
	sendAppAction(t, conn, proto.AppAction{ID: "dup", Params: map[string]any{"item": "mleko"}}) // a retry while it runs
	eventually(t, "the first call running", func() bool { return acts.runs.Load() == 1 })
	close(acts.block)
	for range 2 {
		if r := readAppResult(t, conn); !r.OK || r.ID != "dup" {
			t.Errorf("answer = %+v", r)
		}
	}
	sendAppAction(t, conn, proto.AppAction{ID: "dup", Params: map[string]any{"item": "mleko"}}) // later: the same answer
	if r := readAppResult(t, conn); !r.OK {
		t.Errorf("repeat later = %+v", r)
	}
	if n := acts.runs.Load(); n != 1 {
		t.Errorf("ran %d times, want once", n)
	}
}

func TestAppActionExpiredAndRate(t *testing.T) {
	f := newFakeCloud(t)
	clk := &stepClock{t: time.Date(2026, 11, 30, 18, 0, 0, 0, time.UTC)}
	acts := &fakeActions{list: []proto.AppActionInfo{zakupyAdd}}
	_, conn := connectWith(t, f, func(c *Client) {
		withActions(acts)(c)
		c.clock = clk.now
	})
	readActions(t, conn)
	// the clock moves an hour between the read and the run: past the deadline nothing runs
	clk.mu.Lock()
	clk.step = time.Hour
	clk.mu.Unlock()
	sendAppAction(t, conn, proto.AppAction{ID: "late", Params: map[string]any{"item": "x"}})
	if r := readAppResult(t, conn); r.Reason != proto.ReasonExpired || acts.runs.Load() != 0 {
		t.Errorf("late = %+v, runs %d", r, acts.runs.Load())
	}
	clk.mu.Lock()
	clk.step = 0
	clk.mu.Unlock()
	// actions share the connection's command rate
	for i := range cmdRate + 1 {
		sendAppAction(t, conn, proto.AppAction{ID: "r" + string(rune('a'+i)), Params: map[string]any{"item": "x"}})
	}
	limited := 0
	for range cmdRate + 1 {
		if r := readAppResult(t, conn); r.Reason == proto.ReasonRateLimited {
			limited++
		}
	}
	if limited == 0 {
		t.Error("no call rate limited")
	}
}

// An answer or a list too big for one message is refused or ends whole, never sent cut.
func TestAppActionSizeLimits(t *testing.T) {
	f := newFakeCloud(t)
	var list []proto.AppActionInfo
	for i := range 40 { // ~2 KB each: over the limit together
		list = append(list, proto.AppActionInfo{Plugin: "@vclu/zakupy", Name: fmt.Sprintf("a%02d", i),
			Description: strings.Repeat("d", 2000)})
	}
	acts := &fakeActions{list: list}
	_, conn := connectWith(t, f, withActions(acts))
	m := readActions(t, conn)
	b, _ := json.Marshal(m)
	if len(m.Actions) == 0 || len(m.Actions) >= len(list) || len(b) > appActionBytesMax {
		t.Fatalf("list of %d actions, %d bytes; want fewer than %d within %d", len(m.Actions), len(b), len(list), appActionBytesMax)
	}
	for i, a := range m.Actions {
		if a.Name != list[i].Name || a.Description != list[i].Description {
			t.Fatalf("action %d = %s, want the list's own, in order", i, a.Name)
		}
	}
	checkHugeActionLeftOut(t, conn, acts)

	sendAppAction(t, conn, proto.AppAction{ID: "big-1", Name: "big"})
	r := readAppResult(t, conn)
	if r.OK || r.Reason != proto.ReasonError || r.Result != nil || !strings.Contains(r.Message, "za duży") || r.ID != "big-1" {
		t.Errorf("big answer = %+v", r)
	}
	// the refusal is what a repeat gets, and the connection goes on
	sendAppAction(t, conn, proto.AppAction{ID: "big-1", Name: "big"})
	if r := readAppResult(t, conn); r.Reason != proto.ReasonError {
		t.Errorf("repeat = %+v", r)
	}
	sendAppAction(t, conn, proto.AppAction{ID: "small", Params: map[string]any{"item": "mleko"}})
	if r := readAppResult(t, conn); !r.OK {
		t.Errorf("after the big one = %+v", r)
	}
}

// checkHugeActionLeftOut: an action too big alone is left out, the smaller ones after it still go.
func checkHugeActionLeftOut(t *testing.T, conn *fakeConn, acts *fakeActions) {
	t.Helper()
	huge := proto.AppActionInfo{Plugin: "@vclu/zakupy", Name: "huge", Description: strings.Repeat("h", appActionBytesMax)}
	acts.set([]proto.AppActionInfo{zakupyAdd, huge, {Plugin: "@vclu/zakupy", Name: "after", Description: "Po"}})
	m := readActions(t, conn)
	var names []string
	for _, a := range m.Actions {
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "add,after" {
		t.Errorf("list with a huge action = %v, want add,after", names)
	}
}
