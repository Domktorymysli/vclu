--- Remote scheduler: a CLU's Scheduler object (class 16). The CLU keeps a week plan in 15-minute
-- steps; every 15 minutes it sets its value from the plan and fires OnHarmonogram (event 0).
-- Indices from Object Manager's device-interfaces (Scheduler v1): features 0 Data (settable),
-- 1 State (1 running), 2 Value (now), 3 Min, 4 Max; execute 0 Start, 1 Stop; set 0 the plan.
-- Data as Object Manager's editor writes it: 7 days (0 Sunday .. 6 Saturday) x 96 quarter-hours,
-- each a code 0-8099 in two base-90 digits, then the scale "+00:kk" (value = code / k) or
-- "+00*kk" (value = code * k). Not yet checked on a real CLU.
-- After a change the plan is read again: what the CLU says wins.
-- @module objects.RemoteScheduler
-- @inherits RemoteObject

RemoteScheduler = setmetatable({}, {__index = RemoteObject})
RemoteScheduler.__index = RemoteScheduler

RemoteScheduler.FEATURE_DATA = 0
RemoteScheduler.FEATURE_STATE = 1
RemoteScheduler.FEATURE_VALUE = 2
RemoteScheduler.FEATURE_MIN = 3
RemoteScheduler.FEATURE_MAX = 4
RemoteScheduler.START = 0
RemoteScheduler.STOP = 1
RemoteScheduler.SLOTS = 96
RemoteScheduler.STEP = 15
RemoteScheduler.MAX_CODE = 8099
-- A plan older than this is read again when asked for
RemoteScheduler.REFRESH_SECONDS = 30
-- Gap between a command and the next one (the CLU drops bursts)
RemoteScheduler.SPACING_MS = 100
-- The longest script sent: a CLU takes 1472 encrypted bytes, about 1440 of script
RemoteScheduler.MAX_SCRIPT = 1400
-- setWeek's refusal while an edit is on its way to the CLU
RemoteScheduler.BUSY = "another edit is being saved: the week changed"

RemoteScheduler.CHANGE_EVENTS = {"OnPlanChange"}

-- Timer for the reads, false when refused (at the timer limit); tests replace it
RemoteScheduler.timer = {
    after = function(ms, fn)
        local id = EventBus:getShared():setTimeout(fn, ms)
        return type(id) == "number" and id >= 0
    end,
}

local ALPHABET = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ !#$()*+,-./:;<=>?@[]^_`{|}~"
local BASE = #ALPHABET
local DIGIT = {}
for i = 1, BASE do DIGIT[ALPHABET:sub(i, i)] = i - 1 end
local PLAN_CHARS = 7 * RemoteScheduler.SLOTS * 2

-- Days of the week tile (mo..su) and their day on the CLU (0 Sunday)
local WEEK = { "mo", "tu", "we", "th", "fr", "sa", "su" }
local CLU_DAY = { mo = 1, tu = 2, we = 3, th = 4, fr = 5, sa = 6, su = 0 }

--- Creates a new RemoteScheduler instance.
-- @param clu CLU_REMOTE The CLU the scheduler runs on
-- @param objId string The scheduler's id (e.g. "SCH0001")
-- @param name string Optional name
-- @return RemoteScheduler
function RemoteScheduler:new(clu, objId, name)
    local obj = RemoteObject.new(self, clu, objId, name)
    obj._type = "SCHEDULER"
    obj._labels = {}
    obj._version = 0
    obj._allowedMethods = {"getValue", "getMin", "getMax", "getData", "isRunning", "isReadOnly", "week",
        "nextChange", "start", "stop", "refresh"}
    -- a read-only scheduler sends no command, also not through set or execute
    RemoteObject._setGuard(obj, function(o, kind)
        if kind ~= "get" and rawget(o, "_readonly") then
            return tostring(o._objId) .. " is read-only"
        end
    end)
    return obj
end

-- A scheduler is shown and edited on the week tile, never exposed
function RemoteScheduler:_getExposeType() return nil end

-- Features 0-4 only: reading one the object lacks can reset the CLU
function RemoteScheduler:_lacksFeature(index)
    if index and (index < 0 or index > RemoteScheduler.FEATURE_MAX) then
        return string.format("%s: a Scheduler has features 0-4, not %d", tostring(self._objId), index)
    end
end

-- ==========================================================================
-- Data as text
-- ==========================================================================

local function code(text, i)
    local a, b = DIGIT[text:sub(i, i)], DIGIT[text:sub(i + 1, i + 1)]
    if not a or not b then return nil end
    return a * BASE + b
end

local function digits(n)
    if n > RemoteScheduler.MAX_CODE then n = RemoteScheduler.MAX_CODE end
    return ALPHABET:sub(math.floor(n / BASE) + 1, math.floor(n / BASE) + 1) .. ALPHABET:sub(n % BASE + 1, n % BASE + 1)
end

--- Reads Data into a plan: days[0..6] (0 Sunday) of 96 codes, and the scale (div or mul by k).
-- A plan without the scale takes it from max as Object Manager does (k = 8100 / max).
-- @param text string Data as the CLU gives it
-- @param max number|nil The scheduler's Max, for a plan without the scale
-- @return table|nil, string|nil The plan, or nil and why it does not read
-- @api public
function RemoteScheduler.decode(text, max)
    if type(text) ~= "string" then return nil, "no plan" end
    if #text ~= PLAN_CHARS and #text ~= PLAN_CHARS + 6 then
        return nil, "the plan has " .. #text .. " characters, expected " .. (PLAN_CHARS + 6)
    end
    local plan = { days = {} }
    for d = 0, 6 do
        local day = {}
        for s = 1, RemoteScheduler.SLOTS do
            local c = code(text, d * RemoteScheduler.SLOTS * 2 + (s - 1) * 2 + 1)
            if not c then return nil, "the plan has a character it does not use" end
            day[s] = c
        end
        plan.days[d] = day
    end
    if #text == PLAN_CHARS then
        max = tonumber(max)
        if not max or max < 1 or max > 8100 then return nil, "a plan without its scale needs Max 1-8100" end
        plan.op, plan.k = ":", math.floor(8100 / max)
        if plan.k >= 8100 then plan.k = RemoteScheduler.MAX_CODE end
        return plan
    end
    local sign, n, op, k = text:sub(PLAN_CHARS + 1, PLAN_CHARS + 1), code(text, PLAN_CHARS + 2),
        text:sub(PLAN_CHARS + 4, PLAN_CHARS + 4), code(text, PLAN_CHARS + 5)
    if sign ~= "+" or n ~= 0 or (op ~= ":" and op ~= "*") or not k or k < 1 then
        return nil, "the plan's scale " .. text:sub(PLAN_CHARS + 1) .. " is not supported"
    end
    plan.op, plan.k, plan.scale = op, k, text:sub(PLAN_CHARS + 1)
    return plan
end

--- Writes a plan as Data, with the scale it was read with.
-- @param plan table As decode gives it
-- @return string
-- @api public
function RemoteScheduler.encode(plan)
    local out = {}
    for d = 0, 6 do
        for s = 1, RemoteScheduler.SLOTS do out[#out + 1] = digits(plan.days[d][s]) end
    end
    return table.concat(out) .. (plan.scale or "")
end

local function valueOf(plan, c)
    if plan.op == "*" then return c * plan.k end
    return c / plan.k
end

local function codeOf(plan, v)
    local c = plan.op == "*" and v / plan.k or v * plan.k
    c = math.floor(c + 0.5)
    if c < 0 then return 0 end
    if c > RemoteScheduler.MAX_CODE then return RemoteScheduler.MAX_CODE end
    return c
end

-- A number as the tile shows it: at most 2 decimals, no trailing zeros
local function fmt(v)
    local r = math.floor(v * 100 + 0.5) / 100
    if r == math.floor(r) then return string.format("%d", r) end
    return (string.format("%.2f", r):gsub("0$", ""))
end

-- The CLU's text without the quotes it may come in; a space is a digit of the plan
local function unquote(text)
    text = text:match("^[\r\n]*(.-)[\r\n]*$")
    return text:match('^"(.*)"$') or text
end

-- ==========================================================================
-- Values as the tile shows them
-- ==========================================================================

--- Names a value of the plan on the tile: label(0, "off"):label(1, "on"). The name is shown
-- and chosen instead of the number; it is written to the CLU as the number.
-- @param value number A value of the plan
-- @param text string Its name
-- @return RemoteScheduler self
-- @usage _:get("CLU212345678.SCH0001"):label(0, "off"):label(1, "on")
-- @api public
function RemoteScheduler:label(value, text)
    local where = "RemoteScheduler " .. tostring(self._objId) .. ":label"
    if type(value) ~= "number" then error(where .. ": the value must be a number", 2) end
    if type(text) ~= "string" or text == "" or tonumber(text) then error(where .. ": the name must be text, not a number", 2) end
    for v, t in pairs(self._labels) do
        if t == text and v ~= fmt(value) then error(where .. ': "' .. text .. '" already names ' .. v, 2) end
    end
    self._labels[fmt(value)] = text
    self._labelsVersion = (self._labelsVersion or 0) + 1
    return self
end

function RemoteScheduler:_text(v)
    local n = fmt(v)
    return self._labels[n] or n
end

-- The number a text of the tile stands for (a name or a number), or nil
function RemoteScheduler:_number(text)
    for v, t in pairs(self._labels) do
        if t == text then return tonumber(v) end
    end
    return tonumber(text)
end

-- The value texts of every slot: texts[d][s], kept for the plan read
local function texts(self, plan)
    local c = self._texts
    if c and c.plan == plan and c.labels == self._labelsVersion then return c.out end
    local out = {}
    for d = 0, 6 do
        local day = {}
        for s = 1, RemoteScheduler.SLOTS do day[s] = self:_text(valueOf(plan, plan.days[d][s])) end
        out[d] = day
    end
    self._texts = { plan = plan, labels = self._labelsVersion, out = out }
    return out
end

-- Whether a value is written as itself: its code read back shows the same number
local function exact(plan, v)
    return fmt(valueOf(plan, codeOf(plan, v))) == fmt(v)
end

-- The palette: the values in the plan, Min and Max, as text sorted by number; Min or Max the
-- scale cannot write exactly is left out and listed in the second result
local function palette(self, plan)
    local seen, nums, omitted = {}, {}, {}
    local function add(v, check)
        v = tonumber(v)
        if v == nil then return end
        local t = fmt(v)
        if seen[t] then return end
        if check and not exact(plan, v) then
            omitted[#omitted + 1] = t
            return
        end
        seen[t] = true
        nums[#nums + 1] = tonumber(t)
    end
    for d = 0, 6 do
        for s = 1, RemoteScheduler.SLOTS do add(valueOf(plan, plan.days[d][s])) end
    end
    add(self._min, true)
    add(self._max, true)
    table.sort(nums)
    local out = {}
    for i, v in ipairs(nums) do out[i] = self:_text(v) end
    return out, omitted
end

local function hhmm(slot)
    local m = slot * RemoteScheduler.STEP
    return string.format("%02d:%02d", math.floor(m / 60), m % 60)
end

-- The text an empty stretch has on the tile: Min when it can be written, else the lowest value
local function default(self, values)
    if self._min ~= nil and self._decoded and exact(self._decoded, self._min) then return self:_text(self._min) end
    return values[1]
end

--- The plan as the week tile has it: { format = 1, version, week = { mo = { {from, to, value},
-- ... }, ..., su }, values, default, step = 15, running, omitted }; values are text (names given by
-- label), omitted the Min or Max the plan's scale cannot write exactly. Raises before the first
-- read and for a plan that does not read.
-- @return table
-- @api public
function RemoteScheduler:week()
    self:_fresh()
    if self._error then error(tostring(self._objId) .. ": " .. self._error, 2) end
    local plan = self._decoded
    if not plan then error(tostring(self._objId) .. ": the plan is being read from the CLU", 2) end
    local values, omitted = palette(self, plan)
    local def = default(self, values)
    local all = texts(self, plan)
    local week = {}
    for _, name in ipairs(WEEK) do
        local day, list, s = all[CLU_DAY[name]], {}, 1
        while s <= RemoteScheduler.SLOTS do
            local v, a = day[s], s
            while s <= RemoteScheduler.SLOTS and day[s] == v do s = s + 1 end
            if v ~= def then
                list[#list + 1] = { from = hhmm(a - 1), to = s > RemoteScheduler.SLOTS and "24:00" or hhmm(s - 1), value = v }
            end
        end
        week[name] = list
    end
    return { format = 1, version = self._version, edited = false, week = week, values = values, default = def,
        step = RemoteScheduler.STEP, running = self:isRunning(), title = self._name,
        omitted = #omitted > 0 and omitted or nil }
end

--- The next change of the plan from now: { value (text), at (timestamp) }, nil when the plan
-- is the same all week or not read.
-- @return table|nil
-- @api public
function RemoteScheduler:nextChange()
    local plan = not self._error and self._decoded
    if not plan then return nil end
    local now = datetime.now()
    local all = texts(self, plan)
    local day = now.weekday % 7
    local slot = math.floor((now.hour * 60 + now.minute) / RemoteScheduler.STEP)
    local cur = all[day][slot + 1]
    local total = 7 * RemoteScheduler.SLOTS
    for i = 1, total - 1 do
        local k = slot + i
        local v = all[(day + math.floor(k / RemoteScheduler.SLOTS)) % 7][k % RemoteScheduler.SLOTS + 1]
        if v ~= cur then
            -- the wall clock of that slot, so a day with a DST change is right too
            local m = (k % RemoteScheduler.SLOTS) * RemoteScheduler.STEP
            local at = datetime.add({ year = now.year, month = now.month, day = now.day + math.floor(k / RemoteScheduler.SLOTS),
                hour = math.floor(m / 60), minute = m % 60 }, {})
            return { value = v, at = at.timestamp }
        end
    end
    return nil
end

-- ==========================================================================
-- Reading
-- ==========================================================================

local function log() return Logger:getShared() end

-- One feature, asked without blocking; done(text) with nil on no answer. A failing step ends
-- the read, so the next one can start.
local function ask(self, index, done)
    local function finish(result)
        local ok, e = pcall(done, result)
        if not ok then
            self._reading, self._writing = false, false
            log():warn("[Scheduler] %s: read failed: %s", tostring(self._objId), tostring(e))
        end
    end
    local ok, sent = pcall(self._clu.executeAsync, self._clu, self._objId .. ":get(" .. index .. ")", function(result, err)
        if err then
            log():debug("[Scheduler] %s:get(%d): %s", tostring(self._objId), index, tostring(err))
            return finish(nil)
        end
        finish(result)
    end)
    -- not sent (no sender): no answer will come
    if not ok or sent == false then finish(nil) end
end

-- Takes Data as read: the plan, or the reason it does not read; a new text is a new version
function RemoteScheduler:_takeData(text)
    if text == nil then return end
    text = unquote(text)
    local plan, why = RemoteScheduler.decode(text, self._max)
    local changed = text ~= self._dataText
    self._dataText = text
    self._readAt = os.time()
    if plan then self._decoded, self._error = plan, nil else self._decoded, self._error = nil, why end
    if changed then
        self._version = self._version + 1
        if why then log():warn("[Scheduler] %s: %s", tostring(self._objId), why) end
        local ok, e = pcall(self.emit, self, "OnPlanChange", self._version)
        if not ok then log():warn("[Scheduler] OnPlanChange: %s", tostring(e)) end
    end
end

local run

local function after(self, fn)
    if RemoteScheduler.timer.after(RemoteScheduler.SPACING_MS, fn) == false then
        self._reading, self._writing = false, false
        return false
    end
    return true
end

-- How a write ended, by the Data read back after it
local function outcome(self, w, ok, why)
    self._lastWrite = { id = w.id, version = w.version, ok = ok, why = why }
end

-- Min, Max, State and Value, then Data (a plan without its scale needs Max); w, a write sent
local function readAll(self, w)
    ask(self, RemoteScheduler.FEATURE_MIN, function(min)
        if tonumber(min) then self._min = tonumber(min) end
        ask(self, RemoteScheduler.FEATURE_MAX, function(max)
            if tonumber(max) then self._max = tonumber(max) end
            ask(self, RemoteScheduler.FEATURE_STATE, function(state)
                if tonumber(state) then self._state = tonumber(state) end
                ask(self, RemoteScheduler.FEATURE_VALUE, function(value)
                    if tonumber(value) then self:updateState(tonumber(value)) end
                    ask(self, RemoteScheduler.FEATURE_DATA, function(text)
                        if w and text == nil then outcome(self, w, false, "no answer")
                        elseif w then outcome(self, w, unquote(text) == w.text, unquote(text) ~= w.text and "not written" or nil) end
                        self:_takeData(text)
                        self._reading, self._writing = false, false
                        if self._again or self._write then
                            self._reading = true
                            after(self, function() run(self) end)
                        end
                    end)
                end)
            end)
        end)
    end)
end

-- A write waiting goes first, only onto the plan it was made on; then everything is read
run = function(self)
    self._reading = true
    self._again = false
    local w = self._write
    self._write = nil
    if not w then return readAll(self) end
    self._writing = true
    ask(self, RemoteScheduler.FEATURE_DATA, function(text)
        if text == nil then
            log():warn("[Scheduler] %s: no answer from the CLU, the edit is not written", tostring(self._objId))
            outcome(self, w, false, "no answer")
            return readAll(self)
        end
        if unquote(text) ~= w.base then
            log():warn("[Scheduler] %s: the plan changed on the CLU, the edit is not written", tostring(self._objId))
            outcome(self, w, false, "changed")
            self:_takeData(text)
            return readAll(self)
        end
        local queued = after(self, function()
            local ok, sent = pcall(self._clu.executeAsync, self._clu, w.script, function(_, err)
                if err then log():warn("[Scheduler] %s: the plan was not written: %s", tostring(self._objId), tostring(err)) end
                after(self, function() readAll(self, w) end)
            end)
            if not ok or sent == false then
                log():warn("[Scheduler] %s: the plan was not sent", tostring(self._objId))
                outcome(self, w, false, "no answer")
                readAll(self)
            end
        end)
        if not queued then outcome(self, w, false, "not written") end
    end)
end

--- Reads the plan, Min, Max, the state and the value from the CLU again, in the background.
-- A read already on its way is followed by one more.
-- @return RemoteScheduler self
-- @api public
function RemoteScheduler:refresh()
    if self._reading then
        self._again = true
        return self
    end
    self._reading = true
    after(self, function() run(self) end)
    return self
end

-- Asks again when the plan is old; never from the caller's stack (a plugin reading it)
function RemoteScheduler:_fresh()
    if self._reading then return end
    if self._readAt and os.time() - self._readAt < RemoteScheduler.REFRESH_SECONDS then return end
    self:refresh()
end

--- The value now (feature 2), nil until read.
-- @return number|nil
-- @api public
function RemoteScheduler:getValue()
    self:_fresh()
    return self._lastState
end

--- Min (feature 3), nil until read.
-- @return number|nil
-- @api public
function RemoteScheduler:getMin() self:_fresh() return self._min end

--- Max (feature 4), nil until read.
-- @return number|nil
-- @api public
function RemoteScheduler:getMax() self:_fresh() return self._max end

--- Data as last read, nil until read.
-- @return string|nil
-- @api public
function RemoteScheduler:getData() self:_fresh() return self._dataText end

--- Whether the plan runs (State 1), nil until read.
-- @return boolean|nil
-- @api public
function RemoteScheduler:isRunning()
    if self._state == nil then return nil end
    return self._state == 1
end

--- Turns a reported feature into the value: Value is the value, State is kept aside.
function RemoteScheduler:fromFeature(index, value)
    if index == RemoteScheduler.FEATURE_VALUE then return tonumber(value) end
    if index == RemoteScheduler.FEATURE_STATE and tonumber(value) then self._state = tonumber(value) end
    return nil
end

-- Value and State only: Data is too long for a report
function RemoteScheduler:subscribeFeatures()
    return {RemoteScheduler.FEATURE_VALUE, RemoteScheduler.FEATURE_STATE}
end

-- ==========================================================================
-- Changes: refused with a reason and nothing sent, or sent and read again
-- ==========================================================================

--- Makes the scheduler read-only: its plan is shown, every change is refused.
-- @return RemoteScheduler self
-- @api public
function RemoteScheduler:readonly()
    self._readonly = true
    return self
end

--- Whether changes are refused (readonly()).
-- @return boolean
-- @api public
function RemoteScheduler:isReadOnly()
    return self._readonly == true
end

local function refused(self)
    if self._readonly then return tostring(self._objId) .. " is read-only" end
end

-- "HH:MM" on the 15-minute grid as a slot 0..96, or nil
local function slotOf(s, allow24)
    if type(s) ~= "string" then return nil end
    local h, m = s:match("^(%d%d?):(%d%d)$")
    h, m = tonumber(h), tonumber(m)
    if not h or m > 59 or m % RemoteScheduler.STEP ~= 0 then return nil end
    if h == 24 and m == 0 and allow24 then return RemoteScheduler.SLOTS end
    if h > 23 then return nil end
    return (h * 60 + m) / RemoteScheduler.STEP
end

-- The plan of a week from the tile: days of value texts, or nil and what is wrong
local function weekTexts(self, week, values, def, omitted)
    if type(week) ~= "table" then return nil, "week expected as { mo = { {from, to, value}, ... }, ... }" end
    for k in pairs(week) do
        if not CLU_DAY[k] then return nil, 'unknown day "' .. tostring(k) .. '" (mo, tu, we, th, fr, sa, su)' end
    end
    -- the whole week, so a day left out is not cleared to the default
    local missing = {}
    for _, name in ipairs(WEEK) do
        if week[name] == nil then missing[#missing + 1] = name end
    end
    if #missing > 0 then return nil, "the week needs all 7 days (mo..su), missing: " .. table.concat(missing, ", ") end
    local known, inexact = {}, {}
    for _, v in ipairs(values) do known[v] = true end
    for _, v in ipairs(omitted) do inexact[self:_text(tonumber(v))] = true end
    local out = {}
    for _, name in ipairs(WEEK) do
        local day = {}
        for s = 1, RemoteScheduler.SLOTS do day[s] = def end
        local list = week[name]
        if type(list) ~= "table" then return nil, name .. ": expected a list of intervals" end
        local prev = 0
        for i, iv in ipairs(list) do
            local at = name .. " interval " .. i
            if type(iv) ~= "table" then return nil, at .. ": expected { from, to, value }" end
            local a, b = slotOf(iv.from), slotOf(iv.to, true)
            if not a or not b then return nil, at .. ": times are HH:MM in steps of 15 minutes" end
            if a >= b then return nil, at .. ": from must be before to" end
            if a < prev then return nil, at .. ": overlaps the one before or is out of order" end
            if inexact[iv.value] then return nil, at .. ": value " .. tostring(iv.value) .. " cannot be written exactly on this plan's scale" end
            if not known[iv.value] then return nil, at .. ": value " .. tostring(iv.value) .. " is not one of the scheduler's values" end
            for s = a + 1, b do day[s] = iv.value end
            prev = b
        end
        out[CLU_DAY[name]] = day
    end
    return out
end

--- Saves a week from the tile on the CLU (Data, feature 0): setWeek({ mo = { { from = "06:00",
-- to = "08:00", value = "21" } }, ... }, { version = n }). Times in steps of 15 minutes, values
-- from week().values; all 7 days, a stretch left out is the default. Unchanged slots keep their codes.
-- The plan is written in the background, only when the CLU still has the plan of that version,
-- and read again; raises when refused (nothing is sent).
-- @return number the version the edit was made on
-- @api public
function RemoteScheduler:setWeek(week, opts)
    local where = "RemoteScheduler " .. tostring(self._objId) .. ":setWeek: "
    local why = refused(self)
    if why then error(where .. why, 2) end
    if PluginSandbox then PluginSandbox.checkCluRequest() end
    if self._error then error(where .. self._error, 2) end
    local plan = self._decoded
    if not plan then error(where .. "the plan is being read from the CLU", 2) end
    if opts ~= nil and type(opts) ~= "table" then error(where .. "options table expected", 2) end
    -- the version changes only when the plan is read back: a second save would go unseen
    if self._write or self._writing then error(where .. RemoteScheduler.BUSY, 2) end
    local v = opts and opts.version
    if v ~= nil and v ~= self._version then
        error(where .. "version " .. tostring(v) .. " is not the current one (" .. self._version .. "): the week changed", 2)
    end
    local values, omitted = palette(self, plan)
    local wanted, bad = weekTexts(self, week, values, default(self, values), omitted)
    if not wanted then error(where .. bad, 2) end
    local old = texts(self, plan)
    -- a slot keeps its code when its text stays: an unchanged plan is the same Data
    local codeFor = {}
    for d = 0, 6 do
        for s = 1, RemoteScheduler.SLOTS do
            if codeFor[old[d][s]] == nil then codeFor[old[d][s]] = plan.days[d][s] end
        end
    end
    local new = { days = {}, op = plan.op, k = plan.k, scale = plan.scale }
    for d = 0, 6 do
        local day = {}
        for s = 1, RemoteScheduler.SLOTS do
            local t = wanted[d][s]
            if t == old[d][s] then day[s] = plan.days[d][s]
            else
                day[s] = codeFor[t]
                if not day[s] then
                    local n = self:_number(t)
                    if not n or not exact(plan, n) then error(where .. "value " .. tostring(t) .. " cannot be written exactly on this plan's scale", 2) end
                    day[s] = codeOf(plan, n)
                end
            end
        end
        new.days[d] = day
    end
    local text = RemoteScheduler.encode(new)
    self._writeId = (self._writeId or 0) + 1
    if text == self._dataText then
        self._lastWrite = { id = self._writeId, version = self._version, ok = true }
        return self._version
    end
    local script = self._objId .. ":set(" .. RemoteScheduler.FEATURE_DATA .. ", " .. RemoteObject.literal(text) .. ")"
    if #script > RemoteScheduler.MAX_SCRIPT then error(where .. "the plan is too long for one CLU packet", 2) end
    local refusal = RemoteObject.refusal(self, "set", RemoteScheduler.FEATURE_DATA, text)
    if refusal then error(where .. refusal, 2) end
    self._write = { script = script, base = self._dataText, text = text, id = self._writeId, version = self._version }
    self._lastWrite = { id = self._writeId, version = self._version }
    if self._reading then self._again = true else self:refresh() end
    return self._version
end

local function send(self, method)
    local why = refused(self)
    if why then return nil, why end
    self:execute(method)
    self:refresh()
    return true
end

--- Starts the scheduler: the plan sets the value again (Start).
-- @return boolean|nil, string|nil true when sent (read again), or nil and why it is refused (nothing sent)
-- @api public
function RemoteScheduler:start() return send(self, RemoteScheduler.START) end

--- Stops the scheduler: the value stays until start (Stop).
-- @return boolean|nil, string|nil As start
-- @api public
function RemoteScheduler:stop() return send(self, RemoteScheduler.STOP) end

return RemoteScheduler
