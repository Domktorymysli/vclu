package web

import _ "embed"

// Lua the web handlers run, kept in lua/ (AGENTS.md rule 4).
//
//go:embed lua/ha_discovery_refresh.lua
var haDiscoveryRefresh string

//go:embed lua/diag_devices.lua
var diagDevicesLua string

//go:embed lua/exposed_areas.lua
var exposedAreasLua string

// defaultInitLua is written to modules/init.lua when it is missing.
//
//go:embed lua/default_init.lua
var defaultInitLua string

// pluginDashboardOwnerLua defines owner(id): whether a dashboard is built, and by which plugin.
//
//go:embed lua/plugin_dashboard_owner.lua
var pluginDashboardOwnerLua string
