package android

import (
	"bufio"
	"context"
	"net"
	"os"
	"strings"
	"sync/atomic"
)

// Fallback is asked when neither the system nor Termux names a server.
var Fallback = []string{"1.1.1.1:53", "8.8.8.8:53"}

// Servers picks the name servers to ask instead of the system's: none while systemConf exists
// (Go reads it itself), else the nameserver lines of termuxConf, else Fallback. source names the
// choice for the log.
func Servers(systemConf, termuxConf string) (servers []string, source string) {
	if _, err := os.Stat(systemConf); err == nil {
		return nil, ""
	}
	if s := readNameservers(termuxConf); len(s) > 0 {
		return s, termuxConf
	}
	return Fallback, "fallback"
}

func readNameservers(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		if ip := net.ParseIP(fields[1]); ip != nil {
			out = append(out, net.JoinHostPort(ip.String(), "53"))
		}
	}
	return out
}

// installDNS points net.DefaultResolver at the chosen servers when /etc/resolv.conf is missing
// and returns the choice; it changes nothing on a system that has the file.
func installDNS() (servers []string, source string) {
	servers, source = Servers("/etc/resolv.conf", prefix()+"/etc/resolv.conf")
	if len(servers) > 0 {
		net.DefaultResolver = resolver(servers)
	}
	return servers, source
}

// Go asks its default servers one after another; each dial takes the next of ours, so a retry
// goes to another server.
func resolver(servers []string) *net.Resolver {
	var next atomic.Uint32
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			s := servers[int(next.Add(1)-1)%len(servers)]
			var d net.Dialer
			return d.DialContext(ctx, network, s)
		},
	}
}
