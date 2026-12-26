package controller

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/netip"
	"time"

	"github.com/Domktorymysli/vclu-loom/client"
	loomctl "github.com/Domktorymysli/vclu-loom/controller"
	"github.com/Domktorymysli/vclu-loom/dm"
	"github.com/Domktorymysli/vclu-loom/im"
	"github.com/Domktorymysli/vclu-loom/onboarding"
)

// Commission starts pairing a device and returns at once with the job to follow (Job). One
// pairing at a time, at most maxPerHour an hour; the same device asked again while its pairing
// runs gets that job. The code is checked here and then held only by the running job; it is
// never logged or stored.
func (m *Manager) Commission(req CommissionRequest) (Job, error) {
	p, addr, err := req.target()
	key := req.pendingKey()
	req.Payload, req.Passcode = "", 0
	if err != nil {
		return Job{}, err
	}
	name, area := CleanText(req.Name), CleanText(req.Area)
	now := m.opts.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.closed || m.store == nil:
		return Job{}, codeErr(CodeFailed, ErrClosed)
	case m.running != nil && m.runKey != nil && hmac.Equal(m.runKey, keyMAC(m.runSalt, key)):
		m.logf("pairing %s asked again by %s", m.running.ID, safeWho(req.By))
		return *m.running, nil
	case m.running != nil:
		return Job{}, codeErr(CodeBusy, errors.New("a pairing is running"))
	}
	recent := m.starts[:0]
	for _, t := range m.starts {
		if now.Sub(t) < time.Hour {
			recent = append(recent, t)
		}
	}
	m.starts = recent
	if len(m.starts) >= maxPerHour {
		return Job{}, codeErr(CodeRateLimited, errors.New("too many pairings this hour"))
	}
	m.starts = append(m.starts, now)
	j := &Job{ID: newJobID(), Status: StatePending, Started: now}
	m.running = j
	m.runSalt = make([]byte, 32)
	_, _ = rand.Read(m.runSalt)
	m.runKey = keyMAC(m.runSalt, key)
	m.jobs = append(m.jobs, j)
	if len(m.jobs) > jobsKept {
		m.jobs = m.jobs[len(m.jobs)-jobsKept:]
	}
	m.logf("pairing %s started by %s", j.ID, safeWho(req.By))
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.pair(j, p, addr, name, area)
	}()
	return *j, nil
}

// keyMAC is how the running job remembers its device without the code.
func keyMAC(salt []byte, key string) []byte {
	h := hmac.New(sha256.New, salt)
	h.Write([]byte(key))
	return h.Sum(nil)
}

// safeWho keeps the log line clean of whatever a client sent.
func safeWho(s string) string {
	s = CleanText(s)
	if s == "" {
		return "?"
	}
	return s
}

// Job returns a pairing started in the last hour.
func (m *Manager) Job(id string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.opts.Now()
	for _, j := range m.jobs {
		if j.ID == id && now.Sub(j.Started) < jobTTL {
			return *j, true
		}
	}
	return Job{}, false
}

func (m *Manager) pair(j *Job, p onboarding.Payload, addr netip.AddrPort, name, area string) {
	ctx, cancel := context.WithTimeout(m.ctx, CommissionTimeout)
	defer cancel()
	st, err := m.commission(ctx, p, addr, name, area)
	m.mu.Lock()
	defer m.mu.Unlock()
	end := m.opts.Now()
	j.Ended = &end
	m.running, m.runKey, m.runSalt = nil, nil, nil
	if err != nil {
		e := classify(err)
		code := e.Code
		j.Status, j.Error = StateFailed, &code
		m.logf("pairing %s failed: %s (%v)", j.ID, code, e.Err)
		return
	}
	j.Status, j.Device = StateCommissioned, &st
	m.logf("pairing %s: device %s (%s %s)", j.ID, st.ID, st.VendorName, st.ProductName)
}

// commission runs the library's commissioning, once more after a DCL refresh when the
// device's PAA was unknown, then reads what the device has and keeps it. addr, when valid,
// is where the device waits: no discovery.
func (m *Manager) commission(ctx context.Context, p onboarding.Payload, addr netip.AddrPort, name, area string) (DeviceStatus, error) {
	ctl, err := m.controller()
	if err != nil {
		return DeviceStatus{}, err
	}
	req := loomctl.CommissionRequest{Payload: &p, Label: "vclu"}
	switch {
	case addr.IsValid():
		req.Address = m.withZone(addr)
	case m.opts.Address != nil:
		req.Address = m.opts.Address(p)
	}
	m.trust.takeMissed()
	info, err := ctl.Commission(ctx, req)
	if errors.Is(err, loomctl.ErrUntrusted) && m.trust.takeMissed() {
		fetch := m.opts.RefreshPAAs
		if fetch == nil {
			fetch = dclFetch
		}
		added, rerr := m.trust.refreshFrom(ctx, fetch, m.opts.Now())
		if rerr != nil {
			m.logf("DCL refresh: %v", rerr)
		}
		if added {
			m.logf("DCL refreshed with new PAAs; pairing again")
			info, err = ctl.Commission(ctx, req)
		}
	}
	if err != nil {
		return DeviceStatus{}, err
	}
	rec, err := m.interview(ctx, ctl, info, name, area)
	if err != nil {
		// keep nothing half-made: the device is told to drop vclu's fabric
		rctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = ctl.RemoveNode(rctx, info.NodeID, loomctl.RemoveOptions{Force: true})
		return DeviceStatus{}, err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return DeviceStatus{}, ErrClosed
	}
	// the same device paired again (after a reset): it keeps its id, name and area
	for id, d := range m.devs {
		if sameDevice(d.rec, rec) {
			rec.ID, rec.Added = id, d.rec.Added
			if name == "" {
				rec.Name = d.rec.Name
			}
			if area == "" {
				rec.Area = d.rec.Area
			}
			if d.stop != nil {
				d.stop()
			}
			old := d.rec.NodeID
			go func() {
				rctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				_ = ctl.RemoveNode(rctx, old, loomctl.RemoveOptions{Force: true})
			}()
			break
		}
	}
	if rec.ID == "" {
		rec.ID = uniqueID(Slug(rec.Name), func(id string) bool { _, ok := m.devs[id]; return ok })
	}
	d := newDevice(rec)
	m.devs[rec.ID] = d
	if err := m.save(); err != nil {
		delete(m.devs, rec.ID)
		m.mu.Unlock()
		return DeviceStatus{}, err
	}
	m.watch(d)
	st := d.status()
	m.mu.Unlock()
	m.devicesChanged()
	return st, nil
}

func sameDevice(a, b Device) bool {
	return a.SerialNumber != "" && a.SerialNumber == b.SerialNumber && a.VendorID == b.VendorID && a.ProductID == b.ProductID
}

// interview reads the endpoints (Descriptor) and makes the record.
func (m *Manager) interview(ctx context.Context, ctl *loomctl.Controller, info loomctl.NodeInfo, name, area string) (Device, error) {
	n, err := ctl.Node(info.NodeID)
	if err != nil {
		return Device{}, err
	}
	wild := func(attr uint32) im.AttributePath {
		return im.AttributePath{Cluster: dm.Some(uint32(clusterDescriptor)), Attribute: dm.Some(attr)}
	}
	rep, err := n.Read(ctx, im.ReadRequest{AttributeRequests: []im.AttributePath{wild(0), wild(1)}, FabricFiltered: true})
	if err != nil {
		return Device{}, err
	}
	eps := map[uint16]*endpointInfo{}
	ep := func(id uint16) *endpointInfo {
		e := eps[id]
		if e == nil {
			e = &endpointInfo{id: id}
			eps[id] = e
		}
		return e
	}
	for _, v := range rep.Attributes {
		if v.Path.Cluster != clusterDescriptor || v.Status != nil || len(eps) > maxEndpoints {
			continue
		}
		switch v.Path.Attribute {
		case 0:
			list, err := client.Decode(v, client.List(decodeDeviceType))
			if err == nil {
				ep(v.Path.Endpoint).types = list
			}
		case 1:
			list, err := client.Decode(v, client.List(client.DecodeUint32))
			if err == nil {
				ep(v.Path.Endpoint).servers = list
			}
		}
	}
	all := make([]endpointInfo, 0, len(eps))
	for _, e := range eps {
		all = append(all, *e)
	}
	rec := Device{NodeID: info.NodeID, VendorID: info.VendorID, ProductID: info.ProductID,
		VendorName: CleanText(info.VendorName), ProductName: CleanText(info.ProductName),
		SerialNumber: CleanText(info.SerialNumber), Functions: functionsOf(all), Area: area, Added: m.opts.Now().UTC()}
	if len(rec.Functions) == 0 {
		return Device{}, codeErr(CodeFailed, errors.New("the device has nothing vclu can use"))
	}
	rec.Name = name
	if rec.Name == "" {
		rec.Name = rec.ProductName
	}
	if rec.Name == "" {
		rec.Name = "Matter"
	}
	return rec, nil
}
