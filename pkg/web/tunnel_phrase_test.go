package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
)

const kanapaCode = `local lampa, czujnik = device("CLU1->DOU0001"), device("CLU1->DIN0001")
phrase({"zapal kanapa", "zapal kanapę"}, function() set(lampa, 1) end)
`

// phraseEnv is a home with cloud:12 in it, whose levels are levels (full when not there).
func phraseEnv(t *testing.T, levels map[string]string) (*historyEnv, http.Handler, *[]automation.Event) {
	t.Helper()
	e := newHistoryEnv(t)
	tunnel := e.s.TunnelHandler()
	events := withAutomations(t, e)
	level := func(_, path string) string {
		if l, ok := levels[path]; ok {
			return l
		}
		return automation.LevelFull
	}
	e.s.SetAutomationLevel(level)
	e.s.SetAutomationViewer(func(actor, path string) bool { return level(actor, path) != automation.LevelHidden })
	e.s.SetLocalAccess(newLocal(t, t.TempDir()))
	e.s.local.SetMembers(members(1, "member"))
	if _, err := e.s.automations.Put(automation.Spec{ID: "kanapa", Code: kanapaCode, Text: "Światło przy kanapie"}, "user:tytus", true, false, nil); err != nil {
		t.Fatal(err)
	}
	return e, tunnel, events
}

// sayAs returns the status and the raw answer.
func sayAs(t *testing.T, h http.Handler, actor, text string) (int, string) {
	t.Helper()
	var raw json.RawMessage
	code := tunnelAs(t, h, actor, "POST", proto.PathAutomationPhrase, body(map[string]any{"text": text}), &raw)
	return code, string(raw)
}

// What a member says runs another's automation and answers with the run; the history gets who.
func TestTunnelPhraseRuns(t *testing.T) {
	e, tunnel, events := phraseEnv(t, map[string]string{})
	var res proto.AutomationPhraseResult
	if code := tunnelAs(t, tunnel, "cloud:12", "POST", proto.PathAutomationPhrase, `{"text":"Zapal kanapę!"}`, &res); code != http.StatusOK ||
		!res.Matched || res.Reason != "" || res.ID != "kanapa" || res.Name != "Światło przy kanapie" || res.Run == nil {
		t.Fatalf("%d %+v", code, res)
	}
	if eff := res.Run.Effects; len(eff) != 1 || eff[0].Name != "CLU1->DOU0001" || eff[0].Result != "ok" || res.Run.Cause != "phrase zapal kanapę" {
		t.Fatalf("run %+v", res.Run)
	}
	if last := (*events)[len(*events)-1]; last.Action != "ran" || last.Actor != "cloud:12" {
		t.Fatalf("event %+v", last)
	}
	var one proto.Automation
	tunnelAs(t, tunnel, "cloud:12", "GET", proto.PathAutomations+"/kanapa", "", &one)
	if strings.Join(one.Phrases, "|") != "zapal kanapa|zapal kanapę" {
		t.Fatalf("phrases %v", one.Phrases)
	}

	if err := e.s.automations.PauseAll(true, "user:tytus"); err != nil {
		t.Fatal(err)
	}
	if code, raw := sayAs(t, tunnel, "cloud:12", "zapal kanapa"); code != http.StatusOK || raw != `{"matched":true,"reason":"paused","id":"kanapa","name":"Światło przy kanapie"}` {
		t.Fatalf("paused: %d %s", code, raw)
	}
	e.s.automations.SetOn(false, "user:tytus")
	var off proto.AutomationError
	if code := tunnelAs(t, tunnel, "cloud:12", "POST", proto.PathAutomationPhrase, `{"text":"zapal kanapa"}`, &off); code != http.StatusServiceUnavailable || off.Error != proto.AutomationErrOff {
		t.Fatalf("off: %d %+v", code, off)
	}
}

// A member who may not use every device gets, to the byte, the answer to an unknown phrase.
func TestTunnelPhraseNotAllowed(t *testing.T) {
	levels := map[string]string{}
	e, tunnel, _ := phraseEnv(t, levels)
	unknown, want := sayAs(t, tunnel, "cloud:12", "otwórz sezam")
	if unknown != http.StatusOK || want != `{"matched":false}` {
		t.Fatalf("unknown phrase: %d %s", unknown, want)
	}
	for _, l := range []string{automation.LevelReadonly, automation.LevelHidden, ""} {
		levels["CLU1->DOU0001"] = l
		if code, raw := sayAs(t, tunnel, "cloud:12", "zapal kanapa"); code != unknown || raw != want {
			t.Errorf("level %q: %d %s", l, code, raw)
		}
	}
	if d, _ := e.s.automations.Get("kanapa"); d.LastRun != nil {
		t.Fatalf("it ran: %+v", d.LastRun)
	}
}

// Someone not in the home gets nothing; without a members list nobody is known, also for an
// automation with no device to check.
func TestTunnelPhraseStrangers(t *testing.T) {
	e, tunnel, _ := phraseEnv(t, map[string]string{})
	if _, err := e.s.automations.Put(automation.Spec{ID: "pies", Code: `phrase({"pies nakarmiony"}, function() notify("ok") end)`}, "user:tytus", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if code, raw := sayAs(t, tunnel, "cloud:99", "pies nakarmiony"); code != http.StatusNotFound || raw != "" {
		t.Fatalf("a stranger: %d %s", code, raw)
	}
	if code, raw := sayAs(t, tunnel, "cloud:12", "pies nakarmiony"); code != http.StatusOK || !strings.Contains(raw, `"matched":true`) {
		t.Fatalf("a member: %d %s", code, raw)
	}
	e.s.SetLocalAccess(newLocal(t, t.TempDir())) // no list yet
	if code, raw := sayAs(t, tunnel, "cloud:12", "pies nakarmiony"); code != http.StatusOK || raw != `{"matched":false}` {
		t.Fatalf("no list: %d %s", code, raw)
	}
	e.s.SetLocalAccess(nil)
	if code, raw := sayAs(t, tunnel, "cloud:12", "pies nakarmiony"); code != http.StatusOK || raw != `{"matched":false}` {
		t.Fatalf("no local access: %d %s", code, raw)
	}
}

func TestTunnelPhraseInvalid(t *testing.T) {
	_, tunnel, _ := phraseEnv(t, map[string]string{})
	for name, raw := range map[string]string{
		"not JSON":  `{"text":`,
		"no text":   `{}`,
		"blank":     `{"text":"  "}`,
		"long text": body(map[string]any{"text": strings.Repeat("ą", maxAutomationText+1)}),
		"huge body": body(map[string]any{"text": "zapal kanapa", "x": strings.Repeat("x", remoteBodyMax)}),
	} {
		var bad proto.AutomationError
		if code := tunnelAs(t, tunnel, "cloud:12", "POST", proto.PathAutomationPhrase, raw, &bad); code != http.StatusBadRequest || bad.Error != proto.AutomationErrInvalid {
			t.Errorf("%s: %d %+v", name, code, bad)
		}
	}
	// "phrase" stays a valid id of an automation.
	if code := tunnelAs(t, tunnel, "cloud:12", "GET", proto.PathAutomations+"/phrase", "", nil); code != http.StatusNotFound {
		t.Errorf("an automation called phrase: %d", code)
	}
}

// A taken phrase is 409 phrase_taken on put, dry run and enabling; the automation that has it
// is named only to a member who sees it, always to the panel.
func TestTunnelPhraseTaken(t *testing.T) {
	levels := map[string]string{}
	e, tunnel, _ := phraseEnv(t, levels)
	put := proto.AutomationPut{ID: "sofa", Code: `phrase({"ZAPAL kanapa"}, function() notify("x") end)`, Text: "Sofa", Kind: proto.AutomationStanding}
	taken := func(method, path string, p any, named bool) {
		t.Helper()
		raw, _ := json.Marshal(p)
		var bad proto.AutomationError
		if code := tunnelAs(t, tunnel, "cloud:12", method, path, string(raw), &bad); code != http.StatusConflict || bad.Error != proto.AutomationErrPhraseTaken {
			t.Fatalf("%s %s: %d %+v", method, path, code, bad)
		}
		if strings.Contains(bad.Message, "Światło przy kanapie") != named || strings.Contains(bad.Message, "(kanapa)") != named {
			t.Errorf("%s %s: named %v: %s", method, path, named, bad.Message)
		}
	}
	taken("POST", proto.PathAutomations, put, true)
	dry := put
	dry.DryRun = true
	taken("POST", proto.PathAutomations, dry, true)
	levels["CLU1->DOU0001"] = automation.LevelHidden
	taken("POST", proto.PathAutomations, put, false)

	a := e.s.automations
	if err := a.SetEnabled("kanapa", false, "user:tytus"); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(put)
	if code := tunnelAs(t, tunnel, "cloud:12", "POST", proto.PathAutomations, string(raw), nil); code != http.StatusOK {
		t.Fatalf("a freed phrase: %d", code)
	}
	if err := a.SetEnabled("sofa", false, "cloud:12"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetEnabled("kanapa", true, "user:tytus"); err != nil {
		t.Fatal(err)
	}
	taken("PATCH", proto.PathAutomations+"/sofa", map[string]any{"enabled": true}, false)

	if w := e.do(t, "POST", "/api/automations/sofa/toggle", `{"enabled":true}`, "session"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "(kanapa)") {
		t.Errorf("the panel: %d %s", w.Code, w.Body)
	}
}
