package lua

import (
	"net"
	"net/netip"

	"github.com/Domktorymysli/vclu/pkg/lanif"
	lua "github.com/yuin/gopher-lua"
)

// lanSubnets are this machine's IPv4 networks in the house: private addresses on interfaces
// that are up, without loopback, containers and VPNs.
func lanSubnets(ifaces []net.Interface, addrsOf func(net.Interface) ([]net.Addr, error)) []netip.Prefix {
	var out []netip.Prefix
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || lanif.Virtual(ifc) {
			continue
		}
		addrs, err := addrsOf(ifc)
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP.To4())
			ones, bits := n.Mask.Size()
			if !ok || bits != 32 || !ip.IsPrivate() {
				continue
			}
			out = append(out, netip.PrefixFrom(ip, ones))
		}
	}
	return out
}

// __go_lan_subnets() -> { {address = "192.168.1.10", prefix = 24}, ... }
func registerLANSubnetsFunction(L *lua.LState) {
	L.SetGlobal("__go_lan_subnets", L.NewFunction(func(L *lua.LState) int {
		t := L.NewTable()
		ifaces, err := net.Interfaces()
		if err == nil {
			for _, p := range lanSubnets(ifaces, func(i net.Interface) ([]net.Addr, error) { return i.Addrs() }) {
				row := L.NewTable()
				row.RawSetString("address", lua.LString(p.Addr().String()))
				row.RawSetString("prefix", lua.LNumber(p.Bits()))
				t.Append(row)
			}
		}
		L.Push(t)
		return 1
	}))
}
