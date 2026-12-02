package web

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/automation"
)

type automationHost struct{}

func (automationHost) Describe(paths []string) map[string]automation.DeviceInfo {
	out := map[string]automation.DeviceInfo{}
	for _, p := range paths {
		out[p] = automation.DeviceInfo{Name: p, Value: 0.0}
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
