package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/notify"
)

const tgCh = "@vclu/telegram:telegram"

// The Powiadomienia page's API: the panel's session only, the cloud's members with their
// defaults, the plugins' channels and senders, and a save checked before it is kept.
func TestNotifyRoutesAPI(t *testing.T) {
	e := newHistoryEnv(t)
	if w := e.do(t, "GET", "/api/notify/routes", "", "session"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("without routes: %d", w.Code)
	}
	rs := notify.NewRouteStore(notify.RoutesPath(e.dir), nil)
	var checked string
	e.s.SetNotifyRoutes(rs, func(js string) (string, error) {
		checked = js
		if strings.Contains(js, `"address":"abc"`) {
			return `[{"person":"cloud:2","channel":"` + tgCh + `"}]`, nil
		}
		return "[]", nil
	})
	rs.SetMembers([]notify.Member{{User: "cloud:1", Name: "Tytus", Role: "owner"}, {User: "cloud:2", Name: "Anna", Role: "member"}})
	rs.SetRegistry([]notify.Channel{{ID: tgCh, Plugin: "@vclu/telegram", Label: "Telegram", AddressLabel: "Chat id"}}, []string{"@jan/pralka"})

	for _, c := range []struct{ method, auth string }{{"GET", "apikey"}, {"PUT", "apikey"}, {"GET", ""}} {
		if w := e.do(t, c.method, "/api/notify/routes", `{"people":[]}`, c.auth); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Errorf("%s with %q: %d", c.method, c.auth, w.Code)
		}
	}
	w := e.do(t, "GET", "/api/notify/routes", "", "session")
	var v NotifyRoutesView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(v.People) != 2 || v.People[0].Name != "Tytus" || v.People[0].Routed || strings.Join(v.People[0].High, ",") != "push" ||
		len(v.Channels) != 2 || !v.Channels[0].Builtin || v.Channels[1].Label != "Telegram" ||
		len(v.Senders) != 1 || !v.Senders[0].Default || !v.Senders[0].Running || !v.MembersKnown {
		t.Errorf("view %+v", v)
	}

	body := `{"people":[{"id":"cloud:2","normal":["` + tgCh + `"],"high":["push","` + tgCh + `"],"addresses":{"` + tgCh + `":"555"}},
		{"id":"contact:mama","name":"Mama","normal":[],"high":["@vclu/sms:sms"],"addresses":{"@vclu/sms:sms":"+48600"}}],
		"senders":{"@jan/pralka":["cloud:2"]}}`
	if w := e.do(t, "PUT", "/api/notify/routes", body, "session"); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(checked, `"address":"555"`) {
		t.Errorf("addresses not checked: %s", checked)
	}
	if got := rs.Plan(notify.PlanRequest{Plugin: "@jan/pralka"}); got.Push != nil || len(got.Sends) != 1 || got.Sends[0].Address != "555" {
		t.Errorf("plan after save %+v", got)
	}
	w = e.do(t, "GET", "/api/notify/routes", "", "session")
	if s := w.Body.String(); !strings.Contains(s, `"missing":true`) || !strings.Contains(s, `"id":"contact:mama"`) {
		t.Errorf("a channel not running stays listed, a contact too: %s", s)
	}

	for bad, want := range map[string]string{
		`{"people":[{"id":"cloud:2","normal":[],"high":[],"addresses":{"` + tgCh + `":"abc"}}]}`: "does not fit",
		`{"people":[{"id":"anna","normal":[],"high":[]}]}`:                                       "not a person",
		`{"people":[],"extra":1}`: "unknown field",
		`{"people":[{"id":"contact:x","name":"X","normal":["push"],"high":[]}]}`: "push is for members",
	} {
		if w := e.do(t, "PUT", "/api/notify/routes", bad, "session"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s, want %q", bad, w.Code, w.Body, want)
		}
	}
	if got := rs.Routes(); len(got.People) != 2 {
		t.Errorf("a refused save changed the routes: %+v", got)
	}
	if w := e.do(t, "GET", "/notifications", "", "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `/static/js/notifications.js`) {
		t.Errorf("page: %d", w.Code)
	}
}
