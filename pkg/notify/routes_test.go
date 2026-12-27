package notify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func planOf(t *testing.T, rs *RouteStore, req string) string {
	t.Helper()
	out, err := rs.PlanJSON(req)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// No page route: Lua follows the code's route or the default; a page route wins and may be empty.
func TestPlan_PageRoute(t *testing.T) {
	rs := NewRouteStore("", nil)
	if got := planOf(t, rs, `{"sender":"general","priority":"normal"}`); got != `{}` {
		t.Errorf("nothing set: %s", got)
	}
	if err := rs.SetRoutes(Routes{Senders: map[string][]Route{"pralka": {{Channel: tg}, {Channel: "email", High: true}}, "pompa": {}}}); err != nil {
		t.Fatal(err)
	}
	if got := planOf(t, rs, `{"sender":"pralka"}`); got != `{"page":true,"route":[{"channel":"`+tg+`"},{"channel":"email","high":true}]}` {
		t.Errorf("page route: %s", got)
	}
	if got := planOf(t, rs, `{"sender":"pompa"}`); got != `{"page":true}` {
		t.Errorf("empty page route: %s", got)
	}
	for _, bad := range []string{`{"sender":"a:b"}`, `{}`, `[]`, `x`} {
		if _, err := rs.PlanJSON(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// Effective: the page's, else the code's, else the default (a plugin's to the admins).
func TestEffective(t *testing.T) {
	rs := NewRouteStore("", nil)
	if err := rs.SetRegistryJSON(`{"channels":[{"id":"email","label":"E-mail","owner":"module","module":"alarm.lua"},
		{"id":"` + tg + `","label":"Telegram","owner":"plugin","plugin":"@vclu/telegram"},{"id":"push","label":"x","owner":"module"}],
		"senders":["@jan/pralka"],"code":{"alarm":[{"channel":"push"},{"channel":"email","high":true}],"bad:x":[{"channel":"push"}],"zly":[{"channel":"Bad"}]}}`); err != nil {
		t.Fatal(err)
	}
	if err := rs.SetRoutes(Routes{Senders: map[string][]Route{"general": {{Channel: tg}}}}); err != nil {
		t.Fatal(err)
	}
	for sender, want := range map[string]string{
		"alarm":              `code [{push false} {email true}]`,
		"general":            `page [{` + tg + ` false}]`,
		"pralka":             `default [{push false}]`,
		"plugin:@jan/pralka": `default [{push:admins false}]`,
		"zly":                `default [{push false}]`,
	} {
		r, src := rs.Effective(sender)
		if got := fmt.Sprintf("%s %v", src, r); got != want {
			t.Errorf("%s: %s, want %s", sender, got, want)
		}
	}
	if err := rs.SetRegistryJSON(`{"channels":[],"senders":[],"code":[]}`); err != nil {
		t.Fatal(err)
	}
	if _, src := rs.Effective("alarm"); src != RouteDefault {
		t.Errorf("a reload without the code's route: %s", src)
	}
}

// Overview: built-in channels first, then Lua's, then those routed to but not running; senders:
// modules' own, general, plugins, calendars, vclu's, with each one's routes.
func TestOverview(t *testing.T) {
	rs := NewRouteStore("", nil)
	rs.SetRegistry(Registry{
		Channels: []Channel{{ID: "email", Label: "E-mail", Owner: OwnerModule, Module: "alarm.lua"}},
		Plugins:  []string{"@jan/pralka"},
		Code:     map[string][]Route{"alarm": {{Channel: "email"}, {Channel: "@vclu/sms:tytus", High: true}}},
	})
	if err := rs.SetRoutes(Routes{Senders: map[string][]Route{"pralka": {{Channel: tg}}}}); err != nil {
		t.Fatal(err)
	}
	rs.Plan(PlanRequest{Sender: "calendar:smieci", Label: "Śmieci"})
	if err := rs.Mute("calendar:smieci", time.Hour); err != nil {
		t.Fatal(err)
	}
	o := rs.Overview()
	var ids []string
	for _, c := range o.Channels {
		ids = append(ids, fmt.Sprintf("%s/%s/%v", c.ID, c.Owner, c.Running))
	}
	if got := strings.Join(ids, " "); got != "push/builtin/true push:admins/builtin/true email/module/true @vclu/sms:tytus/plugin/false "+tg+"/plugin/false" {
		t.Errorf("channels %s", got)
	}
	ids = nil
	for _, s := range o.Senders {
		ids = append(ids, s.ID+"/"+s.Source)
	}
	if got := strings.Join(ids, " "); got != "alarm/code pralka/page general/default plugin:@jan/pralka/default calendar:smieci/default system:maxOn/default" {
		t.Errorf("senders %s", got)
	}
	b, _ := json.Marshal(o.Senders[0])
	if !strings.Contains(string(b), `"code":[{"channel":"email"},{"channel":"@vclu/sms:tytus","high":true}],"page":null`) {
		t.Errorf("alarm %s", b)
	}
	cal := o.Senders[4]
	if cal.Label != "Śmieci" || cal.MutedUntil == "" || cal.Kind != "calendar" || !o.Senders[3].Running || o.Senders[3].Plugin != "@jan/pralka" {
		t.Errorf("senders %+v", o.Senders)
	}
}

func TestValidateRoutes(t *testing.T) {
	ok := Routes{Senders: map[string][]Route{
		"general":            {{Channel: "push"}, {Channel: "push:admins"}, {Channel: "email_tytus", High: true}, {Channel: tg}},
		"plugin:@jan/pralka": {}, "calendar:smieci": {{Channel: "@a.b/c-d:x1"}}, "system:maxOn": {{Channel: "push"}},
	}}
	if err := ValidateRoutes(ok); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]map[string][]Route{
		"bad sender":        {"a:b": {}},
		"bad plugin sender": {"plugin:../x": {}},
		"spaces":            {" dom": {}},
		"bad channel":       {"general": {{Channel: "Email"}}},
		"push owner":        {"general": {{Channel: "push:x"}}},
		"twice":             {"general": {{Channel: "push"}, {Channel: "push"}}},
		"two colons":        {"general": {{Channel: "a:b:c"}}},
		"too many": {"general": func() []Route {
			var l []Route
			for i := range maxRoute + 1 {
				l = append(l, Route{Channel: fmt.Sprintf("c%d", i)})
			}
			return l
		}()},
	} {
		if err := ValidateRoutes(Routes{Senders: r}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// The page's routes, mutes and senders seen survive a restart in workspace/; a file of the first
// version (people) keeps its mutes and senders, not its routes.
func TestRouteStore_Persists(t *testing.T) {
	dir := t.TempDir()
	path := RoutesPath(dir)
	rs := NewRouteStore(path, nil)
	r := Routes{Senders: map[string][]Route{"pralka": {{Channel: tg, High: true}}}}
	if err := rs.SetRoutes(r); err != nil {
		t.Fatal(err)
	}
	rs.Plan(PlanRequest{Sender: "calendar:smieci", Label: "Śmieci"})
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", st, err)
	}
	again := NewRouteStore(path, nil)
	if !reflect.DeepEqual(again.Routes(), r) || again.Overview().Senders[2].Label != "Śmieci" {
		t.Errorf("after restart %+v %+v", again.Routes(), again.Overview().Senders)
	}
	v1 := `{"version":1,"routes":{"people":[{"id":"cloud:1","normal":["push"],"high":["push"]}],"senders":{"@jan/x":["cloud:1"]}},
		"mutes":{"dom":"forever"},"topics":[{"id":"calendar:smieci","label":"Śmieci"},{"id":"dom"}]}`
	if err := os.WriteFile(path, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	var logged []string
	old := NewRouteStore(path, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) })
	if len(old.Routes().Senders) != 0 || old.Mutes()["dom"] != MuteForever || len(logged) != 1 {
		t.Errorf("version 1: %+v %v %v", old.Routes(), old.Mutes(), logged)
	}
	if !old.Plan(PlanRequest{Sender: "dom"}).Muted {
		t.Error("version 1's mute dropped")
	}
	if err := os.WriteFile(path, []byte(`{"version":2,"routes":{"senders":{"a:b":[]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if bad := NewRouteStore(path, func(string, ...any) {}); len(bad.Routes().Senders) != 0 {
		t.Errorf("an invalid file used: %+v", bad.Routes())
	}
}

// A file that cannot be read (unknown version, not valid, not JSON) is moved to .bak, replacing
// an older one, before the first save; a file read well is never moved.
func TestRouteStore_UnreadFileKeptAside(t *testing.T) {
	path := RoutesPath(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"version":3,"routes":{"senders":{}}}`, `{"version":2,"routes":{"senders":{"a:b":[]}}}`, `{not json`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		var logged []string
		rs := NewRouteStore(path, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) })
		if b, _ := os.ReadFile(path); string(b) != bad {
			t.Fatalf("%s: changed before a save", bad)
		}
		if err := rs.Mute("dom", 0); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(path + ".bak"); err != nil || string(b) != bad {
			t.Errorf("%s: .bak %q %v", bad, b, err)
		}
		if !strings.Contains(strings.Join(logged, "\n"), "kept as "+RoutesFileName+".bak") {
			t.Errorf("%s: not logged: %v", bad, logged)
		}
		if again := NewRouteStore(path, nil); !again.Plan(PlanRequest{Sender: "dom"}).Muted {
			t.Errorf("%s: the new file not read", bad)
		}
	}
	// read well: saved in place, the .bak left as it is
	rs := NewRouteStore(path, nil)
	if err := rs.Unmute("dom"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path + ".bak"); string(b) != `{not json` {
		t.Errorf(".bak replaced by a good file: %s", b)
	}
}

// An uninstall forgets the plugin: its page route, its channels in other routes, its mute and
// its place among senders seen.
func TestRouteStore_ForgetPlugin(t *testing.T) {
	rs := NewRouteStore(RoutesPath(t.TempDir()), nil)
	if err := rs.SetRoutes(Routes{Senders: map[string][]Route{
		"plugin:@vclu/telegram": {{Channel: "push"}},
		"general":               {{Channel: "push"}, {Channel: tg}},
		"pralka":                {{Channel: "@vclu/telegram2:x"}},
		"brama":                 {{Channel: "push:admins"}},
	}}); err != nil {
		t.Fatal(err)
	}
	rs.Plan(PlanRequest{Sender: "plugin:@vclu/telegram"})
	if err := rs.Mute("plugin:@vclu/telegram", 0); err != nil {
		t.Fatal(err)
	}
	if err := rs.ForgetPlugin("@vclu/telegram"); err != nil {
		t.Fatal(err)
	}
	if err := rs.ForgetPlugin("push"); err != nil { // a plugin named push never owned push:admins
		t.Fatal(err)
	}
	want := map[string][]Route{"general": {{Channel: "push"}}, "pralka": {{Channel: "@vclu/telegram2:x"}}, "brama": {{Channel: "push:admins"}}}
	if got := rs.Routes().Senders; !reflect.DeepEqual(got, want) || len(rs.Mutes()) != 0 {
		t.Errorf("after uninstall %+v %v", got, rs.Mutes())
	}
	for _, s := range rs.Overview().Senders {
		if s.ID == "plugin:@vclu/telegram" {
			t.Error("still among senders")
		}
	}
}

func TestRouteStore_Mutes(t *testing.T) {
	path := RoutesPath(t.TempDir())
	rs := NewRouteStore(path, nil)
	// now, not a fixed date: a new store prunes ended mutes by the wall clock before SetClock
	at := time.Now().UTC().Truncate(time.Second)
	ends := at.Add(time.Hour).Format(time.RFC3339)
	rs.SetClock(func() time.Time { return at })
	if err := rs.Mute(SenderGeneral, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := rs.Mute("plugin:@jan/pralka", 0); err != nil || rs.Mute(SenderMaxOn, 0) != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		req   PlanRequest
		muted bool
	}{
		{PlanRequest{Sender: "general"}, true},
		{PlanRequest{Sender: "general", Priority: "high"}, true},
		{PlanRequest{Sender: "system:maxOn", Priority: "high"}, true},
		{PlanRequest{Sender: "dom"}, false},
		{PlanRequest{Sender: "plugin:@jan/pralka"}, true},
		{PlanRequest{Sender: "plugin:@jan/pralka", Priority: "high"}, true},
		{PlanRequest{Sender: "plugin:@jan/inna"}, false},
	} {
		if got := rs.Plan(c.req); got.Muted != c.muted || (got.Muted && got.Page) {
			t.Errorf("%+v: %+v, muted %v", c.req, got, c.muted)
		}
	}
	if m := rs.Mutes(); m[SenderGeneral] != ends || m["plugin:@jan/pralka"] != MuteForever {
		t.Errorf("mutes %v", m)
	}
	again := NewRouteStore(path, nil)
	again.SetClock(func() time.Time { return at.Add(30 * time.Minute) })
	if !again.Plan(PlanRequest{Sender: "general"}).Muted || len(again.Mutes()) != 3 {
		t.Errorf("after a restart: %v", again.Mutes())
	}
	again.SetClock(func() time.Time { return at.Add(time.Hour) })
	if again.Plan(PlanRequest{Sender: "general"}).Muted {
		t.Error("an ended mute still holds")
	}
	if m := again.Mutes(); len(m) != 2 {
		t.Errorf("ended mute listed: %v", m)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), ends) {
		t.Errorf("ended mute kept in the file: %s", b)
	}
	if err := again.Unmute("plugin:@jan/pralka"); err != nil || again.Plan(PlanRequest{Sender: "plugin:@jan/pralka"}).Muted {
		t.Errorf("unmute: %v", err)
	}
	for _, bad := range []string{"", "x:y", "plugin:../x", " dom"} {
		if err := again.Mute(bad, time.Hour); err == nil {
			t.Errorf("muted %q", bad)
		}
	}
	if err := again.Mute("dom", -time.Hour); err == nil {
		t.Error("a negative mute")
	}
}

// Senders seen are kept for the page with a calendar's name, at most maxSenders.
func TestRouteStore_SendersSeen(t *testing.T) {
	rs := NewRouteStore("", nil)
	for i := range maxSenders + 5 {
		rs.Plan(PlanRequest{Sender: fmt.Sprintf("t%d", i)})
	}
	if n := len(rs.seen); n != maxSenders || rs.seen[n-1].ID != fmt.Sprintf("t%d", maxSenders+4) {
		t.Errorf("%d senders, last %+v", n, rs.seen[n-1])
	}
}

func TestValidChannelAndSender(t *testing.T) {
	for ch, want := range map[string]bool{
		"push": true, "push:admins": true, "email": true, "@vclu/telegram:rodzina": true, "pralka.x:a_1": true,
		"push:x": false, "Email": false, "a:b:c": false, "": false, "@vclu/telegram:": false, ":x": false,
	} {
		if ValidChannel(ch) != want {
			t.Errorf("channel %q: %v", ch, !want)
		}
	}
	for s, want := range map[string]bool{
		"general": true, "alarm": true, "pranie w łazience": true, "plugin:@jan/x": true, "calendar:smieci": true, "system:maxOn": true,
		"a:b": false, "calendar:a:b": false, "plugin:": false, " x": false, "x\n": false, strings.Repeat("a", 41): false,
	} {
		if ValidSender(s) != want {
			t.Errorf("sender %q: %v", s, !want)
		}
	}
}
