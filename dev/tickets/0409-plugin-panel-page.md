# #409: Plugins: a page of their own under Integracje in the panel

- **Type:** feature
- **Area:** plugins | web
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A plugin on API 2 declares one page in plugin.json `"panel"` and the panel lists it under
Integracje and draws it from the plugin's own dashboard; the core gets no page per system.

## Context
- `"panel": {"name": text | {"pl", "en"}, "icon": "<Bootstrap Icons name>", "dashboard": "<id>"}`,
  read on API 2 only (`pkg/plugins/panel.go`); another key refuses the manifest (`ErrNewerVclu`),
  as everywhere in plugin.json.
- The dashboard is one of plugin.json `"dashboards"`; at `/d/` it is `<shortId>_<id>`
  (`Loader.DashboardIDs`: a suffix follows when a plugin installed earlier has that id). The page draws it only when the builder in `_dashboards` carries the
  plugin's id in `_plugin` (set by `plugin:dashboard`, out of plugin code's reach): a module's or
  another plugin's dashboard with the same id is not shown.
- The renderer is `dashboard.js` itself, inside the panel's layout; a plugin's dashboard already
  cannot frame a page, so nothing of the plugin's own markup reaches the panel.
- The icon comes from the vendored set (`pkg/plugins/bootstrap_icons.txt`, checked against
  `web/static/vendor/bootstrap-icons`); the built-in entries' icons and names are refused, so a
  plugin's entry never looks like Grenton or Satel.

## Files
- `pkg/plugins/panel.go`, `pkg/plugins/manifest.go`, `pkg/plugins/loader.go`
- `pkg/web/handle_web_plugin_panel.go`, `pkg/web/lua/plugin_dashboard_owner.lua`, `pkg/web/server.go`
- `web/templates/plugin_panel.html`, `web/templates/_sidebar.html`, `web/static/js/plugins.js`,
  `web/locales/*.json`
- `docs/ai/examples.md`, `pkg/mcp/tools_dev.go` (`vclu_runtime_schema`)

## Acceptance criteria
- [x] Manifest checks for `panel`: name lengths, a known icon, a declared dashboard
      (`TestManifestPanel`, `TestPanelIconsMatchVendoredSet`).
- [x] Sidebar entry and page for a test plugin; none after disable or a load error; a stopped
      plugin's page says so (`TestPluginPanelPage`, `TestPluginPanelStopped`).
- [x] The page refuses without a login; the header shows waiting consents
      (`TestPluginPanelNeedsLogin`, `TestPluginPanelPage`).
- [x] A module's or another plugin's dashboard is not drawn (`TestPluginPanelForeignDashboard`,
      `TestPluginPanelSandboxDashboard`).
- [x] Docs and a changelog entry.
- [ ] The plugins repository's CI checks `panel` (vclu-plugins, its own PR).

## Contract impact
plugin.json gains a key on API 2 (`panel`); older vclu log it as unknown and ignore it.
