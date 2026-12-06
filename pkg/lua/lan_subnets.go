package lua

import (
	"net"
	"net/netip"
	"strings"

	lua "github.com/yuin/gopher-lua"
)

// Interfaces of containers and virtual machines on this host, not the house's network.
var virtualIfacePrefixes = []string{"docker", "br-", "veth", "virbr", "cni", "flannel", "podman", "lxc"}

// lanSubnets are this machine's IPv4 networks in the house: private addresses on interfaces
// that are up, without loopback and container bridges.
func lanSubnets(ifaces []net.Interface, addrsOf func(net.Interface) ([]net.Addr, error)) []netip.Prefix {
	var out []netip.Prefix
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || virtualIface(ifc.Name) {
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

func virtualIface(name string) bool {
	for _, p := range virtualIfacePrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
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
