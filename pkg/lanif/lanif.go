// Package lanif tells the house's network interfaces from virtual ones on the same host.
package lanif

import (
	"net"
	"strings"
)

// Prefixes of container, virtual machine and VPN interfaces: not the house's network.
var virtualPrefixes = []string{"docker", "br-", "bridge", "veth", "virbr", "tun", "tap", "utun", "wg", "tailscale", "zt", "lxc", "cni", "flannel", "podman"}

// Virtual reports an interface of a container, a virtual machine or a VPN.
func Virtual(ifc net.Interface) bool {
	if ifc.Flags&net.FlagPointToPoint != 0 {
		return true
	}
	for _, p := range virtualPrefixes {
		if strings.HasPrefix(ifc.Name, p) {
			return true
		}
	}
	return false
}

// VirtualPrefixes returns the name prefixes Virtual tells by, for libraries that skip by prefix.
func VirtualPrefixes() []string { return append([]string(nil), virtualPrefixes...) }
