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
func (m *Manager) webLoop(ctl *loomctl.Controller) {
	defer m.wg.Done()
	addrOf := func(node uint64) (netip.Addr, bool) {
		n, ok := ctl.NodeInfo(node)
		return n.Address.Addr(), ok && n.Address.IsValid()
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

// probeWeb is http://a/ when a is a private LAN address that accepts TCP on port 80, else "".
func (m *Manager) probeWeb(ctx context.Context, a netip.Addr) string {
	a = a.Unmap()
	if !a.IsPrivate() || a.Zone() != "" {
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
