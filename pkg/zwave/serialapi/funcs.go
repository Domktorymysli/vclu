package serialapi

// Serial API function ids used by a controller host.
const (
	FuncGetInitData                     = 0x02
	FuncApplicationCommandHandler       = 0x04
	FuncGetControllerCapabilities       = 0x05
	FuncSetTimeouts                     = 0x06
	FuncGetCapabilities                 = 0x07
	FuncSoftReset                       = 0x08
	FuncGetProtocolVersion              = 0x09
	FuncSerialAPIStarted                = 0x0A
	FuncSerialAPISetup                  = 0x0B
	FuncSendData                        = 0x13
	FuncGetVersion                      = 0x15
	FuncSendDataAbort                   = 0x16
	FuncMemoryGetID                     = 0x20
	FuncGetNodeProtocolInfo             = 0x41
	FuncSetDefault                      = 0x42
	FuncApplicationUpdate               = 0x49
	FuncAddNodeToNetwork                = 0x4A
	FuncRemoveNodeFromNetwork           = 0x4B
	FuncRequestNodeInfo                 = 0x60
	FuncRemoveFailedNode                = 0x61
	FuncIsFailedNode                    = 0x62
	FuncApplicationCommandHandlerBridge = 0xA8
	FuncSendDataBridge                  = 0xA9
	FuncGetLongRangeNodes               = 0xDA
	FuncGetLongRangeChannel             = 0xDB
)

// SerialAPISetup subcommands (first payload byte of request and response).
const (
	SetupUnsupported         = 0x00 // response: subcommand not supported
	SetupGetSupported        = 0x01
	SetupSetTxStatusReport   = 0x02
	SetupSetLRMaxTxPower     = 0x03
	SetupSetPowerlevel       = 0x04
	SetupGetLRMaxTxPower     = 0x05
	SetupGetPowerlevel       = 0x08
	SetupGetMaxPayloadSize   = 0x10
	SetupGetLRMaxPayloadSize = 0x11
	SetupSetPowerlevel16Bit  = 0x12
	SetupGetPowerlevel16Bit  = 0x13
	SetupGetRFRegion         = 0x20
	SetupSetRFRegion         = 0x40
	SetupSetNodeIDType       = 0x80
)

// RF regions (SerialAPISetup Get/Set RF region).
const (
	RegionEU        = 0x00
	RegionUS        = 0x01
	RegionANZ       = 0x02
	RegionHK        = 0x03
	RegionIN        = 0x05
	RegionIL        = 0x06
	RegionRU        = 0x07
	RegionCN        = 0x08
	RegionUSLR      = 0x09
	RegionEULR      = 0x0B
	RegionJP        = 0x20
	RegionKR        = 0x21
	RegionUnknown   = 0xFE
	RegionDefaultEU = 0xFF
)

// NodeIDType is the width of node ids in frames; values as in SerialAPISetup.
type NodeIDType byte

const (
	NodeID8  NodeIDType = 0x01 // classic, default after reset
	NodeID16 NodeIDType = 0x02 // needed for Long Range node ids
)

// Transmit options for SendData.
const (
	TxACK       = 0x01
	TxLowPower  = 0x02
	TxAutoRoute = 0x04
	TxNoRoute   = 0x10
	TxExplore   = 0x20

	TxDefault = TxACK | TxAutoRoute | TxExplore
)

// Receive status bits of ApplicationCommandHandler (frame type).
const (
	RxBroadcast = 0x04
	RxMulticast = 0x08
)

// Transmit status in the SendData callback.
const (
	TxStatusOK       = 0x00
	TxStatusNoAck    = 0x01
	TxStatusFail     = 0x02
	TxStatusNotIdle  = 0x03
	TxStatusNoRoute  = 0x04
	TxStatusVerified = 0x05
)

// AddNodeToNetwork modes and flags.
const (
	AddNodeAny           = 0x01
	AddNodeController    = 0x02
	AddNodeEndDevice     = 0x03
	AddNodeExisting      = 0x04
	AddNodeStop          = 0x05
	AddNodeStopFailed    = 0x06
	AddNodeFlagLR        = 0x20 // include as a Long Range node
	AddNodeFlagNWI       = 0x40 // network-wide inclusion
	AddNodeFlagHighPower = 0x80
)

// RemoveNodeFromNetwork modes and flags.
const (
	RemoveNodeAny           = 0x01
	RemoveNodeController    = 0x02
	RemoveNodeEndDevice     = 0x03
	RemoveNodeStop          = 0x05
	RemoveNodeFlagNWE       = 0x40
	RemoveNodeFlagHighPower = 0x80
)

// Inclusion/exclusion status in AddNodeToNetwork and RemoveNodeFromNetwork callbacks.
const (
	LearnReady        = 0x01
	LearnNodeFound    = 0x02
	LearnAddingEndDev = 0x03 // also "removing end device" for exclusion
	LearnAddingCtrl   = 0x04 // also "removing controller" for exclusion
	LearnProtocolDone = 0x05
	LearnDone         = 0x06
	LearnFailed       = 0x07
)

// ApplicationUpdate status.
const (
	UpdateSUCIDChanged     = 0x10
	UpdateNodeRemoved      = 0x20
	UpdateNodeAdded        = 0x40
	UpdateRoutingPending   = 0x80
	UpdateNodeInfoReqFail  = 0x81
	UpdateNodeInfoReqDone  = 0x82
	UpdateNodeInfoReceived = 0x84
	UpdateSmartStartHomeID = 0x85
	UpdateSmartStartNIF    = 0x86
	UpdateSmartStartLRHome = 0x87
)

// RemoveFailedNode response flags (0 = started) and callback status.
const (
	RemoveFailedStarted        = 0x00
	RemoveFailedNotPrimary     = 0x02
	RemoveFailedNoCallback     = 0x04
	RemoveFailedNotFound       = 0x08
	RemoveFailedBusy           = 0x10
	RemoveFailedFail           = 0x20
	RemoveFailedNodeOK         = 0x00
	RemoveFailedNodeRemoved    = 0x01
	RemoveFailedNodeNotRemoved = 0x02
)

// NIFMark separates supported from controlled command classes in a NIF.
const NIFMark = 0xEF
