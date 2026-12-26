-- Whether dashboard id is built and the plugin that built it ("" for a module's) (#409);
-- plugin:dashboard sets _plugin on the builder, which plugin code never gets. The handler appends the call
local function owner(id)
	local d = _dashboards and _dashboards[id]
	return JSON.encode({ exists = d ~= nil, plugin = d and not d._isDynamic and type(d._plugin) == "string" and d._plugin or "" })
end
