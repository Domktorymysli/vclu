package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

const wantExpired = `{"error":"expired","reason":"expired"}`

// issuedTestClock is actionIssued for a test: now is at, vclu started 10 min before it, trust
// says whether the clock counts as set.
type issuedTestClock struct {
	*issuedClock
	at    time.Time
	trust bool
}

func useIssuedClock(t *testing.T) *issuedTestClock {
	t.Helper()
	k := &issuedTestClock{at: time.Unix(1_800_000_000, 0), trust: true}
	k.issuedClock = &issuedClock{
		started: k.at.Add(-10 * time.Minute),
		now:     func() time.Time { return k.at },
		trusted: func(time.Time) bool { return k.trust },
	}
	saved := actionIssued
	actionIssued = k.issuedClock
	t.Cleanup(func() { actionIssued = saved })
	return k
}

func (k *issuedTestClock) ago(d time.Duration) int64 { return k.at.Add(-d).UnixMilli() }

// An action with issuedAt runs only while fresh (60 s) and issued after vclu started, also under
// an actionId never seen; an untrusted clock ignores it; without it everything is as before.
func TestDashboardActionIssuedAt(t *testing.T) {
	dashCache.Invalidate()
	savedLimiter, savedReplay := actionLimiter, actionReplay
	actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 1000, burst: 1000}
	actionReplay = &actionReplays{byID: make(map[string]*actionAnswer), now: time.Now}
	t.Cleanup(func() { actionLimiter, actionReplay = savedLimiter, savedReplay })
	k := useIssuedClock(t)

	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		PULSES = 0
		Dashboard.new('a')
			:section('S', 'i')
				:button('gate', 'Brama', nil, function() PULSES = PULSES + 1; return 'pulse ' .. PULSES end)
			:build()`); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/dashboard/:id/action", s.handleAPIDashboardAction)
	post := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/dashboard/a/action", strings.NewReader(body))
		req.RemoteAddr = "10.0.0.2:1234"
		r.ServeHTTP(w, req)
		return w
	}
	tap := func(id string, issued int64) string {
		return fmt.Sprintf(`{"widgetId":"gate","action":"tap","actionId":%q,"issuedAt":%d}`, id, issued)
	}
	pulses := func() string {
		t.Helper()
		v, err := engine.Execute(`return tostring(PULSES)`)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	for _, body := range []string{
		tap("phone-1001", k.ago(61*time.Second)),
		tap("phone-1001", k.ago(61*time.Second)), // its repeat: the same answer
		`{"widgetId":"gate","action":"tap","issuedAt":` + fmt.Sprint(k.ago(61*time.Second)) + `}`,
	} {
		if w := post(body); w.Code != http.StatusConflict || w.Body.String() != wantExpired {
			t.Errorf("61 s old %s = %d %s", body, w.Code, w.Body)
		}
	}
	if p := pulses(); p != "0" {
		t.Errorf("pulses after expired actions = %s, want 0", p)
	}
	// a clock 5 min fast would pass both rules after a restart
	if w := post(tap("phone-1007", k.ago(-61*time.Second))); w.Code != http.StatusConflict || w.Body.String() != wantExpired {
		t.Errorf("61 s ahead = %d %s", w.Code, w.Body)
	}
	if w := post(tap("phone-1002", k.ago(-5*time.Second))); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "pulse 1") {
		t.Errorf("5 s ahead = %d %s", w.Code, w.Body)
	}
	if w := post(tap("phone-1008", k.ago(5*time.Second))); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "pulse 2") {
		t.Errorf("5 s old = %d %s", w.Code, w.Body)
	}

	// a restart 30 s ago: an action issued 40 s ago may have run before it
	k.started = k.at.Add(-30 * time.Second)
	if w := post(tap("phone-1003", k.ago(40*time.Second))); w.Code != http.StatusConflict || w.Body.String() != wantExpired {
		t.Errorf("issued before the start = %d %s", w.Code, w.Body)
	}
	if w := post(tap("phone-1004", k.ago(20*time.Second))); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "pulse 3") {
		t.Errorf("issued after the start = %d %s", w.Code, w.Body)
	}

	k.trust = false
	if w := post(tap("phone-1005", k.ago(time.Hour))); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "pulse 4") {
		t.Errorf("an untrusted clock = %d %s", w.Code, w.Body)
	}
	k.trust = true
	if w := post(`{"widgetId":"gate","action":"tap","actionId":"phone-1006","issuedAt":0}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "pulse 5") {
		t.Errorf("without issuedAt = %d %s", w.Code, w.Body)
	}
	if p := pulses(); p != "5" {
		t.Errorf("pulses = %s, want 5", p)
	}
}

// /api/v1/cmd and plugin actions refuse a late issuedAt the same way and run nothing.
func TestClientCmdIssuedAt(t *testing.T) {
	s, r := clientsSite(t)
	if _, err := s.luaExecutor.Execute(`
		CALLS = 0
		local sw = RemoteSwitch:new({ executeNoReply = function() CALLS = CALLS + 1 end }, "DOU9", "DOU9")
		registerObject("CLU1.DOU9", sw)
		expose(sw, "switch", { path = "brama.boczna" })
		_:sync("CLU1.DOU9", 0)`); err != nil {
		t.Fatal(err)
	}
	_, token := newClient(t, r, `{"name":"Telefon","profiles":["wszystko"]}`)
	k := useIssuedClock(t)
	calls := func() string {
		t.Helper()
		v, err := s.luaExecutor.Execute(`return tostring(CALLS)`)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cmd := func(action string, issued int64) clientResp {
		return call(r, "POST", "/api/v1/cmd", token, fmt.Sprintf(`{"path":"brama.boczna","action":%q,"issuedAt":%d}`, action, issued))
	}

	if res := cmd("on", k.ago(61*time.Second)); res.code != http.StatusConflict || res.body["reason"] != "expired" || res.body["ok"] == true {
		t.Errorf("61 s old: %d %v", res.code, res.body)
	}
	if res := cmd("on", k.ago(-61*time.Second)); res.code != http.StatusConflict || res.body["reason"] != "expired" {
		t.Errorf("61 s ahead: %d %v", res.code, res.body)
	}
	if c := calls(); c != "0" {
		t.Errorf("calls after an expired command = %s", c)
	}
	if res := cmd("on", k.ago(5*time.Second)); res.code != http.StatusOK || res.body["ok"] != true {
		t.Errorf("5 s old: %d %v", res.code, res.body)
	}
	if c := calls(); c != "1" {
		t.Errorf("calls after a fresh command = %s", c)
	}
	k.started = k.at.Add(-30 * time.Second)
	if res := cmd("off", k.ago(40*time.Second)); res.code != http.StatusConflict || res.body["reason"] != "expired" {
		t.Errorf("before the start: %d %v", res.code, res.body)
	}
	k.trust = false
	if res := cmd("off", k.ago(time.Hour)); res.code != http.StatusOK {
		t.Errorf("an untrusted clock: %d %v", res.code, res.body)
	}
	k.trust = true
	if res := call(r, "POST", "/api/v1/cmd", token, `{"path":"brama.boczna","action":"on"}`); res.code != http.StatusOK {
		t.Errorf("without issuedAt: %d %v", res.code, res.body)
	}
	if c := calls(); c != "3" {
		t.Errorf("calls = %s, want 3", c)
	}
}

func TestPluginActionIssuedAt(t *testing.T) {
	r, key, _ := actionsPanel(t)
	k := useIssuedClock(t)
	path := "/api/plugins/%40jan%2Fzakupy/actions/add"
	at := func(issued int64) string { return fmt.Sprintf("%s?issuedAt=%d", path, issued) }

	for _, tc := range []struct {
		name, path string
		code       int
		want       string
		setup      func()
	}{
		{"61 s old", at(k.ago(61 * time.Second)), http.StatusConflict, wantExpired, nil},
		{"61 s ahead", at(k.ago(-61 * time.Second)), http.StatusConflict, wantExpired, nil},
		{"5 s old", at(k.ago(5 * time.Second)), http.StatusOK, `{"result":{"count":1`, nil},
		{"before the start", at(k.ago(40 * time.Second)), http.StatusConflict, wantExpired, func() {
			k.started = k.at.Add(-30 * time.Second)
		}},
		{"untrusted clock", at(k.ago(time.Hour)), http.StatusOK, `"count":2`, func() { k.trust = false }},
		{"without issuedAt", path, http.StatusOK, `"count":3`, func() { k.trust = true }},
		{"issuedAt=0 is none", path + "?issuedAt=0", http.StatusOK, `"count":4`, nil},
		{"not a number", path + "?issuedAt=soon", http.StatusBadRequest, `invalid issuedAt`, nil},
	} {
		if tc.setup != nil {
			tc.setup()
		}
		code, body := actionsReq(t, r, http.MethodPost, tc.path, key, `{"item":"milk"}`)
		if code != tc.code || !strings.Contains(body, tc.want) {
			t.Errorf("%s: %d %s, want %d %s", tc.name, code, body, tc.code, tc.want)
		}
	}
}
