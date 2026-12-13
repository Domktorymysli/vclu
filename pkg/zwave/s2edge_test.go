package zwave

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave/s2"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

// A Nonce Get repeated with the same sequence number (a retransmission) gets no second
// Nonce Report: that one would replace the entropy input the node already used.
func TestS2DuplicateNonceGetAnsweredOnce(t *testing.T) {
	h, _, fid := secureHarness(t)
	id := uint16(fid)
	hn := handOver(t, h, id)
	mark := len(h.sim.Received())

	get := hn.nonceGet()
	h.sim.InjectRaw(id, get)
	h.sim.InjectRaw(id, get)
	var reps [][]byte
	waitFor(t, "nonce report", func() bool {
		reps = s2Of(sentTo(h.sim, id, mark), s2.CmdNonceReport)
		return len(reps) > 0
	})
	c, err := s2.Decode(reps[0])
	if err != nil || !c.(s2.NonceReport).SOS {
		t.Fatalf("nonce report % x: %v", reps[0], err)
	}
	rei := c.(s2.NonceReport).REI
	h.sim.InjectRaw(id, hn.seal(&rei, nil, nil, []byte{sim.CCSwitchBinary, 0x03, 0x00}))
	h.waitEvent("report under the first nonce", func(ev event) bool { return value(fid, "switch")(ev) && ev["value"] == 0.0 })
	if n := len(s2Of(sentTo(h.sim, id, mark), s2.CmdNonceReport)); n != 1 {
		t.Fatalf("%d Nonce Reports for one Nonce Get", n)
	}
}

// A Nonce Report SOS the node repeats (same sequence number) counts as one failure: one
// resend, then nothing more.
func TestS2RepeatedNonceReportResendsOnce(t *testing.T) {
	h, _, fid := secureHarness(t, func(o *Options) { o.S2Verify = 5 * time.Second })
	id := uint16(fid)
	hn := handOver(t, h, id)
	for i, v := range []int{255, 0} {
		req := fmt.Sprintf("s%d", i)
		h.call("send", fmt.Sprintf(`{"node":%d,"cc":37,"cmd":1,"payload":[%d]}`, id, v), req)
		h.waitEvent(req, func(ev event) bool { return ev["type"] == "result" && ev["req"] == req && ev["ok"] == true })
	}
	mark := len(h.sim.Received())
	var rei [16]byte
	rand.Read(rei[:])
	rep := hn.nonceReport(rei)
	h.sim.InjectRaw(id, rep)
	h.sim.InjectRaw(id, rep)
	waitFor(t, "resend", func() bool { return len(s2Of(sentTo(h.sim, id, mark), s2.CmdMessageEncapsulation)) > 0 })
	// the worker finishes the resync before this command
	h.call("send", fmt.Sprintf(`{"node":%d,"cc":37,"cmd":2}`, id), "after")
	h.waitEvent("after", func(ev event) bool { return ev["type"] == "result" && ev["req"] == "after" })
	frames := s2Of(sentTo(h.sim, id, mark), s2.CmdMessageEncapsulation)
	if len(frames) != 2 {
		t.Fatalf("%d frames after a repeated Nonce Report, want one resend and the next command", len(frames))
	}
	if got := hn.open(rei, frames[0]); !bytes.Equal(got, []byte{0x25, 0x01, 0x00}) {
		t.Fatalf("resend = % x, want the last command under the node's nonce", got)
	}
}

// A multicast from a group we do not know is dropped; our next Nonce Report says MOS, the
// node hands over the group's MPAN, and its next multicast decrypts.
func TestS2UnknownMulticastGroupResyncs(t *testing.T) {
	h, _, fid := secureHarness(t)
	id := uint16(fid)
	hn := handOver(t, h, id)
	const group = 7
	var mpan [16]byte
	rand.Read(mpan[:])
	state := mpan

	h.sim.InjectRx(id, sa.RxMulticast, hn.multicast(group, &state, []byte{sim.CCSwitchBinary, 0x03, 0x00}))
	// the singlecast follow-up needs a nonce: the Nonce Report carries MOS
	mark := len(h.sim.Received())
	h.sim.InjectRaw(id, hn.nonceGet())
	var reps [][]byte
	waitFor(t, "nonce report", func() bool {
		reps = s2Of(sentTo(h.sim, id, mark), s2.CmdNonceReport)
		return len(reps) > 0
	})
	c, err := s2.Decode(reps[0])
	if err != nil || !c.(s2.NonceReport).SOS || !c.(s2.NonceReport).MOS {
		t.Fatalf("Nonce Report after a lost group: % x %v", reps[0], err)
	}
	rei := c.(s2.NonceReport).REI
	g := byte(group)
	h.sim.InjectRaw(id, hn.seal(&rei, &g, nil, []byte{sim.CCSwitchBinary, 0x03, 0x00}))
	h.waitEvent("follow-up", func(ev event) bool { return value(fid, "switch")(ev) && ev["value"] == 0.0 })

	// the node answers MOS with the group's MPAN (its state for the next multicast)
	h.sim.InjectRaw(id, hn.seal(nil, nil, append([]byte{group}, state[:]...), []byte{sim.CCSwitchBinary, 0x03, 0xFF}))
	h.waitEvent("MPAN frame", func(ev event) bool { return value(fid, "switch")(ev) && ev["value"] == 1.0 })
	h.sim.InjectRx(id, sa.RxMulticast, hn.multicast(group, &state, []byte{sim.CCSwitchBinary, 0x03, 0x00}))
	h.waitEvent("multicast", func(ev event) bool { return value(fid, "switch")(ev) && ev["value"] == 0.0 })

	// the follow-up of a multicast we received does not advance the MPAN a second time
	h.sim.InjectRaw(id, hn.seal(nil, &g, nil, []byte{sim.CCSwitchBinary, 0x03, 0x00}))
	h.sim.InjectRx(id, sa.RxMulticast, hn.multicast(group, &state, []byte{sim.CCSwitchBinary, 0x03, 0xFF}))
	h.waitEvent("multicast after a follow-up", func(ev event) bool { return value(fid, "switch")(ev) && ev["value"] == 1.0 })
	// the follow-up of a multicast we missed does
	hn.multicast(group, &state, []byte{sim.CCSwitchBinary, 0x03, 0x00}) // lost on air
	h.sim.InjectRaw(id, hn.seal(nil, &g, nil, []byte{sim.CCSwitchBinary, 0x03, 0x00}))
	h.waitEvent("follow-up of a lost multicast", func(ev event) bool { return value(fid, "switch")(ev) && ev["value"] == 0.0 })
	h.sim.InjectRx(id, sa.RxMulticast, hn.multicast(group, &state, []byte{sim.CCSwitchBinary, 0x03, 0xFF}))
	h.waitEvent("next multicast", func(ev event) bool { return value(fid, "switch")(ev) && ev["value"] == 1.0 })
}
