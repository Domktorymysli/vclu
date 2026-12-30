package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/i18n"
	"github.com/Domktorymysli/vclu/pkg/luastr"
	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// loadedPlugins: the loader's running plugins with the manifests they run with.
type loadedPlugins interface {
	GetLoadedPlugins() map[string]*plugins.LoadedPlugin
}

// pluginPanelEntry: a plugin's entry under Integracje in the sidebar (#409).
type pluginPanelEntry struct {
	ID, Name, Icon, URL string
}

func pluginPanelURL(id string) string { return "/integrations/" + id }

// pluginPanels: the entries of the plugins running now that declare a page, by name.
func (s *Server) pluginPanels(lang string) []pluginPanelEntry {
	lp, ok := s.pluginController.(loadedPlugins)
	if !ok {
		return nil
	}
	var out []pluginPanelEntry
	for id, p := range lp.GetLoadedPlugins() {
		if p == nil || p.Manifest.Panel == nil || !plugins.ValidPluginID(id) || !plugins.KnownIcon(p.Manifest.Panel.Icon) {
			continue
		}
		out = append(out, pluginPanelEntry{ID: id, Name: p.Manifest.Panel.Name.In(lang), Icon: p.Manifest.Panel.Icon, URL: pluginPanelURL(id)})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// pluginPanelState: why the page draws no dashboard, "" when it does.
const (
	panelRunning     = "running"
	panelDisabled    = "disabled"
	panelSuspended   = "suspended"
	panelNeedsConfig = "needs_config"
	panelStopped     = "stopped" // enabled, not running: it failed to load (the log says why)
)

// handlePluginPanel: /integrations/<plugin id>, a plugin's page drawn by the panel: a header
// of what the core knows about it, then its declared dashboard, only one it built itself.
func (s *Server) handlePluginPanel(c *gin.Context) {
	id := strings.TrimPrefix(c.Param("id"), "/")
	trans := s.getTranslations(c)
	lang, _ := trans["lang"].(string)
	notFound := func() {
		c.String(http.StatusNotFound, "Plugin page not found")
	}
	if !plugins.ValidPluginID(id) {
		notFound()
		return
	}
	var inst *config.InstalledPlugin
	if mc, err := config.ReadMasterConfig(s.serverDir); err == nil && mc != nil && mc.Plugins != nil {
		for i := range mc.Plugins.Installed {
			if mc.Plugins.Installed[i].ID == id {
				inst = &mc.Plugins.Installed[i]
			}
		}
	}
	if inst == nil {
		notFound()
		return
	}
	loader := plugins.NewLoader(s.serverDir)
	manifest, err := loader.Manifest(id)
	running := s.pluginController != nil && s.pluginController.IsLoaded(id)
	if lp, ok := s.pluginController.(loadedPlugins); ok && running {
		if p := lp.GetLoadedPlugins()[id]; p != nil {
			manifest, err = p.Manifest, nil // what runs, not what an update put on disk
		}
	}
	if err != nil || manifest.Panel == nil {
		notFound()
		return
	}

	state := panelRunning
	switch {
	case running:
	case !inst.Enabled:
		state = panelDisabled
	case s.pluginSuspended(id):
		state = panelSuspended
	case loader.NeedsConfig(*inst):
		state = panelNeedsConfig
	default:
		state = panelStopped
	}

	view := loader.PermissionsView(*inst)
	permsGranted, actionsGranted := grantedLists(view)
	ns, _, _ := strings.Cut(strings.TrimPrefix(id, "@"), "/")
	if !strings.HasPrefix(id, "@") {
		ns = ""
	}
	dashID := loader.DashboardIDs(id, manifest.Dashboards)[manifest.Panel.Dashboard]
	dashNote := ""
	if state == panelRunning {
		dashID, dashNote = s.pluginPanelDashboard(c, id, manifest.Panel.Dashboard, dashID)
	}

	data := gin.H{
		"title":         manifest.Panel.Name.In(lang),
		"currentPage":   "plugin-panel",
		"panelPluginID": id,
		"configured":    s.isConfigured,
		"lang":          trans["lang"],
		"t":             trans["t"],

		"pluginID":       id,
		"name":           manifest.Panel.Name.In(lang),
		"icon":           manifest.Panel.Icon,
		"version":        manifest.Version,
		"author":         manifest.Author,
		"origin":         ns,
		"state":          state,
		"permsGranted":   permsGranted,
		"actionsGranted": actionsGranted,
		"permsWaiting":   view.Pending.Names(),
		"actionsWaiting": view.Pending.Actions,
		"hasDocs":        len(manifest.Docs) > 0,
		"dashID":         dashID,
		"dashNote":       dashNote,
		"dashTexts":      i18n.Raw(i18n.Resolve(lang), "dashboard"),
		"pluginsURL":     "/plugins?plugin=" + url.QueryEscape(id),
	}
	s.renderHTML(c, http.StatusOK, "plugin_panel.html", data)
}

// grantedLists: of what the plugin asks for, the permissions and actions it has.
func grantedLists(v plugins.PermissionsView) (perms, actions []string) {
	pending := v.Pending.Names()
	for _, n := range v.Requested.Names() {
		if !slices.Contains(pending, n) {
			perms = append(perms, n)
		}
	}
	for _, a := range v.Actions {
		if !slices.Contains(v.Pending.Actions, a.Name) {
			actions = append(actions, a.Name)
		}
	}
	return perms, actions
}

func (s *Server) pluginSuspended(id string) bool {
	sp, ok := s.pluginController.(pluginSuspender)
	return ok && sp.IsSuspended(id)
}

// pluginPanelDashboard: the id at /d/ the plugin built its dashboard dash under (dashID unless it
// runs with another) and "" when the page may draw it, else why not ("missing": not built or
// closed by the user, "foreign": a module's or another plugin's).
func (s *Server) pluginPanelDashboard(c *gin.Context, pluginID, dash, dashID string) (id, note string) {
	if s.luaExecutor == nil {
		return dashID, "missing"
	}
	res, err := s.luaExecutor.Execute(pluginDashboardOwnerLua + "\nreturn owner(" + luastr.Quote(dashID) + ", " + luastr.Quote(pluginID) + ", " + luastr.Quote(dash) + ")")
	if err != nil {
		return dashID, "missing"
	}
	var owner struct {
		ID     string `json:"id"`
		Exists bool   `json:"exists"`
		Plugin string `json:"plugin"`
	}
	if json.Unmarshal([]byte(res), &owner) != nil || !owner.Exists {
		return dashID, "missing"
	}
	if owner.Plugin != pluginID {
		return dashID, "foreign"
	}
	if status, _, _ := s.dashboardAccess(c, owner.ID); status != 0 {
		return owner.ID, "missing" // closed by the user ("off") or not served
	}
	return owner.ID, ""
}
