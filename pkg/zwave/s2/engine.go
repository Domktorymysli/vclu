package s2

import (
	"crypto/aes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"sync"

	"github.com/Domktorymysli/vclu/pkg/zwave/security"
)

// Errors of Encapsulate and Decapsulate. None carries key material.
var (
	// ErrNoSPAN: no nonce is shared with the peer; send Nonce Get (or, receiving, a Nonce Report SOS).
	ErrNoSPAN = errors.New("s2: no nonce shared with the node")
	// ErrAuth: the frame did not authenticate; the SPAN is dropped, answer with a Nonce Report SOS.
	ErrAuth = errors.New("s2: frame did not authenticate")
	// ErrDuplicate: the frame repeats the last sequence number; drop it silently.
	ErrDuplicate = errors.New("s2: duplicate frame")
	// ErrNoKey: no key is granted to the peer.
	ErrNoKey = errors.New("s2: no key for the node")
	// ErrNoMPAN: a multicast frame for a group without a known MPAN.
	ErrNoMPAN = errors.New("s2: multicast group out of sync")

	errMalformed = errors.New("s2: malformed frame")
)

// Receivers try this many following nonces before giving up on a SPAN or MPAN.
const decryptAttempts = 5

type spanState int

const (
	spanNone     spanState = iota
	spanLocalEI            // we sent our receiver EI in a Nonce Report
	spanRemoteEI           // the peer sent its receiver EI
	spanReady
)

type mpan struct {
	state [16]byte
	ok    bool // false: out of sync
	got   bool // the group's last multicast arrived; its singlecast follow-up must not advance state
}

type peer struct {
	state     spanState
	ei        [security.EntropyInputSize]byte // ours in spanLocalEI, the peer's in spanRemoteEI
	span      *security.SPAN
	spanClass Class
	spanTemp  bool
	seq       byte
	lastSeq   int // of the peer's last frame taken (Nonce Get, Nonce Report, Message); -1: none
	// sentNonce is the nonce of our last frame, until a frame from the peer decrypts: when
	// both sides sent at once they used the same one (accepted once, as Z-Wave JS does).
	sentNonce *[security.NonceSize]byte
	granted   Class
	temp      *security.DerivedKeys
	mpans     map[byte]*mpan
}

type slot struct {
	lr    bool
	class Class
}

// Engine keeps the S2 state of one node towards its peers: network keys, temporary
// bootstrapping keys, the SPAN table and sequence numbers. Safe for concurrent use.
// SPANs live in memory only: after a restart the first frame resynchronises.
type Engine struct {
	mu     sync.Mutex
	homeID uint32
	own    uint16
	keys   map[slot]security.DerivedKeys
	peers  map[uint16]*peer
}

// NewEngine returns an engine for the node own in the network homeID.
func NewEngine(homeID uint32, own uint16) *Engine {
	return &Engine{homeID: homeID, own: own, keys: map[slot]security.DerivedKeys{}, peers: map[uint16]*peer{}}
}

// isLR tells Long Range node ids, which use their own keys and 16-bit ids in the auth data.
func isLR(id uint16) bool { return id > 255 }

// SetNetworkKey installs the key of one class; lr selects the Long Range key set.
func (e *Engine) SetNetworkKey(c Class, lr bool, k security.Key) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.keys[slot{lr, c}] = security.NetworkKeyExpand(k)
}

func (e *Engine) peer(id uint16) *peer {
	p := e.peers[id]
	if p == nil {
		var b [1]byte
		rand.Read(b[:])
		p = &peer{seq: b[0], lastSeq: -1}
		e.peers[id] = p
	}
	return p
}

// keysFor returns the keys of a class towards peer id; e.mu held.
func (e *Engine) keysFor(id uint16, p *peer, c Class, temp bool) (security.DerivedKeys, bool) {
	if temp {
		if p.temp == nil {
			return security.DerivedKeys{}, false
		}
		return *p.temp, true
	}
	if !p.granted.Has(c) {
		return security.DerivedKeys{}, false
	}
	k, ok := e.keys[slot{isLR(id) || isLR(e.own), c}]
	return k, ok
}

// dropStale forgets a SPAN whose key is no longer usable; e.mu held.
func (p *peer) dropStale() {
	if p.state == spanReady && ((p.spanTemp && p.temp == nil) || (!p.spanTemp && !p.granted.Has(p.spanClass))) {
		p.state, p.span, p.sentNonce = spanNone, nil, nil
	}
}

// SetGranted sets the classes granted to peer id; frames use the highest.
func (e *Engine) SetGranted(id uint16, c Class) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peer(id)
	p.granted = c & S2
	p.dropStale()
}

// Granted returns the classes granted to peer id.
func (e *Engine) Granted(id uint16) Class {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.peers[id]; p != nil {
		return p.granted
	}
	return 0
}

// SetTempKey installs the bootstrapping key derived from prk; while set, frames to the
// peer use it and frames from it are tried with it first.
func (e *Engine) SetTempKey(id uint16, prk security.Key) {
	dk := security.TempExpand(prk)
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peer(id)
	p.temp = &dk
	// a receiver EI we sent stays valid: the frame answering it is tried with this key
	if p.state != spanLocalEI {
		p.state, p.span, p.sentNonce = spanNone, nil, nil
	}
}

// Idle reports whether nothing is shared or pending with peer id: no SPAN and no
// entropy input exchanged.
func (e *Engine) Idle(id uint16) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peers[id]
	return p == nil || p.state == spanNone
}

// ClearTempKey removes the bootstrapping key.
func (e *Engine) ClearTempKey(id uint16) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.peers[id]; p != nil {
		p.temp = nil
		p.dropStale()
	}
}

// Reset forgets the SPAN with peer id; the next frame resynchronises.
func (e *Engine) Reset(id uint16) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.peers[id]; p != nil {
		p.state, p.span, p.sentNonce = spanNone, nil, nil
	}
}

// Forget drops everything about peer id (excluded node).
func (e *Engine) Forget(id uint16) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.peers, id)
}

// NonceGet builds a Nonce Get to peer id.
func (e *Engine) NonceGet(id uint16) []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peer(id)
	p.seq++
	return NonceGet{Seq: p.seq}.Encode()
}

// NonceReport builds a Nonce Report SOS with a fresh receiver entropy input, answering a
// frame that failed; it also flags multicast groups that are out of sync.
func (e *Engine) NonceReport(id uint16) ([]byte, error) {
	ei, err := security.GenerateEntropyInput()
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.nonceReport(e.peer(id), ei), nil
}

// AnswerNonceGet answers the peer's Nonce Get like NonceReport; a repeated one (same
// sequence number) gets ErrDuplicate: a second answer would replace the entropy input
// the peer already used.
func (e *Engine) AnswerNonceGet(id uint16, g NonceGet) ([]byte, error) {
	ei, err := security.GenerateEntropyInput()
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peer(id)
	if int(g.Seq) == p.lastSeq {
		return nil, ErrDuplicate
	}
	p.lastSeq = int(g.Seq)
	return e.nonceReport(p, ei), nil
}

// nonceReport builds a Nonce Report SOS on ei; e.mu held.
func (e *Engine) nonceReport(p *peer, ei [security.EntropyInputSize]byte) []byte {
	p.seq++
	p.state, p.span, p.ei, p.sentNonce = spanLocalEI, nil, ei, nil
	r := NonceReport{Seq: p.seq, SOS: true, REI: ei}
	for g, m := range p.mpans {
		if !m.ok {
			r.MOS = true
			delete(p.mpans, g)
		}
	}
	return r.Encode()
}

// MOSReport builds a Nonce Report asking only for a new MPAN.
func (e *Engine) MOSReport(id uint16) []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peer(id)
	p.seq++
	for g, m := range p.mpans {
		if !m.ok {
			delete(p.mpans, g)
		}
	}
	return NonceReport{Seq: p.seq, MOS: true}.Encode()
}

// HandleNonceReport takes the peer's Nonce Report: with SOS, the next frame to it
// establishes a new SPAN from its entropy input. A repeated one (same sequence number)
// is ErrDuplicate and changes nothing.
func (e *Engine) HandleNonceReport(id uint16, r NonceReport) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peer(id)
	if int(r.Seq) == p.lastSeq {
		return ErrDuplicate
	}
	p.lastSeq = int(r.Seq)
	if r.SOS {
		p.state, p.span, p.ei, p.sentNonce = spanRemoteEI, nil, r.REI, nil
	}
	return nil
}

// Encapsulate encrypts cmd for peer id with the temporary key while bootstrapping, else
// with the SPAN's class (a new SPAN uses the highest granted class). ErrNoSPAN asks
// the caller to get a nonce first.
func (e *Engine) Encapsulate(id uint16, cmd []byte) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peer(id)
	var exts []Extension
	switch p.state {
	case spanReady:
	case spanRemoteEI:
		class, temp := p.granted.Highest(), p.temp != nil
		dk, ok := e.keysFor(id, p, class, temp)
		if !ok {
			return nil, ErrNoKey
		}
		sei, err := security.GenerateEntropyInput()
		if err != nil {
			return nil, err
		}
		span, err := security.NewSPAN(sei[:], p.ei[:], dk.Personalization)
		if err != nil {
			return nil, err
		}
		p.state, p.span, p.spanClass, p.spanTemp = spanReady, span, class, temp
		exts = append(exts, Extension{Type: ExtSPAN, Critical: true, Data: sei[:]})
	default:
		return nil, ErrNoSPAN
	}
	dk, ok := e.keysFor(id, p, p.spanClass, p.spanTemp)
	if !ok {
		p.state, p.span, p.sentNonce = spanNone, nil, nil
		return nil, ErrNoKey
	}
	p.seq++
	var flags byte
	if len(exts) > 0 {
		flags |= 0x01
	}
	frame := appendExtensions([]byte{CC, CmdMessageEncapsulation, p.seq, flags}, exts)
	aad := e.aad(e.own, id, len(frame)+len(cmd)+security.TagSize, frame[2:])
	nonce := p.span.NextNonce()
	p.sentNonce = &nonce
	return security.NewCCM(dk.CCM).Seal(frame, nonce[:], cmd, aad), nil
}

// aad is the CCM additional data: sender, destination (16-bit when either is Long Range),
// home id, length of the whole frame and its unencrypted part from the sequence number on.
func (e *Engine) aad(src, dst uint16, length int, unencrypted []byte) []byte {
	b := make([]byte, 0, 10+len(unencrypted))
	if isLR(src) || isLR(dst) {
		b = binary.BigEndian.AppendUint16(b, src)
		b = binary.BigEndian.AppendUint16(b, dst)
	} else {
		b = append(b, byte(src), byte(dst))
	}
	b = binary.BigEndian.AppendUint32(b, e.homeID)
	b = binary.BigEndian.AppendUint16(b, uint16(length))
	return append(b, unencrypted...)
}

// Message is a decapsulated frame.
type Message struct {
	Command []byte
	Class   Class // class whose key authenticated the frame (0 with Temp)
	Temp    bool  // authenticated with the bootstrapping key
	// MOS: the peer's singlecast follow-up names a group we lost; answer with MOSReport.
	MOS bool
}

// Decapsulate authenticates and decrypts a Message Encapsulation from peer id. multicast
// is the receive status of the frame. A frame that does not authenticate is never returned.
func (e *Engine) Decapsulate(id uint16, frame []byte, multicast bool) (Message, error) {
	if len(frame) < 4 || frame[0] != CC || frame[1] != CmdMessageEncapsulation {
		return Message{}, errMalformed
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.peer(id)
	seq, flags := frame[2], frame[3]
	off := 4
	var exts []Extension
	if flags&0x01 != 0 {
		var n int
		var err error
		exts, n, err = parseExtensions(frame[off:], len(frame)-off-security.TagSize, false)
		if err != nil {
			if !multicast {
				p.state, p.span, p.sentNonce = spanNone, nil, nil
			}
			return Message{}, ErrAuth
		}
		off += n
	}
	if len(frame) < off+security.TagSize {
		return Message{}, errMalformed
	}
	var group *byte
	if g := find(exts, ExtMGRP); g != nil {
		group = &g.Data[0]
	}
	if multicast {
		if group == nil {
			return Message{}, errMalformed
		}
		return e.openMulticast(id, p, *group, frame, off)
	}
	// a frame opening a SPAN on our fresh entropy input cannot be a replay; its sequence
	// number may repeat the last one after the peer lost its state
	if int(seq) == p.lastSeq && !(p.state == spanLocalEI && find(exts, ExtSPAN) != nil) {
		return Message{}, ErrDuplicate
	}
	aad := e.aad(id, e.own, len(frame), frame[2:off])
	ct := frame[off:]

	var plain []byte
	switch spanExt := find(exts, ExtSPAN); {
	case p.state == spanReady && spanExt == nil:
		dk, ok := e.keysFor(id, p, p.spanClass, p.spanTemp)
		if ok && p.sentNonce != nil && (p.lastSeq < 0 || seq == byte(p.lastSeq+1)) {
			plain, _ = security.NewCCM(dk.CCM).Open(nil, p.sentNonce[:], ct, aad)
		}
		for i := 0; ok && i < decryptAttempts && plain == nil; i++ {
			nonce := p.span.NextNonce()
			plain, _ = security.NewCCM(dk.CCM).Open(nil, nonce[:], ct, aad)
		}
	case p.state == spanLocalEI && spanExt != nil:
		type cand struct {
			class Class
			temp  bool
		}
		var cands []cand
		if p.temp != nil {
			cands = append(cands, cand{0, true})
		}
		// only the highest class: a lower key is shared with weaker nodes and must not speak for this one
		if c := p.granted.Highest(); c != 0 {
			cands = append(cands, cand{c, false})
		}
		for _, c := range cands {
			dk, ok := e.keysFor(id, p, c.class, c.temp)
			if !ok {
				continue
			}
			span, err := security.NewSPAN(spanExt.Data, p.ei[:], dk.Personalization)
			if err != nil {
				continue
			}
			nonce := span.NextNonce()
			if plain, _ = security.NewCCM(dk.CCM).Open(nil, nonce[:], ct, aad); plain != nil {
				p.state, p.span, p.spanClass, p.spanTemp = spanReady, span, c.class, c.temp
				break
			}
		}
	case p.state == spanNone || p.state == spanRemoteEI:
		return Message{}, ErrNoSPAN
	}
	if plain == nil {
		p.state, p.span, p.sentNonce = spanNone, nil, nil
		return Message{}, ErrAuth
	}
	p.lastSeq = int(seq)
	p.sentNonce = nil
	msg := Message{Class: p.spanClass, Temp: p.spanTemp}
	if p.spanTemp {
		msg.Class = 0
	}
	if flags&0x02 != 0 {
		enc, n, err := parseExtensions(plain, len(plain), true)
		if err != nil {
			return Message{}, errMalformed
		}
		plain = plain[n:]
		if m := find(enc, ExtMPAN); m != nil {
			st := &mpan{ok: true}
			copy(st.state[:], m.Data[1:])
			if p.mpans == nil {
				p.mpans = map[byte]*mpan{}
			}
			p.mpans[m.Data[0]] = st
		}
	}
	if group != nil {
		// a follow-up advances the MPAN only for a multicast we missed
		if m := p.mpans[*group]; m != nil && m.ok {
			if !m.got {
				incr(&m.state)
			}
			m.got = false
		} else {
			msg.MOS = true
		}
	}
	msg.Command = plain
	return msg, nil
}

// openMulticast decrypts a multicast frame with the group's MPAN; e.mu held.
func (e *Engine) openMulticast(id uint16, p *peer, group byte, frame []byte, off int) (Message, error) {
	m := p.mpans[group]
	if m == nil || !m.ok {
		if p.mpans == nil {
			p.mpans = map[byte]*mpan{}
		}
		p.mpans[group] = &mpan{}
		return Message{}, ErrNoMPAN
	}
	class := p.granted.Highest()
	dk, ok := e.keysFor(id, p, class, false)
	if !ok {
		return Message{}, ErrNoKey
	}
	b, err := aes.NewCipher(dk.MPAN[:])
	if err != nil {
		return Message{}, err
	}
	aad := e.aad(id, uint16(group), len(frame), frame[2:off])
	var block [16]byte
	for i := 0; i < decryptAttempts; i++ {
		b.Encrypt(block[:], m.state[:])
		incr(&m.state)
		if plain, _ := security.NewCCM(dk.CCM).Open(nil, block[:security.NonceSize], frame[off:], aad); plain != nil {
			clear(block[:])
			m.got = true
			return Message{Command: plain, Class: class}, nil
		}
	}
	clear(block[:])
	m.ok = false
	return Message{}, ErrAuth
}

// incr adds 1 to a 128-bit big-endian counter.
func incr(v *[16]byte) {
	for i := 15; i >= 0; i-- {
		v[i]++
		if v[i] != 0 {
			return
		}
	}
}
