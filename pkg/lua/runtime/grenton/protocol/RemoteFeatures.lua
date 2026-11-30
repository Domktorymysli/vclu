--- RemoteFeatures - the user features picked on the Grenton page (#281), kept as objects
-- CLU<serial>.<name> (RemoteFeature). RemoteSubscription subscribes them with the CLU's
-- objects: a user feature is an entry "name" in clientRegister, as Object Manager sends it.
-- @module RemoteFeatures

RemoteFeatures = {}

RemoteFeatures.list = {}     -- configured features {clu, name, type}, in order
RemoteFeatures.objects = {}  -- path -> RemoteFeature made here
RemoteFeatures.declared = {} -- features CLU:bind added, {clu, name, type}; not saved, gone with a reload
RemoteFeatures.rebinds = {}  -- path -> function(newObject): CLU:bind follows an object made again
-- A feature added after the CLUs were subscribed joins them this long (ms) after the last one
RemoteFeatures.RESUBSCRIBE_MS = 3000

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
    local all = {}
    for i, f in ipairs(RemoteFeatures.list) do all[#all + 1] = f end
    for i, f in ipairs(RemoteFeatures.declared) do all[#all + 1] = f end
    local wanted = {}
    for i = #all, 1, -1 do wanted[all[i].clu .. "." .. all[i].name] = all[i] end
    local dropped = {}
    for path, obj in pairs(RemoteFeatures.objects) do
        local f = wanted[path]
        if not f or RemoteFeature.TYPES[f.type] ~= obj._type or remoteCLU(f.clu) ~= obj._clu then
            drop(path, obj)
            dropped[#dropped + 1] = path
        end
    end
    local added = false
    for _, f in ipairs(all) do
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
    for i, path in ipairs(dropped) do
        local fn, obj = RemoteFeatures.rebinds[path], RemoteFeatures.objects[path]
        if fn and obj then
            local ok, err = pcall(fn, obj)
            if not ok then warn("%s: the binding did not move: %s", path, tostring(err)) end
        elseif fn then
            warn("%s is gone; CLU:bind writes no more", path)
        end
    end
    -- after the load exposeRegistry has run: give a feature added now its handle
    if added and ExposedObjects and ExposedObjects._registryOptions then
        ExposedObjects:accessChanged()
    end
end

--- The feature object of a CLU for CLU:bind: the one picked on the Grenton page, else one
-- added for this Lua state (not saved in the config).
-- @param clu CLU_REMOTE The CLU
-- @param name string Feature name, a Lua identifier
-- @param valueType string|nil "number", "string" or "boolean"; nil takes the existing one's
-- @param guess string|nil The type of a new one without valueType (default number)
-- @return RemoteFeature|nil, string|nil, string The object, or nil and why not; its path
function RemoteFeatures.declare(clu, name, valueType, guess)
    local id = tostring(clu.id)
    if not id:match("^CLU") then id = "CLU" .. id end
    if remoteCLU(id) ~= clu then return nil, "the CLU is not the global " .. id end
    local path = id .. "." .. name
    local obj = RemoteFeatures.objects[path]
    if obj and valueType and RemoteFeature.TYPES[valueType] ~= obj._type then
        return nil, path .. " is a " .. obj._valueType .. " feature on the Grenton page"
    end
    if not obj and _registry and _registry[path] ~= nil then return nil, path .. " is an object of the project" end
    -- declared also when picked: unticked on the page, the binding keeps its feature
    local known = false
    for i, f in ipairs(RemoteFeatures.declared) do
        if f.clu == id and f.name == name then known = true end
    end
    if not known then
        local t = valueType or guess or "number"
        if obj then t = obj._valueType end
        RemoteFeatures.declared[#RemoteFeatures.declared + 1] = { clu = id, name = name, type = t }
    end
    if obj then return obj, nil, path end
    RemoteFeatures.attach()
    obj = RemoteFeatures.objects[path]
    if not obj then return nil, "no object for " .. path end
    RemoteFeatures.resubscribeSoon()
    return obj, nil, path
end

--- After the CLUs were subscribed, subscribes again RESUBSCRIBE_MS after the last feature
-- added, so it joins their sessions (one autoSubscribe for a series of binds).
function RemoteFeatures.resubscribeSoon()
    local sub = RemoteSubscription
    if not sub or not sub._lastSync or not sub.config.enabled then return end
    local bus = EventBus:getShared()
    if RemoteFeatures._resubscribe then bus:clearInterval(RemoteFeatures._resubscribe) end
    RemoteFeatures._resubscribe = bus:setTimeout(function()
        RemoteFeatures._resubscribe = nil
        sub.autoSubscribe()
    end, RemoteFeatures.RESUBSCRIBE_MS)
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
