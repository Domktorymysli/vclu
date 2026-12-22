package web

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/logstream"
)

func debugEnv(t *testing.T) (*historyEnv, *logstream.LogStream) {
	t.Helper()
	e := newHistoryEnv(t)
	ls := logstream.NewLogStream(io.Discard, 100)
	e.s.SetLogStream(ls)
	return e, ls
}

func debugState(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var st map[string]any
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &st) != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	return st
}

// "Show debug" keeps debug lines for 15 minutes; only a person in the panel switches it.
func TestDebugKeep_API(t *testing.T) {
	e, ls := debugEnv(t)
	l := log.New(ls, "", 0)

	if st := debugState(t, e.do(t, "GET", "/api/debug/keep", "", "session")); st["on"] != false || st["window_s"] != float64(900) {
		t.Fatalf("default: %v", st)
	}
	l.Println("[DEBUG] before")

	// a POST without the CSRF token, or by API key, changes nothing
	req := httptest.NewRequest("POST", "/api/debug/keep", strings.NewReader(`{"on":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: e.session})
	w := httptest.NewRecorder()
	e.s.router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "CSRF") {
		t.Errorf("POST without CSRF: %d %s", w.Code, w.Body.String())
	}
	if w := e.do(t, "POST", "/api/debug/keep", `{"on":true}`, "apikey"); w.Code != http.StatusForbidden {
		t.Errorf("POST by API key: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/debug/keep", `{}`, "session"); w.Code != http.StatusBadRequest {
		t.Errorf("POST without on: %d", w.Code)
	}
	if !ls.DebugUntil().IsZero() {
		t.Fatal("refused POSTs started the window")
	}

	st := debugState(t, e.do(t, "POST", "/api/debug/keep", `{"on":true}`, "session"))
	if left, _ := st["left_s"].(float64); st["on"] != true || left < 890 || left > 900 || st["until"] == nil {
		t.Fatalf("after on: %v", st)
	}
	l.Println("[DEBUG] during")
	if st := debugState(t, e.do(t, "POST", "/api/debug/keep", `{"on":false}`, "session")); st["on"] != false {
		t.Fatalf("after off: %v", st)
	}
	l.Println("[DEBUG] after")

	var got []string
	for _, en := range ls.GetHistory() {
		got = append(got, en.Message)
	}
	if strings.Join(got, ",") != "[DEBUG] during" {
		t.Errorf("buffer %q", got)
	}
}

// At log level debug the button is off: debug is kept anyway.
func TestDebugKeep_Always(t *testing.T) {
	e, ls := debugEnv(t)
	_ = ls.SetLevel("debug")
	if st := debugState(t, e.do(t, "GET", "/api/debug/keep", "", "session")); st["always"] != true {
		t.Errorf("at level debug: %v", st)
	}
}

// The page has the button and the level filter starts at info.
func TestDebugPage_ShowDebugAndLevel(t *testing.T) {
	e, _ := debugEnv(t)
	body := e.do(t, "GET", "/debug?lang=pl", "", "session").Body.String()
	for _, want := range []string{`id="showDebugBtn"`, `data-on="Pokaż debug"`, `id="debugLeft"`,
		`<option value="info" selected>`, `<option value="debug">`, `src="/static/js/debug.js?v=`} {
		if !strings.Contains(body, want) {
			t.Errorf("debug page without %s", want)
		}
	}
}

// debug.js: the level filter shows that level and above, the button shows the time left.
func TestDebugPage_Script(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	st := filepath.Join(dir, "state.json")
	if err := os.WriteFile(st, []byte(`{"on":true,"left_s":754,"always":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/debug_console.js", "../../web/static/js/debug.js", st).Output()
	if err != nil {
		t.Fatalf("node: %v %s", err, out)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	want := map[string]any{
		"visible_info":    "info,warning,error,other",
		"visible_debug":   "debug,info,warning,error,other",
		"visible_warning": "warning,error",
		"visible_error":   "error",
		"visible_":        "debug,info,warning,error,other",
		// the tag decides: a [DEBUG] line saying "error" is debug, a [WARN] tag warning
		"levels": "debug,warning,error,info",
		"left":   "0:00,0:59,15:00",
		"button": "Hide debug|12:34|btn-warning",
		"off":    "Show debug||btn-outline-secondary",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}
