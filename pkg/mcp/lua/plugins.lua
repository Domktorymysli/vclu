-- Plugins do not run in the sandbox. Plugin.getPlugin gives a stand-in of one installed on
-- the house (from the live snapshot): its methods record a blocked call and return nil,
-- dashboard() and action() check against what the plugin declares, as in production.
local standIns, objectOf, warned = {}, {}, {}
local houseKnown = false
local CORE = { "get", "on", "getExposed", "listSensorsAndControls" }

local function warnOnce(key, msg)
	if warned[key] then return end
	warned[key] = true
	__sandbox_log("[WARN] sandbox: " .. msg)
end

local function set(list)
	local t = {}
	for _, k in ipairs(list or {}) do t[k] = {} end
	return t
end

function __sandbox_plugins(list, known)
	houseKnown = known
	for _, p in ipairs(list or {}) do
		local id = p.id
		local inner = {
			_isPlugin = true, id = id, shortId = p.shortId, namespace = p.namespace, name = p.name,
			version = p.version,
			_sandbox = { apiVersion = tonumber(p.api) or 2, declaredDashboards = set(p.dashboards),
				declaredActions = set(p.declaredActions), actions = set(p.actions) },
		}
		local function standIn(name)
			inner[name] = function(self, ...)
				__sandbox_plugin_call(id, name, ...)
				return nil
			end
		end
		for _, m in ipairs(p.methods or {}) do standIn(m) end
		for _, m in ipairs(CORE) do
			if inner[m] == nil then standIn(m) end
		end
		-- nothing runs, as Plugin.allStats counts it
		inner.stats = function()
			return { timers = 0, sensors = 0, controls = 0, subscriptions = 0, exposed = 0 }
		end
		standIns[inner] = true
		Plugin.instances[id] = inner -- as the loader keeps it: Plugin.list() shows it too
		for _, path in ipairs(p.objects or {}) do objectOf[path] = id end
	end
end

local lookup = Plugin._lookup
Plugin._lookup = function(pluginId)
	local inst = lookup(pluginId)
	local name = tostring(pluginId)
	if inst and not standIns[inst] then
		return inst
	elseif inst then
		warnOnce(name, "plugin " .. name .. " does not run in the sandbox: its methods return nil and are " ..
			"listed in blocked_calls as plugin:" .. tostring(inst.id) .. ":<method>")
	elseif houseKnown then
		warnOnce(name, "plugin " .. name .. " is not running on the house (not installed or turned off): Plugin.getPlugin returns nil there too")
	else
		warnOnce(name, "plugin " .. name .. ": no live plugin list, Plugin.getPlugin returns nil in the sandbox")
	end
	return inst
end

-- the plugin a missing registry path belongs to on the house, for the sandbox's warning
function __sandbox_plugin_object(path)
	return objectOf[path]
end
