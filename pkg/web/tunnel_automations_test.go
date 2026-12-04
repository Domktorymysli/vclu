package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
)

func tunnelAs(t *testing.T, h http.Handler, actor, method, path, body string, out any) int {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(proto.HeaderActor, actor)
	req.Header.Set(proto.HeaderRole, "member")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if out != nil && w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %s", method, path, w.Body)
		}
	}
	return w.Code
}

// Through the tunnel a member sees another's automation on devices they see; only its author changes it;
// one person keeps at most 10 standing ones; a one-off gets an end of its own.
func TestTunnelAutomations(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	if code := tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", nil); code != http.StatusServiceUnavailable {
		t.Fatalf("without the engine: %d", code)
	}
	withAutomations(t, e)
	e.s.SetAutomationViewer(func(string, string) bool { return true })
	put := func(actor string, p proto.AutomationPut) (int, proto.AutomationPutResult) {
		var res proto.AutomationPutResult
		raw, _ := json.Marshal(p)
		code := tunnelAs(t, tunnel, actor, "POST", proto.PathAutomations, string(raw), &res)
		return code, res
	}

	code, res := put("cloud:7", proto.AutomationPut{Code: ganekCode, Text: "Powiadomienie o ruchu na ganku", Kind: proto.AutomationStanding, DryRun: true})
	if code != http.StatusOK || !res.Accepted || res.Automation != nil {
		t.Fatalf("dry run: %d %+v", code, res)
	}
	var list proto.AutomationList
	if tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations, "", &list); len(list.Automations) != 0 {
		t.Fatal("a dry run was saved")
	}

	code, res = put("cloud:7", proto.AutomationPut{Code: ganekCode, Text: "Powiadomienie o ruchu na ganku", Kind: proto.AutomationStanding})
	if code != http.StatusOK || !res.Accepted || res.Automation == nil || !regexp.MustCompile(`^a[0-9a-f]{10}$`).MatchString(res.ID) ||
		res.Automation.Author != "cloud:7" || res.Automation.Kind != proto.AutomationStanding || !res.Automation.Enabled {
		t.Fatalf("put: %d %+v", code, res)
	}
	id := res.ID
	if tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations, "", &list); len(list.Automations) != 1 || list.Automations[0].Devices[0].Name == "" {
		t.Fatalf("another member's list: %+v", list)
	}
	var one proto.Automation
	if code := tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations+"/"+id, "", &one); code != http.StatusOK || one.Code != ganekCode {
		t.Fatalf("another member's details: %d %+v", code, one)
	}

	for _, c := range []struct{ method, body string }{
		{"PATCH", `{"enabled": false}`}, {"DELETE", ""},
	} {
		if code := tunnelAs(t, tunnel, "cloud:8", c.method, proto.PathAutomations+"/"+id, c.body, nil); code != http.StatusForbidden {
			t.Errorf("%s by another member: %d", c.method, code)
		}
	}
	if code, _ := put("cloud:8", proto.AutomationPut{ID: id, Code: ganekCode, Text: "x", Kind: proto.AutomationStanding}); code != http.StatusForbidden {
		t.Errorf("a put over someone else's: %d", code)
	}
	if code := tunnelAs(t, tunnel, "cloud:7", "PATCH", proto.PathAutomations+"/"+id, `{"enabled": false, "notify_on_run": true}`, &one); code != http.StatusOK || one.Enabled || !one.NotifyOnRun {
		t.Fatalf("the author's patch: %d %+v", code, one)
	}

	// A put over its own id is a new version with its note; everyone sees them.
	if code, res := put("cloud:7", proto.AutomationPut{ID: id, Code: ganekCode + "-- 2\n", Text: "Powiadomienie o ruchu", Kind: proto.AutomationStanding, Note: "note 2"}); code != http.StatusOK || res.Automation.Version != 2 || res.Automation.Note != "note 2" {
		t.Fatalf("a fix: %d %+v", code, res)
	}
	var versions []proto.AutomationVersion
	if code := tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations+"/"+id+"/versions", "", &versions); code != http.StatusOK ||
		len(versions) != 2 || versions[0].Version != 2 || versions[0].Note != "note 2" || versions[0].Code != "" || versions[1].By != "cloud:7" {
		t.Fatalf("versions: %d %+v", code, versions)
	}
	var v1 proto.AutomationVersion
	if code := tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations+"/"+id+"/versions/1", "", &v1); code != http.StatusOK || v1.Code != ganekCode {
		t.Fatalf("version 1: %d %+v", code, v1)
	}
	if code := tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations+"/"+id+"/versions/9", "", nil); code != http.StatusNotFound {
		t.Fatalf("no version 9: %d", code)
	}

	code, res = put("cloud:7", proto.AutomationPut{Code: ganekCode, Text: "Tylko dziś", Kind: proto.AutomationOnce})
	if code != http.StatusOK || res.Automation.Kind != proto.AutomationOnce || res.Automation.EndsAt == 0 {
		t.Fatalf("a one-off: %d %+v", code, res)
	}

	for i := 0; i < maxStandingPerPerson; i++ {
		if code, res := put("cloud:9", proto.AutomationPut{Code: ganekCode, Text: "Stała", Kind: proto.AutomationStanding}); code != http.StatusOK {
			t.Fatalf("standing %d: %d %+v", i, code, res)
		}
	}
	var bad proto.AutomationError
	raw, _ := json.Marshal(proto.AutomationPut{Code: ganekCode, Text: "Stała", Kind: proto.AutomationStanding})
	if code := tunnelAs(t, tunnel, "cloud:9", "POST", proto.PathAutomations, string(raw), &bad); code != http.StatusConflict || bad.Error != proto.AutomationErrLimit {
		t.Fatalf("past the limit: %d %+v", code, bad)
	}
	// a one-off made standing counts too
	code, once := put("cloud:9", proto.AutomationPut{Code: ganekCode, Text: "Raz", Kind: proto.AutomationOnce})
	if code != http.StatusOK {
		t.Fatalf("a one-off past the standing limit: %d %+v", code, once)
	}
	raw, _ = json.Marshal(proto.AutomationPut{ID: once.ID, Code: ganekCode, Text: "Raz", Kind: proto.AutomationStanding})
	if code := tunnelAs(t, tunnel, "cloud:9", "POST", proto.PathAutomations, string(raw), &bad); code != http.StatusConflict || bad.Error != proto.AutomationErrLimit {
		t.Fatalf("a one-off made standing past the limit: %d %+v", code, bad)
	}

	if code := tunnelAs(t, tunnel, "cloud:7", "DELETE", proto.PathAutomations+"/"+id, "", nil); code != http.StatusNoContent {
		t.Fatalf("the author's delete: %d", code)
	}
	if code := tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations+"/"+id, "", nil); code != http.StatusNotFound {
		t.Fatalf("after delete: %d", code)
	}

	// someone the members list does not name gets nothing
	e.s.SetLocalAccess(newLocal(t, t.TempDir()))
	e.s.local.SetMembers(members(1, "member"))
	if code := tunnelAs(t, tunnel, "cloud:99", "GET", proto.PathAutomations, "", nil); code != http.StatusNotFound {
		t.Fatalf("a non-member: %d", code)
	}
}

// A one-off from the app ends within a week; text and note stay short.
func TestTunnelAutomationBounds(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	withAutomations(t, e)
	now := time.Now()
	for name, p := range map[string]proto.AutomationPut{
		"a year ahead": {Code: ganekCode, Text: "raz", Kind: proto.AutomationOnce, EndsAt: now.Add(365 * 24 * time.Hour).Unix()},
		"in the past":  {Code: ganekCode, Text: "raz", Kind: proto.AutomationOnce, EndsAt: now.Add(-time.Hour).Unix()},
		"long text":    {Code: ganekCode, Text: strings.Repeat("ą", 501), Kind: proto.AutomationStanding},
		"long note":    {Code: ganekCode, Text: "x", Note: strings.Repeat("x", 501), Kind: proto.AutomationStanding},
	} {
		raw, _ := json.Marshal(p)
		if code := tunnelAs(t, tunnel, "cloud:7", "POST", proto.PathAutomations, string(raw), nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, code)
		}
	}
	raw, _ := json.Marshal(proto.AutomationPut{Code: ganekCode, Text: "raz", Kind: proto.AutomationOnce, EndsAt: now.Add(48 * time.Hour).Unix(), DryRun: true})
	if code := tunnelAs(t, tunnel, "cloud:7", "POST", proto.PathAutomations, string(raw), nil); code != http.StatusOK {
		t.Errorf("two days ahead: %d", code)
	}
}

const lampCode = `local lampa, czujnik = device("CLU1->DOU0001"), device("CLU1->DIN0001")
`

// A put needs JSON, code, text, a known kind and a valid id; each refusal is 400 invalid.
func TestTunnelAutomationPutInvalid(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	withAutomations(t, e)
	for name, raw := range map[string]string{
		"not JSON": `{"code":`,
		"no code":  `{"text":"x","kind":"standing"}`,
		"no text":  `{"code":"-- x","text":"  ","kind":"standing"}`,
		"no kind":  `{"code":"-- x","text":"x"}`,
		"bad kind": `{"code":"-- x","text":"x","kind":"weekly"}`,
		"bad id":   `{"id":"../x","code":"-- x","text":"x","kind":"standing"}`,
		"upper id": `{"id":"Ganek","code":"-- x","text":"x","kind":"standing"}`,
		"too long": body(map[string]any{"code": strings.Repeat("-- x\n", 4000), "text": "x", "kind": "standing"}),
	} {
		var bad proto.AutomationError
		if code := tunnelAs(t, tunnel, "cloud:7", "POST", proto.PathAutomations, raw, &bad); code != http.StatusBadRequest || bad.Error != proto.AutomationErrInvalid {
			t.Errorf("%s: %d %+v", name, code, bad)
		}
	}
	var list proto.AutomationList
	if tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", &list); len(list.Automations) != 0 {
		t.Fatalf("saved %+v", list.Automations)
	}
}

// A dry run shows what would happen with the devices' names, and whose automation it would
// fight; a code that fails is saved off with the reason.
func TestTunnelAutomationSimulation(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	withAutomations(t, e)
	put := func(actor string, p proto.AutomationPut) (int, proto.AutomationPutResult) {
		var res proto.AutomationPutResult
		raw, _ := json.Marshal(p)
		return tunnelAs(t, tunnel, actor, "POST", proto.PathAutomations, string(raw), &res), res
	}
	if code, res := put("cloud:7", proto.AutomationPut{ID: "ania", Code: lampCode + `at("22:00", function() set(lampa, 1) end)`, Text: "Lampa o 22", Kind: proto.AutomationStanding}); code != http.StatusOK || !res.Accepted {
		t.Fatalf("put: %d %+v", code, res)
	}
	code, res := put("cloud:8", proto.AutomationPut{Code: lampCode + `at("22:00", function() set(lampa, 0) end) at("21:59", function() set(lampa, 1) end)`,
		Text: "Lampa wyłączona o 22", Kind: proto.AutomationStanding, DryRun: true})
	if code != http.StatusOK || !res.Accepted || len(res.Simulation.Runs) < 2 {
		t.Fatalf("dry run: %d %+v", code, res)
	}
	eff := res.Simulation.Runs[0].Effects
	if len(eff) == 0 || eff[0].Name != "CLU1->DOU0001" || eff[0].Result != "simulated" {
		t.Fatalf("effects %+v", eff)
	}
	if cf := res.Simulation.Conflicts; len(cf) != 1 || cf[0].ID != "ania" || cf[0].Author != "cloud:7" || cf[0].At == 0 {
		t.Fatalf("conflicts %+v", cf)
	}

	code, res = put("cloud:8", proto.AutomationPut{Code: lampCode + `at("sunset", function() end)`, Text: "Zachód", Kind: proto.AutomationStanding})
	if code != http.StatusOK || res.Accepted || res.Error == "" || res.Automation == nil || res.Automation.Enabled {
		t.Fatalf("a failing one: %d %+v", code, res)
	}
}

// What an automation did shows in its author's list and details, with the devices' names.
func TestTunnelAutomationLastRun(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	withAutomations(t, e)
	e.s.SetAutomationViewer(func(string, string) bool { return true })
	raw, _ := json.Marshal(proto.AutomationPut{ID: "ganek", Code: lampCode + `on(czujnik, function(v) set(lampa, 1) end)`, Text: "Ganek", Kind: proto.AutomationStanding})
	if code := tunnelAs(t, tunnel, "cloud:7", "POST", proto.PathAutomations, string(raw), nil); code != http.StatusOK {
		t.Fatalf("put: %d", code)
	}
	e.s.automations.StateChanged("CLU1->DIN0001", 1.0)
	var one proto.Automation
	for deadline := time.Now().Add(5 * time.Second); one.LastRun == nil; {
		if time.Now().After(deadline) {
			t.Fatal("no run")
		}
		tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations+"/ganek", "", &one)
		time.Sleep(10 * time.Millisecond)
	}
	if len(one.Runs) == 0 || len(one.LastRun.Effects) == 0 || one.LastRun.Effects[0].Name != "CLU1->DOU0001" || one.LastRun.At == 0 {
		t.Fatalf("run %+v", one)
	}
	var list proto.AutomationList
	if tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", &list); len(list.Automations) != 1 || list.Automations[0].LastRun == nil {
		t.Fatalf("list %+v", list)
	}
}

// Patch and delete answer a missing automation with 404 and bad JSON with 400; a patch of
// nothing changes nothing; paused automations show who paused them.
func TestTunnelAutomationChangeRefusals(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	withAutomations(t, e)
	var res proto.AutomationPutResult
	raw, _ := json.Marshal(proto.AutomationPut{Code: ganekCode, Text: "Ganek", Kind: proto.AutomationStanding})
	tunnelAs(t, tunnel, "cloud:7", "POST", proto.PathAutomations, string(raw), &res)
	id := res.ID

	var bad proto.AutomationError
	for _, c := range []struct{ method, path, body string }{
		{"PATCH", "/a0000000000", `{"enabled":false}`},
		{"DELETE", "/a0000000000", ""},
		{"GET", "/a0000000000", ""},
		{"GET", "/a0000000000/versions", ""},
		{"GET", "/" + id + "/versions/abc", ""},
		{"GET", "/" + id + "/versions/0", ""},
	} {
		bad = proto.AutomationError{}
		if code := tunnelAs(t, tunnel, "cloud:7", c.method, proto.PathAutomations+c.path, c.body, &bad); code != http.StatusNotFound || bad.Error != proto.AutomationErrNotFound {
			t.Errorf("%s %s: %d %+v", c.method, c.path, code, bad)
		}
	}
	if code := tunnelAs(t, tunnel, "cloud:7", "PATCH", proto.PathAutomations+"/"+id, `{"enabled":`, &bad); code != http.StatusBadRequest || bad.Error != proto.AutomationErrInvalid {
		t.Fatalf("bad JSON: %d %+v", code, bad)
	}
	var one proto.Automation
	if code := tunnelAs(t, tunnel, "cloud:7", "PATCH", proto.PathAutomations+"/"+id, `{}`, &one); code != http.StatusOK || !one.Enabled || one.NotifyOnRun {
		t.Fatalf("an empty patch: %d %+v", code, one)
	}

	if err := e.s.automations.PauseAll(true, "user:tytus"); err != nil {
		t.Fatal(err)
	}
	var list proto.AutomationList
	if tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", &list); list.Paused == nil || list.Paused.By != "user:tytus" || list.Paused.At == 0 {
		t.Fatalf("paused %+v", list.Paused)
	}
}

// A member the last list names sees the automations.
func TestTunnelAutomationsMember(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	withAutomations(t, e)
	e.s.SetLocalAccess(newLocal(t, t.TempDir()))
	e.s.local.SetMembers(members(1, "member"))
	if code := tunnelAs(t, tunnel, "cloud:12", "GET", proto.PathAutomations, "", nil); code != http.StatusOK {
		t.Fatalf("a member: %d", code)
	}
	if code := tunnelAs(t, tunnel, "cloud:99", "GET", proto.PathAutomations+"/x/versions", "", nil); code != http.StatusNotFound {
		t.Fatalf("a non-member's versions: %d", code)
	}
}

// A busy engine answers the app's reads with 503 busy instead of holding the tunnel.
func TestTunnelAutomationsBusy(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the engine's read timeout")
	}
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	withAutomations(t, e)
	var res proto.AutomationPutResult
	raw, _ := json.Marshal(proto.AutomationPut{Code: ganekCode, Text: "Ganek", Kind: proto.AutomationStanding})
	tunnelAs(t, tunnel, "cloud:7", "POST", proto.PathAutomations, string(raw), &res)
	busyAutomations(t, e)

	reqs := []struct{ method, path, body string }{
		{"GET", proto.PathAutomations, ""},
		{"GET", proto.PathAutomations + "/" + res.ID, ""},
		{"PATCH", proto.PathAutomations + "/" + res.ID, `{}`},
	}
	errs := make([]proto.AutomationError, len(reqs))
	codes := make([]int, len(reqs))
	var wg sync.WaitGroup
	for i, r := range reqs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = tunnelAs(t, tunnel, "cloud:7", r.method, r.path, r.body, &errs[i])
		}()
	}
	wg.Wait()
	for i, r := range reqs {
		if codes[i] != http.StatusServiceUnavailable || errs[i].Error != proto.AutomationErrBusy {
			t.Errorf("%s %s: %d %+v", r.method, r.path, codes[i], errs[i])
		}
	}
}

// Another member's automation on a device the member does not see is left out of their list,
// counted in hidden, and its details and versions are 404; its author still sees it, and
// without a viewer nobody sees another's.
func TestTunnelAutomationsOnHiddenDevices(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	withAutomations(t, e)
	e.s.SetAutomationViewer(func(actor, path string) bool { return actor != "cloud:8" || path != "CLU1->DOU0001" })
	for id, code := range map[string]string{
		"biuro": lampCode + `on(czujnik, function(v) set(lampa, 1) end)`,
		"ganek": ganekCode,
	} {
		raw, _ := json.Marshal(proto.AutomationPut{ID: id, Code: code, Text: id, Kind: proto.AutomationStanding})
		if c := tunnelAs(t, tunnel, "cloud:7", "POST", proto.PathAutomations, string(raw), nil); c != http.StatusOK {
			t.Fatalf("put %s: %d", id, c)
		}
	}
	var list proto.AutomationList
	tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations, "", &list)
	if len(list.Automations) != 1 || list.Automations[0].ID != "ganek" || list.Hidden != 1 {
		t.Fatalf("the other member's list: %+v", list)
	}
	for _, p := range []string{"/biuro", "/biuro/versions", "/biuro/versions/1"} {
		if c := tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations+p, "", nil); c != http.StatusNotFound {
			t.Errorf("%s for the other member: %d", p, c)
		}
	}
	list = proto.AutomationList{}
	tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", &list)
	if len(list.Automations) != 2 || list.Hidden != 0 {
		t.Fatalf("the author's list: %+v", list)
	}
	if c := tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations+"/biuro", "", nil); c != http.StatusOK {
		t.Fatalf("the author's details: %d", c)
	}

	for _, m := range []string{"PATCH", "DELETE"} {
		if c := tunnelAs(t, tunnel, "cloud:7", m, proto.PathAutomations+"/X", `{"enabled": false}`, nil); c != http.StatusNotFound {
			t.Errorf("%s of a bad id: %d", m, c)
		}
	}

	e.s.SetAutomationViewer(nil)
	list = proto.AutomationList{}
	tunnelAs(t, tunnel, "cloud:8", "GET", proto.PathAutomations, "", &list)
	if len(list.Automations) != 0 || list.Hidden != 2 {
		t.Fatalf("without a viewer: %+v", list)
	}
}

// The panel's switch: off, the page offers only the switch and the tunnel answers off; with the
// app off a member still sees the list (app_off) and may turn theirs off, nothing else.
func TestAutomationSettings(t *testing.T) {
	e := newHistoryEnv(t)
	withAutomations(t, e)
	e.s.SetAutomationViewer(func(string, string) bool { return true })
	tunnel := e.s.TunnelHandler()
	body := `{"id":"ganek","kind":"standing","text":"ganek","code":` + strconvQuote(ganekCode) + `}`
	if code := tunnelAs(t, tunnel, "cloud:7", "POST", proto.PathAutomations, body, nil); code != http.StatusOK {
		t.Fatalf("put: %d", code)
	}

	if w := e.do(t, "POST", "/api/automations/settings", `{"app":false}`, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"app":false`) {
		t.Fatalf("app off: %d %s", w.Code, w.Body)
	}
	var list proto.AutomationList
	if code := tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", &list); code != http.StatusOK || !list.AppOff || len(list.Automations) != 1 {
		t.Fatalf("list with the app off: %d %+v", code, list)
	}
	var ae proto.AutomationError
	for _, c := range []struct{ method, path, body string }{
		{"POST", proto.PathAutomations, body},
		{"PATCH", proto.PathAutomations + "/ganek", `{"enabled":true}`},
		{"PATCH", proto.PathAutomations + "/ganek", `{"notify_on_run":true}`},
	} {
		if code := tunnelAs(t, tunnel, "cloud:7", c.method, c.path, c.body, &ae); code != http.StatusForbidden || ae.Error != proto.AutomationErrNotAllowed {
			t.Errorf("%s %s: %d %+v", c.method, c.body, code, ae)
		}
	}
	if code := tunnelAs(t, tunnel, "cloud:7", "PATCH", proto.PathAutomations+"/ganek", `{"enabled":false}`, nil); code != http.StatusOK {
		t.Errorf("turning off with the app off: %d", code)
	}

	if w := e.do(t, "POST", "/api/automations/settings", `{"enabled":false}`, "session"); w.Code != http.StatusOK {
		t.Fatalf("switch off: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "GET", "/api/automations", "", "session"); strings.Contains(w.Body.String(), `"automations"`) || !strings.Contains(w.Body.String(), `"enabled":false`) {
		t.Errorf("page with the switch off: %s", w.Body)
	}
	if code := tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", &ae); code != http.StatusServiceUnavailable || ae.Error != proto.AutomationErrOff {
		t.Errorf("tunnel with the switch off: %d %+v", code, ae)
	}
	if mc, _ := config.ReadMasterConfig(e.dir); mc.Automations.Enabled == nil || *mc.Automations.Enabled || mc.Automations.App {
		t.Errorf("config: %+v", mc.Automations)
	}

	if w := e.do(t, "POST", "/api/automations/settings", `{"enabled":true,"app":true}`, "session"); w.Code != http.StatusOK {
		t.Fatalf("switch on: %d", w.Code)
	}
	var again proto.AutomationList
	if code := tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", &again); code != http.StatusOK || again.AppOff {
		t.Errorf("back on: %d %+v", code, again)
	}
	if w := e.do(t, "POST", "/api/automations/settings", `{}`, "session"); w.Code != http.StatusBadRequest {
		t.Errorf("empty: %d", w.Code)
	}
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }
