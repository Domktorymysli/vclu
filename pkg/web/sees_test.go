package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
)

// The house of the report's contract tests (#442): one device for each reason, and every kind of
// data the apps' report must never carry (PINs, a password, addresses, a MAC, a serial number, a
// plugin secret; the token and the API key come from the env).
const seesModule = `
local function dev(v)
    return { _lastState = v, get = function(s) return s._lastState end,
        set = function(s, i, x) s._lastState = x end, onChange = function() return function() end end }
end
local secret = 'MAC AA:BB:CC:11:22:33, IP 10.0.0.7, serial SN-99887766, password Haslo123'

expose(dev(0), 'light', { id = 'lampa', name = 'Lampa', area = 'Salon', description = secret }):remote()
expose(dev(0), 'switch', { id = 'gniazdko', name = 'Gniazdko', area = 'Kuchnia' })
expose(dev(0), 'light', { id = 'biurko', name = 'Biurko', area = 'Biuro' }):remote():roles('gosia')
expose(dev(0), 'switch', { id = 'brama', name = 'Brama', area = 'Podjazd' }):remote({ pin = true })
expose(dev(21), 'temperature', { id = 'temp', name = 'Temperatura', area = 'Salon' }):remote({ readonly = true })
expose(dev(0), 'switch', { id = 'furtka', name = 'Furtka', area = 'Podjazd' }):remote({ confirm = true }):pin('48213')
expose(dev(0), 'switch', { id = 'piec', name = 'Piec', area = 'Kotłownia' }):remote(false)
expose(dev(0), 'switch', { path = 'CLU212345678.DOU0475', name = 'DOU0475', area = 'Salon' }):remote()
expose(dev(0), 'light', { id = 'l1', name = 'Światło', area = 'Kuchnia' }):remote()
expose(dev(0), 'light', { id = 'l2', name = 'światło', area = 'Kuchnia' }):remote()
expose(dev(0), 'light', { id = 'l3', name = 'Światło', area = 'Salon' }):remote()
expose(dev(0), 'switch', { id = 'wentylator', name = 'Wentylator' }):remote()
expose(dev(0), 'switch', { id = 'pompa', name = 'Pompa', area = 'Garaż' })
expose(dev(0), 'switch', { id = 'okap', name = 'Okap', area = 'Kuchnia' })
expose({ get = function() error('offline') end, onChange = function() return function() end end },
    'light', { id = 'ganek', name = 'Ganek', area = 'Ganek' }):remote()
expose(dev(0), 'switch', { id = 'grzalka', name = 'Grzałka', area = 'Łazienka' }):remote():automations(false)

Camera.register('front', { url = 'rtsp://admin:Haslo123@192.168.1.64/stream' })
Dashboard.new('dom'):name('Dom'):remote():section('S', 'house'):build()
Dashboard.new('alarm'):name('Alarm'):remote({ pin = true }):roles('gosia'):pin('91370')
    :section('S', 'shield'):image('cam', 'Kamera', Camera.snapshotUrl('front')):build()
`

// seesPlugin is a plugin with a secret and an action the cloud may call.
const seesPlugin = `
PluginSandbox:create("@vclu/zakupy", { actions = {
    add = { allowed = true, description = "Dodaj", params = { item = { type = "string", required = true } } },
} })
PluginSandbox:setSecrets("@vclu/zakupy", { apiKey = "PLUGINSECRET9" })
local r, e = PluginSandbox:execute("@vclu/zakupy", [==[
    local p = Plugin:new("zakupy", {})
    p:action("add", function(a) return "ok" end)
]==])
assert(e == nil, tostring(e))
Plugin.getPlugin("@vclu/zakupy"):action("add"):remote():pin("73519")
`

const (
	install13 = "fedcba9876543210fedcba9876543210"
	seesNow   = "2026-12-16T21:00:00Z"
)

type seesEnv struct {
	*historyEnv
	engine        *lua.LuaEngine
	tunnel, lan   http.Handler
	token, token2 string
	clock         time.Time
}

type pluginNames struct{ PluginController }

func (pluginNames) PluginName(id string) any {
	if id == "@vclu/zakupy" {
		return map[string]string{"pl": "Zakupy", "en": "Shopping"}
	}
	return nil
}

func newSeesEnv(t *testing.T, module string) *seesEnv {
	t.Helper()
	dashCache.Invalidate()
	e := newHistoryEnv(t)
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if err := os.MkdirAll(filepath.Join(e.dir, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, "modules", "dom.lua"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, r := range engine.LoadUserModules(e.dir) {
		if !r.OK {
			t.Fatalf("module %s: %s", r.Name, r.Error)
		}
	}
	if _, err := engine.Execute(seesPlugin); err != nil {
		t.Fatal(err)
	}
	e.s.luaExecutor = engine
	e.s.pluginController = pluginNames{}
	withAutomations(t, e)

	// the page: Pompa hidden in the Cloud column itself, Okap opened read-only; Lampa and
	// Temperatura open for automations
	for _, step := range []struct{ url, body string }{
		{"/api/access/profiles", `{"name":"chmura","default":"hidden","objects":{"vclu:pompa":"hidden","vclu:okap":"readonly"}}`},
		{"/api/access/assignments", `{"assignments":{"cloud":["chmura"]}}`},
		{"/api/access", `{"path":"vclu:lampa","integration":"automations","access":"full"}`},
		{"/api/access", `{"path":"vclu:temp","integration":"automations","access":"full"}`},
		{"/api/access", `{"path":"vclu:lampa","integration":"homekit","access":"readonly"}`},
	} {
		if w := e.do(t, "POST", step.url, step.body, "session"); w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", step.url, step.body, w.Code, w.Body.String())
		}
	}

	e.s.SetLocalAccess(newLocal(t, t.TempDir()))
	g, err := e.s.local.Issue("cloud:12", install12)
	if err != nil {
		t.Fatal(err)
	}
	g2, err := e.s.local.Issue("cloud:13", install13)
	if err != nil {
		t.Fatal(err)
	}
	m := proto.Members{Type: proto.TypeMembers, Version: 1, Members: []proto.Member{
		{User: "cloud:12", Name: "Anna", Role: "member", Apps: []proto.App{{Install: install12, Client: proto.ClientApp}}},
		{User: "cloud:13", Name: "Gosia", Role: "member", Roles: []string{"gosia"},
			Apps: []proto.App{{Install: install13, Client: proto.ClientApp}}},
	}}
	for i := 14; i <= 19; i++ {
		m.Members = append(m.Members, proto.Member{User: fmt.Sprintf("cloud:%d", i), Name: "Gość", Role: "member"})
	}
	e.s.local.SetMembers(m)
	se := &seesEnv{historyEnv: e, engine: engine, tunnel: e.s.TunnelHandler(), lan: e.s.LocalHandler(),
		token: g.Token, token2: g2.Token, clock: time.Date(2026, 12, 16, 21, 0, 0, 0, time.UTC)}
	e.s.seesLimit.now = func() time.Time { return se.clock }
	return se
}

// viaTunnel asks as actor through the cloud, with extra headers and a query the house must not use.
func (e *seesEnv) viaTunnel(actor, target string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Header.Set(proto.HeaderActor, actor)
	req.Header.Set(proto.HeaderRole, "member")
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.tunnel.ServeHTTP(w, req)
	return w
}

func (e *seesEnv) viaLAN(token, target string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.lan.ServeHTTP(w, req)
	return w
}

func decodeSees(t *testing.T, w *httptest.ResponseRecorder) SeesReport {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var r SeesReport
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("%v: %s", err, w.Body.String())
	}
	return r
}

func seenIDs(r SeesReport) map[string]SeesDevice {
	out := map[string]SeesDevice{}
	for _, d := range r.Devices {
		out[d.ID] = d
	}
	return out
}

func findingsByID(list []SeesFinding) map[string]SeesFinding {
	out := map[string]SeesFinding{}
	for _, f := range list {
		out[f.ID] = f
	}
	return out
}

// Contract: who sees what and why, through the tunnel and the LAN listener alike.
func TestSeesContract(t *testing.T) {
	e := newSeesEnv(t, seesModule)
	for name, get := range map[string]func() *httptest.ResponseRecorder{
		"tunnel": func() *httptest.ResponseRecorder { return e.viaTunnel("cloud:12", PathSees) },
		"lan":    func() *httptest.ResponseRecorder { return e.viaLAN(e.token, PathSees) },
	} {
		t.Run(name, func(t *testing.T) {
			w := get()
			if cc := w.Header().Get("Cache-Control"); cc != "private, no-store" {
				t.Errorf("Cache-Control = %q", cc)
			}
			r := decodeSees(t, w)
			if r.Version != 1 || r.GeneratedAt == "" || !r.RolesKnown || len(r.Roles) != 0 {
				t.Errorf("head = %+v", r)
			}
			seen := seenIDs(r)
			for _, id := range []string{"vclu:lampa", "vclu:temp", "vclu:furtka", "CLU212345678.DOU0475", "vclu:okap", "vclu:ganek"} {
				if _, ok := seen[id]; !ok {
					t.Errorf("%s not seen", id)
				}
			}
			// what the person does not get: counted, never named
			if len(r.NotSeen) != 0 || len(r.Dashboards.NotSeen) != 0 || r.Counts.NotSeen != 5 || r.Counts.DashboardsNotSeen != 1 {
				t.Errorf("not seen = %+v %+v, counts %+v", r.NotSeen, r.Dashboards.NotSeen, r.Counts)
			}

			// access, PIN and confirmation, readable, channels
			if d := seen["vclu:temp"]; d.Access != "readonly" || d.Pin || d.Confirm || d.Readable == nil || !*d.Readable ||
				d.Channels["app"] != "readonly" || d.Channels["voice"] != "readonly" {
				t.Errorf("temp = %+v", d)
			}
			if d := seen["vclu:furtka"]; d.Access != "full" || !d.Pin || !d.Confirm {
				t.Errorf("furtka = %+v", d)
			}
			if d := seen["vclu:okap"]; d.Access != "readonly" {
				t.Errorf("okap opened read-only on the page = %+v", d)
			}
			if d := seen["vclu:lampa"]; d.Access != "full" || d.Pin || d.Confirm || d.Aliases == nil || len(d.Aliases) != 0 ||
				d.Channels["homekit"] != "readonly" || d.Channels["mqtt"] != "full" || d.Channels["assistant"] != "full" ||
				len(d.Channels) != len(seesChannels) || d.Area == nil || *d.Area != "Salon" || d.Automations != "full" {
				t.Errorf("lampa = %+v", d)
			}
			if d := seen["vclu:ganek"]; d.Readable == nil || *d.Readable {
				t.Errorf("ganek = %+v", d)
			}

			warnings := findingsByID(r.Warnings)
			for id, field := range map[string]string{
				"name_id_only:CLU212345678.DOU0475": "name",
				"name_duplicate:światło":            "name",
				"no_area:vclu:wentylator":           "area",
				"state_unreadable:vclu:ganek":       "state",
			} {
				f, ok := warnings[id]
				if !ok {
					t.Errorf("%s missing: %+v", id, r.Warnings)
					continue
				}
				if f.Fix.Field != field || f.Fix.Where == "" || f.Suggestion != nil || f.Fixable || f.Fix.File != "" {
					t.Errorf("%s = %+v", id, f)
				}
			}
			if f := warnings["name_duplicate:światło"]; len(f.Devices) != 2 || f.Devices[0].ID != "vclu:l1" || f.Devices[1].ID != "vclu:l2" {
				t.Errorf("duplicate in one area = %+v (Salon's is not one)", f.Devices)
			}
			if len(r.Warnings) != 4 {
				t.Errorf("warnings = %+v", r.Warnings)
			}

			if len(r.Dashboards.Seen) != 1 || r.Dashboards.Seen[0].ID != "dom" {
				t.Errorf("dashboards seen = %+v", r.Dashboards.Seen)
			}
			if len(r.Actions) != 1 || r.Actions[0].Plugin != "@vclu/zakupy" || !r.Actions[0].Pin ||
				!reflect.DeepEqual(r.Actions[0].PluginName, map[string]any{"pl": "Zakupy", "en": "Shopping"}) {
				t.Errorf("actions = %+v", r.Actions)
			}
			if r.Counts.Devices != len(r.Devices) || r.Truncated {
				t.Errorf("counts = %+v", r.Counts)
			}
		})
	}

	// the panel's view says why and where to fix it
	r := decodeSees(t, e.do(t, "GET", "/api/access/sees?lang=en&role=everyone", "", "session"))
	notSeen := findingsByID(r.NotSeen)
	for id, where := range map[string]string{
		"not_exposed:vclu:gniazdko":     whereAccessPage,
		"roles:vclu:biurko":             whereModule,
		"pin_missing:vclu:brama":        whereModule,
		"kept_home:vclu:piec":           whereModule,
		"hidden_access_page:vclu:pompa": whereAccessPage,
	} {
		f, ok := notSeen[id]
		if !ok {
			t.Errorf("%s not listed: %+v", id, r.NotSeen)
			continue
		}
		if f.Fix.Where != where || f.Fix.Field == "" || f.Fix.Hint.Code == "" || f.Fix.Hint.Text == "" {
			t.Errorf("%s fix = %+v", id, f.Fix)
		}
		if f.Suggestion != nil || f.Fixable || f.Severity == "" || f.Device == nil || f.Device.ID != f.ID[strings.Index(f.ID, ":")+1:] {
			t.Errorf("%s = %+v", id, f)
		}
	}
	if f := notSeen["roles:vclu:biurko"]; !reflect.DeepEqual(f.Roles, []string{"gosia"}) || f.Fix.Field != "roles" {
		t.Errorf("roles finding = %+v", f)
	}
	if f := notSeen["pin_missing:vclu:brama"]; f.Fix.Field != "pin" || f.Severity != sevBlocking {
		t.Errorf("pin finding = %+v", f)
	}
	if len(r.NotSeen) != 5 || r.Counts.NotSeen != 5 {
		t.Errorf("not seen = %+v", r.NotSeen)
	}
	if d := findingsByID(r.Dashboards.NotSeen)["dashboard_roles:alarm"]; d.Dashboard == nil || d.Fix.Where != whereModule ||
		!reflect.DeepEqual(d.Roles, []string{"gosia"}) {
		t.Errorf("dashboards not seen = %+v", r.Dashboards.NotSeen)
	}
}

// A person's report names only what they get: of the rest, through the tunnel and on the LAN
// alike, only the counts (#442).
func TestSeesOthersOnlyCounted(t *testing.T) {
	e := newSeesEnv(t, seesModule)
	others := []string{ // what Anna does not get: names, ids, the roles that would open them
		"Gniazdko", "gniazdko", "Biurko", "biurko", "Brama", "brama", "Piec", "piec", "Pompa", "pompa",
		"Alarm", "alarm", "gosia", "Kotłownia", "Garaż", "Biuro",
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"tunnel": e.viaTunnel("cloud:12", PathSees), "lan": e.viaLAN(e.token, PathSees),
	} {
		body := w.Body.String()
		for _, s := range others {
			if strings.Contains(body, s) {
				t.Errorf("%s: Anna's report names %q", name, s)
			}
		}
		r := decodeSees(t, w)
		if r.Counts.NotSeen != 5 || r.Counts.DashboardsNotSeen != 1 {
			t.Errorf("%s: counts = %+v", name, r.Counts)
		}
	}
	// Gosia gets Biurko and the Alarm; what she does not get stays a number
	r := decodeSees(t, e.viaTunnel("cloud:13", PathSees))
	if _, ok := seenIDs(r)["vclu:biurko"]; !ok || len(r.NotSeen) != 0 || r.Counts.NotSeen != 4 || r.Counts.DashboardsNotSeen != 0 {
		t.Errorf("Gosia: devices %v, not seen %+v, counts %+v", seenIDs(r), r.NotSeen, r.Counts)
	}
	if strings.Contains(e.viaTunnel("cloud:13", PathSees).Body.String(), "Gniazdko") {
		t.Errorf("Gosia's report names a device she does not get")
	}
}

// The three reasons an automation from the app does not reach a device, told apart.
func TestSeesAutomations(t *testing.T) {
	e := newSeesEnv(t, seesModule)
	r := decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	auto := findingsByID(r.Automations)
	if f := auto["automations_hidden:vclu:furtka"]; f.Fix.Where != whereAccessPage || f.Fix.Field != "access" {
		t.Errorf("the column = %+v", f)
	}
	if f := auto["automations_module:vclu:grzalka"]; f.Fix.Where != whereModule || f.Fix.Field != "access" || f.Fix.File != "" {
		t.Errorf("the module = %+v", f)
	}
	if _, ok := auto["automations_app_off:home"]; ok {
		t.Errorf("app setting on, yet %+v", r.Automations)
	}
	if _, ok := auto["automations_hidden:vclu:lampa"]; ok {
		t.Errorf("lampa is open for automations")
	}
	if d := seenIDs(r)["vclu:temp"]; d.Automations != "readonly" {
		t.Errorf("a read-only device for automations = %q", d.Automations)
	}

	if err := config.SetAutomations(e.dir, true, false); err != nil {
		t.Fatal(err)
	}
	r = decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	f, ok := findingsByID(r.Automations)["automations_app_off:home"]
	if !ok || f.Fix.Where != whereAutomationsPage || f.Fix.Field != "app" || f.Fix.Current != false || f.Device != nil {
		t.Errorf("app off = %+v", r.Automations)
	}
	if d := seenIDs(r)["vclu:lampa"]; d.Automations != "hidden" {
		t.Errorf("lampa with the app off = %q", d.Automations)
	}
}

// Each person gets their own report: a role or a person named in the query, the headers the LAN
// does not take, or a body is never used.
func TestSeesOwnReportOnly(t *testing.T) {
	e := newSeesEnv(t, seesModule)
	hasBiurko := func(r SeesReport) bool { _, ok := seenIDs(r)["vclu:biurko"]; return ok }

	anna := []SeesReport{
		decodeSees(t, e.viaTunnel("cloud:12", PathSees)),
		decodeSees(t, e.viaTunnel("cloud:12", PathSees+"?role=gosia&roles=gosia&actor=cloud:13&user=cloud:13&person=cloud:13")),
		decodeSees(t, e.viaTunnel("cloud:12", PathSees, "X-Vclu-Roles", "gosia")),
		decodeSees(t, e.viaLAN(e.token, PathSees+"?role=gosia&actor=cloud:13")),
		decodeSees(t, e.viaLAN(e.token, PathSees, proto.HeaderActor, "cloud:13", proto.HeaderRole, "owner")),
	}
	for i, r := range anna {
		if hasBiurko(r) || len(r.Roles) != 0 || len(r.Dashboards.Seen) != 1 {
			t.Errorf("Anna's request %d got another's report: roles %v, devices %v", i, r.Roles, seenIDs(r))
		}
	}
	for i, r := range []SeesReport{decodeSees(t, e.viaTunnel("cloud:13", PathSees)), decodeSees(t, e.viaLAN(e.token2, PathSees))} {
		if !hasBiurko(r) || !reflect.DeepEqual(r.Roles, []string{"gosia"}) || len(r.Dashboards.Seen) != 2 {
			t.Errorf("Gosia's report %d: roles %v, devices %v", i, r.Roles, seenIDs(r))
		}
	}

	// not a member, no cloud headers, a bad token, a client of the device API: nothing
	if w := e.viaTunnel("cloud:99", PathSees); w.Code != http.StatusNotFound {
		t.Errorf("not a member: %d", w.Code)
	}
	req := httptest.NewRequest(http.MethodGet, PathSees, nil)
	w := httptest.NewRecorder()
	e.tunnel.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("without the cloud's headers: %d", w.Code)
	}
	if w := e.viaLAN("vclu_local_nope", PathSees); w.Code != http.StatusUnauthorized {
		t.Errorf("a bad token: %d", w.Code)
	}
	// read-only: no other method
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		req := httptest.NewRequest(m, PathSees, strings.NewReader(`{"role":"gosia"}`))
		req.Header.Set(proto.HeaderActor, "cloud:12")
		req.Header.Set(proto.HeaderRole, "member")
		w := httptest.NewRecorder()
		e.tunnel.ServeHTTP(w, req)
		if w.Code == http.StatusOK {
			t.Errorf("%s answered", m)
		}
	}
	// the panel's route is not on the remote listeners
	if w := e.viaTunnel("cloud:12", "/api/access/sees?role=gosia"); w.Code != http.StatusNotFound {
		t.Errorf("the panel's view through the tunnel: %d", w.Code)
	}
	if w := e.viaLAN(e.token, "/api/access/sees?role=gosia"); w.Code != http.StatusNotFound {
		t.Errorf("the panel's view on the LAN: %d", w.Code)
	}
}

// Nothing secret reaches the apps' report: the fixture has each kind, and the panel's view is the
// only one with the module's file.
func TestSeesNoSecrets(t *testing.T) {
	e := newSeesEnv(t, seesModule)
	forbidden := []string{
		"48213", "91370", "73519", // the device's, the dashboard's and the action's PINs
		"Haslo123", "admin:", "rtsp://", // a camera's password and address
		"192.168.1.64", "10.0.0.7", "192.168.1.20", // addresses, the LAN listener's too
		"AA:BB:CC", "SN-99887766", "PLUGINSECRET9", // a MAC, a serial number, a plugin secret
		e.token, e.token2, e.apiKey, e.session, "vclu_local_", // tokens, the API key, the panel's session
		e.dir, "dom.lua", "modules/", `"file"`, `"line"`, // paths and the module's place
		"description", "pin\":\"",
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"tunnel": e.viaTunnel("cloud:12", PathSees), "tunnel gosia": e.viaTunnel("cloud:13", PathSees),
		"lan": e.viaLAN(e.token, PathSees), "lan gosia": e.viaLAN(e.token2, PathSees),
	} {
		body := w.Body.String()
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, w.Code, body)
		}
		for _, f := range forbidden {
			if f != "" && strings.Contains(body, f) {
				t.Errorf("%s carries %q", name, f)
			}
		}
	}

	// the panel's view has the module's file and line, from modules/ on, for fixes in a module
	r := decodeSees(t, e.do(t, "GET", "/api/access/sees?role=everyone", "", "session"))
	f := findingsByID(r.NotSeen)["roles:vclu:biurko"]
	if f.Fix.File != "modules/dom.lua" || f.Fix.Line != 10 {
		t.Errorf("panel fix = %+v", f.Fix)
	}
	if f := findingsByID(r.NotSeen)["not_exposed:vclu:gniazdko"]; f.Fix.File != "" {
		t.Errorf("a fix on the Access page names a file: %+v", f.Fix)
	}
}

// The panel's view for a role is the report a member with that role gets, plus what they do
// not get and the module's place; only the panel's own session sees it.
func TestSeesPanelMatchesReport(t *testing.T) {
	e := newSeesEnv(t, seesModule)
	norm := func(r SeesReport) SeesReport {
		r.GeneratedAt, r.AvailableRoles = "", nil
		r.NotSeen, r.Dashboards.NotSeen = []SeesFinding{}, []SeesFinding{}
		for _, list := range [][]SeesFinding{r.NotSeen, r.Warnings, r.Automations, r.Dashboards.NotSeen} {
			for i := range list {
				list[i].Fix.File, list[i].Fix.Line = "", 0
			}
		}
		return r
	}
	for role, actor := range map[string]string{"everyone": "cloud:12", "gosia": "cloud:13"} {
		panel := decodeSees(t, e.do(t, "GET", "/api/access/sees?lang=en&role="+role, "", "session"))
		if !reflect.DeepEqual(panel.AvailableRoles, []string{"gosia"}) {
			t.Errorf("roles offered = %v", panel.AvailableRoles)
		}
		app := decodeSees(t, e.viaTunnel(actor, PathSees))
		if a, b := norm(panel), norm(app); !reflect.DeepEqual(a, b) {
			pa, _ := json.Marshal(a)
			pb, _ := json.Marshal(b)
			t.Errorf("%s: panel %s\napp %s", role, pa, pb)
		}
	}
	// devices on the Access page's tab; dashboards and app actions are on the Cloud page
	if w := e.do(t, "GET", "/access?lang=en", "", "session"); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `data-parts="devices"`) || !strings.Contains(w.Body.String(), "What a role sees") {
		t.Errorf("the Access page's view: %d", w.Code)
	}
	if w := e.do(t, "GET", "/api/access/sees?role=gosia", "", "apikey"); w.Code != http.StatusForbidden {
		t.Errorf("with an API key: %d", w.Code)
	}
	if w := e.do(t, "GET", "/api/access/sees?role=gosia", "", ""); w.Code == http.StatusOK {
		t.Errorf("without a session: %d", w.Code)
	}
	if w := e.do(t, "GET", "/api/access/sees?role=Gosia%27", "", "session"); w.Code != http.StatusBadRequest {
		t.Errorf("a bad role: %d", w.Code)
	}
	pl := decodeSees(t, e.do(t, "GET", "/api/access/sees?lang=pl", "", "session"))
	if f := findingsByID(pl.NotSeen)["not_exposed:vclu:gniazdko"]; !strings.Contains(f.Fix.Hint.Text, "Chmura") {
		t.Errorf("Polish hint = %q", f.Fix.Hint.Text)
	}
}

// 10 a minute per person, 60 per home, then 429 until the minute passes.
func TestSeesRateLimits(t *testing.T) {
	e := newSeesEnv(t, `expose({ get = function() return 0 end }, 'switch', { id = 'x', name = 'X', area = 'A' }):remote()`)
	for i := 0; i < 10; i++ {
		if w := e.viaTunnel("cloud:12", PathSees); w.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i+1, w.Code)
		}
	}
	w := e.viaLAN(e.token, PathSees) // the same person on the LAN
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), proto.ReasonRateLimited) {
		t.Errorf("11th request: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("429 without no-store")
	}
	// five more people take the home's 60
	for p := 13; p <= 17; p++ {
		for i := 0; i < 10; i++ {
			if w := e.viaTunnel(fmt.Sprintf("cloud:%d", p), PathSees); w.Code != http.StatusOK {
				t.Fatalf("cloud:%d request %d: %d", p, i+1, w.Code)
			}
		}
	}
	for i := 0; i < 3; i++ {
		if w := e.viaTunnel("cloud:18", PathSees); w.Code != http.StatusTooManyRequests {
			t.Errorf("61st request of the home: %d", w.Code)
		}
	}
	// refused by the home, the person keeps their own 10
	if e.s.seesLimit.person.empty("cloud:18") || e.s.seesLimit.person.buckets["cloud:18"] != nil {
		t.Errorf("a refused request took the person's token")
	}
	e.clock = e.clock.Add(time.Minute)
	if w := e.viaTunnel("cloud:12", PathSees); w.Code != http.StatusOK {
		t.Errorf("a minute later: %d", w.Code)
	}
}

// A home over 512 KB gets cut lists with whole counts.
func TestSeesOversize(t *testing.T) {
	e := newSeesEnv(t, `
for i = 1, 1000 do
    expose({ get = function() return 0 end }, 'switch',
        { id = 'd' .. i, name = string.rep('Gniazdko ', 60) .. i, area = 'Kuchnia' })
end
expose({ get = function() return 0 end }, 'switch', { id = 'widac', name = 'Widać', area = 'Salon' }):remote()
`)
	w := e.do(t, "GET", "/api/access/sees?role=everyone", "", "session")
	if w.Body.Len() > seesBytesMax {
		t.Fatalf("%d bytes", w.Body.Len())
	}
	r := decodeSees(t, w)
	if !r.Truncated || r.Counts.NotSeen != 1000 || len(r.NotSeen) >= 1000 || len(r.NotSeen) == 0 {
		t.Errorf("truncated %v, %d of %d", r.Truncated, len(r.NotSeen), r.Counts.NotSeen)
	}
	if _, ok := seenIDs(r)["vclu:widac"]; !ok || r.Counts.Devices != 1 {
		t.Errorf("devices = %+v", r.Devices)
	}
}

// A person's own report over 512 KB is cut too.
func TestSeesOversizeApp(t *testing.T) {
	e := newSeesEnv(t, `
for i = 1, 1000 do
    expose({ get = function() return 0 end }, 'switch',
        { id = 'd' .. i, name = string.rep('Gniazdko ', 60) .. i, area = 'Kuchnia' }):remote()
end
`)
	w := e.viaLAN(e.token, PathSees)
	if w.Body.Len() > seesBytesMax {
		t.Fatalf("%d bytes", w.Body.Len())
	}
	r := decodeSees(t, w)
	if !r.Truncated || r.Counts.Devices != 1000 || len(r.Devices) >= 1000 || len(r.Devices) == 0 {
		t.Errorf("truncated %v, %d of %d", r.Truncated, len(r.Devices), r.Counts.Devices)
	}
}

// The codes the apps translate: every code and hint has its English and Polish text, and the
// list the docs and the apps copy (testdata/sees/codes.json) is this one.
func TestSeesCodesFixture(t *testing.T) {
	type entry struct {
		Severity string `json:"severity"`
		Field    string `json:"field"`
		Where    string `json:"where"`
		Hint     string `json:"hint"`
		EN       string `json:"en"`
		PL       string `json:"pl"`
	}
	want := struct {
		Codes map[string]entry             `json:"codes"`
		Hints map[string]map[string]string `json:"hints"`
	}{Codes: map[string]entry{}, Hints: map[string]map[string]string{}}
	for code, c := range seesCodes {
		if c.text.en == "" || c.text.pl == "" || seesHints[c.hint].en == "" || seesHints[c.hint].pl == "" {
			t.Errorf("%s: a text is missing", code)
		}
		want.Codes[code] = entry{c.severity, c.field, c.where, c.hint, c.text.en, c.text.pl}
	}
	for h, txt := range seesHints {
		want.Hints[h] = map[string]string{"en": txt.en, "pl": txt.pl}
	}
	b, _ := json.MarshalIndent(want, "", "  ")
	b = append(b, '\n')
	p := filepath.Join("testdata", "sees", "codes.json")
	if os.Getenv("UPDATE_SEES") != "" {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, b, 0o644)
	}
	got, err := os.ReadFile(p)
	if err != nil || string(got) != string(b) {
		t.Errorf("%s differs from the codes (UPDATE_SEES=1 go test -run TestSeesCodesFixture ./pkg/web)", p)
	}
}

// One place lists the channels; each seen device has every one of them.
func TestSeesChannelsOnePlace(t *testing.T) {
	saved := seesChannels
	t.Cleanup(func() { seesChannels = saved })
	seesChannels = append(seesChannels, seesChannel{"extra", "mcp"})
	e := newSeesEnv(t, `expose({ get = function() return 0 end }, 'switch', { id = 'x', name = 'X', area = 'A' }):remote()`)
	r := decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	if len(r.Devices) != 1 || r.Devices[0].Channels["extra"] == "" || len(r.Devices[0].Channels) != len(saved)+1 {
		t.Errorf("channels = %+v", r.Devices)
	}
}

// A device with a PIN or a confirmation is read-only in HomeKit, as the bridge makes it.
func TestSeesGuardedHomeKitReadonly(t *testing.T) {
	e := newSeesEnv(t, `
		expose({ get = function() return 0 end }, 'switch', { id = 'p', name = 'P', area = 'A' }):pin(1234):remote({ pin = true })
		expose({ get = function() return 0 end }, 'switch', { id = 'c', name = 'C', area = 'A' }):confirm():remote()
		expose({ get = function() return 0 end }, 'switch', { id = 'x', name = 'X', area = 'A' }):remote()`)
	r := decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	want := map[string]string{"P": "readonly", "C": "readonly", "X": "full"}
	for _, d := range r.Devices {
		if w, ok := want[d.Name]; ok {
			if d.Channels["homekit"] != w {
				t.Errorf("%s: homekit %q, want %q", d.Name, d.Channels["homekit"], w)
			}
			delete(want, d.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("not in the report: %v", want)
	}
}

// The apps' report for the fixture's member without roles, as the docs and the apps show it
// (testdata/sees/example.json; generatedAt fixed).
func TestSeesExample(t *testing.T) {
	e := newSeesEnv(t, seesModule)
	r := decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	r.GeneratedAt = seesNow
	b, _ := json.MarshalIndent(r, "", "  ")
	b = append(b, '\n')
	p := filepath.Join("testdata", "sees", "example.json")
	if os.Getenv("UPDATE_SEES") != "" {
		_ = os.WriteFile(p, b, 0o644)
	}
	if got, err := os.ReadFile(p); err != nil || string(got) != string(b) {
		t.Errorf("%s differs (UPDATE_SEES=1 go test -run TestSeesExample ./pkg/web):\n%s", p, b)
	}
}

// Objects from the Object Manager: a name that is only its id is fixed there, and one the page
// closes on every column is listed as hidden on the Access page.
func TestSeesRegistry(t *testing.T) {
	e := newSeesEnv(t, `expose({ get = function() return 0 end }, 'switch', { id = 'x', name = 'X', area = 'A' }):remote()`)
	for _, body := range []string{
		`{"path":"CLU212345678.DOU0001","integration":"cloud","access":"full"}`,
		`{"path":"CLU212345678.DOU0003","integration":"mqtt","access":"hidden"}`,
		`{"path":"CLU212345678.DOU0003","integration":"homekit","access":"hidden"}`,
	} {
		if w := e.do(t, "POST", "/api/access", body, "session"); w.Code != http.StatusOK {
			t.Fatalf("%s: %d", body, w.Code)
		}
	}
	if _, err := e.engine.Execute(`
		local function reg(id, name)
			_registry['CLU212345678.' .. id] = { _clu = 'CLU212345678', _objId = id, _type = 'DOUT', _name = name,
				get = function() return 0 end, onChange = function() return function() end end }
		end
		reg('DOU0001', 'DOU0001')
		reg('DOU0003', 'Schowek')
		exposeRegistry()
	`); err != nil {
		t.Fatal(err)
	}
	r := decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	if f, ok := findingsByID(r.Warnings)["name_id_only:CLU212345678.DOU0001"]; !ok || f.Fix.Where != whereObjectManager {
		t.Errorf("an OM name = %+v", r.Warnings)
	}
	// closed on every column it was never exposed: the panel lists it, the apps never hear of it
	for _, w := range []*httptest.ResponseRecorder{e.viaTunnel("cloud:13", PathSees), e.viaLAN(e.token2, PathSees)} {
		if strings.Contains(w.Body.String(), "DOU0003") || strings.Contains(w.Body.String(), "Schowek") {
			t.Errorf("a closed object in the apps' report: %s", w.Body.String())
		}
	}
	panel := decodeSees(t, e.do(t, "GET", "/api/access/sees?role=everyone", "", "session"))
	if f, ok := findingsByID(panel.NotSeen)["hidden_access_page:CLU212345678.DOU0003"]; !ok || f.Fix.Where != whereAccessPage ||
		f.Device.Name != "Schowek" {
		t.Errorf("closed on every column = %+v", panel.NotSeen)
	}

	// a module exposing an OM object without a name of its own: the OM name, as the app shows it
	if _, err := e.engine.Execute(`
		_registry['CLU212345678.DOU0004'] = { _clu = 'CLU212345678', _objId = 'DOU0004', _type = 'DOUT', _name = 'Lampa salon',
			get = function() return 0 end, onChange = function() return function() end end }
		expose(_registry['CLU212345678.DOU0004'], 'light', { area = 'Salon' }):remote()
	`); err != nil {
		t.Fatal(err)
	}
	r = decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	if d := seenIDs(r)["CLU212345678.DOU0004"]; d.Name != "Lampa salon" {
		t.Errorf("OM name = %+v", d)
	}
	if _, ok := findingsByID(r.Warnings)["name_id_only:CLU212345678.DOU0004"]; ok {
		t.Errorf("an OM name taken for an id")
	}
}

// Only devices the cloud gets are read: a device kept home is never asked for its state.
func TestSeesReadsOnlyOffered(t *testing.T) {
	e := newSeesEnv(t, `
reads = { n = 0 }
expose({ getValue = function() reads.n = reads.n + 1 return 1 end }, 'switch', { id = 'dom', name = 'Dom', area = 'A' }):remote(false)
expose({ getValue = function() reads.n = reads.n + 1 return 1 end }, 'switch', { id = 'nie', name = 'Nie', area = 'A' })
`)
	decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	if n, err := e.engine.Execute(`return tostring(reads.n)`); err != nil || n != "0" {
		t.Errorf("reads = %s %v", n, err)
	}
}

// Without the members list the house does not know the roles, and says so.
func TestSeesRolesUnknown(t *testing.T) {
	e := newSeesEnv(t, seesModule)
	e.s.local = nil
	r := decodeSees(t, e.viaTunnel("cloud:12", PathSees))
	if r.RolesKnown {
		t.Errorf("roles known without a members list")
	}
	if _, ok := seenIDs(r)["vclu:biurko"]; ok || r.Counts.NotSeen != 5 || r.Counts.DashboardsNotSeen != 1 {
		t.Errorf("devices %v, counts %+v", seenIDs(r), r.Counts)
	}
	in := seesInput{facts: []seesFact{{Path: "vclu:biurko", Offered: true, Roles: []string{"gosia"}}},
		dashboards: []seesDash{{DashboardInfo: proto.DashboardInfo{ID: "alarm", Roles: []string{"gosia"}}, LAN: true, Cloud: true}}, column: func(string) string { return "hidden" }}
	p := seesBuild(in, seesViewer{panel: true, lang: "en"}, time.Now())
	if f, ok := findingsByID(p.NotSeen)["roles_unknown:vclu:biurko"]; !ok || !reflect.DeepEqual(f.Roles, []string{"gosia"}) {
		t.Errorf("not seen = %+v", p.NotSeen)
	}
	if _, ok := findingsByID(p.Dashboards.NotSeen)["roles_unknown:alarm"]; !ok {
		t.Errorf("dashboards = %+v", p.Dashboards.NotSeen)
	}
}
