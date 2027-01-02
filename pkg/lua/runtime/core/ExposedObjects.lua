--- ExposedObjects module for unified MQTT/HomeKit exposure
-- Provides a simple API to expose objects to external integrations
-- without requiring knowledge of MQTT or HomeKit internals.
-- @module ExposedObjects

-- ==========================================================================
-- ExposedHandle class
-- ==========================================================================

--- Handle returned by expose() for managing exposed objects
-- @type ExposedHandle
local ExposedHandle = {}
local checkOptions -- defined after capabilities
local TypeMap = require("TypeMap") -- central type mapping

-- A pulse switch (expose option pulse = ms): a gate, an intercom's door release
local PULSE_MIN_MS, PULSE_MAX_MS = 100, 60000
local climateRange -- defined after capabilities
-- A thermostat's modes as Home Assistant presets (0 set point is HA's "none"), and back
local CLIMATE_PRESETS = { [0] = "none", [1] = "away", [2] = "schedule", [3] = "boost" }
local CLIMATE_MODE_OF = { none = 0, away = 1, schedule = 2 }
-- the boost preset's HeatUp when the expose option boost gives none
local BOOST_DELTA, BOOST_MINUTES = 2, 60

-- Counts changes of what is exposed and how; dashboards reuse their rooms until it moves.
-- The cloud client is told too: it only marks its device list dirty and sends it later, so
-- this never waits for Go.
-- An object kept out of HomeKit whatever the options (_noHomekit: a CLU's user feature)
local function noHomekit(obj)
    return type(obj) == "table" and obj._noHomekit == true
end

-- Puts the handle's homekit option back to false when its object is kept out
local function keepOutOfHomekit(handle)
    if noHomekit(handle.object) then handle.options.homekit = false end
end

local function changed()
    if ExposedObjects then ExposedObjects._generation = (ExposedObjects._generation or 0) + 1 end
    if __go_cloud_objectsChanged then __go_cloud_objectsChanged() end
end
ExposedHandle.__index = ExposedHandle

--- Create a new ExposedHandle
-- @param path string Unique path identifier
-- @param obj table Object being exposed
-- @param objType string Type of object (switch, light, sensor, etc.)
-- @param options table Options passed to expose()
-- @return ExposedHandle
-- a handle's own copy of the options (plain tables such as tags one level deep), so
-- objects exposed with one table do not share names, tags or later changes
local function copyOptions(options)
    local out = {}
    for k, v in pairs(options or {}) do
        if type(v) == "table" and getmetatable(v) == nil then
            local t = {}
            for k2, v2 in pairs(v) do t[k2] = v2 end
            v = t
        end
        out[k] = v
    end
    return out
end

function ExposedHandle:new(path, obj, objType, options)
    local h = {
        path = path,
        object = obj,
        type = objType,
        options = copyOptions(options),
        _exposed = true,
        _lastChanged = nil,  -- timestamp (epoch seconds), nil = never changed
        _lastExecute = 0,    -- for scene debounce
        _cooldownMs = 300,   -- 300ms cooldown for scenes
        _unsubscribe = nil,  -- unsubscribe function from object:onChange()
    }
    setmetatable(h, self)
    return h
end

--- Set the display name (fluent)
-- @api public
-- @param n string Display name
-- @return ExposedHandle self for chaining
function ExposedHandle:name(n)
    self.options.name = n
    changed()
    return self
end

--- Mark as read-only (fluent)
-- @api public
-- @return ExposedHandle self for chaining
function ExposedHandle:readonly()
    self.options.readonly = true
    changed()
    return self
end

--- Expose only to MQTT (fluent)
-- @api public
-- @return ExposedHandle self for chaining
function ExposedHandle:mqttOnly()
    self.options.homekit = false
    changed()
    return self
end

--- Expose only to HomeKit (fluent)
-- @api public
-- @return ExposedHandle self for chaining
function ExposedHandle:homekitOnly()
    self.options.mqtt = false
    keepOutOfHomekit(self)
    changed()
    return self
end

--- Set group (fluent)
-- @api public
-- @param g string Group name
-- @return ExposedHandle self for chaining
function ExposedHandle:group(g)
    self.options.group = g
    changed()
    return self
end

--- Set physical area/room (fluent)
-- @api public
-- @param a string Area name (e.g., "Kuchnia", "Salon")
-- @return ExposedHandle self for chaining
function ExposedHandle:area(a)
    self.options.area = a
    changed()
    return self
end

--- Set tags (fluent)
-- @api public
-- @param t table Array of tag strings (e.g., {"critical", "noAutoOff"})
-- @return ExposedHandle self for chaining
function ExposedHandle:tags(t)
    self.options.tags = t
    changed()
    return self
end

--- Set description for AI agents (fluent)
-- @api public
-- @param d string Free-text description with rules and constraints
-- @return ExposedHandle self for chaining
function ExposedHandle:description(d)
    self.options.description = d
    changed()
    return self
end

-- vclu cloud: devices a member may see and command from the app (:remote(), :roles()), and the
-- guards a device holds on every way its commands come in (:pin(), :confirm(): the cloud, voice and
-- API clients, Cloud.lua's command).
-- Kept on the handle, not in options: options are merged by a re-expose and by update(),
-- which would skip the checks below. The PIN never leaves the handle.
local ROLE_PATTERN = '^[a-z0-9][a-z0-9_%-]*$'
local nameWarned = {} -- paths already warned about a path taken from the name
local pinWarned = {}  -- paths already warned about remote{pin = true} without a PIN

local function warn(fmt, ...)
    if Logger then Logger:getShared():warn(fmt, ...) end
end

-- The spec of :remote() and :automations(): nothing or true is {}, else a table of keys (in
-- order, for the message), each true or false: unknown keys first, then the values in the keys'
-- order. Errors point at the caller's line.
local function accessSpec(where, spec, keys)
    if spec == nil or spec == true then return {} end
    if type(spec) ~= 'table' then error(where .. ': expects nothing, true, false or a table', 3) end
    local known = {}
    for _, key in ipairs(keys) do known[key] = true end
    for k in pairs(spec) do
        if not known[k] then error(where .. ': unknown option "' .. tostring(k) .. '" (' .. table.concat(keys, ', ') .. ')', 3) end
    end
    for _, k in ipairs(keys) do
        if spec[k] ~= nil and type(spec[k]) ~= 'boolean' then error(where .. ': ' .. k .. ' must be true or false', 3) end
    end
    return spec
end

--- Make the device reachable from the vclu cloud app: :remote() (or true) lets every member of the home control it, :remote(false) keeps it home whatever the panel's Access page says (and drops its roles), or a table {confirm = true (the person confirms each command), pin = true (each command needs the PIN set with :pin()), readonly = true (seen, never commanded)}. With :roles(...) only people given one of those roles in the cloud reach it. Without it the panel's Access page decides (hidden until opened there). Give the object an id (expose(obj, type, {id = "..."})): the cloud names the device by its path.
-- @param spec table nothing, true, false or {confirm, pin, readonly}
-- @return ExposedHandle self for chaining
-- @api public
function ExposedHandle:remote(spec)
    if self._hidden then return self end
    local where = 'expose:remote'
    if spec == false then
        self._remote = false
        changed()
        return self
    end
    spec = accessSpec(where, spec, { 'confirm', 'pin', 'readonly' })
    if spec.readonly and (spec.confirm or spec.pin) then
        error(where .. ': readonly cannot be combined with confirm or pin', 2)
    end
    self._remote = { roles = self._remote and self._remote.roles or {}, confirm = spec.confirm == true,
        pin = spec.pin == true, readonly = spec.readonly == true }
    if self._pathFrom == 'name' and not nameWarned[self.path] then
        nameWarned[self.path] = true
        warn("[ExposedObjects] %s: the path comes from the name, so renaming the device changes it in the cloud; " ..
            "give it an id (expose(obj, type, { id = \"...\" }))", tostring(self.path))
    end
    changed()
    return self
end

--- Who reaches the remote device in vclu cloud: people given one of these roles there (e.g. 'domownicy', 'gosia'). Call :remote() first. Without it every member of the home does.
-- @param ... string Role names: a-z, 0-9, - and _, as in the cloud
-- @return ExposedHandle self for chaining
-- @api public
function ExposedHandle:roles(...)
    if self._hidden then return self end
    local where = 'expose:roles'
    if not self._remote then error(where .. ': call :remote() first', 2) end
    local list = { ... }
    if #list == 0 then error(where .. ': expects at least one role', 2) end
    for i = 1, #list do
        local r = list[i]
        if type(r) ~= 'string' or #r > 32 or not r:match(ROLE_PATTERN) then
            error(where .. ': invalid role "' .. tostring(r) .. '" (a-z, 0-9, - and _, as in the cloud)', 2)
        end
    end
    self._remote.roles = list
    changed()
    return self
end

--- Let automations use the device, as the Automations column of the panel's Access page does: :automations() (or true) lets them react to it and control it, {readonly = true} only react to it and read it, :automations(false) keeps them away whatever the page says. Without it the page decides (hidden until opened there). Who may write such an automation from the cloud app still follows :remote() and :roles(); devices that open the house, arm it or heat it stay out of automations anyway.
-- @param spec table nothing, true, false or {readonly}
-- @return ExposedHandle self for chaining
-- @api public
function ExposedHandle:automations(spec)
    if self._hidden then return self end
    if spec == false then
        self._automations = 'hidden'
    else
        spec = accessSpec('expose:automations', spec, { 'readonly' })
        self._automations = spec.readonly and 'readonly' or 'full'
    end
    changed()
    return self
end

--- The PIN each command needs, from the cloud's app, by voice or from an API client: 4 to 8 digits, as a string ("0420") or a number. It stays in vCLU: the cloud, the app and the clients never see it. :remote({pin = true}) says the same and needs it: a device with remote{pin = true} and no PIN is not offered at all. Five wrong PINs in a row lock the device for 30 s.
-- @param p string The PIN
-- @return ExposedHandle self for chaining
-- @api public
function ExposedHandle:pin(p)
    if self._hidden then return self end
    local s
    if type(p) == 'number' and p - p == 0 and p >= 0 and p == math.floor(p) then
        s = string.format('%d', p)
    elseif type(p) == 'string' then
        s = p
    end
    if not s or #s < 4 or #s > 8 or not s:match('^%d+$') then
        error('expose:pin: the PIN is 4 to 8 digits', 2)
    end
    self._pin = s
    changed()
    return self
end

--- Each command needs a confirmation, from the cloud's app, by voice or from an API client (confirmed: true): the person or the program says yes first. :confirm(false) takes it back; :remote({confirm = true}) says the same for the cloud's way in.
-- @param on boolean Optional: false takes it back
-- @return ExposedHandle self for chaining
-- @api public
function ExposedHandle:confirm(on)
    if self._hidden then return self end
    if on ~= nil and type(on) ~= 'boolean' then error('expose:confirm: expects nothing, true or false', 2) end
    self._confirm = on ~= false
    changed()
    return self
end

--- Switch the output off once it has been on for this many seconds, whoever switched it on: a dashboard, Home Assistant, HomeKit, MCP, module code, an OM script or a wall button (maxOn subscribes a Grenton object, also with Sync off). A repeated ON does not extend it; the start survives a restart and a Lua reload (a reload switches nothing off). An off that does not happen is retried with backoff and logged as an error; from the second failed try the home gets one important notification (sender "system:maxOn", along its route; e.g. "Pompa (Kotłownia) nie wyłącza się po 30 min. vclu próbuje dalej.", the dashboard name and area, Polish or with OutputGuard.LANG = "en" English) and one more once it is off. :maxOn(false) removes it. A hidden object is guarded too (by its registry path or id).
-- @param s number Seconds > 0, or false
-- @return ExposedHandle self for chaining
-- @api public
function ExposedHandle:maxOn(s)
    if s == false then
        if self._plugin then ExposedObjects._pluginMaxOn[self.path] = nil end
        self._maxOn = nil
        if OutputGuard then OutputGuard.unwatch(self, true) end
        return self
    end
    if type(s) ~= 'number' or s - s ~= 0 or s <= 0 then
        error('expose:maxOn: expects seconds > 0, or false', 2)
    end
    if type(self.object) ~= 'table' or type(self.object.switchOff) ~= 'function' then
        error('expose:maxOn: needs an output with switchOff (a switch, light or dimmer)', 2)
    end
    if self._hidden then
        -- kept out of the integrations, still guarded: by its registry path or its id
        local o = self.object
        self._guardPath = o._registryPath or (self.options.id and ("vclu:" .. tostring(self.options.id)))
        if not self._guardPath then error('expose:maxOn: a hidden object needs a registry path or an id', 2) end
    end
    self._maxOn = s
    -- the user's limit on a plugin's path outlives the plugin's unexpose and expose again
    if self._plugin then ExposedObjects._pluginMaxOn[self.path] = s end
    if (self._exposed or self._hidden) and OutputGuard then OutputGuard.watch(self) end
    return self
end

--- Update options at runtime
-- @api public
-- @param opts table Options to merge (filter = false removes a filter)
-- @return boolean Success, false if handle is inactive
function ExposedHandle:update(opts)
    if not self._exposed then
        return false
    end
    checkOptions(self.type, opts)
    if opts.pulse ~= nil and opts.pulse ~= self.options.pulse then self:_endPulse() end
    for k, v in pairs(opts) do
        self.options[k] = v
    end
    keepOutOfHomekit(self)
    changed()
    if opts.filter ~= nil then StateChange.setFilter(self.object, opts.filter or nil) end
    if StateBus then
        StateBus:getShared():emit("object_updated", { path = self.path })
    end
    return true
end

--- Rename the exposed object
-- @api public
-- @param newName string New display name
-- @return boolean Success, false if handle is inactive
function ExposedHandle:rename(newName)
    if not self._exposed then
        return false
    end
    self.options.name = newName
    changed()
    if StateBus then
        StateBus:getShared():emit("object_updated", { path = self.path })
    end
    return true
end

--- Remove from exposed objects (idempotent - safe to call multiple times)
-- @api public
function ExposedHandle:unexpose()
    if not self._exposed then
        return -- already unexposed
    end
    self._exposed = false
    self:_endPulse()
    if OutputGuard then OutputGuard.unwatch(self, not self._plugin) end
    -- an access change runs exposeRegistry() again: it must not bring this one back
    if ExposedObjects._registryOptions then ExposedObjects._dropped[self.object] = true end
    ExposedObjects:_remove(self.path)
end

--- Get the path identifier
-- @api public
-- @return string path
function ExposedHandle:getPath()
    return self.path
end

--- Check if still exposed
-- @api public
-- @return boolean
function ExposedHandle:isExposed()
    return self._exposed
end

--- Execute scene with debounce protection
-- Prevents double-execution from HomeKit echo
-- @api public
-- @return boolean Success, false if handle is inactive or in cooldown
function ExposedHandle:executeScene()
    if not self._exposed then
        return false
    end
    -- Use Go's wall clock time (ms precision) instead of os.clock() which is CPU time
    local now = __go_time_ms and __go_time_ms() or (os.time() * 1000)
    if now - self._lastExecute < self._cooldownMs then
        if Logger then
            Logger:getShared():debug("[ExposedObjects] Scene %s: ignoring echo (cooldown)", self.path)
        end
        return false -- ignored
    end
    self._lastExecute = now

    if self.object and type(self.object.execute) == "function" then
        self.object:execute(0)
        return true
    end
    return false
end

--- Get last changed timestamp (epoch seconds)
-- @api public
-- @return number|nil Epoch seconds when state last changed, or nil if never
function ExposedHandle:getLastChanged()
    return self._lastChanged
end

-- The CLU_REMOTE the object is on, or nil
function ExposedHandle:_clu()
    local o = self.object
    local clu = type(o) == "table" and rawget(o, "_clu")
    if type(clu) == "table" and clu._serial then return clu end
    return nil
end

-- An object's link (only "matter.<id>" for now: it names an MQTT topic)
local function linkOf(o)
    local link = type(o) == "table" and rawget(o, "_link")
    if type(link) == "string" and link:match("^matter%.[a-z0-9_]+$") then return link end
    return nil
end

--- Whether vCLU hears from the object's CLU: false once the CLU stops answering (3 renewals,
-- polls or firmware checks in a row and a minute without an answer), true again on its next
-- answer; true for an object on no CLU. A Matter device's object: false while it does not answer.
-- StateBus "availability_changed" {clu, available} tells when it changes.
-- @api public
-- @return boolean
function ExposedHandle:isAvailable()
    local clu = self:_clu()
    if clu then return clu._available ~= false end
    local o = self.object
    return not (linkOf(o) and rawget(o, "_offline") == true)
end

-- What the object's availability follows: its CLU's serial, or the link of an object behind
-- another connection (a Matter device's "matter.<id>", false while _offline); nil for none.
-- StateBus "availability_changed" names it as clu.
function ExposedHandle:_linkId()
    local clu = self:_clu()
    if clu then return clu:_serial() end
    return linkOf(self.object)
end

-- The value as last reported, never asked from a CLU (getValue may fall back to a blocking get)
function ExposedHandle:_cachedValue()
    local o = self.object
    if not self._exposed or type(o) ~= "table" then return nil end
    if o._lastState ~= nil or rawget(o, "_clu") ~= nil then return o._lastState end
    return self:getValue()
end

--- Get current value from object
-- @api public
-- @return any Current value, or nil if handle is inactive
function ExposedHandle:getValue()
    if not self._exposed then
        return nil
    end
    -- Prefer cached state (avoids blocking UDP call for Remote* objects)
    if self.object and self.object._lastState ~= nil then
        return self.object._lastState
    end
    if self.object and type(self.object.getValue) == "function" then
        local ok, val = pcall(function() return self.object:getValue() end)
        if ok then return val end
    end
    -- Fallback: raw get(0) for simple objects without getValue()
    if self.object and type(self.object.get) == "function" then
        local ok, val = pcall(function() return self.object:get(0) end)
        if ok then return val end
    end
    return nil
end

--- Set value on object
-- @api public
-- @param value any Value to set
-- @return boolean Success, false if handle is inactive or readonly
function ExposedHandle:setValue(value)
    if not self._exposed then
        return false
    end
    if self.options.readonly then
        return false
    end
    -- a click only reports
    if self.type == "click" then
        return false
    end
    if self.type == "climate" then
        return self:_setTarget(value)
    end
    if self.options.pulse then
        local n = tonumber(value)
        if value == true or (n and n > 0) then return self:_pulse() end
        return true -- off: the pulse switches itself off
    end
    return self:_write(value)
end

-- A pulse switch's "on" from any way in (setValue, the cloud): on for options.pulse ms, then
-- off by itself. Its own pulse(ms) when it has one (a Grenton DOUT is timed on the CLU, so a
-- vCLU restart cannot leave it on), else on and a timer for the off. A pulse asked while one
-- runs is ignored: a second press must not move a gate twice.
-- @return boolean Success
function ExposedHandle:_pulse()
    local obj, ms = self.object, self.options.pulse
    if self._pulsing then return true end
    local ok
    if type(obj) == "table" and type(obj.pulse) == "function" then
        ok = pcall(obj.pulse, obj, ms)
        if ok then self._lastChanged = os.time() end
    else
        ok = self:_write(1)
    end
    if not ok then return false end
    local native = type(obj) == "table" and type(obj.pulse) == "function"
    self._pulsing = native and "native" or "timer"
    if TIMERS then
        self._pulseTimer = TIMERS:setTimeout(ms, function()
            self._pulseTimer = nil
            self:_endPulse()
        end)
    else
        self:_endPulse()
    end
    return true
end

-- Ends a running pulse now: a timed one is switched off (also once unexposed, or with pulse
-- taken off: the relay must not stay on), a native one is the CLU's to end
function ExposedHandle:_endPulse()
    local how = self._pulsing
    if not how then return end
    self._pulsing = nil
    if self._pulseTimer and TIMERS and TIMERS.clearTimer then TIMERS:clearTimer(self._pulseTimer) end
    self._pulseTimer = nil
    if how == "timer" then self:_write(0) end
end

-- How a value reaches the object: a cover moves by setPosition, a light by its own setValue
-- (an RGB light's feature 0 is read-only), anything else writes feature 0
local function writeValue(h, value)
    local obj = h.object
    if h.type == "cover" and (type(obj.setPosition) == "function" or type(obj.open) == "function") then
        return ExposedObjects.coverSetPosition(obj, value)
    end
    if (h.type == "light" or h.type == "dimmer") and type(obj.setValue) == "function" then
        return obj:setValue(value)
    end
    obj:set(0, value)
end

-- Writes the value and records the change (setValue without its checks)
function ExposedHandle:_write(value)
    local obj = self.object
    if type(obj) == "table" and (type(obj.set) == "function" or type(obj.setValue) == "function"
            or type(obj.setPosition) == "function") then
        local old, stateful = StateChange.read(obj)
        if stateful then self._lastSeen = old else old = self._lastSeen end
        local mark = StateChange.mark(obj)
        local ok = pcall(writeValue, self, value)
        if ok then
            self._lastChanged = os.time()
            if not StateChange.publishedSince(obj, mark) then
                -- Write-only controls report the requested value, others the real one
                local new = value
                if stateful then new = StateChange.read(obj) end
                self._lastSeen = new
                -- A plugin's next _notify() must not report this change again
                if obj._notify then obj._notified = new end
                StateChange.publish(self.path, obj, old, new, { type = self.type })
            end
        end
        return ok
    end
    return false
end

-- A thermostat's value is its temperature and its feature 0 the sensor binding: a target
-- goes to setSetpoint, clamped to the expose options min/max (default the type's range)
function ExposedHandle:_setTarget(value)
    local obj, v = self.object, tonumber(value)
    if not v or v - v ~= 0 or type(obj) ~= "table" or type(obj.setSetpoint) ~= "function" then
        return false
    end
    local min, max = climateRange(self)
    v = math.max(min, math.min(max, v))
    local ok = pcall(obj.setSetpoint, obj, v)
    if ok then self._lastChanged = os.time() end
    return ok
end

-- Whether a climate handle takes a mode or a preset: exposed, writable, a climate
local function climateWritable(handle)
    return handle._exposed and not handle.options.readonly and handle.type == "climate"
        and type(handle.object) == "table"
end

--- Switches a climate on or off: "off" calls stop(), its mode when on ("heat" or "cool",
-- ExposedObjects.climateMode) calls start(). Refused when read-only or without start/stop.
-- @api public
-- @param mode string off, heat or cool
-- @return boolean Success, and a string saying why when false
function ExposedHandle:setClimateMode(mode)
    if not climateWritable(self) then return false, "not a writable climate" end
    local o = self.object
    if type(o.start) ~= "function" or type(o.stop) ~= "function" then return false, "mode not settable" end
    local fn
    if mode == "off" then
        fn = o.stop
    elseif mode == select(2, ExposedObjects.climateMode(o)) then
        fn = o.start
    else
        return false, "invalid mode"
    end
    if not pcall(fn, o) then return false, "mode not set" end
    self._lastChanged = os.time()
    return true
end

--- Switches a climate to a preset (ExposedObjects.climatePresets): "none" is setMode(0),
-- "away" setMode(1), "schedule" setMode(2), "boost" heatUp with the expose option boost
-- (default 2 °C for 60 minutes). Refused when read-only or not one of its presets.
-- @api public
-- @param preset string none, away, schedule or boost
-- @return boolean Success, and a string saying why when false
function ExposedHandle:setClimatePreset(preset)
    if not climateWritable(self) then return false, "not a writable climate" end
    local presets = ExposedObjects.climatePresets(self)
    if not presets then return false, "preset not settable" end
    local o, ok = self.object, nil
    if preset == "none" then
        ok = pcall(o.setMode, o, 0)
    else
        local known = false
        for i, p in ipairs(presets) do
            if p == preset then known = true end
        end
        if not known then return false, "invalid preset" end
        if preset == "boost" then
            local b = type(self.options.boost) == "table" and self.options.boost or {}
            ok = pcall(o.heatUp, o, b.delta or BOOST_DELTA, b.minutes or BOOST_MINUTES)
        else
            ok = pcall(o.setMode, o, CLIMATE_MODE_OF[preset])
        end
    end
    if not ok then return false, "preset not set" end
    self._lastChanged = os.time()
    return true
end

-- ==========================================================================
-- Capabilities definitions
-- ==========================================================================

local capabilities = {
    switch = { read = true, write = true, binary = true },
    -- brightness per object: a DOUT exposed as a light is on/off only
    light = { read = true, write = true },
    dimmer = { read = true, write = true, brightness = true, range = {0, 1} },
    sensor = { read = true, write = false, binary = true },
    binary_sensor = { read = true, write = false, binary = true },
    motion = { read = true, write = false, binary = true, event = true },
    occupancy = { read = true, write = false, binary = true },
    temperature = { read = true, write = false, numeric = true, unit = "°C", range = {-40, 80} },
    humidity = { read = true, write = false, numeric = true, unit = "%", range = {0, 100} },
    illuminance = { read = true, write = false, numeric = true, unit = "lx", range = {0, 100000} },
    -- meter readings; units: the ones Home Assistant takes for the type, the first by default
    power = { read = true, write = false, numeric = true, unit = "W", units = { "W", "kW" } },
    energy = { read = true, write = false, numeric = true, unit = "kWh", units = { "kWh", "Wh", "MWh" } },
    voltage = { read = true, write = false, numeric = true, unit = "V", units = { "V", "mV", "kV" } },
    current = { read = true, write = false, numeric = true, unit = "A", units = { "A", "mA" } },
    cover = { read = true, write = true, position = true, range = {0, 100} },
    scene = { read = false, write = false, execute = true, stateless = true },
    number = { read = true, write = true, range = {0, 100} },
    text = { read = true, write = false },
    button = { read = false, write = false, execute = true, event = true },
    -- a button's presses (OnClick, OnDoubleClick, OnLongPress): no state, no commands
    click = { read = false, write = false, stateless = true, kinds = TypeMap.clickKinds },
    -- New types
    lock = { read = true, write = true, binary = true },
    fan = { read = true, write = true, speed = true, range = {0, 100} },
    -- a thermostat (getValue, getTarget, setSetpoint): only by expose(); exposeRegistry() takes a CLU's one when switched on (see explicitOnly)
    climate = { read = true, write = true, temperature = true, range = {5, 35}, explicitOnly = true },
    garage_door = { read = true, write = true, binary = true },
}

-- The target range of a climate: the expose options min/max, else the type's
climateRange = function(handle)
    local range = capabilities.climate.range
    return tonumber(handle.options.min) or range[1], tonumber(handle.options.max) or range[2]
end

-- filter is only for read-only numeric sensors: on a control it would
-- swallow commands, on a binary sensor or a scene it makes no sense
local function checkFilterOption(objType, filter)
    if filter == nil or filter == false then return end
    local caps = capabilities[objType] or {}
    if not (caps.numeric and caps.read and not caps.write) then
        error("ExposedObjects:expose() - filter is for read-only numeric sensors, not '" .. tostring(objType) .. "'", 4)
    end
    local ok, err = pcall(StateChange.checkFilter, filter)
    if not ok then error("ExposedObjects:expose() - " .. tostring(err), 4) end
end

-- Raises when a type with a list of units (power, energy...) gets another unit
local function checkUnit(objType, unit, from, level)
    local units = (capabilities[objType] or {}).units
    if not units or unit == nil then return end
    for _, u in ipairs(units) do
        if u == unit then return end
    end
    error("ExposedObjects:expose() - " .. from .. " '" .. tostring(unit) .. "' is not a unit of '" .. objType
        .. "' (" .. table.concat(units, ", ") .. ")", level)
end

-- The unit of an object: VirtualNumber:getMeta().unit
local function objectUnit(obj)
    if type(obj) ~= "table" or type(obj.getMeta) ~= "function" then return nil end
    local ok, meta = pcall(obj.getMeta, obj)
    return ok and type(meta) == "table" and meta.unit or nil
end

-- Raises unless kinds is a list of a click's kinds without repeats
local function checkKinds(objType, kinds)
    if kinds == nil then return end
    if objType ~= "click" then
        error("ExposedObjects:expose() - kinds is for a click, not '" .. tostring(objType) .. "'", 4)
    end
    local known, seen = {}, {}
    for _, k in ipairs(TypeMap.clickKinds) do known[k] = true end
    local n = 0
    for _ in pairs(type(kinds) == "table" and kinds or {}) do n = n + 1 end
    if type(kinds) ~= "table" or n == 0 or n ~= #kinds then
        error("ExposedObjects:expose() - kinds must be a list, e.g. { \"single\", \"long\" }", 4)
    end
    for _, k in ipairs(kinds) do
        if not known[k] or seen[k] then
            error("ExposedObjects:expose() - kinds: '" .. tostring(k) .. "' is not a kind or is repeated ("
                .. table.concat(TypeMap.clickKinds, ", ") .. ")", 4)
        end
        seen[k] = true
    end
end

-- Raises for invalid expose options; nothing is changed before it passes
checkOptions = function(objType, opts)
    for _, k in ipairs({ 'remote', 'roles', 'pin', 'maxOn' }) do
        if opts[k] ~= nil then error('expose: use :' .. k .. '() instead of the option ' .. k, 3) end
    end
    checkFilterOption(objType, opts.filter)
    checkUnit(objType, opts.unit, "unit", 4)
    checkKinds(objType, opts.kinds)
    if opts.history ~= nil and type(opts.history) ~= "boolean" then
        error("ExposedObjects:expose() - history must be true or false", 3)
    end
    if opts.dashboard ~= nil and type(opts.dashboard) ~= "boolean" then
        error("ExposedObjects:expose() - dashboard must be true or false", 3)
    end
    if opts.boost ~= nil and opts.boost ~= false then
        if objType ~= "climate" then
            error("ExposedObjects:expose() - boost is for a climate, not '" .. tostring(objType) .. "'", 3)
        end
        local b = opts.boost
        if type(b) ~= "table" then
            error("ExposedObjects:expose() - boost must be false or { delta = °C, minutes = n }", 3)
        end
        for k in pairs(b) do
            if k ~= "delta" and k ~= "minutes" then
                error("ExposedObjects:expose() - boost: unknown key '" .. tostring(k) .. "' (delta, minutes)", 3)
            end
        end
        if b.delta ~= nil and (type(b.delta) ~= "number" or b.delta <= 0 or b.delta > 15) then
            error("ExposedObjects:expose() - boost.delta must be above 0 and at most 15 °C", 3)
        end
        if b.minutes ~= nil and (type(b.minutes) ~= "number" or b.minutes < 1 or b.minutes % 1 ~= 0) then
            error("ExposedObjects:expose() - boost.minutes must be a whole number above 0", 3)
        end
    end
    if opts.pulse ~= nil and opts.pulse ~= false then
        if objType ~= "switch" then
            error("ExposedObjects:expose() - pulse is for a switch, not '" .. tostring(objType) .. "'", 3)
        end
        local ms = opts.pulse
        if type(ms) ~= "number" or ms % 1 ~= 0 or ms < PULSE_MIN_MS or ms > PULSE_MAX_MS then
            error("ExposedObjects:expose() - pulse must be milliseconds, a whole number from " ..
                PULSE_MIN_MS .. " to " .. PULSE_MAX_MS, 3)
        end
    end
end

-- ==========================================================================
-- hashStable - deterministic hash for path generation
-- ==========================================================================

local function hashStable(obj, objType)
    local parts = {}
    -- Use description and address if available
    if obj.description then table.insert(parts, obj.description) end
    if obj.address then table.insert(parts, tostring(obj.address)) end
    if obj.id then table.insert(parts, tostring(obj.id)) end
    table.insert(parts, objType)

    local str = table.concat(parts, "_")
    -- Simple hash: sum of ASCII codes modulo
    local h = 0
    for i = 1, #str do
        h = (h * 31 + string.byte(str, i)) % 2147483647
    end
    return string.format("%08x", h)
end

-- ==========================================================================
-- ExposedObjects module (singleton)
-- ==========================================================================

ExposedObjects = {
    _objects = {},        -- path -> ExposedHandle
    _byHaKey = {},        -- haKey -> set of the paths in _objects with that key
    _pluginMaxOn = {},    -- a plugin's path -> the maxOn a module set on it
    _objectToPath = {},   -- weak table: object_ref -> path (stability after restart)
    _pluginContext = nil, -- current plugin ID (set by plugin sandbox)
    _noUnsubscribeWarned = {}, -- weak set: objects already warned about onChange()
    _hidden = {},         -- weak set: objects a module exposed with hidden = true
    _dropped = {},        -- weak set: objects a module unexposed after exposeRegistry()
    _clickHooked = {},    -- weak set: click sources whose events are listened to
}

-- Make _objectToPath a weak table (keys are garbage collected)
setmetatable(ExposedObjects._objectToPath, { __mode = "k" })
setmetatable(ExposedObjects._noUnsubscribeWarned, { __mode = "k" })
setmetatable(ExposedObjects._hidden, { __mode = "k" })
setmetatable(ExposedObjects._dropped, { __mode = "k" })
setmetatable(ExposedObjects._clickHooked, { __mode = "k" })

-- The HA unique_id of a path (StatePublisher builds it the same way)
local function haKey(path)
    local base, id = path:match("^([^:]+):(.+)$")
    if not base or not id then
        base, id = "vclu", path
    end
    return (string.lower(base .. "_" .. id):gsub("[^%w]", "_"))
end

-- The runtime's directory: its frames are not the module that exposed a device
local RUNTIME_DIR = (function()
    local info = debug and debug.getinfo and debug.getinfo(1, 'S')
    local src = info and tostring(info.source or '') or ''
    return src:match('^@?(.*[/\\])core[/\\][^/\\]*$')
end)()

-- Where a module called expose(): {file, line} of the first frame outside the runtime, nil when
-- not known. Only the panel's "What each person sees" shows it.
local function exposedFrom()
    if not RUNTIME_DIR or not (debug and debug.getinfo) then return nil end
    for level = 2, 16 do
        local info = debug.getinfo(level, 'Sl')
        if not info then return nil end
        local raw = tostring(info.source or '')
        local src = raw:sub(1, 1) == '@' and raw:sub(2) or raw
        if src:sub(1, #RUNTIME_DIR) ~= RUNTIME_DIR and src:match('%.lua$') and (info.currentline or -1) > 0 then
            return { file = src, line = info.currentline }
        end
    end
    return nil
end

--- Generate a stable path for an object
-- @param obj table Object to expose
-- @param objType string Object type
-- @param options table Options with optional path/id/name
-- @param pluginId string Optional plugin ID
-- @return string Generated path
-- @return string Generated path, and "name" when it was made from options.name (it changes
-- with the name: :remote() warns about it)
local function generatePath(obj, objType, options, pluginId)
    -- Priority 1: explicit path
    if options.path then
        return options.path
    end

    -- Priority 2: check if object was already exposed (weak table lookup)
    if ExposedObjects._objectToPath[obj] then
        return ExposedObjects._objectToPath[obj]
    end

    -- Priority 3: check if object exists in _registry (same object reference)
    -- This ensures expose(dom1.DOU0789) uses registry path CLU220000592.DOU0789
    if _registry then
        for path, regObj in pairs(_registry) do
            if regObj == obj then
                return path
            end
        end
    end

    -- Priority 4: plugin_id:id or plugin_id:name or obj._id or obj._name
    local base = pluginId or "vclu"
    local id = options.id or obj._id or options.name or obj._name
    local from = (options.id == nil and obj._id == nil and options.name ~= nil) and "name" or nil

    -- Priority 5: stable hash
    if not id then
        id = hashStable(obj, objType)
    end

    return base .. ":" .. id, from
end

--- Expose an object to MQTT and HomeKit
-- @param obj table Object to expose (must implement get(0))
-- @param objType string Type: switch, light, dimmer, sensor, temperature, etc.
-- @param options table Optional settings: name, path, id, readonly, hidden, mqtt, homekit, group,
--   pulse = ms for a switch that must only pulse (a gate, an intercom): "on" from any integration
--   switches it on for that long (100-60000 ms), "off" does nothing,
--   filter = {delta, heartbeat} for noisy numeric sensors (see StateChange.setFilter),
--   history = false to keep the object's changes out of the history store,
--   min/max/step for a number or a climate (a climate's target is clamped to min/max),
--   unit: a number's, or one Home Assistant takes for power (W, kW), energy (kWh, Wh, MWh),
--   voltage (V, mV, kV) or current (A, mA); without it the object's unit, else W, kWh, V, A,
--   area, floor (the house model: lib/panel, section:area, dash:floor),
--   panel/dashboard = false keeps it off panels/dashboards, true puts it on them outside kinds
--   (a dashboard has widgets only for light, switch, dimmer, cover, temperature, humidity, lock, climate)
-- @return ExposedHandle Handle for managing the exposed object
function ExposedObjects:expose(obj, objType, options)
    options = options or {}

    -- Validate object
    if obj == nil then
        error("ExposedObjects:expose() - object is nil")
    end

    -- Validate type
    if not capabilities[objType] then
        local validTypes = {}
        for k in pairs(capabilities) do table.insert(validTypes, k) end
        error("ExposedObjects:expose() - unknown type '" .. tostring(objType) ..
              "'. Valid types: " .. table.concat(validTypes, ", "))
    end

    checkOptions(objType, options)
    if options.unit == nil then checkUnit(objType, objectUnit(obj), "the object's unit", 3) end
    if objType == "click" and (type(obj) ~= "table" or type(obj.onEvent) ~= "function") then
        error("ExposedObjects:expose() - a click needs an object with onEvent(name, fn), e.g. VirtualClick", 2)
    end

    -- Check if hidden: kept out, also of exposeRegistry() before or after this call
    if options.hidden then
        if Logger then
            Logger:getShared():debug("[ExposedObjects] Object marked as hidden, not exposing")
        end
        self._hidden[obj] = true
        local exposed = self:_handleOf(obj)
        if exposed then
            exposed:unexpose()
        end
        -- Return a dummy handle that does nothing
        local dummy = ExposedHandle:new("_hidden_", obj, objType, options)
        dummy._exposed = false
        dummy._hidden = true
        return dummy
    end

    self._hidden[obj] = nil
    self._dropped[obj] = nil

    -- Check if object was already exposed (identity is locked)
    local existingPath = self._objectToPath[obj]
    if existingPath then
        local existing = self._objects[existingPath]
        if existing and existing.object == obj and existing:isExposed() then
            -- Warn if user tries to change identity (id/path)
            if (options.id or options.path) and (options.path or options.id) ~= existingPath then
                local attemptedId = options.path or options.id
                if Logger then
                    Logger:getShared():warn(
                        "[ExposedObjects] Identity change ignored for '%s'. " ..
                        "id/path is locked after first expose. Use :rename() to change display name.",
                        existingPath
                    )
                end
            end
            -- the type is locked too: check the filter against it
            checkOptions(existing.type, options)
            -- Update only non-identity options (name, readonly, mqtt, homekit, etc.)
            for k, v in pairs(options) do
                if k ~= "id" and k ~= "path" then
                    existing.options[k] = v
                end
            end
            keepOutOfHomekit(existing)
            -- the module's expose() is where its options are changed, also for a registry object
            -- a bare expose() only to get the handle leaves it where the options were set
            if not self._inRegistry and next(options) ~= nil then existing._from = exposedFrom() or existing._from end
            if options.filter ~= nil then StateChange.setFilter(obj, options.filter or nil) end
            changed()
            -- new options reach Home Assistant, as handle:update() does
            if next(options) ~= nil and StateBus then
                StateBus:getShared():emit("object_updated", { path = existingPath })
            end
            if Logger then
                Logger:getShared():debug("[ExposedObjects] Re-expose (idempotent): %s", existingPath)
            end
            return existing
        end
    end

    -- Generate path for new object
    local pluginId = self._pluginContext
    local path, pathFrom = generatePath(obj, objType, options, pluginId)

    -- Check for path collision (different object, same path)
    if self._objects[path] then
        local existing = self._objects[path]
        if existing.object ~= obj then
            if Logger then
                Logger:getShared():error(
                    "[ExposedObjects] Path collision: '%s' already used by another object",
                    path
                )
            end
            error("ExposedObjects:expose() - path '" .. path .. "' already in use by another object")
        end
        -- Same object, same path - idempotent
        return existing
    end

    -- MQTT topics and HA unique_ids lower-case the path and turn every other character
    -- into "_": two paths alike after that would share one entity and its commands
    -- (a plugin's on either side is refused, two of the user's are a warning)
    local key = haKey(path)
    for other in pairs(self._byHaKey[key] or {}) do
        local h = self._objects[other]
        if other ~= path and h:isExposed() then
            local msg = "path '" .. path .. "' would share its MQTT topic with '" .. other .. "'"
            if pluginId or other:sub(1, 1) == "@" or path:sub(1, 1) == "@" then
                error("ExposedObjects:expose() - " .. msg)
            end
            if Logger then Logger:getShared():warn("[ExposedObjects] %s", msg) end
        end
    end

    -- Create handle
    local handle = ExposedHandle:new(path, obj, objType, options)
    handle._pathFrom = pathFrom
    if not self._inRegistry then handle._from = exposedFrom() end
    if pluginId then
        handle._plugin = pluginId
        local s = self._pluginMaxOn[path]
        if s then
            local ok, err = pcall(handle.maxOn, handle, s)
            if not ok and Logger then Logger:getShared():error("[ExposedObjects] %s: maxOn not kept: %s", path, tostring(err)) end
        end
    end

    -- Apply defaults
    if options.mqtt == nil then handle.options.mqtt = true end
    if options.homekit == nil then handle.options.homekit = true end
    keepOutOfHomekit(handle)

    -- Store in ExposedObjects registry
    self._objects[path] = handle
    self._byHaKey[key] = self._byHaKey[key] or {}
    self._byHaKey[key][path] = true
    self._objectToPath[obj] = path
    changed()

    -- Ensure object is also in _registry (single source of truth for all objects).
    -- Objects from om.lua are already there; scenes/plugins added via expose() are not.
    if _registry and not _registry[path] then
        _registry[path] = obj
        if StateChange then StateChange.attachHistory(obj, nil) end
        handle._addedToRegistry = true  -- track so we can clean up on unexpose
    elseif _registry and type(_registry[path]) == "function" then
        -- An object at "get" or "value" would hide _:get or _:value from every module.
        if Logger then
            Logger:getShared():warn("[ExposedObjects] path '%s' is a name of a registry method, so _:get "
                .. "and _:value will not find this object; use a path such as vclu:%s", path, path)
        end
    end

    StateChange.setFilter(obj, options.filter)

    -- Register onChange callback to propagate state changes
    -- Store unsubscribe function for cleanup on unexpose()
    if type(obj.onChange) == "function" then
        local unsubscribe = obj:onChange(function(value, old)
            -- Plugin sensors emit OnChange without old; fall back to last seen
            if old == nil then old = handle._lastSeen end
            -- Remote*/Virtual* filter in updateState, before their own callbacks
            if not obj._selfFilter then
                local report
                report, old = StateChange.filter(obj, old, value)
                if not report then return end
            end
            handle._lastSeen = value
            if handle._exposed then
                handle._lastChanged = os.time()
                StateChange.publish(handle.path, obj, old, value, { type = handle.type })
            end
        end)
        -- Store unsubscribe if returned (required by Best Practices)
        if type(unsubscribe) == "function" then
            handle._unsubscribe = unsubscribe
        elseif not self._noUnsubscribeWarned[obj] then
            self._noUnsubscribeWarned[obj] = true
            if Logger then
                Logger:getShared():warn("[ExposedObjects] %s: onChange() returned no unsubscribe function; " ..
                    "its callback stays registered after unexpose()", path)
            end
        end
    end

    if objType == "click" and not self._clickHooked[obj] then
        -- once per object: the handle is looked up at each click
        self._clickHooked[obj] = true
        for event, kind in pairs(TypeMap.clickEvents) do
            obj:onEvent(event, function() ExposedObjects:_clicked(obj, kind) end)
        end
    end

    if Logger then
        Logger:getShared():info("[ExposedObjects] Exposed: %s (type=%s, name=%s)",
            path, objType, options.name or "unnamed")
    end

    -- Emit event for MQTT/HomeKit to pick up
    if StateBus then
        StateBus:getShared():emit("object_exposed", {
            path = path,
            type = objType,
            name = options.name,
            options = options,
        })
    end

    return handle
end

--- The handle exposing obj now (nil when it is not exposed), whichever form exposed it
-- @param obj table Object
-- @return ExposedHandle or nil
function ExposedObjects:_handleOf(obj)
    local h = self._objects[self._objectToPath[obj] or ""]
    if h and h.object == obj and h:isExposed() then
        return h
    end
    return nil
end

--- The kinds an exposed click has: the expose option kinds, else the object's CLICK_KINDS, else all
-- @param handle ExposedHandle
-- @return table List of kinds (single, double, long), nil for another type
function ExposedObjects.clickKinds(handle)
    if handle.type ~= "click" then return nil end
    local o = handle.object
    -- pcall: a plugin's handle raises once the plugin has stopped
    local ok, own = pcall(function() return type(o) == "table" and o.CLICK_KINDS end)
    return handle.options.kinds or (ok and type(own) == "table" and own) or TypeMap.clickKinds
end

-- A click of obj: to StateBus ("clicked" {path, kind}) when it is exposed as a click with that kind
function ExposedObjects:_clicked(obj, kind)
    local h = self:_handleOf(obj)
    if not h or h.type ~= "click" then return end
    local listed = false
    for _, k in ipairs(ExposedObjects.clickKinds(h)) do
        if k == kind then listed = true end
    end
    if not listed then return end
    h._lastChanged = os.time()
    if StateBus then StateBus:getShared():emit("clicked", { path = h.path, kind = kind }) end
end

--- Remove an exposed object by path
-- @param path string Path to remove
function ExposedObjects:_remove(path)
    local handle = self._objects[path]
    if handle then
        -- Unsubscribe from object's onChange (cleanup callback)
        if handle._unsubscribe and type(handle._unsubscribe) == "function" then
            local ok, err = pcall(handle._unsubscribe)
            if not ok and Logger then
                Logger:getShared():warn("[ExposedObjects] Unsubscribe failed for %s: %s", path, tostring(err))
            end
            handle._unsubscribe = nil
        end

        StateChange.setFilter(handle.object, nil)
        -- a plugin stopping keeps the start: the same path guarded again goes on
        if OutputGuard then OutputGuard.unwatch(handle) end

        -- Remove from _registry if we added it (don't remove om.lua objects)
        if handle._addedToRegistry and _registry then
            _registry[path] = nil
        end

        self._objects[path] = nil
        local same = self._byHaKey[haKey(path)]
        if same then same[path] = nil end
        -- Note: _objectToPath weak table will clean up automatically
        changed()

        if Logger then
            Logger:getShared():info("[ExposedObjects] Unexposed: %s", path)
        end

        if StateBus then
            StateBus:getShared():emit("object_unexposed", { path = path })
        end
    end
end

--- Get an exposed handle by path (fields as in list())
-- @api public
-- @param path string Exposed path
-- @return ExposedHandle or nil when nothing is exposed at that path
function ExposedObjects:get(path)
    return self._objects[path]
end

--- All exposed objects: the live map, read it and never change it
-- @api public
-- @return table path -> handle; stable fields: type, options.name, options.area, options.tags, getValue()
function ExposedObjects:list()
    return self._objects
end

local function setOf(list)
    local s = {}
    for _, v in ipairs(list or {}) do s[v] = true end
    return s
end

-- Lights, switches, dimmers and locks first, then covers, then the rest
local SCREEN_ORDER = { light = 1, switch = 1, dimmer = 1, lock = 1, cover = 2 }

-- Polish letters sort right after their base letter (c < ć < d), case-insensitive
local POLISH = { ["ą"] = "a\2", ["ć"] = "c\2", ["ę"] = "e\2", ["ł"] = "l\2", ["ń"] = "n\2",
    ["ó"] = "o\2", ["ś"] = "s\2", ["ź"] = "z\2", ["ż"] = "z\3",
    ["Ą"] = "a\2", ["Ć"] = "c\2", ["Ę"] = "e\2", ["Ł"] = "l\2", ["Ń"] = "n\2",
    ["Ó"] = "o\2", ["Ś"] = "s\2", ["Ź"] = "z\2", ["Ż"] = "z\3" }

-- Sort key of a name: each character as its base letter and a rank
local function sortKey(name)
    return (tostring(name):lower():gsub("[%z\1-\127\194-\244][\128-\191]*", function(c)
        return POLISH[c] or (c .. "\1")
    end))
end

-- What a screen (lib/panel, a dashboard section) shows of the given areas: objects of a kind
-- in opts.kinds or with options[opts.flag] = true, not flag = false, not in opts.skip, on
-- opts.floor when given; sorted as SCREEN_ORDER, then by opts.key(name) (default: Polish
-- order, then by name), then by path.
-- @return table { { path, handle }, ... }
function ExposedObjects:_inArea(areas, opts)
    local inArea, kinds, skip = setOf(areas), setOf(opts.kinds), setOf(opts.skip)
    -- a key of the caller's own (lib/panel) breaks ties by path, as it always did
    local byName = opts.key == nil
    local key = opts.key or sortKey
    local found = {}
    for path, h in pairs(self._objects) do
        local o = h.options or {}
        local flag = o[opts.flag]
        if inArea[o.area] and (opts.floor == nil or o.floor == opts.floor)
            and (flag == true or (flag ~= false and kinds[h.type])) and not skip[path] then
            found[#found + 1] = { path = path, handle = h, name = tostring(o.name or path), key = key(o.name or path) }
        end
    end
    table.sort(found, function(a, b)
        local oa, ob = SCREEN_ORDER[a.handle.type] or 3, SCREEN_ORDER[b.handle.type] or 3
        if oa ~= ob then return oa < ob end
        if a.key ~= b.key then return a.key < b.key end
        if byName and a.name ~= b.name then return a.name < b.name end
        return a.path < b.path
    end)
    return found
end

-- The areas on a floor: those in order first, in that order, then the rest by key(area)
-- (default: Polish order), then by name
function ExposedObjects:_areasOn(floor, order, key)
    key = key or sortKey
    local seen, list = {}, {}
    for _, h in pairs(self._objects) do
        local o = h.options or {}
        if o.floor == floor and o.area and not seen[o.area] then
            seen[o.area] = true
            list[#list + 1] = o.area
        end
    end
    local rank, keys = {}, {}
    for i, a in ipairs(order or {}) do rank[a] = i end
    for _, a in ipairs(list) do keys[a] = key(a) end
    table.sort(list, function(a, b)
        local ra, rb = rank[a] or math.huge, rank[b] or math.huge
        if ra ~= rb then return ra < rb end
        if keys[a] ~= keys[b] then return keys[a] < keys[b] end
        return a < b
    end)
    return list
end

-- What the panel's Access page gives a device in the cloud ("full", "readonly" or "hidden") when
-- Lua's :remote() says nothing about it: hidden until the owner opens it there
local function panelCloud(path)
    local level = AccessControl and AccessControl.get('cloud', path)
    if level == 'full' or level == 'readonly' then return level end
    return 'hidden' -- anything else, a typo in the access file too, keeps it closed
end

-- What a remote command reaches: the handle when it is exposed with :remote() and, with
-- remote{pin = true}, has a PIN, or, without :remote() or :remote(false), when the panel opens it
-- (Cloud._command)
function ExposedObjects:_remoteHandle(path)
    local h = self._objects[path]
    if not h or not h._exposed or h._hidden or h._remote == false then return nil end
    if h._remote then
        if h._remote.pin and not h._pin then return nil end
        return h
    end
    if panelCloud(path) == 'hidden' then return nil end
    return h
end

-- Who reaches a remote device: the roles of :roles(...); none (every member) when the panel shares it
function ExposedObjects._remoteRoles(h)
    return h._remote and h._remote.roles or {}
end

-- What each command on h needs, whichever way it comes in: the PIN (:pin(), or remote{pin = true},
-- which needs one) and a confirmation (:confirm() or remote{confirm = true})
function ExposedObjects._guards(h)
    local r = h._remote or {}
    return h._pin ~= nil or r.pin == true, h._confirm == true or r.confirm == true
end

-- The access a remote viewer or an API client gets: readonly, pin, confirm or full
-- (proto.Object.Access)
function ExposedObjects._deviceAccess(h)
    local r = h._remote or {}
    if r.readonly or h.options.readonly then return 'readonly' end
    local pin, confirm = ExposedObjects._guards(h)
    if pin then return 'pin' end
    if confirm then return 'confirm' end
    return 'full'
end

-- The access a remote viewer gets: as for an API client, or readonly when the panel shares the
-- device read-only
function ExposedObjects._remoteAccess(h)
    if not h._remote and panelCloud(h.path) == 'readonly' then return 'readonly' end
    return ExposedObjects._deviceAccess(h)
end

-- What a client of the device API reaches (Cloud._clientCommand): any exposed device but those
-- exposed only for the cloud; one with
-- remote{pin = true} only once it has a PIN, as for the cloud
function ExposedObjects:_deviceHandle(path)
    local h = self._objects[path]
    if not h or not h._exposed or h._hidden or h._cloudOnly then return nil end
    if h._remote and h._remote.pin and not h._pin then return nil end
    return h
end


local function plainString(v)
    if type(v) == 'string' then return v end
    if type(v) == 'number' then return tostring(v) end
    return nil
end

-- One device as the device API lists it (proto.Object): never the PIN; roles only for the cloud
local function deviceEntry(path, h, access, roles)
    local o = h.options or {}
    local obj = h.object
    local name = plainString(o.name) or (type(obj) == 'table' and plainString(obj._name)) or tostring(path)
    local e = { path = tostring(path), type = tostring(h.type), name = name,
        area = plainString(o.area), floor = plainString(o.floor), access = access,
        pulse = (o.pulse and h.type == 'switch') and true or nil,
        -- what the device is, in Home Assistant's words (gate, garage, shutter, ...)
        class = plainString(o.device_class) }
    if roles and #roles > 0 then
        local copy = {}
        for i = 1, #roles do copy[i] = roles[i] end
        e.roles = copy
    end
    return e
end

--- The devices the cloud gets (exposed with :remote(), or opened on the panel's Access page), for
-- its snapshot: sorted by path, each {path, type, name, area, floor, access, roles, class,
-- automations}, never the PIN
-- @return table Array of plain tables
function ExposedObjects:remoteList()
    local out = {}
    for path, h in pairs(self._objects) do
        if h._exposed and not h._hidden and h._remote and h._remote.pin and not h._pin then
            if not pinWarned[path] then
                pinWarned[path] = true
                warn("[ExposedObjects] %s: remote{pin = true} without :pin(...), not offered to the cloud", tostring(path))
            end
        elseif self:_remoteHandle(path) then
            local e = deviceEntry(path, h, ExposedObjects._remoteAccess(h), ExposedObjects._remoteRoles(h))
            e.automations = h._automations -- Lua's :automations(); Go fills the page's level otherwise
            out[#out + 1] = e
        end
    end
    table.sort(out, function(a, b) return a.path < b.path end)
    return out
end

--- The panel's access changed (LuaAPI.syncProfiles): once exposeRegistry() has run, registry
-- objects it opens are exposed now, not at the next reload, and the cloud gets its list again
function ExposedObjects:accessChanged()
    if not self._registryOptions then return changed() end
    -- a handle made only for the cloud goes once the cloud closes, or once MQTT or HomeKit
    -- opens (exposeRegistry makes it again with their options)
    for path, h in pairs(self._objects) do
        if h._cloudOnly and h._remote == nil and (panelCloud(path) == 'hidden' or not AccessControl.isHidden("mqtt", path)
            or not AccessControl.isHidden("homekit", path)) then
            h._exposed = false
            self:_remove(path)
        end
    end
    -- new handles only: integrations check access live, and setting mqtt/homekit = false on
    -- handles again would stick after the page opens them back
    self:exposeRegistry(self._registryOptions, true)
    changed()
end

--- What Lua's :remote() and :automations() say, for the panel's Access page: sorted by path, each
-- {path, remote, automations} with remote false (:remote(false), kept home) or {access, roles}, and
-- automations "full", "readonly" or "hidden"; either is left out when Lua says nothing about it,
-- and the page decides.
-- @return table Array of plain tables
function ExposedObjects:luaRemoteList()
    local out = {}
    for path, h in pairs(self._objects) do
        if h._exposed and not h._hidden and (h._remote ~= nil or h._automations ~= nil) then
            local e = { path = tostring(path), automations = h._automations }
            if h._remote then
                local roles = {}
                for i = 1, #h._remote.roles do roles[i] = h._remote.roles[i] end
                e.remote = { access = ExposedObjects._remoteAccess(h), roles = roles }
            elseif h._remote == false then
                e.remote = false
            end
            out[#out + 1] = e
        end
    end
    table.sort(out, function(a, b) return a.path < b.path end)
    return out
end

--- Every exposed device, for the clients of the device API (Go keeps those the client's profiles
-- let it read): sorted by path, each {path, type, name, area, floor, access}, never the PIN
-- @return table Array of plain tables
function ExposedObjects:deviceList()
    local out = {}
    for path in pairs(self._objects) do
        local h = self:_deviceHandle(path)
        if h then out[#out + 1] = deviceEntry(path, h, ExposedObjects._deviceAccess(h)) end
    end
    table.sort(out, function(a, b) return a.path < b.path end)
    return out
end

--- Get count of exposed objects
-- @return number Count
function ExposedObjects:count()
    local n = 0
    for _ in pairs(self._objects) do n = n + 1 end
    return n
end

--- Get capabilities for a type
-- @param objType string Type name
-- @return table Capabilities or nil
function ExposedObjects:getCapabilities(objType)
    return capabilities[objType]
end

--- The unit of an exposed power, energy, voltage or current: the option unit, else the
-- object's (VirtualNumber's unit), else the type's (W, kWh, V, A); nil for other types
-- @param handle ExposedHandle
-- @return string|nil
function ExposedObjects.unitOf(handle)
    local caps = capabilities[handle.type] or {}
    if not caps.units then return nil end
    return handle.options.unit or objectUnit(handle.object) or caps.unit
end

--- False while a virtual object holds only its default (no initial, nothing saved, never
-- set): an energy total of 0 after a restart would be a meter reset to Home Assistant
-- @param handle ExposedHandle
-- @return boolean
function ExposedObjects.hasReading(handle)
    local o = handle.object
    return type(o) ~= "table" or o._seeded ~= false
end

--- True when the handle has a brightness: a dimmer, or a light whose object can dim
-- @param handle ExposedHandle
-- @return boolean
function ExposedObjects.hasBrightness(handle)
    if handle.type == "dimmer" then return true end
    local o = handle.object
    return handle.type == "light" and type(o) == "table" and type(o.getBrightness) == "function"
end

--- Moves a cover to a position (0 = closed .. 100 = open), clamped and rounded: by its
-- setPosition (a Grenton roller: execute 10); a roller without a position opens or closes.
-- Raises an error for a value that is not a number.
-- @param obj table The cover
-- @param value number|string Position
function ExposedObjects.coverSetPosition(obj, value)
    local p = tonumber(value)
    if not p or p - p ~= 0 then error("position is not a number: " .. tostring(value), 2) end
    p = math.floor(math.max(0, math.min(100, p)) + 0.5)
    if (obj._hasPosition == false or type(obj.setPosition) ~= "function") and type(obj.open) == "function" then
        if p >= 50 then obj:open() else obj:close() end
    else
        obj:setPosition(p)
    end
end

--- True when the handle is a light whose object has a colour (RemoteRGBLight)
-- @param handle ExposedHandle
-- @return boolean
function ExposedObjects.hasColor(handle)
    local o = handle.object
    return handle.type == "light" and type(o) == "table"
        and type(o.getColor) == "function" and type(o.setColor) == "function"
end

-- A colour light's colour as JSON ('"color":{...}'), nil until the CLU reports it
local function colorField(handle)
    local o = handle.object
    local ok, r, g, b = pcall(o.getColor, o)
    if not ok or type(r) ~= "number" or type(g) ~= "number" or type(b) ~= "number"
        or r - r ~= 0 or g - g ~= 0 or b - b ~= 0 then -- NaN or infinite
        return nil
    end
    return string.format('"color":{"r":%d,"g":%d,"b":%d}', math.floor(r + 0.5), math.floor(g + 0.5), math.floor(b + 0.5))
end

local function callOpt(obj, name)
    if type(obj) ~= "table" or type(obj[name]) ~= "function" then return nil end
    local ok, v = pcall(obj[name], obj)
    if ok then return v end
    return nil
end

--- The mode of a thermostat as Home Assistant and HomeKit show it: off when stopped
-- (getState() 0), otherwise heat, or cool when getDirection() says so; without getState always on.
-- @param obj table The thermostat
-- @return string|nil off, heat or cool, nil before its state is reported
-- @return string heat or cool, its mode when on
function ExposedObjects.climateMode(obj)
    local active = callOpt(obj, "getDirection") == "cool" and "cool" or "heat"
    if type(obj) ~= "table" or type(obj.getState) ~= "function" then return active, active end
    local state = tonumber(callOpt(obj, "getState"))
    if state == nil then return nil, active end
    return state == 0 and "off" or active, active
end

--- Home Assistant's preset for a thermostat's mode (getMode): 0 set point is "none", 1 holiday
-- "away", 2 auto (schedule) "schedule", 3 heat-up "boost".
-- @param mode number|nil The mode
-- @return string|nil The preset, nil for an unknown mode
function ExposedObjects.climatePreset(mode)
    return CLIMATE_PRESETS[tonumber(mode) or -1]
end

--- The presets a climate switches to besides "none": the modes in its MODES that setMode
-- takes, and "boost" when it has heatUp and the expose option boost is not false. Nil when
-- it cannot go back to the set point (setMode(0)), so it has no presets.
-- @param handle ExposedHandle
-- @return table|nil Presets in order away, schedule, boost
function ExposedObjects.climatePresets(handle)
    local o = handle and handle.object
    if type(o) ~= "table" or type(o.getMode) ~= "function" or type(o.setMode) ~= "function"
        or type(o.MODES) ~= "table" then
        return nil
    end
    local has = {}
    for i, m in ipairs(o.MODES) do has[m] = true end
    if not has[0] then return nil end
    local list = {}
    if has[1] then list[#list + 1] = "away" end
    if has[2] then list[#list + 1] = "schedule" end
    if type(o.heatUp) == "function" and handle.options.boost ~= false then list[#list + 1] = "boost" end
    if #list == 0 then return nil end
    return list
end

-- A thermostat for HomeKit (JSON): the target's range and step, the mode, the current
-- temperature and the target, null while unknown; available false while its CLU does not answer. In set point mode (getMode() 0) the target is the set point, known right after a
-- write; in holiday or auto mode it is getTarget().
function ExposedObjects._climateJSON(handle)
    local o = handle.object
    local min, max = climateRange(handle)
    local mode, active = ExposedObjects.climateMode(o)
    local target = callOpt(o, "getTarget")
    if tonumber(callOpt(o, "getMode")) == 0 and tonumber(callOpt(o, "getSetpoint")) then
        target = callOpt(o, "getSetpoint")
    end
    local available = handle:isAvailable()
    return string.format('{"min":%s,"max":%s,"step":%s,"active":"%s","mode":%s,"current":%s,"target":%s%s}',
        JSON.encode(min), JSON.encode(max), JSON.encode(tonumber(handle.options.step) or 0.5), active,
        JSON.encode(mode), JSON.encode(available and tonumber(handle:getValue()) or nil),
        JSON.encode(tonumber(target)), available and "" or ',"available":false')
end

--- A cover's JSON fields: hasPosition and position (a Grenton roller without a position,
-- class 11, has its movement as the value), movement (getState: 0 stopped, 1 up, 2 down) and,
-- for a roller with slats, hasTilt and tilt in degrees (0 = open, 90 = closed).
-- @param handle ExposedHandle
-- @return table JSON fields ('"name":value'), empty for anything but a cover
function ExposedObjects._coverFields(handle)
    local o, fields = handle.object, {}
    if handle.type ~= "cover" or type(o) ~= "table" then return fields end
    local function num(name)
        local v = tonumber(callOpt(o, name))
        if v and v - v == 0 then return v end
    end
    if type(o.getPosition) == "function" then
        table.insert(fields, '"hasPosition":true')
        local pos = num("getPosition")
        if pos then table.insert(fields, '"position":' .. JSON.encode(pos)) end
    end
    local movement = num("getState")
    if movement then table.insert(fields, '"movement":' .. JSON.encode(movement)) end
    if o._hasTilt == true and o._hasPosition == true and type(o.setTilt) == "function" then
        table.insert(fields, '"hasTilt":true')
        local tilt = num("getTilt")
        if tilt then table.insert(fields, '"tilt":' .. JSON.encode(tilt)) end
    end
    return fields
end

--- A cover's, a thermostat's or a colour light's whole state for Matter: JSON fields as toJSON
-- gives them, available false while its CLU does not answer. A colour light's colour asked from
-- Matter while it is off (mt.color) is the one shown until it is on.
-- @param handle ExposedHandle
-- @return string|nil JSON object, nil for other types
function ExposedObjects._matterState(handle)
    local tail = handle:isAvailable() and "" or ',"available":false'
    if ExposedObjects.hasColor(handle) then
        local v = tail == "" and tonumber(handle:_cachedValue()) or nil
        local c = handle._mtColor
        local color = c and string.format('"color":{"r":%d,"g":%d,"b":%d}', c[1], c[2], c[3]) or colorField(handle)
        return '{"value":' .. JSON.encode(v) .. (color and "," .. color or "") .. tail .. "}"
    end
    if handle.type == "cover" then
        local fields = ExposedObjects._coverFields(handle)
        if tail ~= "" then table.insert(fields, '"available":false') end
        return "{" .. table.concat(fields, ",") .. "}"
    end
    if handle.type == "climate" then
        return '{"climate":' .. ExposedObjects._climateJSON(handle) .. tail .. "}"
    end
end

--- Capabilities of one exposed object (the type's, with brightness from the object)
-- @param handle ExposedHandle
-- @return table Capabilities (a copy)
function ExposedObjects:getHandleCapabilities(handle)
    local caps = {}
    for k, v in pairs(capabilities[handle.type] or {}) do caps[k] = v end
    if ExposedObjects.hasBrightness(handle) then
        caps.brightness = true
    end
    return caps
end

--- Convert exposed objects to JSON for HomeKit/MQTT
-- @param filter table Optional filter: { mqtt = true/false, homekit = true/false }
-- @return string JSON array
function ExposedObjects:toJSON(filter)
    filter = filter or {}
    local results = {}

    for path, handle in pairs(self._objects) do
        local include = true

        -- Apply filters
        if filter.mqtt ~= nil and handle.options.mqtt ~= filter.mqtt then
            include = false
        end
        if filter.homekit ~= nil and handle.options.homekit ~= filter.homekit then
            include = false
        end
        if filter.homekit == true and noHomekit(handle.object) then include = false end

        if include then
            local value = handle:getValue()
            if type(value) ~= "string" and type(value) ~= "boolean" and type(value) ~= "number" then
                value = nil
            end

            local caps = self:getHandleCapabilities(handle)
            -- caps stays a JSON object even when empty (Go decodes it into a struct)
            local capsList = {}
            for _, k in ipairs({ "binary", "brightness", "position", "execute", "stateless" }) do
                if caps[k] then table.insert(capsList, JSON._encodeString(k) .. ":true") end
            end

            -- JSON.encode escapes strings and turns NaN/inf into null, so one
            -- odd name or reading cannot break the whole list
            local fields = {
                '"path":' .. JSON._encodeString(path),
                '"type":' .. JSON._encodeString(tostring(handle.type)),
                '"name":' .. JSON._encodeString(tostring(handle.options.name or path)),
                '"value":' .. JSON.encode(value),
                '"readonly":' .. (handle.options.readonly and "true" or "false"),
                '"caps":{' .. table.concat(capsList, ",") .. '}',
            }
            if not handle:isAvailable() then
                -- HomeKit: its CLU does not answer, the value is not known now
                table.insert(fields, '"available":false')
            end
            if handle.object and handle.object._satel then
                table.insert(fields, '"satel":true')
            end
            local pin, confirm = ExposedObjects._guards(handle)
            if pin or confirm then
                -- HomeKit and Matter: read-only, neither can ask for the PIN or a confirmation
                table.insert(fields, '"guarded":true')
            end
            -- HomeKit: brightness only for objects that have it (a DOUT
            -- exposed as "light" is on/off); covers report their position
            local o = handle.object
            if type(o) == "table" and type(o.getBrightness) == "function" then
                table.insert(fields, '"dimmable":true')
            end
            if ExposedObjects.hasColor(handle) then
                -- HomeKit: Hue and Saturation; the colour is unknown until the CLU reports it
                table.insert(fields, '"hasColor":true')
                local color = colorField(handle)
                if color then table.insert(fields, color) end
            end
            for _, f in ipairs(ExposedObjects._coverFields(handle)) do table.insert(fields, f) end
            if handle.type == "click" then
                -- HomeKit: the valid values of its ProgrammableSwitchEvent
                local kinds = {}
                for i, k in ipairs(ExposedObjects.clickKinds(handle)) do kinds[i] = JSON._encodeString(k) end
                table.insert(fields, '"kinds":[' .. table.concat(kinds, ",") .. ']')
            end
            if handle.type == "climate" and type(o) == "table" and type(o.getTarget) == "function"
                and type(o.setSetpoint) == "function" then
                -- HomeKit: a Thermostat; another object exposed as climate has no accessory
                table.insert(fields, '"climate":' .. ExposedObjects._climateJSON(handle))
            end
            for _, k in ipairs({ "area", "group", "description" }) do
                if handle.options[k] then
                    table.insert(fields, JSON._encodeString(k) .. ":" .. JSON._encodeString(tostring(handle.options[k])))
                end
            end
            if handle.options.tags and #handle.options.tags > 0 then
                local tagParts = {}
                for _, t in ipairs(handle.options.tags) do
                    table.insert(tagParts, JSON._encodeString(tostring(t)))
                end
                table.insert(fields, '"tags":[' .. table.concat(tagParts, ",") .. ']')
            end
            table.insert(results, "{" .. table.concat(fields, ",") .. "}")
        end
    end

    return "[" .. table.concat(results, ",") .. "]"
end

--- Lightweight list for the access control panel.
--- Merges _registry and ExposedObjects without calling getValue() (avoids
--- slow network I/O on RemoteObjects).  Returns a JSON array string.
--- Source: "registry" for _registry objects, "module" for user modules,
--- "plugin" for plugin-exposed.
-- @return string JSON array of {path, type, name, cluId, source}
function ExposedObjects:accessList()
    local r = {}
    local seen = {}

    -- 1. _registry objects (skip plugin instances — not controllable devices)
    if _registry then
        for path, obj in pairs(_registry) do
            if type(path) == "string" and type(obj) == "table"
               and not obj._isPlugin then
                seen[path] = true
                local cid, oid = path:match("^([^.]+)%.(.+)$")
                -- a plugin's object put here by expose() has no _type or _name: expose() gave them
                local handle = self._objects[path]
                local exposedName = handle and handle.options and handle.options.name
                r[#r+1] = '{"path":' .. JSON._encodeString(path)
                    .. ',"type":' .. JSON._encodeString(tostring(obj._type or (handle and handle.type) or "unknown"))
                    .. ',"name":' .. JSON._encodeString(tostring(obj._name or exposedName or oid or ""))
                    .. ',"cluId":' .. JSON._encodeString(cid or "")
                    .. ',"source":"registry"}'
            end
        end
    end

    -- 2. ExposedObjects not already in _registry
    for path, handle in pairs(self._objects) do
        if not seen[path] then
            local src = "module"
            if path:find("^[%w%-]+:") then
                local prefix = path:match("^([%w%-]+):")
                if prefix ~= "scene" and prefix ~= "vclu" then
                    src = "plugin"
                end
            end
            r[#r+1] = '{"path":' .. JSON._encodeString(path)
                .. ',"type":' .. JSON._encodeString(tostring(handle.type or "scene"))
                .. ',"name":' .. JSON._encodeString(tostring((handle.options and handle.options.name) or path))
                .. ',"cluId":""'
                .. ',"source":"' .. src .. '"}'
        end
    end

    table.sort(r)
    return "[" .. table.concat(r, ",") .. "]"
end

--- Set plugin context (called by PluginSandbox)
-- @param pluginId string or nil
function ExposedObjects:setPluginContext(pluginId)
    self._pluginContext = pluginId
end

--- Unexpose all objects from a specific plugin
-- @param pluginId string Plugin ID prefix
function ExposedObjects:unexposeByPlugin(pluginId)
    local prefix = pluginId .. ":"
    local toRemove = {}

    for path in pairs(self._objects) do
        if path:sub(1, #prefix) == prefix then
            table.insert(toRemove, path)
        end
    end

    for _, path in ipairs(toRemove) do
        self:_remove(path)
    end

    if Logger and #toRemove > 0 then
        Logger:getShared():info("[ExposedObjects] Unexposed %d objects from plugin %s", #toRemove, pluginId)
    end
end

-- ==========================================================================
-- Auto-expose registry objects
-- ==========================================================================

-- The type exposeRegistry() would give an object (nil: none)
local function registryType(obj)
    if type(obj._getExposeType) == "function" then return obj:_getExposeType() end
    return TypeMap.getExposeType(obj._type or "switch", "switch")
end

-- grenton.exposeThermostats in .vclu.json (the Grenton page): exposeRegistry() takes CLU thermostats
local goExposeThermostats = __go_expose_thermostats

-- Exposed by expose() only, never by exposeRegistry(): a type (climate) or an object that
-- says so (_explicitOnly: a GATE Alarm's zone or section, which arms and disarms). A CLU's
-- thermostat (_exposeWhenOn) is taken when the owner switched that on; a virtual one never is.
local function explicitOnly(obj)
    if obj._exposeWhenOn == true and type(goExposeThermostats) == "function" and goExposeThermostats() == true then
        return false
    end
    return obj._explicitOnly == true or (capabilities[registryType(obj)] or {}).explicitOnly == true
end

-- exposeRegistry() gives these sensors a filter: a reading flipping by one step is no change
local REGISTRY_FILTERS = {
    temperature = { delta = 0.2, heartbeat = 600 },
    humidity = { delta = 1, heartbeat = 600 },
    illuminance = { delta = 5, heartbeat = 600 },
    supply_voltage = { delta = 0.5, heartbeat = 600 }, -- a module's supply voltage, by 0.1 V
}

-- The filter's kind: AnalogIN is also an ANA input, unfiltered so its onChange sees each change
local function filterKind(obj)
    local t = registryType(obj)
    if t ~= "voltage" then return t end
    if obj._type == "AnalogIN" and tostring(obj._objId or ""):match("^POW%d+$") then return "supply_voltage" end
    return nil
end

ExposedObjects._defaults = {} -- registry path -> options from ExposedObjects:defaults()
local DEFAULT_KEYS = { filter = true, name = true, area = true }

--- The filter, name or area exposeRegistry() gives the registry object at path: a module sets
-- them before the object is exposed (filter = false: no default filter); after that they change it at once.
-- @api public
-- @param path string Registry path, e.g. "CLU220000592.PAN9127"
-- @param opts table { filter, name, area }
-- @usage ExposedObjects:defaults("CLU220000592.PAN9127", { filter = { delta = 20, heartbeat = 900 } })
function ExposedObjects:defaults(path, opts)
    if type(path) ~= "string" or type(opts) ~= "table" then
        error("ExposedObjects:defaults(path, opts) - path must be a string and opts a table", 2)
    end
    for k in pairs(opts) do
        if not DEFAULT_KEYS[k] then
            error("ExposedObjects:defaults() - unknown option '" .. tostring(k) .. "' (filter, name, area); "
                .. "use expose() or the panel's access for others", 2)
        end
    end
    local obj = _registry and _registry[path]
    if type(obj) ~= "table" then
        error("ExposedObjects:defaults() - no object at '" .. path .. "' in the registry", 2)
    end
    local objType = registryType(obj)
    if obj._isPlugin or objType == nil or explicitOnly(obj) then
        error("ExposedObjects:defaults() - exposeRegistry() does not expose '" .. path .. "'; use expose()", 2)
    end
    checkOptions(objType, opts)
    -- the handle first: one exposed by hand under another type can refuse the filter
    local h = self:_handleOf(obj)
    if h then h:update(opts) end
    -- kept also after start: accessChanged() may expose it again
    local merged = self._defaults[path] or {}
    for k, v in pairs(opts) do merged[k] = v end
    self._defaults[path] = merged
end

-- The body of exposeRegistry()
function ExposedObjects:_exposeRegistry(options, newOnly)
    if not _registry then
        if Logger then
            Logger:getShared():warn("[ExposedObjects] _registry not available")
        end
        return 0
    end

    options = options or {}
    -- kept for LuaAPI.syncProfiles: an access change exposes what it opens at once
    self._registryOptions = options
    local count = 0
    local skipped = 0
    for path, obj in pairs(_registry) do
        -- Skip plugins (they manage their own exposure)
        if obj._isPlugin then
            -- noop
        elseif registryType(obj) == nil then
            -- nothing to expose it as: no switch fallback
        elseif explicitOnly(obj) then
            -- a thermostat, a GATE Alarm's zone or section: exposed by expose() only
        elseif self._hidden[obj] then
            -- a module exposed it with hidden = true
            skipped = skipped + 1
        elseif self._dropped[obj] then
            -- a module unexposed it after load
        elseif self:_handleOf(obj) and newOnly then
            -- an access change (accessChanged) makes new handles only
        elseif self:_handleOf(obj) then
            -- a module exposed it already (maybe under its own path): its options stay, but
            -- the panel's access set on the registry path still takes it off an integration
            local mqttHidden = AccessControl and AccessControl.isHidden("mqtt", path)
            local homekitHidden = AccessControl and AccessControl.isHidden("homekit", path)
            if mqttHidden or homekitHidden then
                local off = {}
                if mqttHidden then off.mqtt = false end
                if homekitHidden then off.homekit = false end
                self:_handleOf(obj):update(off)
            end
        elseif not self._objects[path] then
            -- Check AccessControl for per-integration visibility
            local mqttHidden = AccessControl and AccessControl.isHidden("mqtt", path)
            local homekitHidden = AccessControl and AccessControl.isHidden("homekit", path)

            if mqttHidden and homekitHidden and panelCloud(path) == 'hidden' then
                -- Hidden from every integration — skip entirely
                skipped = skipped + 1
            else
                -- NOTE: readonly is deliberately NOT snapshotted into objOptions here.
                --
                -- This used to read:
                --     if mqttReadonly and homekitReadonly then objOptions.readonly = true end
                -- which was wrong three times over:
                --   * AND, not per-integration — an object set readonly for MQTT only
                --     (the common case) never got the flag at all;
                --   * it ran only for objects not already exposed, so anything exposed
                --     explicitly from user code was skipped entirely;
                --   * it was a snapshot taken at expose time, so changing the level in
                --     the UI afterwards changed nothing until a reload.
                --
                -- Access is now resolved LIVE, per integration, at each point where a
                -- write can happen (HA command handler, HomeKit, MCP). A snapshot here
                -- could only go stale and give a false sense of protection.
                local objOptions = {}
                for k, v in pairs(options) do objOptions[k] = v end
                local f = REGISTRY_FILTERS[filterKind(obj)]
                if objOptions.filter == nil and f then
                    objOptions.filter = { delta = f.delta, heartbeat = f.heartbeat }
                end
                for k, v in pairs(self._defaults[path] or {}) do objOptions[k] = v end
                objOptions.path = path
                objOptions.name = objOptions.name or obj._name or path
                if mqttHidden then objOptions.mqtt = false end
                if homekitHidden then objOptions.homekit = false end

                -- If object has :expose() method, use it (RemoteObject)
                if type(obj.expose) == "function" then
                    local ok, err = pcall(function()
                        obj:expose(objOptions)
                    end)
                    if ok then
                        count = count + 1
                    elseif Logger then
                        Logger:getShared():warn("[ExposedObjects] Failed to expose %s: %s", path, tostring(err))
                    end
                else
                    -- Plain table — determine type and expose
                    local objType = obj._type or "switch"
                    local exposeType = TypeMap.getExposeType(objType, "switch")

                    local ok, err = pcall(function()
                        self:expose(obj, exposeType, objOptions)
                    end)
                    if ok then
                        count = count + 1
                    elseif Logger then
                        Logger:getShared():warn("[ExposedObjects] Failed to expose %s: %s", path, tostring(err))
                    end
                end
                -- exposed only because the cloud is open for it: bots and API clients do not
                -- see it, and accessChanged takes it back when the cloud closes
                local h = self:_handleOf(obj)
                if h then h._cloudOnly = (mqttHidden and homekitHidden) or nil end
            end
        end
    end

    if Logger then
        local msg = string.format("[ExposedObjects] Auto-exposed %d objects from registry", count)
        if skipped > 0 then
            msg = msg .. string.format(" (%d hidden)", skipped)
        end
        Logger:getShared():info(msg)
    end
    -- a plugin's link follows a home object replaced at its path
    if PluginBindings then PluginBindings:refresh() end

    return count
end

--- Auto-expose all objects from _registry, respecting AccessControl.
-- Objects already exposed via manual expose() are skipped (user overrides win).
-- AccessControl determines per-integration visibility for remaining objects:
--   "hidden" from both mqtt+homekit → skipped entirely
--   "hidden" from one → that integration disabled (mqtt=false or homekit=false)
--   "readonly" → exposed as readonly
-- Temperature, humidity and illuminance sensors get REGISTRY_FILTERS; ExposedObjects:defaults()
-- sets an object's own options.
-- @param options table Optional default options for all objects
-- @param newOnly boolean Only expose objects without a handle (accessChanged)
-- @return number Count of newly exposed objects
function ExposedObjects:exposeRegistry(options, newOnly)
    local was = self._inRegistry
    self._inRegistry = true -- no module line for what it exposes, even when it fails half-way
    local ok, res = pcall(self._exposeRegistry, self, options, newOnly)
    self._inRegistry = was
    if not ok then error(res, 0) end
    return res
end

--- Objects imported from Object Manager that nothing exposes (a thermostat, or all when
-- exposeRegistry() is not called), by path. Left out: those a module hid or unexposed and
-- those the panel's access closes for every integration.
-- @return table Array of { path, class, type, name }; type nil: nothing to expose it as
function ExposedObjects:notExposed()
    local result = {}
    for path, obj in pairs(_registry or {}) do
        if type(path) == "string" and type(obj) == "table" and not obj._isPlugin
            and obj._clu ~= nil and obj._objId ~= nil
            and not self:_handleOf(obj) and not self._hidden[obj] and not self._dropped[obj] then
            local objType = registryType(obj)
            local closed = objType ~= nil and not explicitOnly(obj) and AccessControl ~= nil
                and AccessControl.isHidden("mqtt", path) and AccessControl.isHidden("homekit", path)
                and panelCloud(path) == 'hidden'
            if not closed then
                table.insert(result, { path = path, class = obj._type, type = objType, name = obj._name })
            end
        end
    end
    table.sort(result, function(a, b) return a.path < b.path end)
    return result
end

-- A device's level on a house integration (homekit, mqtt): its options and the Access page
local function integrationLevel(h, integration)
    local o = h.options or {}
    if o[integration] == false or (integration == 'homekit' and noHomekit(h.object)) then return 'hidden' end
    local level = AccessControl and AccessControl.get(integration, h.path) or 'full'
    if level ~= 'full' and level ~= 'readonly' then return 'hidden' end
    if o.readonly then return 'readonly' end
    return level
end

--- What the house knows about each device for "what each person sees" (pkg/web/sees.go applies
-- the person's roles): every exposed device, and the Object Manager's objects the Access page
-- closes on every column. Never the PIN.
-- @param integrationsJSON string JSON array of the house integrations to give levels for
-- @return string JSON array
function ExposedObjects:_seesFacts(integrationsJSON)
    local ok, integrations = pcall(JSON.decode, integrationsJSON or '[]')
    if not ok or type(integrations) ~= 'table' then integrations = {} end
    local out = {}
    for path, h in pairs(self._objects) do
        if h._exposed and not h._hidden then
            local o, obj = h.options or {}, h.object
            local pin, confirm = ExposedObjects._guards(h)
            local remote = 'page'
            if h._remote == false then remote = 'off' elseif h._remote then remote = 'lua' end
            local omName = type(obj) == 'table' and plainString(obj._name) or nil
            local e = { path = tostring(path), type = tostring(h.type), name = plainString(o.name) or omName,
                omName = omName, area = plainString(o.area),
                registry = (_registry ~= nil and _registry[path] == obj and not h._addedToRegistry),
                remote = remote, offered = self:_remoteHandle(path) ~= nil,
                pinMissing = (h._remote and h._remote.pin and not h._pin) and true or false,
                cloud = panelCloud(path), cloudNamed = AccessControl ~= nil and AccessControl.named('cloud', path),
                access = ExposedObjects._remoteAccess(h), pin = pin, confirm = confirm,
                automations = h._automations, levels = {}, from = h._from }
            -- only what the cloud reads too: no reads of devices it never gets
            if e.offered and Cloud and Cloud._readable then e.readable = Cloud._readable(path, h) end
            local roles = ExposedObjects._remoteRoles(h)
            if #roles > 0 then
                e.roles = {}
                for i = 1, #roles do e.roles[i] = roles[i] end
            end
            for i = 1, #integrations do e.levels[integrations[i]] = integrationLevel(h, integrations[i]) end
            if next(e.levels) == nil then e.levels = nil end -- {} would encode as []
            out[#out + 1] = e
        end
    end
    -- objects notExposed() leaves out as closed by the page
    for path, obj in pairs(_registry or {}) do
        if type(path) == "string" and type(obj) == "table" and not obj._isPlugin
            and obj._clu ~= nil and obj._objId ~= nil
            and not self:_handleOf(obj) and not self._hidden[obj] and not self._dropped[obj] then
            local objType = registryType(obj)
            if objType ~= nil and not explicitOnly(obj) and AccessControl ~= nil
                and AccessControl.isHidden("mqtt", path) and AccessControl.isHidden("homekit", path)
                and panelCloud(path) == 'hidden' then
                out[#out + 1] = { path = path, type = tostring(objType), name = plainString(obj._name),
                    omName = plainString(obj._name), registry = true, remote = 'page', closed = true,
                    cloud = 'hidden' }
            end
        end
    end
    table.sort(out, function(a, b) return a.path < b.path end)
    -- one entry at a time, joined in chunks: thousands at once overflow gopher-lua's registry
    for i = 1, #out do out[i] = JSON.encode(out[i]) end
    local chunks = {}
    for i = 1, #out, 200 do chunks[#chunks + 1] = table.concat(out, ',', i, math.min(i + 199, #out)) end
    return '[' .. table.concat(chunks, ',') .. ']'
end

-- ==========================================================================
-- State history (kept by the Go history store)
-- ==========================================================================

--- Get recent state changes, newest first. Compatible wrapper over the Go
-- history store; entries keep the old `new` and `time` (seconds) aliases.
-- @param path string|nil Filter by device path (nil = all)
-- @param limit number Max entries to return (default 50, max 500)
-- @return string JSON array
function ExposedObjects.getHistory(path, limit)
    limit = math.min(limit or 50, 500)
    if not __go_history_query then return "[]" end
    if path == "" then path = nil end
    local entries = __go_history_query(path, limit)
    for _, e in ipairs(entries) do
        e.new = e.value
        e.time = math.floor(e.atMs / 1000)
    end
    if #entries == 0 then return "[]" end
    return JSON.encode(entries)
end

-- ==========================================================================
-- Global functions
-- ==========================================================================

--- Global function to expose an object.
-- A custom object's onChange(cb) must return a function that removes cb: unexpose() calls it,
-- otherwise the callback stays registered and expose() logs a warning.
-- Options include pulse = ms for a switch that must only pulse, a gate or an intercom's door release:
-- expose(DOMOFON, "switch", { id = "domofon", name = "Domofon", pulse = 1000 }). "on" from Home
-- Assistant, HomeKit, the cloud app, voice, bots or API clients switches it on for that long, then it
-- goes off by itself (a Grenton DOUT is timed on the CLU); "off" does nothing, and through the cloud
-- "open" and "close" pulse too. A pulse asked while one runs is ignored. Lua calling the object
-- itself (DOMOFON:switchOn()) is not limited.
-- @api public
-- @param obj table Object to expose
-- @param objType string Type (switch, light, sensor, etc.)
-- @param options table Optional settings
-- @return ExposedHandle
function expose(obj, objType, options)
    return ExposedObjects:expose(obj, objType, options)
end

--- Global function to auto-expose all registry objects
-- Call this after om.lua is loaded to expose all objects to MQTT/HomeKit.
-- Objects can then be modified via their handles. Sensors get a filter: temperature
-- { delta = 0.2, heartbeat = 600 }, humidity { delta = 1, ... }, illuminance { delta = 5, ... },
-- a module's supply voltage (V) { delta = 0.5, ... }, an analog input none;
-- ExposedObjects:defaults(path, opts) sets one object's options, filter = false for none.
-- @api public
-- @param options table Optional default options
-- @return number Count of exposed objects
function exposeRegistry(options)
    return ExposedObjects:exposeRegistry(options)
end

return ExposedObjects
