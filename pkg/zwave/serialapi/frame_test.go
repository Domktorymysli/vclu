package serialapi

import (
	"bytes"
	"testing"
	"time"
)

func TestChecksumAndEncode(t *testing.T) {
	// GetCapabilities request as in the spec examples: 01 03 00 07 FB.
	raw, err := Frame{Type: TypeRequest, Func: FuncGetCapabilities}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{0x01, 0x03, 0x00, 0x07, 0xFB}; !bytes.Equal(raw, want) {
		t.Fatalf("got % x, want % x", raw, want)
	}
	if Checksum([]byte{0x03, 0x00, 0x07}) != 0xFB {
		t.Fatal("checksum")
	}
	if _, err := (Frame{Payload: make([]byte, MaxPayload+1)}).Encode(); err != ErrPayloadTooLong {
		t.Fatalf("too long: %v", err)
	}
}

func collect(p *Parser) []Event {
	var evs []Event
	for {
		ev, ok := p.Next()
		if !ok {
			return evs
		}
		evs = append(evs, ev)
	}
}

func TestParserGarbageAndSplitReads(t *testing.T) {
	f := Frame{Type: TypeResponse, Func: FuncGetVersion, Payload: []byte{1, 2, 3}}
	raw, _ := f.Encode()
	stream := append([]byte{0xAA, 0x00, 0x7F}, raw...)
	stream = append(stream, ACK, 0x33, NAK, CAN)
	stream = append(stream, raw...)

	var p Parser
	now := time.Unix(0, 0)
	var evs []Event
	for _, b := range stream { // one byte per read
		p.Feed(now, []byte{b})
		evs = append(evs, collect(&p)...)
	}
	kinds := []EventKind{EventFrame, EventACK, EventNAK, EventCAN, EventFrame}
	if len(evs) != len(kinds) {
		t.Fatalf("events %+v", evs)
	}
	for i, k := range kinds {
		if evs[i].Kind != k {
			t.Fatalf("event %d: %v, want %v", i, evs[i].Kind, k)
		}
	}
	if evs[0].Frame.Func != FuncGetVersion || !bytes.Equal(evs[4].Frame.Payload, []byte{1, 2, 3}) {
		t.Fatalf("frame %+v", evs[0].Frame)
	}
	if p.Skipped != 4 {
		t.Fatalf("skipped %d", p.Skipped)
	}
}

func TestParserBadChecksumThenResync(t *testing.T) {
	good, _ := Frame{Type: TypeRequest, Func: FuncApplicationCommandHandler, Payload: []byte{0, 2, 1, 0x20}}.Encode()
	bad := append([]byte(nil), good...)
	bad[len(bad)-1] ^= 0x55
	var p Parser
	p.Feed(time.Unix(0, 0), append(append(bad, 0x01, 0x01), good...)) // bad frame, SOF with invalid length, good frame
	evs := collect(&p)
	if len(evs) != 2 || evs[0].Kind != EventBadFrame || evs[1].Kind != EventFrame {
		t.Fatalf("events %+v", evs)
	}
}

func TestParserDropsStalePartialFrame(t *testing.T) {
	good, _ := Frame{Type: TypeResponse, Func: FuncGetInitData, Payload: []byte{9}}.Encode()
	p := Parser{Timeout: time.Second}
	t0 := time.Unix(100, 0)
	p.Feed(t0, []byte{SOF, 0x20, 0x00}) // promises 0x20 bytes, never sends them
	if evs := collect(&p); len(evs) != 0 {
		t.Fatalf("early %+v", evs)
	}
	p.Feed(t0.Add(2*time.Second), good)
	evs := collect(&p)
	if len(evs) != 1 || evs[0].Kind != EventFrame || evs[0].Frame.Func != FuncGetInitData {
		t.Fatalf("events %+v", evs)
	}
}
