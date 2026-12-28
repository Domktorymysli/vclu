package controller

import (
	"context"
	"net"
	"net/netip"
	"time"

	loomctl "github.com/Domktorymysli/vclu-loom/controller"
)

// A device's own web page: port 80 open on its LAN address, checked in the background.
const (
	webTimeout = time.Second
	webRecheck = 6 * time.Hour
	webEvery   = time.Minute
	webFirst   = 10 * time.Second // the subscriptions settle the addresses first
)

// webLoop keeps each device's web page link fresh until the manager stops.
func (m *Manager) webLoop(ctl *loomctl.Controller, disc loomctl.Discovery) {
	defer m.wg.Done()
	addrOf := func(node uint64) (netip.Addr, bool) {
		n, ok := ctl.NodeInfo(node)
		if !ok || !n.Address.IsValid() {
			return netip.Addr{}, false
		}
		if a := n.Address.Addr(); webAddr(a) || disc == nil {
			return a, true
		}
		// last answered on link-local IPv6: a browser can't open that, mDNS has its LAN address
		if a, ok := m.lanAddr(disc, ctl.CompressedFabricID(), node); ok {
			return a, true
		}
		return n.Address.Addr(), true
	}
	wait := webFirst
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(wait):
		}
		m.checkWeb(m.ctx, addrOf)
		wait = webEvery
	}
}

// checkWeb checks the devices whose address changed or whose check is old; never under mu.
func (m *Manager) checkWeb(ctx context.Context, addrOf func(node uint64) (netip.Addr, bool)) {
	type item struct {
		id   string
		node uint64
		addr netip.Addr
		at   time.Time
	}
	m.mu.Lock()
	items := make([]item, 0, len(m.devs))
	for id, d := range m.devs {
		items = append(items, item{id, d.rec.NodeID, d.webAddr, d.webAt})
	}
	m.mu.Unlock()
	for _, it := range items {
		a, ok := addrOf(it.node)
		if !ok || ctx.Err() != nil {
			continue
		}
		now := m.opts.Now()
		if a == it.addr && !it.at.IsZero() && now.Sub(it.at) < webRecheck {
			continue
		}
		url := m.probeWeb(ctx, a)
		m.mu.Lock()
		if d, ok := m.devs[it.id]; ok && d.rec.NodeID == it.node {
			d.webAddr, d.webAt, d.webURL = a, now, url
		}
		m.mu.Unlock()
	}
}

// webAddr: a private LAN address a browser can open.
func webAddr(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() && a.Zone() == ""
}

// lanAddr is the node's first webAddr in its operational mDNS record, looked up for a few seconds.
func (m *Manager) lanAddr(disc loomctl.Discovery, cfid, node uint64) (netip.Addr, bool) {
	got := make(chan netip.Addr, 1)
	stop := disc.Operational(cfid, node, func(o loomctl.Operational) {
		for _, ap := range o.Addrs {
			if webAddr(ap.Addr()) {
				select {
				case got <- ap.Addr().Unmap():
				default:
				}
				return
			}
		}
	})
	defer stop()
	select {
	case a := <-got:
		return a, true
	case <-time.After(3 * time.Second):
	case <-m.ctx.Done():
	}
	return netip.Addr{}, false
}

// probeWeb is http://a/ when a is a private LAN address that accepts TCP on port 80, else "".
func (m *Manager) probeWeb(ctx context.Context, a netip.Addr) string {
	a = a.Unmap()
	if !webAddr(a) {
		return ""
	}
	dial := m.opts.WebDial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	ctx, cancel := context.WithTimeout(ctx, webTimeout)
	defer cancel()
	c, err := dial(ctx, "tcp", netip.AddrPortFrom(a, 80).String())
	if err != nil {
		return ""
	}
	_ = c.Close()
	if a.Is6() {
		return "http://[" + a.String() + "]/"
	}
	return "http://" + a.String() + "/"
}
