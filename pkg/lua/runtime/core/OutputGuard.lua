--- OutputGuard - expose():maxOn(s): an output switched off s after it went on, whoever
-- switched it on (#417).
--
--   CLU212345678.DOU0001:expose():maxOn(1800)
--
-- It watches the object, not the expose callback, so a dashboard, Home Assistant, HomeKit, MCP,
-- module code, an OM script and a wall button all count (a CLU's own change only when the
-- object is subscribed: maxOn subscribes it, with Sync on). The start of each ON is kept in
-- persist("outputguard")[path] (wall-clock ms): a repeated ON keeps it, a restart continues it
-- (an expired one is switched off once the first value comes), an OFF clears it; a start of a
-- path no module guards any more is dropped after the modules load (prune).
-- A Lua reload switches nothing off, unlike VirtualThermostat's release: a running pump would
-- stop on every promote. The new state reads the start and goes on.
-- An off not confirmed (a Grenton output is read back) is retried with backoff, logged at
-- error level and sent as a notification (Cloud.notify); the start stays until an OFF.
-- @module core.OutputGuard

OutputGuard = { TICK_MS = 1000, RETRY_MS = 10000, RETRY_MAX_MS = 300000 }

local NAME = "outputguard"
local CTX = { origin = "system", actor = "system:maxOn" }

local guards = {}   -- handle -> { h, obj, path, ms, ... }
local ticking = { on = false }

local function log() return Logger:getShared() end
local function now() return __go_time_ms() end
local function store() return persist(NAME) end

local function isOn(v)
    return v == true or (tonumber(v) or 0) > 0
end

local function start(g, origin, actor)
    if store():get(g.path) then return end -- a repeated ON never moves the deadline
    store():set(g.path, { since = now(), origin = origin or "unknown", actor = actor or "unknown" })
end

local function clear(g)
    if store():get(g.path) then store():set(g.path, nil) end
end

local function notify(g, title, body)
    if not Cloud or not Cloud.notify then return end
    local ok, err = pcall(Cloud.notify, { title = title, body = body, priority = "high", tag = "maxon:" .. g.path })
    if not ok then log():warn("[OutputGuard] %s: notification not sent: %s", g.path, tostring(err)) end
end

local function failed(g, why)
    g.failures = (g.failures or 0) + 1
    local delay = math.min(OutputGuard.RETRY_MS * 2 ^ (g.failures - 1), OutputGuard.RETRY_MAX_MS)
    g.retryAt = now() + delay
    log():error("[OutputGuard] %s: not switched off after maxOn (%s), trying again in %d s", g.path,
        tostring(why), math.floor(delay / 1000))
    if not g.notified then
        g.notified = true
        notify(g, "Output not switched off", g.path .. " is on past its maxOn and did not switch off ("
            .. tostring(why) .. "). vclu keeps trying.")
    end
end

local function confirmed(g)
    if g.failures then log():info("[OutputGuard] %s: switched off after %d failed tries", g.path, g.failures) end
    if g.notified then notify(g, "Output switched off", g.path .. " is off now.") end
    g.failures, g.retryAt, g.notified = nil, nil, nil
    clear(g)
end

-- A Grenton output is read back from the CLU: the off is fire-and-forget
local function confirm(g)
    local obj = g.obj
    local clu = obj._clu
    if not clu or type(clu.executeAsync) ~= "function" or not obj._objId
        or (RemoteObject and RemoteObject.refusal and RemoteObject.refusal(obj, "get", 0)) then
        if isOn(StateChange.read(obj)) then return failed(g, "still on") end
        return confirmed(g)
    end
    g.asking = true
    clu:executeAsync(obj._objId .. ":get(0)", function(result, err)
        g.asking = false
        if guards[g.h] ~= g then return end
        if err then return failed(g, err) end
        if isOn(tonumber(result)) then return failed(g, "still on") end
        confirmed(g)
    end)
end

local function switchOff(g)
    local e = store():get(g.path)
    if not g.failures and e then
        log():warn("[OutputGuard] %s: on for %d s (maxOn), switching off; switched on by %s (%s)", g.path,
            math.floor((now() - e.since) / 1000), tostring(e.origin), tostring(e.actor))
    end
    g.retryAt = nil
    g.switching = true
    local ok, err = pcall(StateContext.with, CTX, g.obj.switchOff, g.obj)
    g.switching = false
    if not ok then return failed(g, err) end
    confirm(g)
end

-- The change to ON starts the window with its origin; an OFF ends it (ours waits for confirm)
local function onChange(g, v)
    if g.switching or guards[g.h] ~= g then return end
    if isOn(v) then
        local ctx = StateChange.contextOf(g.obj)
        start(g, ctx.origin, ctx.actor)
    elseif not g.retryAt and not g.asking then
        clear(g)
    end
end

-- Also what comes without onChange: a CLU's first value after a start, an ON from before
local function check(g, t)
    if g.asking then return end
    if g.retryAt then
        if t >= g.retryAt then switchOff(g) end
        return
    end
    local v = StateChange.read(g.obj)
    if v == nil then return end -- no value from the CLU yet
    local e = store():get(g.path)
    if not isOn(v) then
        if e then clear(g) end
        return
    end
    if not e then
        start(g, g.obj._clu and "grenton" or "unknown", "unknown")
    elseif t - e.since >= g.ms then
        switchOff(g)
    end
end

local function tick()
    local t = now()
    for _, g in pairs(guards) do
        local ok, err = pcall(check, g, t)
        if not ok then log():error("[OutputGuard] %s: %s", g.path, tostring(err)) end
    end
end

--- Guards a handle's object with handle._maxOn (s); again on the same handle only sets the limit.
-- @param h ExposedHandle
function OutputGuard.watch(h)
    local g = guards[h]
    if not g then
        g = { h = h, obj = h.object, path = h.path }
        guards[h] = g
        if type(g.obj.onChange) == "function" then
            local un = g.obj:onChange(function(v) onChange(g, v) end)
            if type(un) == "function" then g.unsubscribe = un end
        end
        if g.obj._clu and RemoteSubscription then
            RemoteSubscription.follow(g.obj._registryPath or g.path)
            if not RemoteSubscription.config.enabled then
                log():warn("[OutputGuard] %s: Sync is off, an ON made on the CLU is not seen", g.path)
            end
        end
    end
    g.ms = h._maxOn * 1000
    if not ticking.on then
        ticking.on = true
        TIMERS:setInterval(OutputGuard.TICK_MS, tick, "OutputGuard")
    end
end

--- Stops guarding a handle; forget = true also drops the start kept for its path.
-- @param h ExposedHandle
-- @param forget boolean
function OutputGuard.unwatch(h, forget)
    local g = guards[h]
    if not g then return end
    guards[h] = nil
    if g.unsubscribe then pcall(g.unsubscribe) end
    if forget then clear(g) end
end

--- Drops kept starts of paths nothing guards (a maxOn line taken out of a module), so adding it
-- back later starts a new window. Go calls it once the modules have loaded without an error.
function OutputGuard.prune()
    local live = {}
    for _, g in pairs(guards) do live[g.path] = true end
    for path in pairs(store():toTable()) do
        if not live[path] then store():set(path, nil) end
    end
end

return OutputGuard
