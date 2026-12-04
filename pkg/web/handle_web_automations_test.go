package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/config"
)

type automationHost struct{}

func (automationHost) Describe(paths []string) map[string]automation.DeviceInfo {
	out := map[string]automation.DeviceInfo{}
	for _, p := range paths {
		out[p] = automation.DeviceInfo{Name: p, Value: 0.0, AppSwitch: true}
	}
	return out
}

func (automationHost) Apply(string, automation.Intent) error { return nil }

func withAutomations(t *testing.T, e *historyEnv) *[]automation.Event {
	t.Helper()
	var events []automation.Event
	eng, err := automation.New(automation.Options{
		Dir: filepath.Join(e.dir, "automations"), Host: automationHost{},
		Access:  func(string, string) string { return automation.LevelFull },
		OnEvent: func(ev automation.Event) { events = append(events, ev) },
	})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go eng.Run(stop)
	t.Cleanup(func() { close(stop) })
	e.s.SetAutomations(eng)
	if err := config.SetAutomations(e.dir, true, true); err != nil {
		t.Fatal(err)
	}
	return &events
}

const ganekCode = `local czujnik = device("CLU1->DIN0001")
on(czujnik, function(v) notify("ruch") end)
`

func body(m map[string]any) string {
	b, _ := json.Marshal(m)
	return string(b)
}

// The editor's automations/ folder saves through the engine and holds <id>.lua files only.
func TestEditorAutomations(t *testing.T) {
	e := newHistoryEnv(t)
	events := withAutomations(t, e)

	w := e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": ganekCode}), "session")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"simulation"`) {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "GET", "/api/editor/tree", "", "session"); !strings.Contains(w.Body.String(), `"automations/ganek.lua"`) {
		t.Fatalf("tree: %s", w.Body)
	}
	if w := e.do(t, "GET", "/api/editor/file/automations/ganek.lua", "", "session"); !strings.Contains(w.Body.String(), "device(") {
		t.Fatalf("read: %s", w.Body)
	}
	// A new file starts off; turning it on is the owner's step on the Automations page.
	if w := e.do(t, "POST", "/api/automations/ganek/toggle", `{"enabled":true}`, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"on"`) {
		t.Fatalf("toggle: %d %s", w.Code, w.Body)
	}
	// Saving keeps it on.
	w = e.do(t, "PUT", "/api/editor/file/automations/ganek.lua", body(map[string]any{"content": ganekCode + "-- ok\n"}), "session")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"enabled":true`) {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	// A broken save is kept, turned off, with the reason.
	w = e.do(t, "PUT", "/api/editor/file/automations/ganek.lua", body(map[string]any{"content": "while true do end"}), "session")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "while loops") || !strings.Contains(w.Body.String(), `"enabled":false`) {
		t.Fatalf("broken save: %d %s", w.Code, w.Body)
	}

	for _, p := range []string{"automations/../modules/x.lua", "automations/sub/x.lua", "automations/X.lua", "automations/x.txt"} {
		w := e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": p, "content": ganekCode}), "session")
		if w.Code == http.StatusOK {
			t.Errorf("created %s", p)
		}
	}
	if w := e.do(t, "POST", "/api/editor/rename", body(map[string]any{"oldPath": "automations/ganek.lua", "newPath": "modules/ganek.lua"}), "session"); w.Code == http.StatusOK {
		t.Error("renamed out of automations/")
	}

	w = e.do(t, "DELETE", "/api/editor/file/automations/ganek.lua", "", "session")
	if w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	var got []string
	for _, ev := range *events {
		got = append(got, ev.Action+" "+ev.Actor)
	}
	want := "created user:tytus|enabled user:tytus|changed user:tytus|changed user:tytus|disabled user:tytus|deleted user:tytus"
	if strings.Join(got, "|") != want {
		t.Fatalf("events %v", got)
	}
}

// The Automations page: list, trash and restore, as the signed-in person.
func TestAutomationsPageAPI(t *testing.T) {
	e := newHistoryEnv(t)
	withAutomations(t, e)
	e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": ganekCode}), "session")

	var list struct {
		Automations []automation.Summary `json:"automations"`
		Trash       []struct {
			Name      string `json:"name"`
			DeletedBy string `json:"deleted_by"`
			Author    string `json:"author"`
		} `json:"trash"`
	}
	read := func() {
		t.Helper()
		w := e.do(t, "GET", "/api/automations", "", "session")
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatalf("%v %s", err, w.Body)
		}
	}
	read()
	if len(list.Automations) != 1 || list.Automations[0].Author != "user:tytus" || list.Automations[0].Created.IsZero() {
		t.Fatalf("list %+v", list.Automations)
	}
	if w := e.do(t, "DELETE", "/api/automations/ganek", "", "session"); w.Code != http.StatusOK {
		t.Fatalf("delete %d", w.Code)
	}
	read()
	if len(list.Automations) != 0 || len(list.Trash) != 1 || list.Trash[0].DeletedBy != "user:tytus" {
		t.Fatalf("trash %+v", list)
	}
	if w := e.do(t, "POST", "/api/automations/trash/"+list.Trash[0].Name+"/restore", "", "session"); w.Code != http.StatusOK {
		t.Fatalf("restore %d %s", w.Code, w.Body)
	}
	read()
	if len(list.Automations) != 1 || list.Automations[0].Enabled {
		t.Fatalf("restored %+v", list.Automations)
	}
	if w := e.do(t, "POST", "/api/automations/trash/..%2Fx/restore", "", "session"); w.Code == http.StatusOK {
		t.Error("restored a bad name")
	}
	if w := e.do(t, "GET", "/automations?lang=pl", "", "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Kosz") {
		t.Fatalf("page %d", w.Code)
	}
	if w := e.do(t, "GET", "/api/automations", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", w.Code)
	}
}

// Changing or deleting a bot has its automations checked again.
func TestBotChangeChecksAutomations(t *testing.T) {
	e := newHistoryEnv(t)
	calls := 0
	e.s.OnAccessChange(func() { calls++ })
	w := e.do(t, "POST", "/api/mcp/bots", `{"name":"Agent","profiles":["full-access"]}`, "session")
	if w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var created struct {
		Bot struct {
			ID string `json:"id"`
		} `json:"bot"`
		ID string `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	id := created.Bot.ID
	if id == "" {
		id = created.ID
	}
	if w := e.do(t, "PUT", "/api/mcp/bots/"+id, `{"name":"Agent","profiles":[]}`, "session"); w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "DELETE", "/api/mcp/bots/"+id, "", "session"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if calls != 2 {
		t.Fatalf("checks: %d", calls)
	}
}

// busyAutomations gives the panel an engine on the same folder that never takes a question:
// each read answers ErrBusy after the engine's wait.
func busyAutomations(t *testing.T, e *historyEnv) {
	t.Helper()
	eng, err := automation.New(automation.Options{Dir: filepath.Join(e.dir, "automations"), Host: automationHost{}})
	if err != nil {
		t.Fatal(err)
	}
	e.s.SetAutomations(eng)
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Without the engine automations/ is no folder of the editor and the page's API is off.
func TestAutomationsOff(t *testing.T) {
	e := newHistoryEnv(t)
	if w := e.do(t, "GET", "/api/editor/tree", "", "session"); !strings.Contains(w.Body.String(), `"automations":null`) {
		t.Fatalf("tree: %s", w.Body)
	}
	for _, c := range []struct{ method, url, body string }{
		{"GET", "/api/editor/file/automations/ganek.lua", ""},
		{"POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": ganekCode})},
		{"PUT", "/api/editor/file/automations/ganek.lua", body(map[string]any{"content": ganekCode})},
		{"DELETE", "/api/editor/file/automations/ganek.lua", ""},
	} {
		if w := e.do(t, c.method, c.url, c.body, "session"); w.Code != http.StatusForbidden {
			t.Errorf("editor %s: %d %s", c.method, w.Code, w.Body)
		}
	}
	if exists(filepath.Join(e.dir, "automations", "ganek.lua")) {
		t.Fatal("written past the engine")
	}
	if w := e.do(t, "GET", "/api/automations", "", "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"enabled":false`) {
		t.Errorf("GET /api/automations: %d %s", w.Code, w.Body)
	}
	for _, c := range []struct{ method, url, body string }{
		{"GET", "/api/automations/ganek", ""},
		{"POST", "/api/automations/ganek/toggle", `{"enabled":true}`},
		{"DELETE", "/api/automations/ganek", ""},
		{"POST", "/api/automations/trash/ganek.20261202-180000/restore", ""},
		{"POST", "/api/automations/pause", `{"paused":true}`},
	} {
		if w := e.do(t, c.method, c.url, c.body, "session"); w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s: %d", c.method, c.url, w.Code)
		}
	}
}

// The editor creates only a new file, saves and deletes only an existing one, and keeps
// nothing the engine refuses.
func TestEditorAutomationRefusals(t *testing.T) {
	e := newHistoryEnv(t)
	withAutomations(t, e)
	if w := e.do(t, "GET", "/api/editor/file/automations/ganek.lua", "", "session"); w.Code != http.StatusNotFound {
		t.Fatalf("read a missing one: %d", w.Code)
	}
	if w := e.do(t, "PUT", "/api/editor/file/automations/ganek.lua", body(map[string]any{"content": ganekCode}), "session"); w.Code != http.StatusNotFound {
		t.Fatalf("save a missing one: %d", w.Code)
	}
	if w := e.do(t, "DELETE", "/api/editor/file/automations/ganek.lua", "", "session"); w.Code != http.StatusNotFound {
		t.Fatalf("delete a missing one: %d", w.Code)
	}
	big := strings.Repeat("-- x\n", 4000)
	if w := e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": big}), "session"); w.Code != http.StatusBadRequest {
		t.Fatalf("too long: %d %s", w.Code, w.Body)
	}
	if exists(filepath.Join(e.dir, "automations", "ganek.lua")) {
		t.Fatal("kept a refused file")
	}
	e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": ganekCode}), "session")
	if w := e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": "-- other"}), "session"); w.Code != http.StatusConflict {
		t.Fatalf("create over one: %d", w.Code)
	}
	if w := e.do(t, "PUT", "/api/editor/file/automations/ganek.lua", body(map[string]any{"content": big}), "session"); w.Code != http.StatusBadRequest {
		t.Fatalf("save too long: %d", w.Code)
	}
	if w := e.do(t, "GET", "/api/editor/file/automations/ganek.lua", "", "session"); !strings.Contains(w.Body.String(), "notify(") {
		t.Fatalf("code after refusals: %s", w.Body)
	}
	if w := e.do(t, "GET", "/api/editor/file/automations/Ganek.lua", "", "session"); w.Code != http.StatusForbidden {
		t.Fatalf("a bad name: %d", w.Code)
	}
}

// The page's API: details, switching, pausing all and restoring need a known id, a body and a
// free id.
func TestAutomationsPageRefusals(t *testing.T) {
	e := newHistoryEnv(t)
	events := withAutomations(t, e)
	e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": ganekCode}), "session")

	var d automation.Detail
	w := e.do(t, "GET", "/api/automations/ganek", "", "session")
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || w.Code != http.StatusOK || d.Code != ganekCode {
		t.Fatalf("details: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "GET", "/api/automations/nope", "", "session"); w.Code != http.StatusNotFound {
		t.Fatalf("details of a missing one: %d", w.Code)
	}
	for _, b := range []string{"", "{}", `{"enabled":"yes"}`} {
		if w := e.do(t, "POST", "/api/automations/ganek/toggle", b, "session"); w.Code != http.StatusBadRequest {
			t.Errorf("toggle %q: %d", b, w.Code)
		}
	}
	if w := e.do(t, "POST", "/api/automations/nope/toggle", `{"enabled":true}`, "session"); w.Code != http.StatusNotFound {
		t.Fatalf("toggle a missing one: %d", w.Code)
	}
	if w := e.do(t, "DELETE", "/api/automations/nope", "", "session"); w.Code != http.StatusNotFound {
		t.Fatalf("delete a missing one: %d", w.Code)
	}

	if w := e.do(t, "POST", "/api/automations/pause", "{}", "session"); w.Code != http.StatusBadRequest {
		t.Fatalf("pause without paused: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/automations/pause", `{"paused":true}`, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"paused_all":true`) {
		t.Fatalf("pause: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "GET", "/api/automations", "", "session"); !strings.Contains(w.Body.String(), `"paused_all":true`) || !strings.Contains(w.Body.String(), `"by":"user:tytus"`) {
		t.Fatalf("list while paused: %s", w.Body)
	}
	if w := e.do(t, "POST", "/api/automations/pause", `{"paused":false}`, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"paused_all":false`) {
		t.Fatalf("resume: %d %s", w.Code, w.Body)
	}

	e.do(t, "DELETE", "/api/automations/ganek", "", "session")
	e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": ganekCode}), "session")
	var list struct {
		Trash []struct {
			Name string `json:"name"`
		} `json:"trash"`
	}
	_ = json.Unmarshal(e.do(t, "GET", "/api/automations", "", "session").Body.Bytes(), &list)
	if len(list.Trash) != 1 {
		t.Fatalf("trash %+v", list)
	}
	if w := e.do(t, "POST", "/api/automations/trash/"+list.Trash[0].Name+"/restore", "", "session"); w.Code != http.StatusConflict {
		t.Fatalf("restore over a live id: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/automations/trash/ganek.20200101-000000/restore", "", "session"); w.Code != http.StatusNotFound {
		t.Fatalf("restore a missing one: %d", w.Code)
	}
	var got []string
	for _, ev := range *events {
		got = append(got, ev.Action)
	}
	if want := "created|paused|resumed|deleted|created"; strings.Join(got, "|") != want {
		t.Fatalf("events %v", got)
	}
}

// A busy engine answers the page's details with 503 and leaves the editor's folder empty, without
// holding the read of a file.
func TestAutomationsBusy(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the engine's read timeout")
	}
	e := newHistoryEnv(t)
	withAutomations(t, e)
	e.do(t, "POST", "/api/editor/file", body(map[string]any{"path": "automations/ganek.lua", "content": ganekCode}), "session")
	busyAutomations(t, e)

	if w := e.do(t, "GET", "/api/editor/file/automations/ganek.lua", "", "session"); w.Code != http.StatusOK {
		t.Fatalf("read on a busy engine: %d", w.Code)
	}
	var wg sync.WaitGroup
	codes := make([]int, 3)
	bodies := make([]string, 3)
	for i, url := range []string{"/api/automations/ganek", "/api/automations", "/api/editor/tree"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := e.do(t, "GET", url, "", "session")
			codes[i], bodies[i] = w.Code, w.Body.String()
		}()
	}
	wg.Wait()
	if codes[0] != http.StatusServiceUnavailable {
		t.Errorf("details: %d", codes[0])
	}
	if codes[1] != http.StatusServiceUnavailable {
		t.Errorf("list: %d", codes[1])
	}
	if codes[2] != http.StatusOK || strings.Contains(bodies[2], "ganek.lua") || !strings.Contains(bodies[2], `"path":"automations"`) {
		t.Errorf("tree: %d %s", codes[2], bodies[2])
	}
}
