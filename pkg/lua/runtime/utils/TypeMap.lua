--- Type mapping utilities for vCLU
-- Central module for mapping between Grenton types, expose types, and Home Assistant components.
-- @module TypeMap

local TypeMap = {}

-- Grenton hardware type to abstract expose type mapping
TypeMap.grentonToExpose = {
    -- Switches
    DOUT = "switch",
    RemoteSwitch = "switch",
    -- Lights
    DIMMER = "dimmer",
    LEDRGB = "light",
    LED_CHANNEL = "dimmer",
    RemoteLight = "light",
    RemoteDimmer = "dimmer",
    -- Covers
    ROLLER = "cover",
    ROLLER_SH = "cover",
    RemoteCover = "cover",
    -- Sensors
    DIN = "sensor",
    RemoteSensor = "sensor",
    -- GPIO
    GPIO_DOUT = "switch",
    GPIO_DIN = "binary_sensor",
    -- Analog: an input's value (and a module's supply voltage) is in V, by OM's definition
    AnalogIN = "voltage",
    AnalogOUT = "number",
    -- Text
    TEXT = "text",
    -- A button's presses (VirtualClick)
    CLICK = "click",
    -- Temperature
    ONE_WIRE = "temperature",
    PANELSENSTEMP = "temperature",
    RemoteThermometer = "temperature",
    -- Humidity
    HUMIDITY_SENSOR = "humidity",
    -- Light / illuminance
    PANELSENSLIGHT = "illuminance",
    LIGHT_SENSOR_LUX = "illuminance",
    -- Thermostats (feature 0 is the sensor binding, never a switch)
    THERMOSTAT = "climate",
    -- A CLU's PresenceSensor, read only
    PRESENCE_SENSOR = "occupancy",
    -- A GATE Alarm's objects (RemoteGateAlarm.lua): inputs and devices as a DIN, outputs as
    -- a DOUT; a zone or section is a switch only by expose() (_explicitOnly), the
    -- connections have no expose type (their _getExposeType)
    GATE_SATEL_INPUT = "sensor",
    GATE_JABLOTRON_DEVICE = "sensor",
    GATE_SATEL_OUTPUT = "switch",
    GATE_JABLOTRON_OUTPUT = "switch",
    GATE_SATEL_ZONE = "switch",
    GATE_JABLOTRON_SECTION = "switch",
    -- A GATE MODBUS's objects (RemoteGateModbus.lua): a register read only as a read-only
    -- number (an HA sensor), a bit or input as a DIN; switches and numbers by expose() only
    GATE_MODBUS_SENSOR = "number",
    GATE_MODBUS_BINARY_SENSOR = "sensor",
    GATE_MODBUS_SWITCH = "switch",
    GATE_MODBUS_NUMBER = "number",
}

-- Expose type to Home Assistant component mapping
TypeMap.exposeToHA = {
    -- Basic types
    switch = "switch",
    light = "light",
    dimmer = "light",       -- HA uses light with brightness
    sensor = "binary_sensor",
    binary_sensor = "binary_sensor",
    motion = "binary_sensor",
    occupancy = "binary_sensor",
    temperature = "sensor",
    humidity = "sensor",
    illuminance = "sensor",
    cover = "cover",
    scene = "switch",       -- Stateless switch
    number = "number",
    power = "sensor",
    energy = "sensor",
    voltage = "sensor",
    current = "sensor",
    text = "sensor",        -- HA has no text entity, display as sensor
    button = "button",
    click = "event",        -- a button's presses, stateless
    -- Extended types
    lock = "lock",
    fan = "fan",
    climate = "climate",
    garage_door = "cover",  -- HA uses cover with device_class: garage
}

-- The kinds of a click, in HomeKit's order (ProgrammableSwitchEvent 0, 1, 2), and the named
-- events of a click source that are each kind
TypeMap.clickKinds = { "single", "double", "long" }
TypeMap.clickEvents = { OnClick = "single", OnDoubleClick = "double", OnLongPress = "long" }

--- Get expose type from Grenton type
-- @param grentonType string The Grenton hardware type (e.g., "DOUT", "DIMMER")
-- @param default string Optional default value (default: "switch")
-- @return string The expose type
function TypeMap.getExposeType(grentonType, default)
    return TypeMap.grentonToExpose[grentonType] or default or "switch"
end

--- Get HA component from expose type
-- @param exposeType string The expose type (e.g., "switch", "dimmer")
-- @param default string Optional default value (default: "sensor")
-- @return string The HA component type
function TypeMap.getHAComponent(exposeType, default)
    return TypeMap.exposeToHA[exposeType] or default or "sensor"
end

--- Check if an expose type exists
-- @param exposeType string The expose type to check
-- @return boolean True if valid
function TypeMap.isValidExposeType(exposeType)
    return TypeMap.exposeToHA[exposeType] ~= nil
end

--- Get all supported expose types
-- @return table Array of expose type names
function TypeMap.getExposeTypes()
    local types = {}
    for t in pairs(TypeMap.exposeToHA) do
        table.insert(types, t)
    end
    table.sort(types)
    return types
end

--- Get all supported HA components
-- @return table Array of unique HA component names
function TypeMap.getHAComponents()
    local seen = {}
    local components = {}
    for _, comp in pairs(TypeMap.exposeToHA) do
        if not seen[comp] then
            seen[comp] = true
            table.insert(components, comp)
        end
    end
    table.sort(components)
    return components
end

return TypeMap
