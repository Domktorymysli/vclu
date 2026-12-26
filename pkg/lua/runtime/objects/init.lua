--- Objects module - loads all object classes.
-- Provides base classes for remote and virtual objects.
-- @module objects

-- Load remote base class first
require("RemoteObject")

-- Load remote derived classes (they depend on RemoteObject being global)
require("RemoteSwitch")
require("RemoteSensor")
require("RemoteLight")
require("RemoteRGBLight")  -- Depends on RemoteLight
require("RemoteLedChannel")  -- Depends on RemoteLight
require("RemoteCover")
require("RemoteZWave")      -- Z-Wave devices of a CLU Z-Wave; depends on RemoteCover, RemoteLight
require("RemoteNumber")
require("RemoteThermometer")
require("RemoteValueSensor")
require("RemoteThermostat")
require("RemoteEventScheduler")
require("RemoteScheduler")
require("RemotePresenceSensor")
require("RemotePanel")
require("RemotePanelButton")
require("RemoteGateAlarm")  -- a GATE Alarm's Satel and Jablotron objects
require("RemoteGateModbus") -- a GATE MODBUS's registers
require("RemoteFeature")    -- a CLU's user feature

-- Load virtual base class
require("VirtualObject")

-- Load virtual derived classes (they depend on VirtualObject being global)
require("VirtualSwitch")
require("VirtualDimmer")
require("VirtualCover")
require("VirtualSensor")
require("VirtualNumber")
require("VirtualText")
require("VirtualThermostat")
require("VirtualPresence")
require("VirtualClick")

return {
    RemoteObject = RemoteObject,
    RemoteSwitch = RemoteSwitch,
    RemoteSensor = RemoteSensor,
    RemoteLight = RemoteLight,
    RemoteRGBLight = RemoteRGBLight,
    RemoteLedChannel = RemoteLedChannel,
    RemoteCover = RemoteCover,
    RemoteNumber = RemoteNumber,
    RemoteThermometer = RemoteThermometer,
    RemoteValueSensor = RemoteValueSensor,
    RemoteThermostat = RemoteThermostat,
    RemoteEventScheduler = RemoteEventScheduler,
    RemoteScheduler = RemoteScheduler,
    RemotePresenceSensor = RemotePresenceSensor,
    RemotePanel = RemotePanel,
    RemotePanelButton = RemotePanelButton,
    RemoteGateAlarm = RemoteGateAlarm,
    RemoteGateModbus = RemoteGateModbus,
    RemoteFeature = RemoteFeature,
    VirtualObject = VirtualObject,
    VirtualSwitch = VirtualSwitch,
    VirtualDimmer = VirtualDimmer,
    VirtualCover = VirtualCover,
    VirtualSensor = VirtualSensor,
    VirtualNumber = VirtualNumber,
    VirtualText = VirtualText,
    VirtualThermostat = VirtualThermostat,
    VirtualPresence = VirtualPresence,
    VirtualClick = VirtualClick,
}
