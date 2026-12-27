package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/notify"
)

const tgCh = "@vclu/telegram:rodzina"

// notifyEnv: a server with routes, Lua's registry and a test that records what it was asked.
func notifyEnv(t *testing.T) (*historyEnv, *notify.RouteStore, *[]string) {
	t.Helper()
	e := newHistoryEnv(t)
	rs := notify.NewRouteStore(notify.RoutesPath(e.dir), nil)
	var tests []string
	e.s.SetNotifyRoutes(rs, func(channel, title string) (string, error) {
		tests = append(tests, channel+"|"+title)
		if channel == "email" {
			return `{"ok":false,"error":"smtp timeout"}`, nil
		}
		return `{"ok":true}`, nil
	})
	rs.SetRegistry(notify.Registry{
		Channels: []notify.Channel{{ID: tgCh, Label: "Telegram: rodzina", Owner: notify.OwnerPlugin, Plugin: "@vclu/telegram"},
			{ID: "email", Label: "E-mail Tytusa", Owner: notify.OwnerModule, Module: "powiadomienia.lua"}},
		Plugins: []string{"@jan/pralka"},
		Code:    map[string][]notify.Route{"alarm": {{Channel: "push"}, {Channel: "email", High: true}}},
	})
	return e, rs, &tests
}

// The Powiadomienia page's API: the panel's session only; channels with their owners and
// counters, senders with the code's, the page's and the effective route; a save checked first.
func TestNotifyRoutesAPI(t *testing.T) {
	e := newHistoryEnv(t)
	if w := e.do(t, "GET", "/api/notify/routes", "", "session"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("without routes: %d", w.Code)
	}
	e, rs, _ := notifyEnv(t)
	rs.Count("alarm", notify.EventSent, "", "")
	rs.Count("alarm", notify.EventFailed, "email", "smtp timeout")
	rs.Count("alarm", notify.EventDelivered, "push", "")

	for _, c := range []struct{ method, path, auth string }{{"GET", "/api/notify/routes", "apikey"}, {"PUT", "/api/notify/routes", "apikey"},
		{"GET", "/api/notify/routes", ""}, {"POST", "/api/notify/test", "apikey"}} {
		if w := e.do(t, c.method, c.path, `{"senders":{}}`, c.auth); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with %q: %d", c.method, c.path, c.auth, w.Code)
		}
	}
	w := e.do(t, "GET", "/api/notify/routes", "", "session")
	var v NotifyRoutesView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var chans []string
	for _, c := range v.Channels {
		chans = append(chans, c.ID+"/"+c.Owner)
	}
	if strings.Join(chans, " ") != "push/builtin push:admins/builtin "+tgCh+"/plugin email/module" {
		t.Errorf("channels %v", chans)
	}
	if em := v.Channels[3]; em.Module != "powiadomienia.lua" || em.Counts == nil || em.Counts.LastError != "smtp timeout" || v.Channels[0].Counts.Sent.Day != 1 {
		t.Errorf("email %+v", em)
	}
	var senders []string
	for _, s := range v.Senders {
		senders = append(senders, s.ID+"/"+s.Source)
	}
	if strings.Join(senders, " ") != "alarm/code general/default plugin:@jan/pralka/default system:maxOn/default" {
		t.Errorf("senders %v", senders)
	}
	if a := v.Senders[0]; a.Counts == nil || a.Counts.Sent.Day != 1 || len(a.Code) != 2 || a.Page != nil || v.Senders[2].Route[0].Channel != "push:admins" {
		t.Errorf("alarm %+v", a)
	}

	body := `{"senders":{"alarm":[{"channel":"` + tgCh + `"},{"channel":"email","high":true}],"pralka":[]}}`
	if w := e.do(t, "PUT", "/api/notify/routes", body, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"source":"page"`) {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if r, src := rs.Effective("alarm"); src != notify.RoutePage || r[0].Channel != tgCh {
		t.Errorf("after save %v %s", r, src)
	}
	if got := rs.Plan(notify.PlanRequest{Sender: "pralka"}); !got.Page || len(got.Route) != 0 {
		t.Errorf("an empty page route %+v", got)
	}
	for bad, want := range map[string]string{
		`{"senders":{"a:b":[]}}`:                                    "not a sender",
		`{"senders":{"alarm":[{"channel":"Push"}]}}`:                "not a channel",
		`{"senders":{"alarm":[{"channel":"push","to":"cloud:1"}]}}`: "unknown field",
		`{"people":[]}`: "unknown field",
	} {
		if w := e.do(t, "PUT", "/api/notify/routes", bad, "session"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s, want %q", bad, w.Code, w.Body, want)
		}
	}
	if got := rs.Routes(); len(got.Senders) != 2 {
		t.Errorf("a refused save changed the routes: %+v", got)
	}
	// "as in code": the sender left out
	if w := e.do(t, "PUT", "/api/notify/routes", `{"senders":{}}`, "session"); w.Code != http.StatusOK {
		t.Fatalf("reset: %d", w.Code)
	}
	if _, src := rs.Effective("alarm"); src != notify.RouteCode {
		t.Errorf("as in code: %s", src)
	}
	if w := e.do(t, "GET", "/notifications", "", "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `/static/js/notifications.js`) {
		t.Errorf("page: %d", w.Code)
	}
}

// Mutes per sender, for 1, 8, 24 hours or until unmuted, with the panel's session only.
func TestNotifyMuteAPI(t *testing.T) {
	e, rs, _ := notifyEnv(t)
	for _, c := range []struct{ method, auth string }{{"POST", "apikey"}, {"DELETE", "apikey"}, {"POST", ""}} {
		if w := e.do(t, c.method, "/api/notify/mute", `{"sender":"general","for":"1h"}`, c.auth); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Errorf("%s with %q: %d", c.method, c.auth, w.Code)
		}
	}
	for _, bad := range []string{`{"sender":"general","for":"2h"}`, `{"sender":"x:y","for":"1h"}`, `{"for":"1h"}`, `{"sender":"general"}`, `{"topic":"general","for":"1h"}`} {
		if w := e.do(t, "POST", "/api/notify/mute", bad, "session"); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, w.Code, w.Body)
		}
	}
	if len(rs.Mutes()) != 0 {
		t.Fatalf("a refused mute was kept: %v", rs.Mutes())
	}
	w := e.do(t, "POST", "/api/notify/mute", `{"sender":"plugin:@jan/pralka","for":"8h"}`, "session")
	var v NotifyRoutesView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for _, s := range v.Senders {
		if s.ID == "plugin:@jan/pralka" && s.MutedUntil == "" {
			t.Errorf("not shown muted: %+v", s)
		}
	}
	if !rs.Plan(notify.PlanRequest{Sender: "plugin:@jan/pralka", Priority: "high"}).Muted {
		t.Error("not muted")
	}
	if w := e.do(t, "POST", "/api/notify/mute", `{"sender":"pralka","for":"forever"}`, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mutedUntil":"forever"`) {
		t.Errorf("forever: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "DELETE", "/api/notify/mute", `{"sender":"plugin:@jan/pralka"}`, "session"); w.Code != http.StatusOK {
		t.Errorf("unmute: %d", w.Code)
	}
	if m := rs.Mutes(); len(m) != 1 || m["pralka"] != notify.MuteForever {
		t.Errorf("mutes %v", m)
	}
}

// A channel's test: through Lua with the page's title, its answer passed on, once in 5 s a channel.
func TestNotifyTestAPI(t *testing.T) {
	e, _, tests := notifyEnv(t)
	if w := e.do(t, "POST", "/api/notify/test", `{"channel":"`+tgCh+`","title":"Test kanału"}`, "session"); w.Code != http.StatusOK || w.Body.String() != `{"ok":true}` {
		t.Errorf("test: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "POST", "/api/notify/test", `{"channel":"email","title":"a\nb"}`, "session"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"error":"smtp timeout"`) {
		t.Errorf("failed test: %d %s", w.Code, w.Body)
	}
	if w := e.do(t, "POST", "/api/notify/test", `{"channel":"`+tgCh+`"}`, "session"); w.Code != http.StatusTooManyRequests {
		t.Errorf("again at once: %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/notify/test", `{"channel":"Bad"}`, "session"); w.Code != http.StatusBadRequest {
		t.Errorf("bad channel: %d", w.Code)
	}
	if strings.Join(*tests, ",") != tgCh+"|Test kanału,email|Test" {
		t.Errorf("tests %v", *tests)
	}
}

// Uninstalling a plugin through the API forgets its notification routes, on disk too: its page
// route as a sender, its channel in other routes and its mute.
func TestNotifyRoutes_PluginUninstallForgets(t *testing.T) {
	e, rs, _ := notifyEnv(t)
	if err := config.UpdateMasterConfig(e.dir, func(c *config.VCLUConfig) error {
		c.Plugins = &config.VCLUPluginsConfig{Installed: []config.InstalledPlugin{{ID: "@vclu/telegram", Version: "1.0.0"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := rs.SetRoutes(notify.Routes{Senders: map[string][]notify.Route{
		"plugin:@vclu/telegram": {{Channel: "push"}}, "alarm": {{Channel: "push"}, {Channel: tgCh}}}}); err != nil {
		t.Fatal(err)
	}
	if err := rs.Mute("plugin:@vclu/telegram", 0); err != nil {
		t.Fatal(err)
	}
	if w := e.do(t, "DELETE", "/api/plugins/"+url.PathEscape("@vclu/telegram"), "", "session"); w.Code != http.StatusOK {
		t.Fatalf("uninstall: %d %s", w.Code, w.Body)
	}
	want := map[string][]notify.Route{"alarm": {{Channel: "push"}}}
	if got := rs.Routes().Senders; !reflect.DeepEqual(got, want) || len(rs.Mutes()) != 0 {
		t.Errorf("after uninstall %+v, mutes %v", got, rs.Mutes())
	}
	if got := notify.NewRouteStore(notify.RoutesPath(e.dir), nil).Routes().Senders; !reflect.DeepEqual(got, want) {
		t.Errorf("on disk %+v", got)
	}
}
