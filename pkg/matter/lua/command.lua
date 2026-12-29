-- A command from a Matter controller; devices.go appends
-- return command(ExposedObjects:get(path), function(h) <call> end), the call using h and mt.
local mt = {}

local function writable(h)
	if h.options.readonly then error("read-only") end
	-- a PIN or a confirmation guards it (:pin(), :confirm()): Matter cannot give either
	local pin, confirm = ExposedObjects._guards(h)
	if pin or confirm then error("needs a PIN or a confirmation") end
end

function mt.set(h, v)
	writable(h)
	if not h:setValue(v) then error("not set") end
end

local function brightness(h, pct)
	if h.object.setBrightness then h.object:setBrightness(pct) else mt.set(h, pct / 100) end
end

-- a dimmer keeps its last brightness when switched on or off; a level or a colour asked while
-- it was off (Matter sends a level with Off and with MoveToLevel) waits for the next on
-- (bootstrap_go.lua forgets both when the light goes on some other way)
function mt.on(h)
	writable(h)
	local pct, c = h._mtLevel, h._mtColor
	h._mtLevel, h._mtColor = nil, nil
	if pct then
		brightness(h, pct)
	elseif h.object.switchOn then
		h.object:switchOn()
	else
		mt.set(h, 1)
	end
	if c then h.object:setColor(c[1], c[2], c[3]) end -- after the brightness: scaled by it
end

function mt.off(h)
	writable(h)
	if h.object.switchOff then h.object:switchOff() else mt.set(h, 0) end
end

function mt.level(h, pct)
	writable(h)
	local v = tonumber(h:_cachedValue()) -- never a blocking get from the CLU on the Lua loop
	if not v or v <= 0 then
		h._mtLevel = pct
		return
	end
	brightness(h, pct)
end

-- a colour light's colour (brightest channel 255) keeps its brightness; asked while it is off
-- it waits for the next mt.on, so a colour alone does not light it
function mt.color(h, r, g, b)
	writable(h)
	if not ExposedObjects.hasColor(h) then error("no colour") end
	local v = tonumber(h:_cachedValue())
	if not v or v <= 0 then
		h._mtColor = { r, g, b }
		return
	end
	h._mtColor = nil
	h.object:setColor(r, g, b)
end

-- a cover: 0 = closed .. 100 = open; a roller without a position opens or closes
function mt.position(h, pos)
	writable(h)
	local o = h.object
	if o.setPosition or o.open then ExposedObjects.coverSetPosition(o, pos) else mt.set(h, pos) end
end

-- slats in degrees, 0 = open .. 90 = closed
function mt.tilt(h, deg)
	writable(h)
	if type(h.object.setTilt) ~= "function" then error("no slats") end
	h.object:setTilt(deg)
end

function mt.stop(h)
	writable(h)
	if type(h.object.stop) ~= "function" then error("no stop") end
	h.object:stop()
end

-- a thermostat's target: setSetpoint through the handle, clamped to the expose min/max
function mt.target(h, v)
	writable(h)
	if not h:setValue(v) then error("target not set") end
end

-- Heat (or Cool) starts and Off stops a thermostat that can; one without stop is always on
function mt.active(h, on)
	writable(h)
	local o = h.object
	if on then
		if type(o.start) == "function" then
			o:start()
		elseif ExposedObjects.climateMode(o) == "off" then
			error("cannot be started")
		end
	elseif type(o.stop) == "function" then
		o:stop()
	else
		error("cannot be switched off")
	end
end

function mt.scene(h)
	writable(h)
	h:executeScene() -- false within the echo cooldown: already run
end

-- a cover's, a thermostat's or a colour light's whole state is queued here, on the Lua loop:
-- queued by Go after the run, it could land after a newer change made in vclu and hide it
local function command(h, call)
	if not h then return "missing" end
	call(h)
	local st = __go_matter_state and ExposedObjects._matterState(h)
	if st then __go_matter_state(h.path, st) end
	return "ok"
end
