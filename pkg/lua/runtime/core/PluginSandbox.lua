--- Plugin Sandbox for vCLU.
-- Provides isolated execution environment for plugins with automatic resource tracking.
-- @module PluginSandbox

-- Load PluginHelpers
local PluginHelpers = require("PluginHelpers")

PluginSandbox = {}
PluginSandbox.sandboxes = {}  -- pluginId -> sandbox data
PluginSandbox.ioHandles = {}  -- Go handle id -> {call} of a plugin's socket, port or transfer

-- Data for plugins' sockets, ports and transfers (pkg/lua/plugin_io.go): udp (bytes, ip,
-- port), serial (bytes), either (nil, err) once when it fails; tftp (bytes, err) once;
-- tcp ("connect" | "data" | "close", bytes | reason); ws ("open" | "message" | "close",
-- protocol | message | reason, binary | code); mqtt ("connect" | "message" | "close",
-- payload | reason, topic, retain).
function __vclu_plugin_io(id, kind, data, second, port, retain)
    local h = PluginSandbox.ioHandles[id]
    if not h then return end
    if kind == "tcp" or kind == "ws" or kind == "mqtt" then
        if second == "close" then
            PluginSandbox.ioHandles[id] = nil
            h.sandbox.ioHandles[id] = nil
        end
        if h.call then h.call(second, data, port, retain) end
        return
    end
    if kind == "tftp" or data == nil then -- a transfer's answer, or a socket or port that failed
        PluginSandbox.ioHandles[id] = nil
        h.sandbox.ioHandles[id] = nil
    end
    if h.call then
        h.call(data, second, port)
    end
end

-- Nothing a plugin can reach may be a shared mutable table: it gets copies, read-only
-- proxies of objects it did not create, and facades whose methods are bound to the
-- real object. A proxy keeps its source in the metatable, which a plugin cannot read.
local unpackArgs = unpack or table.unpack

local function sourceOf(t)
    local mt = type(t) == "table" and getmetatable(t)
    return type(mt) == "table" and rawget(mt, "__sandboxSource") or nil
end

-- Applies f to every result of a call, keeping trailing nils.
local function mapResults(f, ...)
    local n = select("#", ...)
    if n == 0 then return end
    local out = { ... }
    for i = 1, n do out[i] = f(out[i]) end
    return unpackArgs(out, 1, n)
end

local function shallowCopy(t)
    local c = {}
    for k, v in pairs(t) do c[k] = v end
    return c
end

-- A library as a plugin gets it: its functions and constants, no table of the real one
-- (string.__index is the string library itself)
local function libCopy(t)
    local c = {}
    for k, v in pairs(t) do
        if type(v) ~= "table" then c[k] = v end
    end
    return c
end

-- The string library as a plugin gets it: each call's time is the plugin's, also a pattern
-- that backtracks for seconds in one Go call (as ("").find is for everyone)
local function timedLib(t)
    local c = libCopy(t)
    if type(__go_plugin_timed) == "function" then
        for k, f in pairs(c) do
            if type(f) == "function" then c[k] = __go_plugin_timed(f) end
        end
    end
    return c
end

-- Taken at load: a module's own global bit or a wrapped Crypto does not reach plugins
local CRYPTO, BIT = libCopy(Crypto), libCopy(bit)
-- lib/telnet: pure functions over the connection a plugin gives it
local TELNET = require("lib/telnet")

-- Methods a plugin may call on an object it did not create: reads only.
local READ_DENY = {
    getShared = true, getInstance = true, getInstanceIds = true, getConfig = true,
    getKey = true, getOutbox = true, getRequestLog = true,
}
local function isReadMethod(name)
    if type(name) ~= "string" or READ_DENY[name] then return false end
    return name == "get" or name:match("^get%u") ~= nil or name:match("^is%u") ~= nil
        or name:match("^has%u") ~= nil
end

local function isPluginInstance(obj)
    return type(obj) == "table" and rawget(obj, "_isPlugin") == true and getmetatable(obj) == Plugin
end

local readOnlyProxy

-- A plugin's instance proxy -> its real instance: another plugin gets the facade of it
local instanceOf = setmetatable({}, { __mode = "k" })
-- What a module holds of a plugin (a handle, the instance's facade) -> { obj, inner }
local handleInfo = setmetatable({}, { __mode = "k" })
local handleOf = setmetatable({}, { __mode = "k" })     -- plugin object -> the module's handle of it
-- a plugin's object the core met (exposed, read by another plugin) -> its plugin
local objectOwner = setmetatable({}, { __mode = "k" })
local toModule, toPlugin, moduleHandle

local function ownerOf(obj)
    local h = handleOf[obj]
    if h then return handleInfo[h].inner end
    return objectOwner[obj]
end

--- The plugin an object belongs to (exposed or read by the core), nil for a home object.
function PluginSandbox.ownerOf(obj)
    return ownerOf(obj)
end

-- Another plugin as a plugin sees it: its sensors and controls, read-only. Not its
-- config, KV store or sandbox.
local function pluginFacade(obj, owner)
    return {
        id = obj.id, shortId = obj.shortId, namespace = obj.namespace,
        name = obj.name, version = obj.version,
        get = function(_, id)
            local s = obj:get(id)
            if type(s) == "table" and not objectOwner[s] then objectOwner[s] = obj end
            return readOnlyProxy(s, owner)
        end,
        listSensorsAndControls = function() return obj:listSensorsAndControls() end,
    }
end

-- A function of an object the plugin did not create never leaves raw (through a proxy it
-- is a method, refused unless a read)
local function keptFunction()
    error("Read-only: a function of an object the plugin did not create cannot be taken out of it", 2)
end

-- Results of a read as the plugin gets them: tables proxied for the same owner
local function ownedResults(owner, ...)
    local n = select("#", ...)
    if n == 0 then return end
    local out = { ... }
    for i = 1, n do
        if type(out[i]) == "function" then out[i] = keptFunction else out[i] = readOnlyProxy(out[i], owner) end
    end
    return unpackArgs(out, 1, n)
end

-- A read method of a proxy. A request to a CLU under it is owner's (false: not known): Go finds
-- this function on the stack and reads owner (__go_clu_caller, PluginSandbox.checkCluRequest)
local function readMethod(proxy, obj, key, val, owner)
    return function(self, ...)
        if self ~= proxy then
            error("Read-only: call " .. tostring(key) .. " as a method of its object", 2)
        end
        for i = 1, select("#", ...) do
            local t = type((select(i, ...)))
            if t ~= "number" and t ~= "string" and t ~= "boolean" and t ~= "nil" then
                error("Read-only: " .. tostring(key) .. " takes numbers, strings and booleans from a plugin", 2)
            end
        end
        return ownedResults(owner, val(obj, ...))
    end
end
if type(__go_proxy_read_method) == "function" then
    __go_proxy_read_method(readMethod(nil, nil, nil, nil, false))
end

-- Read-only proxy for external registry objects: fields read, tables proxied in turn,
-- read methods called on the real object, every other method refused. owner: the plugin
-- it was handed to, when known.
readOnlyProxy = function(obj, owner)
    if type(obj) ~= "table" then return obj end
    owner = owner or false
    if instanceOf[obj] then return pluginFacade(instanceOf[obj], owner) end
    local held = handleInfo[obj]
    if held then
        if held.obj == held.inner then return pluginFacade(held.inner, owner) end
        obj = held.obj -- a module's handle of a plugin's object: read-only here
    end
    local src = sourceOf(obj)
    if src then
        local mt = getmetatable(obj)
        -- another plugin's proxy reads as the plugin that reached it
        if rawget(mt, "__sandboxReadOnly") and rawget(mt, "__sandboxOwner") == owner then return obj end
        obj = src -- a facade with methods of another plugin's object: read-only here
    end
    if isPluginInstance(obj) then return pluginFacade(obj, owner) end
    local proxy
    local methods = {}
    proxy = setmetatable({}, {
        __sandboxSource = obj,
        __sandboxReadOnly = true,
        __sandboxOwner = owner,
        __index = function(_, key)
            -- an object's _fields are its own state, not for another plugin
            if type(key) == "string" and key:sub(1, 1) == "_" then return nil end
            local val = obj[sourceOf(key) or key]
            if type(val) == "function" then
                local m = methods[key]
                if m then return m end
                if isReadMethod(key) then
                    m = readMethod(proxy, obj, key, val, owner)
                else
                    m = function()
                        error("Read-only: a plugin cannot call " .. tostring(key)
                            .. " on an object it did not create (only get, getX, isX, hasX)", 2)
                    end
                end
                methods[key] = m
                return m
            end
            return readOnlyProxy(val, owner)
        end,
        __newindex = function()
            error("Read-only: plugins cannot modify external registry objects", 2)
        end,
        __len = function() return #obj end,
    })
    return proxy
end

-- A shared runtime object (Logger, JSON, an expose handle) whose methods a plugin may
-- call but whose fields it may not replace. deny: method name -> function that refuses;
-- owner: the plugin it was handed to.
local function boundFacade(obj, deny, owner)
    local facade
    local methods = {}
    local function out(r)
        if r == obj then return facade end
        if type(r) == "table" and getmetatable(r) ~= nil then return readOnlyProxy(r, owner) end
        return r
    end
    facade = setmetatable({}, {
        __sandboxSource = obj,
        __index = function(_, key)
            if deny and deny[key] then return deny[key] end
            -- its _fields are the core's (what the user set on a handle, a poller's timers)
            if type(key) == "string" and key:sub(1, 1) == "_" then return nil end
            local val = obj[key]
            if type(val) == "function" then
                local m = methods[key]
                if not m then
                    m = function(self, ...)
                        if self ~= facade then
                            error("call " .. tostring(key) .. " as a method of its object", 2)
                        end
                        return mapResults(out, val(obj, ...))
                    end
                    methods[key] = m
                end
                return m
            end
            return readOnlyProxy(val, owner)
        end,
        __newindex = function()
            error("Read-only: plugins cannot modify a shared object", 2)
        end,
    })
    return facade
end

-- Only the named functions of a shared object, bound to it: no fields, no constructors
local function boundFunctions(obj, names)
    local t = {}
    local fns = {}
    for _, name in ipairs(names) do
        local f = obj[name]
        if type(f) == "function" then
            fns[name] = function(self, ...)
                if self == t then return f(obj, ...) end
                return f(obj, self, ...)
            end
        end
    end
    return setmetatable(t, {
        __index = fns,
        __newindex = function()
            error("Read-only: plugins cannot modify a shared object", 2)
        end,
    })
end

-- The values of the plugin's secrets become *** in what it logs; shorter than 4 characters
-- they would mask ordinary words
-- a short secret (a PIN) masked where it stands alone, not inside a longer word or number
local function maskShort(v, secret)
    local out, from = {}, 1
    while true do
        local i, j = v:find(secret, from, true)
        if not i then break end
        local before, after = v:sub(i - 1, i - 1), v:sub(j + 1, j + 1)
        if before:match("%w") or after:match("%w") then
            out[#out + 1] = v:sub(from, j)
        else
            out[#out + 1] = v:sub(from, i - 1) .. "***"
        end
        from = j + 1
    end
    out[#out + 1] = v:sub(from)
    return table.concat(out)
end

local function maskSecrets(sandbox, v)
    if type(v) ~= "string" or not sandbox.secrets then return v end
    for _, secret in pairs(sandbox.secrets) do
        if type(secret) == "string" and #secret >= 4 then
            v = v:gsub(secret:gsub("[%^%$%(%)%%%.%[%]%*%+%-%?]", "%%%0"), "***")
        elseif type(secret) == "string" and secret ~= "" then
            v = maskShort(v, secret)
        end
    end
    return v
end

local function maskedLogger(sandbox)
    local out = {}
    for _, level in ipairs({ "debug", "info", "warn", "error" }) do
        -- formatted first: a secret among the arguments of "%s" is masked too
        out[level] = function(_, msg, ...)
            return Logger[level](Logger, maskSecrets(sandbox, Logger:format(msg, ...)))
        end
    end
    return out
end

local function topicLevels(topic)
    local levels = {}
    for level in (topic .. "/"):gmatch("([^/]*)/") do levels[#levels + 1] = level end
    return levels
end

-- filterCovers: every topic the requested filter matches, the allowed one matches too
-- (shelly/# covers shelly/+/status and shelly itself; + does not cover #)
local function filterCovers(allowed, requested)
    local a, r = topicLevels(allowed), topicLevels(requested)
    for i = 1, #a do
        if a[i] == "#" then return true end
        local level = r[i]
        if level == nil or level == "#" then return false end
        if a[i] ~= "+" and a[i] ~= level then return false end
    end
    return #r == #a
end

-- topicAllowed: the topic (or filter) is covered by one of the allowed filters
local function topicAllowed(allowed, topic)
    if type(topic) ~= "string" or topic == "" then return false end
    for _, f in ipairs(allowed) do
        if type(f) == "string" and filterCovers(f, topic) then return true end
    end
    return false
end

-- The callback the shared MQTT client calls for topic, nil when none
local function mqttHolder(topic)
    local subs = MQTT and MQTT._subscriptions
    if type(subs) ~= "table" or type(topic) ~= "string" then return nil end
    local full = MQTT._applyPrefix and MQTT:_applyPrefix(topic) or topic
    return subs[full] and subs[full].callback
end

local function ownsMqtt(sandbox, callback)
    for _, sub in ipairs(sandbox.mqttSubscriptions) do
        if sub.callback == callback then return true end
    end
    return false
end

-- A shared class (HTTP, MQTT) as plugin API 1 holds it: fns, callable with or without the
-- class as self, nothing else of the real one
local function legacyClass(name, fns)
    local facade
    facade = setmetatable({}, {
        __index = function(_, key)
            local f = fns[key]
            if f then
                return function(self, ...)
                    if self == facade then return f(...) end
                    return f(self, ...)
                end
            end
            error(name .. "." .. tostring(key) .. " is not available in a plugin; use the plugin API (plugin:httpRequest, plugin:mqttSubscribe)", 2)
        end,
        __newindex = function()
            error("Read-only: plugins cannot modify a shared object", 2)
        end,
    })
    return facade
end

-- pairs/ipairs/next over a proxy go through the proxy, never hand out raw values
local originalPairs = pairs
local originalIpairs = ipairs
local originalNext = next

-- A key leaves like a value: a table as a read-only proxy, a function or a _field not at all
local function sandboxNext(t, key)
    local source = sourceOf(t)
    if not source then return originalNext(t, key) end
    local function hidden(k)
        return type(k) == "function" or type(k) == "string" and k:sub(1, 1) == "_"
    end
    local k = originalNext(source, sourceOf(key) or key)
    while hidden(k) do k = originalNext(source, k) end
    if k == nil then return nil end
    return readOnlyProxy(k, rawget(getmetatable(t), "__sandboxOwner")), t[k]
end

local function sandboxPairs(t)
    if sourceOf(t) then return sandboxNext, t, nil end
    return originalPairs(t)
end

local function proxyIpairsStep(t, i)
    i = i + 1
    if sourceOf(t)[i] == nil then return nil end
    return i, t[i]
end

local function sandboxIpairs(t)
    if sourceOf(t) then return proxyIpairsStep, t, 0 end
    return originalIpairs(t)
end

-- What leaves the sandbox for Go (JSON) or a module (an event) must not carry proxies,
-- which look empty there: the sources go instead, copied into the plugin's own tables.
-- JSON of an object the plugin did not create: a copy without its _fields, as the proxy shows it
local function visible(t, seen)
    if seen[t] then return seen[t] end
    local c = {}
    seen[t] = c
    for k, v in originalPairs(t) do
        if type(k) ~= "string" or k:sub(1, 1) ~= "_" then
            c[k] = type(v) == "table" and visible(sourceOf(v) or v, seen) or v
        end
    end
    return c
end

-- vis: a table for JSON, which the plugin can read back (so without the _fields of a proxy
-- or a facade). Always a copy: an event's payload is the plugin's no more once emitted.
-- inner: the emitting plugin, whose functions in a payload cross as a module's boundary functions
local function plain(v, seen, vis, inner)
    if type(v) == "function" and inner then return toModule(v, inner) end
    if type(v) ~= "table" then return v end
    local src = sourceOf(v)
    if src then
        if vis then return visible(src, vis) end
        return src
    end
    seen = seen or {}
    if seen[v] then return seen[v] end
    local copy = {}
    seen[v] = copy
    for k, val in originalPairs(v) do copy[k] = plain(val, seen, vis, inner) end
    return copy
end

-- The plugin's table library: raw functions read through a proxy, and do not write one
local function sandboxTable()
    local t = libCopy(table)
    t.concat = function(list, ...)
        return table.concat(sourceOf(list) or list, ...)
    end
    for _, name in ipairs({ "insert", "remove", "sort" }) do
        local f = table[name]
        t[name] = function(list, ...)
            if sourceOf(list) then
                error("Read-only: table." .. name .. " on an object the plugin did not create", 2)
            end
            return f(list, ...)
        end
    end
    return t
end

local function sandboxUnpack(list, ...)
    local src = sourceOf(list)
    if not src then return unpackArgs(list, ...) end
    return ownedResults(rawget(getmetatable(list), "__sandboxOwner"), unpackArgs(src, ...))
end

-- Plugin class functions that are not instance methods
local PLUGIN_STATIC = { new = true, getPlugin = true, _lookup = true, list = true, allStats = true, initFromConfig = true }
-- Fields of its own instance a plugin may not see (the sandbox, raw handles) or replace
local INSTANCE_HIDDEN = { _sandbox = true, _exposedHandles = true, timers = true, subscriptions = true }
local INSTANCE_PROTECTED = {
    id = true, shortId = true, namespace = true, _sandbox = true, _isPlugin = true, _exposedHandles = true,
    timers = true, subscriptions = true, init = true, cleanup = true, stats = true,
    getExposed = true, -- the user's module sets remote access on what it returns
    dashboard = true, -- in a module it is the access builder of the core (moduleFacade)
    action = true,    -- in a module it grants the plugin's actions to the cloud (moduleFacade)
}
-- Called by the loader and the sandbox on the real instance, not by the plugin
local INSTANCE_CORE_ONLY = { init = true, cleanup = true }

-- The plugin's own instance as the plugin holds it. The real instance (in
-- Plugin.instances, for modules) stays out of its reach: methods are called on it,
-- and its identity cannot be changed to act as another plugin.
-- On API 2 who reaches a plugin's device from the cloud is set by the user's module; what
-- automations may use and how long an output stays on, on every API (both came after API 1)
local function userOnly(names)
    local t = {}
    for _, name in ipairs(names) do
        t[name] = function()
            error("expose:" .. name .. " is the user's to set, not the plugin's: a module calls it on the handle "
                .. "(Plugin.getPlugin(id):getExposed() or its own expose of the plugin's object)", 2)
        end
    end
    return t
end
local HANDLE_USER_ONLY = userOnly({ "remote", "roles", "pin", "confirm", "automations", "maxOn" })
local HANDLE_USER_ONLY_API1 = userOnly({ "automations", "maxOn" })

local function instanceProxy(inner)
    local proxy = {}
    instanceOf[proxy] = inner
    local methods = {}
    local function handleFacade(h)
        local api2 = not inner._sandbox or inner._sandbox.apiVersion >= 2
        return boundFacade(h, api2 and HANDLE_USER_ONLY or HANDLE_USER_ONLY_API1, inner.id)
    end
    local function out(r)
        if r == inner then return proxy end
        if type(r) == "table" and getmetatable(r) ~= nil and not sourceOf(r) then
            return boundFacade(r, nil, inner.id)
        end
        return r
    end
    local overrides = {
        getExposed = function()
            local result = {}
            for i, h in ipairs(Plugin.getExposed(inner)) do result[i] = handleFacade(h) end
            return result
        end,
        -- a path only under the plugin's id, not a CLU's or another plugin's
        expose = function(obj, objType, options)
            local prefix = inner.id .. ":"
            local paths = ExposedObjects and ExposedObjects._objectToPath
            -- a module exposes the plugin's object as its handle
            local existing = paths and (paths[obj] or (handleOf[obj] and paths[handleOf[obj]]))
            if existing and existing:sub(1, #prefix) ~= prefix then
                error("Read-only: " .. existing .. " was exposed by a module; a plugin cannot change it", 2)
            end
            local opts = {}
            for k, v in originalPairs(options or {}) do opts[k] = v end
            if inner._sandbox and inner._sandbox.apiVersion >= 2 and opts.path ~= nil and (type(opts.path) ~= "string" or opts.path:sub(1, #prefix) ~= prefix) then
                opts.path = prefix .. tostring(opts.path)
            end
            local handle = Plugin.expose(inner, obj, objType, opts)
            -- its own object under its path: a module reaches it as a handle (Registry.get)
            if type(obj) == "table" and getmetatable(obj) == nil and not objectOwner[obj] then objectOwner[obj] = inner end
            if type(handle) == "table" then return handleFacade(handle) end
            return handle
        end,
        -- only its own handles, never another module's expose path
        unexpose = function(handleOrPath)
            local wanted = sourceOf(handleOrPath) or handleOrPath
            for _, h in ipairs(inner._exposedHandles or {}) do
                if h == wanted or (type(wanted) == "string" and h:getPath() == wanted) then
                    return Plugin.unexpose(inner, h)
                end
            end
            return false
        end,
    }
    setmetatable(proxy, {
        __index = function(_, key)
            if INSTANCE_HIDDEN[key] then return nil end
            local val = rawget(inner, key)
            if val ~= nil then return val end
            local m = methods[key]
            if m then return m end
            local f = Plugin[key]
            if type(f) ~= "function" then
                if type(f) == "table" then return nil end
                return f
            end
            if PLUGIN_STATIC[key] or INSTANCE_CORE_ONLY[key] then return nil end
            local override = overrides[key]
            m = function(self, ...)
                if self ~= proxy then
                    error("Plugin method " .. key .. " called on another object", 2)
                end
                if inner._sandbox and inner._sandbox.dead then
                    error("plugin " .. tostring(inner.id) .. " is disabled", 2)
                end
                if override then return override(...) end
                return mapResults(out, f(inner, ...))
            end
            methods[key] = m
            return m
        end,
        __newindex = function(_, key, value)
            if INSTANCE_PROTECTED[key] then
                error("Plugin field " .. tostring(key) .. " is read-only", 2)
            end
            -- modules and the core call these on the real instance (create, init, get):
            -- the plugin's code gets its proxy as self
            if type(value) == "function" then
                local f = value
                value = function(s, ...)
                    if s == inner then s = proxy end
                    return f(s, ...)
                end
            end
            inner[key] = value
        end,
    })
    return proxy
end

-- ============================================
-- What a module gets of a plugin (API 2): plain data as copies, objects with functions as
-- handles, its functions called back later. One Lua state per plugin keeps this contract.
-- ============================================

local BOUNDARY_DEPTH = 32
local facadeOf = setmetatable({}, { __mode = "k" })     -- instance -> its facade
local callbackOf = setmetatable({}, { __mode = "k" })   -- instance -> { module function -> plugin side }
local boundaryFnOf = setmetatable({}, { __mode = "k" }) -- instance -> { plugin function -> module side }
-- a plugin object's fields the core reads (a sensor's type, id and name for expose)
local HANDLE_FIELDS = { _type = true, _id = true, _name = true, _isPlugin = true }
local handleSeq = 0

-- A handle of a stopped plugin (disabled, suspended, reloaded) does nothing
local function isStopped(inner)
    local sb = inner._sandbox
    return (sb and sb.dead) or Plugin.instances[inner.id] ~= inner
end
local function stoppedCheck(inner, level)
    if isStopped(inner) then
        error(tostring(inner.id) .. ": stopped", level or 3)
    end
end

-- Module functions a plugin calls run after it, in order. A plugin may have this many
-- waiting: a loop of calls stops at the plugin, not in the modules' time.
local LATER_LIMIT = 10000
local laterQueue, laterArmed, laterPending = {}, false, {}
local function runLater()
    laterArmed = false
    local q = laterQueue
    laterQueue, laterPending = {}, {}
    for i = 1, #q do
        local ok, err = pcall(q[i].fn, unpackArgs(q[i].args, 1, q[i].args.n))
        if not ok and Logger then Logger:warn("[PLUGIN] a module callback given to " .. q[i].from .. ": " .. tostring(err)) end
    end
end
local function later(from, fn, args)
    if type(__go_setTimeout) ~= "function" then -- a state without timers: now
        pcall(fn, unpackArgs(args, 1, args.n))
        return
    end
    local pending = (laterPending[from] or 0) + 1
    if pending > LATER_LIMIT then
        error(tostring(from) .. ": " .. LATER_LIMIT .. " calls to modules are pending; let them run first", 3)
    end
    laterPending[from] = pending
    laterQueue[#laterQueue + 1] = { fn = fn, args = args, from = from }
    if not laterArmed then
        laterArmed = true
        __go_setTimeout(runLater, 0)
    end
end

local function copyTable(v, inner, depth, seen, conv)
    if depth > BOUNDARY_DEPTH then error("data between a module and " .. tostring(inner.id) .. " is nested deeper than " .. BOUNDARY_DEPTH, 0) end
    if seen[v] then error("data between a module and " .. tostring(inner.id) .. " has a cycle", 0) end
    seen[v] = true
    local c = {}
    for k, val in originalPairs(v) do c[conv(k, inner, depth + 1, seen)] = conv(val, inner, depth + 1, seen) end
    seen[v] = nil
    return c
end

-- numbers, strings, booleans and nil cross as they are: no table for the common call
local function allSimple(...)
    for i = 1, select("#", ...) do
        local t = type((select(i, ...)))
        if t == "table" or t == "function" then return false end
    end
    return true
end

local function toPluginArgs(inner, ...)
    if allSimple(...) then return ... end
    local n = select("#", ...)
    local out = { ... }
    for i = 1, n do out[i] = toPlugin(out[i], inner, 0) end
    return unpackArgs(out, 1, n)
end

local function toModuleResults(inner, ...)
    if allSimple(...) then return ... end
    local n = select("#", ...)
    local out = { ... }
    for i = 1, n do out[i] = toModule(out[i], inner, 0) end
    return unpackArgs(out, 1, n)
end

-- A value from a module (or the core, through a handle) as the plugin gets it
toPlugin = function(v, inner, depth, seen)
    local t = type(v)
    if t == "function" then
        local byFn = callbackOf[inner]
        if not byFn then
            byFn = setmetatable({}, { __mode = "k" })
            callbackOf[inner] = byFn
        end
        local cb = byFn[v]
        if not cb then
            local fn = v
            cb = function(...)
                local n = select("#", ...)
                local args = { n = n }
                for i = 1, n do args[i] = toModule((select(i, ...)), inner, 0) end
                later(inner.id, fn, args)
            end
            byFn[v] = cb
        end
        return cb
    end
    if t ~= "table" then return v end
    local held = handleInfo[v]
    if held then
        if held.inner ~= inner then
            error("an object of " .. tostring(held.inner.id) .. " cannot be given to " .. tostring(inner.id)
                .. ": give its path or plain data", 0)
        end
        if held.obj == inner then return (inner._sandbox and inner._sandbox.instanceProxy) or inner end
        return held.obj
    end
    -- a house object (registry, CLU) reaches the plugin read-only: give a path to act on it
    if getmetatable(v) ~= nil then return readOnlyProxy(v, inner.id) end
    return copyTable(v, inner, depth or 0, seen or {}, toPlugin)
end

-- A value from the plugin as a module gets it
toModule = function(v, inner, depth, seen)
    local t = type(v)
    if t == "function" then
        -- per plugin: a library function (math, Telnet) is the same value in every sandbox
        local byFn = boundaryFnOf[inner]
        if not byFn then
            byFn = setmetatable({}, { __mode = "k" })
            boundaryFnOf[inner] = byFn
        end
        local f = byFn[v]
        if not f then
            local fn = v
            f = function(...)
                stoppedCheck(inner)
                return toModuleResults(inner, fn(toPluginArgs(inner, ...)))
            end
            byFn[v] = f
        end
        return f
    end
    if t ~= "table" then return v end
    if handleInfo[v] then return v end
    if v == inner or instanceOf[v] == inner then return PluginSandbox.moduleFacade(inner) end
    local src = sourceOf(v)
    if src then
        -- a house object the plugin read: the module's own; a plugin's object: that plugin's handle
        local owner = ownerOf(src)
        if owner then return moduleHandle(src, owner) end
        return src
    end
    if getmetatable(v) ~= nil then return moduleHandle(v, inner) end
    for _, val in originalPairs(v) do
        if type(val) == "function" then return moduleHandle(v, inner) end
    end
    return copyTable(v, inner, depth or 0, seen or {}, toModule)
end

-- A plugin's object as a module holds it: its methods, its plain fields as copies, never its
-- _fields; the same object is the same handle
moduleHandle = function(obj, inner)
    local h = handleOf[obj]
    if h then return h end
    handleSeq = handleSeq + 1
    local label = "<" .. tostring(inner.id) .. " handle " .. handleSeq .. ">"
    -- methods found once are a plain lookup; fields are read each time
    local methods = setmetatable({}, {
        __index = function(cache, key)
            local val = obj[key]
            local private = type(key) == "string" and key:sub(1, 1) == "_"
            if type(val) == "function" then
                if private and key ~= "_notify" then return nil end
                local m = function(self, ...)
                    stoppedCheck(inner)
                    local fn = obj[key]
                    if self == h then return toModuleResults(inner, fn(obj, toPluginArgs(inner, ...))) end
                    return toModuleResults(inner, fn(toPluginArgs(inner, self, ...)))
                end
                rawset(cache, key, m)
                return m
            end
            if HANDLE_FIELDS[key] then return val end
            if private then return nil end
            -- a field of a stopped plugin's object reads as nil: the core looks at fields
            -- (getBrightness, CLICK_KINDS) of every exposed object, and one stopped plugin must
            -- not fail the registry's list; calling its methods still raises
            if isStopped(inner) then return nil end
            return toModule(val, inner)
        end,
    })
    h = setmetatable({}, {
        __index = methods,
        -- what a module (or the core: history, its path) sets stays on the handle, never in the
        -- plugin's object; only the core's note of a sensor's reported value goes through
        __newindex = function(t, key, value)
            if key == "_notified" then
                obj._notified = value
                return
            end
            rawset(t, key, value)
        end,
        __tostring = function() return label end,
    })
    handleOf[obj] = h
    handleInfo[h] = { obj = obj, inner = inner }
    return h
end

-- The plugin as Plugin.getPlugin gives it to a module: its own methods, the core's a module
-- may call, its name and version; no other field (config, sandbox, store, timers, its state)
local FACADE_FIELDS = { id = true, shortId = true, namespace = true, name = true, version = true,
    description = true, _isPlugin = true }
-- the core's methods: "raw" results are the core's (expose handles), "handle" go through toModule
local FACADE_CORE = { get = "handle", on = "handle", getExposed = "raw",
    listSensorsAndControls = "raw", stats = "raw" }

-- A plugin's own code never grants a dashboard or an action: no frame on the stack runs in a
-- plugin's environment (every frame, so pcall or a callback in between hides none); level is the
-- caller's, what names what is granted
local function refuseFromPlugin(level, where, what)
    local envs = {}
    for _, sb in pairs(PluginSandbox.sandboxes or {}) do
        if sb.environment then envs[sb.environment] = true end
    end
    for i = 2, 200 do
        local ok, env = pcall(getfenv, i + 1) -- +1: pcall's own frame
        if not ok then break end
        if envs[env] then
            error(where .. ": " .. (what or "who opens a plugin's dashboard")
                .. " is the user's: a module sets it, not a plugin", level + 1)
        end
    end
end

-- Plugin.getPlugin(id):dashboard(id) in a module: the access builder of a declared dashboard
local function moduleDashboard(inner, id)
    refuseFromPlugin(3, "dashboard")
    local declared = inner._sandbox and inner._sandbox.declaredDashboards or {}
    if type(id) ~= "string" or not declared[id] then
        error(tostring(inner.id) .. ":dashboard: the plugin declares no dashboard " .. tostring(id)
            .. ' (plugin.json "dashboards")', 3)
    end
    return Dashboard._accessBuilder(inner.id, id, function(where) refuseFromPlugin(4, where) end)
end

-- Plugin actions the user lets the cloud call (Plugin.getPlugin(id):action(...):remote() in a
-- module): pluginId -> action name or "*" -> { remote = bool, roles = list or nil, pin = PIN or nil }.
-- A local, out of a plugin's reach; a plugin reload keeps it, a Lua reload starts empty.
local actionAccess = {}
local ACTION_WHO = "who calls a plugin's actions from the cloud"
local ACTION_ROLE = "^[a-z0-9][a-z0-9_%-]*$"

-- The grant in effect for one action: its own line wins over "*"
local function actionGrant(pluginId, name)
    local per = actionAccess[pluginId]
    if not per then return nil end
    local g = per[name]
    if g == nil then g = per["*"] end
    return g
end

-- Plugin.getPlugin(id):action(name, ... | "*") in a module: grants those actions to the cloud.
-- Each call applies at once; its state lives in the closure, holding the builder is the grant.
local function moduleAction(inner, ...)
    refuseFromPlugin(3, "action", ACTION_WHO)
    local id = tostring(inner.id)
    local sb = inner._sandbox or {}
    local n = select("#", ...)
    if n == 0 then error(id .. ':action: expects action names or "*"', 3) end
    local names = {}
    for i = 1, n do
        local name = select(i, ...)
        if type(name) ~= "string" then error(id .. ":action: action names are text, got " .. type(name), 3) end
        if name:sub(1, 1) == "-" then
            error(id .. ':action("' .. name .. '"): to keep an action home, use :action("' .. name:sub(2)
                .. '"):remote(false)', 3)
        end
        -- "*" only where plugin.json declares the actions: a new one then waits for the user's permission
        if name == "*" and next(sb.declaredActions or {}) == nil then
            error(id .. ':action("*"): the plugin declares no actions in plugin.json, so "*" would also open '
                .. 'ones a new version adds: name them, :action("add", ...)', 3)
        end
        if name ~= "*" and not ((sb.declaredActions or {})[name] or (sb.actions or {})[name]) then
            local known = {}
            for k in pairs(sb.declaredActions or {}) do known[k] = true end
            for k in pairs(sb.actions or {}) do known[k] = true end
            local list = {}
            for k in pairs(known) do list[#list + 1] = k end
            table.sort(list)
            error(id .. ":action: the plugin has no action " .. name .. " (actions: "
                .. (#list > 0 and table.concat(list, ", ") or "none") .. ")", 3)
        end
        names[#names + 1] = name
    end
    local remote, roles, pin = nil, nil, nil
    local function store()
        actionAccess[inner.id] = actionAccess[inner.id] or {}
        for _, name in ipairs(names) do
            actionAccess[inner.id][name] = { remote = remote == true, roles = roles, pin = pin }
        end
    end
    local b
    local methods = {
        remote = function(self, on)
            if self ~= b then error("call remote as a method: :remote()", 2) end
            refuseFromPlugin(2, "action:remote", ACTION_WHO)
            if on ~= nil and type(on) ~= "boolean" then
                error("action:remote: expects nothing (reachable from the cloud) or false (stays home)", 2)
            end
            remote = on ~= false
            if not remote then roles, pin = nil, nil end
            store()
            return b
        end,
        roles = function(self, ...)
            if self ~= b then error("call roles as a method: :roles(...)", 2) end
            refuseFromPlugin(2, "action:roles", ACTION_WHO)
            if not remote then error("action:roles: call :remote() first", 2) end
            -- a refused list closes the actions: :remote() alone would open them to everyone
            local function refuse(msg)
                remote, roles = false, nil
                store()
                error(msg, 3)
            end
            local list = { ... }
            if #list == 0 then refuse("action:roles: expects at least one role") end
            for _, r in ipairs(list) do
                if type(r) ~= "string" or #r > 32 or not r:match(ACTION_ROLE) then
                    refuse('action:roles: invalid role "' .. tostring(r) .. '" (a-z, 0-9, - and _, as in the cloud)')
                end
            end
            roles = list
            store()
            return b
        end,
        -- the PIN each call from the cloud needs, 4 to 8 digits as on expose:pin; it stays here
        pin = function(self, p)
            if self ~= b then error("call pin as a method: :pin(...)", 2) end
            refuseFromPlugin(2, "action:pin", ACTION_WHO)
            if not remote then error("action:pin: call :remote() first", 2) end
            local s
            if type(p) == "number" and p - p == 0 and p >= 0 and p == math.floor(p) then
                s = string.format("%d", p)
            elseif type(p) == "string" then
                s = p
            end
            -- a refused PIN closes the actions: :remote() alone would open them without one
            if not s or #s < 4 or #s > 8 or not s:match("^%d+$") then
                remote, roles, pin = false, nil, nil
                store()
                -- 0420 as a number is 420
                if type(p) == "number" and s and #s < 4 then
                    error('action:pin: the PIN is 4 to 8 digits; one starting with 0 goes as text, :pin("0420")', 2)
                end
                error("action:pin: the PIN is 4 to 8 digits", 2)
            end
            pin = s
            store()
            return b
        end,
    }
    b = setmetatable({}, {
        __index = methods,
        __newindex = function() error("action: the grant is set with :remote(), :roles() and :pin(), nothing else", 2) end,
        __metatable = false,
        __tostring = function() return "<actions of " .. id .. ">" end,
    })
    return b
end

function PluginSandbox.moduleFacade(inner)
    local f = facadeOf[inner]
    if f then return f end
    local function asMethod(key, self)
        if self ~= f then error("call " .. tostring(key) .. " as a method: plugin:" .. tostring(key) .. "(...)", 3) end
        stoppedCheck(inner, 4)
    end
    -- the core's error as the module's: at the line that called it
    local function coreCall(core, ...)
        local r = { n = select("#", ...), pcall(core, inner, ...) }
        if not r[1] then
            local msg = r[2]
            if type(msg) == "string" then msg = msg:gsub("^[^\n]-%.lua:%d+: ", "", 1) end
            error(msg, 3)
        end
        return unpackArgs(r, 2, table.maxn(r))
    end
    local methods = setmetatable({}, {
        __index = function(cache, key)
            if FACADE_FIELDS[key] then return rawget(inner, key) end
            stoppedCheck(inner)
            local m
            local own = rawget(inner, key)
            local private = type(key) == "string" and key:sub(1, 1) == "_"
            if key == "dashboard" then
                m = function(self, id)
                    asMethod(key, self)
                    return moduleDashboard(inner, id)
                end
            elseif key == "action" then
                m = function(self, ...)
                    asMethod(key, self)
                    return moduleAction(inner, ...)
                end
            elseif type(own) == "function" and not private then
                m = function(self, ...)
                    asMethod(key, self)
                    return toModuleResults(inner, rawget(inner, key)(inner, toPluginArgs(inner, ...)))
                end
            elseif own == nil and FACADE_CORE[key] then
                local how, core = FACADE_CORE[key], Plugin[key]
                m = function(self, ...)
                    asMethod(key, self)
                    if how == "raw" then
                        return mapResults(function(r) if r == inner then return f end return r end, coreCall(core, ...))
                    end
                    return toModuleResults(inner, coreCall(core, toPluginArgs(inner, ...)))
                end
            elseif own ~= nil then
                return nil
            elseif type(Plugin[key]) == "function" then
                m = function()
                    error(tostring(inner.id) .. ":" .. tostring(key) .. " is the plugin's own; a module uses its own "
                        .. "(EventBus:getShared(), its KV, its timers)", 2)
                end
            else
                return nil
            end
            rawset(cache, key, m)
            return m
        end,
    })
    f = setmetatable({}, {
        __index = methods,
        __newindex = function()
            error("Read-only: Plugin.getPlugin(\"" .. tostring(inner.id) .. "\") is the plugin's; a module sets nothing on it", 2)
        end,
        __tostring = function() return "<plugin " .. tostring(inner.id) .. ">" end,
    })
    facadeOf[inner] = f
    handleInfo[f] = { obj = inner, inner = inner }
    return f
end

local function api2(inner)
    local sb = inner._sandbox
    return sb and sb.apiVersion and sb.apiVersion >= 2
end

-- What Plugin.getPlugin and _:get give a module: on API 2 a plugin's facade and, of an
-- object a plugin exposed under its path, its handle; else the object itself
function PluginSandbox.moduleView(v)
    if type(v) ~= "table" then return v end
    if rawget(v, "_isPlugin") then
        if v._sandbox and api2(v) then return PluginSandbox.moduleFacade(v) end
        return v
    end
    local owner = ownerOf(v)
    if owner and api2(owner) then return moduleHandle(v, owner) end
    return v
end

-- The object behind a module's facade or handle (the core's own lookups)
function PluginSandbox.instanceBehind(v)
    local held = handleInfo[v]
    if held then return held.obj end
    return v
end

-- ============================================
-- Apps: a plugin's own dashboards and named actions
-- ============================================

local function pack(...) return { n = select("#", ...), ... } end

-- Widget methods that reach the house by name (areas, covers by path, the house calendar and
-- its schedules, a CLU's event scheduler, metrics): a plugin's dashboard shows only what the plugin gives it; bars only
-- from the plugin's own function (barsOwn). A plugin's scene is a widget type (plugin:widget, #228)
-- the user places on a dashboard of theirs.
local DASH_DENY = { new = true, area = true, floor = true, room = true, covers = true, calendar = true,
    schedule = true, eventScheduler = true, chart = true, scene = true, widget = true }

-- bars(id, label, source, opts) with a metric path reads the house's metrics: a plugin gives a function
local function barsOwn(args)
    local opts = args[4]
    if type(args[3]) ~= "function" or (type(opts) == "table" and opts.compare ~= nil and type(opts.compare) ~= "function") then
        error("dashboard:bars in a plugin takes a function returning its samples, not a metric path: "
            .. "a metric reaches the house's data", 3)
    end
end

-- An error raised in the core names the plugin's call, not the core's file
local function coreError(e)
    return (tostring(e):gsub("^[^\n:]-%.lua:%d+: ", ""))
end

-- Who may open a plugin's dashboard is the user's, granted from a module (Plugin.getPlugin(id):dashboard(id))
local DASH_USER = { pin = true, remote = true, roles = true }
local DASH_PLUGIN_AUTH = { session = true, pin = true }

-- Refuses an id held by a module's dashboard or another plugin's
local function dashboardFree(pluginId, id)
    local d = _dashboards and _dashboards[id]
    if d == nil or d._plugin == pluginId then return end
    local owner = d._plugin and ("plugin " .. d._plugin) or "a module"
    error("plugin:dashboard: dashboard " .. id .. " already exists (" .. owner .. ")", 0)
end

-- The builder as a plugin holds it: the chain API of Dashboard.new, functions it passes run
-- as its callbacks (errors in its log), the raw builder and sections out of its reach.
local function dashboardFacade(sandbox, raw, log)
    local pluginId = sandbox.id
    local facades = {}
    local wrapArg, out

    local function toFacade(v)
        if type(v) ~= "table" then return v end
        if facades[v] then return facades[v] end
        if rawget(v, "_builder") == raw then return out(v) end
        return v
    end

    local function wrapFn(fn)
        local last
        return function(...)
            if sandbox.dead then error("plugin " .. pluginId .. " is disabled", 0) end
            local res = pack(pcall(fn, mapResults(toFacade, ...)))
            if not res[1] then
                local msg = maskSecrets(sandbox, tostring(res[2]))
                if msg ~= last then -- a getter failing on every poll is logged once
                    last = msg
                    log:error("[" .. pluginId .. "] Dashboard " .. raw._id .. " error: " .. msg)
                end
                error(msg, 0)
            end
            last = nil
            return unpackArgs(res, 2, res.n)
        end
    end

    local function holdsFn(v, depth)
        if type(v) == "function" then return true end
        if type(v) ~= "table" or getmetatable(v) ~= nil or depth > 3 then return false end
        for _, x in originalPairs(v) do
            if holdsFn(x, depth + 1) then return true end
        end
        return false
    end

    -- tables holding functions (opts, fns) are copied with them wrapped; data stays the plugin's
    wrapArg = function(v, depth)
        depth = depth or 0
        if type(v) == "function" then return wrapFn(v) end
        if not holdsFn(v, depth) then return v end
        local copy = {}
        for k, x in originalPairs(v) do copy[k] = wrapArg(x, depth + 1) end
        return copy
    end

    local function finish()
        dashboardFree(pluginId, raw._id)
        Dashboard._applyAccess(raw)
        local ok, err = pcall(raw.build, raw)
        if not ok then error(coreError(err), 3) end
        sandbox.dashboards[raw._id] = true
        return facades[raw]
    end

    local function userOnly(name)
        local how = name == "pin" and ':pin("1234")' or name == "roles" and ':remote():roles(...)' or ":remote()"
        error("dashboard:" .. name .. " is the user's to grant, not the plugin's: a module calls "
            .. 'Plugin.getPlugin("' .. pluginId .. '"):dashboard("' .. raw._pluginDash .. '")' .. how, 3)
    end

    -- auth and name are the plugin's defaults; what the user granted stays over them
    local function ownSetting(target, name, v)
        if name == "auth" then
            if not DASH_PLUGIN_AUTH[v] then
                error('dashboard:auth: a plugin sets "session" or "pin"; "public" and the app are the user\'s to grant '
                    .. '(Plugin.getPlugin("' .. pluginId .. '"):dashboard(id):auth(...) in a module)', 3)
            end
            raw._pluginOwn.auth = v
        else
            if type(v) ~= "string" or v == "" then error("dashboard:" .. name .. ": a text", 3) end
            raw._pluginOwn[name] = v
        end
        Dashboard._applyAccess(raw)
        return facades[target]
    end

    local function methodsOf(target)
        local f = {}
        local meta = getmetatable(target)
        for name, fn in originalPairs(type(meta) == "table" and meta or {}) do
            if type(fn) == "function" and type(name) == "string" and name:sub(1, 1) ~= "_" and not DASH_DENY[name] then
                f[name] = function(self, ...)
                    if self ~= facades[target] then
                        error("call " .. name .. " as a method of the dashboard (:" .. name .. ")", 2)
                    end
                    if sandbox.dead then error("plugin " .. pluginId .. " is disabled", 2) end
                    if name == "build" then return finish() end
                    if DASH_USER[name] then userOnly(name) end
                    if name == "auth" or name == "name" or name == "icon" then
                        local r = ownSetting(target, name, ...) -- no tail call: errors count the levels
                        return r
                    end
                    local args = pack(...)
                    if name == "bars" then barsOwn(args) end
                    for i = 1, args.n do args[i] = wrapArg(args[i]) end
                    local res = pack(pcall(fn, target, unpackArgs(args, 1, args.n)))
                    if not res[1] then error(coreError(res[2]), 2) end
                    return mapResults(out, unpackArgs(res, 2, res.n))
                end
            end
        end
        for name in originalPairs(DASH_DENY) do
            if name ~= "new" then
                f[name] = function()
                    if name == "scene" or name == "widget" then
                        error("dashboard:" .. name .. " is not available in a plugin's dashboard yet: a plugin defines a "
                            .. "widget with plugin:widget and the user places it with section:widget", 2)
                    end
                    error("dashboard:" .. name .. " is not available in a plugin's dashboard: it reaches the house's objects", 2)
                end
            end
        end
        return f
    end

    -- the builder and its sections leave as facades; any other table not at all
    out = function(r)
        if type(r) ~= "table" then return r end
        if facades[r] then return facades[r] end
        if r == raw or rawget(r, "_builder") == raw then
            facades[r] = methodsOf(r)
            return facades[r]
        end
        return nil
    end

    return out(raw)
end

local ACTION_TYPES = { string = true, number = true, boolean = true }
local MAX_ACTIONS, MAX_ACTION_STRING = 32, 1000

-- A text for people and agents: a string or {pl = ..., en = ...}
local function actionText(v, where)
    if type(v) == "string" and v ~= "" and #v <= 500 then return v end
    if type(v) == "table" and getmetatable(v) == nil then
        local t = {}
        for k, x in originalPairs(v) do
            if (k ~= "pl" and k ~= "en") or type(x) ~= "string" or x == "" or #x > 500 then t = nil break end
            t[k] = x
        end
        if t and next(t) then return t end
    end
    error("plugin:action: " .. where .. " is a text (up to 500 characters) or {pl = ..., en = ...}", 0)
end

local function actionSpec(name, spec)
    if type(name) ~= "string" or #name > 64 or not name:match("^[a-z][a-z0-9_]*$") then
        error("plugin:action: name " .. tostring(name) .. " is a lower-case letter, then letters, digits and _", 0)
    end
    if type(spec) ~= "table" or getmetatable(spec) ~= nil then
        error("plugin:action(" .. name .. "): spec is a table {description, params}", 0)
    end
    for k in originalPairs(spec) do
        if k ~= "description" and k ~= "params" then
            error("plugin:action(" .. name .. "): unknown spec field " .. tostring(k) .. " (description, params)", 0)
        end
    end
    local out = { description = actionText(spec.description, name .. " description"), params = {} }
    if spec.params ~= nil and (type(spec.params) ~= "table" or getmetatable(spec.params) ~= nil) then
        error("plugin:action(" .. name .. "): params is a table {name = {type, description, required}}", 0)
    end
    local count = 0
    for pname, p in originalPairs(spec.params or {}) do
        local where = name .. " param " .. tostring(pname)
        if type(pname) ~= "string" or #pname > 64 or not pname:match("^[%a][%w_]*$") then
            error("plugin:action: " .. where .. ": a name is a letter, then letters, digits and _", 0)
        end
        if type(p) ~= "table" or not ACTION_TYPES[p.type] then
            error("plugin:action: " .. where .. ": type is \"string\", \"number\" or \"boolean\"", 0)
        end
        for k in originalPairs(p) do
            if k ~= "type" and k ~= "description" and k ~= "required" then
                error("plugin:action: " .. where .. ": unknown field " .. tostring(k) .. " (type, description, required)", 0)
            end
        end
        if p.required ~= nil and type(p.required) ~= "boolean" then
            error("plugin:action: " .. where .. ": required is true or false", 0)
        end
        count = count + 1
        if count > 32 then error("plugin:action(" .. name .. "): at most 32 params", 0) end
        out.params[pname] = {
            type = p.type, required = p.required == true,
            description = p.description ~= nil and actionText(p.description, where .. " description") or nil,
        }
    end
    return out
end

-- An action's answer as plain data JSON can carry; nil and an error when it is not
local function actionResult(sandbox, v, depth, seen)
    local t = type(v)
    if t == "string" then return maskSecrets(sandbox, v) end
    if t == "boolean" or t == "nil" then return v end
    if t == "number" then
        if v - v ~= 0 then return nil, "a number that is not finite" end
        return v
    end
    if t ~= "table" or getmetatable(v) ~= nil then return nil, "a " .. t end
    seen = seen or {}
    if seen[v] or depth > 16 then return nil, "a table nested too deep or in a cycle" end
    seen[v] = true
    local copy = {}
    for k, x in originalPairs(v) do
        if type(k) ~= "string" and type(k) ~= "number" then return nil, "a table with a " .. type(k) .. " key" end
        local c, err = actionResult(sandbox, x, depth + 1, seen)
        if err then return nil, err end
        copy[k] = c
    end
    seen[v] = nil
    return copy
end

--- Create a new sandbox for a plugin
-- @param pluginId string The full plugin ID (e.g., "@vclu/weather")
-- @param permissions table|nil {api, lan, mqtt, modbus, official} from the loader; nil grants none
-- @return table The created sandbox
-- The error of a permission a plugin lacks: allowed by the user on the plugins page when
-- plugin.json asks for it, declared in plugin.json when it does not.
local function missingPermission(sandbox, pluginId, what, key)
    if sandbox.waiting and sandbox.waiting[key] then
        return what .. " is not allowed for " .. pluginId .. ": allow \"" .. key
            .. "\" in the plugin's permissions on the plugins page"
    end
    return what .. " needs \"" .. key .. "\" in the permissions of " .. pluginId .. "'s plugin.json"
end

function PluginSandbox:create(pluginId, permissions)
    -- a plugin started again without a stop: its old timers, sockets and handlers go first
    if self.sandboxes[pluginId] then
        Logger:warn("[SANDBOX] " .. pluginId .. " started again while running; stopping the old one")
        self:cleanup(pluginId)
    end
    -- Pre-compute plugin namespace prefix (e.g., "plugins.vclu.weather")
    local namespace, shortId = pluginId:match("^@([^/]+)/(.+)$")
    local pluginKey = shortId or pluginId
    if namespace then
        pluginKey = namespace .. "." .. pluginKey
    end

    local sandbox = {
        id = pluginId,
        pluginPrefix = "plugins." .. pluginKey,
        timers = {},              -- timerId -> true (for cleanup)
        eventSubscriptions = {},  -- {name, callback} pairs
        mqttSubscriptions = {},   -- {topic, callback, listeners}: one per topic
        registryObjects = {},     -- path -> true (for cleanup)
        dataObjects = {},         -- shortPath -> data (plugin-local state, not in global _registry)
        environment = nil,        -- will be set by buildEnvironment
        instance = nil,           -- the real Plugin instance, set by Plugin:new
        instanceProxy = nil,      -- the instance as the plugin holds it
        pollers = {},             -- created through the API, stopped on cleanup
        ioHandles = {},           -- Go handle id -> true: sockets, ports, transfers
        dashboards = {},          -- dashboard id -> true, removed on cleanup
        widgets = {},             -- widget type key -> true (plugin:widget), removed on cleanup
        actions = {},             -- name -> {description, params, confirm, fn}
        dead = false,             -- set by cleanup
    }
    permissions = type(permissions) == "table" and permissions or {}
    -- plugin API version (pkg/plugins/permissions.go): 1 keeps the contract from before
    -- permissions, 2 adds prefixes and drops the HTTP and MQTT globals; the loader always
    -- passes it, any other caller gets the strict one
    sandbox.apiVersion = tonumber(permissions.api) or 2
    -- dashboards in plugin.json: id -> {name}; on API 2 plugin:dashboard builds only these
    sandbox.declaredDashboards = {}
    if type(permissions.dashboards) == "table" then
        for id, d in pairs(permissions.dashboards) do
            if type(id) == "string" and type(d) == "table" and type(d.name) == "string" then
                sandbox.declaredDashboards[id] = { name = d.name }
            end
        end
    end
    -- actions in plugin.json (API 2): name -> {description, params, confirm, allowed}
    sandbox.declaredActions = {}
    if type(permissions.actions) == "table" then
        for name, a in pairs(permissions.actions) do
            if type(name) == "string" and type(a) == "table" then sandbox.declaredActions[name] = a end
        end
    end
    -- permissions plugin.json asks for that the user has not allowed (their errors say where)
    sandbox.waiting = {}
    if type(permissions.waiting) == "table" then
        for _, name in ipairs(permissions.waiting) do sandbox.waiting[tostring(name)] = true end
    end
    sandbox.permissions = {
        lan = permissions.lan == true,
        udp = permissions.udp == true,
        tcp = permissions.tcp == true,
        mqtt = permissions.mqtt == true,
        modbus = permissions.modbus == true,
        clu = permissions.clu == true,
        tftp = permissions.tftp == true,
        serial = permissions.serial == true,
        zwave = permissions.zwave == true,
    }
    -- How the user narrowed them (grants in .vclu.json): lists of hosts and topic filters,
    -- nil allows any, an empty list none
    local limits = type(permissions.limits) == "table" and permissions.limits or {}
    local function list(v) return type(v) == "table" and v or nil end
    sandbox.limits = {
        lanHosts = list(limits.lanHosts),
        udpHosts = list(limits.udpHosts),
        tcpHosts = list(limits.tcpHosts),
        mqttSubscribe = list(limits.mqttSubscribe),
        mqttPublish = list(limits.mqttPublish),
        cluHosts = list(limits.cluHosts),
        cluDiscovery = limits.cluDiscovery == true,
        modbusHosts = list(limits.modbusHosts),
        lanPorts = list(permissions.lanPorts), -- nil: any local port
        tftpHosts = list(limits.tftpHosts),
        serialPorts = list(limits.serialPorts),
        zwaveNetworks = list(limits.zwaveNetworks), -- nil: every network
        -- internet hosts on API 2 (from the loader; any other caller: none), API 1 any
        internetHosts = sandbox.apiVersion >= 2 and (list(limits.internetHosts) or {}) or nil,
    }
    -- Events a plugin emits are "<prefix>:<name>". An official plugin's prefix is its
    -- short id or the id's first word (sun-position: "sun"), any other's its full id,
    -- so it cannot pass for another integration (telegram:command, gpio.*).
    if permissions.official == true and shortId then
        sandbox.eventPrefixes = { shortId .. ":", (shortId:match("^([^-]+)-") or shortId) .. ":" }
    else
        sandbox.eventPrefixes = { pluginId .. ":" }
    end
    -- requests of a plugin carry its id as the HTTP instance (PluginHelpers.httpRequest)
    if type(__go_http_set_lan) == "function" then
        __go_http_set_lan(pluginId, sandbox.permissions.lan, sandbox.limits.lanHosts, sandbox.limits.lanPorts)
    end
    if type(__go_http_set_internet) == "function" then
        __go_http_set_internet(pluginId, sandbox.limits.internetHosts)
    end
    if type(__go_pluginio_grant) == "function" then
        -- the ports of plugin.json's permissions: udp sends, broadcasts and listens, tcp
        -- connects, lan's WebSockets reach (nil: any local port)
        __go_pluginio_grant(pluginId, sandbox.permissions.clu, sandbox.permissions.tftp,
            sandbox.permissions.serial, sandbox.limits.cluHosts, sandbox.limits.tftpHosts,
            sandbox.limits.serialPorts, sandbox.permissions.udp, sandbox.limits.udpHosts,
            list(permissions.udpBroadcastPorts) or {}, sandbox.permissions.tcp, sandbox.limits.tcpHosts,
            list(permissions.tcpPorts) or {}, sandbox.limits.lanPorts, list(permissions.udpPorts) or {},
            sandbox.limits.cluDiscovery, list(permissions.udpListenPorts) or {})
    end

    -- Build wrapped API with automatic tracking
    sandbox.api = self:buildAPI(sandbox)

    -- Build isolated Lua environment
    sandbox.environment = self:buildEnvironment(sandbox)
    -- its frames are told by this environment: plugin code gets its own time budget
    if type(__go_plugin_budget_register) == "function" then
        __go_plugin_budget_register(pluginId, sandbox.environment)
    end

    self.sandboxes[pluginId] = sandbox
    Logger:info("[SANDBOX] Created sandbox for: " .. pluginId)

    return sandbox
end

--- Build wrapped API functions with automatic resource tracking
-- @param sandbox table The sandbox instance
-- @return table API functions
function PluginSandbox:buildAPI(sandbox)
    local pluginId = sandbox.id
    local api = {}
    local log = maskedLogger(sandbox)
    sandbox.log = log -- PluginHelpers logs a plugin's requests and pollers through it

    -- Wrapped setTimeout with tracking and pcall protection
    api.setTimeout = function(ms, callback)
        if type(__go_setTimeout) ~= "function" then
            Logger:error("[" .. pluginId .. "] setTimeout not available")
            return nil
        end
        local id
        local wrappedCallback = function(...)
            sandbox.timers[id] = nil -- fired: nothing left to clear
            local ok, err = pcall(callback, ...)
            if not ok then
                log:error("[" .. pluginId .. "] Timer error: " .. tostring(err))
            end
        end

        id = __go_setTimeout(wrappedCallback, ms, "plugin " .. pluginId)
        sandbox.timers[id] = true
        return id
    end

    -- Wrapped setInterval with tracking and pcall protection
    api.setInterval = function(ms, callback)
        if type(__go_setInterval) ~= "function" then
            Logger:error("[" .. pluginId .. "] setInterval not available")
            return nil
        end
        local wrappedCallback = function(...)
            local ok, err = pcall(callback, ...)
            if not ok then
                log:error("[" .. pluginId .. "] Interval error: " .. tostring(err))
            end
        end

        local id = __go_setInterval(wrappedCallback, ms, "plugin " .. pluginId)
        sandbox.timers[id] = true
        return id
    end

    -- Wrapped clearTimer: only the plugin's own timers
    api.clearTimer = function(id)
        if not sandbox.timers[id] then return end
        if type(__go_clearTimer) == "function" then
            __go_clearTimer(id)
        end
        sandbox.timers[id] = nil
    end

    -- Wrapped EventBus:on with tracking
    api.on = function(eventName, callback)
        -- modules' listeners get the same payload: the plugin may not change it
        local wrappedCallback = function(...)
            local ok, err = pcall(callback, mapResults(function(v) return readOnlyProxy(v, pluginId) end, ...))
            if not ok then
                log:error("[" .. pluginId .. "] Event '" .. eventName .. "' error: " .. tostring(err))
            end
        end

        local bus = EventBus and EventBus:getShared() or nil
        if bus then
            bus:on(eventName, wrappedCallback)
            table.insert(sandbox.eventSubscriptions, {
                name = eventName,
                callback = wrappedCallback
            })
        end

        return wrappedCallback
    end

    local function checkEventName(eventName)
        if sandbox.apiVersion < 2 then return end
        if type(eventName) == "string" then
            for _, prefix in ipairs(sandbox.eventPrefixes) do
                if eventName:sub(1, #prefix) == prefix then return end
            end
        end
        error("plugin " .. pluginId .. " may emit only events starting with "
            .. sandbox.eventPrefixes[1] .. ", not " .. tostring(eventName), 3)
    end

    api.checkEvent = function(eventName) checkEventName(eventName) end

    -- Wrapped EventBus:emit (no tracking needed, just pcall protection)
    api.emit = function(eventName, ...)
        checkEventName(eventName)
        local bus = EventBus and EventBus:getShared() or nil
        if bus then
            bus:emit(eventName, mapResults(function(v) return plain(v, nil, nil, sandbox.instance) end, ...))
        end
    end

    local function requireMqtt()
        if not sandbox.permissions.mqtt then
            error(missingPermission(sandbox, pluginId, "MQTT", "mqtt"), 2)
        end
    end

    local function requireTopic(allowed, topic, what)
        if allowed and not topicAllowed(allowed, topic) then
            error("MQTT " .. what .. " " .. tostring(topic) .. " is not among the topics allowed in " .. pluginId .. "'s settings", 3)
        end
    end

    -- The plugin's entry for topic: the shared client holds its dispatcher
    local function mqttEntry(topic)
        local held = mqttHolder(topic)
        if not held then return nil end
        for _, sub in ipairs(sandbox.mqttSubscriptions) do
            if sub.callback == held then return sub end
        end
    end

    -- Wrapped MQTT subscribe with tracking: several callbacks per topic, one subscription on
    -- the client; replace (API 1's MQTT:subscribe) drops the topic's other callbacks
    api.mqttSubscribe = function(topic, callback, replace)
        requireMqtt()
        requireTopic(sandbox.limits.mqttSubscribe, topic, "subscription to")
        if not (MQTT and MQTT.subscribe) then return function() return false end end

        -- a module's (or another plugin's) topic is not replaced
        local held = mqttHolder(topic)
        if held and not ownsMqtt(sandbox, held) then
            error("MQTT " .. tostring(topic) .. " is subscribed already by a module or another plugin", 2)
        end
        local entry = mqttEntry(topic)
        if not entry then
            entry = { topic = topic, listeners = {} }
            entry.callback = function(t, payload, qos, retain)
                -- a copy: a callback may unsubscribe itself or another one
                local list = {}
                for i, l in ipairs(entry.listeners) do list[i] = l end
                for _, l in ipairs(list) do
                    if l.active then
                        local ok, err = pcall(l.fn, t, payload, qos, retain)
                        if not ok then
                            log:error("[" .. pluginId .. "] MQTT '" .. topic .. "' error: " .. tostring(err))
                        end
                    end
                end
            end
            MQTT:subscribe(topic, entry.callback)
            table.insert(sandbox.mqttSubscriptions, entry)
        end
        if replace then
            for _, l in ipairs(entry.listeners) do l.active = false end
            entry.listeners = {}
        end
        for _, l in ipairs(entry.listeners) do
            if l.fn == callback then return l.off end
        end

        local listener = { fn = callback, active = true }
        -- the last callback out releases the subscription, if the topic is still the plugin's
        listener.off = function()
            if not listener.active or sandbox.dead then return false end
            listener.active = false
            for i, l in ipairs(entry.listeners) do
                if l == listener then table.remove(entry.listeners, i) break end
            end
            if #entry.listeners > 0 then return true end
            for i, sub in ipairs(sandbox.mqttSubscriptions) do
                if sub == entry then table.remove(sandbox.mqttSubscriptions, i) break end
            end
            if MQTT and MQTT.unsubscribe and mqttHolder(entry.topic) == entry.callback then
                MQTT:unsubscribe(entry.topic)
            end
            return true
        end
        table.insert(entry.listeners, listener)
        return listener.off
    end

    api.mqttConnected = function()
        requireMqtt()
        return MQTT ~= nil and MQTT.isConnected ~= nil and MQTT:isConnected() == true
    end

    -- One callback per plugin, called with true/false when the shared client's state changes;
    -- no call for the state at registration (api.mqttConnected gives it)
    api.onMqttConnection = function(callback)
        requireMqtt()
        sandbox.mqttConnection = callback
        if sandbox.mqttConnectionHooks or not (MQTT and MQTT._on and MQTT.onDisconnect) then return end
        -- in a table: gopher-lua's pcall may detach a changed upvalue
        local state = { up = api.mqttConnected() }
        local function changed(up)
            if sandbox.dead or up == state.up then return end
            state.up = up
            local cb = sandbox.mqttConnection
            if type(cb) ~= "function" then return end
            local ok, err = pcall(cb, up)
            if not ok then
                log:error("[" .. pluginId .. "] MQTT connection callback error: " .. tostring(err))
            end
        end
        -- true once the client has sent its subscriptions again, not at "connect"
        sandbox.mqttConnectionHooks = {
            resubscribed = function() changed(true) end,
            disconnect = function() changed(false) end,
        }
        MQTT:_on("resubscribed", sandbox.mqttConnectionHooks.resubscribed)
        MQTT:onDisconnect(sandbox.mqttConnectionHooks.disconnect)
    end

    -- Wrapped MQTT publish (no tracking needed)
    api.mqttPublish = function(topic, payload, retain, qos)
        requireMqtt()
        requireTopic(sandbox.limits.mqttPublish, topic, "publishing on")
        if MQTT and MQTT.publish then
            local payloadStr = payload
            if type(payload) == "table" then
                payloadStr = JSON:encode(plain(payload, nil, {}))
            end
            MQTT:publish(topic, payloadStr, qos or 0, retain or false)
        end
    end

    -- udp, tcp, clu, tftp and serial: handles live in Go, which checks the grant again
    local function requireIO(name, key)
        if not sandbox.permissions[key] then
            error(missingPermission(sandbox, pluginId, name, key), 3)
        end
    end

    local function ioCallback(what, fn)
        if type(fn) ~= "function" then return nil end
        return function(...)
            local ok, err = pcall(fn, ...)
            if not ok then
                log:error("[" .. pluginId .. "] " .. what .. " error: " .. tostring(err))
            end
        end
    end

    local function track(id)
        local entry = { sandbox = sandbox }
        PluginSandbox.ioHandles[id] = entry
        sandbox.ioHandles[id] = true
        return entry
    end

    local function closeIO(id)
        __go_pluginio_close(id, pluginId)
        PluginSandbox.ioHandles[id] = nil
        sandbox.ioHandles[id] = nil
    end

    -- A UDP socket of the plugin's own, under udp or clu; nil, err when the port cannot be bound
    local function udpSocket(opts, perm)
        local port = type(opts) == "table" and tonumber(opts.port) or 0
        local id, err = __go_pluginio_udp_open(pluginId, port, perm)
        if not id then return nil, err end
        local entry = track(id)
        local socket = {}
        function socket:send(ip, toPort, bytes)
            return __go_pluginio_udp_send(id, pluginId, tostring(ip), tonumber(toPort) or 0, tostring(bytes))
        end
        function socket:broadcast(toPort, bytes)
            return __go_pluginio_udp_send(id, pluginId, "255.255.255.255", tonumber(toPort) or 0, tostring(bytes))
        end
        function socket:onReceive(fn) entry.call = ioCallback("UDP", fn) end
        function socket:close() closeIO(id) end
        return socket
    end

    -- Devices on the local network; broadcast only to the ports in plugin.json's "udp", a port
    -- of its "listen" hears the local network
    api.udpSocket = function(opts)
        requireIO("udp", "udp")
        return udpSocket(opts, "udp")
    end

    -- vclu's own IPv4 networks in the house, for finding devices by id (permission lan)
    api.lanSubnets = function()
        if not sandbox.permissions.lan then
            error(missingPermission(sandbox, pluginId, "plugin:lanSubnets", "lan"), 2)
        end
        return __go_lan_subnets()
    end

    -- A TCP connection to a device; it comes up (or fails) in the callbacks, nil, err when refused
    api.tcpConnect = function(opts)
        requireIO("tcp", "tcp")
        if type(opts) ~= "table" then
            error("plugin:tcpConnect: opts is a table {host = ip, port = n, timeout = seconds}", 2)
        end
        local id, err = __go_pluginio_tcp_open(pluginId, tostring(opts.host), tonumber(opts.port) or 0,
            tonumber(opts.timeout) or 0)
        if not id then return nil, err end
        local on, state = {}, "connecting"
        track(id).call = function(what, data)
            if what == "connect" then
                state = "open"
                if on.connect then on.connect() end
            elseif what == "close" then
                state = "closed"
                if on.close then on.close(data) end
            elseif on.receive then
                on.receive(data)
            end
        end
        local conn = {}
        function conn:send(bytes) return __go_pluginio_tcp_send(id, pluginId, tostring(bytes)) end
        function conn:onConnect(fn) on.connect = ioCallback("TCP", fn) end
        function conn:onReceive(fn) on.receive = ioCallback("TCP", fn) end
        function conn:onClose(fn) on.close = ioCallback("TCP", fn) end
        function conn:isOpen() return state == "open" end
        function conn:close()
            state = "closed"
            closeIO(id)
        end
        return conn
    end

    -- A WebSocket client where the plugin's HTTP may go (permissions.internet, lan); it
    -- opens (or fails) in the callbacks, nil, err when refused
    api.websocket = function(url, opts)
        if type(url) ~= "string" then
            error("plugin:websocket: url is a ws:// or wss:// string", 2)
        end
        if opts ~= nil and type(opts) ~= "table" then
            error("plugin:websocket: opts is a table {headers = {...}, protocols = {...}, timeout = seconds}", 2)
        end
        opts = opts or {}
        local id, err = __go_pluginio_ws_open(pluginId, url, type(opts.headers) == "table" and opts.headers or nil,
            type(opts.protocols) == "table" and opts.protocols or nil, tonumber(opts.timeout) or 0)
        if not id then return nil, err end
        local on, state = {}, "connecting"
        track(id).call = function(what, data, extra)
            if what == "open" then
                state = "open"
                if on.open then on.open(data) end
            elseif what == "close" then
                state = "closed"
                if on.close then on.close(extra, data) end
            elseif on.message then
                on.message(data, extra)
            end
        end
        local ws = {}
        function ws:send(data, sendOpts)
            local binary = type(sendOpts) == "table" and sendOpts.binary == true
            return __go_pluginio_ws_send(id, pluginId, tostring(data), binary)
        end
        function ws:onOpen(fn) on.open = ioCallback("WebSocket", fn) end
        function ws:onMessage(fn) on.message = ioCallback("WebSocket", fn) end
        function ws:onClose(fn) on.close = ioCallback("WebSocket", fn) end
        function ws:isOpen() return state == "open" end
        function ws:close(code, reason)
            local ok, cerr = __go_pluginio_ws_close(id, pluginId, tonumber(code) or 1000, reason and tostring(reason) or "")
            if not ok then return nil, cerr end
            state = "closed"
            PluginSandbox.ioHandles[id] = nil
            sandbox.ioHandles[id] = nil
            return true
        end
        return ws
    end

    -- An MQTT client of a broker on the internet host list (permissions.internet), over TLS
    -- only; it connects (or fails) in the callbacks, nil, err when refused
    api.mqttClient = function(url, opts)
        if type(url) ~= "string" then
            error("plugin:mqttClient: url is an mqtts://host:port string", 2)
        end
        if opts ~= nil and type(opts) ~= "table" then
            error("plugin:mqttClient: opts is a table {clientId = ..., username = ..., password = ..., keepAlive = seconds, timeout = seconds}", 2)
        end
        opts = opts or {}
        local function str(v) return v ~= nil and tostring(v) or nil end
        local id, err = __go_pluginio_mqtt_open(pluginId, url, str(opts.clientId), str(opts.username),
            str(opts.password), tonumber(opts.keepAlive) or 0, tonumber(opts.timeout) or 0)
        if not id then return nil, err end
        local on, state = {}, "connecting"
        track(id).call = function(what, data, topic, retain)
            if what == "connect" then
                state = "open"
                if on.connect then on.connect() end
            elseif what == "close" then
                state = "closed"
                if on.close then on.close(data) end
            elseif on.message then
                on.message(topic, data, retain == true)
            end
        end
        local client = {}
        function client:subscribe(topic, qos)
            return __go_pluginio_mqtt_sub(id, pluginId, tostring(topic), tonumber(qos) or 0, true)
        end
        function client:unsubscribe(topic)
            return __go_pluginio_mqtt_sub(id, pluginId, tostring(topic), 0, false)
        end
        function client:publish(topic, payload, qos, retain)
            if type(payload) == "table" then payload = JSON:encode(plain(payload, nil, {})) end
            return __go_pluginio_mqtt_pub(id, pluginId, tostring(topic), tostring(payload), tonumber(qos) or 0, retain == true)
        end
        function client:onConnect(fn) on.connect = ioCallback("MQTT", fn) end
        function client:onMessage(fn) on.message = ioCallback("MQTT", fn) end
        function client:onClose(fn) on.close = ioCallback("MQTT", fn) end
        function client:isOpen() return state == "open" end
        function client:close()
            state = "closed"
            closeIO(id)
        end
        return client
    end

    -- Frames to CLUs: their port, broadcast for discovery
    api.grentonSocket = function(opts)
        requireIO("clu", "clu")
        return udpSocket(opts, "clu")
    end

    -- The CLU cipher with a key and IV the plugin brings (raw or base64)
    api.grentonCipher = function(key, iv)
        requireIO("clu", "clu")
        key, iv = tostring(key), tostring(iv)
        local _, err = __go_pluginio_cipher(true, key, iv, "")
        if err then error(err, 2) end
        return {
            encrypt = function(_, bytes) return __go_pluginio_cipher(true, key, iv, tostring(bytes)) end,
            decrypt = function(_, bytes) return __go_pluginio_cipher(false, key, iv, tostring(bytes)) end,
        }
    end

    -- A TFTP client: get answers (bytes, err), put (true, err), both in a callback
    api.tftp = function(ip, opts)
        requireIO("tftp", "tftp")
        local port = type(opts) == "table" and tonumber(opts.port) or 69
        local function transfer(name, bytes, done)
            local id, err = __go_pluginio_tftp(pluginId, tostring(ip), port, tostring(name), bytes)
            if not id then
                api.setTimeout(0, function() done(nil, err) end)
                return
            end
            track(id).call = ioCallback("TFTP", done)
        end
        return {
            get = function(_, name, callback)
                transfer(name, nil, function(data, e)
                    if callback then callback(data, e) end
                end)
            end,
            put = function(_, name, bytes, callback)
                transfer(name, tostring(bytes), function(_, e)
                    if callback then callback(e == nil or nil, e) end
                end)
            end,
        }
    end

    -- A serial port assigned to the plugin; returns nil, err when it cannot be opened
    api.serialOpen = function(path, opts)
        requireIO("serial", "serial")
        opts = type(opts) == "table" and opts or {}
        local id, err = __go_pluginio_serial_open(pluginId, tostring(path), tonumber(opts.baud) or 9600,
            tonumber(opts.data) or 8, opts.parity and tostring(opts.parity) or "none", tonumber(opts.stop) or 1)
        if not id then return nil, err end
        local entry = track(id)
        local port = {}
        function port:write(bytes) return __go_pluginio_serial_write(id, pluginId, tostring(bytes)) end
        function port:onData(fn) entry.call = ioCallback("serial", fn) end
        function port:close() closeIO(id) end
        return port
    end

    -- Create a plugin-local data object (stored in sandbox, not in global _registry)
    api.createObject = function(path, data)
        sandbox.dataObjects[path] = data
        Logger:debug("[SANDBOX] Created data object: " .. path)
        return data
    end

    -- Get a data object: sandbox-local first, then global _registry (read-only)
    api.getObject = function(path)
        -- Try sandbox-local data objects first (own namespace — writable)
        if sandbox.dataObjects[path] then
            return sandbox.dataObjects[path]
        end
        -- Try global _registry (external objects — read-only proxy). rawget and the table
        -- check: a name such as "list" is a registry method, not an object.
        local obj = _registry and rawget(_registry, path)
        if type(obj) ~= "table" and _ and _.get then
            -- Try Registry:get (always external scope)
            obj = _:get(path)
        end
        if type(obj) ~= "table" then return nil end
        obj = PluginSandbox.instanceBehind(obj)
        if obj == sandbox.instance then return sandbox.instanceProxy end
        return readOnlyProxy(obj, pluginId)
    end

    -- GET/POST go through httpRequest like every other plugin request: the plugin's own
    -- HTTP instance, with its LAN permission
    local function alive() return not sandbox.dead end

    local function simpleRequest(opts, callback)
        PluginHelpers.httpRequest(pluginId, opts, function(response, err)
            local ok, callErr = pcall(callback, response, err)
            if not ok then
                log:error("[" .. pluginId .. "] HTTP " .. opts.method .. " callback error: " .. tostring(callErr))
            end
        end, alive)
    end

    api.has = function(name)
        if sandbox.apiVersion >= 2 and (name == "httpGet" or name == "httpPost") then return false end
        return PluginHelpers.has(name)
    end

    -- httpGet and httpPost: plugin API 1 only; API 2 has plugin:httpRequest
    if sandbox.apiVersion < 2 then
        api.httpGet = function(url, callback)
            simpleRequest({ method = "GET", url = url }, callback)
        end
        api.httpPost = function(url, data, callback)
            local opts = { method = "POST", url = url }
            if type(data) == "table" then opts.json = data else opts.body = data end
            simpleRequest(opts, callback)
        end
    end

    -- Logging helper
    api.log = function(level, message)
        local namespace, shortId = pluginId:match("^@([^/]+)/(.+)$")
        local prefix = "[" .. (shortId or pluginId):upper() .. "] "

        if level == "error" then
            log:error(prefix .. message)
        elseif level == "warn" then
            log:warn(prefix .. message)
        elseif level == "debug" then
            log:debug(prefix .. message)
        else
            log:info(prefix .. message)
        end
    end

    -- ============================================
    -- NEW API: Helpers from PluginHelpers
    -- ============================================

    -- HTTP request with full options
    api.httpRequest = function(opts, callback)
        PluginHelpers.httpRequest(pluginId, opts, callback, alive)
    end

    -- URL builder
    api.url = function(base, params)
        return PluginHelpers.buildUrl(base, params)
    end

    -- Auth helpers
    api.basicAuth = function(username, password)
        return PluginHelpers.basicAuth(username, password)
    end

    api.bearerAuth = function(token)
        return PluginHelpers.bearerAuth(token)
    end

    -- JSON helpers
    api.decodeJson = function(str)
        return PluginHelpers.decodeJson(str)
    end

    api.encodeJson = function(data)
        return PluginHelpers.encodeJson(plain(data, nil, {}))
    end

    -- Coercion helpers
    api.coerceNumber = function(val, default)
        return PluginHelpers.coerceNumber(val, default)
    end

    api.coerceString = function(val, default)
        return PluginHelpers.coerceString(val, default)
    end

    api.coerceBool = function(val, default)
        return PluginHelpers.coerceBool(val, default)
    end

    -- Poller: its timers are its own, so the sandbox stops it on cleanup
    api.createPoller = function(name, opts)
        local poller = PluginHelpers.createPoller(pluginId, name, opts)
        table.insert(sandbox.pollers, poller)
        local start = poller.start
        poller.start = function(self, ...)
            if sandbox.dead then return self end
            return start(self, ...)
        end
        return boundFacade(poller)
    end

    -- Update a plugin-local data object (stored in sandbox, not in global _registry)
    api.updateObject = function(path, patch)
        local obj = sandbox.dataObjects[path]
        if not obj then
            return false, "updateObject: object '" .. path .. "' does not exist. Use createObject() first."
        end
        for k, v in pairs(patch) do
            obj[k] = v
        end
        obj._lastUpdate = os.time()
        return true, nil
    end

    api.upsertObject = function(path, data)
        local obj = sandbox.dataObjects[path]
        if obj then
            for k, v in pairs(data) do
                obj[k] = v
            end
            obj._lastUpdate = os.time()
        else
            data._lastUpdate = os.time()
            data._created = os.time()
            sandbox.dataObjects[path] = data
            obj = data
        end
        return obj
    end

    -- Event emit with throttling
    api.emitThrottled = function(event, data, opts)
        checkEventName(event)
        local emitFn = function(ev, payload)
            if sandbox.dead then return end
            checkEventName(ev)
            local bus = EventBus and EventBus:getShared() or nil
            if bus then bus:emit(ev, plain(payload, nil, nil, sandbox.instance)) end
        end
        return PluginHelpers.emitThrottled(pluginId, emitFn, event, data, opts)
    end

    -- Log with redaction
    api.logSafe = function(level, msg, fields, redact)
        local namespace, shortId = pluginId:match("^@([^/]+)/(.+)$")
        PluginHelpers.logSafe(log, shortId or pluginId, level, msg, fields, redact)
    end

    -- A dashboard of the plugin's own at /d/<shortId>_<id>, "session" auth unless it sets one
    local dashPrefix = ((pluginId:match("^@[^/]+/(.+)$") or pluginId):gsub("-", "_"))
    api.dashboard = function(id)
        if type(id) ~= "string" or #id > 64 or not id:match("^[a-z0-9_]+$") then
            error("plugin:dashboard: id " .. tostring(id) .. " is lower-case letters, digits and _", 0)
        end
        if not (Dashboard and Dashboard.new) then error("plugin:dashboard: dashboards are not available", 0) end
        local declared = sandbox.declaredDashboards[id]
        if not declared and sandbox.apiVersion >= 2 then
            error("plugin:dashboard: " .. id .. ' is not declared: declare it in plugin.json "dashboards"', 0)
        end
        local realId = dashPrefix .. "_" .. id
        dashboardFree(pluginId, realId)
        local raw = Dashboard.new(realId)
        raw._plugin, raw._pluginDash = pluginId, id
        raw._pluginOwn = { auth = "session", name = declared and declared.name or realId }
        Dashboard._applyAccess(raw)
        return dashboardFacade(sandbox, raw, log)
    end

    -- A named action agents and voice call: fn(params) returns the result, or nil, err. On API 2
    -- plugin.json declares it (description, params, confirm): plugin:action(name, fn)
    api.action = function(name, spec, fn)
        local a
        if sandbox.apiVersion >= 2 or next(sandbox.declaredActions) ~= nil then
            if fn ~= nil or type(spec) ~= "function" then
                error("plugin:action(" .. tostring(name) .. ", fn): on plugin API 2 the action is declared in plugin.json's \"actions\"", 0)
            end
            fn = spec
            local d = type(name) == "string" and sandbox.declaredActions[name]
            if not d then
                error("plugin:action: " .. tostring(name) .. " is not among plugin.json's \"actions\"", 0)
            end
            -- checked by the loader when it read plugin.json
            a = { description = d.description, params = {}, confirm = d.confirm == true, allowed = d.allowed == true }
            for pname, p in pairs(type(d.params) == "table" and d.params or {}) do
                a.params[pname] = { type = p.type, required = p.required == true, ask = p.ask == true or nil, description = p.description }
            end
        else
            a = actionSpec(name, spec)
            a.allowed = true
        end
        if type(fn) ~= "function" then error("plugin:action(" .. name .. "): fn is a function", 0) end
        if not sandbox.actions[name] then
            local n = 0
            for _ in originalPairs(sandbox.actions) do n = n + 1 end
            if n >= MAX_ACTIONS then error("plugin:action: at most " .. MAX_ACTIONS .. " actions per plugin", 0) end
        end
        a.fn = fn
        sandbox.actions[name] = a
    end

    -- A widget type the user places with section:widget("<shortId>.<name>"): its functions run
    -- as the plugin's (errors in its log, masked), an object option reaches it as toPlugin gives it
    api.widget = function(name, spec)
        if not Draw then error("plugin:widget: widgets are not available", 0) end
        local function wrap(fn, what)
            local last
            return function(...)
                if sandbox.dead then error("plugin " .. pluginId .. " is stopped", 0) end
                local res = pack(pcall(fn, ...))
                if not res[1] then
                    local msg = maskSecrets(sandbox, tostring(res[2]))
                    if msg ~= last then -- a values() failing on every poll is logged once
                        last = msg
                        log:error("[" .. pluginId .. "] widget " .. tostring(name) .. " " .. what .. ": " .. msg)
                    end
                    error(msg, 0)
                end
                last = nil
                local r = res[2]
                if type(r) == "string" then return maskSecrets(sandbox, r) end
                if type(r) == "table" and getmetatable(r) == nil then
                    -- a bounded copy: the core's scan of a huge table is not the plugin's time
                    local out, n, cap = {}, 0, 2 * (Draw.MAX_VARIABLES or 500)
                    for k, v in originalPairs(r) do
                        n = n + 1
                        if n > cap then break end
                        out[k] = type(v) == "string" and maskSecrets(sandbox, v) or v
                    end
                    return out
                end
                return r
            end
        end
        -- defined once while the plugin runs: a definition rebuilds every placed tile
        if type(name) == "string" and sandbox.widgets[pluginId .. "." .. name] then
            error("plugin:widget(" .. name .. "): already defined; it is defined once, cleanup clears it", 0)
        end
        local function view(v)
            local inner = sandbox.instance
            if not inner then error("the plugin has no instance (Plugin:new)", 0) end
            return toPlugin(v, inner, 0)
        end
        local key = Draw._registerPlugin(pluginId, name, spec, wrap, view)
        sandbox.widgets[key] = true
        return key
    end

    -- A disabled plugin's code may still be called (a sensor getter, a pending
    -- callback); it starts nothing new
    for name, f in originalPairs(api) do
        api[name] = function(...)
            if sandbox.dead then
                error("plugin " .. pluginId .. " is disabled", 2)
            end
            return f(...)
        end
    end

    return api
end

--- Build isolated Lua environment for the plugin
-- @param sandbox table The sandbox instance
-- @return table The environment table
-- ==========================================================================
-- Z-Wave for a plugin with "zwave" (dev/decisions/0005): ZWave.get on the networks the
-- user allowed; management and raw commands, never the transport, the region or a _ field
-- ==========================================================================

-- Data from the controller (interview, results, frames) as the plugin's own copy
local function zwaveData(v, depth)
    if type(v) ~= "table" then
        if type(v) == "function" then return nil end
        return v
    end
    depth = depth or 0
    if depth > 8 then return nil end
    local out = {}
    for k, x in originalPairs(v) do
        if type(k) ~= "table" then out[k] = zwaveData(x, depth + 1) end
    end
    return out
end

local MAX_ZWAVE_PAYLOAD = 256

local function zwaveFacade(sandbox)
    local pluginId = sandbox.id
    local log = sandbox.log
    sandbox.zwaveHandlers = {}   -- wrapped callbacks -> true, removed from ZWave on cleanup
    sandbox.zwaveRefused = {}    -- network names outside the grant, logged once
    local facades = setmetatable({}, { __mode = "k" })   -- node or endpoint handle -> facade

    -- Methods only, called with ":" while the plugin runs; fields read-only
    local function facade(name, fns, fields)
        local obj = {}
        local methods = {}
        for k, f in originalPairs(fns) do
            methods[k] = function(self, ...)
                if self ~= obj then error(name .. ": call " .. k .. " as a method (with :)", 2) end
                if sandbox.dead then error("plugin " .. pluginId .. " is disabled", 2) end
                return f(self, ...)
            end
        end
        return setmetatable(obj, {
            __index = function(_, key)
                local m = methods[key]
                if m ~= nil then return m end
                return fields and fields[key] or nil
            end,
            __newindex = function() error("Read-only: plugins cannot modify a " .. name, 2) end,
        })
    end

    -- A plugin's callback: runs only while the plugin is alive, its error logged as its own;
    -- once: a call's result (dropped from the tracked set after it ran)
    local function wrap(what, fn, args, once)
        local wrapped
        wrapped = function(...)
            if once then sandbox.zwaveHandlers[wrapped] = nil end
            if sandbox.dead then return end
            local ok, err = pcall(fn, args(...))
            if not ok then log:error("[" .. pluginId .. "] ZWave " .. what .. " error: " .. tostring(err)) end
        end
        sandbox.zwaveHandlers[wrapped] = true
        return wrapped
    end
    local function handler(what, fn, args)
        if type(fn) ~= "function" then error("ZWave: " .. what .. " takes a function", 4) end
        return wrap(what, fn, args, false)
    end
    local function reply(what, fn, args)
        if fn == nil then return nil end
        if type(fn) ~= "function" then error("ZWave: " .. what .. "'s callback must be a function", 4) end
        return wrap(what, fn, args, true)
    end

    local function number(v, what)
        if type(v) ~= "number" then error("ZWave: " .. what .. " must be a number", 4) end
        return v
    end
    local function byte(v, what)
        if type(v) ~= "number" or v < 0 or v > 255 or v % 1 ~= 0 then
            error("ZWave: " .. what .. " must be a byte 0-255", 4)
        end
        return v
    end
    local function bytes(payload)
        if payload == nil then return {} end
        if type(payload) ~= "table" then error("ZWave: payload must be a list of bytes", 4) end
        local n = #payload
        if n > MAX_ZWAVE_PAYLOAD then error("ZWave: payload longer than " .. MAX_ZWAVE_PAYLOAD .. " bytes", 4) end
        local out = {}
        for i = 1, n do
            local b = payload[i]
            if type(b) ~= "number" or b < 0 or b > 255 or b % 1 ~= 0 then
                error("ZWave: payload must be a list of bytes 0-255", 4)
            end
            out[i] = b
        end
        return out
    end

    local function resultArgs(value, err) return zwaveData(value), err end
    local function frameArgs(cc, cmd, payload, ep) return cc, cmd, zwaveData(payload or {}), ep end
    local function noArgs() end

    -- Objects the node already has, read-only as every home object (decision 0004)
    local function objects(node, ep, fns)
        local function get(fn)
            local obj = ZWave._object(node, ep, fn)
            if obj == nil then return nil end
            return readOnlyProxy(obj, pluginId)
        end
        fns.switch = function() return get("switch") end
        fns.dimmer = function() return get("dimmer") end
        fns.sensor = function(_, kind) return get("sensor." .. tostring(kind)) end
        fns.meter = function(_, kind) return get("meter." .. tostring(kind)) end
        fns.notification = function(_, kind) return get("notification." .. tostring(kind)) end
        fns.scene = function(_, n) return get("scene." .. tostring(n)) end
        return fns
    end

    local function endpointFacade(node, h)
        local f = facades[h]
        if f then return f end
        f = facade("Z-Wave endpoint", objects(node, h.ep, {
            send = function(self, cc, cmd, payload, cb)
                h:send(byte(cc, "class"), byte(cmd, "command"), bytes(payload), reply("send", cb, resultArgs))
                return self
            end,
        }), { id = h.ep })
        facades[h] = f
        return f
    end

    local function nodeFacade(node)
        if node == nil then return nil end
        local f = facades[node]
        if f then return f end
        f = facade("Z-Wave node", objects(node, 0, {
            info = function() return zwaveData(node:info()) end,
            setParam = function(self, param, value, size, cb)
                if type(size) == "function" then cb, size = size, nil end
                if size ~= nil then number(size, "size") end
                node:setParam(number(param, "param"), number(value, "value"), size, reply("setParam", cb, resultArgs))
                return self
            end,
            getParam = function(self, param, cb)
                node:getParam(number(param, "param"), reply("getParam", cb, resultArgs))
                return self
            end,
            send = function(self, cc, cmd, payload, cb)
                node:send(byte(cc, "class"), byte(cmd, "command"), bytes(payload), reply("send", cb, resultArgs))
                return self
            end,
            onFrame = function(self, fn)
                node:onFrame(handler("onFrame", fn, frameArgs))
                return self
            end,
            refresh = function(self) node:refresh(); return self end,
            endpoint = function(_, ep) return endpointFacade(node, node:endpoint(ep)) end,
            battery = function() local o = ZWave._object(node, 0, "battery"); return o and readOnlyProxy(o, pluginId) or nil end,
        }), { id = node.id })
        facades[node] = f
        return f
    end

    local function dskArgs(req)
        return facade("Z-Wave DSK request", {
            pin = function(_, pin)
                if type(pin) ~= "string" and type(pin) ~= "number" then error("ZWave: pin must be a string", 2) end
                req:pin(pin)
            end,
            reject = function() req:reject() end,
        }, { dsk = req.dsk, keys = zwaveData(req.keys) })
    end
    local function nodeArgs(node) return nodeFacade(node) end
    local function idArgs(id) return id end

    local nets = {}   -- network name -> {raw, facade}
    local function netFacade(net)
        local held = nets[net.name]
        if held and held.raw == net then return held.facade end
        local f = facade("Z-Wave network", {
            -- only nodes the network knows: a plugin does not add entries to the module's list
            node = function(_, id)
                local n = net._nodes[tonumber(id)]
                if not n or n._excluded then return nil end
                return nodeFacade(n)
            end,
            nodes = function()
                local out = {}
                for i, node in originalIpairs(net:nodes()) do out[i] = nodeFacade(node) end
                return out
            end,
            isConnected = function() return net:isConnected() == true end,
            include = function()
                local inc = net:include()
                return facade("Z-Wave inclusion", {
                    insecure = function(self) inc:insecure(); return self end,
                    longRange = function(self) inc:longRange(); return self end,
                })
            end,
            exclude = function(self) net:exclude(); return self end,
            stop = function(self) net:stop(); return self end,
            removeFailed = function(self, id, cb)
                net:removeFailed(number(id, "node id"), reply("removeFailed", cb, resultArgs))
                return self
            end,
            onDsk = function(self, fn) net:onDsk(handler("onDsk", fn, dskArgs)); return self end,
            onIncluded = function(self, fn) net:onIncluded(handler("onIncluded", fn, nodeArgs)); return self end,
            onExcluded = function(self, fn) net:onExcluded(handler("onExcluded", fn, idArgs)); return self end,
            onInclusion = function(self, fn)
                net:onInclusion(handler("onInclusion", fn, function(state, info) return state, zwaveData(info) end))
                return self
            end,
            onConnected = function(self, fn) net:onConnected(handler("onConnected", fn, noArgs)); return self end,
            onDisconnected = function(self, fn) net:onDisconnected(handler("onDisconnected", fn, noArgs)); return self end,
        }, { name = net.name })
        nets[net.name] = { raw = net, facade = f }
        return f
    end

    local function get(name)
        if sandbox.dead then error("plugin " .. pluginId .. " is disabled", 2) end
        if type(name) ~= "string" then return nil end
        local allowed = sandbox.limits.zwaveNetworks
        if allowed then
            local found = false
            for _, n in originalIpairs(allowed) do
                if n == name then found = true break end
            end
            if not found then
                if not sandbox.zwaveRefused[name] then
                    sandbox.zwaveRefused[name] = true
                    log:warn("[" .. pluginId .. "] ZWave.get(" .. string.format("%q", name)
                        .. "): not among the networks allowed in its settings")
                end
                return nil
            end
        end
        local net = ZWave.get(name)
        if net == nil then return nil end
        return netFacade(net)
    end

    return setmetatable({}, {
        __index = function(_, key)
            if key == "get" then return get end
            error("ZWave." .. tostring(key) .. " is not available in a plugin; ZWave.get(name) gives a network a module opened", 2)
        end,
        __newindex = function() error("Read-only: plugins cannot modify ZWave", 2) end,
    })
end

function PluginSandbox:buildEnvironment(sandbox)
    local api = sandbox.api
    local pluginId = sandbox.id

    -- Safe subset of os library
    local safeOs = {
        time = os.time,
        date = os.date,
        difftime = os.difftime,
        clock = os.clock,
    }

    -- datetime in the house's zone, without setTimezone: the zone is the house's, not a plugin's
    local safeDatetime = {}
    if datetime then
        for _, k in ipairs({ 'parse', 'now', 'fromTimestamp', 'format', 'diff', 'add', 'timezone', 'between' }) do
            safeDatetime[k] = datetime[k]
        end
    end

    -- API 1 globals, only for a plugin allowed lan or mqtt in full: HTTP:new() is a client whose
    -- requests are the plugin's (its policy, not vclu's own ports), MQTT the shared client
    -- through the sandbox (its topics tracked, a module's never taken)
    local limits = sandbox.limits
    local legacyHTTP, legacyMQTT
    if sandbox.apiVersion < 2 then
        if sandbox.permissions.lan and limits.lanHosts == nil and HTTP then
            legacyHTTP = legacyClass("HTTP", {
                new = function()
                    local client = HTTP:new()
                    client._instanceId = pluginId
                    return boundFacade(client, nil, pluginId)
                end,
            })
        end
        if sandbox.permissions.mqtt and limits.mqttSubscribe == nil and limits.mqttPublish == nil and MQTT then
            legacyMQTT = legacyClass("MQTT", {
                subscribe = function(topic, callback) return api.mqttSubscribe(topic, callback, true) end,
                publish = function(topic, payload, qos, retain) return api.mqttPublish(topic, payload, retain, qos) end,
                unsubscribe = function(topic)
                    local held = mqttHolder(topic)
                    if not held or not ownsMqtt(sandbox, held) then return false end
                    for i = #sandbox.mqttSubscriptions, 1, -1 do
                        local sub = sandbox.mqttSubscriptions[i]
                        if sub.callback == held then
                            for _, l in ipairs(sub.listeners) do l.active = false end
                            table.remove(sandbox.mqttSubscriptions, i)
                        end
                    end
                    return MQTT:unsubscribe(topic)
                end,
                isConnected = function() return MQTT:isConnected() end,
                getTopicPrefix = function() return MQTT:getTopicPrefix() end,
            })
        end
    end

    -- Modbus only with the permission; without it a clear error instead of nil
    local modbus
    if sandbox.permissions.modbus and Modbus then
        -- requests stop with the plugin, as its timers do; conversions keep working
        modbus = shallowCopy(Modbus)
        for name, f in originalPairs(Modbus) do
            if type(f) == "function" and (name == "request" or name:match("^read") or name:match("^write")) then
                modbus[name] = function(opts, ...)
                    if sandbox.dead then error("plugin " .. pluginId .. " is disabled", 2) end
                    local host = type(opts) == "table" and opts.host or nil
                    -- a gateway in the house: an IP address or a house name, never looked up outside (API 2)
                    if host ~= nil and sandbox.apiVersion >= 2 and (type(__go_plugin_house_host) ~= "function"
                        or not __go_plugin_house_host(tostring(host))) then
                        error("Modbus to " .. tostring(host) .. ": a gateway in the house by its IP address"
                            .. " or a house name (name.local, name.lan)", 2)
                    end
                    -- the gateways the user narrowed modbus to (grants): an IP address among them
                    local hosts = sandbox.limits.modbusHosts
                    if hosts and type(__go_plugin_hosts_allow) == "function" then
                        if not __go_plugin_hosts_allow(hosts, tostring(host)) then
                            error("Modbus to " .. tostring(host) .. ": not among the hosts allowed in "
                                .. pluginId .. "'s settings", 2)
                        end
                    end
                    return f(opts, ...)
                end
            end
        end
    else
        modbus = setmetatable({}, {
            __index = function()
                error(missingPermission(sandbox, pluginId, "Modbus", "modbus"), 2)
            end,
        })
    end

    -- ZWave the same way: networks a module opened, only with the permission
    local zwave
    if sandbox.permissions.zwave and ZWave then
        zwave = zwaveFacade(sandbox)
    else
        zwave = setmetatable({}, {
            __index = function()
                error(missingPermission(sandbox, pluginId, "ZWave", "zwave"), 2)
            end,
            __newindex = function() error("Read-only: plugins cannot modify ZWave", 2) end,
        })
    end

    -- The plugin's view of the Plugin class: its own instance, other plugins read-only
    local function external(obj)
        if obj == nil then return nil end
        obj = PluginSandbox.instanceBehind(obj)
        if obj == sandbox.instance then return sandbox.instanceProxy end
        return readOnlyProxy(obj, pluginId)
    end
    local classFields = {
        apiVersion = Plugin.apiVersion,
        new = function(_, shortId, metadata)
            if sandbox.instanceProxy then
                Logger:warn("[PLUGIN] " .. pluginId .. " called Plugin:new again; returning its instance")
                return sandbox.instanceProxy
            end
            metadata = metadata or {}
            local instance = setmetatable({}, Plugin)
            instance.id = pluginId  -- Force fullId from sandbox
            instance.shortId = shortId

            -- Parse namespace from fullId
            if pluginId:sub(1, 1) == "@" then
                local slashPos = pluginId:find("/")
                if slashPos then
                    instance.namespace = pluginId:sub(2, slashPos - 1)
                    instance.shortId = pluginId:sub(slashPos + 1)
                end
            end

            instance.name = metadata.name or shortId
            instance.version = metadata.version or "0.0.0"
            instance.description = metadata.description or ""
            instance.config = {}
            instance.timers = {}
            instance.subscriptions = {}
            instance._initCallback = nil
            instance._cleanupCallback = nil
            instance._exposedHandles = {}
            instance._sandbox = sandbox
            instance._isPlugin = true

            sandbox.instance = instance
            sandbox.instanceProxy = instanceProxy(instance)

            -- Store in global Plugin.instances
            Plugin.instances[pluginId] = instance

            -- Register in global _registry so _:get("@vclu/weather") works
            if _registry then
                _registry[pluginId] = instance
            end

            Logger:info("[PLUGIN] Registered: " .. instance.name .. " v" .. instance.version .. " (" .. pluginId .. ")")
            return sandbox.instanceProxy
        end,
        getPlugin = function(id)
            return external(Plugin._lookup(id))
        end,
    }
    local pluginClass = setmetatable({}, {
        __index = function(_, key)
            local v = classFields[key]
            if v ~= nil then return v end
            error("Plugin." .. tostring(key) .. " is not available in a plugin", 2)
        end,
        __newindex = function()
            error("Read-only: plugins cannot modify Plugin", 2)
        end,
    })

    local env = {
        -- Standard Lua functions (safe)
        print = function(...)
            local args = { ... }
            for i = 1, select("#", ...) do args[i] = maskSecrets(sandbox, args[i]) end
            print(unpackArgs(args, 1, select("#", ...)))
        end,
        pairs = sandboxPairs,
        ipairs = sandboxIpairs,
        next = sandboxNext,
        type = type,
        tostring = tostring,
        tonumber = tonumber,
        select = select,
        unpack = sandboxUnpack,
        pcall = pcall,
        xpcall = xpcall,
        error = error,
        assert = assert,

        -- Standard libraries: the plugin's own copies, so a change stays in the plugin
        string = timedLib(string),
        table = sandboxTable(),
        math = libCopy(math),
        Crypto = libCopy(CRYPTO),
        bit = libCopy(BIT),
        Telnet = libCopy(TELNET),
        os = safeOs,
        datetime = safeDatetime,

        -- vCLU API (wrapped with tracking)
        setTimeout = api.setTimeout,
        setInterval = api.setInterval,
        clearTimeout = api.clearTimer,
        clearInterval = api.clearTimer,

        -- Shared objects: methods callable, fields not replaceable. HTTP and MQTT go
        -- through the plugin API (plugin:httpRequest, plugin:mqttSubscribe).
        Logger = boundFunctions(maskedLogger(sandbox), { "debug", "info", "warn", "error" }),
        JSON = boundFunctions({
            encode = function(_, data, ...) return JSON:encode(plain(data, nil, {}), ...) end,
            decode = function(_, ...) return JSON:decode(...) end,
        }, { "encode", "decode" }),
        Modbus = modbus,
        ZWave = zwave,
        -- bindings for plugin:widget's draw; the scene's builder comes as its argument
        Draw = Draw and setmetatable({}, {
            __index = { bind = Draw.bind },
            __newindex = function() error("Read-only: plugins cannot modify Draw", 2) end,
        }) or nil,

        Plugin = pluginClass,
        HTTP = legacyHTTP,
        HttpClient = legacyHTTP,
        MQTT = legacyMQTT,
        EventBus = setmetatable({}, {
            __index = function(_, key)
                if key == "on" then return api.on end
                if key == "emit" then return api.emit end
                return nil
            end,
            __newindex = function()
                error("Read-only: plugins cannot modify EventBus", 2)
            end,
        }),

        -- Plugin-specific variables (set by loader)
        __plugin_id = pluginId,
        __plugin_config = {},
        __plugin_path = "",

        -- BLOCKED - dangerous functions
        -- os.execute, io.*, loadfile, dofile, load, rawset, rawget, debug, getfenv, setfenv,
        -- setmetatable, getmetatable, require; HTTP and MQTT from plugin API 2
    }

    -- Registry access with write protection
    env._ = setmetatable({}, {
        __index = function(_, key)
            if key == "get" then
                return function(_, path) return api.getObject(path) end
            end
            if key == "value" then
                return function(_, path)
                    if type(path) ~= "string" then
                        error("_:value: path must be a string, got " .. type(path), 2)
                    end
                    local obj = api.getObject(path)
                    if type(obj) ~= "table" or type(obj.getValue) ~= "function" then return nil end
                    return obj:getValue()
                end
            end
            -- Other registry methods are not given to plugins: sync changes state, and
            -- byTag/find hand out writable objects.
            if _registry and type(_registry[key]) == "function" then
                return function()
                    error("_:" .. key .. " is not available in a plugin; use _:get or _:value", 2)
                end
            end
            return nil
        end,
        __newindex = function()
            error("Read-only: plugins cannot modify _", 2)
        end,
    })

    -- Read-only access to global _registry (objects proxied, registry functions withheld)
    env._registry = setmetatable({}, {
        __index = function(_, key)
            if not _registry then return nil end
            local obj = rawget(_registry, key)
            if type(obj) == "table" then return external(obj) end
            if type(obj) == "function" then return nil end
            return obj
        end,
        __newindex = function(_, key, value)
            error("Read-only: plugins cannot modify _registry directly. Use createObject/upsertObject instead.")
        end
    })

    -- Metatable to block access to undefined globals
    setmetatable(env, {
        __index = function(_, key)
            -- Allow access to explicitly defined items only
            return nil
        end,
        __newindex = function(t, key, value)
            -- Allow creating local variables in the environment
            rawset(t, key, value)
        end
    })

    return env
end

--- Execute code in a plugin's sandbox
-- @param pluginId string The plugin ID
-- @param code string The Lua code to execute
-- @return any, string Result and error message (if any)
function PluginSandbox:execute(pluginId, code)
    local sandbox = self.sandboxes[pluginId]
    if not sandbox then
        return nil, "Sandbox not found for: " .. pluginId
    end

    -- Compile code (Lua 5.1 uses loadstring, Lua 5.2+ uses load)
    local loadFunc = loadstring or load
    local fn, compileErr = loadFunc(code, pluginId)
    if not fn then
        Logger:error("[SANDBOX] Compilation error in " .. pluginId .. ": " .. tostring(compileErr))
        return nil, "Compilation error: " .. tostring(compileErr)
    end

    -- Set isolated environment (Lua 5.1 uses setfenv, Lua 5.2+ uses load's 4th param)
    if setfenv then
        setfenv(fn, sandbox.environment)
    end

    -- Execute with pcall protection
    local ok, result = pcall(fn)
    if not ok then
        result = maskSecrets(sandbox, tostring(result))
        Logger:error("[SANDBOX] Runtime error in " .. pluginId .. ": " .. result)
        return nil, "Runtime error: " .. result
    end

    return result, nil
end

--- text with the plugin's secrets as *** (an error the core passes on)
function PluginSandbox:mask(pluginId, text)
    local sandbox = self.sandboxes[pluginId]
    return sandbox and maskSecrets(sandbox, text) or text
end

--- fn(...) as the core: a request to a CLU under it is not the plugin's whose code is lower
-- on the stack (a link's write during the plugin's report). Never handed to plugin code.
local function coreCall(fn, ...)
    local v = fn(...)
    return v
end
if type(__go_core_frame) == "function" then __go_core_frame(coreCall) end
PluginSandbox.coreCall = coreCall

--- Called before a request goes to a CLU: plugin code needs clu on API 2; an API 1
-- plugin is warned once. Module code passes.
function PluginSandbox.checkCluRequest()
    if type(__go_clu_caller) ~= "function" then return end
    local viaProxy, id = __go_clu_caller()
    if not id then
        -- a plugin's read through a proxy it got from somewhere else
        if viaProxy then error("a plugin reading a CLU needs the clu permission", 3) end
        return
    end
    local sandbox = PluginSandbox.sandboxes[id]
    if not sandbox or sandbox.permissions.clu then return end
    if sandbox.apiVersion < 2 then
        if not sandbox.warnedCluRequest then
            sandbox.warnedCluRequest = true
            Logger:warn("[SANDBOX] " .. id .. " reads a CLU; on plugin API 2 that needs the clu permission")
        end
        return
    end
    error(id .. ": reading a CLU needs the clu permission", 3)
end

--- Set environment variables for a plugin
-- @param pluginId string The plugin ID
-- @param config table The plugin configuration
-- @param path string The plugin's local path
function PluginSandbox:setConfig(pluginId, config, path)
    local sandbox = self.sandboxes[pluginId]
    if not sandbox then return end

    sandbox.environment.__plugin_config = config or {}
    sandbox.environment.__plugin_path = path or ""
end

--- The secret fields of the plugin's form, read by plugin:secret(name)
function PluginSandbox:setSecrets(pluginId, secrets)
    local sandbox = self.sandboxes[pluginId]
    if sandbox then sandbox.secrets = secrets or {} end
end

-- ============================================
-- Wizard: discover (step 2) and module code (step 3), called by the loader
-- ============================================

PluginSandbox.discovered = {}

local function copyPlain(v, depth)
    if type(v) ~= "table" then return v end
    if (depth or 0) > 8 then return nil end
    local out = {}
    for k, x in originalPairs(v) do out[k] = copyPlain(x, (depth or 0) + 1) end
    return out
end

local function wizardInstance(pluginId, field)
    local sandbox = PluginSandbox.sandboxes[pluginId]
    local instance = sandbox and not sandbox.dead and sandbox.instance
    if not instance then return nil, nil, "the plugin is not running" end
    local fn = rawget(instance, field)
    if type(fn) ~= "function" then return nil, nil, "the plugin has no " .. field:sub(2) end
    return instance, fn
end

--- Starts the plugin's discover; the result waits in PluginSandbox.discovered[reqId]
function PluginSandbox:discover(pluginId, reqId)
    local instance, fn, err = wizardInstance(pluginId, "_discover")
    if not instance then
        self.discovered[reqId] = { err = err }
        return
    end
    local answered = false
    local function done(rows, e)
        if answered then return end
        answered = true
        if e ~= nil or type(rows) ~= "table" then
            self.discovered[reqId] = { err = maskSecrets(PluginSandbox.sandboxes[pluginId] or {}, tostring(e or "discover gave no rows")) }
        else
            self.discovered[reqId] = { rows = copyPlain(rows) }
        end
    end
    local ok, e = pcall(fn, copyPlain(instance.config), done)
    if not ok then done(nil, e) end
end

--- The discover result as JSON once it is there, else nil
function PluginSandbox:takeDiscovered(reqId)
    local r = self.discovered[reqId]
    if not r then return nil end
    self.discovered[reqId] = nil
    return JSON:encode(r)
end

function PluginSandbox:forgetDiscover(reqId)
    self.discovered[reqId] = nil
end

-- ============================================
-- Wizard: sign-in with a QR code or a device code (#288)
-- ============================================

-- one sign-in per plugin: {id, state = "pending"|"done"|"error", show, err, secrets, deadline}
PluginSandbox.logins = {}
PluginSandbox.LOGIN_SECONDS = 300

local function shortText(v, max)
    return type(v) == "string" and v ~= "" and #v <= max
end

-- what show() may put in the panel, as a plain copy; nil, why when it is not that
local function checkShow(s)
    if type(s) ~= "table" then return nil, "show takes a table {qr = text} or {code = ..., url = ...}" end
    local out = {}
    if s.qr ~= nil then
        if not shortText(s.qr, 1024) then return nil, "show: qr is text of 1 to 1024 bytes" end
        out.qr = s.qr
    end
    if s.code ~= nil then
        if not shortText(s.code, 64) then return nil, "show: code is text of 1 to 64 bytes" end
        out.code = s.code
    end
    if s.url ~= nil then
        if not shortText(s.url, 2048) or s.url:sub(1, 8) ~= "https://" then return nil, "show: url is an https:// link" end
        out.url = s.url
    end
    if s.hint ~= nil then
        if not shortText(s.hint, 200) then return nil, "show: hint is text of 1 to 200 bytes" end
        out.hint = s.hint
    end
    if not out.qr and not out.code then return nil, "show needs qr or code" end
    return out
end

-- the secrets done() saves: string fields with plain names
local function checkLoginSecrets(t)
    if type(t) ~= "table" then return nil, "done takes a table of secrets" end
    local out, n = {}, 0
    for k, v in originalPairs(t) do
        if type(k) ~= "string" or not k:match("^[%a_][%w_]*$") or #k > 64 then
            return nil, "secret names are letters, digits and _ (at most 64)"
        end
        if not shortText(v, 8192) then return nil, "secret " .. k .. " is text of 1 to 8192 bytes" end
        n = n + 1
        out[k] = v
    end
    if n == 0 then return nil, "done gave no secrets" end
    if n > 16 then return nil, "done gives at most 16 secrets" end
    return out
end

-- the sign-in's plugin still runs in the sandbox it started in
local function loginAlive(entry, pluginId)
    local sandbox = PluginSandbox.sandboxes[pluginId]
    return sandbox ~= nil and sandbox == entry.sandbox and not sandbox.dead
end

function PluginSandbox:hasLogin(pluginId)
    local sandbox = self.sandboxes[pluginId]
    local instance = sandbox and not sandbox.dead and sandbox.instance
    return instance ~= nil and instance ~= false and type(rawget(instance, "_login")) == "function"
end

--- Starts the plugin's sign-in as reqId; "" when it runs, else why not
function PluginSandbox:loginStart(pluginId, reqId)
    local cur = self.logins[pluginId]
    if cur and cur.state == "pending" and os.time() < cur.deadline and loginAlive(cur, pluginId) then
        return "a sign-in is already running"
    end
    local instance, fn, err = wizardInstance(pluginId, "_login")
    if not instance then return err end
    local logins = self.logins
    local entry = { id = reqId, state = "pending", deadline = os.time() + self.LOGIN_SECONDS,
        sandbox = self.sandboxes[pluginId] }
    logins[pluginId] = entry
    -- after cancel, a timeout or done, the plugin's later calls change nothing
    local function current()
        return logins[pluginId] == entry and entry.state == "pending" and os.time() < entry.deadline
            and loginAlive(entry, pluginId)
    end
    -- both answer whether the sign-in still runs, so the plugin knows when to stop its timers
    local function show(s)
        local v, e = checkShow(s)
        if not v then error(e, 2) end
        if not current() then return false end
        entry.show = v
        return true
    end
    local function done(secrets, e)
        if not current() then return false end
        if e ~= nil or secrets == nil then
            entry.state = "error"
            entry.err = maskSecrets(entry.sandbox, tostring(e or "the sign-in gave no result"))
            return true
        end
        local v, bad = checkLoginSecrets(secrets)
        if not v then
            entry.state, entry.err = "error", bad
            return true
        end
        entry.state, entry.secrets = "done", v
        -- at once, so plugin:secret and the log mask have them before vclu saves them
        local mine = entry.sandbox.secrets or {}
        for k, x in originalPairs(v) do mine[k] = x end
        entry.sandbox.secrets = mine
        return true
    end
    local ok, e = pcall(fn, copyPlain(instance.config), show, done)
    if not ok then done(nil, e) end
    return ""
end

--- The sign-in's state as JSON {state, show, err, secrets}; a finished one is forgotten
function PluginSandbox:loginPoll(pluginId, reqId)
    local entry = self.logins[pluginId]
    if not entry or entry.id ~= reqId then return JSON:encode({ state = "gone" }) end
    if entry.state == "pending" and not loginAlive(entry, pluginId) then
        entry.state, entry.err = "error", "the plugin stopped"
    elseif entry.state == "pending" and os.time() >= entry.deadline then
        entry.state, entry.err = "error", "the sign-in timed out"
    end
    if entry.state ~= "pending" then self.logins[pluginId] = nil end
    return JSON:encode({ state = entry.state, show = entry.show, err = entry.err, secrets = entry.secrets })
end

function PluginSandbox:loginCancel(pluginId, reqId)
    local entry = self.logins[pluginId]
    if entry and entry.id == reqId then
        entry.state = "cancelled"
        self.logins[pluginId] = nil
    end
end

--- The module code the plugin proposes for its saved devices, as JSON {code} or {err}
function PluginSandbox:moduleCode(pluginId)
    local instance, fn, err = wizardInstance(pluginId, "_moduleCode")
    if not instance then return JSON:encode({ err = err }) end
    local cfg = copyPlain(instance.config) or {}
    local ok, code = pcall(fn, cfg, copyPlain(cfg.devices) or {})
    if not ok then return JSON:encode({ err = maskSecrets(PluginSandbox.sandboxes[pluginId] or {}, tostring(code)) }) end
    if type(code) ~= "string" then return JSON:encode({ err = "moduleCode did not return text" }) end
    return JSON:encode({ code = code })
end

--- The actions of running plugins (of one when pluginId is given), as JSON
-- [{plugin, name, description, params}]
function PluginSandbox:listActions(pluginId)
    local ids = {}
    for id, sb in pairs(self.sandboxes) do
        if not sb.dead and (pluginId == nil or pluginId == "" or id == pluginId) then ids[#ids + 1] = id end
    end
    table.sort(ids)
    local out = {}
    for _, id in ipairs(ids) do
        local names = {}
        for name, a in pairs(self.sandboxes[id].actions) do
            if a.allowed then names[#names + 1] = name end -- a declared one the user has not allowed waits
        end
        table.sort(names)
        for _, name in ipairs(names) do
            local a = self.sandboxes[id].actions[name]
            out[#out + 1] = { plugin = id, name = name, description = a.description,
                params = next(a.params) and a.params or nil, confirm = a.confirm or nil }
        end
    end
    return JSON:encode(out)
end

local function actionAnswer(err, code) return JSON:encode({ error = err, code = code }) end

--- Runs a plugin's action with params (a JSON object): JSON {result} or {error, code}, code
-- "not_found", "invalid" (params) or "failed" (the action's own error)
function PluginSandbox:callAction(pluginId, name, paramsJSON, confirmed)
    local sb = self.sandboxes[pluginId]
    local a = sb and not sb.dead and sb.actions[name]
    if not a or not a.allowed then
        return actionAnswer("plugin " .. tostring(pluginId) .. " has no action " .. tostring(name)
            .. (a and " allowed yet: it waits for the user in the plugin's settings" or ""), "not_found")
    end
    if a.confirm and confirmed ~= true then
        return actionAnswer("action " .. name .. " asks for confirmation: ask the user, then call it again confirmed", "confirm")
    end
    local ok, params = pcall(JSON.decode, JSON, paramsJSON or "{}")
    if not ok or (params ~= nil and type(params) ~= "table") then
        return actionAnswer("params are a JSON object", "invalid")
    end
    local given = {}
    for k, v in pairs(params or {}) do
        local p = a.params[k]
        if not p then
            local known = {}
            for n in pairs(a.params) do known[#known + 1] = n end
            table.sort(known)
            return actionAnswer("unknown param " .. tostring(k) .. " (params: "
                .. (#known > 0 and table.concat(known, ", ") or "none") .. ")", "invalid")
        end
        if type(v) ~= p.type or (p.type == "number" and v - v ~= 0) then
            return actionAnswer("param " .. k .. " is a " .. p.type .. ", got " .. type(v), "invalid")
        end
        if p.type == "string" and select(2, v:gsub("[^\128-\191]", "")) > MAX_ACTION_STRING then
            return actionAnswer("param " .. k .. " is longer than " .. MAX_ACTION_STRING .. " characters", "invalid")
        end
        given[k] = v
    end
    for k, p in pairs(a.params) do
        if p.required and given[k] == nil then return actionAnswer("param " .. k .. " is required", "invalid") end
    end
    local res = pack(pcall(a.fn, given))
    local err
    if not res[1] then
        err = maskSecrets(sb, tostring(res[2]))
        Logger:error("[" .. pluginId .. "] Action '" .. name .. "' error: " .. err)
    elseif res[2] == nil and res[3] ~= nil then
        err = maskSecrets(sb, tostring(res[3]))
    end
    if err then return actionAnswer(err, "failed") end
    local result, bad = actionResult(sb, res[2], 0)
    if bad then return actionAnswer("action " .. name .. " returned " .. bad .. " (text, number, true/false or a plain table)", "failed") end
    return '{"result":' .. JSON:encode(result) .. '}' -- nil stays null, not an empty table
end

--- The actions the user lets the cloud call (Plugin.getPlugin(id):action(...):remote()), as JSON
-- [{plugin, name, description, params, confirm, roles}]; no roles: every member of the home
function PluginSandbox:remoteActions()
    local ids = {}
    for id, sb in pairs(self.sandboxes) do
        if not sb.dead and actionAccess[id] then ids[#ids + 1] = id end
    end
    table.sort(ids)
    local out = {}
    for _, id in ipairs(ids) do
        local names = {}
        for name, a in pairs(self.sandboxes[id].actions) do
            local g = actionGrant(id, name)
            if a.allowed and g and g.remote then names[#names + 1] = name end
        end
        table.sort(names)
        for _, name in ipairs(names) do
            local a, g = self.sandboxes[id].actions[name], actionGrant(id, name)
            out[#out + 1] = { plugin = id, name = name, description = a.description,
                params = next(a.params) and a.params or nil, confirm = a.confirm or nil, roles = g.roles,
                pin = g.pin and true or nil }
        end
    end
    if #out == 0 then return "[]" end
    return JSON:encode(out)
end

-- Whether the person's roles (a JSON array from the cloud) reach a grant's roles
local function rolesReach(want, rolesJSON)
    if not want or #want == 0 then return true end
    local ok, have = pcall(JSON.decode, JSON, rolesJSON or "[]")
    if not ok or type(have) ~= "table" then return false end
    for _, r in ipairs(have) do
        for _, w in ipairs(want) do
            if r == w then return true end
        end
    end
    return false
end

--- Runs an action for a person through the cloud (called by Go, as the person): the grant, the
-- roles and the grant's PIN first, then what callAction checks; deadlineMs is the wall clock past
-- which it does not run. JSON {result} or {error, code}, code also "forbidden", "expired",
-- "pin_required", "pin_wrong" and "rate_limited"
function PluginSandbox._callRemote(pluginId, name, paramsJSON, confirmed, rolesJSON, deadlineMs, pin)
    local self = PluginSandbox
    local sb = self.sandboxes[pluginId]
    local a = sb and not sb.dead and sb.actions[name]
    -- one answer whether it does not exist or is not granted: the cloud learns nothing it was not given
    local g = a and a.allowed and actionGrant(pluginId, name)
    if not g or not g.remote or not rolesReach(g.roles, rolesJSON) then
        return actionAnswer("action " .. tostring(name) .. " is not reachable from the cloud for this person", "forbidden")
    end
    if g.pin then
        local reason, message = Cloud._checkPin("action", { pluginId, name }, g.pin, pin)
        if reason then return actionAnswer(message, reason) end
    end
    local deadline = tonumber(deadlineMs)
    local now = __go_cloud_now_ms and __go_cloud_now_ms() or nil
    if deadline and now and now > deadline then
        return actionAnswer("the call came too late", "expired")
    end
    return self:callAction(pluginId, name, paramsJSON, confirmed)
end

--- Cleanup all resources for a plugin
-- @param pluginId string The plugin ID
function PluginSandbox:cleanup(pluginId)
    local sandbox = self.sandboxes[pluginId]
    if not sandbox then
        Logger:warn("[SANDBOX] No sandbox found for cleanup: " .. pluginId)
        return
    end

    Logger:info("[SANDBOX] Cleaning up plugin: " .. pluginId)
    sandbox.dead = true
    -- the links the user made: nothing is written for it after this
    if PluginBindings then PluginBindings:remove(pluginId) end

    -- 0. Sockets, serial ports and transfers, then pollers, exposed objects and the
    -- registry entry of its instance
    if type(__go_plugin_budget_forget) == "function" then
        __go_plugin_budget_forget(pluginId)
    end
    if type(__go_pluginio_release) == "function" then
        __go_pluginio_release(pluginId)
    end
    for id in pairs(sandbox.ioHandles) do
        PluginSandbox.ioHandles[id] = nil
    end
    sandbox.ioHandles = {}
    for _, poller in ipairs(sandbox.pollers) do
        pcall(poller.stop, poller)
    end
    sandbox.pollers = {}
    -- its Z-Wave handlers and pending results
    if sandbox.zwaveHandlers and ZWave and ZWave._off then
        pcall(ZWave._off, sandbox.zwaveHandlers)
        sandbox.zwaveHandlers = {}
    end
    -- its dashboards (still its own) and actions
    for id in pairs(sandbox.dashboards) do
        if _dashboards and _dashboards[id] and _dashboards[id]._plugin == pluginId then
            _dashboards[id] = nil
            for i = #_dashboardOrder, 1, -1 do
                if _dashboardOrder[i] == id then table.remove(_dashboardOrder, i) end
            end
        end
    end
    sandbox.dashboards = {}
    sandbox.actions = {}
    -- its widget types: placed tiles say the widget is not available
    if Draw and Draw._unregisterPlugin then Draw._unregisterPlugin(pluginId) end
    sandbox.widgets = {}
    local instance = sandbox.instance
    if instance then
        for _, handle in ipairs(instance._exposedHandles or {}) do
            pcall(handle.unexpose, handle)
        end
        instance._exposedHandles = {}
        if ExposedObjects and ExposedObjects.unexposeByPlugin then
            pcall(ExposedObjects.unexposeByPlugin, ExposedObjects, pluginId)
        end
        if _registry and rawget(_registry, pluginId) == instance then
            _registry[pluginId] = nil
        end
        if Plugin.instances[pluginId] == instance then
            Plugin.instances[pluginId] = nil
        end
    end

    -- 1. Clear all timers
    local timerCount = 0
    for timerId, _ in pairs(sandbox.timers) do
        if type(__go_clearTimer) == "function" then
            __go_clearTimer(timerId)
        end
        timerCount = timerCount + 1
    end
    if timerCount > 0 then
        Logger:debug("[SANDBOX] Cleared " .. timerCount .. " timers")
    end

    -- 2. Remove event subscriptions
    local eventCount = 0
    for _, sub in ipairs(sandbox.eventSubscriptions) do
        local bus = EventBus and EventBus:getShared() or nil
        if bus and bus.off then
            bus:off(sub.name, sub.callback)
            eventCount = eventCount + 1
        end
    end
    if eventCount > 0 then
        Logger:debug("[SANDBOX] Removed " .. eventCount .. " event subscriptions")
    end

    -- 3. Remove MQTT subscriptions
    local mqttCount = 0
    for _, sub in ipairs(sandbox.mqttSubscriptions) do
        -- only while the topic is still its own: a module may have subscribed since
        if MQTT and MQTT.unsubscribe and mqttHolder(sub.topic) == sub.callback then
            MQTT:unsubscribe(sub.topic)
            mqttCount = mqttCount + 1
        end
    end
    if mqttCount > 0 then
        Logger:debug("[SANDBOX] Removed " .. mqttCount .. " MQTT subscriptions")
    end
    local hooks = sandbox.mqttConnectionHooks
    local handlers = hooks and MQTT and MQTT._eventHandlers
    if handlers then
        for event, fn in pairs(hooks) do
            local list = handlers[event] or {}
            for i = #list, 1, -1 do
                if list[i] == fn then table.remove(list, i) end
            end
        end
    end

    -- 4. Remove legacy registry objects + clear data objects
    local regCount = 0
    for path, _ in pairs(sandbox.registryObjects) do
        if _registry then
            _registry[path] = nil
            regCount = regCount + 1
        end
    end
    if regCount > 0 then
        Logger:debug("[SANDBOX] Removed " .. regCount .. " registry objects")
    end
    sandbox.dataObjects = {}

    -- 5. Clear throttle state for this plugin
    PluginHelpers.clearThrottleState(pluginId)

    -- 6. Clear environment reference
    sandbox.environment = nil

    -- 7. Remove sandbox
    self.sandboxes[pluginId] = nil

    Logger:info("[SANDBOX] Cleanup complete for: " .. pluginId)
end

--- Check if a sandbox exists for a plugin
-- @param pluginId string The plugin ID
-- @return boolean
function PluginSandbox:exists(pluginId)
    return self.sandboxes[pluginId] ~= nil
end

--- Get sandbox info for debugging
-- @param pluginId string The plugin ID
-- @return table Info about sandbox resources
function PluginSandbox:getInfo(pluginId)
    local sandbox = self.sandboxes[pluginId]
    if not sandbox then return nil end

    local timerCount = 0
    for _ in pairs(sandbox.timers) do timerCount = timerCount + 1 end

    return {
        id = sandbox.id,
        timers = timerCount,
        events = #sandbox.eventSubscriptions,
        mqtt = #sandbox.mqttSubscriptions,
        registryObjects = sandbox.registryObjects,
        dataObjects = sandbox.dataObjects
    }
end

Logger:info("[CORE] PluginSandbox loaded")
return PluginSandbox
