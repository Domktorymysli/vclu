package serialapi

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func TestNodeIDWidth(t *testing.T) {
	if b := EncodeNodeID(5, NodeID8); !bytes.Equal(b, []byte{5}) {
		t.Fatalf("% x", b)
	}
	if b := EncodeNodeID(260, NodeID16); !bytes.Equal(b, []byte{0x01, 0x04}) {
		t.Fatalf("% x", b)
	}
	if _, _, err := ReadNodeID([]byte{1}, NodeID16); err != ErrShort {
		t.Fatal(err)
	}
}

func TestCapabilities(t *testing.T) {
	c := Capabilities{AppVersion: 7, AppRevision: 22, ManufacturerID: 0x0466, ProductType: 2, ProductID: 3}
	c.SetSupported(FuncSendData)
	c.SetSupported(FuncGetLongRangeNodes)
	b := EncodeCapabilities(c)
	if len(b) != 40 || b[8+(FuncSendData-1)/8] != 1<<((FuncSendData-1)%8) {
		t.Fatalf("% x", b)
	}
	d, err := DecodeCapabilities(b)
	if err != nil || d != c {
		t.Fatalf("%+v %v", d, err)
	}
	if !d.Supports(FuncSendData) || !d.Supports(FuncGetLongRangeNodes) || d.Supports(FuncSendDataBridge) || d.Supports(0) {
		t.Fatal("supports")
	}
}

func TestInitData(t *testing.T) {
	p := []byte{9, InitSIS, 29, 0b0001_0011}
	p = append(p, make([]byte, 28)...)
	p = append(p, 0x08, 0x01)
	d, err := DecodeInitData(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Nodes, []uint16{1, 2, 5}) || d.ChipType != 8 || d.Capabilities != InitSIS {
		t.Fatalf("%+v", d)
	}
	if !bytes.Equal(EncodeInitData(d), p) {
		t.Fatal("round trip")
	}
}

func TestMemoryID(t *testing.T) {
	h, n, err := DecodeMemoryID([]byte{0xDE, 0xAD, 0xBE, 0xEF, 0x01}, NodeID8)
	if err != nil || h != 0xDEADBEEF || n != 1 {
		t.Fatalf("%x %d %v", h, n, err)
	}
	h, n, err = DecodeMemoryID([]byte{0xDE, 0xAD, 0xBE, 0xEF, 0x00, 0x01}, NodeID16)
	if err != nil || h != 0xDEADBEEF || n != 1 {
		t.Fatalf("%x %d %v", h, n, err)
	}
}

func TestSetup(t *testing.T) {
	if r, err := DecodeSetupGetRegion([]byte{SetupGetRFRegion, RegionEULR}); err != nil || r != RegionEULR {
		t.Fatal(r, err)
	}
	if ok, err := DecodeSetupSet([]byte{SetupSetRFRegion, 1}, SetupSetRFRegion); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := DecodeSetupSet([]byte{SetupUnsupported, SetupSetNodeIDType}, SetupSetNodeIDType); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if !bytes.Equal(EncodeSetupSetNodeIDType(NodeID16), []byte{0x80, 0x02}) {
		t.Fatal("node id type")
	}
	subs, err := DecodeSetupSupported(EncodeSetupSupported([]byte{SetupGetSupported, SetupGetRFRegion, SetupSetRFRegion, SetupSetNodeIDType, SetupGetLRMaxPayloadSize}), false)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{SetupGetSupported, SetupGetRFRegion, SetupSetRFRegion, SetupSetNodeIDType, SetupGetLRMaxPayloadSize}
	if !bytes.Equal(subs, want) {
		t.Fatalf("% x", subs)
	}
}

func TestLongRangeNodes(t *testing.T) {
	p := []byte{0, 1, 128}
	mask := make([]byte, 128)
	mask[0] = 0b1001
	p = append(p, mask...)
	more, seg, ids, err := DecodeLongRangeNodes(p)
	if err != nil || more || seg != 1 || !reflect.DeepEqual(ids, []uint16{1280, 1283}) {
		t.Fatal(more, seg, ids, err)
	}
	if !bytes.Equal(EncodeLongRangeNodes(false, 1, ids), p) {
		t.Fatal("round trip")
	}
	_, _, ids, _ = DecodeLongRangeNodes(EncodeLongRangeNodes(false, 0, []uint16{256, 300}))
	if !reflect.DeepEqual(ids, []uint16{256, 300}) {
		t.Fatal(ids)
	}
}

func TestNodeProtocolInfo(t *testing.T) {
	i, err := DecodeNodeProtocolInfo([]byte{0xD3, 0x9C, 0x01, 0x04, 0x10, 0x01})
	if err != nil || !i.Listening() || !i.Routing() || i.FLiRS() || !i.Exists() || i.Generic != 0x10 {
		t.Fatalf("%+v %v", i, err)
	}
	if z, _ := DecodeNodeProtocolInfo(make([]byte, 6)); z.Exists() {
		t.Fatal("zero info exists")
	}
}

func TestSendData(t *testing.T) {
	b, _ := EncodeSendData(5, NodeID8, []byte{0x25, 0x01, 0xFF}, TxDefault, 7)
	if want := []byte{0x05, 0x03, 0x25, 0x01, 0xFF, 0x25, 0x07}; !bytes.Equal(b, want) {
		t.Fatalf("% x", b)
	}
	b, _ = EncodeSendData(300, NodeID16, []byte{0x20, 0x02}, TxACK, 9)
	if want := []byte{0x01, 0x2C, 0x02, 0x20, 0x02, 0x01, 0x09}; !bytes.Equal(b, want) {
		t.Fatalf("% x", b)
	}
	r, err := DecodeSendData(b, NodeID16)
	if err != nil || r.Node != 300 || !bytes.Equal(r.Command, []byte{0x20, 0x02}) || r.CallbackID != 9 {
		t.Fatalf("%+v %v", r, err)
	}
	tx, err := DecodeTxReport([]byte{9, TxStatusNoAck, 0x00, 0x10, 0x01})
	if err != nil || tx.Status != TxStatusNoAck || tx.TransmitTicks != 16 || len(tx.Extra) != 1 {
		t.Fatalf("%+v %v", tx, err)
	}
}

func TestAppCommand(t *testing.T) {
	a, err := DecodeAppCommand([]byte{0x00, 0x05, 0x03, 0x25, 0x03, 0xFF, 0xC4}, NodeID8)
	if err != nil || a.Source != 5 || !bytes.Equal(a.Command, []byte{0x25, 0x03, 0xFF}) || !a.HasRSSI || a.RSSI != -60 {
		t.Fatalf("%+v %v", a, err)
	}
	a2, err := DecodeAppCommand(EncodeAppCommand(AppCommand{Source: 300, Command: []byte{0x80, 0x03, 50}}, NodeID16), NodeID16)
	if err != nil || a2.Source != 300 || a2.HasRSSI {
		t.Fatalf("%+v %v", a2, err)
	}
	b, err := DecodeAppCommandBridge([]byte{0x00, 0x01, 0x07, 0x02, 0x20, 0x01, 0x00, 0xB0}, NodeID8)
	if err != nil || b.Dest != 1 || b.Source != 7 || !bytes.Equal(b.Command, []byte{0x20, 0x01}) || b.RSSI != -80 {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := DecodeAppCommand([]byte{0x00, 0x05, 0x09, 0x25}, NodeID8); err != ErrShort {
		t.Fatal(err)
	}
}

func TestAppUpdateNIF(t *testing.T) {
	p := []byte{UpdateNodeInfoReceived, 0x07, 0x06, 0x04, 0x10, 0x01, 0x25, NIFMark, 0x20}
	u, err := DecodeAppUpdate(p, NodeID8)
	if err != nil || u.NodeID != 7 || u.Info.Generic != 0x10 || !bytes.Equal(u.Info.Supported, []byte{0x25}) || !bytes.Equal(u.Info.Controlled, []byte{0x20}) {
		t.Fatalf("%+v %v", u, err)
	}
	if !bytes.Equal(EncodeAppUpdate(u, NodeID8), p) {
		t.Fatal("round trip")
	}
	f, err := DecodeAppUpdate([]byte{UpdateNodeInfoReqFail, 0x00, 0x00}, NodeID8)
	if err != nil || f.Status != UpdateNodeInfoReqFail {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestLearnStatus(t *testing.T) {
	if b := EncodeLearnMode(AddNodeAny|AddNodeFlagHighPower|AddNodeFlagNWI, 3); !bytes.Equal(b, []byte{0xC1, 3}) {
		t.Fatalf("% x", b)
	}
	p := []byte{3, LearnAddingEndDev, 0x01, 0x00, 0x05, 0x04, 0x11, 0x01, 0x26, 0x5E}
	s, err := DecodeLearnStatus(p, NodeID16)
	if err != nil || s.NodeID != 256 || s.Info == nil || s.Info.Generic != 0x11 || !bytes.Equal(s.Info.Supported, []byte{0x26, 0x5E}) {
		t.Fatalf("%+v %v", s, err)
	}
	if !bytes.Equal(EncodeLearnStatus(s, NodeID16), p) {
		t.Fatal("round trip")
	}
	d, err := DecodeLearnStatus([]byte{3, LearnDone, 9, 0}, NodeID8)
	if err != nil || d.Status != LearnDone || d.NodeID != 9 {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestVersionAndStarted(t *testing.T) {
	v, lib, err := DecodeVersion(EncodeVersion("Z-Wave 7.22", 0x07))
	if err != nil || v != "Z-Wave 7.22" || lib != 7 {
		t.Fatal(v, lib, err)
	}
	pv, err := DecodeProtocolVersion([]byte{0, 7, 22, 1, 0x01, 0x23})
	if err != nil || pv.Major != 7 || pv.Minor != 22 || pv.Build != 0x123 {
		t.Fatalf("%+v", pv)
	}
	st := Started{WakeUpReason: 0, Generic: 2, Specific: 7, CommandClasses: []byte{0x5E}, LongRange: true}
	got, err := DecodeStarted(EncodeStarted(st))
	if err != nil || !reflect.DeepEqual(got, st) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestProtocolVersionPre7191(t *testing.T) {
	for _, c := range []struct {
		v    ProtocolVersion
		want bool
	}{{ProtocolVersion{Major: 6, Minor: 81}, true}, {ProtocolVersion{Major: 7, Minor: 19}, true},
		{ProtocolVersion{Major: 7, Minor: 19, Patch: 1}, false}, {ProtocolVersion{Major: 7, Minor: 22}, false},
		{ProtocolVersion{Major: 8}, false}} {
		if got := c.v.Pre7191(); got != c.want {
			t.Errorf("%+v: %v", c.v, got)
		}
	}
}
