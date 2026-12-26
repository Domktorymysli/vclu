package android

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func write(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestServersLeavesASystemWithResolvConf(t *testing.T) {
	sys := write(t, "resolv.conf", "nameserver 192.168.0.1\n")
	termux := write(t, "termux.conf", "nameserver 9.9.9.9\n")
	if s, src := Servers(sys, termux); s != nil || src != "" {
		t.Fatalf("got %v %q, want nothing", s, src)
	}
}

func TestServersReadsTermux(t *testing.T) {
	termux := write(t, "termux.conf", "# Termux\nnameserver 8.8.4.4\nsearch lan\nnameserver ::1\nnameserver bad\n")
	s, src := Servers("/nonexistent/resolv.conf", termux)
	want := []string{"8.8.4.4:53", "[::1]:53"}
	if !reflect.DeepEqual(s, want) || src != termux {
		t.Fatalf("got %v %q, want %v %q", s, src, want, termux)
	}
}

func TestServersFallsBack(t *testing.T) {
	empty := write(t, "termux.conf", "# no servers\n")
	for _, termux := range []string{"/nonexistent/termux.conf", empty} {
		s, src := Servers("/nonexistent/resolv.conf", termux)
		if !reflect.DeepEqual(s, Fallback) || src != "fallback" {
			t.Fatalf("%s: got %v %q, want the fallback", termux, s, src)
		}
	}
}

// The resolver asks our servers in turn, whatever address Go meant to dial.
func TestResolverDialsTheServersInTurn(t *testing.T) {
	var got []string
	for i := 0; i < 2; i++ {
		pc, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		got = append(got, pc.LocalAddr().String())
	}
	r := resolver(got)
	for i := 0; i < 4; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		c, err := r.Dial(ctx, "udp", "127.0.0.1:53")
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if c.RemoteAddr().String() != got[i%2] {
			t.Fatalf("dial %d went to %s, want %s", i, c.RemoteAddr(), got[i%2])
		}
		c.Close()
	}
}
