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
	"github.com/Domktorymysli/vclu/pkg/i18n"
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

const syncOn = `"enabled":true,"ttl":60,"batchSize":4,"batchDelay":50,"objects":[]`

// The import's user features are listed with their types; ticking one saves it with the Sync
// list (the import's type wins over the page's) and subscribes it by name in the background;
// unticking removes the object. A Sync save without the field keeps the features.
func TestGrentonFeaturesSavedWithSync(t *testing.T) {
	s, engine := newFeaturesServer(t)
	if known := getJSON(s.handleAPIGrentonFeaturesKnown); !strings.Contains(known, `"CLU221000290":[{"name":"temp","type":"number"},{"name":"status","type":"string"},{"name":"zmierzch","type":"boolean"}]`) {
		t.Errorf("known: %s", known)
	}
	w := postJSON(t, s.handleAPIGrentonSyncSave, `{`+syncOn+`,"features":[{"clu":"CLU221000290","name":"status","type":"number"}]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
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

	// an older page sends no features: they stay
	if w := postJSON(t, s.handleAPIGrentonSyncSave, `{`+syncOn+`}`); w.Code != http.StatusOK {
		t.Fatalf("sync save: %d %s", w.Code, w.Body.String())
	}
	cfg, _ = config.ReadMasterConfig(s.serverDir)
	if len(cfg.Sync.Features) != 1 {
		t.Errorf("features after a save without them: %+v", cfg.Sync.Features)
	}

	if w := postJSON(t, s.handleAPIGrentonSyncSave, `{`+syncOn+`,"features":[]}`); w.Code != http.StatusOK {
		t.Fatalf("untick: %d %s", w.Code, w.Body.String())
	}
	cfg, _ = config.ReadMasterConfig(s.serverDir)
	if len(cfg.Sync.Features) != 0 {
		t.Errorf("features after untick: %+v", cfg.Sync.Features)
	}
	if got := featureLua(t, engine, `return tostring(_:get("CLU221000290.status"))`); got != "nil" {
		t.Errorf("object after untick: %s", got)
	}
	waitSubs(t, engine, 2)
}

// A feature not in the import needs a valid type; a name that is not a Lua identifier is
// refused; nothing is saved or sent.
func TestGrentonFeaturesRefused(t *testing.T) {
	s, engine := newFeaturesServer(t)
	for _, f := range []string{
		`{"clu":"CLU221000290","name":"x\") os.exit() --","type":"number"}`,
		`{"clu":"CLU221000290","name":"a.b","type":"number"}`,
		`{"clu":"CLU221000290","name":"","type":"number"}`,
		`{"clu":"221000290","name":"temp","type":"number"}`,
		`{"clu":"CLU221000290","name":"nowa"}`,
		`{"clu":"CLU221000290","name":"nowa","type":"table"}`,
	} {
		if w := postJSON(t, s.handleAPIGrentonSyncSave, `{`+syncOn+`,"features":[`+f+`]}`); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", f, w.Code, w.Body.String())
		}
	}
	if cfg, _ := config.ReadMasterConfig(s.serverDir); cfg != nil && cfg.Sync != nil {
		t.Errorf("saved: %+v", cfg.Sync)
	}
	if w := postJSON(t, s.handleAPIGrentonSyncSave, `{`+syncOn+`,"features":[{"clu":"CLU221000290","name":"nowa","type":"boolean"}]}`); w.Code != http.StatusOK {
		t.Errorf("with a type: %d %s", w.Code, w.Body.String())
	}
	if got := featureLua(t, engine, `return _:get("CLU221000290.nowa")._type`); got != "CLU_FEATURE_BOOLEAN" {
		t.Errorf("object: %s", got)
	}
}

// A series of saves ends in one subscription, in the background; with Sync off there is none.
// The window is longer than the test and fired by hand, so slow saves cannot split the series.
func TestGrentonFeatureChangesOneResubscribe(t *testing.T) {
	s, engine := newFeaturesServer(t)
	resubscribeDelay = time.Hour
	pending := func() *time.Timer {
		s.resubscribe.mu.Lock()
		defer s.resubscribe.mu.Unlock()
		return s.resubscribe.timer
	}
	off := `"enabled":false,"ttl":60,"batchSize":4,"batchDelay":50,"objects":[]`
	if w := postJSON(t, s.handleAPIGrentonSyncSave, `{`+off+`,"features":[{"clu":"CLU221000290","name":"temp"}]}`); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if pending() == nil {
		t.Fatal("no subscription scheduled after a feature change")
	}
	s.resubscribeNow()
	if got := featureLua(t, engine, `return SUBS.n`); got != "0" {
		t.Errorf("subscribed with Sync off: %s", got)
	}
	for _, f := range []string{
		`[{"clu":"CLU221000290","name":"temp"},{"clu":"CLU221000290","name":"status"}]`,
		`[{"clu":"CLU221000290","name":"status"}]`,
		`[{"clu":"CLU221000290","name":"status"},{"clu":"CLU221000290","name":"zmierzch"}]`,
	} {
		if w := postJSON(t, s.handleAPIGrentonSyncSave, `{`+syncOn+`,"features":`+f+`}`); w.Code != http.StatusOK {
			t.Fatalf("save: %d %s", w.Code, w.Body.String())
		}
	}
	if got := featureLua(t, engine, `return SUBS.n`); got != "0" {
		t.Errorf("subscribed before the window ended: %s times", got)
	}
	// earlier timers are stopped, so only the last one can run
	pending().Reset(0)
	waitSubs(t, engine, 1)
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

// The Sync tab renders with the user feature rows' texts in the page's language.
func TestGrentonPageRendersFeatureTexts(t *testing.T) {
	if err := i18n.Load("../../web/locales"); err != nil {
		t.Fatal(err)
	}
	s := NewServer(0, "../../web", t.TempDir(), &config.CLUDeviceConfig{}, &config.CLUKeys{}, nil)
	for lang, want := range map[string]string{"en": `"feature_type":"User feature"`, "pl": `"feature_type":"Cecha użytkownika"`} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/grenton?tab=sync&lang="+lang, nil)
		req.AddCookie(&http.Cookie{Name: "lang", Value: lang})
		s.router.ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, want) || !strings.Contains(body, `id="featureAddBtn"`) {
			t.Errorf("%s: %d, has texts %v", lang, rec.Code, strings.Contains(body, want))
		}
	}
}
