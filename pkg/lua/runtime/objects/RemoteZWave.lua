--- Objects of Z-Wave devices behind a CLU Z-Wave whose numbers differ from TF-Bus (#440).
-- From Object Manager's device-interfaces (module_*zwave*), not checked on hardware.
-- The others use TF-Bus classes: relay (52) RemoteSwitch, input (53) and binary sensor (25)
-- RemoteSensor, LED channel (71) RemoteLedChannel.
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

local function refuse(self, name, why)
    error(name .. ": " .. tostring(self._objId) .. " " .. why, 3)
end

--- Colour of Grenton's LED module v2 (class 70): the functions of LEDRGB (class 9) under other
-- numbers. Execute 3 SetRGBvalue, 4 SwitchOn, 5 SwitchOff, 6 Switch; feature 3 RGB. No hold
-- (execute 7 clears the overcurrent protection) and no white: that is a channel of its own.
RemoteZWaveRGB = setmetatable({}, {__index = RemoteRGBLight})
RemoteZWaveRGB.__index = RemoteZWaveRGB
RemoteZWaveRGB.METHODS = { setValue = 0, setRGB = 3, switchOn = 4, switchOff = 5, switch = 6 }
RemoteZWaveRGB.FEATURE_RGB = 3

function RemoteZWaveRGB:new(clu, objId, name)
    local obj = RemoteRGBLight.new(self, clu, objId, name)
    obj._allowedMethods = {"getValue", "setValue", "getBrightness", "setBrightness", "switchOn", "switchOff", "on", "off", "toggle", "getHue", "setHue", "getSaturation", "setSaturation", "getRGB", "setRGB", "getColor", "setColor"}
    return obj
end

function RemoteZWaveRGB:dim() refuse(self, "dim", "has no hold (Z-Wave LED RGB, class 70)") end
function RemoteZWaveRGB:getWhite() refuse(self, "getWhite", "has no white (Z-Wave LED RGB, class 70)") end
function RemoteZWaveRGB:setWhite() refuse(self, "setWhite", "has no white (Z-Wave LED RGB, class 70)") end

function RemoteZWaveRGB:_lacksFeature(index)
    if index and index >= 0 and index <= 13 then return nil end
    return lacks(self, index, {}, "Z-Wave LED RGB (class 70)")
end

--- RGBW controller (class 62, Fibaro): only features 0 Red, 1 Green, 2 Blue, 3 White (0..255)
-- and 8 RampTime, all by set. The value (0..1) is the brightest of red, green and blue, or
-- the white when they are out; on, off and the brightness are made of the four channels.
RemoteZWaveRGBW = setmetatable({}, {__index = RemoteRGBLight})
RemoteZWaveRGBW.__index = RemoteZWaveRGBW
RemoteZWaveRGBW.FEATURE_RAMP_TIME = 8

function RemoteZWaveRGBW:new(clu, objId, name)
    local obj = RemoteRGBLight.new(self, clu, objId, name)
    obj._hasWhite = true
    obj._reported = {} -- the channels as last reported or sent, by feature
    obj._allowedMethods = {"getValue", "setValue", "getBrightness", "setBrightness", "switchOn", "switchOff", "on", "off", "toggle", "getHue", "setHue", "getSaturation", "setSaturation", "getRGB", "setRGB", "getColor", "setColor", "getWhite", "setWhite"}
    return obj
end

function RemoteZWaveRGBW:subscribeFeatures() return {0, 1, 2, 3} end

local rgbwFeatures = {[0] = true, [1] = true, [2] = true, [3] = true, [8] = true}
function RemoteZWaveRGBW:_lacksFeature(index)
    return lacks(self, index, rgbwFeatures, "Z-Wave RGBW (class 62)")
end

local function byte(v) return math.max(0, math.min(255, math.floor((tonumber(v) or 0) + 0.5))) end

--- Keeps a reported channel; the value comes of all four (reportedValue).
function RemoteZWaveRGBW:fromFeature(index, value)
    if index <= 3 and tonumber(value) then self._reported[index] = byte(value) end
    return nil
end

-- Channels changing within this many seconds are one change: a CLU reports them one by one,
-- and a ramp through the values between.
local SETTLE_SECONDS = 2

local function sameLight(a, b)
    if not (a and b) then return a == b end
    return a.value == b.value and a.r == b.r and a.g == b.g and a.b == b.b and a.white == b.white
end

-- Keeps what on brings back: the brightest state of the change that put the light out, not the
-- last one before it, which may be half out (the colour gone, the white still to go).
-- light: {value, r, g, b, white}, nil when out; own: a state vclu asked for
function RemoteZWaveRGBW:_remember(light, own)
    if sameLight(light, self._light) and not own then return end
    local now = os.clock()
    if light and own then
        self._kept = light
    else
        if not self._changedAt or now - self._changedAt > SETTLE_SECONDS then
            self._kept = self._light or light or self._kept
        end
        local kept = self._kept
        if light and (not kept or light.value * 255 + light.white >= kept.value * 255 + kept.white) then
            self._kept = light
        end
    end
    self._light, self._changedAt = light, now
end

-- What on brings back: the light as it is, or as it was before it went out; nil when not known
function RemoteZWaveRGBW:_last() return self._light or self._kept end

--- The value the four channels make, with the colour and the white kept aside; nil until
-- all four are known.
-- @param own boolean True for channels vclu has just sent
-- @return number|nil 0..1
function RemoteZWaveRGBW:reportedValue(own)
    local ch = self._reported
    local r, g, b, w = ch[0], ch[1], ch[2], ch[3]
    if not (r and g and b and w) then return nil end
    local m = math.max(r, g, b)
    if m > 0 then
        -- a dim colour is coarse: the one kept stays while it gives these channels
        local c, k = self._color, m / 255
        if not (c and math.abs(c.r * k - r) <= 1 and math.abs(c.g * k - g) <= 1 and math.abs(c.b * k - b) <= 1) then
            self:_setColor(byte(r / k), byte(g / k), byte(b / k))
        end
    elseif w > 0 then
        self:_setColor(0, 0, 0)
    end
    self:_setWhite(w)
    if m == 0 and w == 0 then
        self:_remember(nil, own)
        local kept = self._kept
        if kept then self:_setColor(kept.r, kept.g, kept.b) end
        return 0
    end
    local c = self._color
    self:_remember({ value = m / 255, r = c.r, g = c.g, b = c.b, white = w }, own)
    return (m > 0 and m or w) / 255
end

-- Sends channels {[feature] = 0..255} in one message (a CLU drops bursts), the ramp first
function RemoteZWaveRGBW:_send(channels, ramp)
    local sets = {}
    local function add(index, value)
        local refused = RemoteObject.refusal(self, "set", index, value)
        if refused then error(refused, 3) end
        sets[#sets + 1] = string.format("%s:set(%d, %d)", self._objId, index, value)
    end
    if ramp then add(self.FEATURE_RAMP_TIME, math.max(0, math.min(15000, math.floor(tonumber(ramp) or 0)))) end
    for index = 0, 3 do
        if channels[index] then add(index, channels[index]) end
    end
    if StateChange then StateChange.forgetExpected(self) end
    local script = sets[1]
    if #sets > 1 then script = "(function() " .. table.concat(sets, " ") .. " end)()" end
    self._clu:executeNoReply(0, script)

    -- a channel not reported yet counts as out until its report comes
    for index = 0, 3 do self._reported[index] = channels[index] or self._reported[index] or 0 end
    self:updateState(self:reportedValue(true))
end

-- The channels of a colour (brightest 255) at a value 0..1; a lit one never rounds to all 0
local function scaled(c, value)
    local m = math.max(c.r, c.g, c.b)
    if m <= 0 then return {[0] = 0, 0, 0} end
    local k = math.max(value, 1 / 255) * 255 / m
    return {[0] = byte(c.r * k), byte(c.g * k), byte(c.b * k)}
end

local function lit(self)
    local ch = self._reported
    return math.max(ch[0] or 0, ch[1] or 0, ch[2] or 0)
end

--- Sets the brightness (0.0 to 1.0): of the colour, or of the white when the colour is out.
-- From off it comes back with the last colour and white; 0 is off.
-- @param value number Brightness value
-- @param ramp number Optional ramp time in milliseconds; it stays for later changes
function RemoteZWaveRGBW:setValue(value, ramp)
    value = math.max(0, math.min(1, tonumber(value) or 0))
    if value <= 0 then return self:switchOff(0, ramp) end
    local white = math.max(1, byte(value * 255))
    if lit(self) > 0 then
        return self:_send(scaled(self._color or self:_output(), value), ramp)
    elseif (self._reported[3] or 0) > 0 then
        return self:_send({[3] = white}, ramp)
    end
    local last = self:_last()
    if last and last.value > 0 then
        local channels = scaled(last, value)
        channels[3] = last.white
        return self:_send(channels, ramp)
    end
    self:_send({[0] = 0, 0, 0, white}, ramp)
end

-- The colour the channels give now
function RemoteZWaveRGBW:_output()
    local ch = self._reported
    return { r = ch[0] or 0, g = ch[1] or 0, b = ch[2] or 0 }
end

-- No timed on or off: there is no method to give a time to
local function noDuration(self, name, time)
    if (tonumber(time) or 0) ~= 0 then refuse(self, name, "takes no time (Z-Wave RGBW, class 62)") end
end

--- Turns the light on as it was before it went out; the first time, before anything is
-- known, at full white.
function RemoteZWaveRGBW:switchOn(time, ramp)
    noDuration(self, "switchOn", time)
    local last = self:_last()
    if not last then return self:_send({[0] = 0, 0, 0, 255}, ramp) end
    local channels = {[0] = 0, 0, 0}
    if last.value > 0 then channels = scaled(last, last.value) end
    channels[3] = last.white
    self:_send(channels, ramp)
end

--- Turns the light off: all four channels.
function RemoteZWaveRGBW:switchOff(time, ramp)
    noDuration(self, "switchOff", time)
    self:_send({[0] = 0, 0, 0, 0}, ramp)
end

function RemoteZWaveRGBW:on(time, ramp) return self:switchOn(time, ramp) end
function RemoteZWaveRGBW:off(time, ramp) return self:switchOff(time, ramp) end

--- On when it is off (or not known yet), off when it is on.
function RemoteZWaveRGBW:toggle(time, ramp)
    noDuration(self, "toggle", time)
    if (tonumber(self:getValue()) or 0) > 0 then return self:switchOff(0, ramp) end
    return self:switchOn(0, ramp)
end

function RemoteZWaveRGBW:dim() refuse(self, "dim", "has no hold (Z-Wave RGBW, class 62)") end

--- Sets the colour at the brightness now (off: full, which switches it on); the white stays.
-- Black puts the colour out: Home Assistant sends it with a white alone.
-- @param r number Red component (0 to 255)
-- @param g number Green component (0 to 255)
-- @param b number Blue component (0 to 255)
-- @param ramp number Optional ramp time in milliseconds; it stays for later changes
function RemoteZWaveRGBW:setColor(r, g, b, ramp)
    r, g, b = byte(r), byte(g), byte(b)
    local m = math.max(r, g, b)
    if m > 0 then
        local v = tonumber(self._lastState)
        r, g, b = byte(r * 255 / m), byte(g * 255 / m), byte(b * 255 / m)
        self:_setColor(r, g, b)
        return self:_send(scaled(self._color, (v and v > 0) and v or 1), ramp)
    end
    self:_send({[0] = 0, 0, 0}, ramp)
end

--- Sets the white channel.
-- @param value number White value (0 to 255)
-- @param ramp number Optional ramp time in milliseconds; it stays for later changes
function RemoteZWaveRGBW:setWhite(value, ramp)
    self:_send({[3] = byte(value)}, ramp)
end

--- Gets the white channel (0 to 255), nil until reported.
function RemoteZWaveRGBW:getWhite() return self._white end

--- Gets the red, green and blue put out now as "#rrggbb", nil until reported.
function RemoteZWaveRGBW:getRGB()
    local ch = self._reported
    if not (ch[0] and ch[1] and ch[2]) then return nil end
    return string.format("#%02x%02x%02x", ch[0], ch[1], ch[2])
end

--- Puts out a colour given as "#rrggbb"; its brightest channel is the brightness.
function RemoteZWaveRGBW:setRGB(hex, ramp)
    local r, g, b = RemoteRGBLight.parseHex(hex)
    if not r then error('setRGB: expected "#rrggbb", got ' .. tostring(hex), 2) end
    self:_send({[0] = r, g, b}, ramp)
end

-- Hue (0..360) and saturation (0..1) of the colour; the module has neither
local function hueSat(self)
    local c = self._color
    if not c then return nil end
    local m = math.max(c.r, c.g, c.b)
    local d = m - math.min(c.r, c.g, c.b)
    if m <= 0 then return 0, 0 end
    if d == 0 then return self._hue or 0, 0 end
    local h
    if m == c.r then h = ((c.g - c.b) / d) % 6 elseif m == c.g then h = (c.b - c.r) / d + 2 else h = (c.r - c.g) / d + 4 end
    return h * 60, d / m
end

local function setHueSat(self, h, s, ramp)
    h = (tonumber(h) or 0) % 360
    s = math.max(0, math.min(1, tonumber(s) or 0))
    self._hue = h -- white has none: kept for a saturation set next
    local function channel(n)
        local k = (n + h / 60) % 6
        return 255 * (1 - s * math.max(0, math.min(k, 4 - k, 1)))
    end
    self:setColor(channel(5), channel(3), channel(1), ramp)
end

function RemoteZWaveRGBW:getHue() return (hueSat(self)) end
function RemoteZWaveRGBW:getSaturation() return select(2, hueSat(self)) end

--- Sets the hue (0 to 360 degrees), the saturation as it is.
function RemoteZWaveRGBW:setHue(hue, ramp)
    local _, s = hueSat(self)
    setHueSat(self, hue, s or 1, ramp)
end

--- Sets the saturation (0.0 to 1.0), the hue as it is.
function RemoteZWaveRGBW:setSaturation(sat, ramp)
    setHueSat(self, self._hue or hueSat(self) or 0, sat, ramp)
end

-- set(0) writes the red, not the brightness: the value waits for the report
function RemoteZWaveRGBW:_valueOfSet(raw)
    return self._lastState or byte(raw) / 255
end
