--- Remote presence sensor: a CLU's PresenceSensor object (class 40, PRE....; Z-Wave CLUs).
-- The value is PresenceDetected, feature 2: feature 0 is Timeout, the seconds presence is held.
-- Indices from Object Manager's device-interfaces: v1 has features 0 Timeout, 1 State (sensor
-- running), 2 PresenceDetected, 3 TimeFromLastPresence; v2 adds 4-6, never read here since a
-- CLU asked for a feature it lacks can reset. Read only: no setting or method is sent.
-- @module objects.RemotePresenceSensor
-- @inherits RemoteObject

RemotePresenceSensor = setmetatable({}, {__index = RemoteObject})
RemotePresenceSensor.__index = RemotePresenceSensor

local PRESENCE = 2
-- The last feature every version has
local LAST_COMMON = 3

--- Creates a new RemotePresenceSensor instance.
-- @param clu CLU_REMOTE The CLU the sensor runs on
-- @param objId string The sensor's id (e.g. "PRE0001")
-- @param name string Optional name
-- @return RemotePresenceSensor The new remote presence sensor instance
function RemotePresenceSensor:new(clu, objId, name)
    local obj = RemoteObject.new(self, clu, objId, name)
    obj._type = "PRESENCE_SENSOR"
    obj._allowedMethods = {"getValue", "isActive"}
    RemoteObject._setGuard(obj, function(o, kind, index)
        if kind ~= "get" then return tostring(o._objId) .. ": a presence sensor is read only" end
        local n = tonumber(index)
        if not n or n < 0 or n > LAST_COMMON then
            return string.format("%s: feature %s is not on every PresenceSensor version", tostring(o._objId), tostring(index))
        end
    end)
    return obj
end

-- The feature that holds the value (Wire)
function RemotePresenceSensor:_valueIndex() return PRESENCE end

--- Features to subscribe to: presence only.
-- @return table Feature indexes
function RemotePresenceSensor:subscribeFeatures() return {PRESENCE} end

--- Turns a reported feature value into the object's value.
-- @param index number Feature index
-- @param value any Reported value
-- @return number|nil 1 presence, 0 none; nil for another feature
function RemotePresenceSensor:fromFeature(index, value)
    if index ~= PRESENCE then return nil end
    return tonumber(value)
end

--- Gets the presence (from local cache).
-- @return number|nil 1 presence, 0 none, nil until reported
function RemotePresenceSensor:getValue()
    return self._lastState
end

--- Tells whether presence is detected.
-- @return boolean
function RemotePresenceSensor:isActive()
    return self._lastState == 1
end

return RemotePresenceSensor
