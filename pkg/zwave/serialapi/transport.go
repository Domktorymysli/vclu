package serialapi

import (
	"context"
	"io"
	"net"

	"go.bug.st/serial"
)

// OpenSerial opens a controller on a serial port at 115200 8N1.
func OpenSerial(path string) (io.ReadWriteCloser, error) {
	return serial.Open(path, &serial.Mode{
		BaudRate: 115200,
		DataBits: 8,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	})
}

// DialTCP connects to a controller serving the Serial API over raw TCP
// (e.g. HA Connect ZWA-2 in Wi-Fi/PoE mode).
func DialTCP(ctx context.Context, addr string) (io.ReadWriteCloser, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetKeepAlive(true)
	}
	return conn, nil
}
