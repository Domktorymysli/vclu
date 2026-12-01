package web

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/omparser"
	"github.com/gin-gonic/gin"
)

// importedFeatures are the user features each imported om.lua declares, by CLU ("CLU<serial>").
func (s *Server) importedFeatures() map[string][]omparser.UserFeature {
	out := map[string][]omparser.UserFeature{}
	dir := config.GetOMFilesDir(s.serverDir)
	for _, f := range config.GetOMFiles(s.serverDir) {
		data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("om_%d.lua", f.Serial)))
		if err != nil {
			continue
		}
		if list := omparser.ParseUserFeatures(string(data)); len(list) > 0 {
			out[fmt.Sprintf("CLU%d", f.Serial)] = list
		}
	}
	return out
}

// resubscribeDelay lets a series of user feature changes end in one subscription: every
// autoSubscribe leaves the old sessions to a clientDestroy some CLUs never answer.
var resubscribeDelay = 3 * time.Second

// resubscriber runs autoSubscribe once, resubscribeDelay after the last change.
type resubscriber struct {
	mu    sync.Mutex
	timer *time.Timer
}

// scheduleResubscribe subscribes again in the background when Sync is on, so features ticked
// or unticked join or leave the CLU's sessions.
func (s *Server) scheduleResubscribe() {
	if s.luaExecutor == nil {
		return
	}
	r := &s.resubscribe
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.timer != nil {
		r.timer.Stop()
	}
	r.timer = time.AfterFunc(resubscribeDelay, s.resubscribeNow)
}

// resubscribeNow runs autoSubscribe when Sync is on.
func (s *Server) resubscribeNow() {
	mc, err := config.ReadMasterConfig(s.serverDir)
	if err != nil || mc == nil || mc.Sync == nil || !mc.Sync.Enabled {
		return
	}
	if _, err := s.luaExecutor.Execute("LuaAPI.autoSubscribe()"); err != nil {
		log.Printf("[Grenton] subscribe after a user feature change: %v", err)
	}
}

// handleAPIGrentonFeaturesKnown lists the user features of the imported projects
//
//	@Summary		User features in the imported projects
//	@Description	The user features each imported om.lua declares (name and type), by CLU, as hints for the Grenton page.
//	@Tags			grenton
//	@Produce		json
//	@Success		200	{object}	map[string][]omparser.UserFeature
//	@Security		ApiKeyAuth
//	@Router			/api/grenton/features/known [get]
func (s *Server) handleAPIGrentonFeaturesKnown(c *gin.Context) {
	c.JSON(http.StatusOK, s.importedFeatures())
}

// handleAPIGrentonFeatures lists the picked user features with their values
//
//	@Summary		User features of the CLUs
//	@Description	The user features picked on the Grenton page (objects CLU<serial>.<name>), each with its type, last value and state (ok, waiting for a report, missing: the CLU reported nil, no_clu).
//	@Tags			grenton
//	@Produce		json
//	@Success		200	{array}		map[string]interface{}
//	@Failure		500	{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/grenton/features [get]
func (s *Server) handleAPIGrentonFeatures(c *gin.Context) {
	if s.luaExecutor != nil {
		if result, err := s.luaExecutor.Execute("LuaAPI.cluFeatureStatus()"); err == nil && result != "" && result != "nil" {
			c.Header("Content-Type", "application/json")
			c.String(http.StatusOK, result)
			return
		}
	}
	mc, err := config.ReadMasterConfig(s.serverDir)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to read config"})
		return
	}
	out := []gin.H{}
	if mc != nil && mc.Sync != nil {
		valid, _ := mc.Sync.ValidFeatures()
		for _, f := range valid {
			out = append(out, gin.H{"path": f.CLU + "." + f.Name, "clu": f.CLU, "name": f.Name, "type": f.Type, "state": "waiting"})
		}
	}
	c.JSON(http.StatusOK, out)
}
