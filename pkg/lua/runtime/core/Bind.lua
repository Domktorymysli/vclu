--- bind(a, b, opts) keeps two objects in step: a relay and a virtual DOUT, a lamp and its
-- MQTT twin, a plugin sensor and a VirtualSensor (#222).
-- @module core.Bind

Bind = {}

-- A side bind wrote to waits this long (s) for its report of the written value; reports
-- on the way (a cover moving, a dimmer's ramp) are not sent back
Bind.ECHO_SECONDS = 10
-- How often a side without a value yet is read for the start (ms)
Bind.WAIT_MS = 1000
Bind.now = os.time

local OPTIONS = { oneWay = true, initial = true, map = true, unmap = true }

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

-- A report of what bind wrote, or one on the way to it, is not a change of that side
local function isEcho(s, v)
    local now = Bind.now()
    local keep = {}
    for i, p in ipairs(s.pending) do
        if now - p.t <= Bind.ECHO_SECONDS then keep[#keep + 1] = p end
    end
    s.pending = keep
    for i, p in ipairs(keep) do
        if Bind.same(p.v, v) then
            local rest = {}
            for j = i + 1, #keep do rest[#rest + 1] = keep[j] end
            s.pending = rest
            return true
        end
    end
    return #keep > 0
end

--- Keeps two objects in step. A change of a is written to b, and with two ways a change of
-- b to a; a change bind wrote does not come back. nil is never written.
-- @api public
-- @param a table An object with onChange and a value (switch, dimmer, cover, sensor, plugin control)
-- @param b table The other object
-- @param opts table Optional: {oneWay = true: only a to b; initial = a|b|false: whose value is copied at start (default a); map = function(v) a to b, unmap = function(v) b to a}
-- @return function Call it to remove the binding; a Lua reload removes every binding
-- @usage bind(dout, relay)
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

    local st = { a = side(a, "a", true, twoWay), b = side(b, "b", twoWay, true), unsubs = {} }
    st.a.other = st.b
    st.a.convert = opts.map
    st.b.other = st.a
    st.b.convert = opts.unmap

    local function copy(from, v)
        if v == nil then v = readSide(from) end
        if v == nil then return end
        local to = from.other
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
            if to.listened then to.pending[#to.pending + 1] = { v = out, t = Bind.now() } end
            to.write(out)
        end)
        if not ok then
            to.pending = {}
            Logger:getShared():warn("bind %s -> %s: %s", label(from.obj), label(to.obj), tostring(err))
        end
    end

    local function stopWaiting()
        st.started = true
        if st.timer then
            EventBus:getShared():clearInterval(st.timer)
            st.timer = nil
        end
    end

    local function listen(s)
        s.listened = true
        local unsub = s.obj:onChange(function(v)
            if st.dead then return end
            local now = readSide(s)
            if now == nil then now = v end
            if isEcho(s, now) then return end
            stopWaiting()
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

    return function()
        if st.dead then return end
        st.dead = true
        stopWaiting()
        for i, unsub in ipairs(st.unsubs) do
            if type(unsub) == "function" then unsub() end
        end
    end
end

return Bind
