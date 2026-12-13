package serialapi

import (
	"bytes"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// Frames from Z-Wave JS (MIT, Copyright (c) 2018-2024 AlCalzone) at commit
// a4e95585024b56ec7e3d7b342e204f6cb88b2519; each test names its file under packages/serial/src.
// Only the bytes and expected values were taken.

func zjsHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// zjsFrame parses one complete frame and checks it encodes back to the same bytes.
func zjsFrame(t *testing.T, raw []byte) Frame {
	t.Helper()
	var p Parser
	p.Feed(time.Time{}, raw)
	ev, ok := p.Next()
	if !ok || ev.Kind != EventFrame {
		t.Fatalf("% x: event %+v %v", raw, ev, ok)
	}
	if b, err := ev.Frame.Encode(); err != nil || !bytes.Equal(b, raw) {
		t.Fatalf("% x re-encoded as % x (%v)", raw, b, err)
	}
	return ev.Frame
}

// message/Message.test.ts, "actual messages from OZW".
func TestZJSFramesFromOZW(t *testing.T) {
	for _, s := range []string{"010900130302000025 0bca", "0105004704 2099", "010600460c0d328c", "010a00130303 8e0204 25400b"} {
		zjsFrame(t, zjsHex(t, stripSpaces(s)))
	}
	// the two SendData requests: node 3, command, tx options 0x25, callback id
	for _, c := range []struct {
		raw string
		req SendDataRequest
	}{
		{"010900130302000025 0bca", SendDataRequest{Node: 3, Command: []byte{0x00, 0x00}, TxOptions: 0x25, CallbackID: 0x0B}},
		{"010a00130303 8e0204 25400b", SendDataRequest{Node: 3, Command: []byte{0x8E, 0x02, 0x04}, TxOptions: 0x25, CallbackID: 0x40}},
	} {
		f := zjsFrame(t, zjsHex(t, stripSpaces(c.raw)))
		got, err := DecodeSendData(f.Payload, NodeID8)
		if err != nil || f.Func != FuncSendData || got.Node != c.req.Node || !bytes.Equal(got.Command, c.req.Command) ||
			got.TxOptions != c.req.TxOptions || got.CallbackID != c.req.CallbackID {
			t.Errorf("%s: %+v %v", c.raw, got, err)
		}
		if b, _ := EncodeSendData(c.req.Node, NodeID8, c.req.Command, c.req.TxOptions, c.req.CallbackID); !bytes.Equal(b, f.Payload) {
			t.Errorf("EncodeSendData % x, want % x", b, f.Payload)
		}
	}
}

// message/Message.test.ts: empty payload, the length byte limit and bad checksums.
func TestZJSFrameLimits(t *testing.T) {
	if b, _ := (Frame{Type: TypeRequest, Func: 0xFF}).Encode(); !bytes.Equal(b, []byte{0x01, 0x03, 0x00, 0xFF, 0x03}) {
		t.Errorf("empty payload: % x", b)
	}
	if b, err := (Frame{Type: TypeRequest, Func: 0xFF, Payload: make([]byte, 252)}).Encode(); err != nil || b[1] != 0xFF {
		t.Errorf("252-byte payload: %v", err)
	}
	if _, err := (Frame{Type: TypeRequest, Func: 0xFF, Payload: make([]byte, 253)}).Encode(); !errors.Is(err, ErrPayloadTooLong) {
		t.Errorf("253-byte payload: %v", err)
	}
	for _, raw := range [][]byte{{0x01, 0x03, 0x00, 0x00, 0x00}, {0x01, 0x05, 0x00, 0x47, 0x04, 0x20, 0x98}} {
		var p Parser
		p.Feed(time.Time{}, raw)
		if ev, ok := p.Next(); !ok || ev.Kind != EventBadFrame {
			t.Errorf("% x: %+v %v", raw, ev, ok)
		}
	}
}

// serialapi/application/BridgeApplicationCommandRequest.test.ts: a frame without RSSI
// (zwave-js issue 4335); a zero-length multicast mask ends it.
func TestZJSBridgeCommandWithoutRSSI(t *testing.T) {
	f := zjsFrame(t, zjsHex(t, "011200a80001020a320221340000000000000069"))
	a, err := DecodeAppCommandBridge(f.Payload, NodeID8)
	if err != nil || f.Func != FuncApplicationCommandHandlerBridge || a.RxStatus != 0 || a.Dest != 1 || a.Source != 2 ||
		!bytes.Equal(a.Command, zjsHex(t, "32022134000000000000")) || a.HasRSSI {
		t.Errorf("%+v %v", a, err)
	}
}

// serialapi/network-mgmt/SetLearnModeMessages.test.ts: callback id, status, node id (8 or
// 16 bits), length. The layout is the one DecodeLearnStatus reads for AddNode/RemoveNode.
func TestZJSLearnModeCallbackNodeID(t *testing.T) {
	for _, c := range []struct {
		raw        string
		t          NodeIDType
		cb, status byte
	}{
		{"010800508c0100190033", NodeID16, 0x8C, 0x01},
		{"0107005001051900b5", NodeID8, 0x01, 0x05},
	} {
		f := zjsFrame(t, zjsHex(t, c.raw))
		s, err := DecodeLearnStatus(f.Payload, c.t)
		if err != nil || s.CallbackID != c.cb || s.Status != c.status || s.NodeID != 25 {
			t.Errorf("%s: %+v %v", c.raw, s, err)
		}
	}
}

// serialapi/capability/SerialAPISetupMessages.test.ts, SDK 7.19.1 and later: the extended
// bitmask starts at subcommand 1.
func TestZJSSetupSupportedExtendedMask(t *testing.T) {
	f := zjsFrame(t, zjsHex(t, "0116010b01ff8b8001800000008000000000000000800097"))
	subs, err := DecodeSetupSupported(f.Payload, false)
	slices.Sort(subs)
	if want := []byte{0x01, 0x02, 0x04, 0x08, 0x10, 0x11, 0x20, 0x40, 0x80}; err != nil || !bytes.Equal(subs, want) {
		t.Errorf("% x (%v), want % x", subs, err, want)
	}
}

// Same file, SDK before 7.19.1: the stick shifts the extended bitmask by one bit (bit 1 is
// subcommand 1). Read as the newer layout it would add 0x03, 0x05, 0x12... and miss 0x01.
func TestZJSSetupSupportedPre7191MaskShifted(t *testing.T) {
	f := zjsFrame(t, zjsHex(t, "0116010b01fe160103000100000001000000000000000109"))
	subs, err := DecodeSetupSupported(f.Payload, true)
	slices.Sort(subs)
	if want := []byte{0x01, 0x02, 0x04, 0x08, 0x10, 0x11, 0x20, 0x40, 0x80}; err != nil || !bytes.Equal(subs, want) {
		t.Errorf("% x (%v), want % x", subs, err, want)
	}
}

func stripSpaces(s string) string { return strings.ReplaceAll(s, " ", "") }
