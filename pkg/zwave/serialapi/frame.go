// Package serialapi speaks the Silicon Labs Z-Wave Serial API (INS12350) to a controller
// over a serial port or TCP: frame layer, retransmissions and request/callback matching.
package serialapi

import (
	"errors"
	"fmt"
	"time"
)

// Frame start and control bytes.
const (
	SOF = 0x01
	ACK = 0x06
	NAK = 0x15
	CAN = 0x18
)

// FrameType is the type byte of a data frame.
type FrameType byte

const (
	TypeRequest  FrameType = 0x00
	TypeResponse FrameType = 0x01
)

func (t FrameType) String() string {
	switch t {
	case TypeRequest:
		return "REQ"
	case TypeResponse:
		return "RES"
	}
	return fmt.Sprintf("type(0x%02x)", byte(t))
}

// Frame is one Serial API data frame.
type Frame struct {
	Type    FrameType
	Func    byte
	Payload []byte
}

func (f Frame) String() string {
	return fmt.Sprintf("%s 0x%02x % x", f.Type, f.Func, f.Payload)
}

// MaxPayload is the largest payload a length byte can carry.
const MaxPayload = 255 - 3

// ErrPayloadTooLong is returned when a frame does not fit the length byte.
var ErrPayloadTooLong = errors.New("serialapi: payload too long")

// Checksum is the XOR of b, starting from 0xFF.
func Checksum(b []byte) byte {
	c := byte(0xFF)
	for _, x := range b {
		c ^= x
	}
	return c
}

// Encode returns the frame on the wire: SOF, length, type, function, payload, checksum.
func (f Frame) Encode() ([]byte, error) {
	if len(f.Payload) > MaxPayload {
		return nil, ErrPayloadTooLong
	}
	b := make([]byte, 0, len(f.Payload)+5)
	b = append(b, SOF, byte(len(f.Payload)+3), byte(f.Type), f.Func)
	b = append(b, f.Payload...)
	return append(b, Checksum(b[1:])), nil
}

// EventKind tells what the parser found in the stream.
type EventKind int

const (
	EventACK EventKind = iota + 1
	EventNAK
	EventCAN
	EventFrame    // a valid data frame, to be ACKed
	EventBadFrame // a data frame with a wrong checksum, to be NAKed
)

// Event is one item parsed from the byte stream.
type Event struct {
	Kind  EventKind
	Frame Frame
}

// DefaultFrameTimeout is how long a data frame may take to arrive after its SOF.
const DefaultFrameTimeout = 1500 * time.Millisecond

// Parser splits a byte stream into control bytes and data frames. It skips garbage,
// survives split reads and drops a frame that stays incomplete longer than Timeout.
type Parser struct {
	Timeout time.Duration // 0: DefaultFrameTimeout
	buf     []byte
	started time.Time // when the partial frame at buf[0] began (at most)
	last    time.Time // time of the last Feed
	Skipped int       // garbage bytes dropped so far
}

// Feed appends bytes read at now.
func (p *Parser) Feed(now time.Time, b []byte) {
	if len(p.buf) > 0 && p.buf[0] == SOF && !p.started.IsZero() {
		timeout := p.Timeout
		if timeout == 0 {
			timeout = DefaultFrameTimeout
		}
		if now.Sub(p.started) > timeout {
			// Stale partial frame: drop its SOF and rescan the rest.
			p.buf = p.buf[1:]
			p.Skipped++
			p.started = time.Time{}
		}
	}
	p.buf = append(p.buf, b...)
	p.last = now
	if p.started.IsZero() {
		p.started = now
	}
}

// Next returns the next complete event, or false when more bytes are needed.
func (p *Parser) Next() (Event, bool) {
	for len(p.buf) > 0 {
		switch p.buf[0] {
		case ACK:
			p.consume(1)
			return Event{Kind: EventACK}, true
		case NAK:
			p.consume(1)
			return Event{Kind: EventNAK}, true
		case CAN:
			p.consume(1)
			return Event{Kind: EventCAN}, true
		case SOF:
		default:
			p.consume(1)
			p.Skipped++
			continue
		}
		if len(p.buf) < 2 {
			return Event{}, false
		}
		n := int(p.buf[1])
		if n < 3 {
			p.consume(1)
			p.Skipped++
			continue
		}
		total := n + 2
		if len(p.buf) < total {
			return Event{}, false
		}
		raw := p.buf[:total]
		if Checksum(raw[1:total-1]) != raw[total-1] {
			p.consume(total)
			return Event{Kind: EventBadFrame}, true
		}
		f := Frame{
			Type:    FrameType(raw[2]),
			Func:    raw[3],
			Payload: append([]byte(nil), raw[4:total-1]...),
		}
		p.consume(total)
		return Event{Kind: EventFrame, Frame: f}, true
	}
	return Event{}, false
}

func (p *Parser) consume(n int) {
	p.buf = p.buf[n:]
	if len(p.buf) == 0 {
		p.buf = nil
		p.started = time.Time{}
		return
	}
	p.started = p.last
}
