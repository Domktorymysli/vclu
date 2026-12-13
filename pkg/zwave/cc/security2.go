package cc

// Security 2 command ids. The S2 codec lives in pkg/zwave/security; Decode returns
// Unknown for this class.
const (
	S2CmdNonceGet                byte = 0x01
	S2CmdNonceReport             byte = 0x02
	S2CmdMessageEncapsulation    byte = 0x03
	S2CmdKEXGet                  byte = 0x04
	S2CmdKEXReport               byte = 0x05
	S2CmdKEXSet                  byte = 0x06
	S2CmdKEXFail                 byte = 0x07
	S2CmdPublicKeyReport         byte = 0x08
	S2CmdNetworkKeyGet           byte = 0x09
	S2CmdNetworkKeyReport        byte = 0x0A
	S2CmdNetworkKeyVerify        byte = 0x0B
	S2CmdTransferEnd             byte = 0x0C
	S2CmdCommandsSupportedGet    byte = 0x0D
	S2CmdCommandsSupportedReport byte = 0x0E
)
