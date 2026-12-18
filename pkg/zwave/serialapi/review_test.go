package serialapi

import (
	"errors"
	"testing"
	"time"
)

// FuzzSerialFrame: the frame parser and every payload decoder take hostile bytes from the
// stick (or a TCP peer) without panicking, in both node id widths.
func FuzzSerialFrame(f *testing.F) {
	ok, _ := Frame{Type: TypeRequest, Func: FuncApplicationCommandHandler, Payload: []byte{0, 5, 3, 0x25, 0x03, 0xFF}}.Encode()
	f.Add(ok, []byte{0, 5, 3, 0x25, 0x03, 0xFF})
	f.Add([]byte{SOF, 0x03, 0x00, 0x13, 0xEF, ACK, NAK, CAN, SOF}, []byte{0x01, 0x03, 0x00, 0x05, 0x02})
	f.Add([]byte{SOF, 0xFF, 0x00}, []byte{0x00, 0x00, 0x05, 0x01, 0x02})
	f.Add([]byte{}, EncodeLearnStatus(LearnStatus{CallbackID: 1, Status: LearnAddingEndDev, NodeID: 300,
		Info: &NodeInfo{Generic: 0x10, Supported: []byte{0x25, 0xEF, 0x20}}}, NodeID16))
	f.Add([]byte{}, EncodeAppUpdate(AppUpdate{Status: UpdateNodeInfoReceived, NodeID: 4,
		Info: NodeInfo{Generic: 0x10, Supported: []byte{0x25}}}, NodeID8))
	f.Fuzz(func(t *testing.T, stream, p []byte) {
		var ps Parser
		now := time.Unix(0, 0)
		ps.Feed(now, stream)
		ps.Feed(now.Add(time.Second), stream)
		for i := 0; i < 1000; i++ {
			if _, more := ps.Next(); !more {
				break
			}
		}
		for _, w := range []NodeIDType{NodeID8, NodeID16} {
			DecodeAppCommand(p, w)
			DecodeAppCommandBridge(p, w)
			DecodeAppUpdate(p, w)
			DecodeLearnStatus(p, w)
			DecodeSendData(p, w)
			DecodeMemoryID(p, w)
			ReadNodeID(p, w)
		}
		DecodeTxReport(p)
		DecodeInitData(p)
		DecodeCapabilities(p)
		DecodeControllerCapabilities(p)
		DecodeSetupGetRegion(p)
		DecodeSetupSupported(p, false)
		DecodeSetupSupported(p, true)
		DecodeSetupSet(p, SetupSetRFRegion)
		DecodeLongRangeNodes(p)
		DecodeNodeProtocolInfo(p)
		DecodeProtocolVersion(p)
		DecodeVersion(p)
		DecodeStarted(p)
	})
}

// A RES that comes after its call timed out belongs to that call. The next call of the same
// function (GetNodeProtocolInfo for another node, say) must not take it as its own answer.
func TestReviewStaleResponseNotTakenByNextCall(t *testing.T) {
	cfg := testConfig()
	cfg.ResponseTimeout = 50 * time.Millisecond
	c, p := newPeer(t, cfg)

	first := doAsync(c, Call{Func: FuncGetNodeProtocolInfo, Payload: []byte{5}, WantResponse: true})
	p.frame()
	p.write(ACK)
	if r := get(t, first); !errors.Is(r.err, ErrResponseTimeout) {
		t.Fatalf("first call: %v", r.err)
	}

	second := doAsync(c, Call{Func: FuncGetNodeProtocolInfo, Payload: []byte{7}, WantResponse: true})
	p.frame()
	p.write(ACK)
	p.send(Frame{Type: TypeResponse, Func: FuncGetNodeProtocolInfo, Payload: []byte{0x53, 0x9C, 0x01, 0x04, 0x10, 0x01}}) // node 5, late
	p.send(Frame{Type: TypeResponse, Func: FuncGetNodeProtocolInfo, Payload: []byte{0xD3, 0x9C, 0x01, 0x04, 0x07, 0x01}}) // node 7
	if r := get(t, second); r.err != nil || r.res.Payload[0] != 0xD3 {
		t.Fatalf("second call took % x (node 5's late answer), %v", r.res.Payload, r.err)
	}
}

// After a timeout with no late answer, a call once the window passed gets its own response.
func TestStaleWindowEnds(t *testing.T) {
	cfg := testConfig()
	cfg.ResponseTimeout = 50 * time.Millisecond
	c, p := newPeer(t, cfg)

	first := doAsync(c, Call{Func: FuncGetNodeProtocolInfo, Payload: []byte{5}, WantResponse: true})
	p.frame()
	p.write(ACK)
	if r := get(t, first); !errors.Is(r.err, ErrResponseTimeout) {
		t.Fatalf("first call: %v", r.err)
	}
	time.Sleep(2 * cfg.ResponseTimeout)

	second := doAsync(c, Call{Func: FuncGetNodeProtocolInfo, Payload: []byte{7}, WantResponse: true})
	p.frame()
	p.write(ACK)
	p.send(Frame{Type: TypeResponse, Func: FuncGetNodeProtocolInfo, Payload: []byte{0xD3, 0x9C, 0x01, 0x04, 0x07, 0x01}})
	if r := get(t, second); r.err != nil || r.res.Payload[0] != 0xD3 {
		t.Fatalf("second call: % x, %v", r.res.Payload, r.err)
	}
}
