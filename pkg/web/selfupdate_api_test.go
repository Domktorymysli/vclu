package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/notify"
	"github.com/Domktorymysli/vclu/pkg/selfupdate"
)

// withSelfUpdater gives e an install.sh setup with the updater units, running 1.6.0.
func withSelfUpdater(t *testing.T, e *historyEnv) (data string) {
	t.Helper()
	root, data := t.TempDir(), t.TempDir()
	for p, body := range map[string]string{
		filepath.Join(root, "etc/systemd/system/vclu.service"): "[Service]\n",
		filepath.Join(data, "update/available"):                "install.sh\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.s.SetSelfUpdater(selfupdate.New(selfupdate.Options{DataDir: data, Version: "1.6.0", Root: root,
		Getenv: func(string) string { return "" }}))
	return data
}

func TestUpdateInstallAdminOnly(t *testing.T) {
	e := newHistoryEnv(t)
	withUpdateChecker(t, e)
	data := withSelfUpdater(t, e)
	body := `{"version":"v1.8.0"}`
	if w := e.do(t, "POST", "/api/update/install", body, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/update/install", body, "apikey"); w.Code != http.StatusForbidden {
		t.Fatalf("api key: %d", w.Code)
	}
	if w := e.do(t, "GET", "/api/update/status", "", "apikey"); w.Code != http.StatusForbidden {
		t.Fatalf("api key status: %d", w.Code)
	}
	// a session without the CSRF token
	req := httptest.NewRequest("POST", "/api/update/install", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: e.session})
	w := httptest.NewRecorder()
	e.s.router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("no CSRF: %d", w.Code)
	}
	// not JSON, or from another site's page
	for _, h := range []map[string]string{
		{"Content-Type": "text/plain"},
		{"Content-Type": "application/x-www-form-urlencoded"},
		{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"},
		{"Content-Type": "application/json", "Origin": "http://evil.example"},
	} {
		req := httptest.NewRequest("POST", "/api/update/install", strings.NewReader(body))
		for k, v := range h {
			req.Header.Set(k, v)
		}
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: e.session})
		req.Header.Set("X-CSRF-Token", e.csrf)
		w := httptest.NewRecorder()
		e.s.router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%v: %d", h, w.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "update/request")); err == nil {
		t.Fatal("a refused request was written")
	}

	if w := e.do(t, "POST", "/api/update/install", body, "session"); w.Code != http.StatusAccepted {
		t.Fatalf("session: %d %s", w.Code, w.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(data, "update/request")); string(b) != "{\"version\":\"v1.8.0\"}\n" {
		t.Fatalf("request = %q", b)
	}
	w = e.do(t, "GET", "/api/update/status", "", "session")
	var st selfupdate.Status
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil || st.State != "queued" || st.To != "v1.8.0" {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "POST", "/api/update/install", body, "session"); w.Code != http.StatusConflict {
		t.Fatalf("while one waits: %d", w.Code)
	}

	// the updater took it and runs
	_ = os.Remove(filepath.Join(data, "update/request"))
	running := `{"state":"download","from":"v1.6.0","to":"v1.8.0","started_at":"` + nowRFC3339() + `"}`
	if err := os.WriteFile(filepath.Join(data, "update/status.json"), []byte(running), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := e.do(t, "POST", "/api/update/install", `{"version":"v1.7.0"}`, "session"); w.Code != http.StatusConflict {
		t.Fatalf("while one runs: %d", w.Code)
	}
}

func TestUpdateInstallValidates(t *testing.T) {
	e := newHistoryEnv(t)
	withUpdateChecker(t, e)
	data := withSelfUpdater(t, e)
	for _, body := range []string{
		`{"version":"1.8.0"}`,
		`{"version":"v1.9.0"}`,                  // not in the last check
		`{"version":"v1.6.0"}`,                  // running
		`{"version":"v1.5.0","downgrade":true}`, // older: not from the panel
		`{"version":"latest"}`,
		`{"version":"https://example.com/vclu.tar.gz"}`,
		`{"url":"https://example.com/vclu.tar.gz"}`,
		`not json`,
	} {
		if w := e.do(t, "POST", "/api/update/install", body, "session"); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "update/request")); err == nil {
		t.Fatal("a refused request was written")
	}
}

func TestUpdateInstallNeedsAnUpdater(t *testing.T) {
	e := newHistoryEnv(t)
	withUpdateChecker(t, e)
	data := withSelfUpdater(t, e)
	_ = os.Remove(filepath.Join(data, "update/available"))
	if w := e.do(t, "POST", "/api/update/install", `{"version":"v1.8.0"}`, "session"); w.Code != http.StatusBadRequest {
		t.Fatalf("without the units: %d", w.Code)
	}
	w := e.do(t, "GET", "/api/update", "", "session")
	var res struct {
		Install updateInstall `json:"install"`
	}
	if json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Install.Type != "install.sh" || res.Install.Updater || res.Install.Allowed {
		t.Fatalf("install = %s", w.Body)
	}
}

func TestUpdateShowsTheButton(t *testing.T) {
	e := newHistoryEnv(t)
	withUpdateChecker(t, e)
	withSelfUpdater(t, e)
	for auth, allowed := range map[string]bool{"session": true, "apikey": false} {
		w := e.do(t, "GET", "/api/update", "", auth)
		var res struct {
			Install updateInstall `json:"install"`
		}
		if json.Unmarshal(w.Body.Bytes(), &res) != nil || !res.Install.Updater || res.Install.Allowed != allowed {
			t.Fatalf("%s: %s", auth, w.Body)
		}
	}
}

// Docker and dev builds get no button.
func TestUpdateNoButtonInDockerOrDev(t *testing.T) {
	for name, opts := range map[string]selfupdate.Options{
		"docker": {Version: "1.6.0", Getenv: func(k string) string {
			if k == "VCLU_DOCKER" {
				return "1"
			}
			return ""
		}},
		"dev": {Version: "dev", Getenv: func(string) string { return "" }},
	} {
		t.Run(name, func(t *testing.T) {
			e := newHistoryEnv(t)
			withUpdateChecker(t, e)
			data := withSelfUpdater(t, e)
			opts.DataDir, opts.Root = data, filepath.Dir(data) // units there, but not offered
			e.s.SetSelfUpdater(selfupdate.New(opts))
			w := e.do(t, "GET", "/api/update", "", "session")
			var res struct {
				Install updateInstall `json:"install"`
			}
			if json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Install.Allowed || res.Install.Type != map[string]string{"docker": "docker", "dev": "other"}[name] {
				t.Fatalf("install = %s", w.Body)
			}
			if w := e.do(t, "POST", "/api/update/install", `{"version":"v1.8.0"}`, "session"); w.Code != http.StatusBadRequest {
				t.Fatalf("install: %d", w.Code)
			}
		})
	}
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

// A panel without a password still takes only JSON from its own page.
func TestUpdateInstallWithoutPasswordNeedsJSON(t *testing.T) {
	e := newHistoryEnv(t)
	withUpdateChecker(t, e)
	data := withSelfUpdater(t, e)
	if err := writeTestConfig(e.dir, &config.VCLUConfig{}); err != nil {
		t.Fatal(err)
	}
	post := func(ct string) int {
		req := httptest.NewRequest("POST", "/api/update/install", strings.NewReader(`{"version":"v1.8.0"}`))
		req.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		e.s.router.ServeHTTP(w, req)
		return w.Code
	}
	if code := post("text/plain"); code != http.StatusForbidden {
		t.Fatalf("text/plain: %d", code)
	}
	if _, err := os.Stat(filepath.Join(data, "update/request")); err == nil {
		t.Fatal("written from text/plain")
	}
	if code := post("application/json"); code != http.StatusAccepted {
		t.Fatalf("json: %d", code)
	}
}

// The result of an update goes to the bell once, with the release page; reading the status
// again or a restart adds nothing.
func TestUpdateResultInTheBellOnce(t *testing.T) {
	for _, tc := range []struct {
		status, msg, level string
	}{
		{`{"state":"done","result":"done","from":"v1.6.0","to":"v1.8.0","finished_at":"2026-11-29T12:00:00Z"}`, notify.MsgUpdateDone, notify.LevelInfo},
		{`{"state":"rolled_back","result":"rolled_back","from":"v1.6.0","to":"v1.8.0","finished_at":"2026-11-29T12:00:00Z","error":"changes made during the update were discarded"}`, notify.MsgUpdateRolledBack, notify.LevelWarning},
		{`{"state":"restore_failed","result":"restore_failed","from":"v1.6.0","to":"v1.8.0","finished_at":"2026-11-29T12:00:00Z"}`, notify.MsgUpdateRestoreFailed, notify.LevelError},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			e, n := newNotifyEnv(t)
			data := withSelfUpdater(t, e)
			if err := os.WriteFile(filepath.Join(data, "update/status.json"), []byte(tc.status), 0o644); err != nil {
				t.Fatal(err)
			}
			e.s.UpdateStarted(context.Background()) // the new process
			for range 2 {
				if w := e.do(t, "GET", "/api/update/status", "", "session"); w.Code != 200 {
					t.Fatalf("status: %d", w.Code)
				}
			}
			e.s.UpdateStarted(context.Background())
			var got []notify.Entry
			entries, _, _ := n.List()
			for _, en := range entries {
				if en.Source == notify.SourceUpdate && strings.HasPrefix(en.Key, "update-result:") {
					got = append(got, en)
				}
			}
			if len(got) != 1 || got[0].Msg != tc.msg || got[0].Level != tc.level || got[0].Count != 1 ||
				got[0].Params["version"] != "1.8.0" || got[0].Params["from"] != "1.6.0" ||
				got[0].Params["url"] != "https://github.com/Domktorymysli/vclu/releases/tag/v1.8.0" {
				t.Fatalf("bell: %+v", got)
			}
		})
	}
}

// Two results in a row are two entries, each with its own text, even while the first is unread.
func TestUpdateResultsDoNotMerge(t *testing.T) {
	e, n := newNotifyEnv(t)
	data := withSelfUpdater(t, e)
	for _, st := range []string{
		`{"state":"rolled_back","from":"v1.6.0","to":"v1.8.0","finished_at":"2026-11-29T12:00:00Z"}`,
		`{"state":"done","from":"v1.6.0","to":"v1.8.0","finished_at":"2026-11-29T13:00:00Z"}`,
	} {
		if err := os.WriteFile(filepath.Join(data, "update/status.json"), []byte(st), 0o644); err != nil {
			t.Fatal(err)
		}
		if w := e.do(t, "GET", "/api/update/status", "", "session"); w.Code != 200 {
			t.Fatalf("status: %d", w.Code)
		}
	}
	msgs := map[string]int{}
	entries, _, _ := n.List()
	for _, en := range entries {
		if strings.HasPrefix(en.Key, "update-result:") {
			msgs[en.Msg] += en.Count
		}
	}
	if len(msgs) != 2 || msgs[notify.MsgUpdateRolledBack] != 1 || msgs[notify.MsgUpdateDone] != 1 {
		t.Fatalf("bell: %v", msgs)
	}
}

// Without an updater (Docker, a dev build) nothing reaches the bell.
func TestUpdateNoResultWithoutAnUpdater(t *testing.T) {
	e, n := newNotifyEnv(t)
	e.s.SetSelfUpdater(selfupdate.New(selfupdate.Options{DataDir: t.TempDir(), Version: "dev", Getenv: func(string) string { return "1" }}))
	e.s.UpdateStarted(context.Background())
	if w := e.do(t, "GET", "/api/update/status", "", "session"); w.Code != 200 {
		t.Fatalf("status: %d", w.Code)
	}
	if entries, _, _ := n.List(); len(entries) != 0 {
		t.Fatalf("bell: %+v", entries)
	}
}

// Health tells a start of the process by a random boot id, never the version.
func TestHealthHasABootIDNotTheVersion(t *testing.T) {
	e := newHistoryEnv(t)
	e.s.SetVersion("1.8.0")
	w := e.do(t, "GET", "/api/health", "", "")
	var h map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &h) != nil || h["status"] != "ok" || len(h) != 2 {
		t.Fatalf("health: %d %s", w.Code, w.Body)
	}
	if b, _ := h["boot"].(string); len(b) != 16 || strings.Contains(w.Body.String(), "1.8.0") {
		t.Fatalf("health: %s", w.Body)
	}
}
