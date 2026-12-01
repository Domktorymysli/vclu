--- A user feature of a CLU (a variable defined in Object Manager) kept as an object
-- CLU<serial>.<name>. The Grenton page adds it; RemoteSubscription subscribes it (an entry
-- "name" in clientRegister) and the CLU reports its changes.
-- Events OnChange. Exposed read-only: a number as a number (Home Assistant shows a
-- sensor), a string as text, a boolean as a sensor; not to HomeKit.
-- @module objects.RemoteFeature
-- @inherits RemoteObject

RemoteFeature = setmetatable({}, {__index = RemoteObject})
RemoteFeature.__index = RemoteFeature
RemoteFeature._isFeature = true
RemoteFeature._keepStrings = true

--- The object type for each value type the CLU can answer
RemoteFeature.TYPES = {
    number = "CLU_FEATURE_NUMBER",
    string = "CLU_FEATURE_TEXT",
    boolean = "CLU_FEATURE_BOOLEAN",
}

local EXPOSE = { number = "number", string = "text", boolean = "sensor" }

--- The longest text setValue writes, and the longest write script; the CLU drops a request
-- over 1472 bytes after encryption
RemoteFeature.MAX_VALUE = 200
RemoteFeature.MAX_SCRIPT = 1200

local ESCAPES = { n = "\n", r = "\r", t = "\t", a = "\a", b = "\b", f = "\f", v = "\v",
    ["\\"] = "\\", ['"'] = '"', ["'"] = "'", ["\n"] = "\n" }

--- A text as the CLU reports it ("off", with Lua escapes) as the text itself, or nil when it
-- is not one quoted string.
-- @param raw string The reported value with its quotes
-- @return string|nil
function RemoteFeature.unquote(raw)
    local body = type(raw) == "string" and raw:match('^"(.*)"$')
    if not body then return nil end
    local out, i, n = {}, 1, #body
    while i <= n do
        local c = body:sub(i, i)
        if c == '"' then return nil end
        if c ~= "\\" then
            out[#out + 1] = c
            i = i + 1
        else
            local e = body:sub(i + 1, i + 1)
            local digits = body:match("^%d%d?%d?", i + 1)
            local hex = body:match("^x(%x%x)", i + 1)
            if hex then
                out[#out + 1] = string.char(tonumber(hex, 16))
                i = i + 4
            elseif digits then
                local code = tonumber(digits)
                if code > 255 then return nil end
                out[#out + 1] = string.char(code)
                i = i + 1 + #digits
            elseif ESCAPES[e] then
                out[#out + 1] = ESCAPES[e]
                i = i + 2
            else
                return nil
            end
        end
    end
    return table.concat(out)
end

local function label(self)
    return tostring(self._clu and self._clu.id or "CLU") .. "." .. tostring(self._objId)
end

--- Creates a feature object.
-- @param clu CLU_REMOTE The CLU that has the feature
-- @param name string Feature name, a Lua identifier
-- @param valueType string "number", "string" or "boolean"
-- @return RemoteFeature
function RemoteFeature:new(clu, name, valueType)
    if type(name) ~= "string" or not name:match("^[%a_][%w_]*$") then
        error("RemoteFeature:new: name must be a Lua identifier, got " .. tostring(name), 2)
    end
    if not RemoteFeature.TYPES[valueType] then
        error("RemoteFeature:new: type must be number, string or boolean, got " .. tostring(valueType), 2)
    end
    local obj = RemoteObject.new(self, clu, name, name)
    obj._type = RemoteFeature.TYPES[valueType]
    obj._valueType = valueType
    obj._allowedMethods = {"getValue", "setValue"}
    return obj
end

--- A reported value as the feature's value: a number, a quoted text, true/false. nil means
-- the CLU has no such feature: the object is missing (no value) until a report brings one.
-- @param index any Unused (a feature has one entry)
-- @param raw any The value as the report parser gives it
-- @return number|string|boolean|nil
function RemoteFeature:fromFeature(index, raw)
    if raw == "nil" then
        if not self._missing then
            Logger:getShared():warn("[Features] %s: the CLU has no such user feature", label(self))
        end
        self._missing = true
        return nil
    end
    local v
    if self._valueType == "number" then
        v = type(raw) == "number" and raw or nil
        -- gopher-lua reads "1e+20" (Lua 5.1 prints big and small numbers so) only with a point
        if type(raw) == "string" and raw:match("^[+-]?%d+%.?%d*[eE][+-]?%d+$") then
            v = tonumber(raw) or tonumber((raw:gsub("^([+-]?%d+)([eE])", "%1.0%2")))
        end
    elseif self._valueType == "string" then
        v = RemoteFeature.unquote(raw)
    elseif raw == "true" or raw == true then
        v = true
    elseif raw == "false" or raw == false then
        v = false
    end
    if v == nil then
        if not self._typeWarned then
            self._typeWarned = true
            Logger:getShared():warn("[Features] %s: the CLU reports %s, not a %s; add it again with its type",
                label(self), tostring(raw), self._valueType)
        end
        return nil
    end
    self._missing = false
    return v
end


--- The value last reported by the CLU (or written by setValue); nil before the first report.
-- @api public
-- @return number|string|boolean|nil
function RemoteFeature:getValue()
    return self._lastState
end

--- Writes the feature on the CLU (setVar, without waiting for the answer); the value is
-- kept at once and the CLU's report confirms it.
-- @api public
-- @param value number|string|boolean A value of the feature's type
function RemoteFeature:setValue(value)
    local script = self:_writeScript(value, 3)
    if StateChange then StateChange.forgetExpected(self) end
    self._clu:executeNoReply(0, script)
    self:updateState(value)
end

-- The setVar that writes value, or an error at the given level
function RemoteFeature:_writeScript(value, level)
    local t = type(value)
    if t ~= self._valueType or (t == "number" and value - value ~= 0) then
        error(label(self) .. ": setValue takes a " .. self._valueType .. ", got " .. tostring(value), level)
    end
    -- longer than a read gives back, the value would never be read as written
    if t == "string" and #value > RemoteFeature.MAX_VALUE then
        error(label(self) .. ": a text of at most " .. RemoteFeature.MAX_VALUE .. " bytes, got " .. #value, level)
    end
    local script = CLU_REMOTE._setScript(self._objId, value)
    if #script > RemoteFeature.MAX_SCRIPT then
        error(label(self) .. ": the write is " .. #script .. " bytes, the CLU takes at most " .. RemoteFeature.MAX_SCRIPT, level)
    end
    return script
end

--- set(0, v) is setValue; a feature has no other features.
-- @param index number 0
-- @param value any The value
function RemoteFeature:set(index, value)
    if index == 0 then return self:setValue(value) end
    error(label(self) .. ": a user feature has only its value (set(0, v) or setValue)", 2)
end

--- A user feature has no features by index: getValue gives its value.
function RemoteFeature:get()
    error(label(self) .. ": a user feature has no features by index, use getValue()", 2)
end

--- A user feature has no methods.
function RemoteFeature:execute()
    error(label(self) .. ": a user feature has no methods", 2)
end

function RemoteFeature:_getExposeType()
    return EXPOSE[self._valueType]
end

--- Exposed read-only, whatever the options: Lua and dashboards write it with setValue.
-- Not to HomeKit: a boolean would be a motion sensor there.
-- @param options table Expose options
function RemoteFeature:expose(options)
    local opts = {}
    for k, v in pairs(options or {}) do opts[k] = v end
    opts.readonly = true
    opts.homekit = false
    return RemoteObject.expose(self, opts)
end

return RemoteFeature
