-- The id at /d/ of the dashboard plugin built as its declared `dash`; without one, whether id is
-- built and the plugin that built it ("" for a module's) (#409). plugin:dashboard sets _plugin on
-- the builder, which plugin code never gets. The handler appends the call
local function owner(id, plugin, dash)
	for real, d in pairs(_dashboards or {}) do
		if d._plugin == plugin and d._pluginDash == dash and not d._isDynamic then id = real break end
	end
	local d = _dashboards and _dashboards[id]
	return JSON.encode({ id = id, exists = d ~= nil, plugin = d and not d._isDynamic and type(d._plugin) == "string" and d._plugin or "" })
end
