package tftp

import (
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pin/tftp/v3"
)

const (
	DefaultPort    = 69
	DefaultTimeout = 5 * time.Second
	// how long Stop waits for the server to let go of the port
	stopWait = 2 * time.Second
	// how often a minute the server is served again after a panic before it stops
	maxRestarts = 5
)

// Object Manager reads the Grenton cloud certificate from the CLU after sending a configuration.
const (
	cloudCertFile        = "CLOUD-PUBLIC.CRT"
	cloudCertPlaceholder = "vCLU: no Grenton cloud\n"
)

// ServerMode defines the TFTP server operation mode
type ServerMode int

const (
	GetOnly ServerMode = iota
	PutOnly
	GetAndPut
	GetAndReplace
)

// Server represents a TFTP server
type Server struct {
	mu        sync.Mutex // guards server, conn, served and running
	server    *tftp.Server
	conn      *net.UDPConn
	served    chan struct{} // closed when Serve returns
	rootDir   string
	mode      ServerMode
	localAddr string
	running   bool
	// serve runs the server on conn (tests); nil is srv.Serve
	serve func(srv *tftp.Server, conn net.PacketConn) error
}

// NewServer creates a new TFTP server
func NewServer(rootDir string, localAddr string, port int, mode ServerMode) *Server {
	s := &Server{
		rootDir:   filepath.Clean(rootDir),
		mode:      mode,
		localAddr: fmt.Sprintf("%s:%d", localAddr, port),
	}

	// Create TFTP server with handlers
	s.server = tftp.NewServer(s.readHandler, s.writeHandler)
	s.server.SetTimeout(DefaultTimeout)

	return s
}

// Start opens the UDP socket and serves it in the background.
// A failed bind is returned, and the server stays stopped.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}

	// Ensure root directory exists
	if err := os.MkdirAll(s.rootDir, 0755); err != nil {
		return fmt.Errorf("failed to create TFTP root directory: %w", err)
	}

	log.Printf("[TFTP] starting on %s, root: %s", s.localAddr, s.rootDir)

	addr, err := net.ResolveUDPAddr("udp", s.localAddr)
	if err != nil {
		return fmt.Errorf("failed to resolve TFTP address %s: %w", s.localAddr, err)
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.localAddr, err)
	}

	// Create new TFTP server instance (required after Shutdown)
	srv := tftp.NewServer(s.readHandler, s.writeHandler)
	srv.SetTimeout(DefaultTimeout)
	// answers from port 69 like a CLU: a reply from a random port is dropped by firewalls
	// and NAT without a TFTP helper (Synology, #273)
	srv.EnableSinglePort()

	served := make(chan struct{})
	go func() {
		defer close(served)
		s.serveLoop(srv, conn)
	}()

	s.server = srv
	s.conn = conn
	s.served = served
	s.running = true
	return nil
}

// serveLoop serves conn until Stop. Single-port mode can panic on a packet racing the end of
// its transfer: the read loop is served again on the same port, so other transfers go on;
// after maxRestarts in a minute, or once stopped, the server lets go of the port.
func (s *Server) serveLoop(srv *tftp.Server, conn *net.UDPConn) {
	var restarts []time.Time
	for {
		p, err := s.serveOnce(srv, conn)
		if p == nil {
			if err != nil {
				log.Printf("[TFTP] server error: %v", err)
			}
			return
		}
		now := time.Now()
		for len(restarts) > 0 && now.Sub(restarts[0]) >= time.Minute {
			restarts = restarts[1:]
		}
		s.mu.Lock()
		current := s.conn == conn
		if !current || len(restarts) >= maxRestarts {
			if current {
				s.conn = nil
				s.running = false
			}
			s.mu.Unlock()
			log.Printf("[TFTP] server stopped after a panic: %v", p)
			_ = conn.Close()
			return
		}
		s.mu.Unlock()
		restarts = append(restarts, now)
		log.Printf("[TFTP] server recovered from a panic, serving again: %v", p)
	}
}

// serveOnce runs the server once, returning what it panicked with, if it did.
func (s *Server) serveOnce(srv *tftp.Server, conn *net.UDPConn) (p any, err error) {
	defer func() { p = recover() }()
	if s.serve != nil {
		return nil, s.serve(srv, conn)
	}
	return nil, srv.Serve(conn)
}

// Stop stops the TFTP server
func (s *Server) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	srv, conn, served := s.server, s.conn, s.served
	s.conn = nil
	s.running = false
	s.mu.Unlock()

	// outside the lock, so IsRunning and a new Start do not wait with it. Without transfers the
	// port is freed at once; a stalled one keeps it until it times out (~30 s), and a Start
	// meanwhile reports the port taken. Closing the port under it would spin the server loop
	srv.Shutdown()
	wake := time.NewTicker(50 * time.Millisecond)
	defer wake.Stop()
	timeout := time.After(stopWait)
	for {
		select {
		case <-served:
			return
		case <-wake.C:
			// Shutdown misses a read loop that has not started yet
			_ = conn.SetReadDeadline(time.Now())
		case <-timeout:
			log.Printf("[TFTP] stopping, a transfer still holds the port")
			return
		}
	}
}

// IsRunning returns whether the server is running
func (s *Server) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// readHandler handles TFTP read requests (RRQ - client wants to download a file)
func (s *Server) readHandler(filename string, rf io.ReaderFrom) error {
	// Check if reads are allowed
	if s.mode == PutOnly {
		log.Printf("[TFTP] read denied (PUT_ONLY mode): %s", filename)
		return fmt.Errorf("read not allowed by server")
	}

	// Parse and validate file path
	filePath, err := s.parsePath(filename)
	if err != nil {
		log.Printf("[TFTP] read invalid path: %s - %v", filename, err)
		return err
	}

	// Check if file exists (case-insensitive - try uppercase for DOS compatibility)
	_, err = os.Stat(filePath)
	if err != nil {
		// Try uppercase filename (DOS format)
		dir := filepath.Dir(filePath)
		base := filepath.Base(filePath)
		upperPath := filepath.Join(dir, strings.ToUpper(base))
		_, err = os.Stat(upperPath)
		if err == nil {
			filePath = upperPath
		} else if strings.EqualFold(base, cloudCertFile) {
			// a non-empty certificate makes Object Manager skip the Grenton cloud setup, which
			// vCLU cannot do; after a failed setup OM does not reset the CLU (LOCAL_ONLY)
			n, err := rf.ReadFrom(strings.NewReader(cloudCertPlaceholder))
			if err != nil {
				log.Printf("[TFTP] read failed: %s - %v", filename, err)
				return err
			}
			log.Printf("[TFTP] read %s (%d bytes, no Grenton cloud)", filename, n)
			return nil
		} else {
			log.Printf("[TFTP] read file not found: %s", filePath)
			return err
		}
	}

	// Open file for reading
	file, err := os.Open(filePath)
	if err != nil {
		log.Printf("[TFTP] read cannot open: %s - %v", filePath, err)
		return err
	}
	defer file.Close()

	// Send file to client
	n, err := rf.ReadFrom(file)
	if err != nil {
		log.Printf("[TFTP] read failed: %s - %v", filename, err)
		return err
	}

	log.Printf("[TFTP] read %s (%d bytes)", filename, n)
	return nil
}

// writeHandler handles TFTP write requests (WRQ - client wants to upload a file)
func (s *Server) writeHandler(filename string, wt io.WriterTo) error {
	// Check if writes are allowed
	if s.mode == GetOnly {
		log.Printf("[TFTP] write denied (GET_ONLY mode): %s", filename)
		return fmt.Errorf("write not allowed by server")
	}

	// Parse and validate file path
	filePath, err := s.parsePath(filename)
	if err != nil {
		log.Printf("[TFTP] write invalid path: %s - %v", filename, err)
		return err
	}

	// Check if file exists (for modes that don't allow replace)
	if s.mode == GetAndPut {
		if _, err := os.Stat(filePath); err == nil {
			log.Printf("[TFTP] write file exists (no replace): %s", filePath)
			return fmt.Errorf("file already exists")
		}
	}

	// Ensure parent directory exists
	parentDir := filepath.Dir(filePath)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		log.Printf("[TFTP] write cannot create dir: %s - %v", parentDir, err)
		return err
	}

	// Remove old uppercase version if we're saving lowercase
	// (e.g., remove OM.LUA when saving om.lua)
	base := filepath.Base(filePath)
	upperBase := strings.ToUpper(base)
	if base != upperBase {
		upperPath := filepath.Join(parentDir, upperBase)
		if _, err := os.Stat(upperPath); err == nil {
			os.Remove(upperPath)
		}
	}

	// Create file for writing
	file, err := os.Create(filePath)
	if err != nil {
		log.Printf("[TFTP] write cannot create: %s - %v", filePath, err)
		return err
	}
	defer file.Close()

	// Receive file from client
	n, err := wt.WriteTo(file)
	if err != nil {
		log.Printf("[TFTP] write failed: %s - %v", filename, err)
		return err
	}

	log.Printf("[TFTP] write %s (%d bytes)", filename, n)
	return nil
}

// parsePath parses and validates a TFTP path
// Converts paths like "a:\file.txt" or "a:/file.txt" to "/a/file.txt"
// Prevents directory traversal attacks
// Note: .lua files are converted to lowercase for Linux compatibility
func (s *Server) parsePath(tftpPath string) (string, error) {
	// Normalize path separators
	tftpPath = strings.ReplaceAll(tftpPath, "\\", "/")

	// Handle drive letter format (a:\file.txt or a:/file.txt)
	var drive string
	if len(tftpPath) >= 2 && tftpPath[1] == ':' {
		drive = string(tftpPath[0])
		tftpPath = tftpPath[2:]
	}

	// Remove leading slash
	tftpPath = strings.TrimPrefix(tftpPath, "/")

	// Convert .lua/.LUA files to lowercase for Linux compatibility
	// OM uploads OM.LUA but main.lua uses require("om") which needs om.lua
	originalPath := tftpPath
	if strings.HasSuffix(strings.ToLower(tftpPath), ".lua") {
		tftpPath = strings.ToLower(tftpPath)
		if tftpPath != originalPath {
			log.Printf("[TFTP] lowercase: %s -> %s", originalPath, tftpPath)
		}
	}

	// Build absolute path
	var absPath string
	if drive != "" {
		absPath = filepath.Join(s.rootDir, drive, tftpPath)
	} else {
		absPath = filepath.Join(s.rootDir, tftpPath)
	}

	// Clean the path (removes ../ and ./)
	absPath = filepath.Clean(absPath)

	// Security check: ensure the file is within root directory
	relPath, err := filepath.Rel(s.rootDir, absPath)
	if err != nil || strings.HasPrefix(relPath, "..") {
		return "", fmt.Errorf("access violation: cannot access files outside TFTP root")
	}

	return absPath, nil
}
