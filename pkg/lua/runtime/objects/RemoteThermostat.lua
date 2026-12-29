--- Remote thermostat class for a CLU's Thermostat objects (class 18, THE....).
-- The value is the temperature at the thermostat's sensor; the target, the set point,
-- the state and the mode are kept aside. Indices from Object Manager's device-interfaces
-- (object Thermostat v2): features 3 PointValue (set by hand), 6 State (1 active),
-- 8 Mode (0 PointValue, 1 holiday, 2 auto, 3 heat-up), 12 TargetTemp (in effect, with the
-- mode), 14 CurrentTemp; method set 3 SetPointValue; execute 0 Start, 1 Stop, 4 HeatUp(°C, min),
-- 5/6 HolidayModeStart/Stop, 7/8 AutoModeStart/Stop (the same in Thermostat v1 and v2; set 8
-- SetMode is v2 only, so modes go by the execute methods).
-- @module objects.RemoteThermostat
-- @inherits RemoteObject

RemoteThermostat = setmetatable({}, {__index = RemoteObject})
RemoteThermostat.__index = RemoteThermostat

RemoteThermostat.FEATURE_POINT = 3
RemoteThermostat.FEATURE_STATE = 6
RemoteThermostat.FEATURE_MODE = 8
RemoteThermostat.FEATURE_TARGET = 12
RemoteThermostat.FEATURE_CURRENT = 14

RemoteThermostat.METHOD_START = 0
RemoteThermostat.METHOD_STOP = 1
RemoteThermostat.METHOD_HEAT_UP = 4
RemoteThermostat.METHOD_HOLIDAY_START = 5
RemoteThermostat.METHOD_HOLIDAY_STOP = 6
RemoteThermostat.METHOD_AUTO_START = 7
RemoteThermostat.METHOD_AUTO_STOP = 8

-- Modes setMode takes: 0 set point, 1 holiday, 2 auto (the CLU's schedule). 3 heat-up is
-- reported, and started by heatUp(), which needs a rise and a time.
RemoteThermostat.MODES = {0, 1, 2}

-- Events besides OnChange that change what the object shows (a panel redraws on them)
RemoteThermostat.CHANGE_EVENTS = {"OnSettingsChange"}

local ASIDE = {
    [RemoteThermostat.FEATURE_POINT] = "_point",
    [RemoteThermostat.FEATURE_STATE] = "_state",
    [RemoteThermostat.FEATURE_MODE] = "_mode",
    [RemoteThermostat.FEATURE_TARGET] = "_target",
}

--- Creates a new RemoteThermostat instance.
-- @param clu CLU_REMOTE The CLU the thermostat runs on
-- @param objId string The thermostat's id (e.g. "THE0855")
-- @param name string Optional name
-- @return RemoteThermostat The new remote thermostat instance
function RemoteThermostat:new(clu, objId, name)
    local obj = RemoteObject.new(self, clu, objId, name)
    obj._type = "THERMOSTAT"
    obj._allowedMethods = {"getValue", "getTarget", "getSetpoint", "setSetpoint", "getState", "getMode",
        "setMode", "start", "stop", "heatUp"}
    return obj
end

-- Features of each object version, in report order: the settings first, the temperature last
local T = RemoteThermostat
RemoteThermostat.FEATURES = {
    [1] = {T.FEATURE_STATE, T.FEATURE_MODE, T.FEATURE_POINT, T.FEATURE_TARGET}, -- v1: no CurrentTemp
    [2] = {T.FEATURE_STATE, T.FEATURE_MODE, T.FEATURE_POINT, T.FEATURE_TARGET, T.FEATURE_CURRENT},
}

-- Object version and how values are followed, by CLU firmware; for each field the first
-- matching row wins. om: FwType/FwVersion in om.lua, omType: FwType alone; major: the
-- firmware the CLU reports for get(17) (unknown matches no major row).
-- Versions from Object Manager 1.7 device-interfaces (clu_*_ft…_fv….xml, object Thermostat).
-- Subscribed only where known to be safe; firmware 4.x (CLU v1.0) is not verified (#67).
RemoteThermostat.FIRMWARE = {
    {om = "3/197", version = 1},           -- clu_ft00000003_fv197
    {om = "3/1f5", version = 1},           -- clu_ZWAVE_ft00000003_fv1f5
    {omType = "4", follow = "poll"},       -- CLU v1.0, clu_ZWAVE_ft00000004_* (04.08.05)
    {major = 5, follow = "subscribe"},     -- 5.x reported by the CLU (e.g. 05.15.12)
    {version = 2, follow = "poll"},        -- all others: 4.x, unknown, a major not listed
}

--- The object version and how RemoteSubscription follows its values on its CLU.
-- Only a row of FIRMWARE says "subscribe"; anything else, a CLU that has not reported
-- its firmware included, is polled.
-- @return number version, string "subscribe" or "poll"
function RemoteThermostat:_plan()
    local clu = self._clu or {}
    local om = clu._omFirmwareKey and clu:_omFirmwareKey()
    local omType = om and om:match("^(%w+)/")
    local major = clu._firmwareMajor and clu:_firmwareMajor()
    local version, follow
    for _, row in ipairs(RemoteThermostat.FIRMWARE) do
        if (row.om == nil or row.om == om) and (row.omType == nil or row.omType == omType)
           and (row.major == nil or row.major == major) then
            version = version or row.version
            follow = follow or row.follow
        end
    end
    -- proxies imported before #67 mark v1 with _version
    return self._version or version, follow
end

--- Features to subscribe to (or poll), in report order, for the object version on its CLU.
-- @return table Feature indexes
function RemoteThermostat:subscribeFeatures()
    local version = self:_plan()
    local f = {}
    for i, index in ipairs(RemoteThermostat.FEATURES[version] or RemoteThermostat.FEATURES[2]) do f[i] = index end
    return f
end

-- Why the thermostat's version on its CLU has no feature index (v1: CurrentTemp); nil when it has
function RemoteThermostat:_lacksFeature(index)
    local version = self:_plan()
    local mine = {}
    for _, f in ipairs(RemoteThermostat.FEATURES[version] or RemoteThermostat.FEATURES[2]) do mine[f] = true end
    for _, f in ipairs(RemoteThermostat.FEATURES[2]) do
        if f == index and not mine[f] then
            return string.format("%s: Thermostat v%s on its CLU has no feature %d", tostring(self._objId), tostring(version), index)
        end
    end
    return nil
end

--- Turns a reported feature value into the object's value.
-- @param index number Feature index
-- @param value any Reported value
-- @return any The temperature, or nil for a setting (kept aside)
function RemoteThermostat:fromFeature(index, value)
    local field = ASIDE[index]
    if not field then return tonumber(value) end
    self:_setAside(field, tonumber(value))
    return nil
end

function RemoteThermostat:_setAside(field, value)
    local old = self[field]
    self[field] = value
    if value ~= old then self:emit("OnSettingsChange", field, value, old) end
end

--- Gets the temperature at the thermostat's sensor (from local cache).
-- @return number|nil Current temperature in °C, nil until reported
function RemoteThermostat:getValue()
    return self._lastState
end

--- Gets the target temperature in effect (the set point, the holiday value or the schedule's).
-- @return number|nil Target temperature in °C, nil until reported
function RemoteThermostat:getTarget()
    return self._target
end

--- Gets the temperature set by hand (PointValue).
-- @return number|nil Set point in °C, nil until reported
function RemoteThermostat:getSetpoint()
    return self._point
end

--- Sets the temperature by hand (SetPointValue); the target follows in manual mode.
-- @param value number Set point in °C
function RemoteThermostat:setSetpoint(value)
    value = tonumber(value)
    if not value then return end
    self:set(RemoteThermostat.FEATURE_POINT, value)
    self:_setAside("_point", value)
end

--- Gets the state: 1 active, 0 stopped.
-- @return number|nil State, nil until reported
function RemoteThermostat:getState()
    return self._state
end

--- Gets the mode: 0 set point, 1 holiday, 2 auto (schedule), 3 heat-up.
-- @return number|nil Mode, nil until reported
function RemoteThermostat:getMode()
    return self._mode
end

--- Starts regulating (Start, State 1). Shown at once; the CLU's next report confirms it.
function RemoteThermostat:start()
    self:execute(RemoteThermostat.METHOD_START)
    self:_setAside("_state", 1)
end

--- Stops regulating (Stop, State 0). Shown at once; the CLU's next report confirms it.
function RemoteThermostat:stop()
    self:execute(RemoteThermostat.METHOD_STOP)
    self:_setAside("_state", 0)
end

--- Sets the mode: 0 set point (holiday and auto stopped), 1 holiday (HolidayModeStart),
-- 2 auto, the target from the CLU's schedule (holiday stopped, AutoModeStart). The mode is
-- shown at once; the target in effect comes with the CLU's next report.
-- @param mode number 0, 1 or 2
function RemoteThermostat:setMode(mode)
    local T = RemoteThermostat
    if mode == 0 then
        self:execute(T.METHOD_HOLIDAY_STOP)
        self:execute(T.METHOD_AUTO_STOP)
    elseif mode == 1 then
        self:execute(T.METHOD_HOLIDAY_START)
    elseif mode == 2 then
        self:execute(T.METHOD_HOLIDAY_STOP)
        self:execute(T.METHOD_AUTO_START)
    else
        error("RemoteThermostat:setMode: mode must be 0 (set point), 1 (holiday) or 2 (auto)", 2)
    end
    self:_setAside("_mode", mode)
end

--- Raises the set point by delta °C for minutes (HeatUp, mode 3); the CLU ends it by itself.
-- @param delta number Rise in °C, above 0 and at most 15
-- @param minutes number How long, whole minutes above 0
function RemoteThermostat:heatUp(delta, minutes)
    delta, minutes = tonumber(delta), tonumber(minutes)
    if not delta or delta <= 0 or delta > 15 then
        error("RemoteThermostat:heatUp: delta must be above 0 and at most 15 °C", 2)
    end
    if not minutes or minutes < 1 or minutes ~= math.floor(minutes) then
        error("RemoteThermostat:heatUp: minutes must be a whole number above 0", 2)
    end
    self:execute(RemoteThermostat.METHOD_HEAT_UP, delta, minutes)
    self:_setAside("_mode", 3)
end

return RemoteThermostat
