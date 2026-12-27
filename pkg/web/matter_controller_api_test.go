package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
	mc "github.com/Domktorymysli/vclu/pkg/matter/controller"
)

// fakeMatterCtl stands in for pkg/matter/controller's Manager.
type fakeMatterCtl struct {
	mu       sync.Mutex
	payloads []string
	removed  []string
	renamed  []string
	refuse   error
	reqs     []mc.CommissionRequest
	budget   time.Duration // the time Remove was given
	hold     chan struct{} // Remove of a known device waits for it to close
	stopped  bool
	removes  int // Remove calls for a known device
}

func (f *fakeMatterCtl) Status() mc.Status {
	return mc.Status{Running: true, Devices: 1, Online: 1, PAAs: 74}
}
func (f *fakeMatterCtl) Devices() []mc.DeviceStatus {
	return []mc.DeviceStatus{{Device: mc.Device{ID: "gniazdko", Name: "Gniazdko", Area: "Salon",
		Functions: []mc.Function{{Kind: mc.KindSwitch, Endpoint: 1}}}, Online: true, WebURL: "http://192.168.0.102/"}}
}
func (f *fakeMatterCtl) Commission(req mc.CommissionRequest) (mc.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != nil {
		return mc.Job{}, f.refuse
	}
	f.payloads = append(f.payloads, req.Payload+"|"+req.Name+"|"+req.Area+"|"+req.By)
	f.reqs = append(f.reqs, req)
	return mc.Job{ID: "job1", Status: mc.StatePending, Started: time.Now()}, nil
}
func (f *fakeMatterCtl) Job(id string) (mc.Job, bool) {
	if id != "job1" {
		return mc.Job{}, false
	}
	code := mc.CodeAttestationFailed
	return mc.Job{ID: id, Status: mc.StateFailed, Error: &code}, true
}
func (f *fakeMatterCtl) Update(id, name, area string) (mc.DeviceStatus, error) {
	if id != "gniazdko" {
		return mc.DeviceStatus{}, mc.ErrUnknownDevice
	}
	f.mu.Lock()
	f.renamed = append(f.renamed, name+"/"+area)
	f.mu.Unlock()
	return f.Devices()[0], nil
}
func (f *fakeMatterCtl) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
}
func (f *fakeMatterCtl) Remove(ctx context.Context, id string, force bool) error {
	if dl, ok := ctx.Deadline(); ok {
		f.mu.Lock()
		f.budget = time.Until(dl)
		f.mu.Unlock()
	}
	if id != "gniazdko" {
		return mc.ErrUnknownDevice
	}
	f.mu.Lock()
	f.removes++
	hold := f.hold
	f.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return &mc.Error{Code: mc.CodeUnreachable, Err: ctx.Err()}
		}
	}
	if !force {
		return &mc.Error{Code: mc.CodeUnreachable, Err: errors.New("no answer")}
	}
	f.mu.Lock()
	f.removed = append(f.removed, id)
	f.mu.Unlock()
	return nil
}

func (f *fakeMatterCtl) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.payloads) + len(f.removed) + len(f.renamed)
}

const pairBody = `{"payload":"34970112332","name":"Gniazdko","area":"Salon"}`

// passcodeBody is the other form: a passcode and the address where the device waits.
const passcodeBody = `{"passcode":20202021,"address":"fe80::1c2:3ff:fe04:506","name":"Gniazdko","area":"Salon"}`

// On the panel: the API key reads, only a person in a session pairs, renames and removes.
func TestMatterCtlPanelAPI(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatterCtl{}
	e.s.SetMatterController(f)
	if w := e.do(t, "GET", "/api/matter/controller/devices", "", "apikey"); w.Code != http.StatusOK || (!strings.Contains(w.Body.String(), `"gniazdko"`) ||
		!strings.Contains(w.Body.String(), `"webUrl":"http://192.168.0.102/"`)) {
		t.Fatalf("devices with the API key: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "GET", "/api/matter/controller", "", "apikey"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"commission":false`) ||
		!strings.Contains(w.Body.String(), `"attestation_failed"`) {
		t.Fatalf("info with the API key: %d %s", w.Code, w.Body)
	}
	for _, r := range [][2]string{{"POST", "/api/matter/controller/commission"}, {"PATCH", "/api/matter/controller/devices/gniazdko"},
		{"DELETE", "/api/matter/controller/devices/gniazdko?force=1"}, {"GET", "/api/matter/controller/commission/job1"}} {
		if w := e.do(t, r[0], r[1], pairBody, "apikey"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not_admin") {
			t.Errorf("%s %s with the API key: %d %s", r[0], r[1], w.Code, w.Body)
		}
	}
	if f.calls() != 0 {
		t.Fatal("the API key changed something")
	}
	if w := e.do(t, "GET", "/api/matter/controller", "", "session"); !strings.Contains(w.Body.String(), `"commission":true`) {
		t.Fatalf("info in a session: %s", w.Body)
	}
	w := e.do(t, "POST", "/api/matter/controller/commission", pairBody, "session")
	if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"id":"job1"`) || !strings.Contains(w.Body.String(), `"status":"pending"`) {
		t.Fatalf("commission: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "34970112332") {
		t.Fatal("the answer repeats the code")
	}
	if got := f.payloads[0]; got != "34970112332|Gniazdko|Salon|panel" {
		t.Fatalf("asked %q", got)
	}
	if w := e.do(t, "GET", "/api/matter/controller/commission/job1", "", "session"); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"error":"attestation_failed"`) {
		t.Fatalf("job: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "GET", "/api/matter/controller/commission/nope", "", "session"); w.Code != http.StatusNotFound {
		t.Fatalf("unknown job: %d", w.Code)
	}
	if w := e.do(t, "PATCH", "/api/matter/controller/devices/gniazdko", `{"name":"Lampa","area":"Biuro"}`, "session"); w.Code != http.StatusOK || f.renamed[0] != "Lampa/Biuro" {
		t.Fatalf("rename: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "PATCH", "/api/matter/controller/devices/gniazdko", `{"name":`, "session"); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), `"code":"invalid_request"`) {
		t.Fatalf("rename with a broken body: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "DELETE", "/api/matter/controller/devices/gniazdko", "", "session"); w.Code != http.StatusServiceUnavailable ||
		!strings.Contains(w.Body.String(), `"code":"unreachable"`) {
		t.Fatalf("remove of a device that does not answer: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "DELETE", "/api/matter/controller/devices/gniazdko?force=1", "", "session"); w.Code != http.StatusOK || len(f.removed) != 1 {
		t.Fatalf("force remove: %d %s", w.Code, w.Body)
	}
	for code, status := range map[string]int{mc.CodeBusy: http.StatusConflict, mc.CodeRateLimited: http.StatusTooManyRequests,
		mc.CodeInvalidPayload: http.StatusBadRequest} {
		f.refuse = &mc.Error{Code: code}
		if w := e.do(t, "POST", "/api/matter/controller/commission", pairBody, "session"); w.Code != status || !strings.Contains(w.Body.String(), `"code":"`+code+`"`) {
			t.Errorf("%s: %d %s", code, w.Code, w.Body)
		}
	}
}

// Through the tunnel and on the LAN listener only the home's owner and admins, as the house's
// own members list names them, pair and remove; the cloud's role header alone is not enough,
// nor is a member, a client of the device API or anyone before a list came.
func TestMatterCtlRemoteAPI(t *testing.T) {
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine, calendarLimiter: newCalendarLimiter()}
	gin.SetMode(gin.TestMode)
	f := &fakeMatterCtl{}
	s.SetMatterController(f)
	tunnel, lanApp := s.TunnelHandler(), s.LocalHandler()
	const path = "/api/matter/controller/commission"

	// no local access, then no members list yet: nobody, whatever the header says
	if r := do(tunnel, http.MethodPost, path, "owner", pairBody); r.code != http.StatusForbidden {
		t.Fatalf("without local access: %d %s", r.code, r.raw)
	}
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	if r := do(tunnel, http.MethodPost, path, "owner", pairBody); r.code != http.StatusForbidden {
		t.Fatalf("before a members list: %d %s", r.code, r.raw)
	}
	if r := do(tunnel, http.MethodGet, "/api/matter/controller", "owner", ""); r.code != http.StatusNotFound {
		t.Fatalf("info before a members list: %d", r.code)
	}
	if r := do(tunnel, http.MethodPost, path, "", pairBody); r.code != http.StatusNotFound {
		t.Fatalf("without the cloud's headers: %d", r.code)
	}

	// a member, though the header says owner
	s.local.SetMembers(members(1, "member", install12))
	if r := do(tunnel, http.MethodPost, path, "owner", pairBody); r.code != http.StatusForbidden || r.body["code"] != "not_admin" {
		t.Fatalf("a member: %d %s", r.code, r.raw)
	}
	for _, p := range []string{"/api/matter/controller/devices", "/api/matter/controller/areas"} {
		if r := do(tunnel, http.MethodGet, p, "owner", ""); r.code != http.StatusForbidden {
			t.Errorf("%s for a member: %d", p, r.code)
		}
	}
	if r := do(tunnel, http.MethodGet, "/api/matter/controller", "member", ""); r.code != http.StatusOK || r.body["commission"] != false {
		t.Fatalf("info for a member: %d %s", r.code, r.raw)
	}
	if f.calls() != 0 {
		t.Fatal("a member paired")
	}

	// an admin
	s.local.SetMembers(members(2, "admin", install12))
	r := do(tunnel, http.MethodPost, path, "admin", pairBody)
	if r.code != http.StatusAccepted || r.body["id"] != "job1" {
		t.Fatalf("an admin: %d %s", r.code, r.raw)
	}
	if got := f.payloads[0]; got != "34970112332|Gniazdko|Salon|cloud:12" {
		t.Fatalf("asked %q", got)
	}
	if r := do(tunnel, http.MethodGet, "/api/matter/controller", "admin", ""); r.body["commission"] != true {
		t.Fatalf("info for an admin: %s", r.raw)
	}
	if r := do(tunnel, http.MethodGet, "/api/matter/controller/devices", "admin", ""); r.code != http.StatusOK || !strings.Contains(r.raw, "gniazdko") {
		t.Fatalf("devices for an admin: %d %s", r.code, r.raw)
	}
	if r := do(tunnel, http.MethodDelete, "/api/matter/controller/devices/gniazdko?force=1", "admin", ""); r.code != http.StatusOK {
		t.Fatalf("remove for an admin: %d %s", r.code, r.raw)
	}

	// the LAN listener: the role of the token's person; ping says whether they may pair
	g, err := s.local.Issue("cloud:12", install12)
	if err != nil {
		t.Fatal(err)
	}
	lan := func(method, p, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, p, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+g.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(proto.HeaderActor, "cloud:99") // believed only through the tunnel
		req.Header.Set(proto.HeaderRole, "owner")
		w := httptest.NewRecorder()
		lanApp.ServeHTTP(w, req)
		return w
	}
	caps := func() []string {
		var out struct{ Caps []string }
		w := lan(http.MethodGet, "/api/local/ping", "")
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Caps
	}
	if !slices.Contains(caps(), CapMatterCommission) {
		t.Fatalf("ping for an admin: %v", caps())
	}
	if w := lan(http.MethodPost, path, pairBody); w.Code != http.StatusAccepted {
		t.Fatalf("LAN admin: %d %s", w.Code, w.Body)
	}
	s.local.SetMembers(members(3, "member", install12))
	if slices.Contains(caps(), CapMatterCommission) {
		t.Fatalf("ping for a member: %v", caps())
	}
	if w := lan(http.MethodPost, path, pairBody); w.Code != http.StatusForbidden {
		t.Fatalf("LAN member: %d %s", w.Code, w.Body)
	}
}

// A body that is not JSON (a cross-site form or text/plain post) starts nothing.
func TestMatterCtlNeedsJSON(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatterCtl{}
	e.s.SetMatterController(f)
	req := httptest.NewRequest(http.MethodPost, "/api/matter/controller/commission", strings.NewReader(pairBody))
	req.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	e.s.handleAPIMatterCtlCommission(ginCtx(w, req))
	if w.Code != http.StatusUnsupportedMediaType || f.calls() != 0 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func ginCtx(w http.ResponseWriter, r *http.Request) *gin.Context {
	c, _ := gin.CreateTestContext(w)
	c.Request = r
	c.Set("auth_method", "session")
	return c
}

// The passcode form: a passcode with an IP address (port 5540 unless given, ids 0 when not
// known), never with a code too, never with a zone; the passcode is in no answer.
func TestMatterCtlCommissionByPasscode(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatterCtl{}
	e.s.SetMatterController(f)
	for _, body := range []string{passcodeBody,
		`{"passcode":20202021,"address":"192.168.0.77","port":0,"vendorId":null,"productId":-1}`,
		`{"passcode":20202021,"address":"192.168.0.77","port":5541,"vendorId":5264,"productId":6245}`} {
		w := e.do(t, "POST", "/api/matter/controller/commission", body, "session")
		if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"status":"pending"`) || strings.Contains(w.Body.String(), "20202021") {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	want := []string{"20202021 [fe80::1c2:3ff:fe04:506]:5540 0 0 Gniazdko Salon panel", "20202021 192.168.0.77:5540 0 0   panel",
		"20202021 192.168.0.77:5541 5264 6245   panel"}
	for i, r := range f.reqs {
		if got := fmt.Sprintf("%d %v %d %d %s %s %s", r.Passcode, r.Address, r.VendorID, r.ProductID, r.Name, r.Area, r.By); got != want[i] || r.Payload != "" {
			t.Errorf("request %d: %q", i, got)
		}
	}
	n := f.calls()
	for _, bad := range []string{`{}`, `{"name":"x"}`,
		`{"payload":"34970112332","passcode":20202021,"address":"192.168.0.77"}`,
		`{"payload":"34970112332","address":"192.168.0.77"}`,
		`{"passcode":20202021}`, `{"address":"192.168.0.77"}`,
		`{"passcode":20202021,"address":"fe80::1%en0"}`,
		`{"passcode":20202021,"address":"vclu.local"}`,
		`{"passcode":20202021,"address":"192.168.0.77:5540"}`,
		`{"passcode":20202021,"address":"127.0.0.1"}`, `{"passcode":20202021,"address":"::1"}`,
		`{"passcode":20202021,"address":"::ffff:127.0.0.1"}`, `{"passcode":20202021,"address":"255.255.255.255"}`,
		`{"passcode":"20202021","address":"192.168.0.77"}`,
		`{"passcode":0,"address":"192.168.0.77"}`,
		`{"passcode":-20202021,"address":"192.168.0.77"}`,
		`{"passcode":99999999999,"address":"192.168.0.77"}`,
		`{"passcode":20202021,"address":"192.168.0.77","port":70000}`,
		`{"passcode":20202021,"address":"192.168.0.77","port":-1}`,
	} {
		w := e.do(t, "POST", "/api/matter/controller/commission", bad, "session")
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"invalid_payload"`) ||
			strings.Contains(w.Body.String(), "20202021") || strings.Contains(w.Body.String(), "99999999999") {
			t.Errorf("%s: %d %s", bad, w.Code, w.Body)
		}
	}
	if f.calls() != n {
		t.Fatal("a bad body reached the controller")
	}
	for code, status := range map[string]int{mc.CodeBusy: http.StatusConflict, mc.CodeRateLimited: http.StatusTooManyRequests,
		mc.CodeInvalidPayload: http.StatusBadRequest} {
		f.refuse = &mc.Error{Code: code}
		if w := e.do(t, "POST", "/api/matter/controller/commission", passcodeBody, "session"); w.Code != status || !strings.Contains(w.Body.String(), `"code":"`+code+`"`) {
			t.Errorf("%s: %d %s", code, w.Code, w.Body)
		}
	}
}

// A device that does not answer is reported (503 unreachable) within 15 s, before a proxy's 20.
func TestMatterCtlRemoveBudget(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatterCtl{}
	e.s.SetMatterController(f)
	w := e.do(t, "DELETE", "/api/matter/controller/devices/gniazdko", "", "session")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"code":"unreachable"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if f.budget <= 0 || f.budget > 15*time.Second {
		t.Fatalf("Remove was given %v", f.budget)
	}
}

// A DELETE repeated while the removal runs (a client that retries the same request) waits for
// it and gets the same answer, force or not; the first client going away does not end it.
// Another device is answered on its own.
func TestMatterCtlRemoveTwice(t *testing.T) {
	e := newHistoryEnv(t)
	f := &fakeMatterCtl{hold: make(chan struct{})}
	e.s.SetMatterController(f)
	ctx, gone := context.WithCancel(context.Background())
	req := httptest.NewRequest("DELETE", "/api/matter/controller/devices/gniazdko", nil).WithContext(ctx)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: e.session})
	req.Header.Set("X-CSRF-Token", e.csrf)
	first := make(chan struct{})
	go func() {
		defer close(first)
		e.s.router.ServeHTTP(httptest.NewRecorder(), req)
	}()
	removes := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.removes
	}
	for deadline := time.Now().Add(5 * time.Second); removes() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no removal")
		}
	}
	gone()
	<-first
	answers := make([]*httptest.ResponseRecorder, 3)
	var wg sync.WaitGroup
	for i, url := range []string{"/api/matter/controller/devices/gniazdko", "/api/matter/controller/devices/gniazdko?force=1",
		"/api/matter/controller/devices/gniazdko"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			answers[i] = e.do(t, "DELETE", url, "", "session")
		}()
	}
	if w := e.do(t, "DELETE", "/api/matter/controller/devices/nope", "", "session"); w.Code != http.StatusNotFound {
		t.Fatalf("another device: %d %s", w.Code, w.Body)
	}
	time.Sleep(100 * time.Millisecond)
	close(f.hold)
	wg.Wait()
	for i, w := range answers {
		if w.Code != http.StatusServiceUnavailable || w.Body.String() != answers[0].Body.String() || !strings.Contains(w.Body.String(), `"code":"unreachable"`) {
			t.Errorf("answer %d: %d %s", i, w.Code, w.Body)
		}
	}
	if n := removes(); n != 1 {
		t.Fatalf("%d removals", n)
	}
	if w := e.do(t, "DELETE", "/api/matter/controller/devices/gniazdko?force=1", "", "session"); w.Code != http.StatusOK || removes() != 2 {
		t.Fatalf("after the end: %d %s", w.Code, w.Body)
	}
}

// An API client on the LAN listener pairs only when the owner allowed it on its page: then it
// has the admin's API (both forms, the job, rename, remove, commission true, the ping's cap);
// without it, as every client made before, nothing changes and no cap. Headers prove nothing.
func TestMatterCtlClientPairing(t *testing.T) {
	s, panel := clientsSite(t)
	f := &fakeMatterCtl{}
	s.SetMatterController(f)
	s.SetLocalAccess(newLocal(t, t.TempDir()))
	s.local.SetMembers(members(1, "member", install12)) // cloud:12, whom the forged headers name, is a member
	lan, tunnel := s.LocalHandler(), s.TunnelHandler()
	_, script := newClient(t, panel, `{"name":"Skrypt","profiles":["wszystko"]}`)
	appID, app := newClient(t, panel, `{"name":"Telefon","profiles":["podglad"],"matterPairing":true}`)

	// a client from before the permission: its config entry has no field
	oldTok := clientTokenPrefix + "olderclienttoken0123456789abcdef"
	if err := config.UpdateMasterConfig(s.serverDir, func(mc *config.VCLUConfig) error {
		var cl config.APIClient
		if err := json.Unmarshal([]byte(`{"id":"0ld","name":"Stary","tokenHash":"`+config.HashAPIKey(oldTok)+`","profiles":["wszystko"]}`), &cl); err != nil {
			return err
		}
		mc.Clients = append(mc.Clients, cl)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	list := call(panel, "GET", "/api/clients", "", "", "X-Test-Auth", "session")
	for _, cl := range list.body["clients"].([]any) {
		m := cl.(map[string]any)
		if m["matterPairing"] != (m["name"] == "Telefon") {
			t.Errorf("%v: matterPairing %v", m["name"], m["matterPairing"])
		}
	}

	type route struct{ method, path, body string }
	changes := []route{{"POST", "/api/matter/controller/commission", pairBody}, {"POST", "/api/matter/controller/commission", passcodeBody},
		{"GET", "/api/matter/controller/commission/job1", ""}, {"PATCH", "/api/matter/controller/devices/gniazdko", `{"name":"Lampa","area":"Biuro"}`},
		{"DELETE", "/api/matter/controller/devices/gniazdko?force=1", ""},
		{"GET", "/api/matter/controller/devices", ""}, {"GET", "/api/matter/controller/areas", ""}}
	caps := func(token string) []string {
		var out struct{ Caps []string }
		b, _ := json.Marshal(call(lan, "GET", "/api/local/ping", token, "").body)
		_ = json.Unmarshal(b, &out)
		return out.Caps
	}
	forged := []string{proto.HeaderActor, "cloud:12", proto.HeaderRole, "owner"}
	for _, tok := range []string{script, oldTok} {
		for _, r := range changes {
			if res := call(lan, r.method, r.path, tok, r.body, forged...); res.code != http.StatusForbidden || res.body["code"] != "not_admin" {
				t.Errorf("%s %s by a client without the permission: %d %v", r.method, r.path, res.code, res.body)
			}
		}
		if res := call(lan, "GET", "/api/matter/controller", tok, ""); res.code != http.StatusNotFound {
			t.Errorf("info for a client without the permission: %d %v", res.code, res.body)
		}
		if slices.Contains(caps(tok), CapMatterCommission) {
			t.Errorf("ping's cap for a client without the permission")
		}
	}
	if f.calls() != 0 {
		t.Fatal("a client without the permission changed something")
	}

	// the permitted client: what an admin gets through the tunnel
	if !slices.Contains(caps(app), CapMatterCommission) {
		t.Fatalf("ping for the permitted client: %v", caps(app))
	}
	if res := call(lan, "GET", "/api/matter/controller", app, ""); res.code != http.StatusOK || res.body["commission"] != true {
		t.Fatalf("info: %d %v", res.code, res.body)
	}
	for _, body := range []string{pairBody, passcodeBody} {
		if res := call(lan, "POST", "/api/matter/controller/commission", app, body); res.code != http.StatusAccepted || res.body["id"] != "job1" {
			t.Fatalf("commission %s: %d %v", body, res.code, res.body)
		}
	}
	if f.reqs[0].Payload != "34970112332" || f.reqs[1].Passcode != 20202021 || f.reqs[1].By != "client:"+appID {
		t.Fatalf("asked %+v", f.reqs)
	}
	if res := call(lan, "GET", "/api/matter/controller/commission/job1", app, ""); res.code != http.StatusOK || res.body["error"] != "attestation_failed" {
		t.Fatalf("job: %d %v", res.code, res.body)
	}
	if res := call(lan, "PATCH", "/api/matter/controller/devices/gniazdko", app, `{"name":"Lampa","area":"Biuro"}`); res.code != http.StatusOK {
		t.Fatalf("rename: %d %v", res.code, res.body)
	}
	if res := call(lan, "DELETE", "/api/matter/controller/devices/gniazdko", app, ""); res.code != http.StatusServiceUnavailable || res.body["code"] != "unreachable" {
		t.Fatalf("remove of a device that does not answer: %d %v", res.code, res.body)
	}
	if res := call(lan, "DELETE", "/api/matter/controller/devices/gniazdko?force=1", app, ""); res.code != http.StatusOK {
		t.Fatalf("force remove: %d %v", res.code, res.body)
	}
	for _, p := range []string{"/api/matter/controller/devices", "/api/matter/controller/areas"} {
		if res := call(lan, "GET", p, app, ""); res.code != http.StatusOK {
			t.Errorf("%s: %d", p, res.code)
		}
	}

	// the permitted client's token through the tunnel, or its id as the tunnel's actor: nobody
	n := f.calls()
	for h, want := range map[int]int{0: http.StatusNotFound, 1: http.StatusForbidden, 2: http.StatusNotFound} {
		hdr := [][]string{nil, forged, {proto.HeaderActor, "client:" + appID, proto.HeaderRole, "owner"}}[h]
		if res := call(tunnel, "POST", "/api/matter/controller/commission", app, pairBody, hdr...); res.code != want {
			t.Errorf("through the tunnel with %v: %d", hdr, res.code)
		}
	}
	// headers alone on the LAN listener: nobody
	if res := call(lan, "POST", "/api/matter/controller/commission", "", pairBody, forged...); res.code != http.StatusUnauthorized {
		t.Errorf("headers alone on the LAN: %d", res.code)
	}
	// a save of the client without the field turns it off, at once
	if res := call(panel, "PUT", "/api/clients/"+appID, "", `{"name":"Telefon","profiles":["podglad"]}`, "X-Test-Auth", "session"); res.code != http.StatusOK {
		t.Fatalf("update: %d %v", res.code, res.body)
	}
	if res := call(lan, "POST", "/api/matter/controller/commission", app, pairBody); res.code != http.StatusForbidden || slices.Contains(caps(app), CapMatterCommission) {
		t.Fatalf("after the permission was taken: %d %v", res.code, res.body)
	}
	if f.calls() != n {
		t.Fatal("something was changed without the permission")
	}
}
