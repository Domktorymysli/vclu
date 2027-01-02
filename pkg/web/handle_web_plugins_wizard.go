package web

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"rsc.io/qr"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// PluginWizard: the plugin controller's side of the configuration wizard.
type PluginWizard interface {
	Form(pluginID string) (*plugins.Form, json.RawMessage, error)
	Discover(ctx context.Context, pluginID string) ([]map[string]any, []string, error)
	ModuleCode(pluginID string) (string, error)
	Dashboards(pluginID string) ([]plugins.ManifestDashboard, error)
	Actions(pluginID string) (plugins.ManifestActions, error)
	HasLogin(pluginID string) bool
	LoginStart(pluginID string) (string, error)
	LoginPoll(pluginID, req string) (plugins.LoginState, error)
	LoginCancel(pluginID, req string) error
}

func (s *Server) wizard(c *gin.Context) (PluginWizard, string, bool) {
	w, ok := s.pluginController.(PluginWizard)
	if !ok {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "plugins are not available"})
		return nil, "", false
	}
	id := c.Param("id")
	if !plugins.ValidPluginID(id) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid plugin id"})
		return nil, "", false
	}
	return w, id, true
}

func installedEntry(serverDir, id string) (*config.InstalledPlugin, error) {
	mc, err := config.ReadMasterConfig(serverDir)
	if err != nil || mc == nil || mc.Plugins == nil {
		return nil, errPluginNotFound
	}
	for i := range mc.Plugins.Installed {
		if mc.Plugins.Installed[i].ID == id {
			return &mc.Plugins.Installed[i], nil
		}
	}
	return nil, errPluginNotFound
}

// handlePluginsAPIForm returns the plugin's wizard and its saved values; secrets only as set.
func (s *Server) handlePluginsAPIForm(c *gin.Context) {
	w, id, ok := s.wizard(c)
	if !ok {
		return
	}
	entry, err := installedEntry(s.serverDir, id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "plugin not installed"})
		return
	}
	dashboards, _ := w.Dashboards(id)
	actions, _ := w.Actions(id)
	steps := len(dashboards) > 0 || len(actions) > 0
	form, raw, err := w.Form(id)
	if err != nil {
		// the panel falls back to the simple form and says why
		if !steps {
			c.JSON(http.StatusOK, gin.H{"form": nil, "formError": err.Error()})
			return
		}
		form, raw = nil, nil
	}
	if form == nil && !steps {
		c.JSON(http.StatusOK, gin.H{"form": nil})
		return
	}
	resp := gin.H{
		"form":    raw,
		"running": s.pluginController.IsLoaded(id),
		"enabled": entry.Enabled,
		"module":  "modules/plugins/" + plugins.ModuleName(id) + ".lua",
		"login":   w.HasLogin(id),
	}
	if len(dashboards) > 0 {
		// declared dashboards, the step as saved and the roles to offer
		list := make([]gin.H, 0, len(dashboards))
		realIDs := plugins.NewLoader(s.serverDir).DashboardIDs(id, dashboards)
		for _, d := range dashboards {
			list = append(list, gin.H{"id": d.ID, "name": d.Name, "description": d.Description,
				"path": "/d/" + realIDs[d.ID]})
		}
		resp["dashboards"] = list
		resp["dashboardAccess"] = plugins.SavedDashboardAccess(dashboards, entry.Config)
		resp["roles"] = s.knownRoles()
	}
	if len(actions) > 0 {
		// declared actions, those still waiting for the user's permission, the step as saved
		pending := plugins.NewLoader(s.serverDir).PermissionsView(*entry).Pending.Actions
		list := make([]gin.H, 0, len(actions))
		for _, a := range actions {
			list = append(list, gin.H{"name": a.Name, "description": a.Description, "confirm": a.Confirm,
				"waiting": slices.Contains(pending, a.Name)})
		}
		resp["actions"] = list
		resp["actionAccess"] = plugins.SavedActionAccess(actions, entry.Config)
		resp["roles"] = s.knownRoles()
	}
	if form == nil {
		c.JSON(http.StatusOK, resp)
		return
	}
	settings := map[string]any{}
	for k, v := range entry.Config {
		if (k != plugins.DevicesKey || form.Devices == nil) && k != plugins.DashboardsKey && k != plugins.ActionsKey {
			settings[k] = v
		}
	}
	secrets, _ := plugins.PluginSecrets(s.serverDir, id)
	set := map[string]bool{}
	for name, f := range form.Settings {
		if f.Type == "secret" {
			delete(settings, name)
			set[name] = secrets[name] != ""
		}
	}
	resp["settings"] = settings
	resp["secrets"] = set
	if form.Devices != nil {
		devices := entry.Config[plugins.DevicesKey]
		if devices == nil {
			devices = []any{}
		}
		resp["devices"] = devices
		resp["rowKey"] = form.Devices.RowKey()
	}
	invert := []string{}
	for _, l := range entry.Links {
		if l.Invert {
			invert = append(invert, l.Where())
		}
	}
	resp["invert"] = invert
	// links a save of their step confirms or clears, even with no value changed
	states := map[string]string{}
	sets := plugins.LinkSetsOf(form, *entry)
	for _, l := range sets.Waiting {
		states[l.Where()] = "unconfirmed"
	}
	for _, l := range sets.Dropped {
		if states[l.Where()] == "" {
			states[l.Where()] = "dropped"
		}
	}
	resp["linkStates"] = states
	c.JSON(http.StatusOK, resp)
}

// handlePluginsAPISaveForm checks and saves a step of the wizard, then restarts the plugin
// with it. Without "devices" the saved rows stay.
func (s *Server) handlePluginsAPISaveForm(c *gin.Context) {
	defer dashCache.Invalidate() // a plugin started or stopped brings or takes its dashboards
	w, id, ok := s.wizard(c)
	if !ok {
		return
	}
	var req struct {
		Settings   map[string]any             `json:"settings"`
		Devices    []map[string]any           `json:"devices"`
		Dashboards map[string]json.RawMessage `json:"dashboards"`
		Actions    map[string]json.RawMessage `json:"actions"`
		// Invert: the links (by field, "device 2: lamp") the user inverted; nil keeps them
		Invert []string `json:"invert"`
	}
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if req.Dashboards != nil || req.Actions != nil {
		if req.Settings != nil || req.Devices != nil || req.Dashboards != nil && req.Actions != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "save one step at a time"})
			return
		}
		if req.Actions != nil {
			s.saveActionsStep(c, w, id, req.Actions)
		} else {
			s.saveDashboardsStep(c, w, id, req.Dashboards)
		}
		return
	}
	form, _, err := w.Form(id)
	if err != nil || form == nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "the plugin has no form"})
		return
	}
	entry, err := installedEntry(s.serverDir, id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "plugin not installed"})
		return
	}
	keepDevices := req.Devices == nil
	settingsStep := req.Settings != nil
	if req.Settings == nil {
		// devices only: the saved settings stay
		req.Settings = map[string]any{}
		for k, v := range entry.Config {
			if _, declared := form.Settings[k]; declared {
				req.Settings[k] = v
			}
		}
	}
	values, err := form.Check(req.Settings, req.Devices)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if keepDevices && form.Devices != nil {
		if saved, ok := entry.Config[plugins.DevicesKey]; ok {
			values.Config[plugins.DevicesKey] = saved
		} else {
			delete(values.Config, plugins.DevicesKey)
		}
	}
	// keys the form does not declare (set by an agent or an older version) stay
	for k, v := range entry.Config {
		if _, declared := form.Settings[k]; !declared && k != plugins.DevicesKey {
			values.Config[k] = v
		}
	}
	// the links this save confirms; one to a home object that is read-only or hidden from
	// integrations is refused
	links, err := plugins.LinksToStore(form, values.Config, entry.Links, settingsStep, !keepDevices, req.Invert)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	bad, err := plugins.CheckLinkTargets(s.luaExecutor, links)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check the links: " + err.Error()})
		return
	}
	if len(bad) > 0 {
		fieldErrors(c, bad)
		return
	}
	if err := plugins.SetPluginSecrets(s.serverDir, id, values.Secrets); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save secrets"})
		return
	}
	var enabled bool
	var added []string
	err = config.UpdateMasterConfig(s.serverDir, func(mc *config.VCLUConfig) error {
		if mc.Plugins == nil {
			return errPluginNotFound
		}
		for i := range mc.Plugins.Installed {
			p := &mc.Plugins.Installed[i]
			if p.ID != id {
				continue
			}
			p.Config = values.Config
			p.Links = links
			enabled = p.Enabled
			// a narrowed lan grant gets the hosts of the form
			if p.Grants != nil && p.Grants.LAN != nil && p.Grants.LAN.Hosts != nil {
				for _, h := range values.Hosts {
					if !slices.Contains(p.Grants.LAN.Hosts, h) {
						p.Grants.LAN.Hosts = append(p.Grants.LAN.Hosts, h)
						added = append(added, h)
					}
				}
			}
			return nil
		}
		return errPluginNotFound
	})
	if ce, ok := asConfigError(err); ok {
		c.JSON(ce.status, gin.H{"error": ce.msg})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save config"})
		return
	}
	resp := gin.H{"success": true, "hostsAdded": added}
	if enabled {
		if s.pluginController.IsLoaded(id) {
			_ = s.pluginController.UnloadPlugin(id)
		}
		if err := s.pluginController.LoadPlugin(id, values.Config); err != nil {
			resp["warning"] = fmt.Sprintf("saved, but the plugin failed to start: %v", err)
		}
	}
	c.JSON(http.StatusOK, resp)
}

// saveDashboardsStep checks the dashboards step and keeps it in the config to fill the step
// again; nothing runs from it until the Code step writes the module.
func (s *Server) saveDashboardsStep(c *gin.Context, w PluginWizard, id string, in map[string]json.RawMessage) {
	declared, err := w.Dashboards(id)
	if err != nil || len(declared) == 0 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "the plugin declares no dashboards"})
		return
	}
	access, bad := plugins.CheckDashboardAccess(declared, in)
	if bad != nil {
		fieldErrors(c, bad)
		return
	}
	saved := plugins.SavedDashboardAccess(declared, nil)
	if entry, err := installedEntry(s.serverDir, id); err == nil {
		saved = plugins.SavedDashboardAccess(declared, entry.Config)
	}
	for k, v := range access {
		saved[k] = v
	}
	s.saveStepKey(c, id, plugins.DashboardsKey, saved)
}

// saveActionsStep checks the actions step and keeps it in the config to fill the step again;
// nothing reaches the cloud from it until the Code step writes the module.
func (s *Server) saveActionsStep(c *gin.Context, w PluginWizard, id string, in map[string]json.RawMessage) {
	declared, err := w.Actions(id)
	if err != nil || len(declared) == 0 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "the plugin declares no actions"})
		return
	}
	access, bad := plugins.CheckActionAccess(declared, in)
	if bad != nil {
		fieldErrors(c, bad)
		return
	}
	saved := plugins.SavedActionAccess(declared, nil)
	if entry, err := installedEntry(s.serverDir, id); err == nil {
		saved = plugins.SavedActionAccess(declared, entry.Config)
	}
	for k, v := range access {
		saved[k] = v
	}
	s.saveStepKey(c, id, plugins.ActionsKey, saved)
}

// fieldErrors answers what a step refused, by field.
func fieldErrors(c *gin.Context, bad map[string]string) {
	keys := make([]string, 0, len(bad))
	for k := range bad {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	msgs := make([]string, len(keys))
	for i, k := range keys {
		msgs[i] = k + ": " + bad[k]
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": strings.Join(msgs, "; "), "fields": bad})
}

// saveStepKey keeps a step under its key in the plugin's config.
func (s *Server) saveStepKey(c *gin.Context, id, key string, value any) {
	err := config.UpdateMasterConfig(s.serverDir, func(mc *config.VCLUConfig) error {
		if mc.Plugins == nil {
			return errPluginNotFound
		}
		for i := range mc.Plugins.Installed {
			p := &mc.Plugins.Installed[i]
			if p.ID != id {
				continue
			}
			if p.Config == nil {
				p.Config = map[string]interface{}{}
			}
			p.Config[key] = value
			return nil
		}
		return errPluginNotFound
	})
	if ce, ok := asConfigError(err); ok {
		c.JSON(ce.status, gin.H{"error": ce.msg})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save config"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// proposedModule: the plugin's own code (a form with "code"), the dashboards' access block and
// the actions' one.
func (s *Server) proposedModule(w PluginWizard, id string) (string, error) {
	var code string
	form, _, _ := w.Form(id)
	if form != nil && form.Code {
		c, err := w.ModuleCode(id)
		if err != nil {
			return "", err
		}
		code = c
	}
	var cfg map[string]any
	if entry, err := installedEntry(s.serverDir, id); err == nil {
		cfg = entry.Config
	}
	add := func(block string) {
		if strings.TrimSpace(code) != "" && block != "" {
			code = strings.TrimRight(code, "\n") + "\n\n"
		}
		code += block
	}
	declared, _ := w.Dashboards(id)
	if len(declared) > 0 {
		add(plugins.DashboardAccessCode(id, declared, plugins.SavedDashboardAccess(declared, cfg)))
	}
	actions, _ := w.Actions(id)
	if len(actions) > 0 {
		add(plugins.ActionAccessCode(id, actions, plugins.SavedActionAccess(actions, cfg)))
	}
	if len(declared) == 0 && len(actions) == 0 && (form == nil || !form.Code) {
		return "", fmt.Errorf("the plugin proposes no module")
	}
	return code, nil
}

// handlePluginsAPILinkTargets lists the home objects an object field with bind may name,
// each with why it cannot be written to or followed (read-only, hidden from integrations).
func (s *Server) handlePluginsAPILinkTargets(c *gin.Context) {
	if _, _, ok := s.wizard(c); !ok {
		return
	}
	if s.luaExecutor == nil {
		c.JSON(http.StatusOK, gin.H{"objects": []any{}})
		return
	}
	out, err := s.luaExecutor.Execute(`return PluginBindings:targets()`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var objects []map[string]any
	if err := json.Unmarshal([]byte(out), &objects); err != nil || objects == nil {
		objects = []map[string]any{}
	}
	c.JSON(http.StatusOK, gin.H{"objects": objects})
}

// handlePluginsAPIDiscover runs the plugin's discover with its saved settings.
func (s *Server) handlePluginsAPIDiscover(c *gin.Context) {
	w, id, ok := s.wizard(c)
	if !ok {
		return
	}
	rows, dropped, err := w.Discover(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	c.JSON(http.StatusOK, gin.H{"rows": rows, "dropped": dropped})
}

// handlePluginsAPILoginStart starts the plugin's sign-in (plugin:login).
func (s *Server) handlePluginsAPILoginStart(c *gin.Context) {
	w, id, ok := s.wizard(c)
	if !ok {
		return
	}
	req, err := w.LoginStart(id)
	if errors.Is(err, plugins.ErrLoginRunning) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"req": req})
}

// handlePluginsAPILoginPoll returns the sign-in's state, its QR code as a PNG data URI.
func (s *Server) handlePluginsAPILoginPoll(c *gin.Context) {
	w, id, ok := s.wizard(c)
	if !ok {
		return
	}
	st, err := w.LoginPoll(id, c.Param("req"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	resp := gin.H{"state": st.State}
	if st.QR != "" {
		code, err := qr.Encode(st.QR, qr.M)
		if err != nil {
			resp["state"], resp["error"] = "error", "the QR code cannot hold this text"
			_ = w.LoginCancel(id, c.Param("req"))
			c.JSON(http.StatusOK, resp)
			return
		}
		code.Scale = 6
		resp["qr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
	}
	for k, v := range map[string]string{"code": st.Code, "url": st.URL, "hint": st.Hint, "error": st.Error} {
		if v != "" {
			resp[k] = v
		}
	}
	c.JSON(http.StatusOK, resp)
}

// handlePluginsAPILoginCancel ends the sign-in.
func (s *Server) handlePluginsAPILoginCancel(c *gin.Context) {
	w, id, ok := s.wizard(c)
	if !ok {
		return
	}
	if err := w.LoginCancel(id, c.Param("req")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// codeHash covers the file on disk too: a module changed after the diff is not written over.
func codeHash(current, proposed string) string {
	sum := sha256.Sum256([]byte(current + "\x00" + proposed))
	return hex.EncodeToString(sum[:])
}

// handlePluginsAPIModuleCode returns the module the plugin proposes next to the one on disk.
func (s *Server) handlePluginsAPIModuleCode(c *gin.Context) {
	w, id, ok := s.wizard(c)
	if !ok {
		return
	}
	proposed, err := s.proposedModule(w, id)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	current, err := plugins.ReadModuleCode(s.serverDir, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read the module"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"path":     "modules/plugins/" + plugins.ModuleName(id) + ".lua",
		"current":  current,
		"proposed": plugins.ModuleText(id, proposed),
		"hash":     codeHash(current, plugins.ModuleText(id, proposed)),
	})
}

// handlePluginsAPIWriteModuleCode writes the proposed module the user saw (by its hash),
// then reloads Lua.
func (s *Server) handlePluginsAPIWriteModuleCode(c *gin.Context) {
	w, id, ok := s.wizard(c)
	if !ok {
		return
	}
	var req struct {
		Hash string `json:"hash"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Hash == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	proposed, err := s.proposedModule(w, id)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	current, err := plugins.ReadModuleCode(s.serverDir, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read the module"})
		return
	}
	if codeHash(current, plugins.ModuleText(id, proposed)) != req.Hash {
		c.JSON(http.StatusConflict, gin.H{"error": "the module or the proposed code changed: look at the diff again"})
		return
	}
	if strings.TrimSpace(proposed) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "the plugin proposes no code"})
		return
	}
	if err := plugins.WriteModuleCode(s.serverDir, id, proposed); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to write the module: " + err.Error()})
		return
	}
	resp := gin.H{"success": true, "path": "modules/plugins/" + plugins.ModuleName(id) + ".lua"}
	if s.luaReloader != nil {
		if err := s.luaReloader.Reload(); err != nil {
			resp["warning"] = "written, but reload failed: " + err.Error()
		}
	}
	c.JSON(http.StatusOK, resp)
}
