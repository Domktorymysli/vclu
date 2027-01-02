--- Home Assistant State Publisher for vCLU.
-- Listens to StateBus and publishes state changes to MQTT.
-- Publishes objects shared with expose() (ExposedObjects API).
-- @module HAStatePublisher

local HAStatePublisher = {}

-- Topic prefix of every vCLU MQTT topic
HAStatePublisher.topicPrefix = "vclu"
HAStatePublisher.mqttInstance = nil
HAStatePublisher.enabled = false
HAStatePublisher.availabilityTopic = "vclu/status"  -- LWT topic
-- CLUs whose availability was published since setup (vclu/clu/<serial>/availability)
HAStatePublisher._cluAnnounced = {}
HAStatePublisher.haStatusTopic = "homeassistant/status"  -- HA's birth message

-- Discovery again after a reconnect or HA's "online", after a random delay in this range (#434)
HAStatePublisher.REPUBLISH_MIN_MS = 1000
HAStatePublisher.REPUBLISH_MAX_MS = 5000
-- at most one republish per this interval; a request inside it waits for its end
HAStatePublisher.REPUBLISH_INTERVAL_MS = 60000
-- a republish goes out this many objects at a time, this far apart: a thousand discovery
-- configs at once kept HA (busy with its own resubscribe) from answering its broker, so it
-- reconnected, said online again and got the next burst
HAStatePublisher.REPUBLISH_BATCH = 25
HAStatePublisher.REPUBLISH_BATCH_MS = 100
-- only a connect event this soon after setup can be the one setup published on
HAStatePublisher.SKIP_CONNECT_MS = 5000
HAStatePublisher._republish = { pending = false, skipConnect = false, setupAt = 0, lastAt = nil, hooked = nil }
HAStatePublisher.clock = function()
    if __go_time_ms then return __go_time_ms() end
    return os.time() * 1000
end

-- HA picks an MQTT light's schema (default or json) when it creates the entity and
-- refuses a later config in the other one, so a light whose schema changed (a Grenton
-- RGB light, plain before #41) is removed first and announced again after this delay.
-- The schema announced last is kept in the KV store, so this happens once.
HAStatePublisher.SCHEMA_KV = "ha-discovery"
HAStatePublisher.RECREATE_DELAY_MS = 2000
HAStatePublisher.timer = function(ms, fn)
    if type(setTimeout) == "function" then return setTimeout(fn, ms) end
    fn()
end

-- Use central TypeMap for type mappings
local TypeMap = require("TypeMap")

-- Readonly controllable expose types are remapped to a read-only HA component
-- (HA's switch/light/fan/... require a command_topic that a readonly object lacks).
-- Shared by onObjectExposed (discovery generation) and reconcile (stale cleanup).
local READONLY_REMAP = {
    switch = "binary_sensor", light = "binary_sensor",
    dimmer = "binary_sensor", fan = "binary_sensor", number = "sensor",
}

-- Meter types: their HA device_class is the type, their state_class this
local METER_STATE_CLASS = {
    power = "measurement", voltage = "measurement", current = "measurement",
    energy = "total_increasing",
}

-- HA's device classes of the components that have a fixed list (others take any, as sensors)
local HA_CLASSES = {
    switch = { outlet = true, switch = true },
    cover = { awning = true, blind = true, curtain = true, damper = true, door = true, garage = true,
        gate = true, shade = true, shutter = true, window = true },
    light = {},
    event = { button = true, doorbell = true, motion = true },
}

local function haClassFits(component, class)
    local known = HA_CLASSES[component]
    return known == nil or known[class] == true
end

-- Effective readonly for an exposed object: the expose() option OR the "Readonly"
-- access level set per object in the dashboard. Honouring only the former let a
-- UI-readonly object be published as a controllable component with a command_topic.
local function isReadonly(path, options)
    if options and options.readonly then
        return true
    end
    if path and MqttAccess and MqttAccess.isReadonly then
        return MqttAccess.isReadonly(path)
    end
    return false
end

-- The HA discovery component an exposed handle currently uses (incl. readonly remap).
local function exposedComponent(exposedType, options, path)
    local component = TypeMap.getHAComponent(exposedType, "sensor")
    if isReadonly(path, options) and READONLY_REMAP[exposedType] then
        return READONLY_REMAP[exposedType]
    end
    return component
end

-- uniqueId derived from an object path (same rule as discovery generation).
local function pathToUniqueId(path)
    local base, id = path:match("^([^:]+):(.+)$")
    if not base or not id then
        base = "vclu"
        id = path
    end
    return string.lower(base .. "_" .. id):gsub("[^%w]", "_")
end

-- Clear ALL retained HA discovery configs for a path (empty retained payload across
-- every component). Used to remove an object from HA: on unexpose, and for objects
-- that are still exposed but became Hidden via AccessControl.
local function clearDiscovery(path)
    if not HAStatePublisher.mqttInstance then return end
    local uniqueId = pathToUniqueId(path)
    for _, component in ipairs(TypeMap.getHAComponents()) do
        HAStatePublisher.mqttInstance:publish(
            string.format("homeassistant/%s/%s/config", component, uniqueId), "", 0, true)
    end
end

-- The colour mode of an exposed light whose object has a colour (RemoteRGBLight): rgbw on
-- an RGBW module, rgb otherwise; nil for a plain light and for a read-only one, which
-- is a binary_sensor to HA (exposedComponent) and gets ON/OFF
local function colorMode(handle)
    local o = handle and handle.object
    if handle.type ~= "light" or type(o) ~= "table" or type(o.setColor) ~= "function" then return nil end
    if isReadonly(handle.path, handle.options) then return nil end
    return o._hasWhite and "rgbw" or "rgb"
end

-- schema json: the state, the brightness (0..100) and the colour in one payload; no
-- color_mode before the first colour report (HA warns about a mode without a colour)
local function formatColorState(handle, value, mode)
    local o = handle.object
    local level = tonumber(value)
    if not level or level < 0 then return '{"state":null}' end -- unknown
    local brightness = math.floor(level * 100 + 0.5)
    local parts = { string.format('"state":"%s","brightness":%d', brightness > 0 and "ON" or "OFF", brightness) }
    local r, g, b = o:getColor()
    if r then
        parts[#parts + 1] = string.format('"color_mode":"%s"', mode)
        if mode == "rgbw" then
            parts[#parts + 1] = string.format('"color":{"r":%d,"g":%d,"b":%d,"w":%d}', r, g, b, o._white or 0)
        else
            parts[#parts + 1] = string.format('"color":{"r":%d,"g":%d,"b":%d}', r, g, b)
        end
    end
    return "{" .. table.concat(parts, ",") .. "}"
end

-- ==========================================================================
-- ExposedObjects support
-- ==========================================================================

-- Types whose value is a state: below 0 it is unknown (a GATE Alarm's zone reports -1), HA's
-- "None", never off. For readings (temperature, number...) a negative value is a value.
local STATE_TYPES = {
    switch = true, sensor = true, binary_sensor = true, motion = true, occupancy = true,
    light = true, dimmer = true, fan = true, cover = true, lock = true, garage_door = true,
}
local function unknownState(value, exposedType)
    return STATE_TYPES[exposedType] == true and type(value) == "number" and value < 0
end

-- Format state value for MQTT based on exposed type
local function formatExposedState(value, exposedType)
    if unknownState(value, exposedType) then return "None" end
    if exposedType == "switch" or exposedType == "sensor" or exposedType == "binary_sensor"
        or exposedType == "motion" or exposedType == "occupancy" then
        -- Binary: 0/1/true/false -> OFF/ON
        if value == 1 or value == true or value == "1" or value == "ON" or value == "on" then
            return "ON"
        else
            return "OFF"
        end

    elseif exposedType == "light" or exposedType == "dimmer" then
        if value == true or (tonumber(value) and tonumber(value) > 0) then
            return "ON"
        else
            return "OFF"
        end

    elseif exposedType == "scene" then
        -- Scene is always OFF (stateless)
        return "OFF"

    elseif exposedType == "cover" then
        -- value is the position (see exposedCoverPosition)
        return (tonumber(value) and tonumber(value) > 0) and "open" or "closed"

    elseif exposedType == "lock" then
        -- Lock: 0/1 -> UNLOCKED/LOCKED
        if value == 1 or value == true or value == "1" or value == "LOCKED" then
            return "LOCKED"
        else
            return "UNLOCKED"
        end

    elseif exposedType == "fan" then
        -- Fan: 0 = OFF, >0 = ON
        local numVal = tonumber(value)
        if numVal and numVal > 0 then
            return "ON"
        else
            return "OFF"
        end

    elseif exposedType == "garage_door" then
        -- Garage: 0/1 -> closed/open
        if value == 1 or value == true or value == "1" or value == "open" then
            return "open"
        else
            return "closed"
        end

    elseif exposedType == "climate" then
        -- Climate returns current temperature as number
        return tostring(value)

    elseif exposedType == "temperature" or exposedType == "humidity" or exposedType == "illuminance" or exposedType == "number" then
        return tostring(value)

    else
        return tostring(value)
    end
end

-- Build MQTT topic for ExposedObject
local function buildExposedTopic(path, exposedType)
    -- Path format: "plugin:name" or "vclu:hash"
    local base, id = path:match("^([^:]+):(.+)$")
    if not base or not id then
        -- Fallback: use whole path
        base = "vclu"
        id = path
    end

    local component = TypeMap.getHAComponent(exposedType, "sensor")

    -- Topic: vclu/exposed/{base}/{component}/{id}/state
    return string.format(
        "%s/exposed/%s/%s/%s/state",
        HAStatePublisher.topicPrefix,
        string.lower(base):gsub("[^%w]", "_"),
        component,
        string.lower(id):gsub("[^%w]", "_")
    )
end

-- Build brightness topic for exposed dimmer/light
local function buildExposedBrightnessTopic(path, exposedType)
    if exposedType ~= "dimmer" and exposedType ~= "light" then
        return nil
    end

    local base, id = path:match("^([^:]+):(.+)$")
    if not base or not id then
        base = "vclu"
        id = path
    end

    return string.format(
        "%s/exposed/%s/light/%s/brightness",
        HAStatePublisher.topicPrefix,
        string.lower(base):gsub("[^%w]", "_"),
        string.lower(id):gsub("[^%w]", "_")
    )
end

-- Build position topic for exposed covers
local function buildExposedPositionTopic(path, exposedType)
    if exposedType ~= "cover" then
        return nil
    end

    local base, id = path:match("^([^:]+):(.+)$")
    if not base or not id then
        base = "vclu"
        id = path
    end

    return string.format(
        "%s/exposed/%s/cover/%s/position",
        HAStatePublisher.topicPrefix,
        string.lower(base):gsub("[^%w]", "_"),
        string.lower(id):gsub("[^%w]", "_")
    )
end

--- Whether an exposed cover has a position. A Grenton roller without one (class 11, or a
-- proxy not regenerated) only moves up and down; other covers count their value as one.
-- @param handle ExposedHandle
-- @return boolean
function HAStatePublisher.coverHasPosition(handle)
    local obj = handle.object
    return not (type(obj) == "table" and obj._hasPosition == false)
end

--- Position of an exposed cover (0 = closed .. 100 = open, the same in vCLU and HA).
-- Read from getPosition() when the object has it, else from its value.
-- @param handle ExposedHandle
-- @return number|nil Position, nil when the object reports none (a roller without one)
function HAStatePublisher.exposedCoverPosition(handle)
    local obj = handle.object
    local position
    if type(obj) == "table" and type(obj.getPosition) == "function" then
        local ok, p = pcall(obj.getPosition, obj)
        if ok then position = p end
    else
        position = handle:getValue()
    end
    return tonumber(position)
end

--- State of an exposed cover for Home Assistant. A Grenton roller reports its movement
-- (getState: 1 up, 2 down), shown as opening/closing; otherwise the position decides, and
-- a roller without a position is stopped.
-- @param handle ExposedHandle
-- @param position number|nil Position (exposedCoverPosition)
-- @return string|nil open, closed, opening, closing or stopped; nil when nothing is known
function HAStatePublisher.exposedCoverState(handle, position)
    local obj = handle.object
    local movement
    if type(obj) == "table" and type(obj.getState) == "function" then
        local ok, m = pcall(obj.getState, obj)
        if ok then movement = tonumber(m) end
    end
    if movement == 1 then return "opening" end
    if movement == 2 then return "closing" end
    if position then return position > 0 and "open" or "closed" end
    if movement then return "stopped" end
    return nil
end

--- Whether an exposed cover has slats: a Grenton roller with a position the OM import
-- marked _hasTilt (LamelMoveTimeout above 0 in om.lua).
-- @param handle ExposedHandle
-- @return boolean
function HAStatePublisher.coverHasTilt(handle)
    local obj = handle.object
    return type(obj) == "table" and obj._hasTilt == true and obj._hasPosition == true
        and type(obj.setTilt) == "function"
end

-- Slat scales: Grenton counts degrees 0 = open .. 90 = closed, HA tilt 0 = closed .. 100 = open
-- (tilt_closed_value 0, tilt_opened_value 100 in discovery). Both directions convert here.

--- A slat angle in degrees as a Home Assistant tilt.
-- @param degrees number|nil Grenton LamelPosition (0 = open, 90 = closed)
-- @return number|nil Tilt 0..100 (0 = closed), nil when not a number
function HAStatePublisher.coverTiltToHA(degrees)
    local d = tonumber(degrees)
    if not d or d - d ~= 0 then return nil end
    d = math.max(0, math.min(90, d))
    return math.floor((90 - d) * 100 / 90 + 0.5)
end

--- A tilt from Home Assistant as a slat angle in degrees, clamped and rounded.
-- @param payload string|number Tilt from HA (0 = closed, 100 = open)
-- @return number|nil Degrees 0..90 (90 = closed), nil when not a number
function HAStatePublisher.coverTiltFromHA(payload)
    local n = tonumber(payload)
    if not n or n - n ~= 0 then return nil end
    n = math.max(0, math.min(100, n))
    return math.floor((100 - n) * 90 / 100 + 0.5)
end

--- A position from Home Assistant (0 = closed .. 100 = open), clamped and rounded.
-- @param payload string|number Position from HA
-- @return number|nil Position 0..100, nil when not a number
function HAStatePublisher.coverPositionFromHA(payload)
    local n = tonumber(payload)
    if not n then return nil end
    return math.floor(math.max(0, math.min(100, n)) + 0.5)
end

-- A method's result, nil when the object lacks it or it fails
local function callOpt(obj, name)
    if type(obj) ~= "table" or type(obj[name]) ~= "function" then return nil end
    local ok, v = pcall(obj[name], obj)
    if ok then return v end
    return nil
end

-- A finite number as a payload, nil otherwise (HA rejects "nil" for a temperature)
local function numberPayload(v)
    v = tonumber(v)
    if not v or v - v ~= 0 then return nil end
    return tostring(v)
end

--- HA hvac_mode of a thermostat: off when stopped (getState() 0), heat (or cool, by
-- getDirection) otherwise; an object without getState is always on. HomeKit shows the same.
-- @param obj table The thermostat
-- @return string|nil off, heat or cool, nil before its state is reported
function HAStatePublisher.climateMode(obj)
    return (ExposedObjects.climateMode(obj))
end

-- Topics of an exposed climate, without the suffix (vclu/exposed/{base}/climate/{id})
local function climateBase(path)
    return (buildExposedTopic(path, "climate"):gsub("/state$", ""))
end

-- A climate publishes its current and target temperature and its mode, each when known
local function publishClimate(handle)
    local mqtt, base, obj = HAStatePublisher.mqttInstance, climateBase(handle.path), handle.object
    local current = numberPayload(handle:getValue())
    local target = numberPayload(callOpt(obj, "getTarget"))
    local mode = HAStatePublisher.climateMode(obj)
    if current then mqtt:publish(base .. "/current_temp", current, 0, true) end
    if target then mqtt:publish(base .. "/target_temp", target, 0, true) end
    if mode then mqtt:publish(base .. "/mode", mode, 0, true) end
    -- the preset, when discovery announced presets (writable, it has them) and the mode is one
    -- of them ("none" is the set point)
    local presets = not isReadonly(handle.path, handle.options) and ExposedObjects.climatePresets(handle)
    local preset = presets and ExposedObjects.climatePreset(callOpt(obj, "getMode"))
    if preset then
        local listed = preset == "none"
        for i, p in ipairs(presets) do
            if p == preset then listed = true end
        end
        if listed then mqtt:publish(base .. "/preset_mode", preset, 0, true) end
    end
end

-- Handle state change for ExposedObject
local function publishExposedState(handle)
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance then
        return
    end

    -- Check if MQTT is enabled for this handle
    if handle.options.mqtt == false then
        return
    end

    -- Check AccessControl unless overridden
    if not handle.options.hidden and not handle.options.readonly then
        if MqttAccess and MqttAccess.isHidden and MqttAccess.isHidden(handle.path) then
            return
        end
    end

    if handle.type == "climate" then
        publishClimate(handle)
        return
    end
    -- a click has no state: only its clicks are published (onClicked)
    if handle.type == "click" then return end

    local value = handle:getValue()
    local coverState
    if handle.type == "cover" then
        value = HAStatePublisher.exposedCoverPosition(handle)
        coverState = HAStatePublisher.exposedCoverState(handle, value)
        -- the slats, once reported, also before the position
        local tilt = HAStatePublisher.coverHasTilt(handle)
            and HAStatePublisher.coverTiltToHA(callOpt(handle.object, "getTilt"))
        if tilt then
            local tiltTopic = buildExposedPositionTopic(handle.path, handle.type):gsub("/position$", "/tilt")
            HAStatePublisher.mqttInstance:publish(tiltTopic, tostring(tilt), 0, true)
        end
    end
    -- Never publish a nil reading. HA rejects "nil" for numeric sensors
    -- (temperature/humidity/number) and there is nothing meaningful to report -
    -- the entity simply stays unavailable until a real value arrives.
    if value == nil and coverState == nil then
        return
    end
    if handle.type == "energy" and not ExposedObjects.hasReading(handle) then
        return
    end

    local topic = buildExposedTopic(handle.path, handle.type)
    local mode = colorMode(handle)
    local payload = coverState or (mode and formatColorState(handle, value, mode))
        or formatExposedState(value, handle.type)

    local ok, err = HAStatePublisher.mqttInstance:publish(topic, payload, 0, true)
    if ok then
        if Logger then
            Logger:getShared():debug("[HA Publisher] Exposed: %s -> %s", topic, payload)
        end
    else
        if Logger then
            Logger:getShared():error("[HA Publisher] Exposed publish failed: %s", tostring(err))
        end
    end

    -- Publish brightness for dimmers/lights (a colour light has it in the JSON state)
    local level = tonumber(value)
    if not mode and level and level >= 0 and ExposedObjects.hasBrightness(handle) then
        local brightnessTopic = buildExposedBrightnessTopic(handle.path, handle.type)
        if brightnessTopic then
            local brightness = tostring(math.floor(level * 100 + 0.5))
            HAStatePublisher.mqttInstance:publish(brightnessTopic, brightness, 0, true)
        end
    end

    -- Publish position for covers that have one
    if handle.type == "cover" and value ~= nil then
        local positionTopic = buildExposedPositionTopic(handle.path, handle.type)
        if positionTopic then
            HAStatePublisher.mqttInstance:publish(positionTopic, tostring(value), 0, true)
        end
    end
end

-- Handle state change event
local function onStateChanged(data)
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance then
        return
    end

    -- an object not shared with expose() has nothing on MQTT
    local handle = ExposedObjects and ExposedObjects:get(data.path)
    if handle then publishExposedState(handle) end
end

-- A click of an exposed click: HA's event entity takes {"event_type": kind}; never retained,
-- or HA would fire it again after its restart
local function onClicked(data)
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance then
        return
    end
    local handle = ExposedObjects and ExposedObjects:get(data.path)
    if not handle or handle.type ~= "click" or handle.options.mqtt == false then return end
    if MqttAccess and MqttAccess.isHidden and MqttAccess.isHidden(handle.path) then return end
    local payload = JSON.encode({ event_type = data.kind })
    HAStatePublisher.mqttInstance:publish(buildExposedTopic(handle.path, handle.type), payload, 0, false)
end

--- The retained topic of a CLU's availability: online, or offline while it does not answer
-- @param serial string "CLU<serial>"
-- @return string vclu/clu/<serial>/availability
function HAStatePublisher.cluAvailabilityTopic(serial)
    return HAStatePublisher.topicPrefix .. "/clu/" .. serial .. "/availability"
end

local function publishCluAvailability(serial, available)
    HAStatePublisher._cluAnnounced[serial] = true
    HAStatePublisher.mqttInstance:publish(HAStatePublisher.cluAvailabilityTopic(serial),
        available and "online" or "offline", 0, true)
end

-- Every CLU's availability again: a broker restarted without its retained messages, or one
-- holding an old offline, would leave all of the CLU's entities unavailable
function HAStatePublisher.republishCluAvailability()
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance or not ExposedObjects then return end
    local seen = {}
    for _, h in pairs(ExposedObjects:list()) do
        local link = h:_linkId()
        if link and not seen[link] and h.options.mqtt ~= false then
            seen[link] = true
            publishCluAvailability(link, h:isAvailable())
        end
    end
end

local function onAvailabilityChanged(data)
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance or type(data.clu) ~= "string" then
        return
    end
    publishCluAvailability(data.clu, data.available == true)
end

-- Handle new ExposedObject (publish discovery)
local function onObjectExposed(data)
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance then
        return
    end

    local path = data.path
    local exposedType = data.type
    local name = data.name or path
    local options = data.options or {}

    -- Skip if MQTT disabled for this object
    if options.mqtt == false then
        return
    end

    -- AccessControl: a Hidden object must not be in HA. Actively CLEAR its discovery
    -- (it may have been published earlier, before it was hidden, and would otherwise
    -- linger as a retained config - even for manually expose()'d objects).
    if MqttAccess and MqttAccess.isHidden and MqttAccess.isHidden(path) then
        if Logger then
            Logger:getShared():debug("[HA Publisher] Hidden object, clearing discovery: %s", path)
        end
        clearDiscovery(path)
        return
    end

    if Logger then
        Logger:getShared():debug("[HA Publisher] Object exposed: %s (%s)", path, exposedType)
    end

    -- Publish discovery message for Home Assistant
    local base, id = path:match("^([^:]+):(.+)$")
    if not base or not id then
        base = "vclu"
        id = path
    end

    local uniqueId = string.lower(base .. "_" .. id):gsub("[^%w]", "_")

    -- HA's controllable components (switch/light/fan/...) REQUIRE a command_topic.
    -- A readonly object has none, so HA rejects the discovery outright. exposedComponent()
    -- remaps such readonly objects to a read-only component (binary_sensor/sensor); the
    -- state topic and payload keep using exposedType, so nothing else changes.
    -- (lock/cover/garage_door use non-ON/OFF payloads and stay as-is.)
    local component = exposedComponent(exposedType, options, path)
    local readonlyRemapped = (component ~= TypeMap.getHAComponent(exposedType, "sensor"))

    -- Discovery topic: homeassistant/{component}/vclu_{uniqueId}/config
    local discoveryTopic = string.format(
        "homeassistant/%s/%s/config",
        component,
        uniqueId
    )

    -- Build discovery payload
    local stateTopic = buildExposedTopic(path, exposedType)

    -- Build device info. HA assigns areas per-device, not per-entity, so to get
    -- each object into its room we group entities into a device PER ROOM and set
    -- device.suggested_area. Without a room they fall under the main "Virtual CLU"
    -- device. Per-room devices link to it via via_device for a clean hierarchy.
    local area = options.area or options.room
    if area == "" then area = nil end

    local deviceId = "vclu"
    local deviceName = "Virtual CLU"
    local device = {
        identifiers = { deviceId },
        name = deviceName,
        model = "Virtual CLU",
        manufacturer = "Grenton"
    }
    if area then
        device.identifiers = { "vclu_" .. string.lower(area):gsub("[^%w]", "_") }
        device.name = "vCLU " .. area
        device.suggested_area = area
        device.via_device = "vclu"
    end

    local discoveryPayload = {
        name = name,
        unique_id = uniqueId,
        object_id = uniqueId,  -- Stable object ID
        state_topic = stateTopic,
        availability_topic = HAStatePublisher.availabilityTopic,
        payload_available = "online",
        payload_not_available = "offline",
        device = device
    }

    -- Add command topic for writable objects
    local caps = ExposedObjects and ExposedObjects:getCapabilities(exposedType)
    if caps and caps.write and not isReadonly(path, options) then
        discoveryPayload.command_topic = stateTopic:gsub("/state$", "/set")
    end

    -- Add brightness for dimmers/lights (not when remapped to a read-only component)
    local handle = ExposedObjects and ExposedObjects:get(path)
    local mode = not readonlyRemapped and handle and colorMode(handle)
    if mode then
        -- a colour light: state, brightness and colour travel in one JSON (Commands.lightJSON)
        discoveryPayload.schema = "json"
        discoveryPayload.brightness = true
        discoveryPayload.brightness_scale = 100
        discoveryPayload.supported_color_modes = { mode }
        local obj = handle.object
        if obj.onEvent and not obj._haColorHook then
            obj._haColorHook = true
            obj:onEvent("OnColorChange", function()
                local h = ExposedObjects:get(StateChange.pathOf(obj))
                if h and h.type == "light" then publishExposedState(h) end
            end)
        end
        -- drop a brightness retained by an earlier version, which announced a plain dimmer
        local brightnessTopic = buildExposedBrightnessTopic(path, exposedType)
        if brightnessTopic then
            HAStatePublisher.mqttInstance:publish(brightnessTopic, "", 0, true)
        end
    elseif not readonlyRemapped and handle and ExposedObjects.hasBrightness(handle) then
        local brightnessTopic = buildExposedBrightnessTopic(path, exposedType)
        discoveryPayload.brightness_state_topic = brightnessTopic
        discoveryPayload.brightness_command_topic = brightnessTopic .. "/set"
        discoveryPayload.brightness_scale = 100
    elseif handle and (exposedType == "light" or exposedType == "dimmer") and not ExposedObjects.hasBrightness(handle) then
        -- on/off light: drop a brightness value retained by older versions
        local brightnessTopic = buildExposedBrightnessTopic(path, exposedType)
        if brightnessTopic then
            HAStatePublisher.mqttInstance:publish(brightnessTopic, "", 0, true)
        end
    end

    -- Add position for covers that have one
    if exposedType == "cover" then
        -- A roller's movement is not its value: publish when it changes (once per object)
        local obj = handle and handle.object
        if type(obj) == "table" and obj.onEvent and not obj._haMovementHook then
            obj._haMovementHook = true
            for _, event in ipairs({ "OnMovementChange", "OnTiltChange" }) do
                obj:onEvent(event, function()
                    local h = ExposedObjects:get(StateChange.pathOf(obj))
                    if h and h.type == "cover" then publishExposedState(h) end
                end)
            end
        end
        local positionTopic = buildExposedPositionTopic(path, exposedType)
        if handle and not HAStatePublisher.coverHasPosition(handle) then
            -- drop a position retained by older versions (the movement, 0-2)
            HAStatePublisher.mqttInstance:publish(positionTopic, "", 0, true)
        else
            discoveryPayload.position_topic = positionTopic
            discoveryPayload.set_position_topic = positionTopic .. "/set"
            discoveryPayload.position_open = 100
            discoveryPayload.position_closed = 0
        end
        if handle and HAStatePublisher.coverHasTilt(handle) then
            local tiltTopic = positionTopic:gsub("/position$", "/tilt")
            discoveryPayload.tilt_status_topic = tiltTopic
            if not isReadonly(path, options) then
                discoveryPayload.tilt_command_topic = tiltTopic .. "/set"
            end
            discoveryPayload.tilt_min = 0
            discoveryPayload.tilt_max = 100
            discoveryPayload.tilt_closed_value = 0
            discoveryPayload.tilt_opened_value = 100
        end
    end

    -- drop the sensor an earlier version announced for a binary_sensor (and its state)
    if exposedType == "binary_sensor" then
        local mqtt = HAStatePublisher.mqttInstance
        mqtt:publish(string.format("homeassistant/sensor/%s/config", uniqueId), "", 0, true)
        mqtt:publish((stateTopic:gsub("/binary_sensor/([^/]+)/state$", "/sensor/%1/state")), "", 0, true)
    end

    -- Add unit for sensors
    if exposedType == "temperature" then
        discoveryPayload.unit_of_measurement = options.unit or "°C"
        discoveryPayload.device_class = "temperature"
    elseif exposedType == "humidity" then
        discoveryPayload.unit_of_measurement = options.unit or "%"
        discoveryPayload.device_class = "humidity"
    elseif exposedType == "illuminance" then
        discoveryPayload.unit_of_measurement = options.unit or "lx"
        discoveryPayload.device_class = "illuminance"
    elseif exposedType == "occupancy" then
        discoveryPayload.device_class = "occupancy"
    elseif exposedType == "click" then
        discoveryPayload.event_types = handle and ExposedObjects.clickKinds(handle) or options.kinds
        discoveryPayload.device_class = "button"
    elseif METER_STATE_CLASS[exposedType] then
        -- the Energy dashboard and long-term statistics need both classes
        discoveryPayload.unit_of_measurement = handle and ExposedObjects.unitOf(handle) or options.unit
        discoveryPayload.device_class = exposedType
        discoveryPayload.state_class = METER_STATE_CLASS[exposedType]
    end

    -- Add min/max/step for number type (not when remapped to a read-only sensor)
    if not readonlyRemapped and exposedType == "number" then
        if options.min then discoveryPayload.min = options.min end
        if options.max then discoveryPayload.max = options.max end
        if options.step then discoveryPayload.step = options.step end
        if options.unit then discoveryPayload.unit_of_measurement = options.unit end
    elseif readonlyRemapped and exposedType == "number" and options.unit then
        -- Readonly number is shown as a plain sensor; keep its unit if any.
        discoveryPayload.unit_of_measurement = options.unit
    end

    -- Lock type
    if exposedType == "lock" then
        discoveryPayload.payload_lock = "LOCK"
        discoveryPayload.payload_unlock = "UNLOCK"
        discoveryPayload.state_locked = "LOCKED"
        discoveryPayload.state_unlocked = "UNLOCKED"
    end

    -- Fan type with speed (not when remapped to a read-only binary_sensor)
    if not readonlyRemapped and exposedType == "fan" then
        discoveryPayload.payload_on = "ON"
        discoveryPayload.payload_off = "OFF"
        -- Speed as percentage
        local speedTopic = buildExposedBrightnessTopic(path, exposedType)  -- reuse brightness topic builder
        if speedTopic then
            discoveryPayload.percentage_state_topic = speedTopic
            discoveryPayload.percentage_command_topic = speedTopic .. "/set"
            discoveryPayload.speed_range_min = options.min or 1
            discoveryPayload.speed_range_max = options.max or 100
        end
    end

    -- Climate (a thermostat): only the topics publishClimate fills and HACommands takes;
    -- off/heat set by start/stop, the presets by setMode/heatUp, each when the object has them
    if exposedType == "climate" then
        local baseTopic = climateBase(path)
        local range = ExposedObjects:getCapabilities("climate").range
        local obj = handle and handle.object
        discoveryPayload.state_topic = nil
        discoveryPayload.command_topic = nil
        discoveryPayload.temperature_unit = "C"
        discoveryPayload.temp_step = tonumber(options.step) or 0.5
        -- the same bounds as the clamp in ExposedHandle:setValue
        discoveryPayload.min_temp = tonumber(options.min) or range[1]
        discoveryPayload.max_temp = tonumber(options.max) or range[2]
        discoveryPayload.current_temperature_topic = baseTopic .. "/current_temp"
        if type(obj) == "table" and type(obj.getTarget) == "function" then
            discoveryPayload.temperature_state_topic = baseTopic .. "/target_temp"
        end
        local writable = not isReadonly(path, options) and type(obj) == "table"
        if writable and type(obj.setSetpoint) == "function" then
            discoveryPayload.temperature_command_topic = baseTopic .. "/target_temp/set"
        end
        discoveryPayload.modes = {"off", select(2, ExposedObjects.climateMode(obj))}
        discoveryPayload.mode_state_topic = baseTopic .. "/mode"
        if writable and type(obj.start) == "function" and type(obj.stop) == "function" then
            discoveryPayload.mode_command_topic = baseTopic .. "/mode/set"
        end
        local presets = writable and ExposedObjects.climatePresets(handle)
        if presets then
            discoveryPayload.preset_modes = presets
            discoveryPayload.preset_mode_state_topic = baseTopic .. "/preset_mode"
            discoveryPayload.preset_mode_command_topic = baseTopic .. "/preset_mode/set"
        end
        -- the target and the mode change apart from the value: publish on CHANGE_EVENTS too
        if type(obj) == "table" and obj.onEvent and not obj._haClimateHook then
            obj._haClimateHook = true
            for _, event in ipairs(obj.CHANGE_EVENTS or {}) do
                obj:onEvent(event, function()
                    local h = ExposedObjects:get(StateChange.pathOf(obj))
                    if h and h.type == "climate" then publishExposedState(h) end
                end)
            end
        end
    end

    -- Garage door (cover with device_class)
    if exposedType == "garage_door" then
        discoveryPayload.device_class = "garage"
        discoveryPayload.payload_open = "OPEN"
        discoveryPayload.payload_close = "CLOSE"
        discoveryPayload.payload_stop = "STOP"
        discoveryPayload.state_open = "open"
        discoveryPayload.state_closed = "closed"
        discoveryPayload.state_opening = "opening"
        discoveryPayload.state_closing = "closing"
    end

    -- (Area is handled via the per-room device.suggested_area above; HA ignores a
    -- top-level entity suggested_area, so it is intentionally not set here.)

    -- Passthrough for sensor metadata the type map does not set on its own.
    -- Lets an expose() opt into HA device/state classes, e.g. an energy meter:
    --   expose(o, "number", { readonly = true, unit = "kWh",
    --     device_class = "energy", state_class = "total_increasing" })
    -- The HA Energy dashboard needs both, and no built-in expose type sets them.
    -- device_class also tells the cloud (Google Home) what a device is, e.g. a pulse switch
    -- that opens a gate: HA refuses an entity whose class its component does not know, so a
    -- switch, a cover or a light gets only HA's own
    if options.device_class and haClassFits(component, options.device_class) then
        discoveryPayload.device_class = options.device_class
    end
    if options.state_class then
        discoveryPayload.state_class = options.state_class
    end

    -- An object on a CLU is available while vCLU runs and the CLU answers (published
    -- before the discovery: HA waits for every topic of the list)
    local serial = handle and handle:_linkId()
    if serial then
        if not HAStatePublisher._cluAnnounced[serial] then publishCluAvailability(serial, handle:isAvailable()) end
        discoveryPayload.availability_topic = nil
        discoveryPayload.payload_available = nil
        discoveryPayload.payload_not_available = nil
        discoveryPayload.availability = {
            { topic = HAStatePublisher.availabilityTopic },
            { topic = HAStatePublisher.cluAvailabilityTopic(serial) },
        }
        discoveryPayload.availability_mode = "all"
    end

    -- Encode to JSON
    local payload = ""
    if JSON and JSON.encode then
        payload = JSON.encode(discoveryPayload)
    else
        -- Fallback: simple JSON encoding
        local parts = {}
        for k, v in pairs(discoveryPayload) do
            if type(v) == "string" then
                table.insert(parts, string.format('"%s":"%s"', k, v:gsub('"', '\\"')))
            elseif type(v) == "number" then
                table.insert(parts, string.format('"%s":%d', k, v))
            elseif type(v) == "table" then
                -- Skip nested for now
            end
        end
        payload = "{" .. table.concat(parts, ",") .. "}"
    end

    -- Publish discovery; a light announced before in the other schema is removed first
    -- without the KV store nothing is remembered, and a recreate on every start would be
    -- worse than none
    local kv = type(__go_kv_get) == "function" and type(__go_kv_set) == "function"
    local schema = kv and component == "light" and (discoveryPayload.schema or "default") or nil
    local prev
    if schema then prev = __go_kv_get(HAStatePublisher.SCHEMA_KV, uniqueId) end
    -- unknown before (an earlier version kept nothing): only a json light can have
    -- been announced otherwise, plain lights stay as they are
    if schema and ((prev ~= nil and prev ~= schema) or (prev == nil and schema == "json")) then
        if Logger then
            Logger:getShared():info("[HA Publisher] %s: schema %s -> %s, entity recreated", path, tostring(prev), schema)
        end
        local mqtt = HAStatePublisher.mqttInstance
        mqtt:publish(discoveryTopic, "", 0, true)
        HAStatePublisher.timer(HAStatePublisher.RECREATE_DELAY_MS, function()
            mqtt:publish(discoveryTopic, payload, 0, true)
            local h = ExposedObjects and ExposedObjects:get(path)
            if h then publishExposedState(h) end
        end)
    else
        HAStatePublisher.mqttInstance:publish(discoveryTopic, payload, 0, true)
    end
    if schema and prev ~= schema then
        __go_kv_set(HAStatePublisher.SCHEMA_KV, uniqueId, schema, false, 0)
    end

    -- Also publish initial state
    if ExposedObjects then
        local handle = ExposedObjects:get(path)
        if handle then
            publishExposedState(handle)
        end
    end
    return true
end

-- Handle ExposedObject removal (remove discovery)
local function onObjectUnexposed(data)
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance then
        return
    end

    local path = data.path

    if Logger then
        Logger:getShared():info("[HA Publisher] Object unexposed: %s", path)
    end

    -- To remove from HA, publish empty payload to discovery topic
    local base, id = path:match("^([^:]+):(.+)$")
    if not base or not id then
        base = "vclu"
        id = path
    end

    local uniqueId = string.lower(base .. "_" .. id):gsub("[^%w]", "_")

    -- Try all possible component types
    for _, component in ipairs(TypeMap.getHAComponents()) do
        local discoveryTopic = string.format(
            "homeassistant/%s/%s/config",
            component,
            uniqueId
        )
        -- Empty payload removes the entity
        HAStatePublisher.mqttInstance:publish(discoveryTopic, "", 0, true)
    end
end

-- Handle object_updated event (republish discovery with new name/options)
local function onObjectUpdated(data)
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance then
        return
    end

    local path = data.path
    if not path then return end

    -- Get the handle from ExposedObjects
    if not ExposedObjects then return end
    local handle = ExposedObjects:get(path)
    if not handle or not handle:isExposed() then return end

    if Logger then
        Logger:getShared():info("[HA Publisher] Object updated: %s (republishing discovery)", path)
    end

    -- Republish discovery with updated info
    onObjectExposed({
        path = path,
        type = handle.type,
        name = handle.options.name,
        options = handle.options,
    })
end

-- Reconcile HA discovery against the registry. For every object in the registry
-- that is NOT currently exposed, clear any stale retained discovery config it may
-- have left on the broker (empty retained payload, across all HA components). This
-- removes orphans from a previous run - e.g. a full-registry expose before modules/
-- restricted the set, or objects later set to Hidden in AccessControl.
--
-- Publish-only by design: it never calls expose()/unexpose(), never mutates
-- ExposedObjects, identity locks or StateBus, and never reads from the broker
-- (broker-side retained delivery proved unreliable under startup load). It only
-- publishes empty retained payloads - the same delete mechanism as onObjectUnexposed.
--
-- Safety: it only ever clears the discovery topics of objects that are in OUR
-- registry and NOT exposed by us. Exposed objects (and other integrations'
-- entities, which are not in our registry) are never touched.
function HAStatePublisher.reconcile()
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance then
        return
    end

    local registry = _registry
    if type(registry) ~= "table" or type(registry.list) ~= "function" then
        if Logger then
            Logger:getShared():warn("[HA Publisher] reconcile skipped: registry unavailable")
        end
        return
    end

    local components = TypeMap.getHAComponents()
    local cleared = 0

    for _, info in ipairs(registry:list()) do
        local path = info.path

        -- Same uniqueId derivation as onObjectExposed.
        local base, id = path:match("^([^:]+):(.+)$")
        if not base or not id then
            base = "vclu"
            id = path
        end
        local uniqueId = string.lower(base .. "_" .. id):gsub("[^%w]", "_")

        -- Keep the component the object currently uses ONLY if it is exposed AND not
        -- Hidden via AccessControl; clear all the others (removes stale configs from a
        -- type change or readonly remap). Non-exposed OR Hidden objects (even manually
        -- expose()'d) keep keepComponent = nil, so every component is cleared - they are
        -- fully removed from HA.
        local keepComponent = nil
        local handle = ExposedObjects and ExposedObjects:get(path)
        local hidden = MqttAccess and MqttAccess.isHidden and MqttAccess.isHidden(path)
        if handle and not hidden then
            keepComponent = exposedComponent(handle.type, handle.options, path)
        end

        for _, component in ipairs(components) do
            if component ~= keepComponent then
                -- Empty payload to a non-existent retained topic is a harmless no-op.
                HAStatePublisher.mqttInstance:publish(
                    string.format("homeassistant/%s/%s/config", component, uniqueId),
                    "", 0, true)
            end
        end
        if keepComponent == nil then
            cleared = cleared + 1
        end
    end

    if Logger then
        Logger:getShared():info("[HA Publisher] reconcile: cleared stale discovery for %d non-exposed registry object(s) (+ stale components of exposed)", cleared)
    end
end

-- Discovery and state of every exposed object by the current access; returns how many
-- objects were published.
local function publishExposed()
    local published = 0
    HAStatePublisher._cluAnnounced = {} -- the CLUs' availability again, with the discovery
    if ExposedObjects then
        for path, handle in pairs(ExposedObjects:list()) do
            if onObjectExposed({
                path = path,
                type = handle.type,
                name = handle.options.name,
                options = handle.options,
            }) then
                published = published + 1
            end
        end
    end
    return published
end

-- Re-evaluate HA discovery for every currently-exposed object against the CURRENT
-- AccessControl state, then reconcile. Re-runs onObjectExposed (which now clears
-- discovery for Hidden objects and publishes for visible ones), so changing an
-- object's access (e.g. to Hidden) in the panel applies live - without a restart.
-- Returns the number of objects whose discovery was published.
function HAStatePublisher.refresh()
    if not HAStatePublisher.enabled or not HAStatePublisher.mqttInstance then
        return 0
    end
    local published = publishExposed()
    HAStatePublisher.reconcile()
    if Logger then
        Logger:getShared():info("[HA Publisher] refresh: re-evaluated discovery against current access")
    end
    return published
end

-- One republish after a random delay, not sooner than REPUBLISH_INTERVAL_MS after the
-- last one; a request while one waits joins it. No reconcile: that is the panel's refresh.
local function scheduleRepublish(reason)
    local st = HAStatePublisher._republish
    if st.pending then return end
    st.pending = true
    local delay = math.random(HAStatePublisher.REPUBLISH_MIN_MS, HAStatePublisher.REPUBLISH_MAX_MS)
    if st.lastAt then
        local wait = st.lastAt + HAStatePublisher.REPUBLISH_INTERVAL_MS - HAStatePublisher.clock()
        if wait > delay then delay = wait end
    end
    local id = HAStatePublisher.timer(delay, function()
        local function live()
            local mqtt = HAStatePublisher.mqttInstance
            return HAStatePublisher.enabled and mqtt and mqtt:isConnected() and mqtt
        end
        local mqtt = live()
        -- dropped again: the next connect asks once more
        if not mqtt then st.pending = false; return end
        st.lastAt = HAStatePublisher.clock()
        mqtt:publish(HAStatePublisher.availabilityTopic, "online", 0, true)
        HAStatePublisher._cluAnnounced = {} -- the CLUs' availability again, with the discovery
        local paths = {}
        for path in pairs(ExposedObjects and ExposedObjects:list() or {}) do paths[#paths + 1] = path end
        table.sort(paths)
        -- the first batch at once, the rest REPUBLISH_BATCH_MS apart; a request meanwhile joins it
        local i, n = 1, 0
        local function batch()
            if not live() then st.pending = false; return end
            local list = ExposedObjects:list()
            local last = math.min(#paths, i + HAStatePublisher.REPUBLISH_BATCH - 1)
            for k = i, last do
                local handle = list[paths[k]] -- unexposed meanwhile: left out
                if handle then
                    -- one failing object must not leave pending set: no republish would follow
                    local ok, res = pcall(onObjectExposed, {
                        path = paths[k],
                        type = handle.type,
                        name = handle.options.name,
                        options = handle.options,
                    })
                    if ok and res then
                        n = n + 1
                    elseif not ok and Logger then
                        Logger:getShared():error("[HA] discovery of %s not republished: %s", paths[k], tostring(res))
                    end
                end
            end
            i = last + 1
            if i <= #paths then
                local id = HAStatePublisher.timer(HAStatePublisher.REPUBLISH_BATCH_MS, batch)
                if id and id < 0 then return batch() end -- no timers left: the rest at once
                return
            end
            st.pending = false
            if Logger then
                Logger:getShared():info("[HA] republished discovery for %d objects %s", n, reason)
            end
        end
        batch()
    end)
    if id and id < 0 then st.pending = false end -- no timers left: the next request tries again
end

-- Reconnects and HA's birth message, hooked once per client in this Lua state.
-- liveAtStart: the link was open before setup's first publish.
local function hookReconnect(mqtt, liveAtStart)
    if type(mqtt.isConnected) ~= "function" or type(mqtt.onConnect) ~= "function" then return end
    local st = HAStatePublisher._republish
    st.skipConnect = liveAtStart
    st.setupAt = HAStatePublisher.clock()
    if st.hooked == mqtt then return end
    st.hooked = mqtt
    mqtt:onConnect(function()
        local skip = st.skipConnect and HAStatePublisher.clock() - st.setupAt <= HAStatePublisher.SKIP_CONNECT_MS
        st.skipConnect = false
        if not skip then scheduleRepublish("after reconnect") end
    end)
    mqtt:onDisconnect(function() st.skipConnect = false end)
    -- onMessage + _listen: modules and plugins keep their own callback on this topic
    local topic = HAStatePublisher.haStatusTopic
    local full = type(mqtt._applyPrefix) == "function" and mqtt:_applyPrefix(topic) or topic
    mqtt:onMessage(function(t, payload, qos, retain)
        -- a retained "online" is an old one, not HA starting
        if t == full and payload == "online" and not retain then
            scheduleRepublish("after Home Assistant came online")
        end
    end)
    if type(mqtt._listen) == "function" then
        mqtt:_listen(topic)
    end
end

-- Setup state publisher
-- @param mqttInstance MQTT instance to use
-- @param options table Optional settings:
-- @return boolean Success
function HAStatePublisher.setup(mqttInstance, options)
    if not mqttInstance then
        if Logger then
            Logger:getShared():error("[HA Publisher] No MQTT instance provided")
        end
        return false
    end

    options = options or {}

    HAStatePublisher.mqttInstance = mqttInstance
    -- before the first publish: a link opening during setup may have lost them
    local liveAtStart = type(mqttInstance.isConnected) == "function" and mqttInstance:isConnected() == true

    -- Subscribe to StateBus
    if StateBus and StateBus:getShared() then
        local bus = StateBus:getShared()

        -- State changes of exposed objects
        bus:on("state_changed", onStateChanged)

        -- ExposedObjects events
        bus:on("object_exposed", onObjectExposed)
        bus:on("object_unexposed", onObjectUnexposed)
        bus:on("object_updated", onObjectUpdated)
        bus:on("clicked", onClicked)
        bus:on("availability_changed", onAvailabilityChanged)

        HAStatePublisher.enabled = true
        HAStatePublisher._cluAnnounced = {}
        -- after a reconnect (the broker may have lost or kept stale retained messages)
        if type(mqttInstance.onConnect) == "function" and HAStatePublisher._connectHooked ~= mqttInstance then
            HAStatePublisher._connectHooked = mqttInstance
            mqttInstance:onConnect(function() HAStatePublisher.republishCluAvailability() end)
        end

        if Logger then
            Logger:getShared():info("[HA Publisher] State publisher enabled, listening to StateBus (with ExposedObjects support)")
        end

        -- Publish availability "online"
        HAStatePublisher.mqttInstance:publish(HAStatePublisher.availabilityTopic, "online", 0, true)

        -- Publish discovery for any already-exposed objects
        if ExposedObjects then
            for path, handle in pairs(ExposedObjects:list()) do
                onObjectExposed({
                    path = path,
                    type = handle.type,
                    name = handle.options.name,
                    options = handle.options,
                })
            end
        end

        -- Clear stale discovery for registry objects we no longer expose (orphans
        -- left on the broker by previous runs). Publish-only, runs after the
        -- current exposed set has been republished above.
        HAStatePublisher.reconcile()

        hookReconnect(mqttInstance, liveAtStart)

        return true
    else
        if Logger then
            Logger:getShared():error("[HA Publisher] StateBus not available")
        end
        return false
    end
end

-- Disable state publisher
function HAStatePublisher.disable()
    HAStatePublisher.enabled = false
    if Logger then
        Logger:getShared():info("[HA Publisher] State publisher disabled")
    end
end

-- Check if enabled
function HAStatePublisher.isEnabled()
    return HAStatePublisher.enabled
end

return HAStatePublisher
