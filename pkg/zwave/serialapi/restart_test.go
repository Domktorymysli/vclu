package serialapi

import (
	"errors"
	"testing"
	"time"
)

// A stick that restarts (SerialAPIStarted) forgets the transaction in progress: the call
// fails at once instead of waiting out its callback, and node ids are 8-bit again.
func TestRestartFailsCallInProgress(t *testing.T) {
	c, p := newPeer(t, testConfig())
	c.SetNodeIDType(NodeID16)
	id := c.NextCallbackID()
	ch := doAsync(c, Call{Func: FuncSendData, Payload: []byte{0, 5, 2, 0x25, 0x02, TxDefault, id}, WantResponse: true,
		ResponseOK: ResponseTrue, Callback: MatchCallback(FuncSendData, id)})
	p.frame()
	p.write(ACK)
	p.send(Frame{Type: TypeResponse, Func: FuncSendData, Payload: []byte{1}})
	started := Frame{Type: TypeRequest, Func: FuncSerialAPIStarted, Payload: EncodeStarted(Started{Generic: 0x02})}
	p.send(started)
	if r := get(t, ch); !errors.Is(r.err, ErrRestarted) {
		t.Fatalf("call during a restart: %v", r.err)
	}
	if c.NodeIDType() != NodeID8 {
		t.Fatal("node id type kept across the restart")
	}
	select {
	case f := <-c.Unsolicited():
		if f.Func != FuncSerialAPIStarted {
			t.Fatalf("unsolicited %v", f)
		}
	case <-time.After(wait):
		t.Fatal("the restart is not passed on")
	}
}
