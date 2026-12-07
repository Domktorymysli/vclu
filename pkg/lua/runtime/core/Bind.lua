--- bind(a, b, opts) keeps two objects in step: a relay and a virtual DOUT, a lamp and its
-- MQTT twin, a plugin sensor and a VirtualSensor (#222).
-- @module core.Bind

Bind = {}

-- A side bind wrote to waits this long (s) for its report of the written value
Bind.ECHO_SECONDS = 10
-- A cover or dimmer reporting other values after a write is on the way; this long (ms)
-- without a report, its state then is a change if it is not the written value
Bind.SETTLE_MS = 2000
-- How often a side without a value yet is read for the start (ms)
Bind.WAIT_MS = 1000
-- With revert, how long (s) b may stay silent after a write: a device polled for its state
-- reports within it; a report of another value reverts at once
Bind.REVERT_SECONDS = 60
Bind.now = os.time

-- Bindings by pair (weak), so binding a pair again replaces the binding
local pairsOf = setmetatable({}, { __mode = "k" })

local function pairEntry(x, y, make)
    local t = pairsOf[x]
    if not t and make then
        t = setmetatable({}, { __mode = "k" })
        pairsOf[x] = t
    end
    return t
end

local OPTIONS = { oneWay = true, initial = true, map = true, unmap = true, revert = true }

local function isVirtual(obj)
    local mt = getmetatable(obj)
    for i = 1, 10 do
        if mt == nil then return false end
        if mt == VirtualObject then return true end
        local parent = getmetatable(mt)
        mt = parent and rawget(parent, "__index")
        if type(mt) ~= "table" then return false end
    end
    return false
end

--- How bind reads and writes an object: a cover by its position, a plugin sensor or control
-- by get/set, others by getValue/setValue (a virtual object without setValue by updateState).
-- @return function|nil read, function|nil write
function Bind.accessors(obj)
    if type(obj) ~= "table" then return nil end
    if type(obj.getPosition) == "function" and type(obj.setPosition) == "function" then
        return function() return obj:getPosition() end, function(v) obj:setPosition(v) end
    end
    if type(obj.getValue) == "function" then
        local write
        if type(obj.setValue) == "function" then
            write = function(v) obj:setValue(v) end
        elseif isVirtual(obj) then
            write = function(v) obj:updateState(v) end
        end
        return function() return obj:getValue() end, write
    end
    if (obj._type == "sensor" or obj._type == "control") and type(obj.get) == "function" then
        local write
        if obj._type == "control" and type(obj.set) == "function" then
            write = function(v) obj:set(v) end
        end
        return function() return obj:get() end, write
    end
    return nil
end

--- Equal values; numbers within rounding (a 0..1 dimmer mapped to 0..100 and back).
function Bind.same(x, y)
    if type(x) == "number" and type(y) == "number" then
        return math.abs(x - y) <= 1e-9 * math.max(1, math.abs(x), math.abs(y))
    end
    return x == y
end

-- A report of a written value: the same, or a device's whole number for it (33 for 33.33)
local function confirms(report, written)
    if Bind.same(report, written) then return true end
    return type(report) == "number" and type(written) == "number" and report == math.floor(report)
        and math.abs(report - written) < 0.5
end

local CONTINUOUS = { DIMMER = true, ROLLER = true, LEDRGB = true, LED_CHANNEL = true }

-- A cover or dimmer passes other values on the way to a written one; a switch does not
local function continuous(obj, report, written)
    if type(obj.getPosition) == "function" or type(obj.getBrightness) == "function" or CONTINUOUS[obj._type] then
        return true
    end
    if type(report) ~= "number" or type(written) ~= "number" then return false end
    local binary = (report == 0 or report == 1) and (written == 0 or written == 1)
    return not binary
end

-- true and 1 are one value: a boolean to a side holding a number is 1/0, and back
local function coerce(v, like)
    if type(like) == "number" and type(v) == "boolean" then
        if v then return 1 end
        return 0
    end
    if type(like) == "boolean" and type(v) == "number" then return v ~= 0 end
    return v
end

local function label(obj)
    if type(obj) ~= "table" then return tostring(obj) end
    return tostring(obj._registryPath or obj._id or obj._name or obj)
end

local function side(obj, which, needRead, needWrite)
    local read, write = Bind.accessors(obj)
    if not read or (needRead and type(obj.onChange) ~= "function") then
        error("bind: " .. which .. " needs onChange and a value (getValue, getPosition or a plugin's get), got "
            .. label(obj), 3)
    end
    if needWrite and not write then
        error("bind: " .. which .. " cannot be written (no setValue, setPosition or a plugin control's set): "
            .. label(obj), 3)
    end
    return { obj = obj, read = read, write = write, pending = {} }
end

local function readSide(s)
    local ok, v = pcall(s.read)
    if ok then return v end
    return nil
end

-- What a report is: "echo" of a write, "moving" on the way to one, or "change"
local function classify(s, v)
    local now = Bind.now()
    local keep = {}
    for i, p in ipairs(s.pending) do
        if now - p.t <= Bind.ECHO_SECONDS then keep[#keep + 1] = p end
    end
    s.pending = keep
    for i, p in ipairs(keep) do
        if confirms(v, p.v) then
            local rest = {}
            for j = i + 1, #keep do rest[#rest + 1] = keep[j] end
            s.pending = rest
            return "echo"
        end
    end
    local last = keep[#keep]
    if last and continuous(s.obj, v, last.v) then
        last.moved = true
        return "moving"
    end
    s.pending = {}
    -- a change while a write waited: the side did not take it
    return "change", last ~= nil
end

--- Keeps two objects in step. A change of a is written to b, and with two ways a change of
-- b to a; a change bind wrote does not come back. nil is never written.
-- @api public
-- @param a table An object with onChange and a value (switch, dimmer, cover, sensor, plugin control)
-- @param b table The other object
-- @param opts table Optional: {oneWay = true: only a to b; initial = a|b|false: whose value is copied at start (default a); map = function(v) a to b, unmap = function(v) b to a; revert = true: a write to b that fails, that b answers with another value, or after which b reports nothing within Bind.REVERT_SECONDS, sets a back to b's value with a log line; a function(why, value) instead of true is called in place of the line}
-- @return function Call it to remove the binding; a Lua reload removes every binding
-- @usage bind(dout, relay)
-- @usage bind(dout, wifiRelay, { revert = true }) -- the DOUT goes back when the relay does not switch
-- @usage bind(lamp, zigbee, { map = function(v) return v * 100 end, unmap = function(v) return v / 100 end })
function bind(a, b, opts)
    if opts ~= nil and type(opts) ~= "table" then
        error("bind: options must be a table, got " .. tostring(opts), 2)
    end
    opts = opts or {}
    for k in pairs(opts) do
        if not OPTIONS[k] then error("bind: unknown option " .. tostring(k), 2) end
    end
    if a == b then error("bind: a and b are the same object", 2) end
    local twoWay = not opts.oneWay
    for i, k in ipairs({ "map", "unmap" }) do
        if opts[k] ~= nil and type(opts[k]) ~= "function" then
            error("bind: " .. k .. " must be a function", 2)
        end
    end
    if twoWay and opts.map and not opts.unmap then
        error("bind: a two-way bind with map needs unmap (or oneWay = true)", 2)
    end
    local initial = opts.initial
    if initial == nil then initial = a end
    if initial ~= a and initial ~= b and initial ~= false then
        error("bind: initial must be a, b or false", 2)
    end
    if initial == b and not twoWay then
        error("bind: a one-way bind copies a to b; initial = b needs two ways", 2)
    end
    if opts.revert ~= nil and type(opts.revert) ~= "boolean" and type(opts.revert) ~= "function" then
        error("bind: revert must be true, false or a function", 2)
    end
    if opts.revert and not twoWay then
        error("bind: revert sets a back from b; it needs two ways", 2)
    end

    local st = { a = side(a, "a", true, twoWay), b = side(b, "b", twoWay, true), unsubs = {} }
    local prev = (pairEntry(a, b) or {})[b] or (pairEntry(b, a) or {})[a]
    if prev then
        Logger:getShared():info("bind %s <-> %s: bound again, the new binding replaces the old", label(a), label(b))
        prev()
    end
    st.a.other = st.b
    st.a.convert = opts.map
    st.b.other = st.a
    st.b.convert = opts.unmap
    st.b.revert = opts.revert

    local copy

    -- b did not take a write: a goes back to b's value
    local function revert(why)
        st.b.pending = {}
        local v = copy(st.b)
        if v == nil then return end
        if type(opts.revert) == "function" then
            local ok, err = pcall(opts.revert, why, v)
            if not ok then Logger:getShared():warn("bind %s -> %s: revert: %s", label(a), label(b), tostring(err)) end
            return
        end
        Logger:getShared():warn("bind %s -> %s: %s; %s set back to %s", label(a), label(b), why, label(a), tostring(v))
    end

    -- with revert: b has REVERT_SECONDS to confirm the write p or report a move towards it
    local function watch(p)
        EventBus:getShared():setTimeout(function()
            if st.dead or p.moved or st.b.pending[#st.b.pending] ~= p then return end
            local now = readSide(st.b)
            if now ~= nil and confirms(now, p.v) then return end
            revert("did not follow")
        end, Bind.REVERT_SECONDS * 1000)
    end

    copy = function(from, v)
        if v == nil then v = readSide(from) end
        if v == nil then return end
        local to = from.other
        local writing, wrote = false, nil
        local ok, err = pcall(function()
            local out = v
            if from.convert then out = from.convert(v) end
            if out == nil then return end
            local cur = readSide(to)
            out = coerce(out, cur)
            -- a write not confirmed yet is what that side will be
            local last = to.pending[#to.pending]
            if last then cur = last.v end
            if Bind.same(cur, out) then return end
            local p = { v = out, t = Bind.now() }
            if to.listened then to.pending[#to.pending + 1] = p end
            writing = true
            to.write(out)
            wrote = out
            if to.revert then watch(p) end
        end)
        if not ok then
            to.pending = {}
            Logger:getShared():warn("bind %s -> %s: %s", label(from.obj), label(to.obj), tostring(err))
            if to.revert and writing then revert("the write failed") end
        end
        return wrote
    end

    local function stopWaiting()
        st.started = true
        if st.timer then
            EventBus:getShared():clearInterval(st.timer)
            st.timer = nil
        end
    end

    local function stopSettle(s)
        if s.settle then
            EventBus:getShared():clearInterval(s.settle)
            s.settle = nil
        end
    end

    -- after the moves: a state other than the one written (a cover stopped half-way) is a change
    local function settleLater(s)
        stopSettle(s)
        s.settle = EventBus:getShared():setTimeout(function()
            s.settle = nil
            if st.dead then return end
            local last = s.pending[#s.pending]
            s.pending = {}
            local now = readSide(s)
            if last and now ~= nil and not confirms(now, last.v) then
                if s.revert then return revert("did not follow") end
                copy(s, now)
            end
        end, Bind.SETTLE_MS)
    end

    local function listen(s)
        s.listened = true
        local unsub = s.obj:onChange(function(v)
            if st.dead then return end
            local now = readSide(s)
            if now == nil then now = v end
            local kind, waited = classify(s, now)
            if kind == "moving" then return settleLater(s) end
            stopSettle(s)
            if kind == "echo" then return end
            stopWaiting()
            if waited and s.revert then return revert("did not follow") end
            copy(s, now)
        end)
        st.unsubs[#st.unsubs + 1] = unsub
    end
    listen(st.a)
    if twoWay then listen(st.b) end

    if initial ~= false then
        local from = st.a
        if initial == b then from = st.b end
        if readSide(from) ~= nil then
            st.started = true
            copy(from)
        else
            -- a Grenton object's first report fires no onChange: read it until it comes
            st.timer = EventBus:getShared():setInterval(function()
                if st.dead or st.started then return stopWaiting() end
                if readSide(from) ~= nil then
                    stopWaiting()
                    copy(from)
                end
            end, Bind.WAIT_MS)
        end
    end

    local function unbind()
        if st.dead then return end
        st.dead = true
        local t = pairEntry(a, b)
        if t and t[b] == unbind then t[b] = nil end
        stopWaiting()
        stopSettle(st.a)
        stopSettle(st.b)
        for i, unsub in ipairs(st.unsubs) do
            if type(unsub) == "function" then unsub() end
        end
    end
    pairEntry(a, b, true)[b] = unbind
    return unbind
end

return Bind
