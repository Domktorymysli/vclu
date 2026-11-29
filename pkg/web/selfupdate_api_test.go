package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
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
