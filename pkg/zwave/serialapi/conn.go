package serialapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrClosed          = errors.New("serialapi: connection closed")
	ErrNoACK           = errors.New("serialapi: frame not acknowledged")
	ErrResponseTimeout = errors.New("serialapi: response timeout")
	ErrCallbackTimeout = errors.New("serialapi: callback timeout")
	ErrRejected        = errors.New("serialapi: request rejected by controller")
	ErrRestarted       = errors.New("serialapi: controller restarted during the call")
)

// Config holds the frame layer timings. DefaultConfig follows the spec.
type Config struct {
	AckTimeout      time.Duration // wait for ACK after a data frame (spec: 1600 ms)
	RetryBase       time.Duration // backoff before retransmission n: RetryBase + n*RetryStep
	RetryStep       time.Duration
	MaxRetries      int           // retransmissions after the first try (spec: 3); <0 for none
	FrameTimeout    time.Duration // a received frame must complete within this after SOF
	ResponseTimeout time.Duration // wait for the RES after the ACK
	CallbackTimeout time.Duration // wait for a callback (SendData can take 65 s)
	Unsolicited     int           // buffered unsolicited frames before the oldest is dropped
	Logf            func(format string, args ...any)
}

// DefaultConfig returns the spec timings.
func DefaultConfig() Config {
	return Config{
		AckTimeout:      1600 * time.Millisecond,
		RetryBase:       100 * time.Millisecond,
		RetryStep:       1000 * time.Millisecond,
		MaxRetries:      3,
		FrameTimeout:    DefaultFrameTimeout,
		ResponseTimeout: 10 * time.Second,
		CallbackTimeout: 65 * time.Second,
		Unsolicited:     256,
		Logf:            log.Printf,
	}
}

// Call is one transaction: a REQ, its optional RES and optional callback REQ.
type Call struct {
	Func    byte
	Payload []byte
	// WantResponse waits for a RES with the same function id.
	WantResponse bool
	// ResponseOK, when set, ends the call with ErrRejected if it returns false
	// (e.g. SendData RES 0x00: no callback follows).
	ResponseOK func(Frame) bool
	// Callback, when set, waits for the first REQ it accepts.
	Callback func(Frame) bool
	// CallbackTimeout overrides Config.CallbackTimeout when non-zero.
	CallbackTimeout time.Duration
}

type pending struct {
	call   *Call
	gotRes bool
	gotCb  bool
	res    chan Frame
	cb     chan Frame
	abort  chan error
}

// Conn is a Serial API host connection with one serialised transaction queue.
type Conn struct {
	rw  io.ReadWriteCloser
	cfg Config

	sem chan struct{} // one transaction at a time
	wmu sync.Mutex    // frame and ACK writes

	mu    sync.Mutex
	cur   *pending
	stale map[byte]time.Time // function -> until when a late RES of a timed-out call is dropped

	acks        chan EventKind
	unsolicited chan Frame
	dropped     atomic.Uint64
	cbID        atomic.Uint32
	nodeIDType  atomic.Uint32

	closeOnce sync.Once
	closed    atomic.Bool
	done      chan struct{}
	err       error
}

// NewConn starts the read loop over rw. Zero fields in cfg take the defaults.
func NewConn(rw io.ReadWriteCloser, cfg Config) *Conn {
	def := DefaultConfig()
	if cfg.AckTimeout <= 0 {
		cfg.AckTimeout = def.AckTimeout
	}
	if cfg.RetryBase <= 0 {
		cfg.RetryBase = def.RetryBase
	}
	if cfg.RetryStep <= 0 {
		cfg.RetryStep = def.RetryStep
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = def.MaxRetries
	} else if cfg.MaxRetries < 0 {
		cfg.MaxRetries = 0
	}
	if cfg.FrameTimeout <= 0 {
		cfg.FrameTimeout = def.FrameTimeout
	}
	if cfg.ResponseTimeout <= 0 {
		cfg.ResponseTimeout = def.ResponseTimeout
	}
	if cfg.CallbackTimeout <= 0 {
		cfg.CallbackTimeout = def.CallbackTimeout
	}
	if cfg.Unsolicited <= 0 {
		cfg.Unsolicited = def.Unsolicited
	}
	if cfg.Logf == nil {
		cfg.Logf = def.Logf
	}
	c := &Conn{
		rw:          rw,
		cfg:         cfg,
		sem:         make(chan struct{}, 1),
		stale:       map[byte]time.Time{},
		acks:        make(chan EventKind, 4),
		unsolicited: make(chan Frame, cfg.Unsolicited),
		done:        make(chan struct{}),
	}
	c.nodeIDType.Store(uint32(NodeID8))
	go c.readLoop()
	return c
}

// NodeIDType returns the node id width used in frames.
func (c *Conn) NodeIDType() NodeIDType { return NodeIDType(c.nodeIDType.Load()) }

// SetNodeIDType records the width after SerialAPISetup set node id type succeeded.
func (c *Conn) SetNodeIDType(t NodeIDType) { c.nodeIDType.Store(uint32(t)) }

// NextCallbackID returns a callback/session id in 1..255, never 0.
func (c *Conn) NextCallbackID() byte {
	for {
		old := c.cbID.Load()
		next := old%255 + 1
		if c.cbID.CompareAndSwap(old, next) {
			return byte(next)
		}
	}
}

// Unsolicited delivers REQ frames that are not a pending call's callback. It is closed
// when the read loop ends.
func (c *Conn) Unsolicited() <-chan Frame { return c.unsolicited }

// Dropped counts unsolicited frames dropped because nobody read them.
func (c *Conn) Dropped() uint64 { return c.dropped.Load() }

// Done is closed when the read loop ends (EOF, error or Close).
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err returns why the read loop ended, nil while it runs.
func (c *Conn) Err() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}

// Close closes the transport and waits for the read loop to end.
func (c *Conn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		err = c.rw.Close()
	})
	<-c.done
	return err
}

// Request sends a REQ and returns the matching RES.
func (c *Conn) Request(ctx context.Context, fn byte, payload []byte) (Frame, error) {
	res, _, err := c.Do(ctx, Call{Func: fn, Payload: payload, WantResponse: true})
	return res, err
}

// Send sends a REQ that has neither response nor callback (e.g. SoftReset).
func (c *Conn) Send(ctx context.Context, fn byte, payload []byte) error {
	_, _, err := c.Do(ctx, Call{Func: fn, Payload: payload})
	return err
}

// SoftReset restarts the controller; it answers later with SerialAPIStarted (unsolicited).
func (c *Conn) SoftReset(ctx context.Context) error {
	return c.Send(ctx, FuncSoftReset, nil)
}

// Do runs one transaction; calls are queued and run one at a time.
func (c *Conn) Do(ctx context.Context, call Call) (res, cb Frame, err error) {
	raw, err := Frame{Type: TypeRequest, Func: call.Func, Payload: call.Payload}.Encode()
	if err != nil {
		return res, cb, err
	}
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return res, cb, ctx.Err()
	case <-c.done:
		return res, cb, ErrClosed
	}
	defer func() { <-c.sem }()

	p := &pending{call: &call, res: make(chan Frame, 1), cb: make(chan Frame, 1), abort: make(chan error, 1)}
	c.mu.Lock()
	c.cur = p
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.cur = nil
		c.mu.Unlock()
	}()

	if err := c.transmit(ctx, raw); err != nil {
		return res, cb, err
	}
	if call.WantResponse {
		res, err = c.wait(ctx, p, p.res, c.cfg.ResponseTimeout, ErrResponseTimeout)
		if errors.Is(err, ErrResponseTimeout) {
			// its answer may still come: never hand it to the next call of this function
			c.mu.Lock()
			c.stale[call.Func] = time.Now().Add(c.cfg.ResponseTimeout)
			c.mu.Unlock()
		}
		if err != nil {
			return res, cb, err
		}
		if call.ResponseOK != nil && !call.ResponseOK(res) {
			return res, cb, ErrRejected
		}
	}
	if call.Callback != nil {
		timeout := call.CallbackTimeout
		if timeout <= 0 {
			timeout = c.cfg.CallbackTimeout
		}
		cb, err = c.wait(ctx, p, p.cb, timeout, ErrCallbackTimeout)
	}
	return res, cb, err
}

func (c *Conn) wait(ctx context.Context, p *pending, ch chan Frame, d time.Duration, timeoutErr error) (Frame, error) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case f := <-ch:
		return f, nil
	case err := <-p.abort:
		return Frame{}, err
	case <-t.C:
		return Frame{}, timeoutErr
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	case <-c.done:
		return Frame{}, ErrClosed
	}
}

// transmit writes a data frame and retransmits it on NAK, CAN or ACK timeout.
func (c *Conn) transmit(ctx context.Context, raw []byte) error {
	for attempt := 0; ; attempt++ {
		for drained := false; !drained; {
			select {
			case <-c.acks:
			default:
				drained = true
			}
		}
		if err := c.write(raw); err != nil {
			return err
		}
		why := "timeout"
		t := time.NewTimer(c.cfg.AckTimeout)
		select {
		case k := <-c.acks:
			t.Stop()
			if k == EventACK {
				return nil
			}
			why = "NAK"
			if k == EventCAN {
				why = "CAN"
			}
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-c.done:
			t.Stop()
			return ErrClosed
		}
		if attempt >= c.cfg.MaxRetries {
			return fmt.Errorf("%w after %d tries (last: %s)", ErrNoACK, attempt+1, why)
		}
		backoff := c.cfg.RetryBase + time.Duration(attempt)*c.cfg.RetryStep
		t = time.NewTimer(backoff)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-c.done:
			t.Stop()
			return ErrClosed
		}
	}
}

func (c *Conn) write(b []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed.Load() {
		return ErrClosed
	}
	_, err := c.rw.Write(b)
	return err
}

func (c *Conn) readLoop() {
	p := Parser{Timeout: c.cfg.FrameTimeout}
	buf := make([]byte, 512)
	var err error
	for {
		var n int
		n, err = c.rw.Read(buf)
		if n > 0 {
			p.Feed(time.Now(), buf[:n])
			for {
				ev, ok := p.Next()
				if !ok {
					break
				}
				c.handle(ev)
			}
		}
		if err != nil {
			break
		}
	}
	if c.closed.Load() || errors.Is(err, io.EOF) {
		c.err = ErrClosed
		if errors.Is(err, io.EOF) {
			c.err = io.EOF
		}
	} else {
		c.err = err
	}
	close(c.done)
	close(c.unsolicited)
}

func (c *Conn) handle(ev Event) {
	switch ev.Kind {
	case EventACK, EventNAK, EventCAN:
		select {
		case c.acks <- ev.Kind:
		default:
		}
	case EventBadFrame:
		c.cfg.Logf("[ZWAVE] bad checksum, sending NAK")
		_ = c.write([]byte{NAK})
	case EventFrame:
		_ = c.write([]byte{ACK})
		c.dispatch(ev.Frame)
	}
}

func (c *Conn) dispatch(f Frame) {
	c.mu.Lock()
	if f.Type == TypeRequest && f.Func == FuncSerialAPIStarted {
		// the stick restarted: what it was doing is lost and node ids are 8-bit again
		c.nodeIDType.Store(uint32(NodeID8))
		if p := c.cur; p != nil {
			select {
			case p.abort <- ErrRestarted:
			default:
			}
		}
	}
	if until, ok := c.stale[f.Func]; ok && f.Type == TypeResponse {
		delete(c.stale, f.Func)
		if time.Now().Before(until) {
			c.mu.Unlock()
			c.cfg.Logf("[ZWAVE] late response dropped: %s", f)
			return
		}
	}
	if p := c.cur; p != nil {
		switch {
		case f.Type == TypeResponse && p.call.WantResponse && !p.gotRes && f.Func == p.call.Func:
			p.gotRes = true
			p.res <- f
			c.mu.Unlock()
			return
		case f.Type == TypeRequest && p.call.Callback != nil && !p.gotCb && p.call.Callback(f):
			p.gotCb = true
			p.cb <- f
			c.mu.Unlock()
			return
		}
	}
	c.mu.Unlock()
	if f.Type != TypeRequest {
		c.cfg.Logf("[ZWAVE] unexpected response dropped: %s", f)
		return
	}
	for {
		select {
		case c.unsolicited <- f:
			return
		default:
		}
		select {
		case <-c.unsolicited:
			if n := c.dropped.Add(1); n == 1 || n%100 == 0 {
				c.cfg.Logf("[ZWAVE] unsolicited buffer full, dropped %d frames", n)
			}
		default:
		}
	}
}
