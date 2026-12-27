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
	LAN   bool     `json:"lan"`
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

// :remote({ lan = true }) keeps a dashboard to the home network (#473): on the LAN's list with
// lan: true, never on the cloud's; :remote() is on both.
func TestDashboardRemoteWays(t *testing.T) {
	for _, row := range []struct {
		spec    string
		lanOnly bool
	}{{``, false}, {`true`, false}, {`{ lan = true }`, true}, {`{ lan = true, pin = false }`, true}} {
		t.Run(":remote("+row.spec+")", func(t *testing.T) {
			engine := NewLuaEngine()
			defer engine.Close()
			if _, err := engine.Execute(`Dashboard.new('d'):name('Salon'):remote(` + row.spec + `):section('S', 'i'):build()`); err != nil {
				t.Fatal(err)
			}
			all, out := remoteWaysList(t, engine, "")
			if d, ok := all["d"]; !ok || d.LAN != row.lanOnly {
				t.Fatalf("remoteList() = %s; want lan %v", out, row.lanOnly)
			}
			if !row.lanOnly && strings.Contains(out, `"lan"`) {
				t.Errorf("lan on a dashboard on both ways: %s", out)
			}
			cloud, cloudOut := remoteWaysList(t, engine, "cloud")
			if _, ok := cloud["d"]; ok == row.lanOnly {
				t.Errorf("remoteList(\"cloud\") = %s", cloudOut)
			}
			if row.lanOnly && cloudOut != "[]" {
				t.Errorf("the cloud's list names a LAN-only dashboard: %s", cloudOut)
			}
			if strings.Contains(cloudOut, `"lan"`) {
				t.Errorf("the cloud's list carries lan: %s", cloudOut)
			}
		})
	}
}

// pin, poll and :roles() keep working with lan = true; :remote() again puts it back on both ways.
func TestDashboardRemoteWaysWithPinPollRoles(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		Dashboard.new('alarm'):name('Alarm'):remote({ lan = true, pin = true, poll = 3 }):roles('ochrona'):pin('1234')
			:section('S', 'i'):build()
		Dashboard.new('back'):remote({ lan = true }):remote():section('S', 'i'):build()
	`); err != nil {
		t.Fatal(err)
	}
	all, out := remoteWaysList(t, engine, "")
	if a := all["alarm"]; !a.Pin || strings.Join(a.Roles, ",") != "ochrona" || !a.LAN {
		t.Errorf("alarm: %s", out)
	}
	if poll := luaOut(t, engine, `_dashboards['alarm']._remote.poll`); poll != "3" {
		t.Errorf("poll = %s", poll)
	}
	if b, ok := all["back"]; !ok || b.LAN {
		t.Errorf(":remote() after { lan = true }: %s", out)
	}
}

// Only { lan = true } for now: any other lan or cloud fails at the user's line, saying so;
// an unknown key names the valid ones.
func TestDashboardRemoteWaysErrors(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	const only = "only { lan = true } is supported for now"
	for script, want := range map[string]string{
		`{ cloud = true }`:               only,
		`{ cloud = false }`:              only,
		`{ lan = false }`:                only,
		`{ lan = true, cloud = true }`:   only,
		`{ lan = true, cloud = false }`:  only,
		`{ lan = false, cloud = false }`: only,
		`{ lan = 'yes' }`:                only,
		`{ cloud = 1 }`:                  only,
		`{ wifi = true }`:                `unknown option "wifi" (pin, poll, lan)`,
	} {
		_, err := engine.Execute("local x = 1\nDashboard.new('a'):remote(" + script + ")")
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), ":2:") {
			t.Errorf("%s: %v; want %q at line 2", script, err, want)
		}
	}
	// a section handle passes the error on at the same line
	_, err := engine.Execute("local x = 1\nDashboard.new('b'):section('S', 'i'):remote({ cloud = true })")
	if err == nil || !strings.Contains(err.Error(), only) || !strings.Contains(err.Error(), ":2:") {
		t.Errorf("section handle: %v", err)
	}
	// :remote() and :remote(false) as before
	if _, err := engine.Execute(`Dashboard.new('c'):remote():remote(false):remote(true):section('S', 'i'):build()`); err != nil {
		t.Errorf(":remote(), :remote(false): %v", err)
	}
}

// A notification opening a LAN-only dashboard goes without open: its id stays off the cloud.
func TestCloudNotifyOpenLANOnly(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	out, err := engine.Execute(`
		SENT = {}
		__go_cloud_notify = function(json) SENT[#SENT + 1] = JSON.decode(json); return true end
		Notify.LIMITS = { minute = 100, hour = 100 } -- nine in a row, more than "general" may
		Dashboard.new('home'):remote():section('S', 'i'):build()
		Dashboard.new('sejf'):remote({ lan = true }):section('S', 'i'):build()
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
		Notify.new('J'):open('sejf'):send()
		local out = {}
		for i = 1, 10 do out[i] = tostring(SENT[i].open) end
		return table.concat(out, ' ')
	`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "/d/home nil nil /d/nieznany nil nil nil /d/home nil nil" {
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
		Dashboard.new('sejf'):remote({ lan = true }):section('S', 'i'):build()
	`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, way string
		ok      bool
	}{
		{"home", "cloud", true}, {"home", "lan", true},
		{"sejf", "lan", true}, {"sejf", "cloud", false},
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
		Dashboard.new('sejf'):name('Sejf'):remote({ lan = true }):tabGroup('dom'):section('S', 'i'):build()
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
		:remote({ lan = true }):roles("domownicy")`); e != "" {
		t.Fatalf("chain: %s", e)
	}
	if out := luaOut(t, engine, `Dashboard.API.remoteList("cloud")`); strings.Contains(out, "zakupy_dom_lista") {
		t.Errorf("the cloud's list: %s", out)
	}
	if out := luaOut(t, engine, `Dashboard.API.remoteList()`); !strings.Contains(out, `"zakupy_dom_lista"`) || !strings.Contains(out, `"domownicy"`) || !strings.Contains(out, `"lan":true`) {
		t.Errorf("the LAN's list: %s", out)
	}
	for _, spec := range []string{`{ cloud = true }`, `{ lan = false }`, `{ lan = true, cloud = true }`, `{ lan = 1 }`} {
		if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):dashboard("lista"):remote(`+spec+`)`); !strings.Contains(e, "only { lan = true } is supported for now") {
			t.Errorf("%s: %q", spec, e)
		}
	}
	if e := module(t, engine, `Plugin.getPlugin("@jan/zakupy-dom"):dashboard("lista"):remote()`); e != "" {
		t.Errorf(":remote(): %q", e)
	}
}
