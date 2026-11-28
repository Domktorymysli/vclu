--- RemoteFeatures - the user features picked on the Grenton page (#281), kept as objects
-- CLU<serial>.<name> (RemoteFeature). RemoteSubscription subscribes them with the CLU's
-- objects: a user feature is an entry "name" in clientRegister, as Object Manager sends it.
-- @module RemoteFeatures

RemoteFeatures = {}

RemoteFeatures.list = {}     -- configured features {clu, name, type}, in order
RemoteFeatures.objects = {}  -- path -> RemoteFeature made here

local function warn(fmt, ...) Logger:getShared():warn("[Features] " .. fmt, ...) end

local function validEntry(f)
    return type(f) == "table" and type(f.clu) == "string" and f.clu:match("^CLU%d+$")
        and type(f.name) == "string" and f.name:match("^[%a_][%w_]*$") and #f.name <= 64
        and RemoteFeature.TYPES[f.type] ~= nil
end

local function remoteCLU(id)
    local clu = rawget(_G, id)
    if type(clu) == "table" and getmetatable(clu) == CLU_REMOTE then return clu end
    return nil
end

--- Takes the configured features; makes and removes their objects. Sync's on/off and
-- the subscriptions are RemoteSubscription's.
-- @param features table Array of {clu, name, type}
function RemoteFeatures.configure(features)
    local list, seen = {}, {}
    for _, f in ipairs(features or {}) do
        local path = validEntry(f) and f.clu .. "." .. f.name
        if path and not seen[path] then
            seen[path] = true
            list[#list + 1] = { clu = f.clu, name = f.name, type = f.type }
        elseif not path then
            warn("skipped a feature that is not CLU<serial> and a Lua name: %s.%s",
                tostring(type(f) == "table" and f.clu), tostring(type(f) == "table" and f.name))
        end
    end
    RemoteFeatures.list = list
    RemoteFeatures.attach()
end

local function drop(path, obj)
    if obj.unexpose then pcall(obj.unexpose, obj) end
    if _registry and _registry[path] == obj then _registry[path] = nil end
    if _nameIndex and _nameIndex[obj._name] == path then _nameIndex[obj._name] = nil end
    RemoteFeatures.objects[path] = nil
end

--- Makes the objects of configured features whose CLU is loaded and removes the others.
-- Runs on configure and after the proxy files load (the CLUs come from them).
function RemoteFeatures.attach()
    if not _registry then return end
    local wanted = {}
    for _, f in ipairs(RemoteFeatures.list) do wanted[f.clu .. "." .. f.name] = f end
    for path, obj in pairs(RemoteFeatures.objects) do
        local f = wanted[path]
        if not f or RemoteFeature.TYPES[f.type] ~= obj._type or remoteCLU(f.clu) ~= obj._clu then
            drop(path, obj)
        end
    end
    local added = false
    for _, f in ipairs(RemoteFeatures.list) do
        local path = f.clu .. "." .. f.name
        local clu = remoteCLU(f.clu)
        if clu and not RemoteFeatures.objects[path] then
            if _registry[path] ~= nil then
                warn("%s is an object of the project already; the feature is left out", path)
            else
                local obj = RemoteFeature:new(clu, f.name, f.type)
                -- the name index stays with an object of the project of the same name
                local prev = _nameIndex[f.name]
                registerObject(path, obj)
                if prev then _nameIndex[f.name] = prev end
                RemoteFeatures.objects[path] = obj
                added = true
            end
        end
    end
    -- after the load exposeRegistry has run: give a feature added now its handle
    if added and ExposedObjects and ExposedObjects._registryOptions then
        ExposedObjects:accessChanged()
    end
end

--- The features with their values, for the Grenton page.
-- @return string JSON array of {path, clu, name, type, value, state}: state ok, waiting
-- (no report yet), missing (the CLU reported nil: it has no such feature), no_clu
function RemoteFeatures.status()
    local out = {}
    for _, f in ipairs(RemoteFeatures.list) do
        local path = f.clu .. "." .. f.name
        local obj = RemoteFeatures.objects[path]
        local state = "waiting"
        if not obj then
            state = "no_clu"
        elseif obj._missing then
            state = "missing"
        elseif obj._lastState ~= nil then
            state = "ok"
        end
        local value = nil
        if obj and not obj._missing then value = obj._lastState end
        out[#out + 1] = { path = path, clu = f.clu, name = f.name, type = f.type, value = value, state = state }
    end
    return JSON.encode(out)
end

return RemoteFeatures
