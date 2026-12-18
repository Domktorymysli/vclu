--- Remote event scheduler: a CLU's EventScheduler object (class 43, newer firmware only).
-- The CLU keeps up to 16 rules and fires its OnEvent (event 2) at their times; vclu only reads
-- and edits them. A rule is cron-like text "minute hour * * days": no date, days of the week
-- 0-6 or *. vclu takes 0 as Monday and 6 as Sunday: not yet checked on a real CLU. Indices from Object Manager's device-interfaces (EventScheduler v1): features
-- 0 RuleList, 1 CurrentRule, 2 NextRule, 3 RuleCount, 4 RuleAvailableCount, 5 State (settable);
-- execute 0 Start, 1 Stop, 2 AddRule, 3 DeleteRule, 4 GetRule, 5 EnableRule, 6 DisableRule.
-- After a change the list is read again: a return value of CLU:execute is not reliable.
-- @module objects.RemoteEventScheduler
-- @inherits RemoteObject

RemoteEventScheduler = setmetatable({}, {__index = RemoteObject})
RemoteEventScheduler.__index = RemoteEventScheduler

RemoteEventScheduler.FEATURE_RULES = 0
RemoteEventScheduler.FEATURE_CURRENT = 1
RemoteEventScheduler.FEATURE_NEXT = 2
RemoteEventScheduler.FEATURE_STATE = 5
RemoteEventScheduler.START = 0
RemoteEventScheduler.STOP = 1
RemoteEventScheduler.ADD = 2
RemoteEventScheduler.DELETE = 3
RemoteEventScheduler.ENABLE = 5
RemoteEventScheduler.DISABLE = 6
-- Rule ids are 1-16
RemoteEventScheduler.MAX_RULES = 16
-- A list older than this is read again when asked for
RemoteEventScheduler.REFRESH_SECONDS = 30
-- Gap between a command and the read after it (the CLU drops bursts)
RemoteEventScheduler.SPACING_MS = 100

RemoteEventScheduler.CHANGE_EVENTS = {"OnRulesChange"}

-- Timer for the reads, false when refused (at the timer limit); tests replace it
RemoteEventScheduler.timer = {
    after = function(ms, fn)
        local id = EventBus:getShared():setTimeout(fn, ms)
        return type(id) == "number" and id >= 0
    end,
}

--- Creates a new RemoteEventScheduler instance.
-- @param clu CLU_REMOTE The CLU the scheduler runs on
-- @param objId string The scheduler's id (e.g. "SCH0001")
-- @param name string Optional name
-- @return RemoteEventScheduler
function RemoteEventScheduler:new(clu, objId, name)
    local obj = RemoteObject.new(self, clu, objId, name)
    obj._type = "EVENT_SCHEDULER"
    obj._allowedMethods = {"getRules", "getNextRule", "getCurrentRule", "getState", "isRunning", "isReadOnly",
        "addRule", "deleteRule", "enableRule", "disableRule", "start", "stop", "refresh"}
    -- a read-only scheduler sends no command, also not through set or execute
    RemoteObject._setGuard(obj, function(o, kind)
        if kind ~= "get" and rawget(o, "_readonly") then
            return tostring(o._objId) .. " is read-only"
        end
    end)
    return obj
end

-- An event scheduler is shown and edited, never exposed as a switch
function RemoteEventScheduler:_getExposeType() return nil end

-- ==========================================================================
-- Rules as text
-- ==========================================================================

-- "1,3,5" -> {1, 3, 5} sorted, each once; nil with the reason
local function parseDays(s)
    if s == "*" then return nil end
    local days, seen = {}, {}
    for part in (s .. ","):gmatch("([^,]*),") do
        if part:match("^%d+%-%d+$") then
            return nil, "day ranges (" .. part .. ") are not supported, list the days: 1,2,3"
        end
        local d = part:match("^[0-6]$") and tonumber(part)
        if not d then return nil, "a day of the week is 0-6, got '" .. part .. "'" end
        if not seen[d] then
            seen[d] = true
            days[#days + 1] = d
        end
    end
    table.sort(days)
    return days
end

--- Checks a rule before it is sent: "minute hour * * days", minutes 0-59, hours 0-23, days
-- * or a comma list of 0-6; day of month and month are always *.
-- @param rule string The rule
-- @return string|nil, string|nil The rule as it is sent (days sorted, each once), or nil and why it is refused
-- @usage local rule, why = RemoteEventScheduler.checkRule("30 6 * * 1,2,3,4,5")
-- @api public
function RemoteEventScheduler.checkRule(rule)
    if type(rule) ~= "string" then return nil, "a rule is text 'minute hour * * days', got " .. type(rule) end
    local f = {}
    for x in rule:gmatch("%S+") do f[#f + 1] = x end
    if #f ~= 5 then return nil, "a rule has 5 fields 'minute hour * * days', got " .. #f end
    local minute = f[1]:match("^%d%d?$") and tonumber(f[1])
    if not minute or minute > 59 then return nil, "minute is 0-59, got '" .. f[1] .. "'" end
    local hour = f[2]:match("^%d%d?$") and tonumber(f[2])
    if not hour or hour > 23 then return nil, "hour is 0-23, got '" .. f[2] .. "'" end
    if f[3] ~= "*" or f[4] ~= "*" then return nil, "day of month and month are always *" end
    local days, why = parseDays(f[5])
    if why then return nil, why end
    return string.format("%d %d * * %s", minute, hour, days and table.concat(days, ",") or "*")
end

-- Days as a rule on the CLU may have them: *, a list, ranges like 1-5; false when unreadable
local function readDays(s)
    if s == "*" then return nil end
    local days, seen = {}, {}
    for part in (s .. ","):gmatch("([^,]*),") do
        local a, b = part:match("^([0-6])%-([0-6])$")
        if not a then a = part:match("^[0-6]$"); b = a end
        a, b = tonumber(a), tonumber(b)
        if not a or a > b then return false end
        for d = a, b do
            if not seen[d] then
                seen[d] = true
                days[#days + 1] = d
            end
        end
    end
    table.sort(days)
    return days
end

-- One {id, state, "rule"} as an entry; the rule's fields only when it reads as one
local function entry(id, state, text)
    local e = { id = tonumber(id), enabled = tonumber(state) == 1, rule = text }
    local m, h, d = text:match("^%s*(%d+)%s+(%d+)%s+%*%s+%*%s+(%S+)%s*$")
    local days = m and readDays(d)
    if m and days ~= false and tonumber(m) <= 59 and tonumber(h) <= 23 then
        e.minute, e.hour, e.days = tonumber(m), tonumber(h), days
    end
    return e
end

-- The CLU's text without the quotes it may come in
local function unquote(text)
    text = text:match("^%s*(.-)%s*$")
    local inner = text:match('^"(.*)"$')
    if inner then text = inner:gsub('\\(.)', '%1') end
    return text
end

--- Reads the CLU's rule list {{id, state, "rule"}, ...} into a list sorted by id. An entry is
-- { id, enabled, rule, minute, hour, days } (days nil: every day; minute, hour and days nil
-- when the rule does not read as one). Empty for an empty list or N\A, nil for no text or
-- text that is not a rule list.
-- @param text string RuleList as the CLU gives it
-- @return table|nil
-- @api public
function RemoteEventScheduler.parseRules(text)
    if type(text) ~= "string" then return nil end
    text = unquote(text)
    local list = {}
    local rest = text:gsub('{%s*(%d+)%s*,%s*(%d+)%s*,%s*"([^"]*)"%s*}', function(id, state, rule)
        list[#list + 1] = entry(id, state, rule)
        return ","
    end)
    -- whatever is left must be the list's braces and commas
    if text ~= "N\\A" and not rest:match("^%s*{?[%s,]*}?%s*$") then return nil end
    table.sort(list, function(a, b) return a.id < b.id end)
    return list
end

-- One rule {id, state, "rule"} (NextRule, CurrentRule); nil for N\A
local function parseOne(text)
    local list = RemoteEventScheduler.parseRules(text)
    return list and list[1] or nil
end

local function copy(e)
    if not e then return nil end
    local c = {}
    for k, v in pairs(e) do c[k] = v end
    if e.days then
        c.days = {}
        for i, d in ipairs(e.days) do c.days[i] = d end
    end
    return c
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
            self._reading = false
            log():warn("[EventScheduler] %s: read failed: %s", tostring(self._objId), tostring(e))
        end
    end
    local ok = pcall(self._clu.executeAsync, self._clu, self._objId .. ":get(" .. index .. ")", function(result, err)
        if err then
            log():debug("[EventScheduler] %s:get(%d): %s", tostring(self._objId), index, tostring(err))
            return finish(nil)
        end
        finish(result)
    end)
    if not ok then finish(nil) end
end

-- Reads the list, the next rule, the current rule and the state, one after another
local function read(self)
    self._reading = true
    self._again = false
    ask(self, RemoteEventScheduler.FEATURE_RULES, function(text)
        local rules = RemoteEventScheduler.parseRules(text)
        self._readAt = os.time()
        if rules then
            local old = self._rulesText
            self._rules, self._rulesText = rules, unquote(text)
            if old ~= self._rulesText then
                local ok, e = pcall(self.emit, self, "OnRulesChange", self:getRules())
                if not ok then log():warn("[EventScheduler] OnRulesChange: %s", tostring(e)) end
            end
        elseif text ~= nil then
            log():debug("[EventScheduler] %s: not a rule list: %s", tostring(self._objId), tostring(text))
        end
        ask(self, RemoteEventScheduler.FEATURE_NEXT, function(next)
            if next then self._next = parseOne(next) end
            ask(self, RemoteEventScheduler.FEATURE_CURRENT, function(current)
                if current then self._current = parseOne(current) end
                ask(self, RemoteEventScheduler.FEATURE_STATE, function(state)
                    state = tonumber(state)
                    if state then self:updateState(state) end
                    self._reading = false
                    if self._again then read(self) end
                end)
            end)
        end)
    end)
end

--- Reads the rules, the next rule and the state from the CLU again, in the background.
-- A read already on its way is followed by one more.
-- @return RemoteEventScheduler self
-- @api public
function RemoteEventScheduler:refresh()
    if self._reading then
        self._again = true
        return self
    end
    self._reading = true
    -- a refused timer starts no read: the next refresh tries again
    if RemoteEventScheduler.timer.after(RemoteEventScheduler.SPACING_MS, function() read(self) end) == false then
        self._reading = false
    end
    return self
end

-- Asks again when the list is old; never from the caller's stack (a plugin reading it)
local function fresh(self)
    if self._reading then return end
    if self._readAt and os.time() - self._readAt < RemoteEventScheduler.REFRESH_SECONDS then return end
    self:refresh()
end

--- The rules as last read, sorted by id: { id, enabled, rule, minute, hour, days } each, days
-- nil for every day. nil until the first read, which this starts.
-- @return table|nil
-- @api public
function RemoteEventScheduler:getRules()
    fresh(self)
    if not self._rules then return nil end
    local out = {}
    for i, e in ipairs(self._rules) do out[i] = copy(e) end
    return out
end

--- The rule that fires next, as an entry of getRules(); nil when none or not read yet.
-- @return table|nil
-- @api public
function RemoteEventScheduler:getNextRule()
    fresh(self)
    return copy(self._next)
end

--- The rule that has just fired (the CLU keeps it for a minute), as an entry of getRules();
-- nil when none (N\A) or not read yet. Read with the list, so up to REFRESH_SECONDS late.
-- @return table|nil
-- @api public
function RemoteEventScheduler:getCurrentRule()
    fresh(self)
    return copy(self._current)
end

--- The scheduler's state: 1 running, 0 stopped, nil until read.
-- @return number|nil
-- @api public
function RemoteEventScheduler:getState()
    fresh(self)
    return self._lastState
end

function RemoteEventScheduler:getValue()
    return self:getState()
end

--- Whether the scheduler runs its rules (nil until read).
-- @return boolean|nil
-- @api public
function RemoteEventScheduler:isRunning()
    local s = self:getState()
    if s == nil then return nil end
    return s == 1
end

--- Turns a reported feature into the value: State is the value, the list is kept aside.
function RemoteEventScheduler:fromFeature(index, value)
    if index == RemoteEventScheduler.FEATURE_STATE then return tonumber(value) end
    if index == RemoteEventScheduler.FEATURE_RULES then
        local rules = RemoteEventScheduler.parseRules(value)
        if rules then self._rules, self._rulesText, self._readAt = rules, unquote(value), os.time() end
    end
    return nil
end

function RemoteEventScheduler:subscribeFeatures()
    return {RemoteEventScheduler.FEATURE_STATE}
end

-- ==========================================================================
-- Changes: refused with a reason and nothing sent, or sent and read again
-- ==========================================================================

--- Makes the scheduler read-only: its rules are shown, every change is refused.
-- @return RemoteEventScheduler self
-- @api public
function RemoteEventScheduler:readonly()
    self._readonly = true
    return self
end

--- Whether changes are refused (readonly()).
-- @return boolean
-- @api public
function RemoteEventScheduler:isReadOnly()
    return self._readonly == true
end

local function refused(self)
    if self._readonly then return tostring(self._objId) .. " is read-only" end
end

-- A rule id: a whole number 1-16
local function ruleId(id)
    local n = tonumber(id)
    if not n or n ~= math.floor(n) or n < 1 or n > RemoteEventScheduler.MAX_RULES then
        return nil, "a rule id is 1-" .. RemoteEventScheduler.MAX_RULES .. ", got " .. tostring(id)
    end
    return n
end

local function send(self, method, ...)
    self:execute(method, ...)
    self:refresh()
    return true
end

--- Adds a rule (AddRule). The rule is checked first (checkRule); a full list is refused.
-- @param rule string "minute hour * * days", e.g. "30 6 * * 1,2,3,4,5"
-- @return boolean|nil, string|nil true when sent (the list is read again), or nil and why it is refused (nothing sent)
-- @usage _:get("CLU212345678.SCH0001"):addRule("30 6 * * 1,2,3,4,5")
-- @api public
function RemoteEventScheduler:addRule(rule)
    local why = refused(self)
    if why then return nil, why end
    local text, bad = RemoteEventScheduler.checkRule(rule)
    if not text then return nil, bad end
    if self._rules and #self._rules >= RemoteEventScheduler.MAX_RULES then
        return nil, "the scheduler is full (" .. RemoteEventScheduler.MAX_RULES .. " rules)"
    end
    return send(self, RemoteEventScheduler.ADD, text)
end

local function byId(self, method, id)
    local why = refused(self)
    if why then return nil, why end
    local n, bad = ruleId(id)
    if not n then return nil, bad end
    return send(self, method, n)
end

--- Deletes the rule with this id (DeleteRule).
-- @param id number Rule id, 1-16
-- @return boolean|nil, string|nil As addRule
-- @api public
function RemoteEventScheduler:deleteRule(id) return byId(self, RemoteEventScheduler.DELETE, id) end

--- Switches the rule with this id on (EnableRule).
-- @param id number Rule id, 1-16
-- @return boolean|nil, string|nil As addRule
-- @api public
function RemoteEventScheduler:enableRule(id) return byId(self, RemoteEventScheduler.ENABLE, id) end

--- Switches the rule with this id off (DisableRule); it stays on the list.
-- @param id number Rule id, 1-16
-- @return boolean|nil, string|nil As addRule
-- @api public
function RemoteEventScheduler:disableRule(id) return byId(self, RemoteEventScheduler.DISABLE, id) end

--- Starts the scheduler: its enabled rules fire again (Start).
-- @return boolean|nil, string|nil As addRule
-- @api public
function RemoteEventScheduler:start()
    local why = refused(self)
    if why then return nil, why end
    return send(self, RemoteEventScheduler.START)
end

--- Stops the scheduler: no rule fires until start (Stop).
-- @return boolean|nil, string|nil As addRule
-- @api public
function RemoteEventScheduler:stop()
    local why = refused(self)
    if why then return nil, why end
    return send(self, RemoteEventScheduler.STOP)
end

return RemoteEventScheduler
