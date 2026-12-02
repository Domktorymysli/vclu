package tftp

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pin/tftp/v3"
)

// takePort binds a free loopback UDP port and returns it with the socket holding it.
func takePort(t *testing.T) (int, *net.UDPConn) {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn.LocalAddr().(*net.UDPAddr).Port, conn
}

// stopWithin fails the test if Stop blocks.
func stopWithin(t *testing.T, s *Server) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		s.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop() blocked")
	}
}

// A taken port makes Start fail and leaves the server stopped; once the port is free, Start works.
func TestStartReportsTakenPort(t *testing.T) {
	port, blocker := takePort(t)
	s := NewServer(t.TempDir(), "127.0.0.1", port, GetAndReplace)

	if err := s.Start(); err == nil {
		s.Stop()
		t.Fatal("Start() on a taken port returned no error")
	}
	if s.IsRunning() {
		t.Fatal("IsRunning() is true after a failed start")
	}
	stopWithin(t, s)

	_ = blocker.Close()
	if err := s.Start(); err != nil {
		t.Fatalf("Start() once the port is free: %v", err)
	}
	if !s.IsRunning() {
		t.Fatal("IsRunning() is false after a successful start")
	}
	stopWithin(t, s)
	if s.IsRunning() {
		t.Fatal("IsRunning() is true after Stop()")
	}
}

// A file Object Manager writes after a successful start lands in the root dir; Stop frees the port.
func TestWriteAfterStartLandsInRootDir(t *testing.T) {
	port, blocker := takePort(t)
	_ = blocker.Close()
	root := t.TempDir()
	s := NewServer(root, "127.0.0.1", port, GetAndReplace)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}

	c, err := tftp.NewClient("127.0.0.1:" + strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	want := []byte("-- project\n")
	rf, err := c.Send(`a:\OM.LUA`, "octet")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rf.ReadFrom(bytes.NewReader(want)); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(root, "a", "om.lua"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("om.lua = %q, want %q", got, want)
	}

	stopWithin(t, s)
	// The port is free again, as before the next upload
	if err := s.Start(); err != nil {
		t.Fatalf("Start() after Stop(): %v", err)
	}
	stopWithin(t, s)
}

// Concurrent Start/Stop/IsRunning, as from the UDP handlers and the reset; run with -race.
func TestStartStopConcurrent(t *testing.T) {
	port, blocker := takePort(t)
	_ = blocker.Close()
	s := NewServer(t.TempDir(), "127.0.0.1", port, GetAndReplace)
	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 20; j++ {
				_ = s.Start()
				_ = s.IsRunning()
				s.Stop()
			}
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
	stopWithin(t, s)
}

// A Stop waiting for a stalled upload must not hold IsRunning and a new Start: the UDP command
// handlers call them, and two blocked handlers stop all Grenton commands.
func TestStopWaitingForStalledUploadDoesNotBlock(t *testing.T) {
	port, held := takePort(t)
	_ = held.Close()
	s := NewServer(t.TempDir(), "127.0.0.1", port, GetAndReplace)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}

	// a client that sends a write request, reads ACK 0, then goes silent
	cl, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cl.Close() }()
	wrq := append([]byte{0, 2}, []byte("a:\\OM.LUA\x00octet\x00")...)
	if _, err := cl.WriteToUDP(wrq, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 600)
	if err := cl.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if n, _, err := cl.ReadFromUDP(buf); err != nil || n < 4 || buf[1] != 4 {
		t.Fatalf("no ACK 0: n=%d err=%v", n, err)
	}

	stopped := make(chan struct{})
	go func() { s.Stop(); close(stopped) }() // waits for the stalled transfer
	time.Sleep(200 * time.Millisecond)

	// the stalled transfer keeps the port: a new Start reports it, without waiting
	done := make(chan bool)
	go func() {
		running := s.IsRunning()
		err := s.Start()
		done <- !running && err != nil
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Error("during the stop: want IsRunning false and Start to report the port taken")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("IsRunning/Start blocked while Stop waited for a stalled upload")
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop blocked on a stalled upload")
	}
}

// Object Manager gets a non-empty cloud certificate, so it skips the Grenton cloud setup and resets the CLU.
func TestReadCloudCertWithoutFile(t *testing.T) {
	port, blocker := takePort(t)
	_ = blocker.Close()
	s := NewServer(t.TempDir(), "127.0.0.1", port, GetAndReplace)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer stopWithin(t, s)

	c, err := tftp.NewClient("127.0.0.1:" + strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	wt, err := c.Receive(`a:\CLOUD-PUBLIC.CRT`, "octet")
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if _, err := wt.WriteTo(&got); err != nil {
		t.Fatal(err)
	}
	if got.Len() == 0 {
		t.Fatal("CLOUD-PUBLIC.CRT is empty")
	}

	// Other missing files are still not found
	if _, err := c.Receive(`a:\CLOUD-PUBLIC.CSR`, "octet"); err == nil {
		t.Fatal("CLOUD-PUBLIC.CSR was served")
	}
}

// rawRequest sends a TFTP request from a fresh socket and returns the first answer and its source.
func rawRequest(t *testing.T, port int, opcode byte, file string) (*net.UDPConn, []byte, *net.UDPAddr) {
	t.Helper()
	cl, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	req := append([]byte{0, opcode}, []byte(file+"\x00octet\x00")...)
	if _, err := cl.WriteToUDP(req, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 600)
	_ = cl.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, from, err := cl.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no answer to %s: %v", file, err)
	}
	return cl, buf[:n], from
}

// Every answer comes from the server port, as from a CLU: a reply from a random port is dropped
// by firewalls and NAT without a TFTP helper, and Object Manager times out (#273).
func TestAnswersComeFromServerPort(t *testing.T) {
	port, blocker := takePort(t)
	_ = blocker.Close()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "config.txt"), []byte("00000000\n"), 0644); err != nil {
		t.Fatal(err)
	}
	s := NewServer(root, "127.0.0.1", port, GetAndReplace)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer stopWithin(t, s)

	// read: DATA 1 from the server port
	rd, data, from := rawRequest(t, port, 1, `a:\config.txt`)
	if from.Port != port {
		t.Errorf("read answered from port %d, want %d", from.Port, port)
	}
	if len(data) < 4 || data[1] != 3 || string(data[4:]) != "00000000\n" {
		t.Errorf("read answer = %q, want DATA 1 with the file", data)
	}
	if _, err := rd.WriteToUDP([]byte{0, 4, 0, 1}, from); err != nil {
		t.Fatal(err)
	}

	// write of an empty file, as Object Manager clears SETTINGS.USR: ACK 0, DATA 1 of 0 bytes, ACK 1
	cl, ack, from := rawRequest(t, port, 2, `a:\SETTINGS.USR`)
	if from.Port != port || len(ack) < 4 || ack[1] != 4 || ack[3] != 0 {
		t.Fatalf("write answered %q from port %d, want ACK 0 from %d", ack, from.Port, port)
	}
	if _, err := cl.WriteToUDP([]byte{0, 3, 0, 1}, from); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	_ = cl.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, from, err := cl.ReadFromUDP(buf)
	if err != nil || from.Port != port || n < 4 || buf[1] != 4 || buf[3] != 1 {
		t.Fatalf("after the empty DATA: %q from %v (%v), want ACK 1 from port %d", buf[:n], from, err, port)
	}
	eventually := time.Now().Add(2 * time.Second)
	for {
		info, err := os.Stat(filepath.Join(root, "a", "SETTINGS.USR"))
		if err == nil && info.Size() == 0 {
			break
		}
		if time.Now().After(eventually) {
			t.Fatalf("SETTINGS.USR not written empty: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// startServer starts a server on a free loopback port with a: holding file.
func startServer(t *testing.T, file string, data []byte) (*Server, int, string) {
	t.Helper()
	port, blocker := takePort(t)
	_ = blocker.Close()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", file), data, 0644); err != nil {
		t.Fatal(err)
	}
	s := NewServer(root, "127.0.0.1", port, GetAndReplace)
	return s, port, root
}

// transfers uploads up and downloads down at once, as Object Manager with two CLUs.
func transfers(t *testing.T, port int, root string, up, down []byte) {
	t.Helper()
	c, err := tftp.NewClient("127.0.0.1:" + strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	go func() {
		rf, err := c.Send(`a:\OM.LUA`, "octet")
		if err == nil {
			_, err = rf.ReadFrom(bytes.NewReader(up))
		}
		errs <- err
	}()
	var got bytes.Buffer
	go func() {
		wt, err := c.Receive(`a:\config.txt`, "octet")
		if err == nil {
			_, err = wt.WriteTo(&got)
		}
		errs <- err
	}()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(got.Bytes(), down) {
		t.Errorf("downloaded %d bytes, want %d", got.Len(), len(down))
	}
	if saved, err := os.ReadFile(filepath.Join(root, "a", "om.lua")); err != nil || !bytes.Equal(saved, up) {
		t.Errorf("uploaded %d bytes (%v), want %d", len(saved), err, len(up))
	}
}

// A multi-block upload and a download at once on the one port; run with -race.
func TestConcurrentTransfers(t *testing.T) {
	down := bytes.Repeat([]byte("config\n"), 700) // 9 blocks
	s, port, root := startServer(t, "config.txt", down)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer stopWithin(t, s)
	for i := range 3 {
		transfers(t, port, root, bytes.Repeat([]byte{byte('a' + i)}, 5000), down)
	}
}

// A late ACK of a finished download (its last block acknowledged twice) leaves the server
// serving, also while another transfer goes on.
func TestDuplicateFinalAck(t *testing.T) {
	if raceEnabled {
		t.Skip("hits pin/tftp's send/close race in single_port.go, which the race detector reports")
	}
	s, port, root := startServer(t, "config.txt", []byte("00000000\n"))
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer stopWithin(t, s)

	for range 20 {
		rd, data, from := rawRequest(t, port, 1, `a:\config.txt`)
		if len(data) < 4 || data[1] != 3 {
			t.Fatalf("read answer = %q, want DATA 1", data)
		}
		for range 3 {
			if _, err := rd.WriteToUDP([]byte{0, 4, 0, 1}, from); err != nil {
				t.Fatal(err)
			}
		}
	}
	transfers(t, port, root, bytes.Repeat([]byte("x"), 3000), []byte("00000000\n"))
	if !s.IsRunning() {
		t.Fatal("the server stopped")
	}
}

// A panic of the server's read loop serves the port again; after maxRestarts in a minute the
// server stops and lets go of the port, and Stop still returns.
func TestServesAgainAfterPanic(t *testing.T) {
	down := []byte("00000000\n")
	s, port, root := startServer(t, "config.txt", down)
	var calls atomic.Int32
	s.serve = func(srv *tftp.Server, conn net.PacketConn) error {
		if calls.Add(1) == 1 {
			panic("send on closed channel")
		}
		return srv.Serve(conn)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	transfers(t, port, root, []byte("-- project\n"), down)
	if !s.IsRunning() || calls.Load() != 2 {
		t.Fatalf("running %v after %d serves", s.IsRunning(), calls.Load())
	}
	stopWithin(t, s)

	calls.Store(0)
	s.serve = func(*tftp.Server, net.PacketConn) error {
		calls.Add(1)
		panic("send on closed channel")
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); s.IsRunning(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still running")
		}
	}
	if got := calls.Load(); got != maxRestarts+1 {
		t.Errorf("served %d times, want %d", got, maxRestarts+1)
	}
	stopWithin(t, s)
	s.serve = nil
	if err := s.Start(); err != nil {
		t.Fatalf("Start() after the server stopped: %v", err)
	}
	stopWithin(t, s)
}
