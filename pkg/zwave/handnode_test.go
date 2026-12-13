package zwave

import (
	"crypto/aes"
	"crypto/rand"
	"encoding/binary"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	"github.com/Domktorymysli/vclu/pkg/zwave/security"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

// handNode speaks S2 as an included node, built by hand from the security primitives and
// not from s2.Engine, so a test of the controller does not mirror the engine's own logic.
type handNode struct {
	t    *testing.T
	home uint32
	id   uint16
	dk   security.DerivedKeys
	seq  byte
	span *security.SPAN
}

// silentNode takes every frame and answers none: the sim's side of a hand-scripted node.
type silentNode struct{}

func (silentNode) NIF() sim.NodeInfo {
	return sim.NodeInfo{Generic: 0x10, Listening: true, CommandClasses: []byte{sim.CCZWavePlusInfo, s2.CC}}
}
func (silentNode) Handle([]byte) [][]byte { return nil }

// handOver replaces the sim's node id with a silent one and returns a hand node holding its
// S2 Unauthenticated key.
func handOver(t *testing.T, h *harness, id uint16) *handNode {
	t.Helper()
	keys, err := NewStore(h.dir).LoadOrCreateKeys(0xC0FFEE01)
	if err != nil {
		t.Fatal(err)
	}
	h.sim.AddNode(id, silentNode{})
	return &handNode{t: t, home: 0xC0FFEE01, id: id, dk: security.NetworkKeyExpand(security.Key(keys.S2Unauthenticated)), seq: 100}
}

func (hn *handNode) nonceGet() []byte {
	hn.seq++
	return []byte{s2.CC, s2.CmdNonceGet, hn.seq}
}

func (hn *handNode) nonceReport(rei [16]byte) []byte {
	hn.seq++
	return append([]byte{s2.CC, s2.CmdNonceReport, hn.seq, 0x01}, rei[:]...)
}

// aad is the auth data: sender, receiver, home id, frame length, header from the sequence number.
func (hn *handNode) aad(src, dst byte, length int, header []byte) []byte {
	b := []byte{src, dst}
	b = binary.BigEndian.AppendUint32(b, hn.home)
	b = binary.BigEndian.AppendUint16(b, uint16(length))
	return append(b, header...)
}

// seal encrypts cmd to the controller. With rei it opens a SPAN on the controller's entropy
// input (SPAN extension); mgrp adds a multicast group extension, mpan an encrypted MPAN.
func (hn *handNode) seal(rei *[16]byte, mgrp *byte, mpan []byte, cmd []byte) []byte {
	hn.t.Helper()
	var exts [][]byte
	if rei != nil {
		var sei [16]byte
		rand.Read(sei[:])
		span, err := security.NewSPAN(sei[:], rei[:], hn.dk.Personalization)
		if err != nil {
			hn.t.Fatal(err)
		}
		hn.span = span
		exts = append(exts, append([]byte{18, 0x41}, sei[:]...))
	}
	if mgrp != nil {
		exts = append(exts, []byte{3, 0x43, *mgrp})
	}
	hn.seq++
	var flags byte
	if len(exts) > 0 {
		flags |= 0x01
	}
	plain := cmd
	if mpan != nil {
		flags |= 0x02
		plain = append(append([]byte{19, 0x42}, mpan...), cmd...)
	}
	frame := []byte{s2.CC, s2.CmdMessageEncapsulation, hn.seq, flags}
	for i, e := range exts {
		if i < len(exts)-1 {
			e[1] |= 0x80
		}
		frame = append(frame, e...)
	}
	nonce := hn.span.NextNonce()
	aad := hn.aad(byte(hn.id), sim.ControllerID, len(frame)+len(plain)+security.TagSize, frame[2:])
	return security.NewCCM(hn.dk.CCM).Seal(frame, nonce[:], plain, aad)
}

// multicast encrypts cmd to group with the MPAN state, which it then advances.
func (hn *handNode) multicast(group byte, state *[16]byte, cmd []byte) []byte {
	hn.seq++
	frame := []byte{s2.CC, s2.CmdMessageEncapsulation, hn.seq, 0x01, 3, 0x43, group}
	b, _ := aes.NewCipher(hn.dk.MPAN[:])
	var block [16]byte
	b.Encrypt(block[:], state[:])
	for i := 15; i >= 0; i-- {
		if state[i]++; state[i] != 0 {
			break
		}
	}
	aad := hn.aad(byte(hn.id), group, len(frame)+len(cmd)+security.TagSize, frame[2:])
	return security.NewCCM(hn.dk.CCM).Seal(frame, block[:security.NonceSize], cmd, aad)
}

// open decrypts a frame the controller sent that opens a SPAN on rei; nil when it does not.
func (hn *handNode) open(rei [16]byte, frame []byte) []byte {
	if len(frame) < 6+18 || frame[3]&0x01 == 0 || frame[4] != 18 || frame[5]&0x3F != 0x01 {
		return nil
	}
	span, err := security.NewSPAN(frame[6:22], rei[:], hn.dk.Personalization)
	if err != nil {
		return nil
	}
	off := 4 + 18
	nonce := span.NextNonce()
	aad := hn.aad(sim.ControllerID, byte(hn.id), len(frame), frame[2:off])
	plain, err := security.NewCCM(hn.dk.CCM).Open(nil, nonce[:], frame[off:], aad)
	if err != nil {
		return nil
	}
	return plain
}

// sentTo lists the commands the host sent node id from the index from of Received on.
func sentTo(s *sim.Sim, id uint16, from int) [][]byte {
	var out [][]byte
	for i, f := range s.Received() {
		if i < from || f.Func != sa.FuncSendData {
			continue
		}
		if r, err := sa.DecodeSendData(f.Payload, s.NodeIDType()); err == nil && r.Node == id {
			out = append(out, r.Command)
		}
	}
	return out
}

// s2Of keeps the Security 2 commands with command id c.
func s2Of(cmds [][]byte, c byte) [][]byte {
	var out [][]byte
	for _, cmd := range cmds {
		if len(cmd) >= 2 && cmd[0] == s2.CC && cmd[1] == c {
			out = append(out, cmd)
		}
	}
	return out
}
