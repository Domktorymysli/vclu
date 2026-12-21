package notify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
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
