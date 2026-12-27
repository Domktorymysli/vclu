---
--- MatterDevices - the devices paired on the Matter devices page (vclu's Matter controller,
--- pkg/matter/controller) as objects. A device's first function (the plug, the light) is
--- matter.<id>, the others matter.<id>.<key> (power, energy, temperature...): they are in the
--- registry like any object, so expose, dashboards, HomeKit, Home Assistant and the Matter
--- bridge see them. Values come from the device's subscription (pollEvents, every 100 ms);
--- commands are queued in Go and shown at once, and a failed one shows the last value the
--- device reported again. While a device does not answer its objects are unavailable.
-- @module MatterDevices
---

local MatterDevices = { _objects = {}, _devices = {} }

-- A device's own report (a wall press, a reading)
local SOURCE = { origin = "physical", actor = "device:matter" }

local function decode(s)
    if type(s) ~= "string" or s == "" then return nil end
    local ok, v = pcall(JSON.decode, JSON, s)
    if ok then return v end
    return nil
end

local function send(obj, op, ...)
    if type(__go_matterctl_cmd) ~= "function" then return false, "matter: not available" end
    local ok, err = __go_matterctl_cmd(obj._matterId, obj._matterKey, op, ...)
    if not ok then
        Logger:warn("[matter] %s %s: %s", tostring(obj._registryPath), op, tostring(err))
    end
    return ok, err
end

-- Shared by every Matter object: what the device reported last, and where it lives
local Common = {}

function Common.init(obj, f, dev)
    obj._matterId, obj._matterKey, obj._matterKind = dev.id, f.key, f.kind
    obj._link = "matter." .. dev.id -- ExposedHandle:isAvailable and availability_changed
    obj._offline = dev.online ~= true
    obj._color = f.color == true
    obj._reported = f.value
    obj._allowedMethods = obj._allowedMethods or {}
end

--- The device's id (matter.<id>) and this function's key ("" for the device's first).
function Common:getDevice()
    return self._matterId, self._matterKey
end

--- Whether the device answers.
function Common:isOnline()
    return self._offline ~= true
end

local function mix(class)
    for k, v in pairs(Common) do
        if k ~= "init" and class[k] == nil then class[k] = v end
    end
    return class
end

--- Sandbox descriptor; the sandbox makes the object again from it (commands are blocked there).
function Common:describe()
    return { kind = "matter", state = self._state, config = { id = self._matterId, key = self._matterKey,
        kind = self._matterKind, color = self._color, name = self._name, online = not self._offline } }
end

-- ==========================================================================
-- Switch (a plug, a relay) and light: on/off
-- ==========================================================================

MatterSwitch = setmetatable({}, { __index = VirtualSwitch })
MatterSwitch.__index = MatterSwitch

function MatterSwitch:new(name, f, dev)
    local obj = VirtualSwitch.new(self, name)
    Common.init(obj, f, dev)
    obj._state = f.value
    return obj
end

function MatterSwitch:_getExposeType()
    return self._matterKind == "light" and "light" or "switch"
end

--- Switches on (shown at once; the device confirms).
-- @api public
function MatterSwitch:switchOn()
    if send(self, "on") then self:updateState(1) end
end

--- Switches off.
-- @api public
function MatterSwitch:switchOff()
    if send(self, "off") then self:updateState(0) end
end

--- 1 on, anything else off.
-- @api public
function MatterSwitch:setValue(v)
    if v == 1 or v == true then self:switchOn() else self:switchOff() end
end

--- Toggles.
-- @api public
function MatterSwitch:toggle()
    if self._state == 1 then self:switchOff() else self:switchOn() end
end

--- What ExposedHandle writes (HomeKit, Home Assistant, dashboards): a command too.
function MatterSwitch:set(index, value)
    if index == 0 then self:setValue(value) end
end

mix(MatterSwitch)

-- ==========================================================================
-- Dimmer: brightness 0..1, colour when the light has it
-- ==========================================================================

MatterDimmer = setmetatable({}, { __index = VirtualDimmer })
MatterDimmer.__index = MatterDimmer

function MatterDimmer:new(name, f, dev)
    local obj = VirtualDimmer.new(self, name)
    Common.init(obj, f, dev)
    obj._state = f.value
    if f.color then
        table.insert(obj._allowedMethods, "setHueSaturation")
        table.insert(obj._allowedMethods, "setColorTemperature")
    end
    return obj
end

--- Brightness 0..1; 0 switches off.
-- @api public
function MatterDimmer:setValue(v)
    v = tonumber(v)
    if not v then return end
    v = math.max(0, math.min(1, v))
    if send(self, "level", v) then
        if v > 0 then self._lastBrightness = v end
        self:updateState(v)
    end
end

--- Brightness in percent.
-- @api public
function MatterDimmer:setBrightness(percent)
    self:setValue((tonumber(percent) or 0) / 100)
end

--- Switches on at the device's last brightness.
-- @api public
function MatterDimmer:switchOn()
    if send(self, "on") then self:updateState(self._lastBrightness or 1) end
end

--- Switches off.
-- @api public
function MatterDimmer:switchOff()
    if send(self, "off") then
        if (self._state or 0) > 0 then self._lastBrightness = self._state end
        self:updateState(0)
    end
end

--- Toggles.
-- @api public
function MatterDimmer:toggle()
    if (self._state or 0) > 0 then self:switchOff() else self:switchOn() end
end

--- Colour as hue (0..360) and saturation (0..1); a light without colour refuses it.
-- @api public
function MatterDimmer:setHueSaturation(hue, saturation)
    if not self._color then error("MatterDimmer:setHueSaturation: this light has no colour", 2) end
    send(self, "hs", tonumber(hue) or 0, tonumber(saturation) or 0)
end

--- White colour temperature in kelvin; a light without colour refuses it.
-- @api public
function MatterDimmer:setColorTemperature(kelvin)
    if not self._color then error("MatterDimmer:setColorTemperature: this light has no colour", 2) end
    send(self, "ct", tonumber(kelvin) or 4000)
end

function MatterDimmer:set(index, value)
    if index == 0 then self:setValue(value) end
end

mix(MatterDimmer)

-- ==========================================================================
-- Sensors: contact and motion (1 open or motion), readings
-- ==========================================================================

MatterBinarySensor = setmetatable({}, { __index = VirtualSensor })
MatterBinarySensor.__index = MatterBinarySensor

function MatterBinarySensor:new(name, f, dev)
    local obj = VirtualSensor.new(self, name)
    Common.init(obj, f, dev)
    obj._state = f.value
    return obj
end

function MatterBinarySensor:_getExposeType()
    return self._matterKind == "motion" and "motion" or "binary_sensor" -- contact: a contact sensor in HomeKit and HA
end

mix(MatterBinarySensor)

MatterReading = setmetatable({}, { __index = VirtualObject })
MatterReading.__index = MatterReading

-- the _type a reading shows as in the registry
local READING_TYPES = { temperature = "ONE_WIRE", humidity = "HUMIDITY_SENSOR", illuminance = "LIGHT_SENSOR_LUX",
    power = "POWER", energy = "ENERGY" }

function MatterReading:new(name, f, dev)
    local obj = VirtualObject.new(self, name)
    obj._type = READING_TYPES[f.kind] or "SENSOR"
    obj._allowedMethods = { "getValue" }
    Common.init(obj, f, dev)
    obj._state = f.value
    return obj
end

function MatterReading:_getExposeType()
    return self._matterKind
end

mix(MatterReading)

-- ==========================================================================
-- Objects of the device list
-- ==========================================================================

local CLASSES = { switch = MatterSwitch, light = MatterSwitch, dimmer = MatterDimmer, contact = MatterBinarySensor,
    motion = MatterBinarySensor, temperature = MatterReading, humidity = MatterReading, illuminance = MatterReading,
    power = MatterReading, energy = MatterReading }

local KIND_NAMES = { power = "moc", energy = "energia", temperature = "temperatura", humidity = "wilgotność",
    illuminance = "jasność", contact = "kontaktron", motion = "ruch", dimmer = "światło" }

local function objectName(dev, f)
    if f.key == "" then return dev.name end
    return dev.name .. " " .. (KIND_NAMES[f.kind] or f.kind)
end

local function make(dev, f)
    local class = CLASSES[f.kind]
    if not class or type(f.path) ~= "string" or f.path:sub(1, 7) ~= "matter." then return nil end
    local obj = class:new(objectName(dev, f), f, dev)
    obj._registryPath = f.path
    return obj
end

--- Makes the objects of every paired device and registers them (matter.<id>...), with the
--- device's name and area as exposeRegistry() defaults. Safe to call again.
function MatterDevices.setup()
    if type(__go_matterctl_devices) ~= "function" then return end
    local list = decode(__go_matterctl_devices()) or {}
    local n = 0
    for _, dev in ipairs(list) do
        if type(dev.id) == "string" and type(dev.functions) == "table" then
            MatterDevices._devices[dev.id] = dev
            for _, f in ipairs(dev.functions) do
                if not MatterDevices._objects[f.path] then
                    local obj = make(dev, f)
                    if obj then
                        MatterDevices._objects[f.path] = obj
                        if registerObject then registerObject(f.path, obj) end
                        local defaults = { name = objectName(dev, f) }
                        if type(dev.area) == "string" and dev.area ~= "" then defaults.area = dev.area end
                        pcall(ExposedObjects.defaults, ExposedObjects, f.path, defaults)
                        n = n + 1
                    end
                end
            end
        end
    end
    if n > 0 then Logger:info("[matter] %d objects of %d Matter devices", n, #list) end
end

--- The object of a paired device: matter.<id> for "id", or a function of it ("id.power").
-- @param id string
-- @return table|nil
function MatterDevices.get(id)
    if type(id) ~= "string" then return nil end
    return MatterDevices._objects["matter." .. id]
end

local function objectsOf(id)
    local out = {}
    local prefix = "matter." .. id
    for path, obj in pairs(MatterDevices._objects) do
        if path == prefix or path:sub(1, #prefix + 1) == prefix .. "." then out[#out + 1] = obj end
    end
    return out
end

local function apply(obj, value)
    obj._reported = value
    StateChange.applyFrom(obj, SOURCE, obj.updateState, obj, value)
end

--- Applies one event from Go.
function MatterDevices._dispatch(ev)
    local bus = EventBus:getShared()
    if ev.type == "state" then
        local path = "matter." .. ev.id .. (ev.key ~= "" and ev.key and ("." .. ev.key) or "")
        local obj = MatterDevices._objects[path]
        if obj then
            local v = ev.value
            if not ev.known then v = nil end
            apply(obj, v)
        end
    elseif ev.type == "online" then
        local on = ev.online == true
        for _, obj in ipairs(objectsOf(ev.id)) do obj._offline = not on end
        bus:emit("matter.device.online", { id = ev.id, online = on })
        StateBus:getShared():emit("availability_changed", { clu = "matter." .. ev.id, available = on })
    elseif ev.type == "result" then
        if not ev.ok then
            local path = "matter." .. ev.id .. (ev.key ~= "" and ev.key and ("." .. ev.key) or "")
            local obj = MatterDevices._objects[path]
            -- the command failed: back to what the device last said
            if obj and obj._reported ~= obj._state then apply(obj, obj._reported) end
            Logger:warn("[matter] %s %s failed: %s", path, tostring(ev.op), tostring(ev.error))
        end
        bus:emit("matter.result", ev)
    elseif ev.type == "meta" then
        local dev = MatterDevices._devices[ev.id]
        if dev then
            dev.name, dev.area = ev.name or dev.name, ev.area
            for _, f in ipairs(dev.functions or {}) do
                local obj = MatterDevices._objects[f.path]
                if obj then
                    obj._name = objectName(dev, f)
                    local opts = { name = obj._name }
                    if type(ev.area) == "string" and ev.area ~= "" then opts.area = ev.area end
                    pcall(ExposedObjects.defaults, ExposedObjects, f.path, opts)
                end
            end
        end
    end
end

--- Drains the events Go queued (at most 50 a tick).
function MatterDevices.pollEvents()
    if type(__go_matterctl_poll) ~= "function" then return end
    for _ = 1, 50 do
        local ev = decode(__go_matterctl_poll())
        if not ev then break end
        local ok, err = pcall(MatterDevices._dispatch, ev)
        if not ok then Logger:warn("[matter] event: %s", tostring(err)) end
    end
end

--- Sandbox factory for describe() output.
function MatterDevices.fromDescriptor(d)
    local cfg = d.config or {}
    if type(cfg.id) ~= "string" or type(cfg.key) ~= "string" or not CLASSES[cfg.kind] then
        error("matter: config.id, key and kind required")
    end
    local dev = { id = cfg.id, name = cfg.name, online = cfg.online ~= false }
    local f = { key = cfg.key, kind = cfg.kind, color = cfg.color == true, value = d.state,
        path = "matter." .. cfg.id .. (cfg.key ~= "" and ("." .. cfg.key) or "") }
    local obj = CLASSES[cfg.kind]:new(cfg.name or f.path, f, dev)
    obj._registryPath = f.path
    MatterDevices._objects[f.path] = obj
    return obj
end

return MatterDevices
