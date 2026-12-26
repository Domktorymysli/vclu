package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu-loom/behaviors/root"
	"github.com/Domktorymysli/vclu-loom/clock"
	loomctl "github.com/Domktorymysli/vclu-loom/controller"
	"github.com/Domktorymysli/vclu-loom/devcreds"
	"github.com/Domktorymysli/vclu-loom/devices"
	"github.com/Domktorymysli/vclu-loom/dm"
	"github.com/Domktorymysli/vclu-loom/node"
	"github.com/Domktorymysli/vclu-loom/onboarding"
	"github.com/Domktorymysli/vclu-loom/storage"
	"github.com/Domktorymysli/vclu-loom/transport"
)

// testDevice is a Matter device made with the library (CHIP's test attestation): a plug on
// endpoint 1, a temperature sensor on 2 and a dimmable light on 3, on loopback.
type testDevice struct {
	n      *node.Node
	conn   transport.Conn
	addr   netip.AddrPort
	code   onboarding.Payload
	plug   *devices.OnOff
	temp   *devices.Measurement
	light  *devices.DimmableLight
	mu     sync.Mutex
	driven []string
	done   chan struct{}
}

func newTestDevice(t *testing.T, serial string) *testDevice {
	t.Helper()
	return newTestDeviceCode(t, serial, 20202021)
}

func newTestDeviceCode(t *testing.T, serial string, passcode uint32) *testDevice {
	t.Helper()
	d := &testDevice{done: make(chan struct{})}
	loop := make(chan func(), 256)
	post := func(f func()) {
		select {
		case loop <- f:
		case <-d.done:
		}
	}
	d.code = onboarding.Payload{Passcode: passcode, Discriminator: onboarding.LongDiscriminator(3840),
		VendorID: devcreds.VendorID, ProductID: devcreds.ProductID, Capabilities: onboarding.CapOnNetwork, HasCapabilities: true}
	n, err := node.New(node.Config{Store: storage.NewMemory(), Clock: clock.Real(), Post: post,
		Passcode: d.code.Passcode, Discriminator: 3840,
		Info: root.BasicInfo{VendorName: "Acme\u202e", VendorID: devcreds.VendorID, ProductName: "Plug <b>M</b>\n",
			ProductID: devcreds.ProductID, SoftwareVersion: 1, SoftwareVersionString: "1", SerialNumber: serial, UniqueID: serial},
		Att: devcreds.Attestation(), Interface: "lo", BuildTime: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	d.n = n
	go func() {
		for {
			select {
			case f := <-loop:
				f()
			case <-d.done:
				return
			}
		}
	}()
	d.conn, err = transport.ListenUDP(netip.MustParseAddrPort("[::1]:0"), func(p transport.Packet) { post(func() { n.Receive(p) }) })
	if err != nil {
		t.Fatal(err)
	}
	n.Bind(d.conn)
	d.addr = d.conn.LocalAddr()
	drive := func(what string) func(v any) error {
		return func(v any) error {
			d.mu.Lock()
			d.driven = append(d.driven, fmt.Sprintf("%s=%v", what, v))
			d.mu.Unlock()
			return nil
		}
	}
	d.plug = devices.NewOnOffPlugInUnit(n.Env(1), devices.OnOffConfig{SetOn: func(on bool) error { return drive("plug")(on) }})
	if d.temp, err = devices.NewTemperatureSensor(n.Env(2), devices.SensorConfig{Min: dm.NonNull[int32](-4000), Max: dm.NonNull[int32](8500)}); err != nil {
		t.Fatal(err)
	}
	d.light = devices.NewDimmableLight(n.Env(3), devices.LightConfig{SetOn: func(on bool) error { return drive("light")(on) },
		SetLevel: func(l uint8) error { return drive("level")(l) }})
	if err := n.Add(d.plug.Endpoint); err != nil {
		t.Fatal(err)
	}
	if err := n.Add(d.temp.Endpoint); err != nil {
		t.Fatal(err)
	}
	if err := n.Add(d.light.Endpoint); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.close)
	return d
}

func (d *testDevice) close() {
	select {
	case <-d.done:
		return
	default:
	}
	_ = d.n.Do(func() error { d.n.Close(); return nil })
	_ = d.conn.Close()
	close(d.done)
}

func (d *testDevice) manual(t *testing.T) string {
	t.Helper()
	c, err := d.code.ManualCode()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// fabrics reads the device's fabric count on its loop.
func (d *testDevice) fabrics() int {
	n := 0
	_ = d.n.Do(func() error { n = d.n.Fabrics().Len(); return nil })
	return n
}

func (d *testDevice) took() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.driven...)
}

// logBuf collects the manager's log lines.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(&l.b, f+"\n", a...)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newManager(t *testing.T, dir string, dev *testDevice, logs *logBuf, mod ...func(*Options)) *Manager {
	t.Helper()
	o := Options{Dir: dir, AllowTestDevices: true, NoDiscovery: true, Listen: netip.MustParseAddrPort("[::1]:0"),
		Address: func(onboarding.Payload) netip.AddrPort { return dev.addr }, Logf: logs.logf, Retry: 200 * time.Millisecond,
		RefreshPAAs: func(context.Context) ([][]byte, error) { return nil, errors.New("no DCL in tests") }}
	for _, f := range mod {
		f(&o)
	}
	m := New(o)
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Stop)
	return m
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitJob(t *testing.T, m *Manager, id string) Job {
	t.Helper()
	var j Job
	eventually(t, "the pairing ends", func() bool {
		var ok bool
		j, ok = m.Job(id)
		return ok && j.Status != StatePending
	})
	return j
}

func pairOK(t *testing.T, m *Manager, code, name, area string) DeviceStatus {
	t.Helper()
	j, err := m.Commission(CommissionRequest{Payload: code, Name: name, Area: area, By: "test"})
	if err != nil {
		t.Fatal(err)
	}
	j = waitJob(t, m, j.ID)
	if j.Status != StateCommissioned || j.Device == nil {
		t.Fatalf("pairing: %+v %v", j, *j.Error)
	}
	return *j.Device
}

func events(m *Manager) []event {
	var out []event
	for {
		s, ok := m.PollEvent()
		if !ok {
			return out
		}
		var e event
		_ = json.Unmarshal([]byte(s), &e)
		out = append(out, e)
	}
}

// The whole way: a device is paired by its manual code, its endpoints become functions, its
// state comes by subscription, commands drive it, a restart resumes, and Remove leaves the
// device without vclu's fabric. A second one is paired by its passcode and address. Neither
// code is in a log line or a stored file.
func TestPairControlRestartRemove(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	dev := newTestDevice(t, "SN-1")
	dir := t.TempDir()
	logs := &logBuf{}
	changed := make(chan struct{}, 8)
	m := newManager(t, dir, dev, logs, func(o *Options) { o.OnDevicesChanged = func() { changed <- struct{}{} } })
	code := dev.manual(t)
	st := pairOK(t, m, code, "Gniazdko salon", "Salon")
	if st.ID != "gniazdko_salon" || st.Name != "Gniazdko salon" || st.Area != "Salon" {
		t.Fatalf("device %+v", st)
	}
	if st.VendorName != "Acme" || st.ProductName != "Plug <b>M</b>" {
		t.Fatalf("strings from the device not cleaned: %q %q", st.VendorName, st.ProductName)
	}
	want := []Function{{Key: "", Kind: KindSwitch, Endpoint: 1}, {Key: "dimmer", Kind: KindDimmer, Endpoint: 3},
		{Key: "temperature", Kind: KindTemperature, Endpoint: 2}}
	if fmt.Sprint(st.Functions) != fmt.Sprint(want) {
		t.Fatalf("functions %v", st.Functions)
	}
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("OnDevicesChanged not called")
	}
	eventually(t, "online", func() bool { d, _ := m.Device(st.ID); return d.Online })

	// by passcode and address, as a phone hands a device over
	dev2 := newTestDeviceCode(t, "SN-1b", 24681357)
	j, err := m.Commission(CommissionRequest{Passcode: 24681357, Address: dev2.addr, VendorID: devcreds.VendorID, Name: "Druga", By: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if j = waitJob(t, m, j.ID); j.Status != StateCommissioned || j.Device == nil || j.Device.ID != "druga" || dev2.fabrics() != 1 {
		t.Fatalf("pairing by passcode: %+v", j)
	}
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("OnDevicesChanged not called for the second device")
	}

	// state from the device: a wall press on the plug, a temperature
	if err := dev.plug.OnOff.Report(true); err != nil {
		t.Fatal(err)
	}
	if err := dev.temp.Measurement.Report(2150); err != nil {
		t.Fatal(err)
	}
	var evs []event
	eventually(t, "plug on and 21.5 °C reported", func() bool {
		evs = append(evs, events(m)...)
		d, _ := m.Device(st.ID)
		p, tv := d.Values[""], d.Values["temperature"]
		return p != nil && *p == 1 && tv != nil && *tv == 21.5
	})
	seen := false
	for _, e := range evs {
		seen = seen || (e.Type == "state" && e.Key == "" && e.Value != nil && *e.Value == 1)
	}
	if !seen {
		t.Fatalf("no state event for the plug: %+v", evs)
	}
	if d, _ := m.Device(st.ID); d.Fabrics != 1 {
		t.Fatalf("fabrics %d", d.Fabrics)
	}

	// commands
	if err := m.Command(st.ID, "", OpOff); err != nil {
		t.Fatal(err)
	}
	if err := m.Command(st.ID, "dimmer", OpLevel, 0.5); err != nil {
		t.Fatal(err)
	}
	eventually(t, "plug off and light at half", func() bool {
		got := strings.Join(dev.took(), " ")
		return strings.Contains(got, "plug=false") && strings.Contains(got, "level=127")
	})
	eventually(t, "the light's value", func() bool {
		d, _ := m.Device(st.ID)
		v := d.Values["dimmer"]
		return v != nil && *v == 0.5
	})
	if err := m.Command(st.ID, "temperature", OpOn); err == nil {
		t.Fatal("a sensor took a command")
	}
	if err := m.Command(st.ID, "dimmer", OpLevel); err == nil {
		t.Fatal("level without a value")
	}
	if err := m.Command("nope", "", OpOn); !errors.Is(err, ErrUnknownDevice) {
		t.Fatal(err)
	}

	// rename keeps the id
	if d, err := m.Update(st.ID, "Lampa\u0007 biurko", "Biuro"); err != nil || d.Name != "Lampa biurko" || d.ID != st.ID {
		t.Fatalf("%+v %v", d, err)
	}

	// restart: the device list and the fabric come back, the subscription too
	m.Stop()
	m2 := newManager(t, dir, dev, logs)
	if d, ok := m2.Device(st.ID); !ok || d.Name != "Lampa biurko" || d.Area != "Biuro" {
		t.Fatalf("after restart %+v", d)
	}
	eventually(t, "online after restart", func() bool { d, _ := m2.Device(st.ID); return d.Online })
	if err := dev.plug.OnOff.Report(true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "report after restart", func() bool {
		d, _ := m2.Device(st.ID)
		p := d.Values[""]
		return p != nil && *p == 1
	})

	// what is stored: 0700 directory, 0600 files, never the code
	sd := filepath.Join(dir, DirName)
	if fi, err := os.Stat(sd); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("directory %v %v", fi.Mode(), err)
	}
	entries, _ := os.ReadDir(sd)
	for _, e := range entries {
		fi, _ := e.Info()
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s is %v", e.Name(), fi.Mode().Perm())
		}
		b, _ := os.ReadFile(filepath.Join(sd, e.Name()))
		if bytes.Contains(b, []byte(code)) || bytes.Contains(b, []byte("20202021")) || bytes.Contains(b, []byte("24681357")) {
			t.Errorf("%s holds the pairing code", e.Name())
		}
	}

	// remove: the device no longer has vclu's fabric
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := m2.Remove(ctx, st.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := m2.Device(st.ID); ok {
		t.Fatal("still listed")
	}
	if n := dev.fabrics(); n != 0 {
		t.Fatalf("device keeps %d fabrics", n)
	}
	if l := logs.String(); strings.Contains(l, code) || strings.Contains(l, "20202021") || strings.Contains(l, "24681357") {
		t.Fatalf("the log has the code:\n%s", l)
	}
}

// Attestation: a CHIP test device is refused unless test devices are allowed, with the code
// attestation_failed; nothing is kept and the device stays without vclu's fabric.
func TestTestDeviceRefusedInProduction(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	dev := newTestDevice(t, "SN-2")
	refreshed := 0
	m := newManager(t, t.TempDir(), dev, &logBuf{}, func(o *Options) {
		o.AllowTestDevices = false
		o.PAAs = nil
		o.RefreshPAAs = func(context.Context) ([][]byte, error) { refreshed++; return nil, errors.New("offline") }
	})
	j, err := m.Commission(CommissionRequest{Payload: dev.manual(t), Name: "x"})
	if err != nil {
		t.Fatal(err)
	}
	j = waitJob(t, m, j.ID)
	if j.Status != StateFailed || j.Error == nil || *j.Error != CodeAttestationFailed {
		t.Fatalf("%+v", j)
	}
	if refreshed != 1 {
		t.Fatalf("DCL asked %d times for an unknown PAA", refreshed)
	}
	if len(m.Devices()) != 0 || dev.fabrics() != 0 {
		t.Fatal("something was kept")
	}
	// the DCL is not asked again within refreshEvery
	j, _ = m.Commission(CommissionRequest{Payload: dev.manual(t)})
	if j = waitJob(t, m, j.ID); *j.Error != CodeAttestationFailed || refreshed != 1 {
		t.Fatalf("%+v, %d", j, refreshed)
	}
}

// A device already in vclu, put in pairing mode again and paired again: already_commissioned.
func TestPairTwiceAlreadyCommissioned(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	dev := newTestDevice(t, "SN-3")
	m := newManager(t, t.TempDir(), dev, &logBuf{})
	st := pairOK(t, m, dev.manual(t), "Plug", "")
	ctl, _ := m.controller()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	w, err := ctl.OpenCommissioningWindow(ctx, st.NodeID, loomctl.WindowOptions{})
	if err != nil {
		t.Fatal(err)
	}
	j, err := m.Commission(CommissionRequest{Payload: w.ManualCode})
	if err != nil {
		t.Fatal(err)
	}
	if j = waitJob(t, m, j.ID); j.Error == nil || *j.Error != CodeAlreadyCommissioned {
		t.Fatalf("%+v", j)
	}
	if len(m.Devices()) != 1 {
		t.Fatal(m.Devices())
	}
}

// Refusals before anything is sent: a bad code, a second pairing while one runs, the hourly limit.
func TestCommissionRefusals(t *testing.T) {
	m := New(Options{Dir: t.TempDir(), NoDiscovery: true, Logf: (&logBuf{}).logf})
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	if st := m.Status(); st.Running || !st.Ready {
		t.Fatalf("a fresh install cannot pair: %+v", st)
	}
	for _, bad := range []string{"", "1234", "MT:garbage", "3497-0112-333", strings.Repeat("1", 600)} {
		if _, err := m.Commission(CommissionRequest{Payload: bad}); CodeOf(err) != CodeInvalidPayload {
			t.Errorf("%q: %v", bad, err)
		}
	}
	addr := netip.MustParseAddrPort("[fe80::1]:5540")
	for i, bad := range []CommissionRequest{
		{Payload: "34970112332", Passcode: 20202021, Address: addr}, // both
		{Payload: "34970112332", Address: addr},
		{Passcode: 20202021},
		{Address: addr},
		{Passcode: 11111111, Address: addr},
		{Passcode: 1 << 27, Address: addr},
		{Passcode: 20202021, Address: netip.MustParseAddrPort("[fe80::1%eth0]:5540")},
		{Passcode: 20202021, Address: netip.MustParseAddrPort("[::]:5540")},
		{Passcode: 20202021, Address: netip.MustParseAddrPort("[ff02::fb]:5540")},
		{Passcode: 20202021, Address: netip.MustParseAddrPort("192.168.0.5:0")},
	} {
		_, err := m.Commission(bad)
		if CodeOf(err) != CodeInvalidPayload || strings.Contains(err.Error(), "20202021") || strings.Contains(err.Error(), "11111111") {
			t.Errorf("request %d: %v", i, err)
		}
	}
	m.mu.Lock()
	m.running = &Job{ID: "x"}
	m.mu.Unlock()
	if _, err := m.Commission(CommissionRequest{Passcode: 20202021, Address: addr}); CodeOf(err) != CodeBusy {
		t.Fatal(err)
	}
	valid, _ := (&onboarding.Payload{Passcode: 20202021, Discriminator: onboarding.LongDiscriminator(3840)}).ManualCode()
	if _, err := m.Commission(CommissionRequest{Payload: valid}); CodeOf(err) != CodeBusy {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.running = nil
	now := time.Now()
	for range maxPerHour {
		m.starts = append(m.starts, now)
	}
	m.mu.Unlock()
	if _, err := m.Commission(CommissionRequest{Payload: valid}); CodeOf(err) != CodeRateLimited {
		t.Fatal(err)
	}
}

// A link-local address without a zone goes out on the configured interface, else the first LAN
// one with a link-local address; any other address is left as it is.
func TestLinkLocalZone(t *testing.T) {
	ifs := []zoneCandidate{{name: "lo"}, {name: "docker0", linkLocal: true}, {name: "wlan0", usable: true},
		{name: "eth0", usable: true, linkLocal: true}, {name: "eth1", usable: true, linkLocal: true}}
	if z := pickZone(ifs, ""); z != "eth0" {
		t.Fatalf("picked %q", z)
	}
	if z := pickZone(ifs, "eth1"); z != "eth1" {
		t.Fatalf("configured: %q", z)
	}
	if z := pickZone(ifs[:3], ""); z != "" {
		t.Fatalf("no LAN link-local interface: %q", z)
	}
	m := &Manager{}
	for _, s := range []string{"192.168.0.5:5540", "[fd00::5]:5540", "[fe80::5%eth9]:5540"} {
		if got := m.withZone(netip.MustParseAddrPort(s)); got.String() != s {
			t.Errorf("%s became %s", s, got)
		}
	}
	m.opts.Interface = "eth1"
	if got := m.withZone(netip.MustParseAddrPort("[fe80::5]:5540")); got.String() != "[fe80::5%eth1]:5540" {
		t.Fatalf("got %s", got)
	}
}

func TestPayloadForms(t *testing.T) {
	p := onboarding.Payload{Passcode: 20202021, Discriminator: onboarding.LongDiscriminator(3840), VendorID: 0xFFF1,
		ProductID: 0x8000, Capabilities: onboarding.CapOnNetwork, HasCapabilities: true}
	qr, _ := p.QRCode()
	manual, _ := p.ManualCode()
	for _, s := range []string{qr, " " + qr + "\n", manual, manual[:4] + "-" + manual[4:7] + "-" + manual[7:], manual[:4] + " " + manual[4:]} {
		got, err := ParsePayload(s)
		if err != nil || got.Passcode != 20202021 {
			t.Errorf("%q: %v", s, err)
		}
	}
	if _, err := ParsePayload("00000-00000"); err == nil || strings.Contains(err.Error(), "00000") {
		t.Errorf("an invalid code, or its digits in the error: %v", err)
	}
}

func TestFunctionsOf(t *testing.T) {
	got := functionsOf([]endpointInfo{
		{id: 0, types: []uint32{0x16}, servers: []uint32{clusterBasic}},
		{id: 2, types: []uint32{0x0302}, servers: []uint32{clusterTemperature}},
		{id: 1, types: []uint32{0x010A}, servers: []uint32{clusterOnOff, clusterPowerMeas, clusterEnergyMeas}},
		{id: 3, types: []uint32{0x010D}, servers: []uint32{clusterOnOff, clusterLevel, clusterColor}},
		{id: 4, types: []uint32{0x0302}, servers: []uint32{clusterTemperature}},
		{id: 5, types: []uint32{0x000E}, servers: []uint32{clusterOnOff}},
		{id: 6, types: []uint32{0x0015}, servers: []uint32{clusterBoolean}},
		{id: 7, types: []uint32{0x0043}, servers: []uint32{clusterBoolean}}, // a leak sensor: not a contact
	})
	want := "[{ switch 1 false} {dimmer dimmer 3 true} {power power 1 false} {energy energy 1 false} " +
		"{temperature temperature 2 false} {temperature_4 temperature 4 false} {contact contact 6 false}]"
	if fmt.Sprint(got) != want {
		t.Fatalf("%v", got)
	}
	many := make([]endpointInfo, 200)
	for i := range many {
		many[i] = endpointInfo{id: uint16(i + 1), servers: []uint32{clusterOnOff}}
	}
	if n := len(functionsOf(many)); n != maxFunctions {
		t.Fatalf("%d functions", n)
	}
}

func TestSlugAndClean(t *testing.T) {
	for in, want := range map[string]string{"Gniazdko salon": "gniazdko_salon", "Żółć  łąka!": "zolc_laka", "": "device",
		"123": "d_123", "../../etc": "etc", strings.Repeat("a", 100): strings.Repeat("a", 40)} {
		if got := Slug(in); got != want || !ValidID(got) {
			t.Errorf("Slug(%q) = %q", in, got)
		}
	}
	if got := CleanText("  a\u202eb\x00c\n d  "); got != "abc d" {
		t.Errorf("%q", got)
	}
	if got := CleanText(strings.Repeat("ż", 100)); len([]rune(got)) != maxText {
		t.Errorf("%d runes", len([]rune(got)))
	}
	if ValidID("a.b") || ValidID("") || ValidID("A") {
		t.Error("ValidID")
	}
}

func TestConvert(t *testing.T) {
	for _, c := range []struct {
		kind string
		in   float64
		want float64
	}{{KindContact, 1, 0}, {KindContact, 0, 1}, {KindMotion, 3, 1}, {KindTemperature, 2150, 21.5}, {KindPower, 12345, 12.345},
		{KindEnergy, 1234567, 1.235}, {KindIlluminance, 1, 1}, {KindIlluminance, 0, 0}} {
		if got := convert(c.kind, c.in); got != c.want {
			t.Errorf("%s %v: %v", c.kind, c.in, got)
		}
	}
}

// The same device asked again while its pairing runs (a client that retries the same request)
// gets the running job, in either form and however the code is typed; another device is busy.
func TestCommissionAskedAgain(t *testing.T) {
	silent, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.IPv6loopback})
	if err != nil {
		t.Skip("no IPv6 loopback")
	}
	defer func() { _ = silent.Close() }()
	go func() {
		b := make([]byte, 2048)
		for {
			if _, _, err := silent.ReadFrom(b); err != nil {
				return
			}
		}
	}()
	addr := netip.MustParseAddrPort(silent.LocalAddr().String())
	start := func(t *testing.T) (*Manager, *logBuf) {
		logs := &logBuf{}
		m := New(Options{Dir: t.TempDir(), NoDiscovery: true, Listen: netip.MustParseAddrPort("[::1]:0"), Logf: logs.logf,
			Address: func(onboarding.Payload) netip.AddrPort { return addr }})
		if err := m.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Stop)
		return m, logs
	}
	same := func(t *testing.T, m *Manager, reqs ...CommissionRequest) string {
		t.Helper()
		ids := make([]string, len(reqs))
		errs := make([]error, len(reqs))
		var wg sync.WaitGroup
		for i, r := range reqs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				j, err := m.Commission(r)
				ids[i], errs[i] = j.ID, err
			}()
		}
		wg.Wait()
		for i := range reqs {
			if errs[i] != nil || ids[i] != ids[0] {
				t.Fatalf("request %d: %q %v, first %q", i, ids[i], errs[i], ids[0])
			}
		}
		return ids[0]
	}
	other, _ := (&onboarding.Payload{Passcode: 20202022, Discriminator: onboarding.LongDiscriminator(3840)}).ManualCode()

	t.Run("code", func(t *testing.T) {
		m, logs := start(t)
		valid, _ := (&onboarding.Payload{Passcode: 20202021, Discriminator: onboarding.LongDiscriminator(3840)}).ManualCode()
		dashed := valid[:4] + "-" + valid[4:7] + "-" + valid[7:]
		id := same(t, m, CommissionRequest{Payload: valid, By: "a"}, CommissionRequest{Payload: valid, By: "b"},
			CommissionRequest{Payload: " " + dashed + "\n"}, CommissionRequest{Payload: valid, Name: "Inna"})
		if j, ok := m.Job(id); !ok || j.Status != StatePending {
			t.Fatalf("%+v", j)
		}
		for _, r := range []CommissionRequest{{Payload: other}, {Passcode: 20202021, Address: addr}} {
			if _, err := m.Commission(r); CodeOf(err) != CodeBusy {
				t.Fatalf("another device: %v", err)
			}
		}
		m.mu.Lock()
		started, jobs := len(m.starts), len(m.jobs)
		m.mu.Unlock()
		if started != 1 || jobs != 1 || strings.Count(logs.String(), "started by") != 1 {
			t.Fatalf("%d started, %d jobs, logs:\n%s", started, jobs, logs)
		}
		if strings.Contains(logs.String(), valid) || strings.Contains(logs.String(), "20202021") {
			t.Fatal("the code in the log")
		}
		if j, _ := m.Job(id); j.Status != StatePending {
			t.Fatalf("ended meanwhile: %+v", j)
		}
	})
	t.Run("passcode", func(t *testing.T) {
		m, _ := start(t)
		port := netip.AddrPortFrom(addr.Addr(), addr.Port()+1)
		id := same(t, m, CommissionRequest{Passcode: 20202021, Address: addr}, CommissionRequest{Passcode: 20202021, Address: addr, VendorID: 5264})
		for _, r := range []CommissionRequest{{Passcode: 20202022, Address: addr}, {Passcode: 20202021, Address: port},
			{Passcode: 20202021, Address: netip.MustParseAddrPort("[fd00::5]:5540")}, {Payload: other}} {
			if _, err := m.Commission(r); CodeOf(err) != CodeBusy {
				t.Fatalf("another device %v: %v", r.Address, err)
			}
		}
		if j, _ := m.Job(id); j.Status != StatePending {
			t.Fatalf("ended meanwhile: %+v", j)
		}
	})
}

// Concurrent requests for one device make one pairing; once it ended, the next starts a new one.
func TestCommissionAskedAgainOnDevice(t *testing.T) {
	if testing.Short() {
		t.Skip("commissions over loopback")
	}
	dev := newTestDevice(t, "SN-4")
	logs := &logBuf{}
	m := newManager(t, t.TempDir(), dev, logs)
	code := dev.manual(t)
	ids := make(chan string, 4)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j, err := m.Commission(CommissionRequest{Payload: code, Name: "Plug"})
			if err != nil {
				t.Error(err)
			}
			ids <- j.ID
		}()
	}
	wg.Wait()
	close(ids)
	first := <-ids
	for id := range ids {
		if id != first {
			t.Fatalf("jobs %s and %s", first, id)
		}
	}
	if j := waitJob(t, m, first); j.Status != StateCommissioned {
		t.Fatalf("%+v", j)
	}
	if n := strings.Count(logs.String(), "started by"); n != 1 || len(m.Devices()) != 1 || dev.fabrics() != 1 {
		t.Fatalf("%d pairings, %d devices, %d fabrics", n, len(m.Devices()), dev.fabrics())
	}
	j, err := m.Commission(CommissionRequest{Payload: code})
	if err != nil || j.ID == first {
		t.Fatalf("after the end: %+v %v", j, err)
	}
}
