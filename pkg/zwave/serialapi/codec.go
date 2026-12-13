package serialapi

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

var (
	ErrShort       = errors.New("serialapi: payload too short")
	ErrUnsupported = errors.New("serialapi: subcommand not supported by controller")
)

// AppendNodeID appends id as one byte (NodeID8) or two bytes big endian (NodeID16).
func AppendNodeID(b []byte, id uint16, t NodeIDType) []byte {
	if t == NodeID16 {
		return binary.BigEndian.AppendUint16(b, id)
	}
	return append(b, byte(id))
}

// ReadNodeID reads a node id at the start of p and returns how many bytes it took.
func ReadNodeID(p []byte, t NodeIDType) (uint16, int, error) {
	if t == NodeID16 {
		if len(p) < 2 {
			return 0, 0, ErrShort
		}
		return binary.BigEndian.Uint16(p), 2, nil
	}
	if len(p) < 1 {
		return 0, 0, ErrShort
	}
	return uint16(p[0]), 1, nil
}

// EncodeNodeID is the payload of requests that carry only a node id
// (GetNodeProtocolInfo, RequestNodeInfo, IsFailedNode).
func EncodeNodeID(id uint16, t NodeIDType) []byte { return AppendNodeID(nil, id, t) }

// MatchCallback accepts a REQ with function fn whose first payload byte is id.
func MatchCallback(fn, id byte) func(Frame) bool {
	return func(f Frame) bool {
		return f.Type == TypeRequest && f.Func == fn && len(f.Payload) > 0 && f.Payload[0] == id
	}
}

// ResponseTrue accepts a RES whose first byte is non-zero (SendData, RequestNodeInfo...).
func ResponseTrue(f Frame) bool { return len(f.Payload) > 0 && f.Payload[0] != 0 }

// Capabilities is the GetCapabilities response.
type Capabilities struct {
	AppVersion     byte
	AppRevision    byte
	ManufacturerID uint16
	ProductType    uint16
	ProductID      uint16
	Functions      [32]byte // bit (fn-1) set when function fn is supported
}

// Supports reports whether the controller implements function fn.
func (c Capabilities) Supports(fn byte) bool {
	if fn == 0 {
		return false
	}
	i := int(fn) - 1
	return c.Functions[i/8]&(1<<(i%8)) != 0
}

// SetSupported marks fn as supported.
func (c *Capabilities) SetSupported(fn byte) {
	if fn == 0 {
		return
	}
	i := int(fn) - 1
	c.Functions[i/8] |= 1 << (i % 8)
}

func DecodeCapabilities(p []byte) (Capabilities, error) {
	var c Capabilities
	if len(p) < 8 {
		return c, ErrShort
	}
	c.AppVersion, c.AppRevision = p[0], p[1]
	c.ManufacturerID = binary.BigEndian.Uint16(p[2:])
	c.ProductType = binary.BigEndian.Uint16(p[4:])
	c.ProductID = binary.BigEndian.Uint16(p[6:])
	copy(c.Functions[:], p[8:])
	return c, nil
}

func EncodeCapabilities(c Capabilities) []byte {
	b := []byte{c.AppVersion, c.AppRevision}
	b = binary.BigEndian.AppendUint16(b, c.ManufacturerID)
	b = binary.BigEndian.AppendUint16(b, c.ProductType)
	b = binary.BigEndian.AppendUint16(b, c.ProductID)
	return append(b, c.Functions[:]...)
}

// GetInitData capability flags.
const (
	InitEndNode   = 0x01 // end node API (not a controller)
	InitTimer     = 0x02
	InitSecondary = 0x04
	InitSIS       = 0x08
)

// InitData is the GetInitData response.
type InitData struct {
	APIVersion   byte
	Capabilities byte
	Nodes        []uint16 // classic node ids 1..232
	ChipType     byte
	ChipVersion  byte
}

// nodeMaskLen is the classic node bitmask size (232 nodes).
const nodeMaskLen = 29

func DecodeInitData(p []byte) (InitData, error) {
	var d InitData
	if len(p) < 3 {
		return d, ErrShort
	}
	d.APIVersion, d.Capabilities = p[0], p[1]
	n := int(p[2])
	if len(p) < 3+n {
		return d, ErrShort
	}
	d.Nodes = decodeMask(p[3:3+n], 1)
	if len(p) >= 5+n {
		d.ChipType, d.ChipVersion = p[3+n], p[4+n]
	}
	return d, nil
}

func EncodeInitData(d InitData) []byte {
	mask := make([]byte, nodeMaskLen)
	for _, id := range d.Nodes {
		if id >= 1 && id <= nodeMaskLen*8 {
			mask[(id-1)/8] |= 1 << ((id - 1) % 8)
		}
	}
	b := []byte{d.APIVersion, d.Capabilities, nodeMaskLen}
	b = append(b, mask...)
	return append(b, d.ChipType, d.ChipVersion)
}

func decodeMask(mask []byte, base uint16) []uint16 {
	var ids []uint16
	for i, m := range mask {
		for bit := 0; bit < 8; bit++ {
			if m&(1<<bit) != 0 {
				ids = append(ids, base+uint16(i*8+bit))
			}
		}
	}
	return ids
}

// GetControllerCapabilities flags.
const (
	CtrlSecondary    = 0x01
	CtrlOtherNetwork = 0x02
	CtrlSISPresent   = 0x04
	CtrlWasPrimary   = 0x08
	CtrlSUC          = 0x10
	CtrlNoNodesIncl  = 0x20
)

func DecodeControllerCapabilities(p []byte) (byte, error) {
	if len(p) < 1 {
		return 0, ErrShort
	}
	return p[0], nil
}

// DecodeMemoryID decodes MemoryGetId: home id and the controller's own node id.
func DecodeMemoryID(p []byte, t NodeIDType) (homeID uint32, nodeID uint16, err error) {
	if len(p) < 4 {
		return 0, 0, ErrShort
	}
	homeID = binary.BigEndian.Uint32(p)
	nodeID, _, err = ReadNodeID(p[4:], t)
	return homeID, nodeID, err
}

func EncodeMemoryID(homeID uint32, nodeID uint16, t NodeIDType) []byte {
	return AppendNodeID(binary.BigEndian.AppendUint32(nil, homeID), nodeID, t)
}

// DecodeSetup checks a SerialAPISetup response for subcommand sub and returns the rest.
func DecodeSetup(p []byte, sub byte) ([]byte, error) {
	if len(p) < 1 {
		return nil, ErrShort
	}
	if p[0] == SetupUnsupported {
		return nil, ErrUnsupported
	}
	if p[0] != sub {
		return nil, fmt.Errorf("serialapi: setup response for 0x%02x, want 0x%02x", p[0], sub)
	}
	return p[1:], nil
}

// DecodeSetupSet decodes the success flag of a SerialAPISetup set subcommand.
func DecodeSetupSet(p []byte, sub byte) (bool, error) {
	rest, err := DecodeSetup(p, sub)
	if err != nil {
		return false, err
	}
	if len(rest) < 1 {
		return false, ErrShort
	}
	return rest[0] != 0, nil
}

func EncodeSetupGetRegion() []byte            { return []byte{SetupGetRFRegion} }
func EncodeSetupSetRegion(region byte) []byte { return []byte{SetupSetRFRegion, region} }
func EncodeSetupSetNodeIDType(t NodeIDType) []byte {
	return []byte{SetupSetNodeIDType, byte(t)}
}
func EncodeSetupGetSupported() []byte { return []byte{SetupGetSupported} }

// EncodeSetupGetMaxPayload asks for the longest SendData command, of Long Range with lr.
func EncodeSetupGetMaxPayload(lr bool) []byte {
	if lr {
		return []byte{SetupGetLRMaxPayloadSize}
	}
	return []byte{SetupGetMaxPayloadSize}
}

func DecodeSetupMaxPayload(p []byte, lr bool) (int, error) {
	sub := byte(SetupGetMaxPayloadSize)
	if lr {
		sub = SetupGetLRMaxPayloadSize
	}
	rest, err := DecodeSetup(p, sub)
	if err != nil {
		return 0, err
	}
	if len(rest) < 1 {
		return 0, ErrShort
	}
	return int(rest[0]), nil
}

func DecodeSetupGetRegion(p []byte) (byte, error) {
	rest, err := DecodeSetup(p, SetupGetRFRegion)
	if err != nil {
		return 0, err
	}
	if len(rest) < 1 {
		return 0, ErrShort
	}
	return rest[0], nil
}

// DecodeSetupSupported lists supported subcommands: the single-byte flags, plus the
// extended bitmask when present. Before SDK 7.19.1 the mask starts at subcommand 0
// (pre7191), later at subcommand 1; the protocol version tells which.
func DecodeSetupSupported(p []byte, pre7191 bool) ([]byte, error) {
	rest, err := DecodeSetup(p, SetupGetSupported)
	if err != nil {
		return nil, err
	}
	if len(rest) < 1 {
		return nil, ErrShort
	}
	seen := map[byte]bool{}
	var subs []byte
	add := func(s byte) {
		if !seen[s] {
			seen[s] = true
			subs = append(subs, s)
		}
	}
	for bit := 0; bit < 8; bit++ {
		if rest[0]&(1<<bit) != 0 {
			add(1 << bit)
		}
	}
	first := uint16(1)
	if pre7191 {
		first = 0
	}
	for _, id := range decodeMask(rest[1:], first) {
		if id > 0 && id < 256 {
			add(byte(id))
		}
	}
	return subs, nil
}

// EncodeSetupSupported is the stick side of DecodeSetupSupported.
func EncodeSetupSupported(subs []byte) []byte {
	var legacy byte
	mask := make([]byte, 32)
	for _, s := range subs {
		if s != 0 && s&(s-1) == 0 {
			legacy |= s
		}
		if s != 0 {
			mask[(s-1)/8] |= 1 << ((s - 1) % 8)
		}
	}
	return append([]byte{SetupGetSupported, legacy}, mask...)
}

// lrNodesPerSegment is the node count of one GetLongRangeNodes segment (128-byte mask).
const lrNodesPerSegment = 1024

func EncodeGetLongRangeNodes(segment byte) []byte { return []byte{segment} }

// DecodeLongRangeNodes decodes GetLongRangeNodes: ids are 256 + 1024*segment + bit.
func DecodeLongRangeNodes(p []byte) (more bool, segment byte, nodes []uint16, err error) {
	if len(p) < 3 {
		return false, 0, nil, ErrShort
	}
	n := int(p[2])
	if len(p) < 3+n {
		return false, 0, nil, ErrShort
	}
	base := 256 + uint16(p[1])*lrNodesPerSegment
	return p[0] != 0, p[1], decodeMask(p[3:3+n], base), nil
}

func EncodeLongRangeNodes(more bool, segment byte, nodes []uint16) []byte {
	mask := make([]byte, lrNodesPerSegment/8)
	base := 256 + int(segment)*lrNodesPerSegment
	for _, id := range nodes {
		i := int(id) - base
		if i >= 0 && i < lrNodesPerSegment {
			mask[i/8] |= 1 << (i % 8)
		}
	}
	var m byte
	if more {
		m = 1
	}
	return append([]byte{m, segment, byte(len(mask))}, mask...)
}

// NodeProtocolInfo is the GetNodeProtocolInfo response.
type NodeProtocolInfo struct {
	Capability byte // 0x80 listening, 0x40 routing, speed bits
	Security   byte // 0x40/0x20 FLiRS 1000/250 ms, 0x02 controller...
	Properties byte
	Basic      byte
	Generic    byte
	Specific   byte
}

func (i NodeProtocolInfo) Listening() bool { return i.Capability&0x80 != 0 }
func (i NodeProtocolInfo) Routing() bool   { return i.Capability&0x40 != 0 }
func (i NodeProtocolInfo) FLiRS() bool     { return i.Security&0x60 != 0 }

// Exists is false for the all-zero answer to an unknown node id.
func (i NodeProtocolInfo) Exists() bool { return i.Generic != 0 }

func DecodeNodeProtocolInfo(p []byte) (NodeProtocolInfo, error) {
	if len(p) < 6 {
		return NodeProtocolInfo{}, ErrShort
	}
	return NodeProtocolInfo{p[0], p[1], p[2], p[3], p[4], p[5]}, nil
}

func EncodeNodeProtocolInfo(i NodeProtocolInfo) []byte {
	return []byte{i.Capability, i.Security, i.Properties, i.Basic, i.Generic, i.Specific}
}

// EncodeSendData builds a SendData request: node, length, command, tx options, callback id.
func EncodeSendData(node uint16, t NodeIDType, cmd []byte, txOptions, callbackID byte) ([]byte, error) {
	if len(cmd) > 255 {
		return nil, ErrPayloadTooLong
	}
	b := AppendNodeID(nil, node, t)
	b = append(b, byte(len(cmd)))
	b = append(b, cmd...)
	return append(b, txOptions, callbackID), nil
}

// SendDataRequest is a decoded SendData request (stick side).
type SendDataRequest struct {
	Node       uint16
	Command    []byte
	TxOptions  byte
	CallbackID byte
}

func DecodeSendData(p []byte, t NodeIDType) (SendDataRequest, error) {
	var r SendDataRequest
	id, n, err := ReadNodeID(p, t)
	if err != nil {
		return r, err
	}
	p = p[n:]
	if len(p) < 1 || len(p) < 1+int(p[0])+2 {
		return r, ErrShort
	}
	l := int(p[0])
	r.Node = id
	r.Command = append([]byte(nil), p[1:1+l]...)
	r.TxOptions, r.CallbackID = p[1+l], p[2+l]
	return r, nil
}

// TxReport is the SendData callback.
type TxReport struct {
	CallbackID    byte
	Status        byte // TxStatus*
	TransmitTicks uint16
	Extra         []byte // rest of the tx report (repeaters, RSSI...)
}

func DecodeTxReport(p []byte) (TxReport, error) {
	var r TxReport
	if len(p) < 2 {
		return r, ErrShort
	}
	r.CallbackID, r.Status = p[0], p[1]
	if len(p) >= 4 {
		r.TransmitTicks = binary.BigEndian.Uint16(p[2:])
		r.Extra = append([]byte(nil), p[4:]...)
	}
	return r, nil
}

func EncodeTxReport(r TxReport) []byte {
	b := binary.BigEndian.AppendUint16([]byte{r.CallbackID, r.Status}, r.TransmitTicks)
	return append(b, r.Extra...)
}

// RSSI byte values that are not a level in dBm.
const (
	RSSINotAvailable = 0x7F
	RSSIMaxExceeded  = 0x7E
	RSSIBelowSens    = 0x7D
)

// AppCommand is an ApplicationCommandHandler (or _Bridge) frame: a command from a node.
type AppCommand struct {
	RxStatus byte
	Dest     uint16 // bridge only
	Source   uint16
	Command  []byte
	RSSI     int8 // dBm, or one of the RSSI* markers
	HasRSSI  bool
}

func DecodeAppCommand(p []byte, t NodeIDType) (AppCommand, error) {
	var a AppCommand
	if len(p) < 1 {
		return a, ErrShort
	}
	a.RxStatus = p[0]
	src, n, err := ReadNodeID(p[1:], t)
	if err != nil {
		return a, err
	}
	a.Source = src
	rest, err := a.readCommand(p[1+n:])
	if err != nil {
		return a, err
	}
	if len(rest) >= 1 {
		a.RSSI, a.HasRSSI = int8(rest[0]), true
	}
	return a, nil
}

func DecodeAppCommandBridge(p []byte, t NodeIDType) (AppCommand, error) {
	var a AppCommand
	if len(p) < 1 {
		return a, ErrShort
	}
	a.RxStatus = p[0]
	off := 1
	dst, n, err := ReadNodeID(p[off:], t)
	if err != nil {
		return a, err
	}
	off += n
	src, n, err := ReadNodeID(p[off:], t)
	if err != nil {
		return a, err
	}
	off += n
	a.Dest, a.Source = dst, src
	rest, err := a.readCommand(p[off:])
	if err != nil {
		return a, err
	}
	// multicast mask length and mask, then RSSI
	if len(rest) >= 1 && len(rest) >= 1+int(rest[0])+1 {
		a.RSSI, a.HasRSSI = int8(rest[1+int(rest[0])]), true
	}
	return a, nil
}

func (a *AppCommand) readCommand(p []byte) ([]byte, error) {
	if len(p) < 1 || len(p) < 1+int(p[0]) {
		return nil, ErrShort
	}
	a.Command = append([]byte(nil), p[1:1+int(p[0])]...)
	return p[1+int(p[0]):], nil
}

func EncodeAppCommand(a AppCommand, t NodeIDType) []byte {
	b := AppendNodeID([]byte{a.RxStatus}, a.Source, t)
	b = append(b, byte(len(a.Command)))
	b = append(b, a.Command...)
	if a.HasRSSI {
		b = append(b, byte(a.RSSI))
	}
	return b
}

// NodeInfo is a node information frame as the controller reports it.
type NodeInfo struct {
	NodeID     uint16
	Basic      byte
	Generic    byte
	Specific   byte
	Supported  []byte // command classes before the 0xEF mark
	Controlled []byte // after the mark
}

// decodeNodeInfo reads node id, length, basic, generic, specific, CC list.
func decodeNodeInfo(p []byte, t NodeIDType) (NodeInfo, error) {
	var ni NodeInfo
	id, n, err := ReadNodeID(p, t)
	if err != nil {
		return ni, err
	}
	ni.NodeID = id
	p = p[n:]
	if len(p) < 1 {
		return ni, ErrShort
	}
	l := int(p[0])
	if len(p) < 1+l {
		return ni, ErrShort
	}
	body := p[1 : 1+l]
	if len(body) >= 3 {
		ni.Basic, ni.Generic, ni.Specific = body[0], body[1], body[2]
		ccs := body[3:]
		if i := bytes.IndexByte(ccs, NIFMark); i >= 0 {
			ni.Supported = append([]byte(nil), ccs[:i]...)
			ni.Controlled = append([]byte(nil), ccs[i+1:]...)
		} else {
			ni.Supported = append([]byte(nil), ccs...)
		}
	}
	return ni, nil
}

func encodeNodeInfo(ni NodeInfo, t NodeIDType) []byte {
	body := []byte{ni.Basic, ni.Generic, ni.Specific}
	body = append(body, ni.Supported...)
	if len(ni.Controlled) > 0 {
		body = append(body, NIFMark)
		body = append(body, ni.Controlled...)
	}
	b := AppendNodeID(nil, ni.NodeID, t)
	b = append(b, byte(len(body)))
	return append(b, body...)
}

// AppUpdate is an ApplicationUpdate frame.
type AppUpdate struct {
	Status byte // Update*
	NodeID uint16
	Info   NodeInfo // for UpdateNodeInfoReceived (and Added)
}

func DecodeAppUpdate(p []byte, t NodeIDType) (AppUpdate, error) {
	var u AppUpdate
	if len(p) < 1 {
		return u, ErrShort
	}
	u.Status = p[0]
	switch u.Status {
	case UpdateNodeInfoReceived, UpdateNodeAdded, UpdateNodeInfoReqFail, UpdateNodeRemoved:
		ni, err := decodeNodeInfo(p[1:], t)
		if err != nil && u.Status != UpdateNodeInfoReqFail {
			return u, err
		}
		u.NodeID, u.Info = ni.NodeID, ni
	default:
		if id, _, err := ReadNodeID(p[1:], t); err == nil {
			u.NodeID = id
		}
	}
	return u, nil
}

func EncodeAppUpdate(u AppUpdate, t NodeIDType) []byte {
	if u.Status == UpdateNodeInfoReqFail {
		return append(AppendNodeID([]byte{u.Status}, u.NodeID, t), 0)
	}
	u.Info.NodeID = u.NodeID
	return append([]byte{u.Status}, encodeNodeInfo(u.Info, t)...)
}

// EncodeLearnMode builds AddNodeToNetwork / RemoveNodeFromNetwork: mode|flags, callback id.
func EncodeLearnMode(mode, callbackID byte) []byte { return []byte{mode, callbackID} }

// LearnStatus is an AddNodeToNetwork / RemoveNodeFromNetwork status callback.
type LearnStatus struct {
	CallbackID byte
	Status     byte // Learn*
	NodeID     uint16
	Info       *NodeInfo // with LearnAddingEndDev / LearnAddingCtrl
}

func DecodeLearnStatus(p []byte, t NodeIDType) (LearnStatus, error) {
	var s LearnStatus
	if len(p) < 2 {
		return s, ErrShort
	}
	s.CallbackID, s.Status = p[0], p[1]
	rest := p[2:]
	switch s.Status {
	case LearnAddingEndDev, LearnAddingCtrl:
		ni, err := decodeNodeInfo(rest, t)
		if err != nil {
			return s, err
		}
		s.NodeID, s.Info = ni.NodeID, &ni
	default:
		if id, _, err := ReadNodeID(rest, t); err == nil {
			s.NodeID = id
		}
	}
	return s, nil
}

func EncodeLearnStatus(s LearnStatus, t NodeIDType) []byte {
	b := []byte{s.CallbackID, s.Status}
	if s.Info != nil {
		ni := *s.Info
		ni.NodeID = s.NodeID
		return append(b, encodeNodeInfo(ni, t)...)
	}
	return append(AppendNodeID(b, s.NodeID, t), 0)
}

// EncodeRemoveFailedNode builds RemoveFailedNode: node id, callback id.
func EncodeRemoveFailedNode(node uint16, t NodeIDType, callbackID byte) []byte {
	return append(AppendNodeID(nil, node, t), callbackID)
}

// ProtocolVersion is the GetProtocolVersion response.
type ProtocolVersion struct {
	Type                byte
	Major, Minor, Patch byte
	Build               uint16
}

// Pre7191 reports an SDK older than 7.19.1, whose Serial API Setup mask is shifted.
func (v ProtocolVersion) Pre7191() bool {
	return v.Major < 7 || v.Major == 7 && (v.Minor < 19 || v.Minor == 19 && v.Patch < 1)
}

func DecodeProtocolVersion(p []byte) (ProtocolVersion, error) {
	var v ProtocolVersion
	if len(p) < 4 {
		return v, ErrShort
	}
	v.Type, v.Major, v.Minor, v.Patch = p[0], p[1], p[2], p[3]
	if len(p) >= 6 {
		v.Build = binary.BigEndian.Uint16(p[4:])
	}
	return v, nil
}

// DecodeVersion decodes GetVersion: the library string ("Z-Wave 7.22") and library type.
func DecodeVersion(p []byte) (string, byte, error) {
	if len(p) < 13 {
		return "", 0, ErrShort
	}
	s := p[:12]
	if i := bytes.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	return string(s), p[12], nil
}

func EncodeVersion(version string, libType byte) []byte {
	b := make([]byte, 12)
	copy(b[:11], version)
	return append(b, libType)
}

// Started is the SerialAPIStarted notification sent after reset or power-up.
type Started struct {
	WakeUpReason    byte
	WatchdogStarted bool
	DeviceOptions   byte
	Generic         byte
	Specific        byte
	CommandClasses  []byte
	LongRange       bool
}

func DecodeStarted(p []byte) (Started, error) {
	var s Started
	if len(p) < 6 || len(p) < 6+int(p[5]) {
		return s, ErrShort
	}
	s.WakeUpReason, s.WatchdogStarted, s.DeviceOptions = p[0], p[1] != 0, p[2]
	s.Generic, s.Specific = p[3], p[4]
	n := int(p[5])
	s.CommandClasses = append([]byte(nil), p[6:6+n]...)
	if len(p) > 6+n {
		s.LongRange = p[6+n]&0x01 != 0
	}
	return s, nil
}

func EncodeStarted(s Started) []byte {
	var wd, lr byte
	if s.WatchdogStarted {
		wd = 1
	}
	if s.LongRange {
		lr = 1
	}
	b := []byte{s.WakeUpReason, wd, s.DeviceOptions, s.Generic, s.Specific, byte(len(s.CommandClasses))}
	b = append(b, s.CommandClasses...)
	return append(b, lr)
}
