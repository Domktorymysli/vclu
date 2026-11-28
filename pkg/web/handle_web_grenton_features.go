package web

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/luastr"
	"github.com/gin-gonic/gin"
)

// cluFeatureRequest names a user feature of a CLU.
type cluFeatureRequest struct {
	CLU  string `json:"clu"`
	Name string `json:"name"`
}

// handleAPIGrentonFeatures lists the picked user features with their values
//
//	@Summary		User features of the CLUs
//	@Description	The user features picked on the Grenton page (objects CLU<serial>.<name>), each with its type, last value and state (ok, waiting, missing, no_answer, no_clu).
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

// handleAPIGrentonFeatureAdd reads a user feature once and keeps it
//
//	@Summary		Add a user feature of a CLU
//	@Description	Checks the name (a Lua identifier), reads the feature alone from the CLU and, when the CLU answers with a number, string or boolean, saves it to .vclu.json with that type and makes the object CLU<serial>.<name>.
//	@Tags			grenton
//	@Accept			json
//	@Produce		json
//	@Param			feature	body		cluFeatureRequest	true	"CLU and feature name"
//	@Success		200		{object}	map[string]interface{}	"success, feature, value"
//	@Failure		400		{object}	web.APIError
//	@Failure		500		{object}	web.APIError
//	@Failure		503		{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/grenton/features [post]
func (s *Server) handleAPIGrentonFeatureAdd(c *gin.Context) {
	var req cluFeatureRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	// the type is not known yet; any valid one checks the CLU and the name
	if err := (config.CLUFeature{CLU: req.CLU, Name: req.Name, Type: "number"}).Check(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua executor not available"})
		return
	}
	// Read alone once: a name the CLU does not have never reaches the regular reads
	result, err := s.luaExecutor.Execute(fmt.Sprintf("LuaAPI.checkCluFeature(%s, %s)", luastr.Quote(req.CLU), luastr.Quote(req.Name)))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var check struct {
		Type  string `json:"type"`
		Value any    `json:"value"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(result), &check); err != nil || check.Error != "" || check.Type == "" {
		msg := check.Error
		if msg == "" {
			msg = "unexpected answer: " + result
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}
	feature := config.CLUFeature{CLU: req.CLU, Name: req.Name, Type: check.Type}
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

	c.JSON(http.StatusOK, gin.H{"success": true, "feature": feature, "value": check.Value})
}

// handleAPIGrentonFeatureRemove takes a user feature off
//
//	@Summary		Remove a user feature of a CLU
//	@Description	Removes the feature from .vclu.json; its object goes at once (its history stays).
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
	c.JSON(http.StatusOK, gin.H{"success": true})
}
