package notify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const tg = "@vclu/telegram:telegram"

func home() []Member {
	return []Member{{User: "cloud:1", Name: "Tytus", Role: "owner"}, {User: "cloud:2", Name: "Anna", Role: "admin"},
		{User: "cloud:3", Name: "Ola", Role: "member"}}
}

func planOf(t *testing.T, rs *RouteStore, req PlanRequest) string {
	t.Helper()
	b, err := json.Marshal(rs.Plan(req))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Nothing set: the same push as before routes existed, with the sender's to; the cloud picks.
func TestPlan_DefaultsAreToday(t *testing.T) {
	rs := NewRouteStore("", nil)
	for _, c := range []struct {
		req  PlanRequest
		want string
	}{
		{PlanRequest{}, `{"push":{}}`},
		{PlanRequest{To: "all", Priority: "high"}, `{"push":{"to":"all"}}`},
		{PlanRequest{To: "admins"}, `{"push":{"to":"admins"}}`},
		{PlanRequest{Plugin: "@jan/pralka"}, `{"push":{"to":"admins"}}`}, // no members list yet: the owner is among the admins
		{PlanRequest{To: "users"}, `{}`},
	} {
		if got := planOf(t, rs, c.req); got != c.want {
			t.Errorf("%+v: %s, want %s", c.req, got, c.want)
		}
	}
	if got := planOf(t, rs, PlanRequest{To: "users", Users: []string{"cloud:7"}}); got != `{"push":{"to":"users","users":["cloud:7"]}}` {
		t.Errorf("users: %s", got)
	}
	rs.SetMembers(home())
	if got := planOf(t, rs, PlanRequest{}); got != `{"push":{}}` {
		t.Errorf("with members, nobody routed: %s", got)
	}
	// a plugin reaches the owner only
	if got := planOf(t, rs, PlanRequest{Plugin: "@jan/pralka"}); got != `{"push":{"to":"users","users":["cloud:1"]}}` {
		t.Errorf("plugin: %s", got)
	}
}

func routed(t *testing.T) *RouteStore {
	t.Helper()
	rs := NewRouteStore("", nil)
	rs.SetMembers(home())
	err := rs.SetRoutes(Routes{
		People: []Person{
			{ID: "cloud:2", Normal: []string{tg}, High: []string{ChannelPush, tg}, Addresses: map[string]string{tg: "555"}},
			{ID: "contact:mama", Name: "Mama", Normal: []string{}, High: []string{"@vclu/sms:sms"}, Addresses: map[string]string{"@vclu/sms:sms": "+48600"}},
			{ID: "cloud:3", Normal: []string{}, High: []string{}},
		},
		Senders: map[string][]string{"@jan/pralka": {"cloud:2", "contact:mama"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestPlan_RoutesPerPersonAndPriority(t *testing.T) {
	rs := routed(t)
	// normal: Tytus keeps the default push, Anna only Telegram, Ola nothing, Mama nothing
	if got := planOf(t, rs, PlanRequest{}); got != `{"push":{"to":"users","users":["cloud:1"]},"sends":[{"person":"cloud:2","channel":"`+tg+`","address":"555"}]}` {
		t.Errorf("normal: %s", got)
	}
	// high: Anna also gets the push, Mama an SMS
	want := `{"push":{"to":"users","users":["cloud:1","cloud:2"]},"sends":[{"person":"cloud:2","channel":"` + tg + `","address":"555"},{"person":"contact:mama","channel":"@vclu/sms:sms","address":"+48600"}]}`
	if got := planOf(t, rs, PlanRequest{Priority: "high"}); got != want {
		t.Errorf("high: %s", got)
	}
	// admins: Tytus and Anna, never Ola or a contact; both keep push, so the cloud picks them
	if got := planOf(t, rs, PlanRequest{To: "admins", Priority: "high"}); got != `{"push":{"to":"admins"},"sends":[{"person":"cloud:2","channel":"`+tg+`","address":"555"}]}` {
		t.Errorf("admins: %s", got)
	}
	// normal: Anna turned push off, so the push names the admins who keep it
	if got := planOf(t, rs, PlanRequest{To: "admins"}); got != `{"push":{"to":"users","users":["cloud:1"]},"sends":[{"person":"cloud:2","channel":"`+tg+`","address":"555"}]}` {
		t.Errorf("admins normal: %s", got)
	}
	// named people, a contact among them
	if got := planOf(t, rs, PlanRequest{To: "users", Users: []string{"contact:mama", "contact:mama"}, Priority: "high"}); got != `{"sends":[{"person":"contact:mama","channel":"@vclu/sms:sms","address":"+48600"}]}` {
		t.Errorf("named: %s", got)
	}
	// a plugin's audience is the user's setting
	if got := planOf(t, rs, PlanRequest{Plugin: "@jan/pralka", Priority: "high"}); got != want[:strings.Index(want, `"users":[`)]+`"users":["cloud:2"]},"sends":[{"person":"cloud:2","channel":"`+tg+`","address":"555"},{"person":"contact:mama","channel":"@vclu/sms:sms","address":"+48600"}]}` {
		t.Errorf("plugin: %s", got)
	}
	// a plugin set to nobody reaches nobody
	r := rs.Routes()
	r.Senders["@jan/cisza"] = []string{}
	if err := rs.SetRoutes(r); err != nil {
		t.Fatal(err)
	}
	if got := planOf(t, rs, PlanRequest{Plugin: "@jan/cisza"}); got != `{}` {
		t.Errorf("nobody: %s", got)
	}
}

// Someone who left the home keeps no plugin channel; the push the cloud checks itself.
func TestPlan_LeftMemberGetsNoChannel(t *testing.T) {
	rs := routed(t)
	rs.SetMembers([]Member{{User: "cloud:1", Name: "Tytus", Role: "owner"}})
	if got := planOf(t, rs, PlanRequest{Priority: "high"}); strings.Contains(got, "555") || strings.Contains(got, "cloud:2") {
		t.Errorf("a member who left: %s", got)
	}
	if got := planOf(t, rs, PlanRequest{To: "users", Users: []string{"cloud:2"}, Priority: "high"}); strings.Contains(got, "555") {
		t.Errorf("named, left: %s", got)
	}
}

func TestValidateRoutes(t *testing.T) {
	for _, r := range []Routes{
		{People: []Person{{ID: "anna"}}},
		{People: []Person{{ID: "contact:Mama", Name: "M"}}},
		{People: []Person{{ID: "contact:mama"}}},
		{People: []Person{{ID: "contact:mama", Name: "M", Normal: []string{"push"}}}},
		{People: []Person{{ID: "cloud:1", Normal: []string{"telegram"}}}},
		{People: []Person{{ID: "cloud:1", Addresses: map[string]string{tg: "a\nb"}}}},
		{People: []Person{{ID: "cloud:1", Addresses: map[string]string{tg: strings.Repeat("1", 129)}}}},
		{People: []Person{{ID: "cloud:1"}, {ID: "cloud:1"}}},
		{Senders: map[string][]string{"../x": {"cloud:1"}}},
		{Senders: map[string][]string{"@jan/x": {"owner"}}},
	} {
		if err := ValidateRoutes(r); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	if err := ValidateRoutes(Routes{People: []Person{{ID: "cloud:12", Normal: []string{"push", tg}, Addresses: map[string]string{tg: "-100"}}},
		Senders: map[string][]string{"@jan/x": {"cloud:12"}, "local": {}}}); err != nil {
		t.Errorf("refused: %v", err)
	}
	// a plugin id with a dot, as the loader allows, can be routed, turned off and muted
	dotted := "@jan/my.plugin"
	if err := ValidateRoutes(Routes{People: []Person{{ID: "cloud:12", Normal: []string{dotted + ":sms"},
		Addresses: map[string]string{dotted + ":sms": "1"}, TopicsOff: []string{"plugin:" + dotted}}},
		Senders: map[string][]string{dotted: {}}}); err != nil {
		t.Errorf("dotted plugin id refused: %v", err)
	}
	if err := NewRouteStore("", nil).Mute("plugin:"+dotted, time.Hour); err != nil {
		t.Errorf("dotted plugin not muted: %v", err)
	}
	if validPluginID("@jan/a..b") || validChannel("@jan/x:") || validChannel("@jan/x:Sms") {
		t.Error("a bad id passes")
	}
}

// The routes and the last members list survive a restart, in a file only the owner reads.
func TestRouteStore_Persists(t *testing.T) {
	dir := t.TempDir()
	path := RoutesPath(dir)
	rs := NewRouteStore(path, nil)
	rs.SetMembers(home())
	r := Routes{People: []Person{{ID: "contact:mama", Name: "Mama", Normal: []string{"@vclu/sms:sms"}, High: []string{}, Addresses: map[string]string{"@vclu/sms:sms": "+48600"}}}}
	if err := rs.SetRoutes(r); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", st, err)
	}
	again := NewRouteStore(path, nil)
	if got := again.Routes(); !reflect.DeepEqual(got.People, r.People) {
		t.Errorf("routes %+v", got)
	}
	if ms, known := again.Members(); !known || len(ms) != 3 {
		t.Errorf("members %v %v", ms, known)
	}
	// a broken file keeps the defaults
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := NewRouteStore(path, func(string, ...any) {}).Routes(); len(got.People) != 0 {
		t.Errorf("broken file: %+v", got)
	}
	if filepath.Dir(path) != filepath.Join(dir, "workspace") {
		t.Errorf("path %s", path)
	}
}

func TestRouteStore_Registry(t *testing.T) {
	rs := NewRouteStore("", nil)
	if err := rs.SetRegistryJSON(`{"channels":[{"id":"` + tg + `","plugin":"@vclu/telegram","label":"Telegram","addressLabel":"Chat id"}],"senders":["@jan/pralka"]}`); err != nil {
		t.Fatal(err)
	}
	ch, senders := rs.Registry()
	if len(ch) != 1 || ch[0].Label != "Telegram" || len(senders) != 1 {
		t.Errorf("%+v %v", ch, senders)
	}
	if _, err := rs.PlanJSON("{"); err == nil {
		t.Error("bad request accepted")
	}
}

// An uninstall forgets the plugin: a plugin installed later under its id gets no addresses.
func TestRouteStore_ForgetPlugin(t *testing.T) {
	rs := routed(t)
	if err := rs.ForgetPlugin("@vclu/telegram"); err != nil {
		t.Fatal(err)
	}
	r := rs.Routes()
	for _, p := range r.People {
		if slices.Contains(p.Normal, tg) || slices.Contains(p.High, tg) || p.Addresses[tg] != "" {
			t.Errorf("%s keeps telegram: %+v", p.ID, p)
		}
	}
	if err := rs.ForgetPlugin("@jan/pralka"); err != nil {
		t.Fatal(err)
	}
	if _, ok := rs.Routes().Senders["@jan/pralka"]; ok || len(rs.Routes().People[1].High) != 1 {
		t.Errorf("after the sender: %+v", rs.Routes())
	}
}

// A person with a topic off does not get it; nothing set gets every topic; high priority comes
// whatever the topics.
func TestPlan_TopicsOff(t *testing.T) {
	rs := routed(t)
	r := rs.Routes()
	r.People[0].TopicsOff = []string{"dom", "plugin:@jan/pralka"} // Anna
	if err := rs.SetRoutes(r); err != nil {
		t.Fatal(err)
	}
	anna := `{"person":"cloud:2","channel":"` + tg + `","address":"555"}`
	for _, c := range []struct {
		req  PlanRequest
		anna bool
	}{
		{PlanRequest{Topic: "dom"}, false},
		{PlanRequest{Topic: "dom", Priority: "high"}, true},
		{PlanRequest{}, true}, // general
		{PlanRequest{Topic: "pranie"}, true},
		{PlanRequest{Plugin: "@jan/pralka"}, false},
		{PlanRequest{Plugin: "@jan/pralka", Priority: "high"}, true},
	} {
		if got := planOf(t, rs, c.req); strings.Contains(got, anna) != c.anna {
			t.Errorf("%+v: %s, Anna %v", c.req, got, c.anna)
		}
	}
	// Anna's high push is named: the cloud must not pick everyone when she has a topic off
	r.People[0].Normal = []string{ChannelPush}
	if err := rs.SetRoutes(r); err != nil {
		t.Fatal(err)
	}
	if got := planOf(t, rs, PlanRequest{Topic: "dom"}); got != `{"push":{"to":"users","users":["cloud:1"]}}` {
		t.Errorf("topic off, push: %s", got)
	}
	if got := planOf(t, rs, PlanRequest{Topic: "pranie"}); got != `{"push":{"to":"users","users":["cloud:1","cloud:2"]}}` {
		t.Errorf("topic on, push: %s", got)
	}
}

// The topic comes from the sender: a plugin's is its own whatever it asks, a module's own text
// or general; nothing may pass for a plugin's.
func TestPlanTopic(t *testing.T) {
	for _, c := range []struct {
		req  PlanRequest
		want string
	}{
		{PlanRequest{}, TopicGeneral},
		{PlanRequest{Topic: "dom"}, "dom"},
		{PlanRequest{Topic: "calendar:smieci"}, "calendar:smieci"},
		{PlanRequest{Topic: TopicMaxOn}, TopicMaxOn},
		{PlanRequest{Plugin: "@jan/pralka", Topic: "dom"}, "plugin:@jan/pralka"},
		{PlanRequest{Plugin: "@jan/pralka", Topic: "plugin:@vclu/telegram"}, "plugin:@jan/pralka"},
		{PlanRequest{Topic: "plugin:@jan/pralka"}, TopicGeneral},
		{PlanRequest{Topic: "x:y"}, TopicGeneral},
		{PlanRequest{Topic: " dom"}, TopicGeneral},
	} {
		if got := PlanTopic(c.req); got != c.want {
			t.Errorf("%+v: %s, want %s", c.req, got, c.want)
		}
	}
	if err := ValidateRoutes(Routes{People: []Person{{ID: "cloud:1", TopicsOff: []string{"x:y"}}}}); err == nil {
		t.Error("a topic of no sender accepted")
	}
	if err := ValidateRoutes(Routes{People: []Person{{ID: "cloud:1", TopicsOff: []string{"dom", "calendar:smieci", "plugin:@jan/x", TopicMaxOn, TopicGeneral}}}}); err != nil {
		t.Errorf("topics refused: %v", err)
	}
}

// A mute lasts its time or until unmuted, survives a restart in the routes' file and is gone once
// over. A module's or vclu's high priority goes through it; a muted plugin is silent entirely.
func TestRouteStore_Mutes(t *testing.T) {
	path := RoutesPath(t.TempDir())
	rs := NewRouteStore(path, nil)
	rs.SetMembers(home())
	// now, not a fixed date: a new store prunes ended mutes by the wall clock before SetClock
	at := time.Now().UTC().Truncate(time.Second)
	ends := at.Add(time.Hour).Format(time.RFC3339)
	rs.SetClock(func() time.Time { return at })
	if err := rs.Mute(TopicGeneral, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := rs.Mute("plugin:@jan/pralka", 0); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		req   PlanRequest
		muted bool
	}{
		{PlanRequest{}, true},
		{PlanRequest{Priority: "high"}, false},
		{PlanRequest{Topic: "dom"}, false},
		{PlanRequest{Plugin: "@jan/pralka"}, true},
		{PlanRequest{Plugin: "@jan/pralka", Priority: "high"}, true},
		{PlanRequest{Plugin: "@jan/inna"}, false},
	} {
		if got := rs.Plan(c.req); got.Muted != c.muted || (got.Muted && (got.Push != nil || len(got.Sends) > 0)) {
			t.Errorf("%+v: %+v, muted %v", c.req, got, c.muted)
		}
	}
	if m := rs.Mutes(); m[TopicGeneral] != ends || m["plugin:@jan/pralka"] != MuteForever {
		t.Errorf("mutes %v", m)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", st, err)
	}
	again := NewRouteStore(path, nil)
	again.SetClock(func() time.Time { return at.Add(30 * time.Minute) })
	if !again.Plan(PlanRequest{}).Muted || len(again.Mutes()) != 2 {
		t.Errorf("after a restart: %v", again.Mutes())
	}
	// over: ignored, then dropped from the file
	again.SetClock(func() time.Time { return at.Add(time.Hour) })
	if again.Plan(PlanRequest{}).Muted {
		t.Error("an ended mute still holds")
	}
	if m := again.Mutes(); len(m) != 1 {
		t.Errorf("ended mute listed: %v", m)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), ends) {
		t.Errorf("ended mute kept in the file: %s", b)
	}
	if err := again.Unmute("plugin:@jan/pralka"); err != nil || again.Plan(PlanRequest{Plugin: "@jan/pralka"}).Muted {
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

// Topics seen are kept for the page with a calendar's name, at most maxTopics; an uninstall
// forgets the plugin's topic, its mute and who turned it off.
func TestRouteStore_TopicsSeen(t *testing.T) {
	path := RoutesPath(t.TempDir())
	rs := NewRouteStore(path, nil)
	rs.Plan(PlanRequest{Topic: "calendar:smieci", Label: "Śmieci"})
	rs.Plan(PlanRequest{Plugin: "@jan/pralka", Topic: "dom"})
	rs.Plan(PlanRequest{Topic: "calendar:smieci"})
	want := []Topic{{ID: "calendar:smieci", Label: "Śmieci"}, {ID: "plugin:@jan/pralka"}}
	if got := NewRouteStore(path, nil).Topics(); !reflect.DeepEqual(got, want) {
		t.Errorf("topics %+v", got)
	}
	if err := rs.SetRoutes(Routes{People: []Person{{ID: "cloud:1", Normal: []string{}, High: []string{}, TopicsOff: []string{"plugin:@jan/pralka", "dom"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := rs.Mute("plugin:@jan/pralka", 0); err != nil {
		t.Fatal(err)
	}
	if err := rs.ForgetPlugin("@jan/pralka"); err != nil {
		t.Fatal(err)
	}
	if got := rs.Topics(); len(got) != 1 || len(rs.Mutes()) != 0 || !reflect.DeepEqual(rs.Routes().People[0].TopicsOff, []string{"dom"}) {
		t.Errorf("after uninstall: %+v %v %+v", got, rs.Mutes(), rs.Routes().People)
	}
	for i := range maxTopics + 5 {
		rs.Plan(PlanRequest{Topic: fmt.Sprintf("t%d", i)})
	}
	if got := rs.Topics(); len(got) != maxTopics || got[len(got)-1].ID != fmt.Sprintf("t%d", maxTopics+4) {
		t.Errorf("%d topics, last %+v", len(got), got[len(got)-1])
	}
}
