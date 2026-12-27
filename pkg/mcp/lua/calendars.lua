-- Calendars of the house: production modules do not run in the sandbox, so a calendar one of
-- them builds is a copy here, made from the live snapshot (Calendar._export) with its saved
-- state in the sandbox KV. Reads follow the virtual clock; a change a draft makes to a copy
-- stays in the sandbox and is listed in blocked_calls as calendar:<id>:<method>. A draft that
-- builds the same id replaces the copy, as on the house after a promote.
local MUTATORS = { "add", "update", "remove", "skip", "unskip", "pause", "resume", "setWeek", "resetWeek" }
local st = { known = false, failed = "", warned = {} }

local function warnOnce(key, msg)
	if st.warned[key] then return end
	st.warned[key] = true
	__sandbox_log("[WARN] sandbox: " .. msg)
end

local function build(d)
	local b = Calendar.new(d.id)
	if d.name then b:name(d.name) end
	if d.icon then b:icon(d.icon) end
	if d.editable then
		b:editable(true)
		if d.roles then b:roles(d.roles) end
	end
	if d.remote then b:remote(true) end
	if d.holidays then b:holidays(d.holidays) end
	if d.location then b:location(d.location.lat, d.location.lon) end
	if d.clock then b:clock(d.clock) end
	if d.daylight then b:daylight(d.daylight) end
	if d.notify ~= nil then b:notify(d.notify) end
	for _, e in ipairs(d.events or {}) do b:event(e.id, e.opts or {}) end
	for _, s in ipairs(d.schedules or {}) do
		local opts = { default = s.default, title = s.title, values = s.values }
		for i, w in ipairs(s.windows or {}) do opts[i] = w end
		if s.colors then
			opts.colors = {}
			for _, c in ipairs(s.colors) do opts.colors[c[1]] = c[2] end
		end
		local h = b:schedule(s.id, opts)
		if s.editable then h:editable(true) end
		if s.roles then h:roles(s.roles) end
	end
	local cal = b:build()
	cal._copy = true
	for _, m in ipairs(MUTATORS) do
		local orig = cal[m]
		cal[m] = function(self, ...)
			warnOnce("copy:" .. d.id, "calendar " .. d.id .. " is a copy of the house's: " .. m ..
				" and other changes stay in the sandbox, listed in blocked_calls as calendar:" .. d.id .. ":<method>")
			__sandbox_calendar_call(d.id, m, ...)
			return orig(self, ...)
		end
	end
	-- ready on the house: ready here at once, not after the first advance
	if d.ready then
		EventBus:getShared():clearInterval(cal._s.timer)
		cal._s.timer = nil
		cal:_tick()
	end
end

function __sandbox_calendars(list, known, failed)
	st.known, st.failed = known, failed or ""
	for _, d in ipairs(list or {}) do
		local ok, err = pcall(build, d)
		if not ok then
			warnOnce("build:" .. tostring(d.id), "calendar " .. tostring(d.id) .. " of the house not copied: " .. tostring(err))
		end
	end
end

local get = Calendar.get
function Calendar.get(id)
	local cal = get(id)
	if cal == nil then
		local name = tostring(id)
		if st.failed ~= "" then
			warnOnce("get:" .. name, "Calendar.get('" .. name .. "'): the house's calendars could not be copied (" ..
				st.failed .. "): nil here")
		elseif not st.known then
			warnOnce("get:" .. name, "Calendar.get('" .. name .. "'): no live runtime, the house's calendars are not " ..
				"available in this test: nil here, on the house the calendar a module builds")
		else
			warnOnce("get:" .. name, "Calendar.get('" .. name .. "'): the house has no calendar " .. name ..
				" either (nil there too)")
		end
	end
	return cal
end
