package web

// docsBase is where the panel's help links lead; the docs are in Polish only.
const docsBase = "https://docs.vclu.pl"

// helpPages maps a page template to its docs page, shown as "?" in the topbar.
// A page without an entry has no help link.
var helpPages = map[string]string{
	"access.html":              "/docs/integrations/access-control/",
	"access-profiles.html":     "/docs/integrations/access-control/",
	"access-profile-edit.html": "/docs/integrations/access-control/",
	"automations.html":         "/docs/runtime/automations/",
	"backup.html":              "/docs/configuration/storage/#backup",
	"clients.html":             "/docs/http-api/",
	"cloud.html":               "/docs/cloud/",
	"dashboards.html":          "/docs/getting-started/dashboards/",
	"debug.html":               "/docs/runtime/debugging/",
	"editor.html":              "/docs/ai-mcp/editor/",
	"grenton.html":             "/docs/integrations/grenton/",
	"history.html":             "/docs/runtime/history/",
	"homekit.html":             "/docs/integrations/homekit/",
	"matter.html":              "/docs/integrations/matter/",
	"notifications.html":       "/docs/runtime/notify/",
	"mcp.html":                 "/docs/ai-mcp/dashboard/",
	"media.html":               "/docs/runtime/media/",
	"mqtt.html":                "/docs/integrations/mqtt/",
	"plugin_panel.html":        "/docs/plugins/",
	"plugins.html":             "/docs/plugins/",
	"satel.html":               "/docs/integrations/satel/",
	"settings.html":            "/docs/security/auth/",
	"stats.html":               "/docs/architecture/performance/",
	"status.html":              "/docs/getting-started/first-run/",
	"tools.html":               "/docs/runtime/debugging/",
	"wizard.html":              "/docs/configuration/wizard/",
}

// helpURL is the docs link of a page template, "" when it has none.
func helpURL(name string) string {
	if p, ok := helpPages[name]; ok {
		return docsBase + p
	}
	return ""
}
