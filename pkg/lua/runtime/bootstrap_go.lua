--
-- Virtual CLU - Lua Runtime Bootstrap for Go
-- Loads all necessary modules for CLU emulation (without JavaScript dependencies)
--

-- Set up package path for our modules
local runtime_path = _VCLU_RUNTIME_PATH or "./pkg/lua/runtime"
package.path = runtime_path .. "/?.lua;" ..
               runtime_path .. "/utils/?.lua;" ..
               runtime_path .. "/core/?.lua;" ..
               runtime_path .. "/grenton/?.lua;" ..
               runtime_path .. "/grenton/modules/?.lua;" ..
               runtime_path .. "/grenton/factories/?.lua;" ..
               runtime_path .. "/grenton/protocol/?.lua;" ..
               runtime_path .. "/integrations/http/?.lua;" ..
               runtime_path .. "/integrations/mqtt/?.lua;" ..
               runtime_path .. "/integrations/modbus/?.lua;" ..
               runtime_path .. "/integrations/gpio/?.lua;" ..
               runtime_path .. "/integrations/satel/?.lua;" ..
               runtime_path .. "/integrations/matter/?.lua;" ..
               runtime_path .. "/integrations/mcp/?.lua;" ..
               runtime_path .. "/integrations/homeassistant/?.lua;" ..
               runtime_path .. "/objects/?.lua;" ..
               package.path

-- LAYER 1: Utils (no dependencies)
Logger = require("LoggerGo")
EventBus = require("EventBusGo")
StateBus = require("StateBus")
StateChange = require("StateChange")
StateContext = require("StateContext")
Persist = require("Persist")
JSON = require("JSON")
ModuleData = require("ModuleData")
Module = require("Module")

-- LAYER 2: OM Modules (CLU, Timer, I/O, etc.)
GenericButton = require("GenericButton")
CLU = require("CLU")
CLU_REMOTE = require("CLU_REMOTE")
Timer = require("Timer")
DIN = require("DIN")
DOUT = require("DOUT")
ANALOG_IN = require("ANALOG_IN")
ANALOG_OUT = require("ANALOG_OUT")
UNDEFINED = require("UNDEFINED")

-- LAYER 3: Exposed Objects API
ExposedObjects = require("ExposedObjects")

-- LAYER 4: Access Control (unified)
AccessControl = require("AccessControl")

-- LAYER 5: Integrations (HTTP, MQTT, HA)
HTTPRequest = require("HTTPRequest")
HTTP = require("HttpClient")
HTTPServer = require("HTTPServer")
HTTPListener = require("HTTPListener")
MQTT = require("MqttClient")
Modbus = require("Modbus")
MqttAccess = require("MqttAccess")
HACommands = require("Commands")
HAStatePublisher = require("StatePublisher")
HAIntegration = require("Discovery")

-- LAYER 5b: MCP (Model Context Protocol)
MCP = require("MCP")
Automations = require("Automations")

-- LAYER 5c: GPIO
gpio = require("GPIO")
GPIO_DOUT = require("GPIO_DOUT")
GPIO_DIN = require("GPIO_DIN")

-- Start GPIO change polling (50ms interval)
if __go_gpio_poll then
    EventBus:getShared():setInterval(function()
        gpio.pollChanges()
    end, 50)
end

-- LAYER 6: Protocol (Remote subscriptions)
RemoteSubscription = require("RemoteSubscription")
RemoteFeatures = require("RemoteFeatures")

-- LAYER 7: Core (LuaAPI for Go handlers)
LuaAPI = require("LuaAPI")
PluginSandbox = require("PluginSandbox")
Plugin = require("PluginAPI")

-- LAYER 7b: Dashboards (Draw first: section:scene builds with it)
Draw = require("Draw")
-- A Lua error for a tile (core/Dashboard.lua): what happened first, then the module's file from
-- modules/ and the line ("/opt/vclu/data/clu/modules/x.lua:42: boom" -> "boom (modules/x.lua:42)").
-- Here and not in Dashboard.lua: its chunk is at gopher-lua's register limit.
function __dash_error_text(e)
    local s = tostring(e)
    local file, line, msg = s:match("^(.-%.lua):(%d+): (.*)$")
    if not file then return s end
    return msg .. " (" .. (file:match("(modules/.*)$") or file:match("([^/]+)$")) .. ":" .. line .. ")"
end
Dashboard = require("Dashboard")
Calendar = require("Calendar")

-- LAYER 7c: Metrics
Metrics = require("Metrics")

-- LAYER 7d: Camera snapshot proxy
Camera = require("Camera")

-- LAYER 7e: vclu cloud (notifications to the members' phones)
Cloud = require("Cloud")
-- one notification API (push, and channels from plugins); Cloud.notify goes through it
Notify = require("Notify")

-- LAYER 7e2: the Matter bridge (pkg/matter)
Matter = require("Matter")

-- LAYER 7f: the panel's notifications, for handlers that pass them on
Notifications = require("Notifications")

-- LAYER 7g: expose():maxOn, outputs switched off after a set time on
OutputGuard = require("OutputGuard")

-- LAYER 8: Factories (OM compatibility)
OBJECT = require("ObjectFactory")
GATE = require("GateFactory")

-- LAYER 9: Objects (RemoteObject hierarchy)
require("objects.init")

-- LAYER 10: Core (Registry, RemoteGroup)
require("RemoteGroup")
require("Registry")

-- LAYER 10b: Satel Integra (objects need Virtual*, setup needs Registry)
Satel = require("Satel")
SatelZone = require("SatelZone")
SatelOutput = require("SatelOutput")
SatelPartition = require("SatelPartition")
SatelThermometer = require("SatelThermometer")
MatterDevices = require("MatterDevices")
SandboxObjects = require("SandboxObjects")

-- Create Satel objects + start event polling (100ms). On first init the
-- manager is injected later (SetSatelManager starts this); this guard covers
-- Reinitialize, where __go_satel_* functions are already registered.
if __go_satel_poll_event then
    Satel.setup()
    EventBus:getShared():setInterval(function()
        Satel.pollEvents()
    end, 100)
end

-- Matter devices paired by vclu (pkg/matter/controller): as Satel, set up here on a reload,
-- by SetMatterController on the first load
if __go_matterctl_poll then
    MatterDevices.setup()
    EventBus:getShared():setInterval(function()
        MatterDevices.pollEvents()
    end, 100)
end

-- LAYER 11: Helpers (requires RemoteObject, RemoteGroup)
require("Helpers")

-- LAYER 11a: bind(a, b) keeps two objects in step (needs VirtualObject, EventBus)
Bind = require("Bind")
-- links from plugins' wizards, kept with bind (needs Bind, PluginSandbox, ExposedObjects)
PluginBindings = require("PluginBindings")

-- LAYER 11b: myGrenton interface widgets on dashboards (needs Dashboard, RemoteObject, Registry)
Wire = require("Wire")

-- Load system
SYSTEM = require("System")
system = SYSTEM:getShared()

-- Global checkAlive function (used by Object Manager)
function checkAlive()
    return "true"
end

-- ============================================
-- HomeKit Integration Hook
-- ============================================
-- A value as HomeKit takes it: a number, true/false as 1/0, nil when unknown (never 0)
local function homekitValue(value)
    if type(value) == "boolean" then return value and 1 or 0 end
    return tonumber(value)
end

-- Listen for state changes and notify Go HomeKit server
StateBus:getShared():on("state_changed", function(data)
    -- Only call if Go handler is registered; the value of a click's source is no click
    if __go_homekit_notify and data.type ~= "click" then
        -- a local write to an object whose CLU does not answer keeps it unknown
        local h = ExposedObjects:get(data.path)
        local value = homekitValue(data.value)
        if h and not h:isAvailable() then value = nil end
        __go_homekit_notify(data.path, value, data.type or "")
    end
end)

-- A CLU that stops answering makes its objects unknown to HomeKit; back, they show their value
StateBus:getShared():on("availability_changed", function(data)
    if not __go_homekit_notify then return end
    for path, h in pairs(ExposedObjects:list()) do
        if h:_linkId() == data.clu and h.type ~= "click" and h.options.homekit ~= false then
            local value
            if data.available then value = homekitValue(h:_cachedValue()) end
            __go_homekit_notify(path, value, h.type)
        end
    end
end)

-- Sandboxed automations (pkg/automation) see changes of exposed devices
StateBus:getShared():on("state_changed", function(data)
    if __go_automation_state and data.path then
        __go_automation_state(data.path, data.value)
    end
end)

-- A colour change without a value change (OnColorChange) reaches HomeKit too
StateBus:getShared():on("object_exposed", function(data)
    local h = ExposedObjects:get(data.path)
    local o = h and h.object
    if not h or not ExposedObjects.hasColor(h) or o._hkColorHook or type(o.onEvent) ~= "function" then
        return
    end
    o._hkColorHook = true
    o:onEvent("OnColorChange", function()
        local path = StateChange.pathOf(o)
        local cur = path and ExposedObjects:get(path)
        if __go_homekit_notify and cur and cur.options.homekit ~= false then
            __go_homekit_notify(path, homekitValue(cur:getValue()), cur.type)
        end
    end)
end)

-- A thermostat's target or mode alone (schedule, holiday) reaches HomeKit too
StateBus:getShared():on("object_exposed", function(data)
    local h = ExposedObjects:get(data.path)
    local o = h and h.object
    if not h or h.type ~= "climate" or type(o) ~= "table" or o._hkClimateHook or type(o.onEvent) ~= "function" then
        return
    end
    o._hkClimateHook = true
    for _, event in ipairs(o.CHANGE_EVENTS or {}) do
        o:onEvent(event, function()
            local path = StateChange.pathOf(o)
            local cur = path and ExposedObjects:get(path)
            if __go_homekit_notify and cur and cur.type == "climate" and cur.options.homekit ~= false then
                __go_homekit_notify(path, homekitValue(cur:getValue()), cur.type)
            end
        end)
    end
end)

-- A click reaches HomeKit as its ProgrammableSwitchEvent: 0 single, 1 double, 2 long
StateBus:getShared():on("clicked", function(data)
    local h = ExposedObjects:get(data.path)
    if not __go_homekit_notify or not h or h.options.homekit == false then return end
    for i, kind in ipairs(require("TypeMap").clickKinds) do
        if kind == data.kind then __go_homekit_notify(data.path, i - 1, "click") end
    end
end)

-- ============================================
-- Matter Integration Hook
-- ============================================
-- A cover, a thermostat or a colour light goes to Matter whole (position, slats and movement;
-- temperature, target and mode; brightness and colour), as JSON fields of ExposedObjects:toJSON
local function matterState(path)
    local h = ExposedObjects:get(path)
    local st = __go_matter_state and h and ExposedObjects._matterState(h)
    if st then __go_matter_state(path, st) end
    return st ~= nil
end

-- State changes and clicks reach the Matter bridge (pkg/matter), queued there. nil is unknown
-- (no reading, or its CLU does not answer): the device shows no response, not off or 0 °C.
StateBus:getShared():on("state_changed", function(data)
    local h = data.path and ExposedObjects:get(data.path)
    -- a level or a colour asked while off waits for mt.on only until the light is on some other way
    local on = h and homekitValue(data.value)
    if on and on > 0 then h._mtLevel, h._mtColor = nil, nil end
    if data.path and matterState(data.path) then return end
    if __go_matter_notify and data.type ~= "click" then
        local value = homekitValue(data.value)
        if value == nil and data.value ~= nil then return end -- a text: no Matter value
        if value ~= value or (h and not h:isAvailable()) then value = nil end
        __go_matter_notify(data.path, value, data.type or "")
    end
end)

-- A CLU that stops answering makes its objects unreachable in Matter; back, they show their state
StateBus:getShared():on("availability_changed", function(data)
    if not __go_matter_notify then return end
    for path, h in pairs(ExposedObjects:list()) do
        if h:_linkId() == data.clu and h.type ~= "click" and not matterState(path) then
            local value
            if data.available then value = homekitValue(h:_cachedValue()) end
            __go_matter_notify(path, value, h.type)
        end
    end
end)

-- A roller's movement and slats, a thermostat's target and mode, a light's colour change
-- without a value change
StateBus:getShared():on("object_exposed", function(data)
    local h = ExposedObjects:get(data.path)
    local o = h and h.object
    local color = h and ExposedObjects.hasColor(h)
    if not h or (h.type ~= "cover" and h.type ~= "climate" and not color) or type(o) ~= "table" or o._mtHook
        or type(o.onEvent) ~= "function" then
        return
    end
    o._mtHook = true
    for _, event in ipairs(color and { "OnColorChange" } or o.CHANGE_EVENTS or {}) do
        o:onEvent(event, function()
            local path = StateChange.pathOf(o)
            if path then matterState(path) end
        end)
    end
end)

-- A click: 0 single, 1 double, 2 long, as for HomeKit
StateBus:getShared():on("clicked", function(data)
    if not __go_matter_notify or not ExposedObjects:get(data.path) then return end
    for i, kind in ipairs(require("TypeMap").clickKinds) do
        if kind == data.kind then __go_matter_notify(data.path, i - 1, "click") end
    end
end)

-- ============================================
-- Client Push Notification Hook
-- ============================================
-- Signal Go to send immediate clientReport when any state changes
StateBus:getShared():on("state_changed", function(data)
    if __go_client_push_notify then
        __go_client_push_notify()
    end
end)

return {
    SYSTEM = SYSTEM,
    system = system,
    CLU = CLU,
    GATE = GATE,
    OBJECT = OBJECT,
    Plugin = Plugin,
    PluginSandbox = PluginSandbox,
    HTTPServer = HTTPServer,
    HTTPListener = HTTPListener
}