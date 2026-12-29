package controller

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	loomctl "github.com/Domktorymysli/vclu-loom/controller"
	"github.com/Domktorymysli/vclu-loom/mdns"
)

// A device's web page: the link only for a private address that accepts TCP on port 80,
// checked again when the address changes or the check is old.
func TestWebURL(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer page.Close()
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closed.Addr().String()
	_ = closed.Close()

	var mu sync.Mutex
	var dialed []string
	serving := true // the device's port 80 is the test server, else a closed port
	now := time.Date(2026, 12, 27, 18, 0, 0, 0, time.UTC)
	m := New(Options{Dir: t.TempDir(), NoDiscovery: true, Now: func() time.Time { return now },
		WebDial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			mu.Lock()
			dialed = append(dialed, addr)
			to := closedAddr
			if serving {
				to = page.Listener.Addr().String()
			}
			mu.Unlock()
			return (&net.Dialer{}).DialContext(ctx, network, to)
		}})
	m.devs["gniazdko"] = newDevice(Device{ID: "gniazdko", NodeID: 7, Name: "Gniazdko"})
	addr := netip.MustParseAddr("192.168.0.102")
	addrOf := func(node uint64) (netip.Addr, bool) { return addr, node == 7 }
	pass := func() (string, []string) {
		mu.Lock()
		dialed = nil
		mu.Unlock()
		m.checkWeb(context.Background(), addrOf)
		mu.Lock()
		defer mu.Unlock()
		return m.Devices()[0].WebURL, append([]string(nil), dialed...)
	}

	if url, d := pass(); url != "http://192.168.0.102/" || len(d) != 1 || d[0] != "192.168.0.102:80" {
		t.Fatalf("first check: %q, dialed %v", url, d)
	}
	b, _ := json.Marshal(m.Devices())
	if !strings.Contains(string(b), `"webUrl":"http://192.168.0.102/"`) {
		t.Errorf("list JSON: %s", b)
	}
	if url, d := pass(); url != "http://192.168.0.102/" || len(d) != 0 {
		t.Errorf("same address checked again: %q, dialed %v", url, d)
	}

	addr = netip.MustParseAddr("fd00::5")
	if url, d := pass(); url != "http://[fd00::5]/" || len(d) != 1 || d[0] != "[fd00::5]:80" {
		t.Errorf("new IPv6 address: %q, dialed %v", url, d)
	}

	serving = false
	now = now.Add(webRecheck + time.Minute)
	if url, d := pass(); url != "" || len(d) != 1 {
		t.Errorf("port closed, checked after %v: %q, dialed %v", webRecheck, url, d)
	}
	if b, _ := json.Marshal(m.Devices()); strings.Contains(string(b), "webUrl") {
		t.Errorf("list JSON without a page: %s", b)
	}

	serving = true
	for _, a := range []string{"8.8.8.8", "127.0.0.1", "fe80::1", "169.254.1.2", "2001:db8::1"} {
		addr = netip.MustParseAddr(a)
		if url, d := pass(); url != "" || len(d) != 0 {
			t.Errorf("%s: %q, dialed %v", a, url, d)
		}
	}
	addr = netip.MustParseAddr("::ffff:10.0.0.9")
	if url, _ := pass(); url != "http://10.0.0.9/" {
		t.Errorf("IPv4-mapped: %q", url)
	}
}

// fakeDisc answers an operational lookup with fixed addresses.
type fakeDisc struct{ addrs []netip.AddrPort }

func (fakeDisc) Commissionable(mdns.Filter, func(loomctl.Commissionable)) func() { return func() {} }
func (f fakeDisc) Operational(_, _ uint64, found func(loomctl.Operational)) func() {
	go found(loomctl.Operational{Addrs: f.addrs})
	return func() {}
}

// A device last heard on link-local IPv6 gets its LAN address from mDNS for the link.
func TestWebLANAddrFromMDNS(t *testing.T) {
	m := New(Options{Dir: t.TempDir(), NoDiscovery: true})
	ll := netip.MustParseAddrPort("[fe80::72af:9ff:fef5:5038%eth0]:5540")
	lan := netip.MustParseAddrPort("192.168.0.102:5540")
	if a, ok := m.lanAddr(fakeDisc{[]netip.AddrPort{ll, lan}}, 1, 2); !ok || a.String() != "192.168.0.102" {
		t.Fatalf("lanAddr = %v %v", a, ok)
	}
	if webAddr(ll.Addr()) || !webAddr(lan.Addr()) {
		t.Fatal("webAddr: link-local is not for a browser, a private IPv4 is")
	}
}
