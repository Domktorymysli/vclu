--- A user feature of a CLU (a variable defined in Object Manager) kept as an object
-- CLU<serial>.<name>. The Grenton page adds it; RemoteFeatures reads its value.
-- Events OnChange. Exposed read-only: a number as a number (Home Assistant shows a
-- sensor), a string as text, a boolean as a sensor.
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

-- Writes and reads share one counter, so an answer to a read sent before a write is known
RemoteFeature._seq = 0
function RemoteFeature.nextSeq()
    RemoteFeature._seq = RemoteFeature._seq + 1
    return RemoteFeature._seq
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

local function label(self)
    return tostring(self._clu and self._clu.id or "CLU") .. "." .. tostring(self._objId)
end

--- The value last read from the CLU (or written by setValue); nil before the first read.
-- @api public
-- @return number|string|boolean|nil
function RemoteFeature:getValue()
    return self._lastState
end

--- Writes the feature on the CLU (setVar, without waiting for the answer); the value is
-- kept at once and the next read confirms it.
-- @api public
-- @param value number|string|boolean A value of the feature's type
function RemoteFeature:setValue(value)
    local t = type(value)
    if t ~= self._valueType or (t == "number" and value - value ~= 0) then
        error(label(self) .. ": setValue takes a " .. self._valueType .. ", got " .. tostring(value), 2)
    end
    -- longer than a read gives back, the value would never be read as written
    local maxValue = RemoteFeatures and RemoteFeatures.MAX_VALUE or 200
    if t == "string" and #value > maxValue then
        error(label(self) .. ": a text of at most " .. maxValue .. " bytes, got " .. #value, 2)
    end
    local script = CLU_REMOTE._setScript(self._objId, value)
    local maxScript = RemoteFeatures and RemoteFeatures.MAX_SCRIPT or 1200
    if #script > maxScript then
        error(label(self) .. ": the write is " .. #script .. " bytes, the CLU takes at most " .. maxScript, 2)
    end
    if StateChange then StateChange.forgetExpected(self) end
    self._setSeq = RemoteFeature.nextSeq()
    self._clu:executeNoReply(0, script)
    self:updateState(value)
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
-- @param options table Expose options
function RemoteFeature:expose(options)
    local opts = {}
    for k, v in pairs(options or {}) do opts[k] = v end
    opts.readonly = true
    return RemoteObject.expose(self, opts)
end

return RemoteFeature
