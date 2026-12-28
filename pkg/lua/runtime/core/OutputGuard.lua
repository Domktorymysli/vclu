--- OutputGuard - expose():maxOn(s): an output switched off s after it went on, whoever
-- switched it on (#417).
--
--   CLU212345678.DOU0001:expose():maxOn(1800)
--
-- It watches the object, not the expose callback, so a dashboard, Home Assistant, HomeKit, MCP,
-- module code, an OM script and a wall button all count (a CLU's own change through the
-- subscription: maxOn subscribes the object, also with Sync off). Within a run the window is
-- timed on a monotonic clock; its start is also kept in persist("outputguard")[path] (wall-clock
-- ms) for a restart: a repeated ON keeps it, a restart continues it (an expired one is switched
-- off once the first value comes; a start the wall clock cannot vouch for opens a new window),
-- an OFF clears it. A Grenton output with no value is read once.
-- A Lua reload switches nothing off, unlike VirtualThermostat's release: a running pump would
-- stop on every promote. The new state reads the start and goes on.
-- The off is checked CONFIRM_MS later (a Grenton output is read back). Not off: tried again with
-- backoff; from the second failure on, logged at error level and told once an incident (Notify,
-- sender system:maxOn, high), again once off; the texts name the device, the log the path. Starts of paths no guard watches are dropped PRUNE_DELAY_MS after a load.
-- A CLU drops a burst of packets: the guard's offs and reads go out one CLU at a time, spaced by
-- RemoteSubscription's batchDelay (30-100 ms), without blocking; other objects at once.
-- @module core.OutputGuard

OutputGuard = { TICK_MS = 1000, CONFIRM_MS = 5000, RETRY_MS = 10000, RETRY_MAX_MS = 300000,
    READ_AFTER_MS = 10000, READ_WAIT_MS = 60000, PRUNE_DELAY_MS = 60000,
    TRUSTED_MS = 1767225600000 } -- 2026-01-01: a wall clock before it is not set yet

local NAME = "outputguard"
local CTX = { origin = "system", actor = "system:maxOn" }

local guards = {}   -- handle -> { h, obj, path, ms, ... }
local byPath = {}   -- path -> guard
local st = { ticking = false, hooked = false }
local queues = setmetatable({}, { __mode = "k" }) -- CLU -> { items, busy, lastAt }

local function log() return Logger:getShared() end
local function mono() return __go_mono_ms() end
local function wall() return __go_time_ms() end
local function store() return persist(NAME) end

local function isOn(v)
    return v == true or (tonumber(v) or 0) > 0
end

local function pending(g)
    return g.confirmAt or g.retryAt or g.asking or g.queued
end

-- The spacing RemoteSubscription uses between packets to one CLU
local function spacing()
    local d = tonumber(RemoteSubscription and RemoteSubscription.config.batchDelay) or 50
    return math.max(30, math.min(100, d))
end

-- Sends the next item of a CLU's queue, then the one after it spacing() later
local function run(q)
    local item = table.remove(q.items, 1)
    if not item then
        q.busy = false
        return
    end
    q.busy, q.lastAt = true, mono()
    local ok, err = pcall(item)
    if not ok then log():error("[OutputGuard] send: %s", tostring(err)) end
    local id = TIMERS:setTimeout(spacing(), function() run(q) end, "OutputGuard.queue")
    if not id or id < 0 then q.busy = false end -- the tick takes the rest up
end

-- fn sends to the object's CLU: queued per CLU; an object on no CLU runs it at once
local function send(g, fn)
    local clu = g.obj._clu
    if not clu then return fn() end
    local q = queues[clu]
    if not q then
        q = { items = {} }
        queues[clu] = q
    end
    q.items[#q.items + 1] = fn
    if q.busy then return end
    local wait = q.lastAt and q.lastAt + spacing() - mono() or 0
    if wait <= 0 then return run(q) end
    q.busy = true
    local id = TIMERS:setTimeout(wait, function() run(q) end, "OutputGuard.queue")
    if not id or id < 0 then q.busy = false end
end

local function start(g, origin, actor, fresh)
    if not fresh and store():get(g.path) then return end -- a repeated ON never moves the deadline
    g.monoSince = mono()
    store():set(g.path, { since = wall(), origin = origin or "unknown", actor = actor or "unknown" })
end

local function clear(g)
    g.monoSince = nil
    if store():get(g.path) then store():set(g.path, nil) end
end

-- The window's start on the monotonic clock; a kept start the wall clock cannot vouch for
-- (set before NTP, or the clock went back) opens a new window
local function since(g, e)
    if g.monoSince then return g.monoSince end
    local w = wall()
    local elapsed = w - (tonumber(e.since) or 0)
    if (tonumber(e.since) or 0) < OutputGuard.TRUSTED_MS or w < OutputGuard.TRUSTED_MS or elapsed < 0 then
        log():warn("[OutputGuard] %s: the kept start does not fit the clock, a new maxOn window from now", g.path)
        start(g, e.origin, e.actor, true)
    else
        g.monoSince = mono() - elapsed
    end
    return g.monoSince
end

-- The household's texts: the device by its name (and area), the limit; LANG "pl" or "en"
OutputGuard.LANG = "pl"
local TEXTS = {
    pl = {
        failed = { "Nie udało się wyłączyć", "%s nie wyłącza się po %s. vclu próbuje dalej." },
        off = { "Udało się wyłączyć", "%s: wyłączenie potwierdzone." },
        unknown = { "Nie wiadomo, czy wyłączone", "%s nie podaje stanu. Może działać dłużej niż %s, a vclu nie może tego sprawdzić." },
    },
    en = {
        failed = { "Did not switch off", "%s is still on after %s. vclu keeps trying." },
        off = { "Switched off", "%s is off now." },
        unknown = { "State unknown", "%s gives no state. It may be on past %s and vclu cannot check." },
    },
}

-- A name (a plugin's own too) on one line, at most 60 bytes cut on a UTF-8 boundary
local function plain(s)
    if type(s) ~= "string" then return nil end
    s = s:gsub("%c", " ")
    if #s > 60 then
        local cut = 60
        while cut > 0 and s:byte(cut + 1) and s:byte(cut + 1) >= 0x80 and s:byte(cut + 1) < 0xC0 do cut = cut - 1 end
        s = s:sub(1, cut) .. "…"
    end
    return s ~= "" and s or nil
end

local function label(g)
    local o = g.h.options or {}
    local name = plain(o.name) or plain(g.obj._name) or g.path
    local area = plain(o.area)
    return area and (name .. " (" .. area .. ")") or name
end

local function duration(ms)
    local s = math.floor(ms / 1000)
    if s < 60 then return s .. " s" end
    local m = math.floor(s / 60)
    if m < 60 then return m .. " min" end
    local h, rest = math.floor(m / 60), m % 60
    return rest > 0 and (h .. " h " .. rest .. " min") or (h .. " h")
end

local function notify(g, kind)
    if not Notify then return end
    local ok, err = pcall(function()
        local t = (TEXTS[OutputGuard.LANG] or TEXTS.pl)[kind]
        return Notify._system("system:maxOn", { title = t[1], body = string.format(t[2], label(g), duration(g.ms)),
            priority = "high", tag = "maxon:" .. g.path })
    end)
    if not ok then log():warn("[OutputGuard] %s: notification not sent: %s", g.path, tostring(err)) end
end

-- A first failure may be a slow output: told only once the next try fails too
local function failed(g, why)
    g.failures = (g.failures or 0) + 1
    local delay = math.min(OutputGuard.RETRY_MS * 2 ^ (g.failures - 1), OutputGuard.RETRY_MAX_MS)
    g.retryAt = mono() + delay
    local msg = "[OutputGuard] %s: not switched off after maxOn (%s), trying again in %d s"
    if g.failures == 1 then
        log():warn(msg, g.path, tostring(why), math.floor(delay / 1000))
        return
    end
    log():error(msg, g.path, tostring(why), math.floor(delay / 1000))
    if not g.notified then
        g.notified = true
        notify(g, "failed")
    end
end

local function settle(g)
    g.confirmAt, g.retryAt, g.failures, g.notified = nil, nil, nil, nil
end

local function confirmed(g)
    if g.failures then log():info("[OutputGuard] %s: switched off after %d failed tries", g.path, g.failures) end
    if g.notified then notify(g, "off") end
    settle(g)
    clear(g)
end

local function readable(obj)
    return obj._clu and type(obj._clu.executeAsync) == "function" and obj._objId
        and not (RemoteObject and RemoteObject.refusal and RemoteObject.refusal(obj, "get", 0))
end

-- Reads feature 0 of a Grenton output: done(result, err); an error from sending is err too
local function ask(g, done)
    local clu = g.obj._clu
    g.asking = true
    send(g, function()
        if guards[g.h] ~= g then
            g.asking = false
            return
        end
        local ok, err = pcall(clu.executeAsync, clu, g.obj._objId .. ":get(0)", function(result, e)
            g.asking = false
            if guards[g.h] == g then done(result, e) end
        end)
        if not ok then
            g.asking = false
            done(nil, err)
        end
    end)
end

local function confirm(g)
    if not readable(g.obj) then
        if isOn(StateChange.read(g.obj)) then return failed(g, "still on") end
        return confirmed(g)
    end
    ask(g, function(result, err)
        if err then return failed(g, err) end
        if isOn(tonumber(result)) then return failed(g, "still on") end
        confirmed(g)
    end)
end

local function switchOff(g)
    local e = store():get(g.path)
    if not g.failures and e then
        log():warn("[OutputGuard] %s: on for %d s (maxOn), switching off; switched on by %s (%s)", g.path,
            math.floor((mono() - since(g, e)) / 1000), tostring(e.origin), tostring(e.actor))
    end
    g.retryAt = nil
    g.queued = true
    send(g, function()
        g.queued = nil
        if guards[g.h] ~= g then return end
        g.switching = true
        local ok, err = pcall(StateContext.with, CTX, g.obj.switchOff, g.obj)
        g.switching = false
        if not ok then return failed(g, err) end
        g.confirmAt = mono() + OutputGuard.CONFIRM_MS -- from the send: a ramp or a slow gateway reports later
    end)
end

-- A Grenton output with no value (no report yet, Sync off before this run): read it once;
-- a kept start with no value for READ_WAIT_MS is told, since maxOn cannot act on it
local function noValue(g, t)
    g.waitSince = g.waitSince or t
    if not g.readAsked and readable(g.obj) and t - g.waitSince >= OutputGuard.READ_AFTER_MS then
        g.readAsked = true
        ask(g, function(result, err)
            local v = tonumber(result)
            if err or not v or g.obj._lastState ~= nil then return end
            local ctx = { origin = "grenton", actor = "device:" .. tostring(g.obj._clu.id) }
            StateChange.applyFrom(g.obj, ctx, g.obj.updateState, g.obj, v)
        end)
    end
    if not g.noValueTold and store():get(g.path) and t - g.waitSince >= OutputGuard.READ_WAIT_MS then
        g.noValueTold = true
        log():error("[OutputGuard] %s: no value for %d s while a maxOn window is open: it cannot be switched off",
            g.path, math.floor((t - g.waitSince) / 1000))
        notify(g, "unknown")
    end
end

local startTick

-- The change to ON starts the window with its origin; an OFF ends it (ours waits for confirm)
local function onChange(g, v)
    if g.switching or guards[g.h] ~= g then return end
    startTick()
    if isOn(v) then
        local ctx = StateChange.contextOf(g.obj)
        if pending(g) then
            -- the CLU reporting it still on keeps the off going; anyone else's ON is a new one
            if ctx.origin == "grenton" or g.asking or g.queued then return end
            settle(g)
            return start(g, ctx.origin, ctx.actor, true)
        end
        start(g, ctx.origin, ctx.actor)
    elseif not pending(g) then
        clear(g)
    end
end

-- Also what comes without onChange: a first value after a start, an ON from before
local function check(g)
    local t = mono()
    if g.asking or g.queued then return end
    if g.confirmAt then
        if t >= g.confirmAt then
            g.confirmAt = nil
            confirm(g)
        end
        return
    end
    if g.retryAt then
        if t >= g.retryAt then switchOff(g) end
        return
    end
    local v = StateChange.read(g.obj)
    if v == nil then return noValue(g, t) end
    g.waitSince = nil
    local e = store():get(g.path)
    if not isOn(v) then
        if e then clear(g) end
        return
    end
    if not e then
        local o = g.lastOn or {}
        start(g, o.origin, o.actor)
    elseif t - since(g, e) >= g.ms then
        switchOff(g)
    end
end

local function tick()
    -- a queue whose timer was refused goes on here
    for _, q in pairs(queues) do
        if not q.busy and q.items[1] then run(q) end
    end
    for _, g in pairs(guards) do
        local ok, err = pcall(check, g)
        if not ok then log():error("[OutputGuard] %s: %s", g.path, tostring(err)) end
    end
end

startTick = function()
    if st.ticking or not next(guards) then return end
    local id = TIMERS:setInterval(OutputGuard.TICK_MS, tick, "OutputGuard")
    if not id or id < 0 then
        log():error("[OutputGuard] no timer for maxOn (%s): not guarding until the next try", tostring(id))
        return
    end
    st.ticking = true
end

-- Who made an ON that fired no onChange (a first value, an ON from a nil state)
local function hook()
    if st.hooked or not StateBus then return end
    st.hooked = true
    StateBus:getShared():on("state_changed", function(e)
        local g = e and byPath[e.path]
        if g and isOn(e.value) then g.lastOn = { origin = e.origin, actor = e.actor } end
    end)
end

--- Guards a handle's object with handle._maxOn (s), under handle._guardPath or its path;
-- again on the same handle only sets the limit.
-- @param h ExposedHandle
function OutputGuard.watch(h)
    local g = guards[h]
    if not g then
        g = { h = h, obj = h.object, path = h._guardPath or h.path }
        guards[h] = g
        byPath[g.path] = g
        hook()
        if type(g.obj.onChange) == "function" then
            local un = g.obj:onChange(function(v) onChange(g, v) end)
            if type(un) == "function" then g.unsubscribe = un end
        end
        if g.obj._clu and RemoteSubscription then
            g.follows = g.obj._registryPath or g.path
            RemoteSubscription.follow(g.follows)
        end
    end
    g.ms = h._maxOn * 1000
    startTick()
end

--- Stops guarding a handle; forget = true also drops the start kept for its path.
-- @param h ExposedHandle
-- @param forget boolean
function OutputGuard.unwatch(h, forget)
    local g = guards[h]
    if not g then return end
    guards[h] = nil
    if byPath[g.path] == g then byPath[g.path] = nil end
    if g.unsubscribe then pcall(g.unsubscribe) end
    if forget then clear(g) end
    if g.follows and RemoteSubscription then
        for _, other in pairs(guards) do
            if other.follows == g.follows then return end
        end
        RemoteSubscription.unfollow(g.follows)
    end
end

--- Drops, PRUNE_DELAY_MS from now, the kept starts of paths no guard watches then (a maxOn line
-- taken out of a module), so adding it back later opens a new window; guards made in the
-- meantime (a timer, a plugin) keep theirs. Go calls it once the modules loaded without an error.
function OutputGuard.prune()
    TIMERS:setTimeout(OutputGuard.PRUNE_DELAY_MS, function()
        for path in pairs(store():toTable()) do
            if not byPath[path] then store():set(path, nil) end
        end
    end, "OutputGuard.prune")
end

return OutputGuard
