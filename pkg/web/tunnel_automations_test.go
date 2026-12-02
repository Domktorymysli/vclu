package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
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

// Through the tunnel everyone in the home sees every automation; only its author changes it;
// one person keeps at most 10 standing ones; a one-off gets an end of its own.
func TestTunnelAutomations(t *testing.T) {
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	if code := tunnelAs(t, tunnel, "cloud:7", "GET", proto.PathAutomations, "", nil); code != http.StatusServiceUnavailable {
		t.Fatalf("without the engine: %d", code)
	}
	withAutomations(t, e)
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
