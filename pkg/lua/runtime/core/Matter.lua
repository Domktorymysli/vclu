--- Matter - the Matter bridge: objects exposed with expose() appear in Apple Home, Google Home,
-- Alexa and Home Assistant, served by vclu itself.
--
--   Matter.bridge():name("vclu")           -- turns the bridge on (or the Matter page does)
--   local s = Matter.bridge():status()      -- { enabled, running, name, port, devices, fabrics, windowOpen, keptOff,
--                                           --   sessions, commands, failures, lastCommand }
--   local p = Matter.bridge():pairing()     -- { qr = "MT:...", manual = "...", windowOpen = true }
--   for _, f in ipairs(Matter.bridge():fabrics()) do print(f.name, f.added) end
--
-- The bridge is off until turned on. :name() turns it on at every load of the script that calls
-- it, once the load is complete (every module and auto-expose done), unless it was switched off
-- on the Matter page: off there stays off (across reloads and restarts) until switched on there,
-- and status().keptOff says so. Removing :name() from code does not turn the bridge off: it stays
-- on with its pairings until switched off on the Matter page. Which objects go in is decided
-- by expose(), the page's switch to leave one out and the Matter column of the access page
-- (hidden: not in Matter; readonly: in Matter, commands refused). Pairing (open the window for
-- another ecosystem, remove one) is done on the Matter page. Keys and the passcode verifier never
-- reach Lua.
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
-- is complete; nothing when it was switched off on the Matter page. Removing the call does not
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

--- The pairing codes (QR and manual); they pair only while the window is open.
-- @return table|nil, string error
-- @api public
function Bridge:pairing()
    if not __go_matter_pairing then return nil, "Matter is not available" end
    local s, err = __go_matter_pairing()
    if not s then return nil, err end
    return JSON:decode(s)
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
