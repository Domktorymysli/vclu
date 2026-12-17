--- MCP (Model Context Protocol) safe Lua API
-- Provides validated functions for MCP DeviceProvider to call from Go.
-- All functions are called via LuaEngine.Call() — no string interpolation.
-- @module MCP

local MCP = {}

-- A handle bots may see: exposed, and not only for vclu cloud (the Access page's cloud column
-- does not open a device to bots)
local function visible(h)
    return h ~= nil and h:isExposed() and not h._cloudOnly
end

-- Raw or internal methods a bot does not call (vclu_device_set writes the value)
local INTERNAL = { new = true, get = true, set = true, execute = true, call = true,
    updateState = true, emit = true, onEvent = true }

local function isPublic(name)
    return type(name) == "string" and not name:match("^_") and not INTERNAL[name]
end

-- The methods vclu_devices lists: the declared ones (_allowedMethods) first, then the
-- object's and its class's other public functions
local function methodsOf(obj)
    local methods, seen = {}, {}
    if type(obj) ~= "table" then return methods end
    local function add(k, v)
        if type(v) == "function" and isPublic(k) and not seen[k] then
            seen[k] = true
            table.insert(methods, k)
        end
    end
    if type(obj._allowedMethods) == "table" then
        for _, k in ipairs(obj._allowedMethods) do add(k, obj[k]) end
    end
    for k, v in pairs(obj) do add(k, v) end
    local mt = getmetatable(obj)
    if mt and type(mt.__index) == "table" then
        for k, v in pairs(mt.__index) do add(k, v) end
    end
    return methods
end

-- Whether a bot may call method on obj: any public function it has (its own or by its
-- class chain), never the raw or internal ones
local function callable(obj, method)
    return isPublic(method) and type(obj[method]) == "function"
end

-- When the object's CLU last reported its value (epoch s), nil for an object on no CLU
local function lastSeen(h)
    local o = h.object
    return type(o) == "table" and rawget(o, "_lastSeen") or nil
end

-- Automations name methods the same way
MCP._methodsOf = methodsOf
MCP._callable = callable

--- List all exposed devices, optionally filtered.
-- @param filterJson string|nil JSON filter object or legacy type string
-- @return string JSON array of devices
function MCP.list_devices(filterJson)
    if not ExposedObjects then
        return "[]"
    end

    -- Parse filter: either JSON object or legacy plain type string
    local filter = {}
    if filterJson and filterJson ~= "" then
        if filterJson:sub(1, 1) == "{" then
            filter = JSON:decode(filterJson) or {}
        else
            -- Legacy: plain string = type filter
            filter.type = filterJson
        end
    end

    local results = {}
    for path, handle in pairs(ExposedObjects:list()) do
        if visible(handle) then
            local include = true

            -- Filter by type
            if filter.type and filter.type ~= "" and handle.type ~= filter.type then
                include = false
            end

            -- Filter by area
            if include and filter.area and filter.area ~= "" then
                if not handle.options.area or handle.options.area ~= filter.area then
                    include = false
                end
            end

            -- Filter by group
            if include and filter.group and filter.group ~= "" then
                if not handle.options.group or handle.options.group ~= filter.group then
                    include = false
                end
            end

            -- Filter by tag (any match)
            if include and filter.tag and filter.tag ~= "" then
                local found = false
                if handle.options.tags then
                    for _, t in ipairs(handle.options.tags) do
                        if t == filter.tag then found = true; break end
                    end
                end
                if not found then include = false end
            end

            -- Filter by text (search in name, description, path)
            if include and filter.text and filter.text ~= "" then
                local needle = filter.text:lower()
                local haystack = (path .. " " .. (handle.options.name or "") .. " " .. (handle.options.description or "")):lower()
                if not haystack:find(needle, 1, true) then
                    include = false
                end
            end

            if include then
                local methods = methodsOf(handle.object)

                local entry = {
                    path = path,
                    type = handle.type,
                    name = handle.options.name or path,
                    state = handle:getValue(),
                    readonly = handle.options.readonly or false,
                    methods = methods,
                    lastChanged = handle:getLastChanged(),
                    available = handle:isAvailable(),
                    last_seen = lastSeen(handle),
                }
                -- Include metadata if present
                if handle.options.area then entry.area = handle.options.area end
                if handle.options.group then entry.group = handle.options.group end
                if handle.options.tags then entry.tags = handle.options.tags end
                if handle.options.description then entry.description = handle.options.description end
                table.insert(results, entry)
            end
        end
    end

    return JSON:encode(results)
end

--- Objects imported from Object Manager that nothing exposes (ExposedObjects:notExposed).
-- @return string JSON array of { path, class, type, name }
function MCP.list_not_exposed()
    local list = ExposedObjects and ExposedObjects:notExposed() or {}
    if #list == 0 then return "[]" end
    return JSON:encode(list)
end

--- Get a single device's state and details.
-- @param path string Device path
-- @return string JSON object with device details, or error
function MCP.get_device(path)
    if not path or path == "" then
        return JSON:encode({ error = "path is required" })
    end

    if not ExposedObjects then
        return JSON:encode({ error = "ExposedObjects not available" })
    end

    local handle = ExposedObjects:get(path)
    if not visible(handle) then
        return JSON:encode({ error = "device not found: " .. path })
    end

    local methods = methodsOf(handle.object)
    local events = {}
    if handle.object then
        -- Check for events
        if handle.object._events then
            for k in pairs(handle.object._events) do
                table.insert(events, k)
            end
        end
    end

    local caps = ExposedObjects:getHandleCapabilities(handle)

    local result = {
        path = path,
        type = handle.type,
        name = handle.options.name or path,
        state = handle:getValue(),
        readonly = handle.options.readonly or false,
        methods = methods,
        events = events,
        caps = caps,
        lastChanged = handle:getLastChanged(),
        available = handle:isAvailable(),
        last_seen = lastSeen(handle),
    }
    -- Include metadata if present
    if handle.options.area then result.area = handle.options.area end
    if handle.options.group then result.group = handle.options.group end
    if handle.options.tags then result.tags = handle.options.tags end
    if handle.options.description then result.description = handle.options.description end
    return JSON:encode(result)
end

--- Set a device value.
-- @param path string Device path
-- @param value any Value to set
-- @return string JSON result
function MCP.set_value(path, value)
    if not path or path == "" then
        return JSON:encode({ ok = false, error = "path is required" })
    end

    if not ExposedObjects then
        return JSON:encode({ ok = false, error = "ExposedObjects not available" })
    end

    local handle = ExposedObjects:get(path)
    if not visible(handle) then
        return JSON:encode({ ok = false, error = "device not found: " .. path })
    end

    if handle.options.readonly then
        return JSON:encode({ ok = false, error = "device is readonly: " .. path })
    end

    local ok = handle:setValue(value)
    if not ok then
        return JSON:encode({ ok = false, error = "setValue failed for: " .. path })
    end

    -- Read back current state
    local newState = handle:getValue()
    return JSON:encode({ ok = true, new_state = newState })
end

--- Execute a method on a device.
-- @param path string Device path
-- @param method string Method name
-- @param argsJson string|nil JSON-encoded array of arguments
-- @return string JSON result
function MCP.execute_method(path, method, argsJson)
    if not path or path == "" then
        return JSON:encode({ ok = false, error = "path is required" })
    end
    if not method or method == "" then
        return JSON:encode({ ok = false, error = "method is required" })
    end

    if not ExposedObjects then
        return JSON:encode({ ok = false, error = "ExposedObjects not available" })
    end

    local handle = ExposedObjects:get(path)
    if not visible(handle) then
        return JSON:encode({ ok = false, error = "device not found: " .. path })
    end

    if handle.options.readonly then
        return JSON:encode({ ok = false, error = "device is readonly: " .. path })
    end

    -- a pulse switch only pulses: its own methods (switchOn) could leave a gate's relay on
    if handle.options.pulse then
        return JSON:encode({ ok = false, error = "device only pulses, use set_value: " .. path })
    end

    local obj = handle.object
    if not obj then
        return JSON:encode({ ok = false, error = "device object is nil" })
    end

    -- Public methods only, never raw get/set/execute
    if type(obj) ~= "table" or not callable(obj, method) then
        return JSON:encode({ ok = false, error = "method not found: " .. tostring(method) })
    end
    local fn = obj[method]

    -- Parse args
    local args = {}
    if argsJson and argsJson ~= "" then
        local decoded = JSON:decode(argsJson)
        if type(decoded) == "table" then
            args = decoded
        end
    end

    -- Call method safely
    local ok, result = pcall(function()
        return fn(obj, unpack(args))
    end)

    if not ok then
        return JSON:encode({ ok = false, error = "method call failed: " .. tostring(result) })
    end

    return JSON:encode({ ok = true, result = result })
end

--- List all exposed scenes.
-- @return string JSON array of scenes
function MCP.list_scenes()
    if not ExposedObjects then
        return "[]"
    end

    local results = {}
    for path, handle in pairs(ExposedObjects:list()) do
        if visible(handle) and handle.type == "scene" then
            table.insert(results, {
                path = path,
                name = handle.options.name or path,
            })
        end
    end

    return JSON:encode(results)
end

--- Execute a scene.
-- @param path string Scene path
-- @return string JSON result
function MCP.execute_scene(path)
    if not path or path == "" then
        return JSON:encode({ ok = false, error = "path is required" })
    end

    if not ExposedObjects then
        return JSON:encode({ ok = false, error = "ExposedObjects not available" })
    end

    local handle = ExposedObjects:get(path)
    if not visible(handle) then
        return JSON:encode({ ok = false, error = "scene not found: " .. path })
    end

    if handle.type ~= "scene" then
        return JSON:encode({ ok = false, error = "not a scene: " .. path })
    end

    local ok = handle:executeScene()
    if not ok then
        return JSON:encode({ ok = false, error = "scene execution failed or in cooldown" })
    end

    return JSON:encode({ ok = true })
end

return MCP
