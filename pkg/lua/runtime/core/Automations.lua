--- Automations: the main engine's side of sandboxed automations (pkg/automation).
-- Each automation runs in its own Lua state; Go calls these functions to read the devices it
-- names and to carry out what it asked for. They work on exposed devices, like MCP.
-- @module Automations

local Automations = {}

local function handleOf(path)
    local h = ExposedObjects and ExposedObjects:get(path)
    if h == nil or h._cloudOnly then return nil end
    return h
end

-- Devices no automation may ever touch, whatever the Automations column says: they open the
-- house, arm or disarm it, or heat it (docs: automations, "Blocked devices"). A scene or a button
-- is blocked too, since nothing here sees what it runs.
local BLOCKED_TYPES = { lock = true, garage_door = true, climate = true, scene = true, button = true }
local BLOCKED_CLASSES = { gate = true, garage = true, door = true, lock = true, window = true,
    alarm = true, security = true, heat = true, heater = true, boiler = true, thermostat = true }

--- Whether automations may never touch this exposed handle.
function Automations.blocked(h)
    if BLOCKED_TYPES[h.type] then return true end
    local o = h.options or {}
    if o.pulse then return true end
    local class = type(o.device_class) == "string" and o.device_class:lower() or nil
    return class ~= nil and BLOCKED_CLASSES[class] == true
end

--- What Lua's expose(...):automations() says about path: "full", "readonly" or "hidden", or ""
-- when it says nothing and the panel's Access page decides.
function Automations.luaLevel(path)
    local h = handleOf(path)
    if h == nil or not h._exposed or h._hidden then return "" end
    return h._automations or ""
end

local pushSeq = 0

local function result(ok, err)
    return JSON:encode({ ok = ok, error = err })
end

-- The methods behind each action of the app (Cloud.lua perform): an automation of a cloud
-- member calls only these.
local APP_METHODS = {
    on = { on = true, switchOn = true }, off = { off = true, switchOff = true },
    open = { open = true }, close = { close = true }, stop = { stop = true },
}

--- Value and methods of each exposed path; others are left out. app is the methods behind the
-- app's actions, app_set the top of the device's own value where the app sets a level (1 for a
-- dimmer, 100 for a position), app_switch whether it switches on and off: an automation of a cloud
-- member does only that.
-- @param pathsJson string JSON array of paths
-- @return string JSON object path -> {name, value, methods, app, app_set, app_switch, blocked}
function Automations.describe(pathsJson)
    local out = {}
    for _, path in ipairs(JSON:decode(pathsJson) or {}) do
        local h = handleOf(path)
        if h then
            local blocked = Automations.blocked(h)
            local methods, app, offered, setMax = {}, {}, {}, nil
            if not blocked and not h.options.readonly then
                methods = MCP._methodsOf(h.object)
                offered = Cloud and Cloud._appActions and Cloud._appActions(h) or {}
                for _, m in ipairs(methods) do
                    for action in pairs(offered) do
                        if APP_METHODS[action] and APP_METHODS[action][m] then
                            app[#app + 1] = m
                            break
                        end
                    end
                end
                if offered.set then setMax = h.type == "dimmer" and 1 or 100 end
            end
            out[path] = { name = h.options.name or path, value = h:getValue(), methods = methods,
                app = app, app_set = setMax, app_switch = (offered.on or offered.off) or nil,
                blocked = blocked or nil }
        end
    end
    return JSON:encode(out)
end

--- Sets an exposed device's value as the calling automation.
-- @param path string Device path
-- @param valueJson string JSON {"v": value}
function Automations.set(path, valueJson)
    local h = handleOf(path)
    if not h then return result(false, "device not found") end
    if Automations.blocked(h) then return result(false, "automations may not control this device") end
    if h.options.readonly then return result(false, "device is read-only") end
    local wrapped = JSON:decode(valueJson) or {}
    if not h:setValue(wrapped.v) then return result(false, "setValue failed") end
    return result(true)
end

--- Calls a public method of an exposed device.
-- @param path string Device path
-- @param method string Method name
-- @param argsJson string JSON array of arguments
function Automations.execute(path, method, argsJson)
    local h = handleOf(path)
    if not h then return result(false, "device not found") end
    if Automations.blocked(h) then return result(false, "automations may not control this device") end
    if h.options.readonly then return result(false, "device is read-only") end
    local obj = h.object
    if type(obj) ~= "table" or not MCP._callable(obj, method) then
        return result(false, "method not found: " .. tostring(method))
    end
    local args = JSON:decode(argsJson or "[]") or {}
    local ok, err = pcall(function() return obj[method](obj, unpack(args)) end)
    if not ok then return result(false, tostring(err)) end
    return result(true)
end

--- A message from an automation: logged, emitted as "automation_notify" {id, text} so a module
-- can forward it (Telegram), and pushed to its author's phone when the author is a cloud member
-- (a tap opens the automation in the app).
function Automations.notify(id, text, author, title)
    Logger:getShared():info("[automation %s] %s", id, text)
    EventBus:getShared():emit("automation_notify", { id = id, text = text })
    if type(author) == "string" and author:match("^cloud:%d+$") and __go_cloud_notify then
        pushSeq = pushSeq + 1
        local msg = { type = "notify", id = string.format("a-%s-%d", id, pushSeq), title = (title ~= nil and title ~= "") and title or "Automatyzacja",
            body = text, to = "users", users = { author }, tag = "automation:" .. id, open = "/automations/" .. id }
        local ok, err = __go_cloud_notify(JSON.encode(msg))
        if not ok then return result(false, tostring(err)) end
    end
    return result(true)
end

return Automations
