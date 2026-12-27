--- SandboxObjects - integration objects for the MCP sandbox.
--
-- Production exports descriptors {path, kind, state, config} of objects whose
-- class has describe(); the sandbox rebuilds them through a closed set of
-- factories. Class names and metatables are never taken from the data.
--
-- @module core.SandboxObjects

SandboxObjects = { VERSION = 1 }

local factories = {
    satel_zone = SatelZone.fromDescriptor,
    matter = MatterDevices.fromDescriptor,
}

--- Descriptors of all registry objects that can describe themselves.
-- @return string JSON {version, timezone, objects}
function SandboxObjects.export()
    local list = {}
    for path, obj in pairs(_registry) do
        if type(path) == "string" and type(obj) == "table" and type(obj.describe) == "function" then
            local ok, d = pcall(obj.describe, obj)
            if ok and type(d) == "table" and factories[d.kind] then
                d.path = path
                table.insert(list, d)
            end
        end
    end
    table.sort(list, function(a, b) return a.path < b.path end)
    -- Go encoder escapes everything; an empty Lua table would encode as {}
    local encode = __go_json_encode or JSON.encode
    local objects = "[]"
    if #list > 0 then
        local err
        objects, err = encode(list)
        if not objects then error("SandboxObjects.export: " .. tostring(err)) end
    end
    local tz = datetime and datetime.timezone and datetime.timezone() or ""
    local house = SandboxObjects._house()
    return string.format('{"version":%d,"timezone":%s,"objects":%s,"house":%s}', SandboxObjects.VERSION,
        encode(tz), objects, encode(house))
end

local function sortedKeys(t)
    local list = {}
    for k in pairs(type(t) == "table" and t or {}) do
        if type(k) == "string" then list[#list + 1] = k end
    end
    table.sort(list)
    return list
end

-- a plugin sets its own fields: only a string goes out
local function text(v)
    if type(v) == "string" then return v end
end

-- What a CLU object knows of its CLU: the value and the readings kept aside
-- (thermostat settings, tilt, movement, colour, the last brightness)
SandboxObjects.CLU_FIELDS = { "_lastState", "_point", "_state", "_mode", "_target", "_lastTilt",
    "_movement", "_reported", "_color", "_white", "_lastOn", "_lastKnown" }

local function scalar(v)
    local t = type(v)
    if t == "number" then
        if v ~= v or v == math.huge or v == -math.huge then return nil end -- JSON has no NaN
        return v
    end
    if t == "string" or t == "boolean" then return v end
end

-- a scalar, or a flat array or record of scalars; anything else is not a value
local function plain(v)
    if type(v) ~= "table" then return scalar(v) end
    if getmetatable(v) ~= nil or next(v) == nil then return nil end
    local copy, n, strings = {}, 0, false
    for k, x in pairs(v) do
        if scalar(x) == nil then return nil end
        if type(k) == "string" then strings = true elseif type(k) ~= "number" then return nil end
        n = n + 1
        copy[k] = x
    end
    -- one kind of key, an array without holes: anything else would not encode
    if strings then
        for k in pairs(copy) do if type(k) ~= "string" then return nil end end
    elseif #copy ~= n then
        return nil
    end
    return copy
end

local function isCluObject(obj)
    return type(obj) == "table" and CLU_REMOTE ~= nil and getmetatable(rawget(obj, "_clu")) == CLU_REMOTE
end

--- The last values of the CLU objects, by path: only CLU_FIELDS, never handlers or timers.
-- An object without a value is left out.
function SandboxObjects._cluValues()
    local out = {}
    for path, obj in pairs(_registry) do
        if type(path) == "string" and isCluObject(obj) then
            local fields
            for _, f in ipairs(SandboxObjects.CLU_FIELDS) do
                local v = rawget(obj, f)
                if v ~= nil then v = plain(v) end
                if v ~= nil then
                    fields = fields or {}
                    fields[f] = v
                end
            end
            if fields and not (PluginSandbox and PluginSandbox.ownerOf and PluginSandbox.ownerOf(obj)) then
                out[path] = fields
            end
        end
    end
    return out
end

--- Gives the sandbox's CLU objects the house's last values once the modules loaded, as the
-- first report after a reload does (no OnChange); a field the draft already set is kept.
-- @param values table {path = {field = value}} from _cluValues
-- @return table Paths whose value was set
function SandboxObjects.seedClu(values)
    local seeded = {}
    for path, fields in pairs(type(values) == "table" and values or {}) do
        local obj = type(path) == "string" and rawget(_registry, path)
        if isCluObject(obj) and type(fields) == "table" then
            for _, f in ipairs(SandboxObjects.CLU_FIELDS) do
                local v = plain(fields[f])
                if v ~= nil and rawget(obj, f) == nil then
                    rawset(obj, f, v)
                    -- a reading for those who count them (VirtualThermostat)
                    if f == "_lastState" then
                        obj._rawChanges = (obj._rawChanges or 0) + 1
                        seeded[#seeded + 1] = path
                    end
                end
            end
        end
    end
    return seeded
end

--- What the sandbox needs of the house besides objects: user features, CLUs that do not
-- answer, the CLU objects' last values, the firmware string, the access profiles, the plugins (their public methods, declared dashboards
-- and actions, the paths of their objects; never their config or state) and the calendars
-- (Calendar._export: definitions and saved state, no handlers or notify channels).
function SandboxObjects._house()
    local house = { features = {}, offline = {}, plugins = {}, firmware = _FIRMWARE_VERSION }
    -- one bad object must not cost the sandbox the rest of the house
    local okClu, clu = pcall(SandboxObjects._cluValues)
    if okClu then house.clu = clu end
    if Calendar and Calendar._export then
        -- a broken calendar must not cost the sandbox the other objects
        local ok, list = pcall(Calendar._export)
        if ok then house.calendars = list else house.calendarsError = tostring(list) end
    end
    if AccessControl then
        house.access = { map = AccessControl._access, profiles = AccessControl._profiles,
            assignments = AccessControl._assignments, mqtt = AccessControl.DEFAULT_MQTT }
    end
    for _, f in ipairs(RemoteFeatures and RemoteFeatures.list or {}) do
        house.features[#house.features + 1] = { clu = f.clu, name = f.name, type = f.type }
    end
    for name, v in pairs(_G) do
        if type(name) == "string" and type(v) == "table" and getmetatable(v) == CLU_REMOTE and v._available == false then
            house.offline[#house.offline + 1] = name
        end
    end
    table.sort(house.offline)
    local objects = {}
    for path, obj in pairs(_registry) do
        local owner = type(path) == "string" and type(obj) == "table" and PluginSandbox and PluginSandbox.ownerOf
            and PluginSandbox.ownerOf(obj)
        if owner and owner.id then
            objects[owner.id] = objects[owner.id] or {}
            table.insert(objects[owner.id], path)
        end
    end
    for _, id in ipairs(sortedKeys(Plugin and Plugin.instances)) do
        local inner = Plugin.instances[id]
        local methods = {}
        for _, k in ipairs(sortedKeys(inner)) do
            if type(rawget(inner, k)) == "function" and k:sub(1, 1) ~= "_" then methods[#methods + 1] = k end
        end
        local sb = type(inner._sandbox) == "table" and inner._sandbox or {}
        local paths = objects[id] or {}
        table.sort(paths)
        house.plugins[#house.plugins + 1] = {
            id = id, shortId = text(inner.shortId), namespace = text(inner.namespace), name = text(inner.name),
            version = text(inner.version), api = tonumber(sb.apiVersion), methods = methods,
            dashboards = sortedKeys(sb.declaredDashboards), declaredActions = sortedKeys(sb.declaredActions),
            actions = sortedKeys(sb.actions), objects = paths,
        }
    end
    return house
end

--- Creates and registers objects from descriptors.
-- @param list table Array of {path, kind, state, config}
-- @return table Warnings for descriptors that could not be built
function SandboxObjects.load(list)
    local warnings = {}
    for i, d in ipairs(list or {}) do
        local factory = factories[d.kind]
        if type(d.path) ~= "string" or d.path == "" then
            table.insert(warnings, "fixture " .. i .. ": missing path")
        elseif not factory then
            table.insert(warnings, d.path .. ": unknown kind '" .. tostring(d.kind) .. "'")
        else
            local ok, obj = pcall(factory, d)
            if ok then
                registerObject(d.path, obj)
            else
                table.insert(warnings, d.path .. ": " .. tostring(obj))
            end
        end
    end
    return warnings
end

return SandboxObjects
