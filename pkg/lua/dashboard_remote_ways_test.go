package lua

import (
	"encoding/json"
	"strings"
	"testing"
)

type remoteWaysEntry struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Roles []string `json:"roles"`
	Pin   bool     `json:"pin"`
	LAN   *bool    `json:"lan"`
	Cloud *bool    `json:"cloud"`
}

func remoteWaysList(t *testing.T, engine *LuaEngine, way string) (map[string]remoteWaysEntry, string) {
	t.Helper()
	arg := ""
	if way != "" {
		arg = `"` + way + `"`
	}
	out, err := engine.Execute(`Dashboard.API.remoteList(` + arg + `)`)
	if err != nil {
		t.Fatal(err)
	}
	var list []remoteWaysEntry
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	m := map[string]remoteWaysEntry{}
	for _, d := range list {
		m[d.ID] = d
	}
	return m, out
}

// :remote({ lan, cloud }) chooses the ways to the apps (#473): a way named true means only those
// named true, a way named false every way but those.
func TestDashboardRemoteWays(t *testing.T) {
	rows := []struct {
		spec       string
		lan, cloud bool
	}{
		{``, true, true},
		{`{ lan = true }`, true, false},
		{`{ cloud = true }`, false, true},
		{`{ lan = false }`, false, true},
		{`{ cloud = false }`, true, false},
		{`{ lan = true, cloud = true }`, true, true},
		{`{ lan = true, cloud = false }`, true, false},
	}
	for _, row := range rows {
		t.Run(":remote("+row.spec+")", func(t *testing.T) {
			engine := NewLuaEngine()
			defer engine.Close()
			if _, err := engine.Execute(`Dashboard.new('d'):name('Salon'):remote(` + row.spec + `):section('S', 'i'):build()`); err != nil {
				t.Fatal(err)
			}
			all, out := remoteWaysList(t, engine, "")
			d, ok := all["d"]
			if !ok || d.LAN == nil || d.Cloud == nil || *d.LAN != row.lan || *d.Cloud != row.cloud {
				t.Fatalf("remoteList() = %s; want lan %v cloud %v", out, row.lan, row.cloud)
			}
			cloud, cloudOut := remoteWaysList(t, engine, "cloud")
			if _, ok := cloud["d"]; ok != row.cloud {
				t.Errorf("remoteList(\"cloud\") = %s", cloudOut)
			}
			if !row.cloud && cloudOut != "[]" {
				t.Errorf("the cloud's list names a LAN-only dashboard: %s", cloudOut)
			}
			if strings.Contains(cloudOut, `"lan"`) || strings.Contains(cloudOut, `"cloud"`) {
				t.Errorf("the cloud's list carries the ways: %s", cloudOut)
			}
			lan, lanOut := remoteWaysList(t, engine, "lan")
			if _, ok := lan["d"]; ok != row.lan {
				t.Errorf("remoteList(\"lan\") = %s", lanOut)
			}
		})
	}
}

// pin, poll and :roles() keep working with the ways; :remote() again replaces the ways.
func TestDashboardRemoteWaysWithPinPollRoles(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		Dashboard.new('alarm'):name('Alarm'):remote({ cloud = false, pin = true, poll = 3 }):roles('ochrona'):pin('1234')
			:section('S', 'i'):build()
		Dashboard.new('back'):remote({ cloud = false }):remote():section('S', 'i'):build()
	`); err != nil {
		t.Fatal(err)
	}
	all, out := remoteWaysList(t, engine, "lan")
	a := all["alarm"]
	if !a.Pin || strings.Join(a.Roles, ",") != "ochrona" || a.Cloud == nil || *a.Cloud {
		t.Errorf("alarm on the LAN: %s", out)
	}
	if poll := luaOut(t, engine, `_dashboards['alarm']._remote.poll`); poll != "3" {
		t.Errorf("poll = %s", poll)
	}
	if b := all["back"]; b.Cloud == nil || !*b.Cloud {
		t.Errorf(":remote() after { cloud = false }: %s", out)
	}
}

// A bad spec fails at the user's line, naming what is valid.
func TestDashboardRemoteWaysErrors(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	for script, want := range map[string]string{
		`{ lan = false, cloud = false }`: "use :remote(false)",
		`{ wifi = true }`:                `unknown option "wifi" (pin, poll, lan, cloud)`,
		`{ lan = 'yes' }`:                "lan must be true or false",
		`{ cloud = 1 }`:                  "cloud must be true or false",
	} {
		_, err := engine.Execute("local x = 1\nDashboard.new('a'):remote(" + script + ")")
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), ":2:") {
			t.Errorf("%s: %v; want %q at line 2", script, err, want)
		}
	}
	// a section handle passes the error on at the same line
	_, err := engine.Execute("local x = 1\nDashboard.new('b'):section('S', 'i'):remote({ cloud = 'no' })")
	if err == nil || !strings.Contains(err.Error(), "cloud must be true or false") || !strings.Contains(err.Error(), ":2:") {
		t.Errorf("section handle: %v", err)
	}
}

// A notification opening a LAN-only dashboard goes without open: its id stays off the cloud.
func TestCloudNotifyOpenLANOnly(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	out, err := engine.Execute(`
		SENT = {}
		__go_cloud_notify = function(json) SENT[#SENT + 1] = JSON.decode(json); return true end
		Dashboard.new('home'):remote():section('S', 'i'):build()
		Dashboard.new('sejf'):remote({ cloud = false }):section('S', 'i'):build()
		Dashboard.dynamic('dyn', function(d) d:remote({ lan = true }):section('S', 'i') end)
		Cloud.notify({ title = 'A', open = 'home' })
		Cloud.notify({ title = 'B', open = '/d/sejf' })
		Cloud.notify({ title = 'C', open = 'dyn' })
		Cloud.notify({ title = 'D', open = 'nieznany' })
		Cloud.notify({ title = 'E', open = 'sejf/' })
		Cloud.notify({ title = 'F', open = '/d/sejf?x=1' })
		Cloud.notify({ title = 'G', open = ' sejf' })
		Cloud.notify({ title = 'H', open = ' /d/home/#top ' })
		Cloud.notify({ title = 'I', open = '/' })
		local out = {}
		for i = 1, 9 do out[i] = tostring(SENT[i].open) end
		return table.concat(out, ' ')
	`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "/d/home nil nil /d/nieznany nil nil nil /d/home nil" {
		t.Errorf("opens = %s", out)
	}
}

// Lua refuses a dashboard not offered on the way the request came (Dashboard.API._via), even
// when Go let it through.
func TestDashboardRemoteWaysVia(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		Dashboard.new('home'):remote():section('S', 'i'):build()
		Dashboard.new('sejf'):remote({ cloud = false }):section('S', 'i'):build()
		Dashboard.new('daleko'):remote({ lan = false }):section('S', 'i'):build()
	`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, way string
		ok      bool
	}{
		{"home", "cloud", true}, {"home", "lan", true},
		{"sejf", "lan", true}, {"sejf", "cloud", false},
		{"daleko", "cloud", true}, {"daleko", "lan", false},
	} {
		def := luaOut(t, engine, `Dashboard.API.getDefinition('`+tc.id+`', Dashboard.API._via('member', '`+tc.way+`'))`)
		if got := !strings.Contains(def, "Dashboard not found"); got != tc.ok {
			t.Errorf("%s via %s: %s", tc.id, tc.way, def)
		}
		auth := luaOut(t, engine, `Dashboard.API.getAuth('`+tc.id+`', Dashboard.API._via('member', '`+tc.way+`'))`)
		if got := !strings.Contains(auth, "not found"); got != tc.ok {
			t.Errorf("auth of %s via %s: %s", tc.id, tc.way, auth)
		}
	}
	// without a way (an older caller) only the ways' list decides
	if def := luaOut(t, engine, `Dashboard.API.getDefinition('sejf', Dashboard.API._via('member'))`); strings.Contains(def, "not found") {
		t.Errorf("sejf without a way: %s", def)
	}
	if def := luaOut(t, engine, `Dashboard.API.getDefinition('sejf')`); strings.Contains(def, "not found") {
		t.Errorf("the house: %s", def)
	}
}

// A tab to another dashboard of the group is given to a remote viewer only when that dashboard
// is offered on every way this one is: through the cloud no tab names a LAN-only one.
func TestDashboardRemoteWaysGroupTabs(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		Dashboard.new('parter'):name('Parter'):remote():tabGroup('dom'):section('S', 'i'):build()
		Dashboard.new('sejf'):name('Sejf'):remote({ cloud = false }):tabGroup('dom'):section('S', 'i'):build()
		Dashboard.new('pietro'):name('Piętro'):remote():tabGroup('dom'):section('S', 'i'):build()
	`); err != nil {
		t.Fatal(err)
	}
	def := luaOut(t, engine, `Dashboard.API.getDefinition('parter', 'member')`)
	if strings.Contains(def, "sejf") || strings.Contains(def, "Sejf") || !strings.Contains(def, "pietro") {
		t.Errorf("parter's tabs for a remote viewer: %s", def)
	}
	if def := luaOut(t, engine, `Dashboard.API.getDefinition('parter')`); !strings.Contains(def, "sejf") {
		t.Errorf("the house sees every tab: %s", def)
	}
	if def := luaOut(t, engine, `Dashboard.API.getDefinition('sejf', 'member')`); !strings.Contains(def, "parter") {
		t.Errorf("the LAN-only dashboard's tabs: %s", def)
	}
}

// A plugin's dashboard takes the ways from the module that grants it.
func TestPluginDashboardRemoteWays(t *testing.T) {
	engine := accessEngine(t)
	if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):dashboard("lista"):name("Zakupy")
		:remote({ cloud = false }):roles("domownicy")`); e != "" {
		t.Fatalf("chain: %s", e)
	}
	if out := luaOut(t, engine, `Dashboard.API.remoteList("cloud")`); strings.Contains(out, "zakupy_dom_lista") {
		t.Errorf("the cloud's list: %s", out)
	}
	if out := luaOut(t, engine, `Dashboard.API.remoteList("lan")`); !strings.Contains(out, `"zakupy_dom_lista"`) || !strings.Contains(out, `"domownicy"`) {
		t.Errorf("the LAN's list: %s", out)
	}
	if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):dashboard("lista"):remote({ lan = false, cloud = false })`); !strings.Contains(e, "use :remote(false)") {
		t.Errorf("no way left: %q", e)
	}
	if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):dashboard("lista"):remote({ lan = 1 })`); !strings.Contains(e, "lan must be true or false") {
		t.Errorf("non-boolean: %q", e)
	}
}
