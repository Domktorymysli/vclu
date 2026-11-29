package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

// A CLU in Lua; every script sent is in SENT, a clientRegister is answered with nil values.
const featuresCLU = `
SENT = {}
CLU221000290 = CLU_REMOTE:new(221000290, "192.168.0.3", EventBus:getShared())
__go_send_command = function(ip, script)
	SENT[#SENT + 1] = script
	local sid = script:match("clientRegister%('.-', %d+, (%d+),")
	if sid then return "clientReport:" .. sid .. ":{nil}", nil end
	return nil, "timeout"
end
__go_send_command_noreply = function(ip, script) SENT[#SENT + 1] = script return true end
`

// newFeaturesServer has an imported om.lua of CLU221000290 that declares temp (number),
// status (string) and zmierzch (boolean).
func newFeaturesServer(t *testing.T) (*Server, *lua.LuaEngine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(featuresCLU); err != nil {
		t.Fatal(err)
	}
	saved := resubscribeDelay
	resubscribeDelay = 30 * time.Millisecond
	t.Cleanup(func() { resubscribeDelay = saved })
	if _, err := engine.Execute(`SUBS = { n = 0 }
local auto = LuaAPI.autoSubscribe
LuaAPI.autoSubscribe = function() SUBS.n = SUBS.n + 1 return auto() end`); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: t.TempDir(), luaExecutor: engine}
	t.Cleanup(func() {
		s.resubscribe.mu.Lock()
		defer s.resubscribe.mu.Unlock()
		if s.resubscribe.timer != nil {
			s.resubscribe.timer.Stop()
		}
	})
	dir := config.GetOMFilesDir(s.serverDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// as Object Manager writes an import: features after the objects, no _type lines
	om := "-- NAME_IO DOU1234=LAMPA\nDOU1234 = OBJECT:new(4, 0x1234abcd, 0x00, \"1234abcd\")\n" +
		"temp = 0 -- number\nstatus = \"off\" -- string\nzmierzch = false -- boolean\n" +
		"function setVar(name, value)\n  wewnatrz = 1 -- number\nend\n"
	if err := os.WriteFile(filepath.Join(dir, "om_221000290.lua"), []byte(om), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := config.AddOMFile(s.serverDir, config.OMFileConfig{Filename: "om_221000290.lua", Serial: 221000290}); err != nil {
		t.Fatal(err)
	}
	return s, engine
}

func featureLua(t *testing.T, engine *lua.LuaEngine, script string) string {
	t.Helper()
	got, err := engine.Execute(script)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// waitSubs waits until autoSubscribe ran n times (it runs in the background).
func waitSubs(t *testing.T, engine *lua.LuaEngine, n int) {
	t.Helper()
	want := strconv.Itoa(n)
	for i := 0; i < 200; i++ {
		if featureLua(t, engine, `return SUBS.n`) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("autoSubscribe ran %s times, want %d", featureLua(t, engine, `return SUBS.n`), n)
}

func getJSON(h gin.HandlerFunc) string {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	h(c)
	return rec.Body.String()
}

// Adding a feature of the imported project takes its type from om.lua and saves it; with
// Sync on it is subscribed at once by its name. Removing it takes the object away.
func TestGrentonFeatureAddAndRemove(t *testing.T) {
	s, engine := newFeaturesServer(t)
	if known := getJSON(s.handleAPIGrentonFeaturesKnown); !strings.Contains(known, `"CLU221000290":[{"name":"temp","type":"number"},{"name":"status","type":"string"},{"name":"zmierzch","type":"boolean"}]`) {
		t.Errorf("known: %s", known)
	}
	if w := postJSON(t, s.handleAPIGrentonSyncSave, `{"enabled":true,"ttl":60,"batchSize":4,"batchDelay":50,"objects":[]}`); w.Code != http.StatusOK {
		t.Fatalf("sync save: %d %s", w.Code, w.Body.String())
	}
	// the type in the request gives way to the project's
	w := postJSON(t, s.handleAPIGrentonFeatureAdd, `{"clu":"CLU221000290","name":"status","type":"number"}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"type":"string"`) {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	cfg, _ := config.ReadMasterConfig(s.serverDir)
	if cfg == nil || cfg.Sync == nil || len(cfg.Sync.Features) != 1 || cfg.Sync.Features[0] != (config.CLUFeature{CLU: "CLU221000290", Name: "status", Type: "string"}) {
		t.Fatalf("saved: %+v", cfg.Sync)
	}
	waitSubs(t, engine, 1)
	if got := featureLua(t, engine, `for i, s in ipairs(SENT) do if s:match("clientRegister") then return s end end return ""`); !strings.HasSuffix(got, `{"status"})`) {
		t.Errorf("subscribed: %q", got)
	}
	if got := getJSON(s.handleAPIGrentonFeatures); !strings.Contains(got, `"state":"missing"`) {
		t.Errorf("a name the CLU reports nil for: %s", got)
	}

	// the Sync save of the objects list keeps the features
	if w := postJSON(t, s.handleAPIGrentonSyncSave, `{"enabled":true,"ttl":60,"batchSize":4,"batchDelay":50,"objects":[]}`); w.Code != http.StatusOK {
		t.Fatalf("sync save: %d %s", w.Code, w.Body.String())
	}
	cfg, _ = config.ReadMasterConfig(s.serverDir)
	if len(cfg.Sync.Features) != 1 {
		t.Errorf("features after a Sync save: %+v", cfg.Sync.Features)
	}

	if w := postJSON(t, s.handleAPIGrentonFeatureRemove, `{"clu":"CLU221000290","name":"status"}`); w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	cfg, _ = config.ReadMasterConfig(s.serverDir)
	if len(cfg.Sync.Features) != 0 {
		t.Errorf("features after remove: %+v", cfg.Sync.Features)
	}
	if got := featureLua(t, engine, `return tostring(_:get("CLU221000290.status"))`); got != "nil" {
		t.Errorf("object after remove: %s", got)
	}
}

// A feature not in the imported project needs a type; a name that is not a Lua identifier is
// refused; nothing reaches the CLU or the config.
func TestGrentonFeatureAddRefused(t *testing.T) {
	s, engine := newFeaturesServer(t)
	for _, body := range []string{
		`{"clu":"CLU221000290","name":"x\") os.exit() --","type":"number"}`,
		`{"clu":"CLU221000290","name":"a.b","type":"number"}`,
		`{"clu":"CLU221000290","name":"","type":"number"}`,
		`{"clu":"221000290","name":"temp","type":"number"}`,
		`{"clu":"CLU221000290","name":"nowa"}`,
		`{"clu":"CLU221000290","name":"nowa","type":"table"}`,
	} {
		if w := postJSON(t, s.handleAPIGrentonFeatureAdd, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	if got := featureLua(t, engine, `return #SENT`); got != "0" {
		t.Errorf("sent to the CLU: %s", got)
	}
	if cfg, _ := config.ReadMasterConfig(s.serverDir); cfg != nil && cfg.Sync != nil && len(cfg.Sync.Features) != 0 {
		t.Errorf("saved: %+v", cfg.Sync.Features)
	}
	if w := postJSON(t, s.handleAPIGrentonFeatureAdd, `{"clu":"CLU221000290","name":"nowa","type":"boolean"}`); w.Code != http.StatusOK {
		t.Errorf("with a type: %d %s", w.Code, w.Body.String())
	}
}

// A series of changes answers at once and ends in one subscription, in the background; with
// Sync off there is none.
func TestGrentonFeatureChangesOneResubscribe(t *testing.T) {
	s, engine := newFeaturesServer(t)
	for i, body := range []string{
		`{"clu":"CLU221000290","name":"temp"}`,
		`{"clu":"CLU221000290","name":"status"}`,
		`{"clu":"CLU221000290","name":"nowa","type":"number"}`,
	} {
		if w := postJSON(t, s.handleAPIGrentonFeatureAdd, body); w.Code != http.StatusOK {
			t.Fatalf("add %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	time.Sleep(100 * time.Millisecond)
	if got := featureLua(t, engine, `return SUBS.n`); got != "0" {
		t.Errorf("subscribed with Sync off: %s", got)
	}
	if w := postJSON(t, s.handleAPIGrentonSyncSave, `{"enabled":true,"ttl":60,"batchSize":4,"batchDelay":50,"objects":[]}`); w.Code != http.StatusOK {
		t.Fatalf("sync save: %d", w.Code)
	}
	for _, body := range []string{`{"clu":"CLU221000290","name":"nowa"}`, `{"clu":"CLU221000290","name":"temp"}`} {
		if w := postJSON(t, s.handleAPIGrentonFeatureRemove, body); w.Code != http.StatusOK {
			t.Fatalf("remove: %d", w.Code)
		}
	}
	if w := postJSON(t, s.handleAPIGrentonFeatureAdd, `{"clu":"CLU221000290","name":"temp"}`); w.Code != http.StatusOK {
		t.Fatalf("add: %d", w.Code)
	}
	waitSubs(t, engine, 1)
	time.Sleep(100 * time.Millisecond)
	if got := featureLua(t, engine, `return SUBS.n`); got != "1" {
		t.Errorf("autoSubscribe after a series: %s times", got)
	}
}

// A feature with a bad name in .vclu.json is not pushed to Lua.
func TestSyncConfigToLuaSkipsBadFeatures(t *testing.T) {
	s, engine := newFeaturesServer(t)
	s.syncRemoteConfigToLua(&config.VCLUSyncConfig{Enabled: true, TTL: 60, BatchSize: 4, BatchDelay: 50, Features: []config.CLUFeature{
		{CLU: "CLU221000290", Name: "temp", Type: "number"},
		{CLU: "CLU221000290", Name: `x") os.exit() --`, Type: "number"},
	}})
	if got := featureLua(t, engine, `return #RemoteFeatures.list .. ":" .. RemoteFeatures.list[1].name`); got != "1:temp" {
		t.Errorf("features in Lua: %s", got)
	}
}
