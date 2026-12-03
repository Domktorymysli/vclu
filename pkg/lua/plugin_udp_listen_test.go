package lua

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
)

// A port in permissions.udp.listen is bound and hears a device that was never sent to (#341).
func TestPluginUDPListenHearsDevice(t *testing.T) {
	port := freeUDPPort(t)
	engine := sandboxEngine(t, "@t/tuya", `{api = 2, udp = true, udpListenPorts = {`+strconv.Itoa(port)+`}}`)
	loopbackAllowed(engine)
	if _, e := runPlugin(t, engine, "@t/tuya", `
		local p = Plugin:new("tuya")
		local s = assert(p:udpSocket({port = `+strconv.Itoa(port)+`}))
		s:onReceive(function(bytes, ip) p.got = bytes .. "|" .. ip end)
	`); e != "nil" {
		t.Fatal(e)
	}
	dev, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dev.Close() }()
	if _, err := dev.Write([]byte("announce")); err != nil {
		t.Fatal(err)
	}
	waitPlugin(t, engine, `tostring(Plugin._lookup("@t/tuya").got)`, "announce|127.0.0.1")
}

// A chosen port binds only from the listen list, never a CLU port or one vclu listens on,
// and never for a clu socket.
func TestPluginUDPListenRefused(t *testing.T) {
	listed, other := freeUDPPort(t), freeUDPPort(t)
	pio := NewPluginIO()
	pio.ReserveUDPPorts(other)
	pio.SetGrant("@t/l", pluginIOGrant{udp: true, clu: true, listenPorts: []int{listed, other, grentonPort, 67}})
	for port, want := range map[int]string{
		other + 1:   "permissions.udp.listen",
		other:       "vclu listens on",
		grentonPort: "a CLU port",
		tftpPort:    "a CLU port",
		67:          "below 1024",
	} {
		if _, err := pio.OpenDeviceUDP("@t/l", port); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("port %d: %v, want %q", port, err, want)
		}
	}
	if _, err := pio.OpenUDP("@t/l", listed); err == nil {
		t.Error("a clu socket bound a chosen port")
	}
	pio.SetGrant("@t/n", pluginIOGrant{listenPorts: []int{listed}})
	if _, err := pio.OpenDeviceUDP("@t/n", listed); err == nil || !strings.Contains(err.Error(), `"udp"`) {
		t.Errorf("listen without udp: %v", err)
	}
}

// A listen socket hears the local network within the udp hosts, never the internet or this
// machine, and closes once its port is no longer allowed.
func TestPluginUDPListenHearsLocalOnly(t *testing.T) {
	port := freeUDPPort(t)
	pio := NewPluginIO()
	pio.SetGrant("@t/l", pluginIOGrant{udp: true, listenPorts: []int{port}})
	id, err := pio.OpenDeviceUDP("@t/l", port)
	if err != nil {
		t.Fatal(err)
	}
	h, _ := pio.handle(id, "@t/l")
	from := func(ip string) bool {
		return pio.answer(h, net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(ip), 6667)))
	}
	if !from("192.168.1.40") {
		t.Error("a device on the local network not heard")
	}
	if from("8.8.8.8") || from("127.0.0.1") {
		t.Error("heard the internet or this machine")
	}
	pio.SetGrant("@t/l", pluginIOGrant{udp: true, listenPorts: []int{port}, udpHosts: []netip.Prefix{netip.MustParsePrefix("192.168.1.50/32")}})
	if from("192.168.1.40") || !from("192.168.1.50") {
		t.Error("the udp hosts do not narrow who is heard")
	}
	pio.SetGrant("@t/l", pluginIOGrant{udp: true})
	if _, err := pio.handle(id, "@t/l"); err == nil {
		t.Error("the socket stayed open after its listen port went")
	}
}
