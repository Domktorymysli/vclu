package web

import (
	"slices"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/i18n"
	"github.com/gin-gonic/gin"
)

// accessColumn is one integration column of the access table (/access and the integration pages).
type accessColumn struct {
	Key  accesscontrol.Integration
	Icon string // Bootstrap icon class
	Text string // i18n key of the label
	Hint string // i18n key of the header tooltip, optional
	Lua  bool   // Lua's expose(...) may decide it: <key>Lua in /api/access, not editable
}

// accessColumns is the one list of access table columns, in their order. A new integration is
// one entry here plus {{template "access_table"}} on its page.
var accessColumns = []accessColumn{
	{Key: accesscontrol.IntegrationMQTT, Icon: "bi-house-heart", Text: "access.col_mqtt"},
	{Key: accesscontrol.IntegrationHomeKit, Icon: "bi-apple", Text: "access.col_homekit"},
	{Key: accesscontrol.IntegrationMatter, Icon: "bi-diagram-3", Text: "access.col_matter"},
	{Key: accesscontrol.IntegrationCloud, Icon: "bi-cloud", Text: "access.cloud", Hint: "access.cloud_hint", Lua: true},
	{Key: accesscontrol.IntegrationAutomations, Icon: "bi-lightning-charge", Text: "access.automations", Hint: "access.automations_hint", Lua: true},
}

// accessColumnKeys is every column's integration, in order.
func accessColumnKeys() []accesscontrol.Integration {
	keys := make([]accesscontrol.Integration, 0, len(accessColumns))
	for _, col := range accessColumns {
		keys = append(keys, col.Key)
	}
	return keys
}

// accessColumnsJSON is the column list as /api/access sends it, labels in lang.
func accessColumnsJSON(lang string) []gin.H {
	out := make([]gin.H, 0, len(accessColumns))
	for _, col := range accessColumns {
		h := gin.H{"key": string(col.Key), "icon": col.Icon, "label": i18n.Get(lang, col.Text), "lua": col.Lua}
		if col.Hint != "" {
			h["hint"] = i18n.Get(lang, col.Hint)
		}
		out = append(out, h)
	}
	return out
}

// accessTable is one access table on a page: its element id, card title and link (i18n keys), the
// columns shown, how cells look ("badge" or "select"), the starting visibility filter ("all",
// "visible", "hidden") and whether the MCP bot column is shown.
type accessTable struct {
	ID, Title, Link, LinkText string
	Columns                   []accesscontrol.Integration
	Cell, Filter              string
	Bots                      bool
}

// accessTableData is what {{template "access_table"}} gets for tbl in lang; unknown columns are
// left out.
func accessTableData(lang string, tbl accessTable) gin.H {
	var shown []string
	lua := false
	for _, col := range accessColumns {
		if slices.Contains(tbl.Columns, col.Key) {
			shown = append(shown, string(col.Key))
			lua = lua || col.Lua
		}
	}
	t := i18n.GetAll(lang)
	return gin.H{
		"id":           tbl.ID,
		"title":        tbl.Title,
		"link":         tbl.Link,
		"linkText":     tbl.LinkText,
		"integrations": strings.Join(shown, ","),
		"cell":         tbl.Cell,
		"filter":       tbl.Filter,
		"bots":         tbl.Bots,
		"t":            t,
		"texts":        i18n.GetSection(lang, "access"),
		// letters only where cells are badges (a select shows the word); LUA only for a Lua column
		"legend": accessLegend(t, tbl.Cell == "badge", lua),
	}
}

// accessLegend is what {{template "access_legend"}} gets: the F/R/H letters, the LUA badge, or both.
func accessLegend(t any, letters, lua bool) gin.H {
	return gin.H{"t": t, "letters": letters, "lua": lua}
}

// seesCardData is what {{template "sees_card"}} gets: the devices part shows levels and LUA, the
// cloud part only LUA (in its fixes).
func seesCardData(t any, parts string) gin.H {
	return gin.H{"t": t, "parts": parts, "legend": accessLegend(t, parts == "devices", true)}
}
