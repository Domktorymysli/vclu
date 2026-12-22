--- Remote read-only numeric sensor for Grenton sensor objects whose value sits at feature 0.
-- Used for panel temperature/light sensors, humidity sensors and analog inputs (AnalogIN). The Grenton type is passed
-- in so it maps to the right expose type (temperature / illuminance / humidity) via TypeMap.
-- @module objects.RemoteValueSensor
-- @inherits RemoteObject

RemoteValueSensor = setmetatable({}, {__index = RemoteObject})
RemoteValueSensor.__index = RemoteValueSensor

--- Creates a new RemoteValueSensor instance.
-- @param clu CLU_REMOTE The CLU instance this sensor belongs to
-- @param objId string The unique identifier of the sensor
-- @param name string Optional name for the sensor
-- @param sensorType string Grenton type (e.g. "PANELSENSTEMP", "PANELSENSLIGHT", "HUMIDITY_SENSOR", "AnalogIN")
-- @return RemoteValueSensor The new remote sensor instance
function RemoteValueSensor:new(clu, objId, name, sensorType)
    local obj = RemoteObject.new(self, clu, objId, name)
    obj._type = sensorType or "ONE_WIRE"  -- mapped to temperature/illuminance/humidity via TypeMap
    obj._allowedMethods = {"getValue"}
    return obj
end

--- Gets the current measured value (from local cache, updated by subscriptions).
-- @return number Current sensor value
function RemoteValueSensor:getValue()
    return self._lastState
end

-- A DIN's handlers, kept on an AnalogIN so a module written for the old proxy (RemoteSensor) loads
for _, method in ipairs({ "onSwitchOn", "onSwitchOff", "onClick", "onLongPress", "onHold" }) do
    RemoteValueSensor[method] = function(self, _)
        if self._type ~= "AnalogIN" then
            error(string.format("%s has no %s", tostring(self._objId), method), 2)
        end
        self._noopWarned = self._noopWarned or {}
        if not self._noopWarned[method] then
            self._noopWarned[method] = true
            Logger:getShared():warn("%s is an analog input, %s never fires", tostring(self._objId), method)
        end
        return self
    end
end

return RemoteValueSensor
