--- Matter - the Matter bridge: objects exposed with expose() appear in Apple Home, Google Home,
-- Alexa and Home Assistant, served by vclu itself.
--
--   Matter.bridge():name("vclu")           -- turns the bridge on (or the Matter page does)
--   local s = Matter.bridge():status()      -- { enabled, running, name, port, devices, fabrics, windowOpen, keptOff,
--                                           --   sessions, commands, failures, lastCommand }
--   for _, f in ipairs(Matter.bridge():fabrics()) do print(f.name, f.added) end
--   Matter.device("gniazdko_salon"):switchOn() -- a device paired on the Matter devices page
--
-- The bridge is off until turned on. :name() turns it on at every load of the script that calls
-- it, once the load is complete (every module and auto-expose done), unless it was switched off
-- on the Matter page or was never paired: off there stays off (across reloads and restarts) until
-- switched on there, a bridge not paired yet is first switched on there (that opens pairing), and
-- status().keptOff says so. Removing :name() from code does not turn the bridge off: it stays
-- on with its pairings until switched off on the Matter page. Which objects go in is decided
-- by expose() and the Matter access level (hidden: not in Matter; readonly: in Matter,
-- commands refused). Pairing (the codes, a new one for every window, opening the window for
-- another ecosystem, removing one) is done on the Matter page only. Keys and the pairing codes
-- never reach Lua.
-- @module core.Matter

local Matter = {}

local Bridge = {}
Bridge.__index = Bridge

local bridge = setmetatable({}, Bridge)

--- The bridge (there is one).
-- @return Bridge
-- @api public
function Matter.bridge()
    return bridge
end

--- Turns the bridge on with this name (shown in the ecosystems, at most 32 bytes) once the load
-- is complete; nothing when it was switched off on the Matter page or is not paired yet. Removing the call does not
-- turn the bridge off: that is the Matter page's switch.
-- @param n string
-- @return Bridge self
-- @api public
function Bridge:name(n)
    if type(n) ~= "string" or n == "" then
        error("Matter.bridge():name: a name, got " .. tostring(n), 2)
    end
    if __go_matter_enable then __go_matter_enable(n) end
    return self
end

--- The bridge's state: enabled, running, name, port, devices, fabrics, windowOpen, error,
-- keptOff (code asks for the bridge, the Matter page keeps it off), sessions (the ecosystems'
-- secure sessions), commands and failures (from the ecosystems since vclu started; failures
-- are refused, failed or timed out) and lastCommand (unix seconds, nil before the first).
-- @return table The state, with sessions, commands, failures and lastCommand
-- @api public
function Bridge:status()
    if not __go_matter_status then return { enabled = false, running = false } end
    return JSON:decode(__go_matter_status())
end

--- A device paired on the Matter devices page (vclu as the controller): its first function
-- (the plug, the light) for "gniazdko_salon", another of its functions for "gniazdko_salon.power".
-- The object is the registry's matter.<id>: switchOn/switchOff/toggle/getValue/onChange like any
-- switch, dimmer or sensor. nil when there is no such device.
-- @param id string the device's id, shown on the Matter devices page
-- @return table|nil
-- @api public
-- @usage Matter.device("gniazdko_salon"):switchOn()
function Matter.device(id)
    if type(id) ~= "string" or id == "" then
        error("Matter.device: an id, got " .. tostring(id), 2)
    end
    if not MatterDevices then return nil end
    return MatterDevices.get(id)
end

--- The paired ecosystems: { index, name, vendorId, added } each.
-- @return table
-- @api public
function Bridge:fabrics()
    if not __go_matter_fabrics then return {} end
    local s = __go_matter_fabrics()
    if not s then return {} end
    return JSON:decode(s)
end

return Matter
