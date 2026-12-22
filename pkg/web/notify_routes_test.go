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

// Topics on the page: vclu's, the plugins that send and those seen, with their counters and mutes;
// a mute is set and lifted with the panel's session only, for 1, 8, 24 hours or until unmuted.
func TestNotifyTopicsAndMuteAPI(t *testing.T) {
	e := newHistoryEnv(t)
	rs := notify.NewRouteStore(notify.RoutesPath(e.dir), nil)
	e.s.SetNotifyRoutes(rs, func(string) (string, error) { return "[]", nil })
	rs.SetMembers([]notify.Member{{User: "cloud:1", Name: "Tytus", Role: "owner"}})
	rs.SetRegistry(nil, []string{"@jan/pralka"})
	rs.Plan(notify.PlanRequest{Topic: "calendar:smieci", Label: "Śmieci"})
	rs.Count("plugin:@jan/pralka", notify.EventSent, "")
	rs.Count("plugin:@jan/pralka", notify.EventFailed, "push")

	for _, c := range []struct{ method, auth string }{{"POST", "apikey"}, {"DELETE", "apikey"}, {"POST", ""}} {
		if w := e.do(t, c.method, "/api/notify/mute", `{"topic":"general","for":"1h"}`, c.auth); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Errorf("%s with %q: %d", c.method, c.auth, w.Code)
		}
	}
	for _, bad := range []string{`{"topic":"general","for":"2h"}`, `{"topic":"x:y","for":"1h"}`, `{"for":"1h"}`, `{"topic":"general"}`} {
		if w := e.do(t, "POST", "/api/notify/mute", bad, "session"); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, w.Code, w.Body)
		}
	}
	if len(rs.Mutes()) != 0 {
		t.Fatalf("a refused mute was kept: %v", rs.Mutes())
	}
	w := e.do(t, "POST", "/api/notify/mute", `{"topic":"plugin:@jan/pralka","for":"8h"}`, "session")
	var v NotifyRoutesView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var ids []string
	for _, tp := range v.Topics {
		ids = append(ids, tp.Kind+"="+tp.ID)
	}
	if strings.Join(ids, ",") != "general=general,system=system:maxOn,calendar=calendar:smieci,plugin=plugin:@jan/pralka" {
		t.Errorf("topics %v", ids)
	}
	if p := v.Topics[3]; p.Plugin != "@jan/pralka" || p.MutedUntil == "" || p.Counts == nil || p.Counts.Sent.Day != 1 ||
		p.Counts.Failed["push"].Day != 1 || v.Topics[2].Label != "Śmieci" || v.CountersSince.IsZero() {
		t.Errorf("view %+v", v.Topics)
	}
	if !rs.Plan(notify.PlanRequest{Plugin: "@jan/pralka", Priority: "high"}).Muted {
		t.Error("not muted")
	}
	if w := e.do(t, "POST", "/api/notify/mute", `{"topic":"dom","for":"forever"}`, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mutedUntil":"forever"`) {
		t.Errorf("forever: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "DELETE", "/api/notify/mute", `{"topic":"plugin:@jan/pralka"}`, "session"); w.Code != http.StatusOK {
		t.Errorf("unmute: %d", w.Code)
	}
	if m := rs.Mutes(); len(m) != 1 || m["dom"] != notify.MuteForever {
		t.Errorf("mutes %v", m)
	}
	// a person's topics off are saved with the routes and checked
	body := `{"people":[{"id":"cloud:1","normal":["push"],"high":["push"],"topicsOff":["dom","calendar:smieci"]}]}`
	if w := e.do(t, "PUT", "/api/notify/routes", body, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"topicsOff":["dom","calendar:smieci"]`) {
		t.Errorf("save topics: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "PUT", "/api/notify/routes", `{"people":[{"id":"cloud:1","normal":[],"high":[],"topicsOff":["x:y"]}]}`, "session"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not a topic") {
		t.Errorf("bad topic: %d %s", w.Code, w.Body)
	}
}
