package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	lua "github.com/yuin/gopher-lua"
)

func permissionsLoader(t *testing.T, repos []config.PluginRepository, installed []config.InstalledPlugin) *Loader {
	t.Helper()
	dir := t.TempDir()
	mc := config.VCLUConfig{Plugins: &config.VCLUPluginsConfig{Repositories: repos, Installed: installed}}
	data, err := json.Marshal(mc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".vclu.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return NewLoader(dir)
}

func TestEffectivePermissions(t *testing.T) {
	all := Permissions{LAN: true, MQTT: true, Modbus: true}
	official := config.PluginRepository{Name: "vCLU Official", URL: config.OfficialPluginsRepoURL + ".git/", Enabled: true, Default: true}
	// a repository that calls itself the default but is not the official one
	impostor := config.PluginRepository{Name: "mine", URL: "https://github.com/jan/vclu-plugins", Enabled: true, Default: true}
	foreign := config.PluginRepository{Name: "jan", URL: "https://github.com/jan/foo", Enabled: true}
	l := permissionsLoader(t, []config.PluginRepository{official, impostor, foreign}, []config.InstalledPlugin{
		{ID: "@vclu/solax", Repository: "vCLU Official"},
		{ID: "@vclu/hijack", Repository: "jan"},
		{ID: "@vclu/fake-default", Repository: "mine"},
		{ID: "@vclu/by-hand"},
		{ID: "@jan/by-hand"},
		{ID: "@vclu/gone-repo", Repository: "removed"},
	})

	cases := []struct {
		id       string
		api      int
		declared *Permissions
		want     Permissions
		official bool
	}{
		// API 1 (no "api"): everything, for any plugin, as before permissions existed
		{"@vclu/solax", 0, nil, all, true},
		{"@vclu/by-hand", 0, nil, all, true},
		{"@jan/by-hand", 1, nil, all, false},
		{"@vclu/hijack", 0, &Permissions{}, all, false},
		// API 2: the declaration as written; without it the internet only
		{"@vclu/solax", 2, nil, Permissions{}, true},
		{"@vclu/solax", 2, &Permissions{LAN: true}, Permissions{LAN: true}, true},
		{"@jan/by-hand", 2, &Permissions{MQTT: true}, Permissions{MQTT: true}, false},
		// official only by where it was installed from
		{"@vclu/fake-default", 2, nil, Permissions{}, false},
		{"@vclu/gone-repo", 2, nil, Permissions{}, false},
		{"@vclu/not-installed", 2, nil, Permissions{}, false},
	}
	for _, c := range cases {
		got, _, official, _ := l.effectivePermissions(c.id, PluginManifest{API: c.api, Permissions: c.declared})
		if !slices.Equal(got.Names(), c.want.Names()) || official != c.official {
			t.Errorf("%s (api %d, declared %v): got %+v official=%v, want %+v official=%v", c.id, c.api, c.declared, got, official, c.want, c.official)
		}
	}
}

func TestManifestPermissionsParse(t *testing.T) {
	var m PluginManifest
	if err := json.Unmarshal([]byte(`{"id":"x","api":2,"permissions":{"lan":{"why":"devices"},"modbus":true}}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.Permissions == nil || strings.Join(m.Permissions.Names(), ",") != "lan,modbus" {
		t.Errorf("got %+v", m.Permissions)
	}
	var empty PluginManifest
	if err := json.Unmarshal([]byte(`{"id":"x","api":2,"permissions":{}}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Permissions == nil || len(empty.Permissions.Names()) != 0 {
		t.Errorf("an empty declaration grants nothing and is not a missing one: %+v", empty.Permissions)
	}
}

// Directory and KV names of two ids never meet, also on a case-insensitive file system.
func TestPluginIDsKeepTheirNames(t *testing.T) {
	for _, id := range []string{"@VCLU/weather", "@vclu/Weather", "@a--b/c", "@a/b--c", "@a-/b", "@a/-b", "@a/b-", "@-a/b"} {
		if validPluginID(id) {
			t.Errorf("%s accepted", id)
		}
	}
	for _, id := range []string{"@vclu/weather", "@vclu/sun-position", "@jan/foo.bar", "weather", "@vclu/pse-rce"} {
		if !validPluginID(id) {
			t.Errorf("%s refused", id)
		}
	}
	dir := t.TempDir()
	if err := NewKVStoreManager(dir).GetStore("@vclu/weather").Set("token", "secret", false, 0); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"@VCLU/weather", "@vclu--weather", "vclu--weather"} {
		if _, ok := NewKVStoreManager(dir).GetStore(other).Get("token"); ok {
			t.Errorf("%s reads @vclu/weather's KV", other)
		}
	}
}

// Plugin.apiVersion tells a plugin which contract the runtime speaks
func TestPluginAPIMaxMatchesRuntime(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "lua", "runtime", "core", "PluginAPI.lua"))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("Plugin.apiVersion = %d ", PluginAPIMax)
	if !strings.Contains(string(src), want) {
		t.Errorf("PluginAPI.lua does not set %q", want)
	}
}

// A plugin gets what it asks for as far as the user allowed it; without grants in the
// config (installed by hand, or before grants existed) what it asks for.
func TestEffectivePermissionsAllowedByGrants(t *testing.T) {
	l := permissionsLoader(t, nil, []config.InstalledPlugin{
		{ID: "@jan/shelly", Grants: &config.PluginGrants{LAN: &config.LANGrant{}}},
		{ID: "@jan/none", Grants: &config.PluginGrants{}},
		{ID: "@jan/old"},
	})
	lanMQTT := &Permissions{LAN: true, MQTT: true}
	cases := []struct {
		id   string
		api  int
		want Permissions
	}{
		{"@jan/shelly", 2, Permissions{LAN: true}}, // mqtt asked for by an update, not allowed yet
		{"@jan/none", 2, Permissions{}},
		{"@jan/none", 1, Permissions{}}, // API 1 asks for everything; the user allowed nothing
		{"@jan/old", 2, *lanMQTT},
		{"@jan/not-installed", 2, Permissions{}}, // a configuration that lists plugins without it: nothing
	}
	for _, c := range cases {
		if got, _, _, _ := l.effectivePermissions(c.id, PluginManifest{API: c.api, Permissions: lanMQTT}); !slices.Equal(got.Names(), c.want.Names()) {
			t.Errorf("%s (api %d): got %+v, want %+v", c.id, c.api, got, c.want)
		}
	}
}

// An installed plugin without grants keeps what its files on disk ask for, once: an update
// that asks for more shows it as pending instead of getting it.
func TestRecordGrantsKeepsWhatTheFilesAskFor(t *testing.T) {
	l := permissionsLoader(t, nil, []config.InstalledPlugin{{ID: "@jan/shelly", Enabled: true}})
	writeManifest := func(version, manifest string) {
		t.Helper()
		dir := filepath.Join(l.pluginsDir, "jan--shelly", version)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest("1.0.0", `{"id":"shelly","version":"1.0.0","api":2,"permissions":{"lan":{"why":"devices"}}}`)
	l.recordGrants("@jan/shelly")

	writeManifest("1.1.0", `{"id":"shelly","version":"1.1.0","api":2,"permissions":{"lan":{"why":"devices"},"mqtt":{"why":"topics"}}}`)
	l.recordGrants("@jan/shelly") // already recorded: not widened

	mc, err := config.ReadMasterConfig(l.serverDir)
	if err != nil {
		t.Fatal(err)
	}
	inst := mc.Plugins.Installed[0]
	if inst.Grants == nil || inst.Grants.LAN == nil || inst.Grants.MQTT != nil || inst.Grants.Modbus != nil {
		t.Fatalf("grants: %+v, want lan only", inst.Grants)
	}
	if got := l.PendingPermissions(inst); strings.Join(got, ",") != "mqtt" {
		t.Errorf("pending: %v, want [mqtt]", got)
	}
}

func TestValidateGrants(t *testing.T) {
	good := []config.PluginGrants{
		{LAN: &config.LANGrant{Hosts: []string{"192.168.1.20", "10.0.0.0/8", "fd00::1"}}},
		{MQTT: &config.MQTTGrant{Subscribe: []string{"shelly/#", "home/+/temp", "#"}, Publish: []string{}}},
		{},
	}
	bad := []config.PluginGrants{
		{LAN: &config.LANGrant{Hosts: []string{"shelly.local"}}},
		{LAN: &config.LANGrant{Hosts: []string{"192.168.1.0/33"}}},
		{MQTT: &config.MQTTGrant{Subscribe: []string{"shelly/#/x"}}},
		{MQTT: &config.MQTTGrant{Publish: []string{"home/kit+/temp"}}},
		{MQTT: &config.MQTTGrant{Subscribe: []string{""}}},
	}
	for _, g := range good {
		if err := ValidateGrants(g); err != nil {
			t.Errorf("%+v: %v", g, err)
		}
	}
	for _, g := range bad {
		if err := ValidateGrants(g); err == nil {
			t.Errorf("%+v accepted", g)
		}
	}
}

// The lists in the grants reach the sandbox; a plugin allowed in full has none.
func TestEffectivePermissionsLimits(t *testing.T) {
	l := permissionsLoader(t, nil, []config.InstalledPlugin{
		{ID: "@jan/shelly", Grants: &config.PluginGrants{
			LAN:  &config.LANGrant{Hosts: []string{"192.168.1.20"}},
			MQTT: &config.MQTTGrant{Subscribe: []string{"shelly/#"}, Publish: []string{}},
		}},
		{ID: "@jan/full", Grants: &config.PluginGrants{LAN: &config.LANGrant{}}},
	})
	m := PluginManifest{API: 2, Permissions: &Permissions{LAN: true, MQTT: true}}
	_, limits, _, _ := l.effectivePermissions("@jan/shelly", m)
	data, _ := json.Marshal(limits)
	if string(data) != `{"internetHosts":[],"lanHosts":["192.168.1.20"],"mqttSubscribe":["shelly/#"],"mqttPublish":[]}` {
		t.Errorf("limits: %s", data)
	}
	_, limits, _, _ = l.effectivePermissions("@jan/full", m)
	if data, _ := json.Marshal(limits); string(data) != `{"internetHosts":[]}` {
		t.Errorf("limits allowed in full: %s", data)
	}
}

// Grants keep the difference between no list (any) and an empty one (none) in .vclu.json.
func TestGrantsJSONKeepsEmptyLists(t *testing.T) {
	in := `{"lan":{},"mqtt":{"subscribe":["a/#"],"publish":[]}}`
	var g config.PluginGrants
	if err := json.Unmarshal([]byte(in), &g); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(g)
	if string(out) != in {
		t.Errorf("round trip: %s", out)
	}
}

// clu, tftp and serial wait for the user: not on install, not for a plugin without
// grants, not from the files of one installed before grants.
func TestSensitivePermissionsWaitForTheUser(t *testing.T) {
	asked := Permissions{LAN: true, CLU: true, TFTP: true, Serial: true}
	if g := asked.Grants(); g.LAN == nil || g.CLU != nil || g.TFTP != nil || g.Serial != nil {
		t.Errorf("install grants %+v, want lan only", g)
	}
	allowed, pending := asked.allowedBy(nil)
	if strings.Join(allowed.Names(), ",") != "lan" || strings.Join(pending.Names(), ",") != "clu,tftp,serial" {
		t.Errorf("without grants: allowed %+v, pending %v", allowed, pending.Names())
	}
	allowed, pending = asked.allowedBy(&config.PluginGrants{
		LAN: &config.LANGrant{}, CLU: &config.CLUGrant{}, Serial: &config.SerialGrant{Ports: []string{"/dev/ttyUSB0"}},
	})
	if strings.Join(allowed.Names(), ",") != "lan,clu,serial" || strings.Join(pending.Names(), ",") != "tftp" {
		t.Errorf("allowed by the user: %+v, pending %v", allowed, pending.Names())
	}

	l := permissionsLoader(t, nil, []config.InstalledPlugin{{ID: "@jan/rs", Enabled: true}})
	dir := filepath.Join(l.pluginsDir, "jan--rs", "1.0.0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"),
		[]byte(`{"id":"rs","version":"1.0.0","api":2,"permissions":{"serial":{"why":"port"},"mqtt":{"why":"topics"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	l.recordGrants("@jan/rs")
	mc, err := config.ReadMasterConfig(l.serverDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.PendingPermissions(mc.Plugins.Installed[0]); strings.Join(got, ",") != "serial" {
		t.Errorf("pending after recording: %v, want [serial]", got)
	}
}

// The hosts and ports of the new permissions reach the sandbox.
func TestSensitivePermissionsLimits(t *testing.T) {
	l := permissionsLoader(t, nil, []config.InstalledPlugin{{ID: "@jan/clu", Grants: &config.PluginGrants{
		CLU:    &config.CLUGrant{Hosts: []string{"192.168.1.10"}},
		TFTP:   &config.HostsGrant{},
		Serial: &config.SerialGrant{Ports: []string{"/dev/ttyUSB0"}},
	}}})
	m := PluginManifest{API: 2, Permissions: &Permissions{CLU: true, TFTP: true, Serial: true}}
	perms, limits, _, _ := l.effectivePermissions("@jan/clu", m)
	if !slices.Equal(perms.Names(), m.Permissions.Names()) {
		t.Errorf("permissions: %+v", perms)
	}
	data, _ := json.Marshal(limits)
	if string(data) != `{"internetHosts":[],"cluHosts":["192.168.1.10"],"serialPorts":["/dev/ttyUSB0"]}` {
		t.Errorf("limits: %s", data)
	}
	for _, g := range []config.PluginGrants{
		{Serial: &config.SerialGrant{Ports: []string{"ttyUSB0"}}},
		{Serial: &config.SerialGrant{Ports: []string{"/dev/../etc/passwd"}}},
		{TFTP: &config.HostsGrant{Hosts: []string{"clu.local"}}},
	} {
		if err := ValidateGrants(g); err == nil {
			t.Errorf("%+v accepted", g)
		}
	}
}

// zwave is allowed only by the user, like serial; its grant narrows it to network names.
func TestZWavePermission(t *testing.T) {
	m, err := readManifest(t, manifestWith(`{"lan": {"ports": [80]}, "zwave": {"why": "an inclusion wizard"}}`))
	if err != nil {
		t.Fatal(err)
	}
	asked := *m.Permissions
	if !asked.ZWave || asked.Why["zwave"].In("en") != "an inclusion wizard" || strings.Join(asked.Risky(), ",") != "zwave" {
		t.Fatalf("read: %+v, risky %v", asked, asked.Risky())
	}
	if out, _ := json.Marshal(asked); !strings.Contains(string(out), `"zwave":{"why":"an inclusion wizard"}`) {
		t.Errorf("marshal: %s", out)
	}
	if g := asked.Grants(); g.ZWave != nil || g.LAN == nil {
		t.Errorf("install grants %+v, want lan only", g)
	}
	if g := AllPermissions.Only([]string{"zwave"}).Grants(); g.ZWave != nil {
		t.Errorf("accepted on install: %+v", g.ZWave)
	}
	allowed, pending := asked.allowedBy(nil)
	if allowed.ZWave || strings.Join(pending.Names(), ",") != "zwave" {
		t.Errorf("without grants: allowed %v, pending %v", allowed.Names(), pending.Names())
	}
	allowed, pending = asked.allowedBy(&config.PluginGrants{LAN: &config.LANGrant{Ports: ports(80)}, ZWave: &config.ZWaveGrant{}})
	if strings.Join(allowed.Names(), ",") != "lan,zwave" || len(pending.Names()) != 0 {
		t.Errorf("allowed by the user: %v, pending %v", allowed.Names(), pending.Names())
	}
	if allowed, _ = (Permissions{}).allowedBy(&config.PluginGrants{ZWave: &config.ZWaveGrant{}}); allowed.ZWave {
		t.Error("a grant without the request allows zwave")
	}

	l := permissionsLoader(t, nil, []config.InstalledPlugin{{ID: "@jan/zw", Grants: &config.PluginGrants{
		ZWave: &config.ZWaveGrant{Networks: []string{"dom"}},
	}}})
	perms, limits, _, _ := l.effectivePermissions("@jan/zw", PluginManifest{API: 2, Permissions: &Permissions{ZWave: true}})
	data, _ := json.Marshal(limits)
	if !perms.ZWave || string(data) != `{"internetHosts":[],"zwaveNetworks":["dom"]}` {
		t.Errorf("effective %+v, limits %s", perms, data)
	}
	l = permissionsLoader(t, nil, []config.InstalledPlugin{{ID: "@jan/zw", Grants: &config.PluginGrants{ZWave: &config.ZWaveGrant{}}}})
	if _, limits, _, _ = l.effectivePermissions("@jan/zw", PluginManifest{API: 2, Permissions: &Permissions{ZWave: true}}); limits.ZWaveNetworks != nil {
		t.Errorf("no list must reach the sandbox as nil (every network): %v", limits.ZWaveNetworks)
	}

	for _, nets := range [][]string{{"dom"}, {"Dom_2", "garage"}, {}} {
		if err := ValidateGrants(config.PluginGrants{ZWave: &config.ZWaveGrant{Networks: nets}}); err != nil {
			t.Errorf("%v: %v", nets, err)
		}
	}
	for _, nets := range [][]string{{""}, {"dom-1"}, {"dom.n5"}, {"../x"}, {"dom "}, {"dóm"}, {strings.Repeat("a", 65)}} {
		if err := ValidateGrants(config.PluginGrants{ZWave: &config.ZWaveGrant{Networks: nets}}); err == nil {
			t.Errorf("%q accepted", nets)
		}
	}
	var g config.PluginGrants
	if err := json.Unmarshal([]byte(`{"zwave":{"networks":["dom"]}}`), &g); err != nil || g.ZWave == nil || g.ZWave.Networks[0] != "dom" {
		t.Errorf("grant JSON: %+v %v", g.ZWave, err)
	}
}

// Only the repository a plugin came from updates it; an entry without one takes an @vclu id
// only from the official repository.
func TestFromRepository(t *testing.T) {
	official := config.PluginRepository{Name: "vCLU Official", URL: config.OfficialPluginsRepoURL + ".git/", Enabled: true, Default: true}
	impostor := config.PluginRepository{Name: "mine", URL: "https://github.com/jan/vclu-plugins", Enabled: true, Default: true}
	notDefault := config.PluginRepository{Name: "copy", URL: config.OfficialPluginsRepoURL, Enabled: true}
	jan := config.PluginRepository{Name: "jan", URL: "https://github.com/jan/foo", Enabled: true}
	cases := []struct {
		installed config.InstalledPlugin
		repo      config.PluginRepository
		want      bool
	}{
		{config.InstalledPlugin{ID: "@vclu/solax", Repository: "vCLU Official"}, official, true},
		{config.InstalledPlugin{ID: "@vclu/solax", Repository: "vCLU Official"}, jan, false},
		{config.InstalledPlugin{ID: "@jan/foo", Repository: "jan"}, jan, true},
		{config.InstalledPlugin{ID: "@jan/foo", Repository: "jan"}, official, false},
		// recorded by name: the official repository does not take another's plugin
		{config.InstalledPlugin{ID: "@vclu/hijack", Repository: "jan"}, official, false},
		// from before repositories were recorded
		{config.InstalledPlugin{ID: "@vclu/solax"}, official, true},
		{config.InstalledPlugin{ID: "@vclu/solax"}, jan, false},
		{config.InstalledPlugin{ID: "@vclu/solax"}, impostor, false},
		{config.InstalledPlugin{ID: "@vclu/solax"}, notDefault, false},
		{config.InstalledPlugin{ID: "@jan/foo"}, jan, true},
		{config.InstalledPlugin{ID: "@jan/foo"}, official, true},
	}
	for _, c := range cases {
		if got := FromRepository(c.installed, c.repo); got != c.want {
			t.Errorf("FromRepository(%s from %q, %s) = %v, want %v", c.installed.ID, c.installed.Repository, c.repo.Name, got, c.want)
		}
	}
	if !IsOfficialRepo(official) || IsOfficialRepo(impostor) || IsOfficialRepo(notDefault) {
		t.Error("IsOfficialRepo: only the default repository at the official URL")
	}
}

// The loader hands zwave and its network list to the sandbox only once the user allowed it.
func TestZWaveReachesTheSandbox(t *testing.T) {
	manifest := `{"id":"zw","version":"1.0.0","api":2,"permissions":{"zwave":{"why":"wizard"}}}`
	for _, c := range []struct {
		grants *config.PluginGrants
		zwave  lua.LValue
		limits string
	}{
		{&config.PluginGrants{}, lua.LFalse, `{"internetHosts":[]}`},
		{&config.PluginGrants{ZWave: &config.ZWaveGrant{Networks: []string{"dom"}}}, lua.LTrue, `{"internetHosts":[],"zwaveNetworks":["dom"]}`},
	} {
		l := permissionsLoader(t, nil, []config.InstalledPlugin{{ID: "@jan/zw", Version: "1.0.0", Enabled: true, Grants: c.grants}})
		writePluginFiles(t, l, "@jan/zw", "1.0.0", manifest)
		L := lua.NewState()
		t.Cleanup(L.Close)
		if err := L.DoString(`
			got = {}
			JSON = {}
			function JSON:decode(s) return s end
			PluginSandbox = {}
			function PluginSandbox:create(id, opts) got.zwave = opts.zwave; got.limits = opts.limits end
			function PluginSandbox:setConfig() end
			function PluginSandbox:execute() return true end
			function PluginSandbox:cleanup() end
			Plugin = {}
			function Plugin.initFromConfig() end
		`); err != nil {
			t.Fatal(err)
		}
		l.SetLuaExecutor(&luaStateExecutor{L})
		if err := l.LoadPlugin("@jan/zw", nil); err != nil {
			t.Fatal(err)
		}
		got := L.GetGlobal("got").(*lua.LTable)
		if got.RawGetString("zwave") != c.zwave || got.RawGetString("limits").String() != c.limits {
			t.Errorf("grants %+v: zwave=%v limits=%v", c.grants, got.RawGetString("zwave"), got.RawGetString("limits"))
		}
	}
}
