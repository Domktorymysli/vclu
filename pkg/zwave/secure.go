package zwave

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	"github.com/Domktorymysli/vclu/pkg/zwave/security"
)

// S2 on the controller side: encapsulation of outgoing frames (s2Send), handling of incoming
// Security 2 frames (handleS2) and bootstrapping as the including controller (bootstrap).
// Keys stay in the Store and the s2.Engine; errors and events carry no key material.

// newEngine builds a connection's S2 engine from the stored keys.
func newEngine(homeID uint32, own uint16, k *Keys) *s2.Engine {
	e := s2.NewEngine(homeID, own)
	for c, key := range networkKeys(k, false) {
		e.SetNetworkKey(c, false, key)
	}
	for c, key := range networkKeys(k, true) {
		e.SetNetworkKey(c, true, key)
	}
	return e
}

// networkKeys are the keys of the mesh or of Long Range, which has no Unauthenticated class.
func networkKeys(k *Keys, lr bool) map[s2.Class]security.Key {
	if lr {
		return map[s2.Class]security.Key{s2.Authenticated: k.LRAuthenticated, s2.AccessControl: k.LRAccessControl}
	}
	return map[s2.Class]security.Key{s2.Unauthenticated: k.S2Unauthenticated,
		s2.Authenticated: k.S2Authenticated, s2.AccessControl: k.S2AccessControl}
}

// grantedOf reads the classes granted to a node from its state.
func grantedOf(node *NodeState) s2.Class {
	var c s2.Class
	for _, name := range node.Granted {
		c |= s2.ClassFromName(name)
	}
	if c == 0 {
		c = s2.ClassFromName(node.Security)
	}
	return c
}

func (n *network) granted(id uint16) s2.Class {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.grantedLocked(id)
}

func (n *network) grantedLocked(id uint16) s2.Class {
	if n.st == nil || n.st.Nodes[id] == nil {
		return 0
	}
	return grantedOf(n.st.Nodes[id])
}

func (n *network) engine() *s2.Engine {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.s2
}

// acceptPlain decides whether an unencrypted frame of class c from src is taken: from a
// secure node only for classes it supports insecurely and not securely (fail closed).
func (n *network) acceptPlain(src uint16, c byte) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.st == nil || n.st.Nodes[src] == nil {
		return true
	}
	node := n.st.Nodes[src]
	if grantedOf(node) == 0 {
		return true
	}
	return slices.Contains(node.InsecureClasses, c) && !slices.Contains(node.SecureClasses, c)
}

// s2signal tells an s2Send waiting for a nonce that the node's Nonce Report SOS arrived.
type s2signal struct{ sos bool }

func (n *network) watchS2(id uint16) chan s2signal {
	ch := make(chan s2signal, 8)
	n.mu.Lock()
	n.s2watch[id] = ch
	n.mu.Unlock()
	return ch
}

func (n *network) unwatchS2(id uint16, ch chan s2signal) {
	n.mu.Lock()
	if n.s2watch[id] == ch {
		delete(n.s2watch, id)
	}
	n.mu.Unlock()
}

// signalS2 hands a Nonce Report to an s2Send waiting for it; false when none waits.
func (n *network) signalS2(id uint16, sig s2signal) bool {
	n.mu.Lock()
	ch := n.s2watch[id]
	n.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- sig:
	default:
	}
	return true
}

// s2Send encapsulates cmd for node id, getting a nonce first when none is shared, and
// returns once the stick delivered it. The command is kept for S2Verify in case the node
// answers with a Nonce Report SOS (it could not decrypt); see resyncS2.
func (n *network) s2Send(ctx context.Context, id uint16, cmd []byte) error {
	return n.s2SendTry(ctx, id, cmd, 0)
}

func (n *network) s2SendTry(ctx context.Context, id uint16, cmd []byte, resends int) error {
	eng := n.engine()
	if eng == nil {
		return errNotConnected
	}
	n.s2mu.Lock()
	defer n.s2mu.Unlock()
	frame, err := eng.Encapsulate(id, cmd)
	// a frame from the node that failed meanwhile can drop the nonce again: one more try
	for try := 0; try < 2 && errors.Is(err, s2.ErrNoSPAN); try++ {
		ch := n.watchS2(id)
		err = n.transmit(ctx, id, eng.NonceGet(id))
		ok := err == nil && n.waitSOS(ctx, ch, n.m.opts.S2Timeout)
		n.unwatchS2(id, ch)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("zwave: node %d sent no S2 nonce", id)
		}
		frame, err = eng.Encapsulate(id, cmd)
	}
	if err != nil {
		return fmt.Errorf("zwave: node %d: %w", id, err)
	}
	if err := n.tooLong(id, frame); err != nil {
		eng.Reset(id) // the node never sees this nonce; start afresh
		return err
	}
	if cmd[0] == s2.CC {
		return n.transmit(ctx, id, frame) // key exchange is never kept: it may carry a key
	}
	n.mu.Lock()
	rs := n.resync(id)
	rs.sent = append(rs.sent, s2sent{cmd: append([]byte(nil), cmd...), class: n.grantedLocked(id),
		epoch: rs.epoch, at: time.Now(), resends: resends})
	if len(rs.sent) > maxS2Sent {
		rs.sent = rs.sent[len(rs.sent)-maxS2Sent:]
	}
	n.mu.Unlock()
	return n.transmit(ctx, id, frame)
}

// s2sent is an S2 command kept for a resend: plaintext and key class, never the ciphertext.
type s2sent struct {
	cmd     []byte
	class   s2.Class
	epoch   uint64 // Nonce Reports SOS seen from the node when it was sealed
	at      time.Time
	resends int
}

// s2resync is a node's recent S2 commands and the failures it reported; n.mu.
type s2resync struct {
	sent      []s2sent
	epoch     uint64    // Nonce Reports SOS received (not answering our Nonce Get)
	failed    int       // of those, not yet resent
	lastSOS   time.Time // when the last one came
	scheduled bool
}

const (
	maxS2Sent    = 8
	maxS2Resends = 2
	// s2Quiet is how long the resync waits for further Nonce Reports in flight, so the
	// resends use the node's newest entropy input.
	s2Quiet = 100 * time.Millisecond
)

func (n *network) resync(id uint16) *s2resync {
	rs := n.s2rs[id]
	if rs == nil {
		rs = &s2resync{}
		n.s2rs[id] = rs
	}
	return rs
}

// failedS2 counts a Nonce Report SOS that answers a frame of ours; runs on the reader.
func (n *network) failedS2(id uint16) {
	n.mu.Lock()
	rs := n.resync(id)
	rs.epoch++
	rs.failed++
	rs.lastSOS = time.Now()
	start := !rs.scheduled
	rs.scheduled = true
	n.mu.Unlock()
	if start && !n.enqueue(func(ctx context.Context) { n.resyncS2(ctx, id) }) {
		n.mu.Lock()
		rs.scheduled = false
		n.mu.Unlock()
	}
}

// resyncS2 resends, on the worker, the commands the node could not decrypt: one per Nonce
// Report SOS, the latest sealed before the last of them, once those in flight have arrived.
func (n *network) resyncS2(ctx context.Context, id uint16) {
	for {
		n.mu.Lock()
		wait := time.Until(n.resync(id).lastSOS.Add(s2Quiet))
		n.mu.Unlock()
		if wait <= 0 {
			break
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
	n.mu.Lock()
	rs := n.resync(id)
	k := rs.failed
	rs.failed, rs.scheduled = 0, false
	var again []s2sent
	keep := rs.sent[:0]
	for i := len(rs.sent) - 1; i >= 0; i-- {
		e := rs.sent[i]
		if len(again) < k && e.epoch < rs.epoch && e.resends < maxS2Resends && time.Since(e.at) <= n.m.opts.S2Verify {
			again = append(again, e)
			continue
		}
		keep = append(keep, e)
	}
	slices.Reverse(keep)
	rs.sent = keep
	n.mu.Unlock()
	slices.Reverse(again)
	for _, e := range again {
		if n.granted(id) != e.class {
			continue
		}
		n.logf("node %d could not decrypt a frame, sending it with a new nonce", id)
		if err := n.s2SendTry(ctx, id, e.cmd, e.resends+1); err != nil {
			n.logf("node %d: resend: %v", id, err)
		}
	}
}

// confirmS2 forgets the commands a node's frame proves delivered: those sealed since its
// last Nonce Report SOS, under the SPAN it just used.
func (n *network) confirmS2(id uint16) {
	n.mu.Lock()
	defer n.mu.Unlock()
	rs := n.resync(id)
	keep := rs.sent[:0]
	for _, e := range rs.sent {
		if e.epoch < rs.epoch {
			keep = append(keep, e)
		}
	}
	rs.sent = keep
}

func (n *network) waitSOS(ctx context.Context, ch chan s2signal, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case sig := <-ch:
			if sig.sos {
				return true
			}
		case <-t.C:
			return false
		case <-ctx.Done():
			return false
		}
	}
}

// maxAsync bounds the frames transmitAsync has in flight; forged Nonce Gets cannot pile up.
const maxAsync = 8

// transmitAsync sends a frame without blocking the reader; dropped when maxAsync are pending.
func (n *network) transmitAsync(id uint16, cmd []byte) {
	select {
	case n.async <- struct{}{}:
	default:
		n.logf("node %d: S2 nonce dropped, too many pending", id)
		return
	}
	go func() {
		defer func() { <-n.async }()
		if err := n.transmit(n.ctx, id, cmd); err != nil {
			n.logf("node %d: S2 nonce: %v", id, err)
		}
	}()
}

// handleS2 takes a Security 2 frame from a node; runs on the reader.
func (n *network) handleS2(src uint16, cmd []byte, multicast bool) {
	eng := n.engine()
	if eng == nil || len(cmd) < 2 {
		return
	}
	switch cmd[1] {
	case s2.CmdMessageEncapsulation:
		n.mu.Lock()
		b := n.boots[src]
		tempSet := b != nil && b.tempSet
		n.mu.Unlock()
		msg, err := eng.Decapsulate(src, cmd, multicast)
		if err != nil {
			n.s2Failed(eng, src, err, multicast, b, tempSet)
			return
		}
		n.confirmS2(src)
		if msg.MOS {
			n.transmitAsync(src, eng.MOSReport(src))
		}
		inner := msg.Command
		if len(inner) >= 2 && inner[0] == s2.CC {
			n.handleS2Inner(src, inner, &msg)
			return
		}
		if msg.Temp {
			n.logf("node %d: application frame under the bootstrapping key dropped", src)
			return
		}
		n.handleCommand(src, 0, inner, msg.Class, multicast)
	case s2.CmdNonceGet:
		c, err := s2.Decode(cmd)
		if err != nil {
			return
		}
		rep, err := eng.AnswerNonceGet(src, c.(s2.NonceGet))
		if errors.Is(err, s2.ErrDuplicate) {
			return
		}
		if err != nil {
			n.logf("node %d: S2 nonce: %v", src, err)
			return
		}
		n.transmitAsync(src, rep)
	case s2.CmdNonceReport:
		c, err := s2.Decode(cmd)
		if err != nil {
			n.logf("node %d: S2 nonce report: %v", src, err)
			return
		}
		if r := c.(s2.NonceReport); r.SOS {
			if eng.HandleNonceReport(src, r) != nil {
				return // a repeated report: its failure was counted once
			}
			if !n.signalS2(src, s2signal{sos: true}) {
				n.failedS2(src) // not the answer to our Nonce Get: a frame failed
			}
		}
	default:
		// KEX Report, Public Key Report and KEX Fail come unencrypted during bootstrapping
		c, err := s2.Decode(cmd)
		if err != nil {
			n.logf("node %d: S2 command 0x%02x: %v", src, cmd[1], err)
			return
		}
		n.toBoot(src, s2in{cmd: c})
	}
}

// s2Failed handles a frame that did not decrypt: it is dropped, and the node gets a fresh
// nonce to resend it with. A joining node that fails twice with the temporary key has the
// wrong PIN; before the key exists its frames are dropped silently.
func (n *network) s2Failed(eng *s2.Engine, src uint16, err error, multicast bool, b *boot, tempSet bool) {
	if errors.Is(err, s2.ErrDuplicate) {
		return
	}
	n.logf("node %d: S2 frame dropped: %v", src, err)
	if multicast {
		return // the group is out of sync; the next Nonce Report says so
	}
	if b != nil {
		if !tempSet {
			return
		}
		if errors.Is(err, s2.ErrAuth) {
			n.mu.Lock()
			b.fails++
			fails := b.fails
			n.mu.Unlock()
			if fails >= 2 {
				n.toBoot(src, s2in{decryptFailed: true})
				return
			}
		}
	}
	rep, nerr := eng.NonceReport(src)
	if nerr != nil {
		return
	}
	n.transmitAsync(src, rep)
}

// handleS2Inner takes a decrypted Security 2 command. These never reach Lua: Network Key
// Report would carry a key.
func (n *network) handleS2Inner(src uint16, inner []byte, msg *s2.Message) {
	c, err := s2.Decode(inner)
	if err != nil {
		n.logf("node %d: S2 command 0x%02x: %v", src, inner[1], err)
		return
	}
	if _, ok := c.(s2.CommandsSupportedGet); ok && !msg.Temp {
		// the controller offers no class securely to its nodes
		go func() {
			if err := n.s2Send(n.ctx, src, s2.CommandsSupportedReport{}.Encode()); err != nil {
				n.logf("node %d: %v", src, err)
			}
		}()
		return
	}
	n.toBoot(src, s2in{cmd: c, msg: msg})
}

// boot is a bootstrapping in progress; n.mu guards tempSet, fails, req and dsk.
type boot struct {
	in      chan s2in
	tempSet bool
	fails   int
	req     string
	dsk     chan dskAnswer
}

// s2in is a Security 2 command from the joining node; msg is nil when it came unencrypted.
type s2in struct {
	cmd           s2.Command
	msg           *s2.Message
	decryptFailed bool
}

func (i s2in) temp() bool { return i.msg != nil && i.msg.Temp }

type dskAnswer struct {
	pin    uint16
	reject bool
}

func (n *network) toBoot(src uint16, in s2in) {
	n.mu.Lock()
	b := n.boots[src]
	n.mu.Unlock()
	if b == nil {
		if in.cmd != nil {
			n.logf("node %d: S2 %T outside bootstrapping ignored", src, in.cmd)
		}
		return
	}
	select {
	case b.in <- in:
	default:
		n.logf("node %d: S2 bootstrapping inbox full", src)
	}
}

var dskSeq atomic.Uint64

// answerDSK takes the user's PIN (or rejection) for an S2 inclusion waiting for it.
func (n *network) answerDSK(a args) error {
	var ans dskAnswer
	if a.Reject {
		ans.reject = true
	} else {
		pin, err := security.ParsePIN(a.PIN)
		if err != nil {
			return errors.New("zwave: the PIN must be the first five digits of the DSK")
		}
		ans.pin = pin
	}
	n.mu.Lock()
	var ch chan dskAnswer
	for _, b := range n.boots {
		if b.dsk != nil && (a.Req == "" || b.req == a.Req) {
			ch = b.dsk
		}
	}
	n.mu.Unlock()
	if ch == nil {
		return errors.New("zwave: no S2 PIN request is waiting")
	}
	select {
	case ch <- ans:
		return nil
	default:
		return errors.New("zwave: the S2 PIN request was already answered")
	}
}

// secureInclusion bootstraps S2 for a node that asked for it and records the outcome.
func (n *network) secureInclusion(ctx context.Context, id uint16, lr bool) {
	granted, err := n.bootstrap(ctx, id, lr)
	if err != nil {
		n.logf("node %d: S2 bootstrapping failed, the node joined without security: %v", id, err)
		if lr {
			n.logf("WARNING: Long Range node %d has no S2 and cannot be used; exclude it and include it again", id)
		}
		n.emit("inclusion", map[string]any{"state": "s2_failed", "node": id, "reason": err.Error()})
		return
	}
	n.logf("node %d: S2 granted: %s", id, strings.Join(granted.Names(), ", "))
}

// bootstrap runs S2 key exchange as the including controller: KEX Get/Report/Set, public
// keys, the PIN for authenticated classes, then each network key, verified, and Transfer End.
// Flow and timeouts as in the specification (confirmed against Z-Wave JS, Controller.ts);
// on failure the node gets a KEX Fail and no key.
func (n *network) bootstrap(ctx context.Context, id uint16, lr bool) (s2.Class, error) {
	eng := n.engine()
	n.mu.Lock()
	var homeID uint32
	if n.st != nil {
		homeID = n.st.HomeID
	}
	n.mu.Unlock()
	if eng == nil {
		return 0, errNotConnected
	}
	keys, err := n.m.store.LoadOrCreateKeys(homeID)
	if err != nil {
		return 0, errors.New("S2 keys unavailable")
	}
	defer func() { keys = Keys{} }()
	priv, err := security.PrivateKeyFromBytes(keys.Private[:])
	if err != nil {
		return 0, err
	}
	ownPub := priv.PublicKey()

	b := &boot{in: make(chan s2in, 16)}
	n.mu.Lock()
	n.boots[id] = b
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(n.boots, id)
		n.mu.Unlock()
		eng.ClearTempKey(id)
	}()
	fail := func(kexFail byte, reason string) (s2.Class, error) {
		if kexFail != 0 {
			if err := n.transmit(ctx, id, s2.KEXFail{Type: kexFail}.Encode()); err != nil {
				n.logf("node %d: KEX Fail: %v", id, err)
			}
		}
		eng.ClearTempKey(id)
		eng.SetGranted(id, 0)
		eng.Reset(id)
		return 0, errors.New(reason)
	}
	step := n.m.opts.S2Timeout
	wait := func(what string, want func(s2in) bool) (s2in, byte, error) {
		return n.bootWait(ctx, b, step, what, want)
	}

	if err := n.transmit(ctx, id, s2.KEXGet{}.Encode()); err != nil {
		return 0, err
	}
	in, ft, err := wait("KEX Report", func(i s2in) bool {
		r, ok := i.cmd.(s2.KEXReport)
		return ok && i.msg == nil && !r.Echo
	})
	if err != nil {
		return fail(ft, err.Error())
	}
	report := in.cmd.(s2.KEXReport)
	switch {
	case report.Schemes&s2.KEXScheme1 == 0:
		return fail(s2.FailKEXScheme, "the node supports no known key exchange scheme")
	case report.Curves&s2.Curve25519 == 0:
		return fail(s2.FailKEXCurves, "the node does not support Curve25519")
	case report.RequestCSA:
		return fail(s2.FailCancel, "client-side authentication is not supported")
	}
	grant := report.Keys & s2.S2
	if lr {
		grant &^= s2.Unauthenticated // Long Range has no Unauthenticated class
	}
	if grant == 0 {
		return fail(s2.FailKEXKey, "the node requested no S2 class this controller grants")
	}
	set := s2.KEXSet{Scheme: s2.KEXScheme1, Curve: s2.Curve25519, Keys: grant}
	if err := n.transmit(ctx, id, set.Encode()); err != nil {
		return fail(0, err.Error())
	}
	in, ft, err = wait("public key", func(i s2in) bool {
		r, ok := i.cmd.(s2.PublicKeyReport)
		return ok && i.msg == nil && !r.Including
	})
	if err != nil {
		return fail(ft, err.Error())
	}
	nodePub := in.cmd.(s2.PublicKeyReport).Key
	authenticated := grant&(s2.Authenticated|s2.AccessControl) != 0
	useTemp := func(pub security.PublicKey) error {
		secret, err := priv.SharedSecret(pub)
		if err != nil {
			return errors.New("the node's public key is invalid")
		}
		eng.SetTempKey(id, security.TempExtract(secret, ownPub, pub))
		n.mu.Lock()
		b.tempSet = true
		n.mu.Unlock()
		return nil
	}
	if !authenticated {
		if err := useTemp(nodePub); err != nil {
			return fail(s2.FailCancel, err.Error())
		}
	}
	if err := n.transmit(ctx, id, s2.PublicKeyReport{Including: true, Key: ownPub}.Encode()); err != nil {
		return fail(0, err.Error())
	}
	if authenticated {
		pin, ft, err := n.askPIN(ctx, b, id, nodePub, grant)
		if err != nil {
			return fail(ft, err.Error())
		}
		if err := useTemp(nodePub.WithPIN(pin)); err != nil {
			return fail(s2.FailCancel, err.Error())
		}
		// the node's KEX Set sent while we waited for the PIN was dropped: ask for it again
		if eng.Idle(id) {
			if rep, err := eng.NonceReport(id); err == nil {
				n.transmit(ctx, id, rep)
			}
		}
	}

	in, ft, err = wait("KEX Set echo", func(i s2in) bool {
		r, ok := i.cmd.(s2.KEXSet)
		return ok && r.Echo && i.temp()
	})
	if err != nil {
		return fail(ft, err.Error())
	}
	echo := in.cmd.(s2.KEXSet)
	if echo.Keys != grant || echo.Scheme != s2.KEXScheme1 || echo.Curve != s2.Curve25519 || echo.PermitCSA || echo.Reserved != 0 {
		return fail(s2.FailAuth, "the node's KEX Set echo does not match")
	}
	report.Echo = true
	if err := n.s2Send(ctx, id, report.Encode()); err != nil {
		return fail(0, err.Error())
	}

	for remaining := grant; remaining != 0; {
		in, ft, err = wait("Network Key Get", func(i s2in) bool {
			_, ok := i.cmd.(s2.NetworkKeyGet)
			return ok && i.temp()
		})
		if err != nil {
			return fail(ft, err.Error())
		}
		class := in.cmd.(s2.NetworkKeyGet).Class
		if class.Highest() != class || !remaining.Has(class) {
			return fail(s2.FailKeyGet, "the node asked for a key it was not granted")
		}
		// the node verifies with the new key: accept it for that one frame
		eng.SetGranted(id, class)
		rep := s2.NetworkKeyReport{Class: class, Key: networkKeys(&keys, lr)[class]}
		err := n.s2Send(ctx, id, rep.Encode())
		rep = s2.NetworkKeyReport{}
		if err != nil {
			return fail(0, err.Error())
		}
		in, ft, err = wait("Network Key Verify", func(i s2in) bool {
			_, ok := i.cmd.(s2.NetworkKeyVerify)
			return ok && i.msg != nil
		})
		if err != nil {
			return fail(ft, err.Error())
		}
		if in.msg.Temp || in.msg.Class != class {
			return fail(s2.FailKeyVerify, "the node did not verify the key")
		}
		eng.SetGranted(id, 0)
		eng.Reset(id)
		remaining &^= class
		if err := n.s2Send(ctx, id, s2.TransferEnd{KeyVerified: true}.Encode()); err != nil {
			return fail(0, err.Error())
		}
	}
	if _, ft, err = wait("Transfer End", func(i s2in) bool {
		r, ok := i.cmd.(s2.TransferEnd)
		return ok && r.KeyRequestComplete && i.temp()
	}); err != nil {
		return fail(ft, err.Error())
	}

	eng.ClearTempKey(id)
	eng.SetGranted(id, grant)
	eng.Reset(id)
	n.mu.Lock()
	node := n.node(id)
	node.Security, node.Granted = grant.Highest().Name(), grant.Names()
	// no plain class until the secure list is known (secureClasses): fail closed
	node.InsecureClasses, node.SecureClasses = nil, nil
	n.mu.Unlock()
	n.save()
	n.secureClasses(ctx, b, id)
	return grant, nil
}

// bootWait takes the joining node's next command that want accepts; it returns the KEX
// Fail type to send when it gives up (0 when the node itself cancelled).
func (n *network) bootWait(ctx context.Context, b *boot, d time.Duration, what string, want func(s2in) bool) (s2in, byte, error) {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case in := <-b.in:
			if in.decryptFailed {
				return in, s2.FailDecrypt, errors.New("the node's frames do not decrypt: wrong PIN?")
			}
			if f, ok := in.cmd.(s2.KEXFail); ok {
				return in, 0, fmt.Errorf("the node cancelled (KEX Fail 0x%02x)", f.Type)
			}
			if want(in) {
				return in, 0, nil
			}
		case <-t.C:
			return s2in{}, s2.FailCancel, fmt.Errorf("no %s from the node", what)
		case <-ctx.Done():
			return s2in{}, 0, ctx.Err()
		}
	}
}

// askPIN emits the DSK request and waits for answerDSK; like bootWait it returns the KEX
// Fail type to send when it gives up.
func (n *network) askPIN(ctx context.Context, b *boot, id uint16, pub security.PublicKey, grant s2.Class) (uint16, byte, error) {
	ch := make(chan dskAnswer, 1)
	req := fmt.Sprintf("dsk%d", dskSeq.Add(1))
	n.mu.Lock()
	b.req, b.dsk = req, ch
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		b.dsk = nil
		n.mu.Unlock()
	}()
	// the node zeroes the first two bytes; the user types them as the PIN
	dsk := "?????" + pub.DSK().String()[5:]
	n.emit("dsk", map[string]any{"req": req, "node": id, "dsk": dsk, "keys": grant.Names()})
	t := time.NewTimer(n.m.opts.DSKTimeout)
	defer t.Stop()
	for {
		select {
		case a := <-ch:
			if a.reject {
				return 0, s2.FailCancel, errors.New("the PIN request was rejected")
			}
			return a.pin, 0, nil
		case in := <-b.in:
			if f, ok := in.cmd.(s2.KEXFail); ok {
				return 0, 0, fmt.Errorf("the node cancelled (KEX Fail 0x%02x)", f.Type)
			}
		case <-t.C:
			return 0, s2.FailCancel, fmt.Errorf("no PIN within %s", n.m.opts.DSKTimeout)
		case <-ctx.Done():
			return 0, 0, ctx.Err()
		}
	}
}

// secureClasses asks a freshly secured node which classes it supports under S2, so the
// interview and the plain-frame rule use them.
func (n *network) secureClasses(ctx context.Context, b *boot, id uint16) {
	if err := n.s2Send(ctx, id, s2.CommandsSupportedGet{}.Encode()); err != nil {
		n.logf("node %d: S2 commands supported: %v", id, err)
		return
	}
	in, _, err := n.bootWait(ctx, b, n.m.opts.ReportTimeout, "secure class list", func(i s2in) bool {
		_, ok := i.cmd.(s2.CommandsSupportedReport)
		return ok && i.msg != nil && !i.msg.Temp
	})
	if err != nil {
		n.logf("node %d: %v", id, err)
		return
	}
	classes := in.cmd.(s2.CommandsSupportedReport).Classes
	n.mu.Lock()
	node := n.node(id)
	node.InsecureClasses = nil
	for c := range node.Classes {
		node.InsecureClasses = append(node.InsecureClasses, c)
	}
	slices.Sort(node.InsecureClasses)
	node.SecureClasses = append([]byte(nil), classes...)
	if node.Classes == nil {
		node.Classes = map[byte]byte{}
	}
	for _, c := range classes {
		if _, ok := node.Classes[c]; !ok {
			node.Classes[c] = 0
		}
	}
	n.mu.Unlock()
	n.save()
}
