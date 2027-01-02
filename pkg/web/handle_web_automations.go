package web

import (
	"errors"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/config"
)

const automationsDirName = "automations"

// SetAutomations gives the panel the automations engine: the editor's automations/ folder and
// the Automations page.
func (s *Server) SetAutomations(e *automation.Engine) {
	s.automations = e
}

// automationsOn: the engine runs and the home's switch is on.
func (s *Server) automationsOn() bool {
	return s.automations != nil && s.automations.On()
}

// automationFile reports whether p is automations/<id>.lua and returns the id.
func automationFile(p string) (string, bool) {
	p = path.Clean(strings.TrimPrefix(p, "/"))
	if path.Dir(p) != automationsDirName || path.Ext(p) != ".lua" {
		return "", false
	}
	id := strings.TrimSuffix(path.Base(p), ".lua")
	return id, automation.ValidID(id) == nil
}

func isAutomationPath(p string) bool {
	p = path.Clean(strings.TrimPrefix(p, "/"))
	return p == automationsDirName || strings.HasPrefix(p, automationsDirName+"/")
}

// automationsTree is the editor's automations/ folder: one file per automation.
func (s *Server) automationsTree() *FileTreeNode {
	if !s.automationsOn() {
		return nil
	}
	node := &FileTreeNode{Name: automationsDirName, Path: automationsDirName, Type: "dir", Children: []*FileTreeNode{}}
	list, err := s.automations.List()
	if err != nil {
		return node
	}
	for _, a := range list {
		var size int64
		if en, err := s.automations.Stored(a.ID); err == nil {
			size = int64(len(en.Code))
		}
		node.Children = append(node.Children, &FileTreeNode{Name: a.ID + ".lua", Path: automationsDirName + "/" + a.ID + ".lua", Type: "file", Size: size})
	}
	return node
}

// editorAutomation serves the editor's read, save, create and delete of automations/<id>.lua:
// saving goes through the engine (check, simulation), not straight to disk.
func (s *Server) editorAutomation(c *gin.Context, method, p, content string) {
	id, ok := automationFile(p)
	if !ok || !s.automationsOn() {
		c.JSON(http.StatusForbidden, gin.H{"error": "automations/ holds <id>.lua files only (a-z, 0-9, - and _)"})
		return
	}
	_, actor := s.requestActor(c, "user:local")
	switch method {
	case http.MethodGet:
		en, err := s.automations.Stored(id)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"path": p, "content": en.Code, "size": len(en.Code), "readonly": false})
	case http.MethodPost, http.MethodPut:
		if method == http.MethodPost {
			if _, err := s.automations.Stored(id); err == nil {
				c.JSON(http.StatusConflict, gin.H{"error": "File already exists"})
				return
			}
		} else if _, err := s.automations.Stored(id); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
			return
		}
		sim, err := s.automations.SaveCode(id, content, actor)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": panelErr(err)})
			return
		}
		d, _ := s.automations.Get(id)
		c.JSON(http.StatusOK, gin.H{"success": true, "path": p, "automation": d.Summary, "simulation": sim})
	case http.MethodDelete:
		if err := s.automations.Delete(id, actor); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true})
	}
}

// panelErr is err for the panel, which sees every automation: a taken phrase says by which.
func panelErr(err error) string {
	var taken *automation.PhraseTakenError
	if errors.As(err, &taken) {
		return taken.Named()
	}
	return err.Error()
}

// --- The Automations page ---

func (s *Server) handleAutomationsPage(c *gin.Context) {
	s.renderHTML(c, http.StatusOK, "automations.html", gin.H{
		"currentPage": "automations",
		"lang":        s.getLang(c),
		"t":           s.getTranslations(c)["t"],
	})
}

func (s *Server) automationsReady(c *gin.Context) bool {
	if !s.automationsOn() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "automations are off"})
		return false
	}
	return true
}

// handleAPIAutomations lists automations and the trash; with the home's switch off only the
// settings, for the page to offer the switch.
func (s *Server) handleAPIAutomations(c *gin.Context) {
	settings := s.automationSettings()
	if !s.automationsOn() {
		c.JSON(http.StatusOK, gin.H{"settings": settings})
		return
	}
	list, err := s.automations.List()
	if errors.Is(err, automation.ErrBusy) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	trash, err := s.automations.Trash()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	type trashed struct {
		Name      string `json:"name"`
		ID        string `json:"id"`
		Text      string `json:"text,omitempty"`
		Author    string `json:"author,omitempty"`
		Created   any    `json:"created"`
		Deleted   any    `json:"deleted"`
		DeletedBy string `json:"deleted_by,omitempty"`
	}
	out := make([]trashed, 0, len(trash))
	for _, t := range trash {
		out = append(out, trashed{t.Name, t.ID, t.Text, t.Author, t.Created, t.Deleted, t.DeletedBy})
	}
	c.JSON(http.StatusOK, gin.H{"automations": list, "trash": out, "paused_all": s.automations.Paused() != nil, "paused": s.automations.Paused(), "settings": settings})
}

func (s *Server) handleAPIAutomation(c *gin.Context) {
	if !s.automationsReady(c) {
		return
	}
	d, err := s.automations.Get(c.Param("id"))
	if errors.Is(err, automation.ErrBusy) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, d)
}

func (s *Server) handleAPIAutomationToggle(c *gin.Context) {
	if !s.automationsReady(c) {
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled is required"})
		return
	}
	_, actor := s.requestActor(c, "user:local")
	if err := s.automations.SetEnabled(c.Param("id"), *req.Enabled, actor); err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, automation.ErrNotFound) {
			code = http.StatusNotFound
		}
		c.JSON(code, gin.H{"error": panelErr(err)})
		return
	}
	d, _ := s.automations.Get(c.Param("id"))
	c.JSON(http.StatusOK, d.Summary)
}

func (s *Server) handleAPIAutomationDelete(c *gin.Context) {
	if !s.automationsReady(c) {
		return
	}
	_, actor := s.requestActor(c, "user:local")
	if err := s.automations.Delete(c.Param("id"), actor); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (s *Server) handleAPIAutomationRestore(c *gin.Context) {
	if !s.automationsReady(c) {
		return
	}
	_, actor := s.requestActor(c, "user:local")
	id, err := s.automations.Restore(c.Param("name"), actor)
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, automation.ErrNotFound) {
			code = http.StatusNotFound
		}
		c.JSON(code, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "id": id})
}

func (s *Server) handleAPIAutomationsPause(c *gin.Context) {
	if !s.automationsReady(c) {
		return
	}
	var req struct {
		Paused *bool `json:"paused"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Paused == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "paused is required"})
		return
	}
	_, actor := s.requestActor(c, "user:local")
	if err := s.automations.PauseAll(*req.Paused, actor); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"paused_all": *req.Paused, "paused": s.automations.Paused()})
}

type automationSettings struct {
	Enabled bool `json:"enabled"`
	App     bool `json:"app"` // members may write them from the cloud app
}

func (s *Server) automationSettings() automationSettings {
	return automationSettings{Enabled: s.automationsOn(), App: config.AutomationsAppOn(s.serverDir)}
}

// handleAPIAutomationSettings sets the home's switch and whether the cloud app may write
// automations. The cloud hears of the switch on a new hello; members' automations follow the
// app's setting at once (no_access while it is off).
func (s *Server) handleAPIAutomationSettings(c *gin.Context) {
	if s.automations == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "automations could not start: see the log"})
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
		App     *bool `json:"app"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || (req.Enabled == nil && req.App == nil) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled or app is required"})
		return
	}
	was := s.automationSettings()
	now := was
	if req.Enabled != nil {
		now.Enabled = *req.Enabled
	}
	if req.App != nil {
		now.App = *req.App
	}
	if err := config.SetAutomations(s.serverDir, now.Enabled, now.App); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save config"})
		return
	}
	_, actor := s.requestActor(c, "user:local")
	s.automations.SetOn(now.Enabled, actor)
	if now.App != was.App {
		s.automations.AccessChanged()
	}
	if now.Enabled != was.Enabled && s.cloudClient != nil {
		go func() { _ = s.cloudClient.Reconnect() }() // not paired or off: nothing to tell
	}
	c.JSON(http.StatusOK, s.automationSettings())
}
