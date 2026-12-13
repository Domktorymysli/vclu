package sim_test

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

const wait = 10 * time.Second // upper bound only; tests never assert durations

func start(t *testing.T, cfg sa.Config) (*sa.Conn, *sim.Sim) {
	t.Helper()
	a, b := net.Pipe()
	s := sim.New(b, sim.Config{HomeID: 0xC0FFEE01, Region: sa.RegionEU, Logf: t.Logf})
	if cfg.Logf == nil {
		cfg.Logf = t.Logf
	}
	c := sa.NewConn(a, cfg)
	t.Cleanup(func() { c.Close(); s.Close() })
	return c, s
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), wait)
	t.Cleanup(cancel)
	return c
}

func request(t *testing.T, c *sa.Conn, fn byte, payload ...byte) []byte {
	t.Helper()
	res, err := c.Request(ctx(t), fn, payload)
	if err != nil {
		t.Fatalf("request 0x%02x: %v", fn, err)
	}
	return res.Payload
}

// sendData sends cmd to node and returns the tx status from the callback.
func sendData(t *testing.T, c *sa.Conn, node uint16, cmd ...byte) byte {
	t.Helper()
	id := c.NextCallbackID()
	p, err := sa.EncodeSendData(node, c.NodeIDType(), cmd, sa.TxDefault, id)
	if err != nil {
		t.Fatal(err)
	}
	_, cb, err := c.Do(ctx(t), sa.Call{Func: sa.FuncSendData, Payload: p, WantResponse: true,
		ResponseOK: sa.ResponseTrue, Callback: sa.MatchCallback(sa.FuncSendData, id)})
	if err != nil {
		t.Fatalf("send data: %v", err)
	}
	tx, err := sa.DecodeTxReport(cb.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return tx.Status
}

// next waits for an unsolicited frame accepted by match, skipping others.
func next(t *testing.T, c *sa.Conn, match func(sa.Frame) bool) sa.Frame {
	t.Helper()
	timeout := time.After(wait)
	for {
		select {
		case f, ok := <-c.Unsolicited():
			if !ok {
				t.Fatal("connection closed")
			}
			if match(f) {
				return f
			}
		case <-timeout:
			t.Fatal("frame did not arrive")
		}
	}
}

func command(t *testing.T, c *sa.Conn, node uint16) []byte {
	t.Helper()
	f := next(t, c, func(f sa.Frame) bool { return f.Func == sa.FuncApplicationCommandHandler })
	a, err := sa.DecodeAppCommand(f.Payload, c.NodeIDType())
	if err != nil {
		t.Fatal(err)
	}
	if a.Source != node {
		t.Fatalf("command from %d, want %d", a.Source, node)
	}
	return a.Command
}

func TestStartupSequence(t *testing.T) {
	c, s := start(t, sa.Config{})
	s.AddNode(2, sim.NewPlug())
	s.AddNode(260, sim.NewDimmer())

	if v, lib, err := sa.DecodeVersion(request(t, c, sa.FuncGetVersion)); err != nil || v != "Z-Wave 7.22" || lib == 0 {
		t.Fatal(v, lib, err)
	}
	caps, err := sa.DecodeCapabilities(request(t, c, sa.FuncGetCapabilities))
	if err != nil || !caps.Supports(sa.FuncSendData) || !caps.Supports(sa.FuncSerialAPISetup) || caps.Supports(sa.FuncSendDataBridge) {
		t.Fatalf("%+v %v", caps, err)
	}
	subs, err := sa.DecodeSetupSupported(request(t, c, sa.FuncSerialAPISetup, sa.EncodeSetupGetSupported()...), false)
	if err != nil || !bytes.Contains(subs, []byte{sa.SetupSetRFRegion}) {
		t.Fatal(subs, err)
	}
	if r, err := sa.DecodeSetupGetRegion(request(t, c, sa.FuncSerialAPISetup, sa.EncodeSetupGetRegion()...)); err != nil || r != sa.RegionEU {
		t.Fatal(r, err)
	}
	if ok, err := sa.DecodeSetupSet(request(t, c, sa.FuncSerialAPISetup, sa.EncodeSetupSetRegion(sa.RegionEULR)...), sa.SetupSetRFRegion); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if r, _ := sa.DecodeSetupGetRegion(request(t, c, sa.FuncSerialAPISetup, sa.EncodeSetupGetRegion()...)); r != sa.RegionEULR || s.Region() != sa.RegionEULR {
		t.Fatalf("region %x", r)
	}
	if ok, err := sa.DecodeSetupSet(request(t, c, sa.FuncSerialAPISetup, sa.EncodeSetupSetNodeIDType(sa.NodeID16)...), sa.SetupSetNodeIDType); err != nil || !ok {
		t.Fatal(ok, err)
	}
	c.SetNodeIDType(sa.NodeID16)
	home, own, err := sa.DecodeMemoryID(request(t, c, sa.FuncMemoryGetID), c.NodeIDType())
	if err != nil || home != 0xC0FFEE01 || own != sim.ControllerID {
		t.Fatalf("%x %d %v", home, own, err)
	}
	if cc, _ := sa.DecodeControllerCapabilities(request(t, c, sa.FuncGetControllerCapabilities)); cc&sa.CtrlSecondary != 0 {
		t.Fatalf("secondary %x", cc)
	}
	init, err := sa.DecodeInitData(request(t, c, sa.FuncGetInitData))
	if err != nil || len(init.Nodes) != 2 || init.Nodes[0] != 1 || init.Nodes[1] != 2 || init.Capabilities&sa.InitEndNode != 0 {
		t.Fatalf("%+v %v", init, err)
	}
	_, _, lr, err := sa.DecodeLongRangeNodes(request(t, c, sa.FuncGetLongRangeNodes, sa.EncodeGetLongRangeNodes(0)...))
	if err != nil || len(lr) != 1 || lr[0] != 260 {
		t.Fatal(lr, err)
	}
	info, err := sa.DecodeNodeProtocolInfo(request(t, c, sa.FuncGetNodeProtocolInfo, sa.EncodeNodeID(260, c.NodeIDType())...))
	if err != nil || !info.Listening() || info.Generic != 0x11 {
		t.Fatalf("%+v %v", info, err)
	}
}

func TestSendDataRoundTrip(t *testing.T) {
	c, s := start(t, sa.Config{})
	plug := sim.NewPlug()
	plug.SetPower(12.5)
	s.AddNode(2, plug)

	if st := sendData(t, c, 2, sim.CCSwitchBinary, 0x01, 0xFF); st != sa.TxStatusOK || !plug.On() {
		t.Fatalf("status %d on %v", st, plug.On())
	}
	sendData(t, c, 2, sim.CCSwitchBinary, 0x02)
	if cmd := command(t, c, 2); !bytes.Equal(cmd, []byte{sim.CCSwitchBinary, 0x03, 0xFF}) {
		t.Fatalf("% x", cmd)
	}
	sendData(t, c, 2, sim.CCMeter, 0x01, 0x10)
	if cmd := command(t, c, 2); !bytes.Equal(cmd, []byte{sim.CCMeter, 0x02, 0x21, 0x34, 0, 0, 0, 125}) {
		t.Fatalf("% x", cmd)
	}
	s.Inject(2, plug.Toggle())
	if cmd := command(t, c, 2); !bytes.Equal(cmd, []byte{sim.CCSwitchBinary, 0x03, 0x00}) {
		t.Fatalf("% x", cmd)
	}
	if st := sendData(t, c, 9, sim.CCBasic, 0x02); st != sa.TxStatusNoAck {
		t.Fatalf("unknown node status %d", st)
	}
	// Node info on request.
	request(t, c, sa.FuncRequestNodeInfo, 2)
	f := next(t, c, func(f sa.Frame) bool { return f.Func == sa.FuncApplicationUpdate })
	u, err := sa.DecodeAppUpdate(f.Payload, c.NodeIDType())
	if err != nil || u.Status != sa.UpdateNodeInfoReceived || u.NodeID != 2 || !bytes.Contains(u.Info.Supported, []byte{sim.CCMeter}) {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestRetriesAgainstSim(t *testing.T) {
	cfg := sa.Config{AckTimeout: 50 * time.Millisecond, RetryBase: time.Millisecond, RetryStep: time.Millisecond}
	c, s := start(t, cfg)
	s.NAKNext(2)
	request(t, c, sa.FuncGetVersion)
	s.CANNext(1)
	s.DropNext(1)
	request(t, c, sa.FuncGetVersion)
	s.InjectGarbage([]byte{0x00, 0xFF, sa.SOF, 0x02, 0x42})
	request(t, c, sa.FuncGetVersion)

	s.NAKNext(4)
	if _, err := c.Request(ctx(t), sa.FuncGetVersion, nil); err == nil {
		t.Fatal("request through four NAKs succeeded")
	}
}

func TestInclusionAndExclusion(t *testing.T) {
	c, s := start(t, sa.Config{})
	s.AddNode(2, sim.NewSwitch())
	dimmer := sim.NewDimmer()

	id := c.NextCallbackID()
	_, cb, err := c.Do(ctx(t), sa.Call{Func: sa.FuncAddNodeToNetwork,
		Payload:  sa.EncodeLearnMode(sa.AddNodeAny|sa.AddNodeFlagHighPower|sa.AddNodeFlagNWI, id),
		Callback: sa.MatchCallback(sa.FuncAddNodeToNetwork, id)})
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := sa.DecodeLearnStatus(cb.Payload, c.NodeIDType()); st.Status != sa.LearnReady {
		t.Fatalf("%+v", st)
	}
	s.QueueInclusion(dimmer) // the user presses the button

	learn := func(fn byte) sa.LearnStatus {
		f := next(t, c, func(f sa.Frame) bool { return f.Func == fn })
		st, err := sa.DecodeLearnStatus(f.Payload, c.NodeIDType())
		if err != nil || st.CallbackID != id {
			t.Fatalf("%+v %v", st, err)
		}
		return st
	}
	if st := learn(sa.FuncAddNodeToNetwork); st.Status != sa.LearnNodeFound {
		t.Fatalf("%+v", st)
	}
	st := learn(sa.FuncAddNodeToNetwork)
	if st.Status != sa.LearnAddingEndDev || st.NodeID != 3 || st.Info == nil || st.Info.Generic != 0x11 {
		t.Fatalf("%+v", st)
	}
	if st := learn(sa.FuncAddNodeToNetwork); st.Status != sa.LearnProtocolDone {
		t.Fatalf("%+v", st)
	}
	_, cb, err = c.Do(ctx(t), sa.Call{Func: sa.FuncAddNodeToNetwork, Payload: sa.EncodeLearnMode(sa.AddNodeStop, id),
		Callback: sa.MatchCallback(sa.FuncAddNodeToNetwork, id)})
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := sa.DecodeLearnStatus(cb.Payload, c.NodeIDType()); st.Status != sa.LearnDone || st.NodeID != 3 {
		t.Fatalf("%+v", st)
	}
	if s.Node(3) != dimmer {
		t.Fatal("dimmer not in network")
	}
	sendData(t, c, 3, sim.CCSwitchMulti, 0x01, 40)
	if dimmer.Level() != 40 {
		t.Fatalf("level %d", dimmer.Level())
	}

	// Exclusion: the node is queued first, then the host starts the mode.
	s.QueueExclusion(3)
	id = c.NextCallbackID()
	if _, _, err := c.Do(ctx(t), sa.Call{Func: sa.FuncRemoveNodeFromNetwork, Payload: sa.EncodeLearnMode(sa.RemoveNodeAny, id),
		Callback: sa.MatchCallback(sa.FuncRemoveNodeFromNetwork, id)}); err != nil {
		t.Fatal(err)
	}
	if st := learn(sa.FuncRemoveNodeFromNetwork); st.Status != sa.LearnNodeFound {
		t.Fatalf("%+v", st)
	}
	if st := learn(sa.FuncRemoveNodeFromNetwork); st.Status != sa.LearnAddingEndDev || st.NodeID != 3 {
		t.Fatalf("%+v", st)
	}
	if st := learn(sa.FuncRemoveNodeFromNetwork); st.Status != sa.LearnDone || st.NodeID != 3 {
		t.Fatalf("%+v", st)
	}
	if err := c.Send(ctx(t), sa.FuncRemoveNodeFromNetwork, sa.EncodeLearnMode(sa.RemoveNodeStop, 0)); err != nil {
		t.Fatal(err)
	}
	if ids := s.NodeIDs(); len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("nodes %v", ids)
	}
}

func TestLongRangeInclusion(t *testing.T) {
	c, s := start(t, sa.Config{})
	request(t, c, sa.FuncSerialAPISetup, sa.EncodeSetupSetNodeIDType(sa.NodeID16)...)
	c.SetNodeIDType(sa.NodeID16)
	id := c.NextCallbackID()
	s.QueueInclusion(sim.NewPlug())
	if _, _, err := c.Do(ctx(t), sa.Call{Func: sa.FuncAddNodeToNetwork, Payload: sa.EncodeLearnMode(sa.AddNodeAny|sa.AddNodeFlagLR, id),
		Callback: sa.MatchCallback(sa.FuncAddNodeToNetwork, id)}); err != nil {
		t.Fatal(err)
	}
	f := next(t, c, func(f sa.Frame) bool {
		return f.Func == sa.FuncAddNodeToNetwork && len(f.Payload) > 1 && f.Payload[1] == sa.LearnAddingEndDev
	})
	st, err := sa.DecodeLearnStatus(f.Payload, sa.NodeID16)
	if err != nil || st.NodeID != 256 {
		t.Fatalf("%+v %v", st, err)
	}
	if status := sendData(t, c, 256, sim.CCSwitchBinary, 0x02); status != sa.TxStatusOK {
		t.Fatal(status)
	}
	if cmd := command(t, c, 256); cmd[0] != sim.CCSwitchBinary {
		t.Fatalf("% x", cmd)
	}
}

func TestRemoveFailedNode(t *testing.T) {
	c, s := start(t, sa.Config{})
	s.AddNode(2, sim.NewSwitch())
	s.AddNode(4, sim.NewSwitch())
	s.SetAbsent(4, true)

	if p := request(t, c, sa.FuncIsFailedNode, 4); p[0] != 1 {
		t.Fatal("node 4 not failed")
	}
	if st := sendData(t, c, 4, sim.CCBasic, 0x02); st != sa.TxStatusNoAck {
		t.Fatalf("status %d", st)
	}
	remove := func(node uint16) (sa.Frame, sa.Frame, error) {
		id := c.NextCallbackID()
		return c.Do(ctx(t), sa.Call{Func: sa.FuncRemoveFailedNode, Payload: sa.EncodeRemoveFailedNode(node, c.NodeIDType(), id),
			WantResponse: true, ResponseOK: func(f sa.Frame) bool { return len(f.Payload) > 0 && f.Payload[0] == sa.RemoveFailedStarted },
			Callback: sa.MatchCallback(sa.FuncRemoveFailedNode, id)})
	}
	_, cb, err := remove(4)
	if err != nil || cb.Payload[1] != sa.RemoveFailedNodeRemoved {
		t.Fatalf("%v %v", cb, err)
	}
	_, cb, err = remove(2)
	if err != nil || cb.Payload[1] != sa.RemoveFailedNodeOK {
		t.Fatalf("%v %v", cb, err)
	}
	if ids := s.NodeIDs(); len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("nodes %v", ids)
	}
}

func TestSleepingNodeAnswersAfterWakeUp(t *testing.T) {
	c, s := start(t, sa.Config{})
	sensor := sim.NewDoorSensor()
	sensor.SetBattery(87)
	s.AddNode(5, sensor)

	if st := sendData(t, c, 5, sim.CCBattery, 0x02); st != sa.TxStatusNoAck {
		t.Fatalf("asleep: status %d", st)
	}
	if len(sensor.Handled()) != 0 {
		t.Fatal("asleep node got a frame")
	}
	s.WakeUp(5)
	if cmd := command(t, c, 5); !bytes.Equal(cmd, []byte{sim.CCWakeUp, 0x07}) {
		t.Fatalf("% x", cmd)
	}
	if st := sendData(t, c, 5, sim.CCBattery, 0x02); st != sa.TxStatusOK {
		t.Fatalf("awake: status %d", st)
	}
	if cmd := command(t, c, 5); !bytes.Equal(cmd, []byte{sim.CCBattery, 0x03, 87}) {
		t.Fatalf("% x", cmd)
	}
	sendData(t, c, 5, sim.CCWakeUp, 0x08)
	if st := sendData(t, c, 5, sim.CCBattery, 0x02); st != sa.TxStatusNoAck {
		t.Fatalf("back asleep: status %d", st)
	}
	s.Inject(5, sensor.SetOpen(true))
	if cmd := command(t, c, 5); cmd[0] != sim.CCNotification || cmd[7] != 0x16 {
		t.Fatalf("% x", cmd)
	}
}

func TestSoftResetAnnouncesStart(t *testing.T) {
	c, _ := start(t, sa.Config{})
	if err := c.SoftReset(ctx(t)); err != nil {
		t.Fatal(err)
	}
	f := next(t, c, func(f sa.Frame) bool { return f.Func == sa.FuncSerialAPIStarted })
	if st, err := sa.DecodeStarted(f.Payload); err != nil || st.Generic != 0x02 {
		t.Fatalf("%+v %v", st, err)
	}
}
