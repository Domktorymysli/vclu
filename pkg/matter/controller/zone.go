package controller

import (
	"net"
	"net/netip"

	"github.com/Domktorymysli/vclu/pkg/lanif"
)

// withZone gives a link-local address without a zone vclu's own interface: the configured one,
// else the first LAN interface with an IPv6 link-local address. Other addresses stay as they are.
func (m *Manager) withZone(ap netip.AddrPort) netip.AddrPort {
	a := ap.Addr()
	if !a.Is6() || !a.IsLinkLocalUnicast() || a.Zone() != "" {
		return ap
	}
	if z := pickZone(lanInterfaces(), m.opts.Interface); z != "" {
		return netip.AddrPortFrom(a.WithZone(z), ap.Port())
	}
	return ap
}

// zoneCandidate is an interface as pickZone sees it.
type zoneCandidate struct {
	name      string
	usable    bool // up, multicast, neither loopback nor virtual
	linkLocal bool // has an IPv6 link-local address
}

func pickZone(ifs []zoneCandidate, want string) string {
	if want != "" {
		return want
	}
	for _, i := range ifs {
		if i.usable && i.linkLocal {
			return i.name
		}
	}
	return ""
}

func lanInterfaces() []zoneCandidate {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := make([]zoneCandidate, 0, len(ifs))
	for _, ifc := range ifs {
		c := zoneCandidate{name: ifc.Name, usable: ifc.Flags&net.FlagUp != 0 && ifc.Flags&net.FlagMulticast != 0 &&
			ifc.Flags&net.FlagLoopback == 0 && !lanif.Virtual(ifc)}
		if addrs, err := ifc.Addrs(); err == nil {
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok && n.IP.To4() == nil && n.IP.IsLinkLocalUnicast() {
					c.linkLocal = true
				}
			}
		}
		out = append(out, c)
	}
	return out
}
