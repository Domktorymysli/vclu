package web

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/matter"
)

// fakeMatter stands in for pkg/matter's Server on the Matter page.
type fakeMatter struct {
	cfg      config.VCLUMatterConfig
	running  bool
	windows  int
	removed  []uint8
	excluded map[string]bool
}

func (f *fakeMatter) Config() config.VCLUMatterConfig { return f.cfg }
func (f *fakeMatter) Status() matter.Status {
	return matter.Status{Enabled: f.cfg.Enabled, Running: f.running, Name: f.cfg.Name, Port: f.cfg.Port, Devices: 2, Fabrics: 1, WindowOpen: true}
}
func (f *fakeMatter) Pairing() (matter.Pairing, error) {
	if !f.running {
		return matter.Pairing{}, matter.ErrNotRunning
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
	}, nil
}
func (f *fakeMatter) Configure(enabled bool, name string, port int) error {
	f.cfg.Enabled, f.cfg.Name, f.cfg.Port = enabled, name, port
	f.running = enabled
	return nil
}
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
		"włączone · 60%", "21.4 °C", "brak urządzenia Matter", `src="/static/js/matter.js`, `href="/matter"`} {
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
