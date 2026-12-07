--- Links the user made in a plugin's wizard between the plugin's own control or sensor and a
-- home object (#362). The core keeps them with bind(); the plugin never gets the home object,
-- the links or a way to change them. Go hands them over (pkg/plugins/links.go).
-- @module core.PluginBindings

PluginBindings = {
    _links = {},   -- plugin id -> list of links
    ready = false, -- the house is loaded (start); before that links wait
    RATE = 30,     -- writes to the home object a link may make per RATE_SECONDS
    RATE_SECONDS = 60,
    REFRESH_MS = 30000, -- how often a home object replaced at a link's path is looked for
    now = os.time,
}

-- Converts a plugin's value to the home's (map) and back (unmap)
local function num(v)
    if type(v) == "number" then return v end
    if type(v) == "string" then return tonumber(v) end
    return nil
end

local function on(v)
    if type(v) == "boolean" then return v end
    if type(v) == "number" then return v ~= 0 end
    if type(v) == "string" then
        local s = v:lower()
        if s == "on" or s == "true" or s == "1" then return true end
        if s == "off" or s == "false" or s == "0" then return false end
    end
    return nil
end

local function scaled(f)
    return function(v)
        local n = num(v)
        if n == nil then return nil end
        return f(n)
    end
end

PluginBindings.PRESETS = {
    onoff = {
        map = function(v)
            local b = on(v)
            if b == nil then return nil end
            return b and 1 or 0
        end,
        unmap = on,
    },
    -- the plugin's 0..100, the home's 0..1 (a Grenton dimmer)
    percent = { map = scaled(function(n) return n / 100 end), unmap = scaled(function(n) return n * 100 end), homeMax = 1 },
    -- the plugin's 0..1, the home's 0..100 (a cover)
    fraction = { map = scaled(function(n) return n * 100 end), unmap = scaled(function(n) return n / 100 end), homeMax = 100 },
}

--- A link's conversions: its preset's, turned around on the home's scale when the user
-- inverted it (0 <-> 100)
-- @param preset string Preset name or ""
-- @param invert boolean The user's choice
-- @return function|nil map (plugin to home), function|nil unmap
function PluginBindings.converters(preset, invert)
    local p = PluginBindings.PRESETS[preset or ""] or {}
    if not invert or not p.homeMax then return p.map, p.unmap end
    local top = p.homeMax
    return function(v)
        local h = p.map(v)
        if h == nil then return nil end
        return top - h
    end, function(h)
        local n = num(h)
        if n == nil then return nil end
        return p.unmap(top - n)
    end
end

local function log(level, fmt, ...)
    Logger:getShared()[level](Logger:getShared(), "[PLUGIN LINK] " .. fmt, ...)
end

-- A plugin's id at the start of a path ("@jan/x:lamp", "weather:temp")
local function pluginOwnsPath(path)
    if path:sub(1, 1) == "@" then return true end
    for id in pairs(Plugin.instances or {}) do
        if path == id or path:sub(1, #id + 1) == id .. ":" then return true end
    end
    return false
end

-- The home object at path, nil when there is none or it is a plugin's
local function resolve(path)
    if type(path) ~= "string" or path == "" or pluginOwnsPath(path) then return nil end
    local obj = _registry and rawget(_registry, path)
    if type(obj) ~= "table" then
        local h = ExposedObjects and ExposedObjects._objects[path]
        obj = h and h.object
    end
    if type(obj) ~= "table" or obj._isPlugin then return nil end
    -- an object a plugin exposed at a home path (API 1 picks any path) is not the home's
    if PluginSandbox and PluginSandbox.ownerOf and PluginSandbox.ownerOf(obj) then return nil end
    if (obj._type == "sensor" or obj._type == "control") and type(obj._id) == "string" and obj._id:find(":", 1, true) then
        return nil -- a plugin's sensor or control exposed under a module's path
    end
    return obj
end

local function handleOf(path, obj)
    if not ExposedObjects then return nil end
    local h = ExposedObjects:_handleOf(obj)
    if h then return h end
    h = ExposedObjects._objects[path]
    if h and h.object == obj then return h end
    return nil
end

local INTEGRATIONS = { mqtt = "MQTT", homekit = "HomeKit" }

-- The Access page's level when it names the object (its own entry or an assigned profile's);
-- nil when only a default applies
local function explicitLevel(integ, path)
    local own = AccessControl._access and AccessControl._access[path]
    local named = own and own[integ] ~= nil
    for _, name in ipairs((AccessControl._assignments or {})[integ] or {}) do
        local p = (AccessControl._profiles or {})[name]
        if p and p.objects and p.objects[path] ~= nil then named = true end
    end
    if not named then return nil end
    return AccessControl.get(integ, path)
end

--- Why a home object cannot be a link's target now, nil when it can. A target written to
-- (writes) is refused read-only too; any target hidden from integrations.
-- @param path string The home object's path
-- @param writes boolean The link writes to it
-- @return string|nil The reason
function PluginBindings.refusal(path, writes)
    local obj = resolve(path)
    if not obj then return "not found" end
    local h = handleOf(path, obj)
    if (ExposedObjects and ExposedObjects._hidden[obj]) or (h and h.options.hidden) then
        return "hidden from integrations (expose)"
    end
    if AccessControl then
        local at = (h and h.path) or path
        for _, integ in ipairs({ "mqtt", "homekit" }) do
            local level = explicitLevel(integ, at)
            if level == "hidden" then
                return "hidden from " .. INTEGRATIONS[integ] .. " (Access page)"
            end
            if writes and level == "readonly" then
                return "read-only in " .. INTEGRATIONS[integ] .. " (Access page)"
            end
        end
    end
    if writes then
        if h and h.options.readonly then return "read-only (expose)" end
        local read, write = Bind.accessors(obj)
        if not write then return "cannot be written" end
    end
    if type(obj.onChange) ~= "function" or not Bind.accessors(obj) then
        return "has no value to follow"
    end
    return nil
end

local function nameOf(path)
    local obj = resolve(path)
    if not obj then return nil end
    local h = handleOf(path, obj)
    local name = (h and h.options.name) or obj._name
    if type(name) ~= "string" or name == path then return nil end
    return name
end

-- The plugin's own control or sensor by id, as it created it
local function pluginObject(instance, id)
    local controls, sensors = rawget(instance, "_controls"), rawget(instance, "_sensors")
    local obj = (type(controls) == "table" and rawget(controls, id)) or (type(sensors) == "table" and rawget(sensors, id))
    if type(obj) ~= "table" or (obj._type ~= "control" and obj._type ~= "sensor") then return nil end
    -- made by Plugin:sensor or :control of this instance under this id
    if rawget(obj, "_id") ~= instance.id .. ":" .. id then return nil end
    return obj
end

-- The target refused now: logged once when it becomes so, the link back on when it is not
local function refusedNow(pluginId, link, writes)
    local why = PluginBindings.refusal(link.target, writes)
    if why then
        if link.reason ~= why then
            link.state, link.reason = "skipped", why
            log("warn", "%s: %s -> %s skipped: %s", pluginId, link.object, link.target, why)
        end
        return true
    end
    -- only a check as strict as the link's own puts it back on
    if link.state == "skipped" and (writes or link.direction == "to-plugin") then
        link.state, link.reason = "on", nil
    end
    return false
end

-- A write within the link's rate; over it the link pauses for RATE_SECONDS, logged once
local function withinRate(pluginId, link)
    local now = PluginBindings.now()
    local rate, window = PluginBindings.RATE, PluginBindings.RATE_SECONDS
    if link.pausedUntil then
        if now < link.pausedUntil then return false end
        link.pausedUntil, link.tokens, link.at = nil, rate, now
        if link.state == "paused" then link.state, link.reason = "on", nil end
        log("info", "%s: %s -> %s goes on", pluginId, link.object, link.target)
    end
    local tokens = math.min(rate, (link.tokens or rate) + (now - (link.at or now)) * rate / window)
    link.at = now
    if tokens < 1 then
        link.pausedUntil, link.tokens = now + window, 0
        link.state, link.reason = "paused", "too many changes"
        log("warn", "%s: %s -> %s paused for %d s: too many changes", pluginId, link.object, link.target, window)
        return false
    end
    link.tokens = tokens - 1
    return true
end

local applyLink

-- The registry entry at the path is another object now: the link follows it
local function replaced(pluginId, link, target)
    local now = resolve(link.target)
    if now == nil or now == target then return false end
    log("info", "%s: %s -> %s: the object was replaced, linked again", pluginId, link.object, link.target)
    applyLink(pluginId, link)
    return true
end

local VALUE_TYPES = { number = true, boolean = true, string = true }

-- What bind sees of the home object: its value and changes; writes checked again each time,
-- so a target made read-only or hidden later is skipped. Never given to the plugin.
local function homeSide(pluginId, link, target)
    local read, write = Bind.accessors(target)
    -- the core reads and writes the home object, also inside the plugin's report
    local coreRead = read
    read = function() return PluginSandbox.coreCall(coreRead) end
    local side = { _type = target._type, _registryPath = link.target }
    local function guarded(_, v)
        if link.dead or not VALUE_TYPES[type(v)] or refusedNow(pluginId, link, true) then return end
        if replaced(pluginId, link, target) or not withinRate(pluginId, link) then return end
        PluginSandbox.coreCall(write, v)
    end
    if type(target.getPosition) == "function" and type(target.setPosition) == "function" then
        side.getPosition = function() return read() end
        if write then side.setPosition = guarded end
    else
        side.getValue = function() return read() end
        if write then side.setValue = guarded end
    end
    if type(target.getBrightness) == "function" then
        side.getBrightness = function() return PluginSandbox.coreCall(target.getBrightness, target) end
    end
    side.onChange = function(_, cb)
        return target:onChange(function(v, old)
            -- a target hidden later passes nothing to the plugin
            if link.dead or refusedNow(pluginId, link, false) or replaced(pluginId, link, target) then return end
            cb(v, old)
        end)
    end
    return side
end

local function unbindLink(link)
    if link.unbind then
        pcall(link.unbind)
        link.unbind = nil
    end
end

local function skip(pluginId, link, why)
    link.state, link.reason = "skipped", why
    log("warn", "%s: %s -> %s skipped: %s", pluginId, link.object, link.target, why)
end

-- How a home value reads in the log line of a revert
local function shown(link, v)
    if link.preset == "onoff" then
        if v == 1 or v == true then return "on" end
        if v == 0 or v == false then return "off" end
    end
    return tostring(v)
end

-- The home object's type against the field's objectTypes, matched as the wizard's picker does
local function wrongType(link, obj)
    if #link.objectTypes == 0 then return nil end
    local h = handleOf(link.target, obj)
    local own, kind = tostring(obj._type or ""):lower(), tostring(h and h.type or ""):lower()
    for _, t in ipairs(link.objectTypes) do
        if t == own or t == kind then return nil end
    end
    return "is a " .. tostring(obj._type) .. ", the field takes " .. table.concat(link.objectTypes, ", ")
end

applyLink = function(pluginId, link)
    unbindLink(link)
    local sandbox = PluginSandbox.sandboxes[pluginId]
    local instance = sandbox and not sandbox.dead and sandbox.instance
    if not instance then
        link.state, link.reason = "off", "the plugin is not running"
        return
    end
    local obj = pluginObject(instance, link.object)
    if not obj then
        return skip(pluginId, link, "the plugin has no control or sensor " .. link.object)
    end
    local toPlugin = link.direction == "to-plugin"
    if toPlugin and obj._type ~= "control" then
        return skip(pluginId, link, link.object .. " is a sensor; to-plugin needs a control")
    end
    -- the object linked now, so refresh sees when another one takes its path
    local target = resolve(link.target)
    link.seen, link.home = true, target
    local why = PluginBindings.refusal(link.target, not toPlugin) or wrongType(link, target)
    if why then return skip(pluginId, link, why) end
    local home = homeSide(pluginId, link, target)
    local map, unmap = PluginBindings.converters(link.preset, link.invert)
    local ok, unbind
    if toPlugin then
        ok, unbind = pcall(bind, home, obj, { oneWay = true, map = unmap })
    elseif obj._type == "sensor" then
        ok, unbind = pcall(bind, obj, home, { oneWay = true, map = map })
    else
        -- the device's state wins at start; a command it does not take puts the home object back
        local function reverted(why, v)
            log("warn", "%s %s %s, %s back to %s", pluginId, link.object, why, link.target, shown(link, v))
        end
        ok, unbind = pcall(bind, home, obj, { initial = obj, map = unmap, unmap = map, revert = reverted })
    end
    if not ok then return skip(pluginId, link, tostring(unbind)) end
    link.unbind, link.state, link.reason = unbind, "on", nil
    log("info", "%s: %s %s %s", pluginId, link.object, toPlugin and "<-" or (obj._type == "sensor" and "->" or "<->"), link.target)
end

local PRESET_OK = { [""] = true, onoff = true, percent = true, fraction = true }

-- Only the fields Go sent, as strings
local function clean(l)
    if type(l) ~= "table" or type(l.object) ~= "string" or type(l.target) ~= "string" then return nil end
    local types = {}
    for _, t in ipairs(type(l.objectTypes) == "table" and l.objectTypes or {}) do
        if type(t) == "string" then types[#types + 1] = t:lower() end
    end
    local preset = type(l.preset) == "string" and l.preset or ""
    local direction = type(l.direction) == "string" and l.direction or ""
    if not PRESET_OK[preset] or (direction ~= "" and direction ~= "to-plugin") then return nil end
    return {
        object = l.object, target = l.target, preset = preset, direction = direction,
        field = tostring(l.field or ""), row = tonumber(l.row) or 0, state = "waiting",
        invert = l.invert == true, objectTypes = types,
    }
end

--- The plugin's links, replacing those it had (the loader, after onInit). Applied at once when
-- the house is loaded, else by start.
-- @param pluginId string The plugin's id
-- @param links table List of {field, row, object, target, preset, direction}
function PluginBindings:set(pluginId, links)
    self:remove(pluginId)
    local list = {}
    for _, l in ipairs(links or {}) do
        local link = clean(l)
        if link then list[#list + 1] = link end
    end
    if #list == 0 then return end
    self._links[pluginId] = list
    if self.ready then
        for _, link in ipairs(list) do applyLink(pluginId, link) end
    end
end

--- The house is loaded (modules, om.lua, expose): waiting links are applied.
function PluginBindings:start()
    self.ready = true
    for pluginId, list in pairs(self._links) do
        for _, link in ipairs(list) do
            if not link.unbind then applyLink(pluginId, link) end
        end
    end
    if not self._timer and EventBus then
        self._timer = EventBus:getShared():setInterval(function() PluginBindings:refresh() end, self.REFRESH_MS)
    end
end

--- Another home object at a link's path (an import, exposeRegistry, a module reloaded): the
-- link follows it both ways. Runs every REFRESH_MS and after exposeRegistry.
function PluginBindings:refresh()
    if not self.ready then return end
    for pluginId, list in pairs(self._links) do
        for _, link in ipairs(list) do
            local now = link.seen and not link.dead and resolve(link.target)
            if now and now ~= link.home then
                log("info", "%s: %s -> %s: the object was replaced, linked again", pluginId, link.object, link.target)
                applyLink(pluginId, link)
            end
        end
    end
end

--- The plugin stops (turned off, suspended, uninstalled, reloaded): its links go, nothing
-- is written after.
-- @param pluginId string The plugin's id
function PluginBindings:remove(pluginId)
    local list = self._links[pluginId]
    if not list then return end
    for _, link in ipairs(list) do
        link.dead = true
        unbindLink(link)
    end
    self._links[pluginId] = nil
end

--- A plugin made a control or sensor: links waiting for it are applied.
-- @param pluginId string The plugin's id
-- @param objectId string The control's or sensor's id
function PluginBindings:objectAdded(pluginId, objectId)
    if not self.ready then return end
    for _, link in ipairs(self._links[pluginId] or {}) do
        if link.object == objectId and not link.dead then applyLink(pluginId, link) end
    end
end

--- What a save of the wizard would link: the reason a target is refused, by index (1-based).
-- @param links table List as for set
-- @return string JSON object {index: reason}
function PluginBindings:check(links)
    local bad = {}
    for i, l in ipairs(links or {}) do
        local link = clean(l)
        if link then
            local why = PluginBindings.refusal(link.target, link.direction ~= "to-plugin")
            if why then bad[tostring(i)] = why end
        end
    end
    if next(bad) == nil then return "{}" end
    return JSON:encode(bad)
end

--- Home objects a link may name, for the wizard's picker: path, name, type, the expose
-- type, and why one cannot be written to or followed.
-- @return string JSON list
function PluginBindings:targets()
    local out, seen = {}, {}
    local function add(path)
        if seen[path] or type(path) ~= "string" then return end
        seen[path] = true
        local obj = resolve(path)
        if not obj or not Bind.accessors(obj) or type(obj.onChange) ~= "function" then return end
        local h = handleOf(path, obj)
        local hidden = PluginBindings.refusal(path, false)
        out[#out + 1] = {
            path = path, name = nameOf(path) or path, type = tostring(obj._type or ""),
            kind = h and h.type or "", readonly = PluginBindings.refusal(path, true) or "",
            hidden = hidden or "",
        }
    end
    for path in pairs(_registry or {}) do add(path) end
    for path in pairs(ExposedObjects and ExposedObjects._objects or {}) do add(path) end
    table.sort(out, function(x, y) return x.path < y.path end)
    if #out == 0 then return "[]" end
    return JSON:encode(out)
end

--- The links of installed plugins as the panel shows them: the target's name and the state
-- (on, skipped, waiting, off) with its reason, in the order given.
-- @param byPlugin table {pluginId: list of links}
-- @return string JSON {pluginId: [{name, state, reason}]}
function PluginBindings:describe(byPlugin)
    local out = {}
    for pluginId, links in pairs(byPlugin or {}) do
        local applied = self._links[pluginId] or {}
        local list = {}
        for i, l in ipairs(links) do
            local link = clean(l) or {}
            local entry = { name = nameOf(link.target) or "", state = "off", reason = "" }
            for _, a in ipairs(applied) do
                if a.object == link.object and a.target == link.target and a.direction == link.direction then
                    entry.state, entry.reason = a.state, a.reason or ""
                end
            end
            list[i] = entry
        end
        if #list > 0 then out[pluginId] = list end
    end
    if next(out) == nil then return "{}" end
    return JSON:encode(out)
end

return PluginBindings
