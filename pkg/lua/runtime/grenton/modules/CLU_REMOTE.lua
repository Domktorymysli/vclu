--- CLU_REMOTE - a CLU on another device in the network (a global CLU<serial> from the OM import).
-- @module grenton.CLU_REMOTE

CLU_REMOTE = {}

-- FirmwareVersion of the CLU object (Object Manager clu_*.xml), e.g. "04.08.05"
CLU_REMOTE.FEATURE_FIRMWARE = 17

function CLU_REMOTE:new(id, address, eventBus)
    if (id == nil) then
        error("CLU_REMOTE: missing id")
    end

    if (address == nil) then
        error("CLU_REMOTE: missing address")
    end

    if (eventBus == nil) then
        error("CLU_REMOTE: missing eventBus")
    end

    local clu_remote = {
        id = id,
        description = "CLU_REMOTE",
        address = address,
        eventBus = eventBus,
    }

    setmetatable(clu_remote, self)
    self.__index = self

    return clu_remote
end

-- Convert numeric IP (uint32) to dotted string format
local function numericIPToString(numIP)
    if type(numIP) == "string" then
        return numIP  -- Already a string
    end
    local b1 = math.floor(numIP / 16777216) % 256
    local b2 = math.floor(numIP / 65536) % 256
    local b3 = math.floor(numIP / 256) % 256
    local b4 = numIP % 256
    return string.format("%d.%d.%d.%d", b1, b2, b3, b4)
end

-- The CLU puts return before the script itself; "return x" is a syntax error there and gets no answer
local function warnReturn(id, script)
    if type(script) ~= "string" then return end
    local code = script
    repeat
        local rest = code:match("^%s*%-%-[^\n]*\n(.*)$")
        code = rest or code
    until not rest
    if code:match("^%s*return$") or code:match("^%s*return[^%w_]") then
        Logger:getShared():warn("CLU_REMOTE %s: the CLU adds return itself, send the expression without it: %s",
            tostring(id), script)
    end
end

--- Runs a script on the CLU and waits for the answer: the whole house waits too, up to 5 s when the CLU is slow or silent. In modules use executeNoReply (no answer needed) or executeAsync (answer in a callback).
-- @api public
-- @param method number Ignored; 0
-- @param script string Lua run on the CLU, without return, e.g. "SetThermostat(21)"
-- @return string The answer, or nil and an error
function CLU_REMOTE:execute(method, script)
    if PluginSandbox then PluginSandbox.checkCluRequest() end
    local targetIP = numericIPToString(self.address)
    Logger:getShared():info("CLU_REMOTE:execute -> " .. targetIP .. ": " .. tostring(script))
    warnReturn(self.id, script)

    if not __go_send_command then
        Logger:getShared():warn("CLU_REMOTE:execute: __go_send_command not available")
        return nil, "command sender not configured"
    end

    local t0 = os.clock()
    local result, err = __go_send_command(targetIP, script)
    if err then
        -- the raw error goes back to the caller; the log says it in words
        if tostring(err):find("timeout", 1, true) then
            Logger:getShared():error("[CLU] %s (%s) did not answer within %.0f s; check its power and network, or the command sent (logged above)",
                self:_serial(), targetIP, os.clock() - t0)
        else
            Logger:getShared():error("[CLU] %s (%s): command failed: %s", self:_serial(), targetIP, tostring(err))
        end
        return nil, err
    end
    if result ~= nil then self:_answered() end
    Logger:getShared():debug("CLU_REMOTE:execute result: " .. tostring(result))
    return result
end

--- Runs a script on the CLU without waiting: for commands whose answer is not needed. A command the CLU did not take is not reported.
-- @api public
-- @param method number Ignored; 0
-- @param script string Lua run on the CLU, without return, e.g. "SetThermostat(21)"
function CLU_REMOTE:executeNoReply(method, script)
    if PluginSandbox then PluginSandbox.checkCluRequest() end
    local targetIP = numericIPToString(self.address)
    Logger:getShared():debug("CLU_REMOTE:executeNoReply -> " .. targetIP .. ": " .. tostring(script))

    if __go_send_command_noreply then
        __go_send_command_noreply(targetIP, script)
    end
end

-- Answers to executeAsync, by request id
CLU_REMOTE._pending = {}
CLU_REMOTE._nextId = 0
-- Per Lua state: an answer to a request sent before a reload must not match a new request
CLU_REMOTE._idPrefix = string.format("%d.%d.", os.time(), math.floor(os.clock() * 1000000))

--- Runs a script on the CLU without blocking: done(result, err) is called when the CLU answers, or with an error after 5 s. The script is the first argument (no 0 before it, unlike execute). In vclu_draft_test done gets "" at once.
-- @api public
-- @param script string Lua run on the CLU, without return, e.g. "THE0855:get(5)"
-- @param done function Optional: called with the answer (string), or nil or "" and an error
function CLU_REMOTE:executeAsync(script, done)
    if PluginSandbox then PluginSandbox.checkCluRequest() end
    local targetIP = numericIPToString(self.address)
    Logger:getShared():debug("CLU_REMOTE:executeAsync -> " .. targetIP .. ": " .. tostring(script))
    warnReturn(self.id, script)
    if not __go_send_command_async then
        self:executeNoReply(0, script)
        if done then done("", nil) end
        return
    end
    CLU_REMOTE._nextId = CLU_REMOTE._nextId + 1
    local id = CLU_REMOTE._idPrefix .. tostring(CLU_REMOTE._nextId)
    CLU_REMOTE._pending[id] = function(result, err)
        if not err then self:_answered() end
        if done then done(result, err) end
    end
    __go_send_command_async(targetIP, script, id)
end

function __vclu_command_reply(id, result, err)
    local done = CLU_REMOTE._pending[id]
    CLU_REMOTE._pending[id] = nil
    if done then done(result, err) end
end

-- A user feature name goes into the script as is, so only a Lua identifier is accepted
local function featureName(name)
    if type(name) ~= "string" or not name:match("^[%a_][%w_]*$") then
        local hint = type(name) == "number"
            and " (a feature by index: Wire.feature or the object's get, checked against the firmware;"
                .. " a feature the CLU's firmware lacks resets it)" or ""
        error("CLU_REMOTE: feature name must be a Lua identifier, got " .. tostring(name) .. hint, 3)
    end
    return name
end

-- A value as a Lua literal for the CLU; quotes, backslashes and control characters are escaped
local function literal(value)
    local t = type(value)
    if t == "nil" or t == "boolean" then return tostring(value) end
    if t == "number" then
        if value - value ~= 0 then -- NaN or infinity
            error("CLU_REMOTE: cannot send " .. tostring(value), 3)
        end
        return tostring(value)
    end
    if t == "string" then
        return '"' .. value:gsub('[%c"\\]', function(c)
            return string.format("\\%03d", c:byte())
        end) .. '"'
    end
    error("CLU_REMOTE: cannot send a " .. t .. " value", 3)
end

-- Sends a script and waits for the answer, like execute but logged at debug. No result
-- and no error is the sandbox, which records the script and does not answer
function CLU_REMOTE:_ask(what, script)
    if PluginSandbox then PluginSandbox.checkCluRequest() end
    if not __go_send_command then return nil, "command sender not configured" end
    Logger:getShared():debug("CLU_REMOTE %s <- %s", tostring(self.id), script)
    local result, err = __go_send_command(numericIPToString(self.address), script)
    if err then
        Logger:getShared():warn("CLU_REMOTE %s: %s failed: %s", tostring(self.id), what, tostring(err))
        return nil, err
    end
    if result == nil then return nil, "no answer" end
    self:_answered()
    return result
end

-- The CLU answers with plain text, so the type is sent along with the value
local function featureScript(name)
    return '(function() local v = getVar("' .. name .. '") return type(v) .. ":" .. tostring(v) end)()'
end

-- A feature's value from the CLU's answer to featureScript
local function featureValue(result)
    -- A CLU answers at most 2047 characters; with a longer value it answers nothing
    if result == "" then return nil, "empty answer (a value longer than about 2000 characters?)" end
    local t, text = result:match("^(%a+):(.*)$")
    if t == "nil" then return nil end
    if t == "string" then return text end
    if t == "boolean" then return text == "true" end
    -- gopher-lua reads "1e+15" (Lua 5.1 prints big and small numbers so) only with a point
    local n = t == "number" and (tonumber(text) or tonumber((text:gsub("^([+-]?%d+)([eE])", "%1.0%2"))))
    if n then return n end
    return nil, "unexpected answer: " .. result
end

--- Reads a user feature (a variable defined in Object Manager) from the CLU.
-- Blocks until the CLU answers, like execute.
-- @api public
-- @param name string Feature name, e.g. "temp_zadana"
-- @return any Number, string or boolean; nil when not set, or nil and an error when the CLU did not answer
function CLU_REMOTE:get(name)
    featureName(name)
    local result, err = self:_ask("get(" .. name .. ")", featureScript(name))
    if err then return nil, err end
    return featureValue(result)
end

--- Reads a user feature without blocking: done(value, err) is called when the CLU answers,
-- with the value as get returns it.
-- @api public
-- @param name string Feature name, e.g. "temp_zadana"
-- @param done function Called with the value, or nil and an error
function CLU_REMOTE:getAsync(name, done)
    featureName(name)
    self:executeAsync(featureScript(name), function(result, err)
        if err then return done(nil, err) end
        if result == nil then return done(nil, "no answer") end
        done(featureValue(result))
    end)
end

--- Sets a user feature on the CLU. Blocks until the CLU answers, like execute.
-- @api public
-- @param name string Feature name, e.g. "temp_zadana"
-- @param value any Number, string, boolean or nil
-- @return boolean true when the CLU answered, or nil and an error
function CLU_REMOTE:set(name, value)
    featureName(name)
    local _, err = self:_ask("set(" .. name .. ")", 'setVar("' .. name .. '", ' .. literal(value) .. ')')
    if err then return nil, err end
    return true
end

-- The script set sends, for a write that does not wait for the answer (RemoteFeature)
function CLU_REMOTE._setScript(name, value)
    featureName(name)
    return 'setVar("' .. name .. '", ' .. literal(value) .. ')'
end

-- Bound features changed together go to the CLU in one message, this long (ms) after the first
CLU_REMOTE.BIND_FLUSH_MS = 50

-- A value as the feature's type: true/false to 1/0 for a number, a number to a text
local function asFeature(v, valueType)
    local t = type(v)
    if valueType == "number" and t == "boolean" then
        if v then return 1 end
        return 0
    end
    if valueType == "boolean" and t == "number" then return v ~= 0 end
    if valueType == "string" and (t == "number" or t == "boolean") then return tostring(v) end
    return v
end

-- The CLU's value as the type of the object's default (1/0 to true/false and back), or nil
local function seedValue(v, like)
    if v == nil then return nil end
    if type(like) == "boolean" and type(v) == "number" then return v ~= 0 end
    if type(like) == "number" and type(v) == "boolean" then
        if v then return 1 end
        return 0
    end
    if like ~= nil and type(v) ~= type(like) then return nil end
    return v
end

-- Keeps the value as the feature's at once and queues its setVar (and script) for the CLU
function CLU_REMOTE:_writeBound(feature, value, script)
    local ok, setVar = pcall(feature._writeScript, feature, value, 0)
    if not ok then
        Logger:getShared():warn("CLU_REMOTE %s: bind(%s): %s", tostring(self.id), feature._objId, tostring(setVar))
        return false
    end
    local q = self._boundQueue
    if not q then
        q = { order = {}, items = {} }
        self._boundQueue = q
    end
    local item = q.items[feature._objId]
    if not item then
        item = {}
        q.items[feature._objId] = item
        q.order[#q.order + 1] = feature._objId
    end
    item.setVar = setVar
    -- a write again before the send keeps the script of the change
    item.script = item.script or script
    if StateChange then StateChange.forgetExpected(feature) end
    feature:updateState(value)
    if not q.timer then
        q.timer = EventBus:getShared():setTimeout(function()
            q.timer = nil
            self:_flushBound()
        end, CLU_REMOTE.BIND_FLUSH_MS)
    end
    return true
end

-- Sends the queued writes, the setVars first and then the scripts of their changes, in
-- messages of at most RemoteFeature.MAX_SCRIPT bytes; what does not fit goes in the next one
function CLU_REMOTE:_flushBound()
    local q = self._boundQueue
    if not q or #q.order == 0 then return end
    local wrap = #"(function()  end)()"
    local sets, calls, seen, size, n = {}, {}, {}, wrap, 0
    for i, name in ipairs(q.order) do
        local item = q.items[name]
        local call
        if item.script and not seen[item.script] then call = item.script .. "()" end
        local add = #item.setVar + 1
        if call then add = add + #call + 1 end
        if n > 0 and size + add > RemoteFeature.MAX_SCRIPT then break end
        n = i
        size = size + add
        sets[#sets + 1] = item.setVar
        if call then
            seen[item.script] = true
            calls[#calls + 1] = call
        end
    end
    local rest = {}
    for i = n + 1, #q.order do rest[#rest + 1] = q.order[i] end
    for i = 1, n do q.items[q.order[i]] = nil end
    q.order = rest
    local script
    if #sets == 1 and #calls == 0 then
        script = sets[1]
    else
        for i, call in ipairs(calls) do sets[#sets + 1] = call end
        script = "(function() " .. table.concat(sets, " ") .. " end)()"
    end
    self:executeNoReply(0, script)
    if #q.order > 0 and not q.timer then
        q.timer = EventBus:getShared():setTimeout(function()
            q.timer = nil
            self:_flushBound()
        end, CLU_REMOTE.BIND_FLUSH_MS)
    end
end

local BIND_OPTIONS = { script = true, type = true, map = true }

-- Lua's reserved words: no name for a script call or a feature
local KEYWORDS = {}
for w in ("and break do else elseif end false for function if in local nil not or repeat return then true until while"):gmatch("%S+") do
    KEYWORDS[w] = true
end

-- Binds feature to obj; returns the function that stops it
function CLU_REMOTE:_bindFeature(name, feature, obj, script, map)
    local st = {}
    local read, write = Bind.accessors(obj)
    -- a virtual object at its default (a reload without persist) is no value for the CLU:
    -- nothing is written until it has one, and the CLU's value seeds it (not with map)
    local function unset() return obj._seeded == false and not obj._set end
    local source = {
        _registryPath = obj._registryPath,
        _name = obj._name,
        getValue = function()
            if unset() and not st.started and not map and write then
                local reported, cur = feature:getValue(), read()
                local v = seedValue(reported, cur)
                if v ~= nil then
                    st.fromClu = true
                    pcall(write, v)
                elseif reported ~= nil and not st.mismatch then
                    st.mismatch = true
                    Logger:getShared():debug("CLU_REMOTE %s: bind(%s): the CLU's %s does not fit a %s, not seeded",
                        tostring(self.id), name, tostring(reported), type(cur))
                end
            end
            if unset() then return nil end
            return read()
        end,
        onChange = function(_, cb) return obj:onChange(cb) end,
    }
    local target = {
        _name = feature._registryPath or name,
        -- nothing before the start, so the start is always written (and known)
        getValue = function()
            if st.started then return feature:getValue() end
            return nil
        end,
        setValue = function(_, v)
            v = asFeature(v, feature._valueType)
            -- a start seeded from the CLU: it has the value already
            if not st.started and st.fromClu and Bind.same(feature:getValue(), v) then
                st.started = true
                st.want = v
                return
            end
            -- the first write is the start, not a change
            local run
            if st.started then run = script end
            st.started = true
            -- known before the write, which reports it to the drift check below
            local was = st.want
            st.want = v
            if not self:_writeBound(feature, v, run) then st.want = was end
        end,
    }
    local unbind = bind(source, target, { oneWay = true, map = map })
    local undrift = feature:onChange(function(v)
        if st.dead or st.want == nil or v == nil or Bind.same(v, st.want) then return end
        Logger:getShared():info("CLU_REMOTE %s: %s is %s on the CLU, writing %s again", tostring(self.id),
            name, tostring(v), tostring(st.want))
        self:_writeBound(feature, st.want, nil)
    end)
    return function()
        st.dead = true
        unbind()
        undrift()
    end
end

--- Keeps a user feature equal to an object's value (bind one way, object to feature).
-- Writes it when the value changes, without waiting for the CLU, and again whenever the CLU
-- reports another value (a restart, a configuration from OM, a script that wrote it). The
-- feature is the one picked on the Grenton page, or added for this Lua state; Sync must be
-- on for the CLU's reports, and a feature added after the start is subscribed 3 s later.
-- A type changed on the Grenton page moves the binding to the new object. nil is not written,
-- nor a virtual object's default (no initial, nothing saved, never set): the CLU's value seeds
-- it; with map it is not seeded, and nothing is written until it is set.
-- @api public
-- @param name string Feature name, e.g. "ha_temp_balkon"
-- @param obj table Object with onChange and a value (Remote*, Virtual*, a plugin sensor)
-- @param opts table Optional: {script = "HaZmiana": an OM script run after a write caused by a change; type = "number"|"string"|"boolean" for a feature not on the Grenton page (default: the type of the object's value, else number); map = function(v) as in bind}
-- @return function Call it to remove the binding
-- @usage CLU221000290:bind("ha_pralka", pralka, { script = "HaZmiana" })
function CLU_REMOTE:bind(name, obj, opts)
    featureName(name)
    if KEYWORDS[name] then
        error("CLU_REMOTE: bind: a feature cannot be named " .. name .. ", a Lua keyword", 2)
    end
    if opts ~= nil and type(opts) ~= "table" then
        error("CLU_REMOTE: bind options must be a table, got " .. tostring(opts), 2)
    end
    opts = opts or {}
    for k in pairs(opts) do
        if not BIND_OPTIONS[k] then error("CLU_REMOTE: bind: unknown option " .. tostring(k), 2) end
    end
    local script = opts.script
    if script ~= nil and (type(script) ~= "string" or not script:match("^[%a_][%w_]*$") or KEYWORDS[script]) then
        error("CLU_REMOTE: bind: script must be the name of an OM script, got " .. tostring(script), 2)
    end
    if opts.type ~= nil and not RemoteFeature.TYPES[opts.type] then
        error("CLU_REMOTE: bind: type must be number, string or boolean, got " .. tostring(opts.type), 2)
    end
    local read = Bind.accessors(obj)
    if not read or type(obj.onChange) ~= "function" then
        error("CLU_REMOTE: bind needs an object with onChange and a value, got " .. tostring(obj), 2)
    end
    local ok, v = pcall(read)
    local guess
    if ok and RemoteFeature.TYPES[type(v)] then guess = type(v) end
    local feature, why, path = RemoteFeatures.declare(self, name, opts.type, guess)
    if not feature then error("CLU_REMOTE: bind(" .. name .. "): " .. tostring(why), 2) end

    self._binds = self._binds or {}
    if self._binds[name] then self._binds[name]() end

    local box = { stop = self:_bindFeature(name, feature, obj, script, opts.map) }
    local rebind = function(newFeature)
        Logger:getShared():warn("CLU_REMOTE %s: %s is now a %s feature (Grenton page); the binding moves to it",
            tostring(self.id), name, newFeature._valueType)
        box.stop()
        box.stop = self:_bindFeature(name, newFeature, obj, script, opts.map)
    end
    RemoteFeatures.rebinds[path] = rebind
    local function remove()
        if box.dead then return end
        box.dead = true
        box.stop()
        if RemoteFeatures.rebinds[path] == rebind then RemoteFeatures.rebinds[path] = nil end
        if self._binds[name] == remove then self._binds[name] = nil end
    end
    self._binds[name] = remove
    return remove
end

--- The firmware the CLU reported for get(17), e.g. "04.08.05" or "05.15.12-2607".
-- Asked when its objects are subscribed; nil until the CLU answered.
-- @api public
-- @return string|nil Firmware version
function CLU_REMOTE:firmware()
    return self._firmware
end

-- The firmware in om.lua at import ("4/198"; FwType/FwVersion without leading zeros), or nil
function CLU_REMOTE:_omFirmwareKey()
    local om = self._omFirmware
    if not om or not om.type or not om.version then return nil end
    local t = tostring(om.type):lower():gsub("^0+", "")
    local v = tostring(om.version):lower():gsub("^0+", "")
    return t .. "/" .. v
end

-- Major version of the reported firmware ("04.08.05" -> 4), or nil
function CLU_REMOTE:_firmwareMajor()
    return self._firmware and tonumber(self._firmware:match("^(%d+)%.")) or nil
end

-- Last feature of the CLU object by firmware, from Object Manager's device-interfaces
-- (clu_*.xml): from is the API version (FwVersion in om.lua, 0x198 = 408; major * 100 + minor
-- of get(17)). Within a major the row with the highest from not above the CLU's wins; below
-- the first row, an unknown major or firmware: FEATURES_ALL. 4 and 14 are no feature on any.
CLU_REMOTE.FEATURES = {
    {from = 407, last = 17}, {from = 408, last = 23}, {from = 410, last = 26},
    {from = 501, last = 17}, {from = 502, last = 19}, {from = 504, last = 23},
    {from = 506, last = 24}, {from = 507, last = 30}, {from = 510, last = 32},
    {from = 513, last = 33}, {from = 514, last = 34}, {from = 515, last = 35},
}
CLU_REMOTE.FEATURES_ALL = 17
CLU_REMOTE.NO_FEATURE = {[4] = true, [14] = true}

-- API version of the firmware (408 for "04.08.05" or FwVersion 198): reported first, then om.lua
function CLU_REMOTE:_firmwareApi()
    local major, minor = (self._firmware or ""):match("^(%d+)%.(%d+)%.")
    if major then return tonumber(major) * 100 + tonumber(minor) end
    local om = self._omFirmware and tonumber(tostring(self._omFirmware.version), 16)
    if om and om >= 100 and om < 1000 then return om end
    return nil
end

-- Why the CLU would not have feature index (a read of one it lacks resets it); nil when it has
function CLU_REMOTE:_lacksFeature(index)
    if CLU_REMOTE.NO_FEATURE[index] then return "the CLU object has no feature " .. tostring(index) end
    local api = self:_firmwareApi()
    local last = CLU_REMOTE.FEATURES_ALL
    if api then
        local best
        for _, row in ipairs(CLU_REMOTE.FEATURES) do
            if math.floor(row.from / 100) == math.floor(api / 100) and row.from <= api
               and (not best or row.from > best.from) then
                best = row
            end
        end
        if best then last = best.last end
    end
    if index <= last then return nil end
    if not api then
        local why = self._firmwareAnswered and "reported no firmware version" or "did not report its firmware"
        return string.format("CLU %s %s; feature %d not read", tostring(self.id), why, index)
    end
    local fw = self._firmware or string.format("om.lua %x", api)
    return string.format("CLU %s (firmware %s) has no feature %d", tostring(self.id), fw, index)
end

function CLU_REMOTE:_firmwareScript()
    local name = tostring(self.id)
    if not name:match("^CLU") then name = "CLU" .. name end
    return name .. ":get(" .. CLU_REMOTE.FEATURE_FIRMWARE .. ")"
end

-- Keeps an answer to get(17) shaped like a version (04.08.05, 05.15.12-2607); anything
-- else, a value like 21.5 included, forgets it. nil means the CLU did not answer.
function CLU_REMOTE:_setFirmware(result)
    self._firmwareAnswered = result ~= nil
    local s = type(result) == "string" and result:match('^%s*"?([^"]-)"?%s*$') or nil
    if s and s:match("^%d+%.%d+%.%d+%-?%w*$") then self._firmware = s else self._firmware = nil end
    return self._firmware
end

-- Forgets the firmware (the CLU stopped answering); the next subscribe or poll asks again
function CLU_REMOTE:_forgetFirmware()
    self._firmware = nil
    self._firmwareAnswered = false
end

-- Asks the CLU for its firmware, blocking; delayMs spaces the next message to this CLU
function CLU_REMOTE:_checkFirmware(delayMs)
    if not __go_send_command then return nil end
    local result, err = __go_send_command(numericIPToString(self.address), self:_firmwareScript(), delayMs or 0)
    if err then
        Logger:getShared():warn("CLU_REMOTE %s: no answer to get(17): %s", tostring(self.id), tostring(err))
        self:_unreachable()
        return self:_setFirmware(nil)
    end
    if result ~= nil then self:_answered() end
    return self:_setFirmware(result)
end

-- Seconds a CLU that did not answer get(17) is not asked again
CLU_REMOTE.FIRMWARE_RETRY_SECONDS = 60

-- Whether the CLU did not answer get(17) within FIRMWARE_RETRY_SECONDS (a read waits for it)
function CLU_REMOTE:_firmwareSilent()
    return self._firmwareSilentAt ~= nil and os.time() - self._firmwareSilentAt < CLU_REMOTE.FIRMWARE_RETRY_SECONDS
end

-- Asks without blocking; done(firmware, answered) gets nil firmware also when the answer
-- is not a version, answered false when the CLU did not answer. One get(17) in flight per CLU
function CLU_REMOTE:_checkFirmwareAsync(done)
    if self._firmwareWaiting then
        if done then table.insert(self._firmwareWaiting, done) end
        return
    end
    self._firmwareWaiting = { done }
    local ok, perr = pcall(self.executeAsync, self, self:_firmwareScript(), function(result, err)
        if err then self:_unreachable() end
        local fw = self:_setFirmware(not err and result or nil)
        self._firmwareSilentAt = not self._firmwareAnswered and os.time() or nil
        local waiting = self._firmwareWaiting or {}
        self._firmwareWaiting = nil
        for _, fn in ipairs(waiting) do
            local fok, ferr = pcall(fn, fw, self._firmwareAnswered)
            if not fok then Logger:getShared():warn("CLU_REMOTE %s: firmware callback: %s", tostring(self.id), tostring(ferr)) end
        end
    end)
    if not ok then
        self._firmwareWaiting = nil
        error(perr, 0)
    end
end

-- "CLU<serial>", the prefix of its objects' paths
function CLU_REMOTE:_serial()
    local name = tostring(self.id)
    if not name:match("^CLU") then name = "CLU" .. name end
    return name
end

-- A CLU is offline after this many missed answers in a row, and this long since its last
-- answer: one lost UDP packet must not make its devices flap
CLU_REMOTE.OFFLINE_MISSES = 3
CLU_REMOTE.OFFLINE_SECONDS = 60
CLU_REMOTE._now = os.time -- tests replace it

-- Any answer (command reply, report, renewal answer, poll) makes the CLU available
function CLU_REMOTE:_answered()
    self._answers = (self._answers or 0) + 1
    self._misses = 0
    self._lastSeen = CLU_REMOTE._now()
    self:_setAvailable(true)
end

-- A renewal, poll or firmware check it did not answer counts a miss; enough of them (or a
-- send that failed here, now) make it unavailable
function CLU_REMOTE:_unreachable(now)
    self._misses = (self._misses or 0) + 1
    local quiet = self._lastSeen == nil or CLU_REMOTE._now() - self._lastSeen >= CLU_REMOTE.OFFLINE_SECONDS
    if now or (self._misses >= CLU_REMOTE.OFFLINE_MISSES and quiet) then self:_setAvailable(false) end
end

-- Available until it fails to answer (_available false); a change goes to StateBus as
-- "availability_changed" {clu = "CLU<serial>", available}
function CLU_REMOTE:_setAvailable(on)
    local was = self._available ~= false
    self._available = on
    if was == on then return end
    if on then
        Logger:getShared():info("CLU_REMOTE %s answers again", self:_serial())
    else
        Logger:getShared():warn("CLU_REMOTE %s does not answer: its objects are unavailable", self:_serial())
    end
    local bus = StateBus and StateBus:getShared()
    if bus then bus:emit("availability_changed", { clu = self:_serial(), available = on }) end
end

function CLU_REMOTE:add_event(eventName, callback)
    self.eventBus:on(self, eventName, callback)
end

function CLU_REMOTE:__getState()
    return {
        id = self.id,
        address = self.address,
        type = 'CLU_REMOTE',
    }
end

return CLU_REMOTE