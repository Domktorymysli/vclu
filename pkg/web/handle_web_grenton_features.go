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

// cluFeatureRequest names a user feature of a CLU; Type is needed only when the CLU's
// imported om.lua does not declare the feature.
type cluFeatureRequest struct {
	CLU  string `json:"clu"`
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
}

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

// scheduleResubscribe subscribes again in the background when Sync is on, so features added
// or removed join or leave the CLU's sessions.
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
	r.timer = time.AfterFunc(resubscribeDelay, func() {
		mc, err := config.ReadMasterConfig(s.serverDir)
		if err != nil || mc == nil || mc.Sync == nil || !mc.Sync.Enabled {
			return
		}
		if _, err := s.luaExecutor.Execute("LuaAPI.autoSubscribe()"); err != nil {
			log.Printf("[Grenton] subscribe after a user feature change: %v", err)
		}
	})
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

// handleAPIGrentonFeatureAdd keeps a user feature as an object
//
//	@Summary		Add a user feature of a CLU
//	@Description	Checks the name (a Lua identifier), takes its type from the CLU's imported om.lua (or from the request when it is not there), saves it to .vclu.json and makes the object CLU<serial>.<name>; with Sync on it is subscribed a few seconds after the last change. A name the CLU does not have shows as missing.
//	@Tags			grenton
//	@Accept			json
//	@Produce		json
//	@Param			feature	body		cluFeatureRequest	true	"CLU, feature name, type when not imported"
//	@Success		200		{object}	map[string]interface{}	"success, feature"
//	@Failure		400		{object}	web.APIError
//	@Failure		500		{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/grenton/features [post]
func (s *Server) handleAPIGrentonFeatureAdd(c *gin.Context) {
	var req cluFeatureRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	feature := config.CLUFeature{CLU: req.CLU, Name: req.Name, Type: req.Type}
	for _, f := range s.importedFeatures()[req.CLU] {
		if f.Name == req.Name {
			feature.Type = f.Type
		}
	}
	if feature.Type == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": req.Name + " is not in the imported project of " + req.CLU + ": choose its type (number, string or boolean)"})
		return
	}
	if err := feature.Check(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var saved *config.VCLUSyncConfig
	if err := config.UpdateMasterConfig(s.serverDir, func(mc *config.VCLUConfig) error {
		if mc.Sync == nil {
			mc.Sync = config.DefaultSyncConfig()
		}
		kept := []config.CLUFeature{}
		for _, f := range mc.Sync.Features {
			if f.CLU != feature.CLU || f.Name != feature.Name {
				kept = append(kept, f)
			}
		}
		mc.Sync.Features = append(kept, feature)
		cp := *mc.Sync
		saved = &cp
		return nil
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save configuration"})
		return
	}
	s.syncRemoteConfigToLua(saved)
	s.scheduleResubscribe()

	c.JSON(http.StatusOK, gin.H{"success": true, "feature": feature})
}

// handleAPIGrentonFeatureRemove takes a user feature off
//
//	@Summary		Remove a user feature of a CLU
//	@Description	Removes the feature from .vclu.json; its object goes at once (its history stays) and, with Sync on, the subscriptions are made again without it a few seconds after the last change.
//	@Tags			grenton
//	@Accept			json
//	@Produce		json
//	@Param			feature	body		cluFeatureRequest	true	"CLU and feature name"
//	@Success		200		{object}	web.APISaveResult
//	@Failure		400		{object}	web.APIError
//	@Failure		500		{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/grenton/features/remove [post]
func (s *Server) handleAPIGrentonFeatureRemove(c *gin.Context) {
	var req cluFeatureRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	var saved *config.VCLUSyncConfig
	if err := config.UpdateMasterConfig(s.serverDir, func(mc *config.VCLUConfig) error {
		if mc.Sync == nil {
			return nil
		}
		kept := []config.CLUFeature{}
		for _, f := range mc.Sync.Features {
			if f.CLU != req.CLU || f.Name != req.Name {
				kept = append(kept, f)
			}
		}
		mc.Sync.Features = kept
		cp := *mc.Sync
		saved = &cp
		return nil
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save configuration"})
		return
	}
	s.syncRemoteConfigToLua(saved)
	s.scheduleResubscribe()
	c.JSON(http.StatusOK, gin.H{"success": true})
}
