package serialapi

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// peer is a scripted stick on the other end of a pipe.
type peer struct {
	t        *testing.T
	rw       net.Conn
	wmu      sync.Mutex
	frames   chan Frame
	controls chan EventKind
	bad      chan struct{}
}

const wait = 10 * time.Second // upper bound only; tests never assert durations

func testConfig() Config {
	return Config{
		AckTimeout:      time.Second,
		RetryBase:       time.Millisecond,
		RetryStep:       time.Millisecond,
		MaxRetries:      3,
		ResponseTimeout: wait,
		CallbackTimeout: wait,
		Logf:            func(string, ...any) {},
	}
}

func newPeer(t *testing.T, cfg Config) (*Conn, *peer) {
	t.Helper()
	a, b := net.Pipe()
	p := &peer{t: t, rw: b, frames: make(chan Frame, 100), controls: make(chan EventKind, 100), bad: make(chan struct{}, 10)}
	go func() {
		var ps Parser
		buf := make([]byte, 256)
		for {
			n, err := b.Read(buf)
			ps.Feed(time.Now(), buf[:n])
			for {
				ev, ok := ps.Next()
				if !ok {
					break
				}
				switch ev.Kind {
				case EventFrame:
					p.frames <- ev.Frame
				case EventBadFrame:
					p.bad <- struct{}{}
				default:
					p.controls <- ev.Kind
				}
			}
			if err != nil {
				return
			}
		}
	}()
	c := NewConn(a, cfg)
	t.Cleanup(func() { c.Close(); b.Close() })
	return c, p
}

func (p *peer) write(b ...byte) {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	if _, err := p.rw.Write(b); err != nil {
		p.t.Errorf("peer write: %v", err)
	}
}

func (p *peer) send(f Frame) {
	raw, err := f.Encode()
	if err != nil {
		p.t.Fatal(err)
	}
	p.write(raw...)
}

func (p *peer) frame() Frame {
	p.t.Helper()
	select {
	case f := <-p.frames:
		return f
	case <-time.After(wait):
		p.t.Fatal("no frame from host")
	}
	return Frame{}
}

func (p *peer) control() EventKind {
	p.t.Helper()
	select {
	case k := <-p.controls:
		return k
	case <-time.After(wait):
		p.t.Fatal("no control byte from host")
	}
	return 0
}

type result struct {
	res, cb Frame
	err     error
}

func doAsync(c *Conn, call Call) chan result {
	ch := make(chan result, 1)
	go func() {
		res, cb, err := c.Do(context.Background(), call)
		ch <- result{res, cb, err}
	}()
	return ch
}

func get(t *testing.T, ch chan result) result {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(wait):
		t.Fatal("call did not finish")
	}
	return result{}
}

func TestRequestResponse(t *testing.T) {
	c, p := newPeer(t, testConfig())
	ch := doAsync(c, Call{Func: FuncGetVersion, WantResponse: true})
	f := p.frame()
	if f.Type != TypeRequest || f.Func != FuncGetVersion || len(f.Payload) != 0 {
		t.Fatalf("request %v", f)
	}
	p.write(ACK)
	p.send(Frame{Type: TypeResponse, Func: FuncGetVersion, Payload: []byte("Z-Wave 7.22\x00\x07")})
	r := get(t, ch)
	if r.err != nil || r.res.Func != FuncGetVersion {
		t.Fatalf("%+v", r)
	}
	if k := p.control(); k != EventACK {
		t.Fatalf("host sent %v, want ACK for the response", k)
	}
}

func TestRetransmitOnNAKAndCAN(t *testing.T) {
	for _, ctrl := range []byte{NAK, CAN} {
		c, p := newPeer(t, testConfig())
		ch := doAsync(c, Call{Func: FuncGetInitData, WantResponse: true})
		p.frame()
		p.write(ctrl)
		p.frame()
		p.write(ctrl)
		p.frame()
		p.write(ACK)
		p.send(Frame{Type: TypeResponse, Func: FuncGetInitData, Payload: []byte{9, 8, 0}})
		if r := get(t, ch); r.err != nil {
			t.Fatalf("0x%02x: %v", ctrl, r.err)
		}
	}
}

func TestRetransmitOnACKTimeout(t *testing.T) {
	cfg := testConfig()
	cfg.AckTimeout = 20 * time.Millisecond
	c, p := newPeer(t, cfg)
	ch := doAsync(c, Call{Func: FuncGetInitData, WantResponse: true})
	p.frame() // lost: no ACK
	p.frame()
	p.write(ACK)
	p.send(Frame{Type: TypeResponse, Func: FuncGetInitData, Payload: []byte{9, 8, 0}})
	if r := get(t, ch); r.err != nil {
		t.Fatal(r.err)
	}
}

func TestGivesUpAfterThreeRetransmissions(t *testing.T) {
	c, p := newPeer(t, testConfig())
	ch := doAsync(c, Call{Func: FuncGetInitData, WantResponse: true})
	for i := 0; i < 4; i++ {
		p.frame()
		p.write(NAK)
	}
	r := get(t, ch)
	if !errors.Is(r.err, ErrNoACK) {
		t.Fatalf("err %v", r.err)
	}
	select {
	case f := <-p.frames:
		t.Fatalf("fifth try %v", f)
	default:
	}
}

func TestResponseTimeout(t *testing.T) {
	cfg := testConfig()
	cfg.ResponseTimeout = 10 * time.Millisecond
	c, p := newPeer(t, cfg)
	ch := doAsync(c, Call{Func: FuncGetInitData, WantResponse: true})
	p.frame()
	p.write(ACK)
	if r := get(t, ch); !errors.Is(r.err, ErrResponseTimeout) {
		t.Fatalf("err %v", r.err)
	}
}

func TestCallbackMatchingWithUnsolicited(t *testing.T) {
	c, p := newPeer(t, testConfig())
	id := c.NextCallbackID()
	payload, _ := EncodeSendData(5, NodeID8, []byte{0x25, 0x01, 0xFF}, TxDefault, id)
	ch := doAsync(c, Call{Func: FuncSendData, Payload: payload, WantResponse: true,
		ResponseOK: ResponseTrue, Callback: MatchCallback(FuncSendData, id)})
	p.frame()
	p.write(ACK)
	report := Frame{Type: TypeRequest, Func: FuncApplicationCommandHandler, Payload: []byte{0, 5, 3, 0x25, 0x03, 0xFF}}
	p.send(report) // unsolicited before the response
	p.send(Frame{Type: TypeResponse, Func: FuncSendData, Payload: []byte{1}})
	other := Frame{Type: TypeRequest, Func: FuncSendData, Payload: []byte{id + 1, TxStatusOK}}
	p.send(other) // a callback for someone else
	p.send(Frame{Type: TypeRequest, Func: FuncSendData, Payload: []byte{id, TxStatusOK, 0, 3}})
	r := get(t, ch)
	if r.err != nil {
		t.Fatal(r.err)
	}
	tx, _ := DecodeTxReport(r.cb.Payload)
	if tx.CallbackID != id || tx.Status != TxStatusOK {
		t.Fatalf("callback %+v", tx)
	}
	for _, want := range []Frame{report, other} {
		select {
		case f := <-c.Unsolicited():
			if f.String() != want.String() {
				t.Fatalf("unsolicited %v, want %v", f, want)
			}
		case <-time.After(wait):
			t.Fatal("unsolicited missing")
		}
	}
}

func TestRejectedResponseSkipsCallback(t *testing.T) {
	c, p := newPeer(t, testConfig())
	ch := doAsync(c, Call{Func: FuncSendData, Payload: []byte{5, 0, 0x25, 1}, WantResponse: true,
		ResponseOK: ResponseTrue, Callback: MatchCallback(FuncSendData, 1)})
	p.frame()
	p.write(ACK)
	p.send(Frame{Type: TypeResponse, Func: FuncSendData, Payload: []byte{0}})
	if r := get(t, ch); !errors.Is(r.err, ErrRejected) {
		t.Fatalf("err %v", r.err)
	}
}

func TestUnsolicitedOverflowDropsOldest(t *testing.T) {
	cfg := testConfig()
	cfg.Unsolicited = 2
	c, p := newPeer(t, cfg)
	for i := byte(1); i <= 5; i++ {
		p.send(Frame{Type: TypeRequest, Func: FuncApplicationUpdate, Payload: []byte{i}})
	}
	// A round trip after them: the read loop dispatches in order.
	ch := doAsync(c, Call{Func: FuncGetVersion, WantResponse: true})
	p.frame()
	p.write(ACK)
	p.send(Frame{Type: TypeResponse, Func: FuncGetVersion})
	if r := get(t, ch); r.err != nil {
		t.Fatal(r.err)
	}
	if d := c.Dropped(); d != 3 {
		t.Fatalf("dropped %d", d)
	}
	for _, want := range []byte{4, 5} {
		if f := <-c.Unsolicited(); f.Payload[0] != want {
			t.Fatalf("got %v, want payload %d", f, want)
		}
	}
}

func TestBadChecksumIsNAKed(t *testing.T) {
	_, p := newPeer(t, testConfig())
	raw, _ := Frame{Type: TypeRequest, Func: FuncApplicationUpdate, Payload: []byte{1}}.Encode()
	raw[len(raw)-1] ^= 0xFF
	p.write(raw...)
	if k := p.control(); k != EventNAK {
		t.Fatalf("host sent %v", k)
	}
}

func TestEOFEndsReadLoop(t *testing.T) {
	c, p := newPeer(t, testConfig())
	ch := doAsync(c, Call{Func: FuncGetVersion, WantResponse: true})
	p.frame()
	p.rw.Close()
	select {
	case <-c.Done():
	case <-time.After(wait):
		t.Fatal("read loop still running")
	}
	if !errors.Is(c.Err(), io.EOF) && !errors.Is(c.Err(), ErrClosed) {
		t.Fatalf("err %v", c.Err())
	}
	if r := get(t, ch); r.err == nil {
		t.Fatal("pending call succeeded")
	}
	if _, ok := <-c.Unsolicited(); ok {
		t.Fatal("unsolicited not closed")
	}
	if _, err := c.Request(context.Background(), FuncGetVersion, nil); err == nil {
		t.Fatal("request after EOF")
	}
}

func TestContextCancel(t *testing.T) {
	c, p := newPeer(t, testConfig())
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan error, 1)
	go func() {
		_, err := c.Request(ctx, FuncGetVersion, nil)
		ch <- err
	}()
	p.frame()
	cancel()
	select {
	case err := <-ch:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err %v", err)
		}
	case <-time.After(wait):
		t.Fatal("not cancelled")
	}
}

func TestNextCallbackIDSkipsZero(t *testing.T) {
	c, _ := newPeer(t, testConfig())
	seen := map[byte]bool{}
	for i := 0; i < 600; i++ {
		id := c.NextCallbackID()
		if id == 0 {
			t.Fatal("callback id 0")
		}
		seen[id] = true
	}
	if len(seen) != 255 {
		t.Fatalf("%d distinct ids", len(seen))
	}
}
