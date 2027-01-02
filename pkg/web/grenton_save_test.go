package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/gin-gonic/gin"
)

// The Grenton page's two switches are saved one by one: the other one and the rest of the
// grenton section keep their values; a request with neither is refused.
func TestGrentonSaveSwitches(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{serverDir: t.TempDir()}
	enabled := true
	if err := config.UpdateMasterConfig(s.serverDir, func(mc *config.VCLUConfig) error {
		mc.GrentonEnabled = &enabled
		mc.Grenton = &config.VCLUGrentonConfig{GateAlarm: &config.VCLUGateAlarmConfig{AllowDisarm: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		body                 string
		code                 int
		enabled, thermostats bool
	}{
		{`{"exposeThermostats":true}`, http.StatusOK, true, true},
		{`{"enabled":false}`, http.StatusOK, false, true},
		{`{}`, http.StatusBadRequest, false, true},
		{`{"exposeThermostats":"yes"}`, http.StatusBadRequest, false, true},
		{`{"enabled":true,"exposeThermostats":false}`, http.StatusOK, true, false},
	} {
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/grenton/save", strings.NewReader(c.body))
		s.handleAPIGrentonSave(ctx)
		mc, err := config.ReadMasterConfig(s.serverDir)
		if err != nil {
			t.Fatal(err)
		}
		if w.Code != c.code || *mc.GrentonEnabled != c.enabled || mc.GrentonExposeThermostats() != c.thermostats ||
			!mc.GateAlarmAllowDisarm() {
			t.Errorf("%s: HTTP %d, enabled %v, thermostats %v, disarm %v; want %d, %v, %v, true", c.body, w.Code,
				*mc.GrentonEnabled, mc.GrentonExposeThermostats(), mc.GateAlarmAllowDisarm(), c.code, c.enabled, c.thermostats)
		}
	}
}
