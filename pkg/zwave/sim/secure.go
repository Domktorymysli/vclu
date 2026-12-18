package sim

import (
	"errors"
	"slices"
	"sync"

	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	"github.com/Domktorymysli/vclu/pkg/zwave/security"
)

// SecureNode wraps a node with the joining side of Security 2: it bootstraps when the
// controller sends KEX Get, then takes and sends every application frame S2 encapsulated.
// Plain frames are accepted only for Z-Wave Plus Info and Security 2 once it is secure.
type SecureNode struct {
	mu        sync.Mutex
	inner     Node
	requested s2.Class
	priv      *security.PrivateKey
	pub       security.PublicKey
	eng       *s2.Engine
	id        uint16
	set       s2.KEXSet    // the controller's KEX Set
	prk       security.Key // CKDF PRK of the temporary key
	got       s2.Class     // keys received and verified
	secure    s2.Class     // granted, after Transfer End
	pending   []outgoing   // frames waiting for the controller's nonce
	last      []byte       // last plaintext sent encrypted, resent on a Nonce Report SOS
	resends   int
	kexFail   byte
	tamper    bool
	lastFrame []byte
	noCSR     bool
	script    func(s2.Command) []s2.Command
	tempVerif bool
	keysGot   s2.Class // every key a Network Key Report brought, kept across aborts
}

type outgoing struct {
	cmd   []byte
	after func()
}

// NewSecureNode makes inner an S2 node asking for the classes requested.
func NewSecureNode(inner Node, requested s2.Class) *SecureNode {
	priv, pub, err := security.GenerateKeyPair()
	if err != nil {
		panic(err)
	}
	return &SecureNode{inner: inner, requested: requested, priv: priv, pub: pub}
}

// NewSecureSwitch is a binary switch asking for S2 Unauthenticated (no PIN).
func NewSecureSwitch() *SecureNode { return NewSecureNode(NewSwitch(), s2.Unauthenticated) }

// NewSecureSwitchAuth is a binary switch asking for S2 Authenticated and Unauthenticated;
// its PIN is PIN().
func NewSecureSwitchAuth() *SecureNode {
	return NewSecureNode(NewSwitch(), s2.Authenticated|s2.Unauthenticated)
}

// Inner returns the wrapped node.
func (sn *SecureNode) Inner() Node { return sn.inner }

// PIN is the first five digits of the DSK, as printed on the device.
func (sn *SecureNode) PIN() string { return sn.pub.DSK().PINString() }

// DSK is the full DSK.
func (sn *SecureNode) DSK() string { return sn.pub.DSK().String() }

// Granted returns the classes the node holds after bootstrapping.
func (sn *SecureNode) Granted() s2.Class {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	return sn.secure
}

// KEXFail returns the KEX Fail type the controller sent, 0 if none.
func (sn *SecureNode) KEXFail() byte {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	return sn.kexFail
}

// ForgetSPAN drops the shared nonce state, as after a power cycle.
func (sn *SecureNode) ForgetSPAN() {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	if sn.eng != nil {
		sn.eng.Reset(ControllerID)
	}
}

// TamperNext inverts the last command byte of the next encrypted frame it sends; without
// authentication CTR would decrypt it to the inverted value.
func (sn *SecureNode) TamperNext() {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	sn.tamper = true
}

// IgnoreCommandsSupportedGet makes the node never answer S2 Commands Supported Get.
func (sn *SecureNode) IgnoreCommandsSupportedGet() {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	sn.noCSR = true
}

// ScriptKEX passes every key exchange command the node sends through f, which returns what
// goes out instead: nil drops it, a KEX Fail (sent plain) cancels; a command repeated right
// after itself goes out again as the same frame (a retransmission), wrapped in Fresh it is
// sealed again as a new frame.
func (sn *SecureNode) ScriptKEX(f func(s2.Command) []s2.Command) {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	sn.script = f
}

// Fresh in ScriptKEX's result sends its command as a new frame even right after itself.
type Fresh struct{ s2.Command }

// VerifyUnderTempKey makes the node send Network Key Verify under the temporary key.
func (sn *SecureNode) VerifyUnderTempKey() {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	sn.tempVerif = true
}

// KeysReceived returns the classes of every network key the controller sent it.
func (sn *SecureNode) KeysReceived() s2.Class {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	return sn.keysGot
}

// LastFrame returns the last encrypted frame it sent, for replay tests.
func (sn *SecureNode) LastFrame() []byte {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	return slices.Clone(sn.lastFrame)
}

func (sn *SecureNode) NIF() NodeInfo {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	ni := sn.inner.NIF()
	if sn.secure != 0 {
		ni.CommandClasses = []byte{CCZWavePlusInfo, s2.CC}
	} else {
		ni.CommandClasses = append(slices.Clone(ni.CommandClasses), s2.CC)
	}
	return ni
}

// Handle is the plain path; the simulator routes through fromHost instead.
func (sn *SecureNode) Handle(cmd []byte) [][]byte { return nil }

func (sn *SecureNode) attach(homeID uint32, id uint16) {
	if sn.eng == nil || sn.id != id {
		sn.eng, sn.id = s2.NewEngine(homeID, id), id
	}
}

// fromHost takes a frame from the controller and returns the raw frames it answers with.
func (sn *SecureNode) fromHost(homeID uint32, id uint16, cmd []byte) [][]byte {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	sn.attach(homeID, id)
	if len(cmd) < 2 {
		return nil
	}
	if cmd[0] != s2.CC {
		if sn.secure != 0 && cmd[0] != CCZWavePlusInfo {
			return nil // secure classes only under S2
		}
		return sn.inner.Handle(cmd)
	}
	if cmd[1] == s2.CmdMessageEncapsulation {
		msg, err := sn.eng.Decapsulate(ControllerID, cmd, false)
		if errors.Is(err, s2.ErrDuplicate) {
			return nil
		}
		if err != nil {
			rep, err := sn.eng.NonceReport(ControllerID)
			if err != nil {
				return nil
			}
			return [][]byte{rep}
		}
		return sn.decrypted(msg)
	}
	c, err := s2.Decode(cmd)
	if err != nil {
		return nil
	}
	switch v := c.(type) {
	case s2.NonceGet:
		rep, err := sn.eng.AnswerNonceGet(ControllerID, v)
		if err != nil {
			return nil
		}
		return [][]byte{rep}
	case s2.NonceReport:
		if !v.SOS || sn.eng.HandleNonceReport(ControllerID, v) != nil {
			return nil
		}
		if len(sn.pending) > 0 {
			return sn.flush()
		}
		if sn.last != nil && sn.resends < 2 {
			sn.resends++
			return sn.seal(sn.last, nil)
		}
	case s2.KEXGet:
		return sn.kex(s2.KEXReport{Schemes: s2.KEXScheme1, Curves: s2.Curve25519, Keys: sn.requested}, true, nil)
	case s2.KEXSet:
		if v.Echo || v.Keys&^sn.requested != 0 {
			return sn.fail(s2.FailKEXKey)
		}
		sn.set, sn.got = v, 0
		pub := sn.pub
		if v.Keys&(s2.Authenticated|s2.AccessControl) != 0 {
			pub[0], pub[1] = 0, 0 // the user types these as the PIN
		}
		return sn.kex(s2.PublicKeyReport{Key: pub}, true, nil)
	case s2.PublicKeyReport:
		if !v.Including || sn.set.Keys == 0 {
			return nil
		}
		secret, err := sn.priv.SharedSecret(v.Key)
		if err != nil {
			return sn.fail(s2.FailCancel)
		}
		sn.prk = security.TempExtract(secret, v.Key, sn.pub)
		sn.eng.SetTempKey(ControllerID, sn.prk)
		echo := sn.set
		echo.Echo = true
		return sn.kex(echo, false, nil)
	case s2.KEXFail:
		sn.kexFail = v.Type
		sn.abort()
	}
	return nil
}

// decrypted handles a frame that authenticated.
func (sn *SecureNode) decrypted(msg s2.Message) [][]byte {
	if len(msg.Command) < 2 {
		return nil
	}
	if msg.Command[0] != s2.CC {
		if msg.Temp || sn.secure == 0 {
			return nil
		}
		var out [][]byte
		for _, r := range sn.inner.Handle(msg.Command) {
			out = append(out, sn.send(r, nil)...)
		}
		return out
	}
	c, err := s2.Decode(msg.Command)
	if err != nil {
		return nil
	}
	switch v := c.(type) {
	case s2.KEXReport:
		if !msg.Temp || !v.Echo || v.Keys != sn.requested {
			return sn.fail(s2.FailAuth)
		}
		return sn.nextKey()
	case s2.NetworkKeyReport:
		want := (sn.set.Keys &^ sn.got).Highest()
		if !msg.Temp || v.Class != want {
			return sn.fail(s2.FailKeyReport)
		}
		sn.eng.SetNetworkKey(v.Class, sn.id > 255, v.Key)
		sn.got |= v.Class
		sn.keysGot |= v.Class
		if sn.tempVerif {
			return sn.kex(s2.NetworkKeyVerify{}, false, nil)
		}
		// verify under the new key, then back to the temporary one
		sn.eng.ClearTempKey(ControllerID)
		sn.eng.SetGranted(ControllerID, v.Class)
		return sn.kex(s2.NetworkKeyVerify{}, false, func() {
			sn.eng.SetGranted(ControllerID, 0)
			sn.eng.SetTempKey(ControllerID, sn.prk)
		})
	case s2.TransferEnd:
		if msg.Temp && v.KeyVerified {
			return sn.nextKey()
		}
	case s2.CommandsSupportedGet:
		if msg.Temp || sn.noCSR {
			return nil
		}
		var secure []byte
		for _, c := range sn.inner.NIF().CommandClasses {
			if c != CCZWavePlusInfo {
				secure = append(secure, c)
			}
		}
		return sn.send(s2.CommandsSupportedReport{Classes: secure}.Encode(), nil)
	case s2.KEXFail:
		sn.kexFail = v.Type
		sn.abort()
	}
	return nil
}

// nextKey asks for the next granted key, or ends the key exchange.
func (sn *SecureNode) nextKey() [][]byte {
	if next := (sn.set.Keys &^ sn.got).Highest(); next != 0 {
		return sn.kex(s2.NetworkKeyGet{Class: next}, false, nil)
	}
	return sn.kex(s2.TransferEnd{KeyRequestComplete: true}, false, func() {
		sn.eng.ClearTempKey(ControllerID)
		sn.eng.SetGranted(ControllerID, sn.set.Keys)
		sn.eng.Reset(ControllerID)
		sn.secure = sn.set.Keys
	})
}

func (sn *SecureNode) fail(t byte) [][]byte {
	sn.abort()
	return [][]byte{s2.KEXFail{Type: t}.Encode()}
}

func (sn *SecureNode) abort() {
	sn.eng.ClearTempKey(ControllerID)
	sn.eng.SetGranted(ControllerID, 0)
	sn.set, sn.got, sn.secure, sn.pending, sn.last = s2.KEXSet{}, 0, 0, nil, nil
}

// kex sends a key exchange command through the script, plain or encrypted; after runs
// once the last of what goes out is sealed.
func (sn *SecureNode) kex(c s2.Command, plain bool, after func()) [][]byte {
	cmds := []s2.Command{c}
	if sn.script != nil {
		cmds = sn.script(c)
	}
	again := func(i int) bool {
		_, fresh := cmds[i].(Fresh)
		return i > 0 && !fresh && slices.Equal(cmds[i].Encode(), cmds[i-1].Encode())
	}
	last := len(cmds) - 1
	for last > 0 && again(last) {
		last--
	}
	var out [][]byte
	for i, x := range cmds {
		if again(i) {
			if len(out) > 0 {
				out = append(out, out[len(out)-1])
			}
			continue
		}
		if f, ok := x.(Fresh); ok {
			x = f.Command
		}
		if f, ok := x.(s2.KEXFail); ok {
			sn.abort()
			out = append(out, f.Encode())
			continue
		}
		var a func()
		if i == last {
			a = after
		}
		if !plain {
			out = append(out, sn.send(x.Encode(), a)...)
			continue
		}
		out = append(out, x.Encode())
		if a != nil {
			a()
		}
	}
	return out
}

// send encapsulates cmd, or queues it and asks the controller for a nonce.
func (sn *SecureNode) send(cmd []byte, after func()) [][]byte {
	if len(sn.pending) > 0 {
		sn.pending = append(sn.pending, outgoing{cmd, after})
		return nil
	}
	out := sn.seal(cmd, after)
	if out == nil {
		sn.pending = append(sn.pending, outgoing{cmd, after})
		return [][]byte{sn.eng.NonceGet(ControllerID)}
	}
	return out
}

// seal encapsulates cmd now; nil when no nonce is shared.
func (sn *SecureNode) seal(cmd []byte, after func()) [][]byte {
	frame, err := sn.eng.Encapsulate(ControllerID, cmd)
	if err != nil {
		return nil
	}
	if !slices.Equal(sn.last, cmd) {
		sn.resends = 0
	}
	sn.last = slices.Clone(cmd)
	if sn.tamper {
		sn.tamper = false
		frame[len(frame)-security.TagSize-1] ^= 0xFF
	}
	sn.lastFrame = slices.Clone(frame)
	if after != nil {
		after()
	}
	return [][]byte{frame}
}

// flush sends the queued frames after a nonce arrived.
func (sn *SecureNode) flush() [][]byte {
	var out [][]byte
	for len(sn.pending) > 0 {
		o := sn.pending[0]
		f := sn.seal(o.cmd, o.after)
		if f == nil {
			return append(out, sn.eng.NonceGet(ControllerID))
		}
		sn.pending = sn.pending[1:]
		out = append(out, f...)
	}
	return out
}

// toHost turns a command the node sends on its own into frames.
func (sn *SecureNode) toHost(homeID uint32, id uint16, cmd []byte) [][]byte {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	sn.attach(homeID, id)
	if sn.secure == 0 {
		return [][]byte{cmd}
	}
	return sn.send(cmd, nil)
}
