package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

// A CLU in Lua that answers a read of temp (21.5) or status ("ok") and nothing else; every
// script sent is in SENT.
const featuresCLU = `
SENT = {}
CLU221000290 = CLU_REMOTE:new(221000290, "192.168.0.3", EventBus:getShared())
local values = { temp = "number:4:21.5", status = "string:2:ok" }
__go_send_command = function(ip, script)
	SENT[#SENT + 1] = script
	local name = script:match('ipairs%({"([%w_]+)"}%)')
	if name and values[name] then return values[name], nil end
	if name then return "nil:3:nil", nil end
	return "", nil
end
`

func newFeaturesServer(t *testing.T) (*Server, *lua.LuaEngine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(featuresCLU); err != nil {
		t.Fatal(err)
	}
	return &Server{serverDir: t.TempDir(), luaExecutor: engine}, engine
}

func featureLua(t *testing.T, engine *lua.LuaEngine, script string) string {
	t.Helper()
	got, err := engine.Execute(script)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Adding a feature reads it once from the CLU and saves it with the type the CLU answered;
// the object is there at once. Removing it takes the object away.
func TestGrentonFeatureAddAndRemove(t *testing.T) {
	s, engine := newFeaturesServer(t)
	w := postJSON(t, s.handleAPIGrentonFeatureAdd, `{"clu":"CLU221000290","name":"status"}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"type":"string"`) {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	cfg, _ := config.ReadMasterConfig(s.serverDir)
	if cfg == nil || cfg.Sync == nil || len(cfg.Sync.Features) != 1 || cfg.Sync.Features[0] != (config.CLUFeature{CLU: "CLU221000290", Name: "status", Type: "string"}) {
		t.Fatalf("saved: %+v", cfg)
	}
	if got := featureLua(t, engine, `return tostring(_:get("CLU221000290.status") ~= nil)`); got != "true" {
		t.Errorf("object after add: %s", got)
	}

	// the Sync save of the objects list keeps the features
	if w := postJSON(t, s.handleAPIGrentonSyncSave, `{"enabled":true,"ttl":60,"batchSize":4,"batchDelay":50,"objects":[]}`); w.Code != http.StatusOK {
		t.Fatalf("sync save: %d %s", w.Code, w.Body.String())
	}
	cfg, _ = config.ReadMasterConfig(s.serverDir)
	if len(cfg.Sync.Features) != 1 {
		t.Errorf("features after a Sync save: %+v", cfg.Sync.Features)
	}

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	s.handleAPIGrentonFeatures(c)
	if !strings.Contains(rec.Body.String(), `"path":"CLU221000290.status"`) {
		t.Errorf("list: %s", rec.Body.String())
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

// A name that is not a Lua identifier is refused before anything reaches the CLU; a name
// the CLU does not have is refused after one read of it alone, and nothing is saved.
func TestGrentonFeatureAddRefused(t *testing.T) {
	s, engine := newFeaturesServer(t)
	for _, body := range []string{
		`{"clu":"CLU221000290","name":"x\") os.exit() --"}`,
		`{"clu":"CLU221000290","name":"a.b"}`,
		`{"clu":"CLU221000290","name":""}`,
		`{"clu":"221000290","name":"temp"}`,
	} {
		if w := postJSON(t, s.handleAPIGrentonFeatureAdd, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	if got := featureLua(t, engine, `return #SENT`); got != "0" {
		t.Errorf("sent to the CLU for a bad name: %s", got)
	}

	w := postJSON(t, s.handleAPIGrentonFeatureAdd, `{"clu":"CLU221000290","name":"nie_ma"}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "no user feature nie_ma") {
		t.Errorf("missing feature: %d %s", w.Code, w.Body.String())
	}
	if got := featureLua(t, engine, `return #SENT`); got != "1" {
		t.Errorf("reads of a missing name: %s", got)
	}
	if cfg, _ := config.ReadMasterConfig(s.serverDir); cfg != nil && cfg.Sync != nil && len(cfg.Sync.Features) != 0 {
		t.Errorf("saved: %+v", cfg.Sync.Features)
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
