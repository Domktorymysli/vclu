-- A command from a Matter controller; devices.go appends
-- return command(ExposedObjects:get(path), function(h) <call> end), the call using h and mt.
local mt = {}

local function writable(h)
	if h.options.readonly then error("read-only") end
end

function mt.set(h, v)
	writable(h)
	if not h:setValue(v) then error("not set") end
end

local function brightness(h, pct)
	if h.object.setBrightness then h.object:setBrightness(pct) else mt.set(h, pct / 100) end
end

-- a dimmer keeps its last brightness when switched on or off; a level asked while it was
-- off (Matter sends one with Off and with MoveToLevel) waits for the next on
function mt.on(h)
	writable(h)
	local pct = h._mtLevel
	h._mtLevel = nil
	if pct then
		brightness(h, pct)
	elseif h.object.switchOn then
		h.object:switchOn()
	else
		mt.set(h, 1)
	end
end

function mt.off(h)
	writable(h)
	if h.object.switchOff then h.object:switchOff() else mt.set(h, 0) end
end

function mt.level(h, pct)
	writable(h)
	local v = tonumber(h:getValue())
	if not v or v <= 0 then
		h._mtLevel = pct
		return
	end
	brightness(h, pct)
end

local function command(h, call)
	if not h then return "missing" end
	call(h)
	return "ok"
end
