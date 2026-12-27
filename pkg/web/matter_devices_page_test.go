package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	mc "github.com/Domktorymysli/vclu/pkg/matter/controller"
)

const (
	evilScript = `<script>alert(1)</script>`
	evilAttr   = `"><img src=x onerror=1>`
)

// evilMatterCtl is a controller whose device sends markup in every text it has.
type evilMatterCtl struct{}

func (evilMatterCtl) Status() mc.Status {
	return mc.Status{Running: true, Ready: true, Devices: 1, Online: 1, TestDevices: true, PAAs: 74, PAASnapshot: "2026-12-01"}
}
func (evilMatterCtl) Devices() []mc.DeviceStatus {
	w := 12.5
	return []mc.DeviceStatus{{Device: mc.Device{ID: "gniazdko", Name: "Gniazdko " + evilScript, Area: "Salon " + evilAttr,
		VendorName: "Vendor " + evilScript, ProductName: "Plug " + evilAttr, SerialNumber: "SN" + evilScript,
		Functions: []mc.Function{{Kind: mc.KindSwitch, Endpoint: 1}, {Key: "power", Kind: mc.KindPower, Endpoint: 1}},
		Added:     time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)},
		Online: true, Fabrics: 2, Values: map[string]*float64{"": nil, "power": &w}, WebURL: "http://192.168.0.102/"}}
}
func (evilMatterCtl) Commission(mc.CommissionRequest) (mc.Job, error) { return mc.Job{}, nil }
func (evilMatterCtl) Job(string) (mc.Job, bool)                       { return mc.Job{}, false }
func (evilMatterCtl) Update(string, string, string) (mc.DeviceStatus, error) {
	return mc.DeviceStatus{}, mc.ErrUnknownDevice
}
func (evilMatterCtl) Remove(context.Context, string, bool) error { return mc.ErrUnknownDevice }
func (evilMatterCtl) Stop()                                      {}

func TestMatterDevicesPage(t *testing.T) {
	e := newHistoryEnv(t)
	e.s.SetMatterController(evilMatterCtl{})

	w := e.do(t, "GET", "/matter?tab=devices&lang=pl", "", "session")
	if w.Code != 200 {
		t.Fatalf("GET /matter?tab=devices: %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"Kontroler Matter", `id="mtdAdd"`, `id="mtdPayload"`, `autocomplete="off"`, `spellcheck="false"`,
		`id="mtdTestDevices"`, "2026-12-01", "matter.gniazdko", `src="/static/js/matter-devices.js`,
		`href="/matter" class="nav-item nav-sub-item active"`,
		`id="tab-devices" data-bs-toggle="tab"`, `id="pane-devices" role="tabpanel"`, `class="tab-pane fade show active" id="pane-devices"`,
		`href="http://192.168.0.102/" target="_blank" rel="noopener noreferrer"`,
		"Gniazdko &lt;script&gt;alert(1)&lt;/script&gt;", "Salon &#34;&gt;&lt;img src=x onerror=1&gt;",
		"Vendor &lt;script&gt;", "Plug &#34;&gt;&lt;img"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, raw := range []string{evilScript, evilAttr, "<img src=x", `href="/matter/devices"`} {
		if strings.Contains(body, raw) {
			t.Errorf("page has %q", raw)
		}
	}

	// the bridge tab
	body = e.do(t, "GET", "/matter?tab=bridge&lang=en", "", "session").Body.String()
	if !strings.Contains(body, `class="tab-pane fade show active" id="pane-bridge"`) || strings.Contains(body, `class="tab-pane fade show active" id="pane-devices"`) ||
		!strings.Contains(body, `href="?tab=bridge&amp;lang=pl"`) {
		t.Error("?tab=bridge does not open the bridge tab")
	}

	// without a session the list is read-only
	w = e.do(t, "GET", "/matter?lang=en", "", "apikey")
	if w.Code != 200 {
		t.Fatalf("GET /matter with the API key: %d", w.Code)
	}
	body = w.Body.String()
	for _, gone := range []string{`id="mtdAdd"`, `id="mtdPayload"`, `id="mtdEditModal"`, `data-session="1"`} {
		if strings.Contains(body, gone) {
			t.Errorf("page without a session has %q", gone)
		}
	}
	if !strings.Contains(body, `id="mtdSessionHint"`) || !strings.Contains(body, "Plug &#34;&gt;&lt;img") {
		t.Error("page without a session lacks the hint or the list")
	}
}

// The old address of the devices page leads to its tab.
func TestMatterDevicesRedirect(t *testing.T) {
	e := newHistoryEnv(t)
	for path, to := range map[string]string{
		"/matter/devices":           "/matter?tab=devices",
		"/matter/devices?lang=en":   "/matter?tab=devices&lang=en",
		"/matter/devices?lang=evil": "/matter?tab=devices",
	} {
		w := e.do(t, "GET", path, "", "session")
		if w.Code != http.StatusFound || w.Header().Get("Location") != to {
			t.Errorf("GET %s: %d %q", path, w.Code, w.Header().Get("Location"))
		}
	}
}

// The code button's Lua snippet: plain text from the device's objects, only for a known device
// and a logged-in panel.
func TestMatterDeviceLua(t *testing.T) {
	e := newHistoryEnv(t)
	if w := e.do(t, "GET", "/matter/devices/gniazdko/lua", "", "session"); w.Code != http.StatusNotFound {
		t.Errorf("without a controller: %d", w.Code)
	}
	e.s.SetMatterController(evilMatterCtl{})
	w := e.do(t, "GET", "/matter/devices/gniazdko/lua", "", "session")
	body := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(body, `Matter.device("gniazdko.power")`) || !strings.Contains(body, `Dashboard.new("matter_gniazdko")`) {
		t.Fatalf("snippet: %d %v\n%s", w.Code, w.Header(), body)
	}
	if w := e.do(t, "GET", "/matter/devices/nie_ma/lua", "", "session"); w.Code != http.StatusNotFound {
		t.Errorf("unknown device: %d", w.Code)
	}
	if w := e.do(t, "GET", "/matter/devices/gniazdko/lua", "", ""); w.Code == 200 {
		t.Errorf("without a login: %d", w.Code)
	}
	page := e.do(t, "GET", "/matter?lang=pl", "", "apikey").Body.String()
	if !strings.Contains(page, `id="mtdCodeModal"`) || !strings.Contains(page, `id="mtdCodeCopy"`) {
		t.Error("the page lacks the code modal (also without a session)")
	}
}

// Without a controller the page still renders, with nothing to pair.
func TestMatterDevicesPageWithoutController(t *testing.T) {
	e := newHistoryEnv(t)
	w := e.do(t, "GET", "/matter?lang=en", "", "session")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "No devices yet.") || !strings.Contains(w.Body.String(), `id="mtdPair" disabled`) {
		t.Errorf("GET /matter without a controller: %d", w.Code)
	}
}

const matterDevicesJS = "../../web/static/js/matter-devices.js"

// Every text the script shows is in both languages, one for each error code; no markup from data.
func TestMatterDevicesTexts(t *testing.T) {
	en, pl := map[string]string{}, map[string]string{}
	localeShape("matter_devices", sectionOf(t, "en", "matter_devices"), en)
	localeShape("matter_devices", sectionOf(t, "pl", "matter_devices"), pl)
	if len(en) < 50 {
		t.Fatalf("only %d keys in matter_devices", len(en))
	}
	for k := range en {
		if _, ok := pl[k]; !ok {
			t.Errorf("%s is in en.json only", k)
		}
	}
	for k := range pl {
		if _, ok := en[k]; !ok {
			t.Errorf("%s is in pl.json only", k)
		}
	}
	for _, code := range mc.Codes {
		for _, k := range []string{"err_", "advice_"} {
			if _, ok := en["matter_devices."+k+code]; !ok {
				t.Errorf("no text for matter_devices.%s%s", k, code)
			}
		}
	}

	b, err := os.ReadFile(matterDevicesJS)
	if err != nil {
		t.Fatal(err)
	}
	src := jsComment.ReplaceAllString(string(b), "")
	for _, m := range regexp.MustCompile(`\btr\('([a-z_]+)'\)`).FindAllStringSubmatch(src, -1) {
		if _, ok := en["matter_devices."+m[1]]; !ok {
			t.Errorf("matter-devices.js reads %s, not in matter_devices", m[1])
		}
	}
	for _, code := range mc.Codes {
		if !strings.Contains(src, "'"+code+"'") {
			t.Errorf("matter-devices.js does not know the code %s", code)
		}
	}
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "localStorage", "sessionStorage", "history.pushState", "onclick"} {
		if strings.Contains(src, bad) {
			t.Errorf("matter-devices.js uses %s", bad)
		}
	}
	if m := regexp.MustCompile(`[ąćęłńóśźżĄĆĘŁŃÓŚŹŻ]`).FindString(src); m != "" {
		t.Errorf("matter-devices.js has Polish text: move it to web/locales")
	}

	if node, err := exec.LookPath("node"); err == nil {
		if out, err := exec.Command(node, "--check", matterDevicesJS).CombinedOutput(); err != nil {
			t.Errorf("node --check: %v\n%s", err, out)
		}
	}
}

func sectionOf(t *testing.T, lang, name string) map[string]interface{} {
	t.Helper()
	b, err := os.ReadFile("../../web/locales/" + lang + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]interface{}
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	sec, ok := all[name].(map[string]interface{})
	if !ok {
		t.Fatalf("%s.json has no %s section", lang, name)
	}
	return sec
}
