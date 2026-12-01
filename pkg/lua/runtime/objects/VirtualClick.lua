--- Virtual button that reports presses: single, double and long clicks.
-- _type = "CLICK"; expose(obj, "click") shows its presses in Home Assistant (an event
-- entity) and Apple Home (a programmable switch). It has no state of its own.
-- @module objects.VirtualClick
-- @inherits VirtualObject
--
-- Usage:
--   local doorbell = VirtualClick:new("dzwonek")
--   expose(doorbell, "click", { name = "Dzwonek", kinds = { "single", "long" } })
--   doorbell:click("long")

VirtualClick = setmetatable({}, {__index = VirtualObject})
VirtualClick.__index = VirtualClick

local TypeMap = require("TypeMap")

-- kind -> the named event that is it (OnClick, OnDoubleClick, OnLongPress)
local EVENTS = {}
for event, kind in pairs(TypeMap.clickEvents) do EVENTS[kind] = event end

--- Creates a new VirtualClick instance.
-- @api public
-- @param name string Optional name
-- @return VirtualClick The new virtual click instance
function VirtualClick:new(name)
    local obj = VirtualObject.new(self, name)
    obj._type = "CLICK"
    obj._allowedMethods = {"click", "getValue"}
    return obj
end

--- Reports a press: fires OnClick, OnDoubleClick or OnLongPress.
-- @api public
-- @param kind string "single" (default), "double" or "long"
function VirtualClick:click(kind)
    kind = kind or "single"
    local event = EVENTS[kind]
    if not event then
        error("VirtualClick:click - kind must be " .. table.concat(TypeMap.clickKinds, ", ")
            .. ", got " .. tostring(kind), 2)
    end
    -- the last kind, no state change: a click is no state
    self._state = kind
    self:emit(event)
end

--- Gets the kind of the last press.
-- @api public
-- @return string|nil "single", "double", "long"; nil before the first
function VirtualClick:getValue()
    return self._state
end

return VirtualClick
