--- Objects of Z-Wave devices behind a CLU Z-Wave whose numbers differ from TF-Bus (#440).
-- From Object Manager's device-interfaces (module_*zwave*), not checked on hardware.
-- The others use TF-Bus classes: relay (52) RemoteSwitch, input (53) and binary sensor (25)
-- RemoteSensor, LED (71) RemoteLedChannel.
-- @module objects.RemoteZWave

--- Older roller (class 59): execute 0 Up, 1 Down, 3 Stop; feature 2 State (the OM import sets
-- FEATURE_STATE = 0 on Grenton's roller on firmware API 0). No slats; a position (feature 4,
-- execute 7 with the position only) only where the import sets _hasPosition.
-- Why a Z-Wave object has no feature index (reading one can reset the CLU); nil when it has
local function lacks(self, index, has, what)
    if index and has[index] then return nil end
    return string.format("%s: %s has no feature %s", tostring(self._objId), what, tostring(index))
end

-- Up and Down take no time on a device with a position: the position moves it
local function noTime(self, name, time)
    if self._hasPosition and (time or 0) ~= 0 then
        error(name .. ": " .. tostring(self._objId) .. " takes no time (Z-Wave roller with a position)", 3)
    end
end

RemoteZWaveRoller = setmetatable({}, {__index = RemoteCover})
RemoteZWaveRoller.__index = RemoteZWaveRoller
RemoteZWaveRoller.FEATURE_STATE = 2
RemoteZWaveRoller.FEATURE_POSITION = 4
RemoteZWaveRoller.METHOD_SET_POSITION = 7

--- Sets the cover to a position, on a device that has one; others have no such method.
-- @param position number Target position (0 = closed, 100 = open)
function RemoteZWaveRoller:setPosition(position)
    if not self._hasPosition then
        error("setPosition: " .. tostring(self._objId) .. " has no position (Z-Wave roller, class 59)", 2)
    end
    position = math.floor(math.max(0, math.min(100, position)) + 0.5)
    self:execute(self.METHOD_SET_POSITION, position)
end

--- Class 59 has no slats.
function RemoteZWaveRoller:setTilt()
    error("setTilt: " .. tostring(self._objId) .. " has no slats (Z-Wave roller, class 59)", 2)
end

function RemoteZWaveRoller:open(time) noTime(self, "open", time) return RemoteCover.open(self, time) end
function RemoteZWaveRoller:close(time) noTime(self, "close", time) return RemoteCover.close(self, time) end

-- Features 0 and 1 are on every class-59 device, the position only on two
function RemoteZWaveRoller:_lacksFeature(index)
    return lacks(self, index, {[0] = true, [1] = true, [self.FEATURE_STATE] = true,
        [self.FEATURE_POSITION] = self._hasPosition or nil}, "Z-Wave roller (class 59)")
end

--- Roller v2 (class 69): feature 2 State, 4 Position, 6 LamelPosition; execute 7 SetPosition
-- (the position only) and 9 SetLamelPosition. Up, Down and Stop are 0, 1 and 3 as on TF-Bus.
RemoteZWaveCover = setmetatable({}, {__index = RemoteCover})
RemoteZWaveCover.__index = RemoteZWaveCover
RemoteZWaveCover.FEATURE_STATE = 2
RemoteZWaveCover.FEATURE_POSITION = 4
RemoteZWaveCover.FEATURE_TILT = 6
RemoteZWaveCover.METHOD_SET_POSITION = 7
RemoteZWaveCover.METHOD_SET_TILT = 9

function RemoteZWaveCover:new(clu, objId, name)
    local obj = RemoteCover.new(self, clu, objId, name)
    obj._hasPosition = true
    return obj
end

--- Sets the cover to a position; SetPosition has no slat argument here.
-- @param position number Target position (0 = closed, 100 = open)
function RemoteZWaveCover:setPosition(position)
    position = math.floor(math.max(0, math.min(100, position)) + 0.5)
    self:execute(self.METHOD_SET_POSITION, position)
end

function RemoteZWaveCover:open(time) noTime(self, "open", time) return RemoteCover.open(self, time) end
function RemoteZWaveCover:close(time) noTime(self, "close", time) return RemoteCover.close(self, time) end

local coverFeatures = {[2] = true, [4] = true, [6] = true, [7] = true, [8] = true, [9] = true, [10] = true, [11] = true}
function RemoteZWaveCover:_lacksFeature(index)
    return lacks(self, index, coverFeatures, "Z-Wave roller v2 (class 69)")
end

--- Dimmer (class 60): execute 0 Switch, 1 SwitchOn, 2 SwitchOff, 3 Hold; feature 0 Value,
-- 2 MaxValue. The value is 0..1 or 0..100 by device and firmware, which the project does not
-- tell: MaxValue (1 or 100 by default) does, so it is read first and the value waits for it.
-- No ramp feature on every device: setValue takes none; on one without RampTime (_noRamp,
-- set by the import) the methods take no ramp either.
RemoteZWaveDimmer = setmetatable({}, {__index = RemoteLight})
RemoteZWaveDimmer.__index = RemoteZWaveDimmer
RemoteZWaveDimmer.METHODS = { switch = 0, switchOn = 1, switchOff = 2, hold = 3 }
RemoteZWaveDimmer.FEATURE_MAX = 2

function RemoteZWaveDimmer:subscribeFeatures()
    return {RemoteZWaveDimmer.FEATURE_MAX, 0}
end

--- A reported Value on vclu's dimmer scale (0..1); MaxValue only sets the scale.
function RemoteZWaveDimmer:fromFeature(index, value)
    local v = tonumber(value)
    if index == RemoteZWaveDimmer.FEATURE_MAX then
        if v then self._scale = v > 1 and 100 or 1 end
        return nil
    end
    if index ~= 0 or not v then return value end
    if not self._scale then return nil end
    return v / self._scale
end

--- Sets the brightness (0.0 to 1.0) on the device's scale.
-- @param value number Brightness value
function RemoteZWaveDimmer:setValue(value)
    if not self._scale then
        error("setValue: " .. tostring(self._objId) .. " has not reported its MaxValue yet", 2)
    end
    value = math.max(0, math.min(1, tonumber(value) or 0))
    local raw = value
    if self._scale == 100 then raw = math.floor(value * 100 + 0.5) end
    self:set(0, raw)
end

-- set(0) stores the value it sends: on vclu's scale
function RemoteZWaveDimmer:_valueOfSet(raw)
    return raw / (self._scale or 1)
end

-- Feature 3 RampTime and the methods' ramp only where the device has them
local function noRamp(self, name, ramp)
    if ramp ~= nil and self._noRamp then
        error(name .. ": " .. tostring(self._objId) .. " takes no ramp (Z-Wave dimmer without RampTime)", 3)
    end
end
function RemoteZWaveDimmer:switchOn(time, ramp) noRamp(self, "switchOn", ramp) return RemoteLight.switchOn(self, time, ramp) end
function RemoteZWaveDimmer:switchOff(time, ramp) noRamp(self, "switchOff", ramp) return RemoteLight.switchOff(self, time, ramp) end
function RemoteZWaveDimmer:toggle(time, ramp) noRamp(self, "toggle", ramp) return RemoteLight.toggle(self, time, ramp) end
function RemoteZWaveDimmer:dim(ramp) noRamp(self, "dim", ramp) return RemoteLight.dim(self, ramp) end

function RemoteZWaveDimmer:_lacksFeature(index)
    return lacks(self, index, {[0] = true, [1] = true, [2] = true, [3] = not self._noRamp or nil}, "Z-Wave dimmer (class 60)")
end
