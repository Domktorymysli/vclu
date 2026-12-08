package server

import (
	"log"
	"net"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/cipher"
	"github.com/Domktorymysli/vclu/pkg/commands"
)

// reloadLuaEngine builds the Lua state again after a reset from Object Manager, the same way
// as a manual reload (reloadLua).
func (s *Server) reloadLuaEngine() {
	if s.luaEngine == nil {
		log.Printf("[RESET] no Lua engine to restart")
		return
	}
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()

	if err := s.reloadLua(); err != nil {
		log.Printf("[RESET] %v", err)
		return
	}
	log.Printf("[RESET] Lua engine reloaded")
}

// handleResetRequest handles a Reset request (unicast version)
func (s *Server) handleResetRequest(decryptedData []byte, usedKey *cipher.CipherKey, remoteAddr *net.UDPAddr) {
	req, err := commands.ParseResetRequest(decryptedData)
	if err != nil {
		log.Printf("[RESET] failed to parse request: %v", err)
		return
	}
	_ = req // parsed for validation

	// Stop TFTP server (files have been uploaded)
	if s.tftpServer != nil && s.tftpServer.IsRunning() {
		s.tftpServer.Stop()
	}

	s.reloadLuaEngine()

	// Create Reset response with our IP
	response := &commands.ResetResponse{
		IPAddress: s.localIP,
	}
	responseData := response.AsBytes()

	encryptedResponse, err := usedKey.Encrypt(responseData)
	if err != nil {
		log.Printf("[RESET] failed to encrypt response: %v", err)
		return
	}

	if _, err = s.responseConn.WriteToUDP(encryptedResponse, remoteAddr); err != nil {
		log.Printf("[RESET] failed to send response: %v", err)
	}
}

// handleResetBroadcast handles req_reset broadcast command
// Format: req_reset:<HOST_IP_ADDRESS>\r\n
// HOST_IP_ADDRESS is the sender's IP (Object Manager), not the target CLU
// This command is sent after TFTP upload to restart CLU with new Lua files
func (s *Server) handleResetBroadcast(cmdStr string, requestKey *cipher.CipherKey, remoteAddr *net.UDPAddr) {
	// Stop TFTP server (files have been uploaded)
	if s.tftpServer != nil && s.tftpServer.IsRunning() {
		s.tftpServer.Stop()
	}

	s.reloadLuaEngine()

	// Send acknowledgement response: resp_reset:<CLU_IP_ADDRESS>
	response := []byte("resp_reset:" + s.localIP.String() + "\r\n")
	encryptedResponse, err := requestKey.Encrypt(response)
	if err != nil {
		log.Printf("[RESET] failed to encrypt response: %v", err)
		return
	}

	if _, err = s.responseConn.WriteToUDP(encryptedResponse, remoteAddr); err != nil {
		log.Printf("[RESET] failed to send response: %v", err)
	}

	_ = strings.Split(cmdStr, ":") // keep for potential future use
}
