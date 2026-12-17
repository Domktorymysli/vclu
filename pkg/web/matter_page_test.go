package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/matter"
	"github.com/Domktorymysli/vclu/pkg/stats"
)

// fakeMatter stands in for pkg/matter's Server on the Matter page.
type fakeMatter struct {
	cfg      config.VCLUMatterConfig
	running  bool
	windows  int
	removed  []uint8
	excluded map[string]bool
	keptOff  bool
	unpaired bool // no ecosystem left, the window closed
	syncs    atomic.Int32
}

func (f *fakeMatter) Config() config.VCLUMatterConfig { return f.cfg }
func (f *fakeMatter) Status() matter.Status {
	st := matter.Status{Enabled: f.cfg.Enabled, Running: f.running, Name: f.cfg.Name, Port: f.cfg.Port, Devices: 2, Fabrics: 1, WindowOpen: true,
		KeptOff: f.keptOff, Sessions: 2, Commands: 17, Failures: 3}
	if f.unpaired {
		st.Fabrics, st.WindowOpen = 0, false
	}
	return st
}
func (f *fakeMatter) Pairing() (matter.Pairing, error) {
	if !f.running {
		return matter.Pairing{}, matter.ErrNotRunning
	}
	if f.unpaired {
		return matter.Pairing{QR: "MT:Y.K90AFN00KA0648G00", Manual: "34970112332"}, nil
	}
	return matter.Pairing{QR: "MT:Y.K90AFN00KA0648G00", Manual: "34970112332", WindowOpen: true,
		WindowEnds: time.Now().Add(10 * time.Minute)}, nil
}
func (f *fakeMatter) OpenWindow() error {
	if !f.running {
		return matter.ErrNotRunning
	}
	f.windows++
	return nil
}
func (f *fakeMatter) Fabrics() ([]matter.Fabric, error) {
	if f.unpaired {
		return nil, nil
	}
	return []matter.Fabric{{Index: 1, Name: "Home Assistant", VendorID: 0x134B, Added: time.Date(2026, 12, 14, 21, 5, 0, 0, time.Local)}}, nil
}
func (f *fakeMatter) RemoveFabric(i uint8) error {
	if i != 1 {
		return errors.New("no paired ecosystem")
	}
	f.removed = append(f.removed, i)
	return nil
}
func (f *fakeMatter) Devices() ([]matter.Device, error) {
	v, t := 0.6, 21.4
	return []matter.Device{
		{Path: "CLU212345678.DIM0001", Name: "Salon Sufit", Type: "light", MatterType: "dimmable_light", Endpoint: 3, Value: &v, Reachable: true},
		{Path: "CLU212345678.ANA0002", Name: "Sypialnia", Type: "temperature", MatterType: "temperature", Endpoint: 6, Value: &t, Reachable: true},
		{Path: "CLU212345678.DOU0007", Name: "Taras", Type: "switch", MatterType: "plug", Excluded: true},
		{Path: "CLU212345678.ROL0001", Name: "Roleta", Type: "cover"},
		{Path: "CLU212345678.DOU0008", Name: "Brama", Type: "switch", MatterType: "plug", Hidden: true},
		{Path: "CLU212345678.DOU0009", Name: "Furtka", Type: "switch", MatterType: "plug", Endpoint: 9, Reachable: true,
			Readonly: true, ReadonlyBy: "profile"},
	}, nil
}
func (f *fakeMatter) Configure(enabled bool, name string, port int) error {
	f.cfg.Enabled, f.cfg.Name, f.cfg.Port = enabled, name, port
	f.running = enabled
	return nil
}
func (f *fakeMatter) Sync() error { f.syncs.Add(1); return nil }
func (f *fakeMatter) SetExcluded(path string, excluded bool) error {
	if f.excluded == nil {
		f.excluded = map[string]bool{}
	}
	f.excluded[path] = excluded
	return nil
}

func TestMatterPage(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatter{cfg: config.VCLUMatterConfig{Enabled: true, Name: "vclu", Port: 5540}, running: true}
	e.s.SetMatterServer(f)
	body := e.do(t, "GET", "/matter?lang=pl", "", "session").Body.String()
	for _, want := range []string{"Mostek Matter", `id="matterQR"`, "data:image/png;base64,", "34970112332", "Home Assistant",
		"14.12.2026 21:05", "0x134B", `data-path="CLU212345678.DOU0007"`, "wykluczone z Matter", "Światło ściemniane",
		"włączone · 60%", "21.4 °C", "brak urządzenia Matter", `src="/static/js/matter.js`, `href="/matter"`,
		"ukryte przez profil dostępu Matter", "Furtka <span class=\"lvl lvl-r\" title=\"tylko odczyt: profil dostępu Matter\">R</span>"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// the code is for the page only, never in the status the API key gets
	w := e.do(t, "GET", "/api/matter/status", "", "apikey")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "34970112332") || strings.Contains(w.Body.String(), "MT:") {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}

	// pairing actions need a person in the panel
	if w := e.do(t, "POST", "/api/matter/window", "", "apikey"); w.Code != http.StatusForbidden {
		t.Errorf("window with the API key: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/matter/fabrics/1/remove", "", "apikey"); w.Code != http.StatusForbidden {
		t.Errorf("remove with the API key: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/matter/window", "", "session"); w.Code != http.StatusOK || f.windows != 1 {
		t.Errorf("window: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "POST", "/api/matter/fabrics/1/remove", "", "session"); w.Code != http.StatusOK || len(f.removed) != 1 {
		t.Errorf("remove: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "POST", "/api/matter/fabrics/7/remove", "", "session"); w.Code != http.StatusBadRequest {
		t.Errorf("remove a missing one: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/matter/fabrics/x/remove", "", "session"); w.Code != http.StatusBadRequest {
		t.Errorf("remove x: %d", w.Code)
	}

	if w := e.do(t, "POST", "/api/matter/exclude", `{"path":"CLU212345678.DIM0001","excluded":true}`, "session"); w.Code != http.StatusOK ||
		!f.excluded["CLU212345678.DIM0001"] {
		t.Errorf("exclude: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "POST", "/api/matter/exclude", `{"excluded":true}`, "session"); w.Code != http.StatusBadRequest {
		t.Errorf("exclude without a path: %d", w.Code)
	}

	if w := e.do(t, "POST", "/api/matter/save", `{"enabled":false,"name":"Dom","port":5541}`, "session"); w.Code != http.StatusOK ||
		f.cfg.Enabled || f.cfg.Name != "Dom" || f.cfg.Port != 5541 {
		t.Errorf("save: %d %s %+v", w.Code, w.Body, f.cfg)
	}
	if w := e.do(t, "POST", "/api/matter/save", `{"enabled":true,"port":80}`, "session"); w.Code != http.StatusBadRequest {
		t.Errorf("port 80: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/matter/window", "", "session"); w.Code != http.StatusConflict {
		t.Errorf("window while off: %d", w.Code)
	}

	// off: no code, a hint to turn it on
	body = e.do(t, "GET", "/matter?lang=en", "", "session").Body.String()
	if strings.Contains(body, "matterQR") || !strings.Contains(body, "Turn the bridge on to pair it.") {
		t.Error("the page while off shows a code or no hint")
	}
	if strings.Contains(body, "matterKeptOff") {
		t.Error("the code hint without code asking")
	}
	f.keptOff = true
	if body = e.do(t, "GET", "/matter?lang=en", "", "session").Body.String(); !strings.Contains(body, `id="matterKeptOff"`) ||
		!strings.Contains(body, "stays off because it was switched off here") {
		t.Error("no hint that code asks for the bridge the panel keeps off")
	}
}

// After the last ecosystem is removed the window stays closed: the page offers to open it.
func TestMatterPageAfterLastEcosystem(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatter{cfg: config.VCLUMatterConfig{Enabled: true, Name: "vclu", Port: 5540}, running: true, unpaired: true}
	e.s.SetMatterServer(f)
	body := e.do(t, "GET", "/matter?lang=en", "", "session").Body.String()
	for _, want := range []string{`id="matterWindow"`, "pairing off", "Nothing paired yet.", `id="matterQR"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if w := e.do(t, "POST", "/api/matter/window", "", "session"); w.Code != http.StatusOK || f.windows != 1 {
		t.Errorf("window: %d %s", w.Code, w.Body)
	}
}

// An access change on the access page reaches the Matter bridge, and the page has its column.
func TestAccessChangeSyncsMatter(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatter{cfg: config.VCLUMatterConfig{Enabled: true}, running: true}
	e.s.SetMatterServer(f)
	w := e.do(t, "POST", "/api/access", `{"path":"CLU212345678.DOU0001","integration":"matter","access":"readonly"}`, "session")
	if w.Code != http.StatusOK {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	if got := e.s.GetAccessManager().GetAccess(accesscontrol.IntegrationMatter, "CLU212345678.DOU0001"); got != accesscontrol.AccessReadonly {
		t.Fatalf("stored %q", got)
	}
	deadline := time.Now().Add(10 * time.Second)
	for f.syncs.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the bridge was not synced after the access change")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if body := e.do(t, "GET", "/access?lang=en", "", "session").Body.String(); !strings.Contains(body, `data-integrations="mqtt,homekit,matter,cloud,automations"`) {
		t.Error("the access page has no Matter column")
	}
}

// Without the bridge connected the page still renders and the API says so.
func TestMatterPageWithoutBridge(t *testing.T) {
	e := newHistoryEnv(t)
	if w := e.do(t, "GET", "/matter", "", "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "5540") {
		t.Fatalf("page: %d", w.Code)
	}
	if w := e.do(t, "GET", "/api/matter/status", "", "session"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status: %d", w.Code)
	}
}

// /api/stats has the Matter section and /metrics its gauges and counters; the stats page has the card.
func TestMatterInStats(t *testing.T) {
	e := newHistoryEnv(t)
	e.s.SetMetrics(stats.NewAppMetrics())
	w := e.do(t, "GET", "/api/stats", "", "apikey")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"matter":{"running":false,"devices":0,"fabrics":0,"sessions":0,"commands":0,"failures":0}`) {
		t.Fatalf("without the bridge: %d %s", w.Code, w.Body)
	}
	if e.s.matterPrometheus() != "" {
		t.Error("Prometheus without the bridge")
	}

	f := &fakeMatter{cfg: config.VCLUMatterConfig{Enabled: true, Name: "vclu", Port: 5540}, running: true}
	e.s.SetMatterServer(f)
	var got struct {
		Matter stats.MatterSnapshot `json:"matter"`
	}
	w = e.do(t, "GET", "/api/stats", "", "apikey")
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("stats: %d %v", w.Code, err)
	}
	if want := (stats.MatterSnapshot{Running: true, Devices: 2, Fabrics: 1, Sessions: 2, Commands: 17, Failures: 3}); got.Matter != want {
		t.Errorf("matter section %+v, want %+v", got.Matter, want)
	}
	if strings.Contains(w.Body.String(), "34970112332") || strings.Contains(w.Body.String(), "MT:") {
		t.Error("the stats carry a pairing code")
	}

	body := e.do(t, "GET", "/metrics", "", "apikey").Body.String()
	for _, want := range []string{"vclu_matter_running 1\n", "vclu_matter_devices 2\n", "vclu_matter_fabrics 1\n",
		"vclu_matter_sessions 2\n", "# TYPE vclu_matter_commands_total counter\nvclu_matter_commands_total 17\n",
		"vclu_matter_failures_total 3\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics lacks %q", want)
		}
	}

	page := e.do(t, "GET", "/stats", "", "session").Body.String()
	for _, want := range []string{`id="matter"`, `href="/matter"`, "bi-diagram-3", `id="mtStatus"`, `id="mtSessions"`, `id="mtFailures"`} {
		if !strings.Contains(page, want) {
			t.Errorf("stats page lacks %q", want)
		}
	}
}

// The API key gets neither the pairing code on the page nor the switches that open the window
// or change what is on the bridge: those need a person in the panel.
func TestMatterAPIKeyNoPairing(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatter{cfg: config.VCLUMatterConfig{Enabled: false, Name: "vclu", Port: 5540}, running: true}
	e.s.SetMatterServer(f)
	w := e.do(t, "GET", "/matter?lang=en", "", "apikey")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "34970112332") || strings.Contains(w.Body.String(), "matterQR") {
		t.Errorf("GET /matter with the API key (%d) carries the pairing code", w.Code)
	}
	if !strings.Contains(w.Body.String(), "shown only to a person logged in") {
		t.Error("the page with the API key does not say why there is no code")
	}
	if body := e.do(t, "GET", "/matter?lang=en", "", "session").Body.String(); !strings.Contains(body, "34970112332") {
		t.Error("the page in a session lacks the code")
	}
	if w := e.do(t, "POST", "/api/matter/save", `{"enabled":true,"name":"Dom","port":5540}`, "apikey"); w.Code != http.StatusForbidden ||
		f.cfg.Enabled || f.cfg.Name != "vclu" {
		t.Errorf("save with the API key: %d %+v", w.Code, f.cfg)
	}
	if w := e.do(t, "POST", "/api/matter/exclude", `{"path":"CLU212345678.DIM0001","excluded":true}`, "apikey"); w.Code != http.StatusForbidden ||
		f.excluded["CLU212345678.DIM0001"] {
		t.Errorf("exclude with the API key: %d", w.Code)
	}
	if w := e.do(t, "GET", "/api/matter/status", "", "apikey"); w.Code != http.StatusOK {
		t.Errorf("status with the API key: %d", w.Code)
	}
}
