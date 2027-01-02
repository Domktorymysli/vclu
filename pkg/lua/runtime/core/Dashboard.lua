--- Dashboard - Lua-defined dashboards for tablet/wall-mounted control panels
-- Builder pattern API for defining dashboards entirely in Lua.
-- Each dashboard is a public page at /d/:id with per-dashboard auth.
-- @module Dashboard

-- Global registry (cleared on module reload, rebuilt by build() calls)
_dashboards = _dashboards or {}
_dashboardOrder = _dashboardOrder or {}
-- What modules grant plugins' dashboards (Plugin.getPlugin(id):dashboard(id)): [plugin id][declared id].
-- A plugin reload keeps it; a Lua reload starts empty and the modules grant it again.
_dashboardAccess = _dashboardAccess or {}

-- ==========================================================================
-- SectionHandle - proxy for adding widgets to a specific section
-- ==========================================================================

local SectionHandle = {}
SectionHandle.__index = SectionHandle

local CALENDAR_WIDGET_KEYS = { view = true, tags = true, schedules = true, holidays = true, namedays = true, sun = true, span = true,
    visible = true, remote = true }
local SCHEDULE_WIDGET_KEYS = { span = true, visible = true, disabled = true, remote = true, step = true }
-- Minutes one tap paints: 10 for watering, 60 for a tariff; divides the day and the half hour.
local SCHEDULE_STEPS = { [5] = true, [10] = true, [15] = true, [30] = true, [60] = true }
-- How far back and ahead a page may skip a day; the events ahead it may keep are
-- Calendar.PAGE_EVENTS. The module's own cal:add is not bounded.
local CAL_SKIP_BACK, CAL_SKIP_AHEAD = 62, 366
-- What a page may set on an event it adds to an editable calendar or changes; the rest is the module's.
local CAL_EVENT_KEYS = { title = true, date = true, time = true, duration = true, every = true, from = true, to = true }

-- "a", "b": the sorted keys of a set, or "none".
local function quoted(set)
    local out = {}
    for k in pairs(set) do out[#out + 1] = '"' .. tostring(k) .. '"' end
    table.sort(out)
    return #out > 0 and table.concat(out, ', ') or 'none'
end

-- :width() of a dashboard; level points the error at the module's line
local function setWidth(b, w, level)
    if w ~= 'full' and w ~= 'normal' then
        local hint = (w == 'half' or w == 'third' or w == 'quarter') and "; a section's part of the page is :part('" .. w .. "')" or ''
        error(":width(): expected 'full' or 'normal', got " .. (type(w) == 'string' and "'" .. w .. "'" or type(w)) .. hint, level)
    end
    b._width = w
end

-- ==========================================================================
-- Press and hold: opts.hold on a button, a toggle and a gate
-- ==========================================================================

local HOLD_MS = 800

-- opts.hold in ms (true = 800, 300-5000), nil without; dflt is a gate's default (true)
local function holdMs(where, opts, dflt, level)
    local h = opts.hold
    if h == nil then h = dflt end
    if h == nil or h == false then return nil end
    if h == true then h = HOLD_MS end
    if type(h) ~= 'number' or h ~= h or h < 300 or h > 5000 then
        error(where .. ': opts.hold must be true, false or a time in ms (300-5000)', level)
    end
    if opts.confirm ~= nil then error(where .. ': use opts.hold or opts.confirm, not both', level) end
    return math.floor(h)
end

-- A button or a toggle: its hold checked when it is added, so a mistake fails the module
local function holdWidget(kind, widget, level)
    local where = kind .. '("' .. tostring(widget.id) .. '")'
    if type(widget.opts) ~= 'table' then error(where .. ': opts must be a table', level) end
    widget.hold = holdMs(where, widget.opts, nil, level + 1)
    return widget
end

-- ==========================================================================
-- Gate (or a lock): its state, open/close held, stop at a tap
-- ==========================================================================

local GATE_KEYS = { open = true, close = true, stop = true, state = true, hold = true, icon = true, disabled = true, visible = true, span = true,
    remote = true }
local GATE_STATES = { open = true, closed = true, opening = true, closing = true, moving = true }

local function gateWidget(id, label, opts)
    local where = 'section:gate("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:gate: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if type(opts) ~= 'table' then error(where .. ': opts must be a table with open = function', 3) end
    for k in pairs(opts) do
        if not GATE_KEYS[k] then error(where .. ': unknown option "' .. tostring(k) .. '" (' .. quoted(GATE_KEYS) .. ')', 3) end
    end
    if type(opts.open) ~= 'function' then error(where .. ': opts.open must be a function', 3) end
    for _, k in ipairs({ 'close', 'stop', 'state', 'disabled' }) do
        if opts[k] ~= nil and type(opts[k]) ~= 'function' then error(where .. ': opts.' .. k .. ' must be a function', 3) end
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    return { id = id, type = 'gate', label = label, icon = opts.icon or 'door-closed',
        hold = holdMs(where, opts, true, 4), opts = opts }
end

-- A page framed in the panel (#374): an http(s) address from the house's own code, loaded by the viewer's browser
local FRAME_KEYS = { height = true, aspect = true, fullscreen = true, visible = true, span = true }
local function frameWidget(id, label, url, opts, plugin)
    local where = 'section:frame("' .. tostring(id) .. '")'
    if plugin then error(where .. ": a plugin's dashboard cannot frame a page", 3) end
    if type(id) ~= 'string' or id == '' then error('section:frame: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if type(url) ~= 'string' or not (url:match('^https?://[^/%s]') and not url:find('[%s%c]')) then
        error(where .. ': url must be an http:// or https:// address', 3)
    end
    if #url > 2048 then error(where .. ': url is longer than 2048 characters', 3) end
    opts = opts or {}
    if type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    for k in pairs(opts) do
        if not FRAME_KEYS[k] then error(where .. ': unknown option "' .. tostring(k) .. '" (' .. quoted(FRAME_KEYS) .. ')', 3) end
    end
    local h = opts.height
    if h ~= nil and (type(h) ~= 'number' or h % 1 ~= 0 or h < 50 or h > 2000) then
        error(where .. ': opts.height is a whole number of pixels, 50-2000', 3)
    end
    local a = opts.aspect
    if a ~= nil then
        local w, hh
        if type(a) == 'string' then w, hh = a:match('^(%d%d?):(%d%d?)$') end
        if not w or tonumber(w) == 0 or tonumber(hh) == 0 then
            error(where .. ': opts.aspect is "width:height", such as "16:9"', 3)
        end
        if h ~= nil then error(where .. ': opts.height and opts.aspect cannot both be set', 3) end
    end
    if opts.fullscreen ~= nil and type(opts.fullscreen) ~= 'boolean' then
        error(where .. ': opts.fullscreen must be true or false', 3)
    end
    if opts.span ~= nil and (type(opts.span) ~= 'number' or opts.span % 1 ~= 0 or opts.span < 1 or opts.span > 6) then
        error(where .. ': opts.span must be a whole number 1-6', 3)
    end
    return { id = id, type = 'frame', label = label, url = url, opts = opts }
end

-- What the tile shows: {state} (none while state gives nil or is not given), or {error}
local function gateState(w)
    if not w.opts.state then return {} end
    local ok, s = pcall(w.opts.state)
    if not ok then return { error = __dash_error_text(s) } end
    if s == nil then return {} end
    if not GATE_STATES[s] then
        return { error = 'section:gate("' .. tostring(w.id) .. '"): state must return "open", "closed", "opening", "closing", "moving" or nil, got ' .. tostring(s) }
    end
    return { state = s }
end

-- A calendar widget keeps the calendar's id, so a dashboard may be built before the calendar.
local function calendarWidget(id, label, cal, opts)
    local calId = type(cal) == 'table' and cal.id or cal
    if type(calId) ~= 'string' then
        error('calendar widget "' .. tostring(id) .. '": expected a calendar or its id', 3)
    end
    opts = opts or {}
    local where = 'calendar widget "' .. tostring(id) .. '"'
    for k in pairs(opts) do
        if not CALENDAR_WIDGET_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (view, tags, schedules, holidays, namedays, sun, span, visible, remote)', 3)
        end
    end
    if opts.view ~= nil and opts.view ~= 'month' and opts.view ~= 'day' then
        error(where .. ': view must be "month" or "day"', 3)
    end
    for _, k in ipairs({ 'holidays', 'namedays', 'sun' }) do
        if opts[k] ~= nil and type(opts[k]) ~= 'boolean' then error(where .. ': ' .. k .. ' must be true or false', 3) end
    end
    if opts.schedules ~= nil and opts.schedules ~= true and type(opts.schedules) ~= 'table' then
        error(where .. ': schedules expects a list of schedule ids, or true for all', 3)
    end
    -- a calendar built already (the usual order: its module, then the dashboard) is checked now
    local cal = Calendar and Calendar.get(calId)
    if cal then
        local info = cal:info()
        local known = {}
        for _, sc in ipairs(info.schedules) do known[sc.id] = true end
        if type(opts.schedules) == 'table' then
            for _, sid in ipairs(opts.schedules) do
                if not known[sid] then
                    error(where .. ': calendar "' .. calId .. '" has no schedule "' .. tostring(sid) .. '" (schedules: ' .. quoted(known) .. ')', 3)
                end
            end
        end
        local tags = {}
        for _, ev in ipairs(info.events) do for _, t in ipairs(ev.tags or {}) do tags[t] = true end end
        for _, t in ipairs(type(opts.tags) == 'table' and opts.tags or { opts.tags }) do
            if not tags[t] then
                error(where .. ': no event of calendar "' .. calId .. '" has the tag "' .. tostring(t) .. '" (tags: ' .. quoted(tags) .. ')', 3)
            end
        end
    end
    return { id = id, type = 'calendar', label = label, calendar = calId, opts = opts }
end

-- A schedule widget: the week of an editable schedule. It keeps the calendar's id too. A CLU's
-- scheduler (RemoteScheduler) takes the schedule's place: (id, label, scheduler, opts).
local function scheduleWidget(id, label, cal, scheduleId, opts)
    local calId = type(cal) == 'table' and cal.id or cal
    local where = 'schedule widget "' .. tostring(id) .. '"'
    if type(cal) == 'table' and RemoteScheduler and getmetatable(cal) == RemoteScheduler then
        opts = scheduleId or {}
        if type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
        for k in pairs(opts) do
            if not SCHEDULE_WIDGET_KEYS[k] or k == 'step' then
                error(where .. ': unknown option "' .. tostring(k) .. '" (span, visible, disabled, remote; a CLU scheduler steps 15 minutes)', 3)
            end
        end
        if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
        return { id = id, type = 'schedule', label = label, obj = cal, opts = opts }
    end
    if type(calId) ~= 'string' then error(where .. ': expected a calendar or its id', 3) end
    if type(scheduleId) ~= 'string' then error(where .. ': expected the id of an editable schedule of the calendar', 3) end
    opts = opts or {}
    if type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    for k in pairs(opts) do
        if not SCHEDULE_WIDGET_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (' .. quoted(SCHEDULE_WIDGET_KEYS) .. ')', 3)
        end
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    if opts.step ~= nil and not SCHEDULE_STEPS[opts.step] then error(where .. ': opts.step must be 5, 10, 15, 30 or 60 (minutes)', 3) end
    local c = Calendar and Calendar.get(calId)
    if c then
        local ok, err = pcall(c.week, c, scheduleId)
        if not ok then error(where .. ': ' .. tostring(err):gsub('^[^\n]-:%d+: ', ''), 3) end
    end
    return { id = id, type = 'schedule', label = label, calendar = calId, schedule = scheduleId, opts = opts }
end

-- A colour widget given a light object (RemoteRGBLight) instead of fns. Reads come from what
-- the light keeps (a get() would ask the CLU on every poll); brightness and white are 0..100.
local function lightColorFns(light)
    local function pct(v) v = tonumber(v); return v and math.floor(v * 100 + 0.5) end
    local fns = {
        getColor = function()
            local r, g, b = light:getColor()
            if r then return { r = r, g = g, b = b } end
        end,
        setColor = function(r, g, b) light:setColor(r, g, b) end,
        get = function() return pct(light:getValue()) end,
        set = function(p) light:setValue(p / 100) end,
        switchOn = function() light:switchOn() end,
        switchOff = function() light:switchOff() end,
    }
    if light._hasWhite then
        fns.getWhite = function() return light._white and pct(light._white / 255) end
        fns.setWhite = function(p) light:setWhite(p * 255 / 100) end
    end
    return fns
end

local function colorFns(fns)
    if type(fns) == 'table' and fns._objId and type(fns.setColor) == 'function' then
        return lightColorFns(fns)
    end
    return fns
end

-- ==========================================================================
-- Cover groups: one tile for several covers
-- ==========================================================================

local COVERS_KEYS = { icon = true, disabled = true, visible = true, span = true, size = true, color = true, remote = true }

-- Spacing between commands of one series: the CLU drops bursts (pkg/lua/AGENTS.md)
local COVERS_SPACING_MS = 50

-- A cover object: a table with the three moves (RemoteCover, VirtualCover)
local function isCover(v)
    return type(v) == 'table' and getmetatable(v) ~= RemoteGroup
        and type(v.open) == 'function' and type(v.close) == 'function' and type(v.stop) == 'function'
end

local function coversWidget(id, label, list, opts)
    local where = 'section:covers("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:covers: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if opts ~= nil and type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    opts = opts or {}
    for k in pairs(opts) do
        if not COVERS_KEYS[k] then error(where .. ': unknown option "' .. tostring(k) .. '" (icon, disabled, visible, span, size, color, remote)', 3) end
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    if type(list) == 'table' and getmetatable(list) ~= RemoteGroup then
        if isCover(list) then error(where .. ': list must be a list of covers, put the cover in { }', 3) end
        for i, item in ipairs(list) do
            if type(item) ~= 'string' and not isCover(item) then
                error(where .. ': item ' .. i .. ' must be a cover (open, close, stop) or its path, got ' .. type(item), 3)
            end
        end
    elseif type(list) ~= 'function' and type(list) ~= 'table' then
        error(where .. ': list must be a list of covers or paths, or a function returning one, got ' .. type(list), 3)
    end
    return { id = id, type = 'covers', label = label, icon = opts.icon or 'window', list = list, opts = opts }
end

-- Problems with a cover list already logged, by "dashboard/widget/what"
local _coversLogged = {}
local function coversWarnOnce(key, fmt, ...)
    if _coversLogged[key] then return end
    _coversLogged[key] = true
    Logger:getShared():warn(fmt, ...)
end

-- The covers of a group as they are now: a function list is called, paths looked up; missing ones skipped
local function coversResolve(dashId, w)
    local key = tostring(dashId) .. '/' .. tostring(w.id)
    local src = w.list
    if type(src) == 'function' then
        local ok, res = pcall(src)
        if not ok then
            coversWarnOnce(key .. '/fn', "[DASHBOARD] Cover list of '%s' failed: %s", key, tostring(res))
            return {}
        end
        src = res
    end
    if type(src) == 'table' and getmetatable(src) == RemoteGroup then src = rawget(src, '_objects') end
    local out, seen = {}, {}
    if type(src) ~= 'table' then
        if src ~= nil then coversWarnOnce(key .. '/type', "[DASHBOARD] Cover list of '%s' is a %s, not a list", key, type(src)) end
        return out
    end
    for i, item in ipairs(src) do
        local c = item
        if type(item) == 'string' then
            c = _registry:get(item)
            if c == nil then coversWarnOnce(key .. '/' .. item, "[DASHBOARD] '%s': no cover at '%s', skipped", key, item) end
        end
        if c ~= nil and not isCover(c) then
            coversWarnOnce(key .. '/#' .. i, "[DASHBOARD] '%s': item %d is not a cover, skipped", key, i)
            c = nil
        end
        if c ~= nil and not seen[c] then
            seen[c] = true
            out[#out + 1] = c
        end
    end
    return out
end

-- opts.decimals of a status: whole places 0..6; the page rounds a number to them
local function checkDecimals(what, id, opts, level)
    local d = type(opts) == 'table' and opts.decimals or nil
    if d ~= nil and (type(d) ~= 'number' or d % 1 ~= 0 or d < 0 or d > 6) then
        error(what .. '("' .. tostring(id) .. '"): opts.decimals must be a whole number 0-6', level or 3)
    end
end

-- ==========================================================================
-- Bars: a metric summed, averaged... per hour or day of the house's zone
-- ==========================================================================

local BARS_KEYS = { range = true, bucket = true, agg = true, unit = true, decimals = true, color = true,
    compare = true, compareLabel = true, visible = true, span = true, size = true, refresh = true, remote = true }
local BARS_AGG = { sum = true, avg = true, max = true, min = true, delta = true }
local BARS_BUCKET = { ['1h'] = 3600, ['1d'] = 86400, ['1w'] = 7 * 86400, ['1mo'] = 30.4375 * 86400 }
local BARS_MAX_RANGE = 366 * 86400 -- beyond what vCLU keeps, from the cloud (cloud = true on the metric)
local BARS_MAX_BUCKETS = 31 * 24 -- metrics.MaxBuckets

-- "7d", "24h", "90m", "1h30m" -> seconds, nil when it is not a duration
local function rangeSeconds(r)
    if type(r) ~= 'string' then return nil end
    local days = r:match('^(%d+)d$')
    if days then
        local n = tonumber(days)
        if n > 0 then return n * 86400 end
        return nil
    end
    local total, rest = 0, r
    while rest ~= '' do
        local n, unit, tail = rest:match('^(%d+)([hms])(.*)$')
        if not n then return nil end
        total = total + tonumber(n) * ({ h = 3600, m = 60, s = 1 })[unit]
        rest = tail
    end
    return total > 0 and total or nil
end

local function barsWidget(id, label, metricPath, opts)
    local where = 'bars widget "' .. tostring(id) .. '"'
    if type(metricPath) ~= 'function' and (type(metricPath) ~= 'string' or metricPath == '') then
        error(where .. ': expected a metric path registered with metric(), or a function returning samples', 3)
    end
    -- a copy: a caller changing its table after build() cannot swap a function for a metric
    local given = opts or {}
    opts = {}
    for k, v in pairs(given) do opts[k] = v end
    for k in pairs(opts) do
        if not BARS_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (' .. quoted(BARS_KEYS) .. ')', 3)
        end
    end
    local range = opts.range or '7d'
    local secs = rangeSeconds(range)
    if not secs or secs > BARS_MAX_RANGE then
        error(where .. ': range must be a duration up to 366d such as "24h", "7d", "30d", "365d"', 3)
    end
    local bucket = opts.bucket or (secs < 2 * 86400 and '1h' or secs <= 62 * 86400 and '1d'
        or secs <= 182 * 86400 and '1w' or '1mo')
    if not BARS_BUCKET[bucket] then error(where .. ': bucket must be "1h", "1d", "1w" or "1mo"', 3) end
    local buckets = bucket == '1mo' and math.max(1, math.floor(secs / BARS_BUCKET[bucket] + 0.5))
        or math.max(1, math.ceil(secs / BARS_BUCKET[bucket]))
    if buckets > BARS_MAX_BUCKETS then
        error(where .. ': ' .. buckets .. ' bars, at most ' .. BARS_MAX_BUCKETS .. ': use a longer bucket', 3)
    end
    local agg = opts.agg or 'avg'
    if not BARS_AGG[agg] then error(where .. ': agg must be one of ' .. quoted(BARS_AGG), 3) end
    local cmp = opts.compare
    if cmp ~= nil and type(cmp) ~= 'function' and (type(cmp) ~= 'string' or cmp == '') then
        error(where .. ': compare expects a second metric path, or a function returning samples', 3)
    end
    local d = opts.decimals
    if d ~= nil and (type(d) ~= 'number' or d % 1 ~= 0 or d < 0 or d > 6) then
        error(where .. ': opts.decimals must be a whole number 0-6', 3)
    end
    if opts.refresh ~= nil and (type(opts.refresh) ~= 'number' or opts.refresh < 30) then
        error(where .. ': refresh must be a number of seconds, at least 30', 3)
    end
    return {
        id = id, type = 'bars', label = label, metricPath = metricPath, opts = opts,
        range = range, bucket = bucket, agg = agg,
        buckets = buckets,
    }
end

-- ==========================================================================
-- Chart: a metric over a range, or over ranges the viewer switches between
-- ==========================================================================

local CHART_MAX_RANGE = 366 * 86400
local CHART_MAX_RANGES = 6

local function chartWidget(id, label, metricPath, opts)
    local where = 'chart widget "' .. tostring(id) .. '"'
    opts = opts or {}
    local ranges = opts.ranges
    if ranges ~= nil then
        if type(ranges) ~= 'table' or #ranges < 1 or #ranges > CHART_MAX_RANGES then
            error(where .. ': ranges must be a list of 1 to ' .. CHART_MAX_RANGES .. ' durations such as {"24h", "7d", "30d", "365d"}', 3)
        end
        for _, r in ipairs(ranges) do
            local secs = rangeSeconds(r)
            if not secs or secs > CHART_MAX_RANGE then
                error(where .. ': range ' .. tostring(r) .. ' is not a duration up to 366d', 3)
            end
        end
    end
    local range = opts.range or (ranges and ranges[1]) or '2h'
    if ranges then
        local found = false
        for _, r in ipairs(ranges) do found = found or r == range end
        if not found then error(where .. ': range "' .. tostring(range) .. '" is not one of ranges', 3) end
    end
    return { id = id, type = 'chart', label = label, metricPath = metricPath, opts = opts, range = range }
end

-- ==========================================================================
-- Thermostat: current temperature, target, +/- for the target
-- ==========================================================================

local THERMOSTAT_FNS = { getCurrent = true, getTarget = true, setTarget = true, getState = true, getMode = true,
    setMode = true }
local THERMOSTAT_KEYS = { min = true, max = true, step = true, unit = true, readonly = true,
    disabled = true, visible = true, span = true, size = true, color = true, modes = true, remote = true }
local MODE_KEYS = { value = true, label = true, icon = true, readonly = true }
-- a map's well-known names in this order, the others after them A-Z
local MODE_ORDER = { manual = 1, schedule = 2, holiday = 3, off = 4 }
-- the range of an exposed climate (ExposedObjects capabilities)
local THERMOSTAT_MIN, THERMOSTAT_MAX = 5, 35

-- A thermostat object, as Home Assistant's climate takes one (RemoteThermostat)
local function isThermostat(v)
    return type(v) == 'table' and type(v.getValue) == 'function'
        and type(v.getTarget) == 'function' and type(v.setSetpoint) == 'function'
end

-- An error value as text; tostring itself may fail (a bad __tostring)
local function errText(e)
    local ok, s = pcall(tostring, e)
    if ok then return s end
    return 'error'
end

-- The object's methods as the widget's functions; as lib/panel's menu:thermostat, the set
-- point is written by hand, so only in manual mode (getMode 0)
local function thermostatFns(o, readonly)
    local function m(name)
        if type(o[name]) == 'function' then return function() return o[name](o) end end
    end
    return { getCurrent = m('getValue'), getTarget = m('getTarget'), getState = m('getState'), getMode = m('getMode'),
        setTarget = not readonly and function(v) o:setSetpoint(v) end or nil }
end

-- The modes an object switches itself (VirtualThermostat, RemoteThermostat): those in its MODES
-- (without MODES set point and holiday) by setMode, "off" by stop when it has start/stop; nil
-- without setMode. Holiday and schedule set their own target: no +/-.
local function objectModes(o)
    if o._type ~= 'THERMOSTAT' or type(o.setMode) ~= 'function' or type(o.getMode) ~= 'function' then return nil end
    local known = {
        [0] = { value = 0, name = 'manual', icon = 'hand-index' },
        [1] = { value = 1, name = 'holiday', icon = 'airplane', readonly = true },
        [2] = { value = 2, name = 'schedule', icon = 'calendar-week', readonly = true },
    }
    local list = {}
    for i, m in ipairs(type(o.MODES) == 'table' and o.MODES or { 0, 1 }) do
        if known[m] then list[#list + 1] = known[m] end
    end
    local canStop = type(o.start) == 'function' and type(o.stop) == 'function' and type(o.getState) == 'function'
    if canStop then list[#list + 1] = { value = 'off', name = 'off', icon = 'power' } end
    local function get()
        if canStop and o:getState() == 0 then return 'off' end
        return o:getMode()
    end
    -- a mode chosen while stopped starts it again
    local function set(v)
        if v == 'off' then
            o:stop()
            return
        end
        o:setMode(v)
        if canStop and o:getState() == 0 then o:start() end
    end
    return list, get, set
end

local function modeEntry(modes, v)
    for _, m in ipairs(modes) do
        if m.value == v then return m end
    end
end

-- opts.modes as a list of {value, label, icon?, readonly?}: a list as given, a map {value = label}
-- ordered by value (numbers, then manual, schedule, holiday, off, then A-Z)
local function thermostatModes(where, modes)
    local shape = ': opts.modes must be a list { {value=..., label="..."}, ... } or a map {value = "label"}'
    if type(modes) ~= 'table' then error(where .. shape, 4) end
    local list = {}
    -- a list starts with a table; {[0] = "Ręczny", [1] = "Urlop"} is a map
    if type(rawget(modes, 1)) == 'table' then
        local n = #modes
        for k in pairs(modes) do
            if type(k) ~= 'number' or k % 1 ~= 0 or k < 1 or k > n then error(where .. shape .. ', not both', 4) end
        end
        for i = 1, n do
            local m = modes[i]
            local at = where .. ': opts.modes[' .. i .. ']'
            if type(m) ~= 'table' then error(at .. ' must be a table {value=..., label="..."}', 4) end
            for k in pairs(m) do
                if not MODE_KEYS[k] then error(at .. ': unknown key "' .. errText(k) .. '" (value, label, icon, readonly)', 4) end
            end
            if m.label ~= nil and (type(m.label) ~= 'string' or m.label == '') then
                error(at .. '.label must be a non-empty string', 4)
            end
            if m.icon ~= nil and (type(m.icon) ~= 'string' or not m.icon:match('^[%w%-]+$')) then
                error(at .. '.icon must be a Bootstrap icon name (letters, digits and -)', 4)
            end
            if m.readonly ~= nil and type(m.readonly) ~= 'boolean' then error(at .. '.readonly must be true or false', 4) end
            list[i] = { value = m.value, label = m.label, icon = m.icon, readonly = m.readonly }
        end
    else
        for v, label in pairs(modes) do
            if type(label) ~= 'string' or label == '' then
                error(where .. ': opts.modes[' .. errText(v) .. '] must be a label (a non-empty string)', 4)
            end
            list[#list + 1] = { value = v, label = label }
        end
        table.sort(list, function(a, b)
            local ta, tb = type(a.value), type(b.value)
            if ta ~= tb then return ta == 'number' end
            if ta == 'number' then return a.value < b.value end
            local oa, ob = MODE_ORDER[a.value] or 99, MODE_ORDER[b.value] or 99
            if oa ~= ob then return oa < ob end
            return a.value < b.value
        end)
    end
    if #list == 0 then error(where .. ': opts.modes is empty', 4) end
    local seen = {}
    for i, m in ipairs(list) do
        local v = m.value
        local valid = (type(v) == 'number' and v - v == 0) or (type(v) == 'string' and v ~= '')
        if not valid then error(where .. ': opts.modes[' .. i .. '].value must be a number or a non-empty string', 4) end
        if seen[v] then error(where .. ': opts.modes: the value ' .. errText(v) .. ' is there twice', 4) end
        seen[v] = true
    end
    return list
end

local function thermostatWidget(id, label, icon, fns, opts)
    local where = 'section:thermostat("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:thermostat: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if icon ~= nil and (type(icon) ~= 'string' or not icon:match('^[%w%-]+$')) then
        error(where .. ': icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts ~= nil and type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    opts = opts or {}
    for k in pairs(opts) do
        if not THERMOSTAT_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (min, max, step, unit, readonly, disabled, visible, modes, span, size, color, remote)', 3)
        end
    end
    for _, k in ipairs({ 'min', 'max', 'step' }) do
        local v = opts[k]
        if v ~= nil and (type(v) ~= 'number' or v - v ~= 0) then error(where .. ': opts.' .. k .. ' must be a number', 3) end
    end
    local min, max = opts.min or THERMOSTAT_MIN, opts.max or THERMOSTAT_MAX
    if min >= max then error(where .. ': opts.min must be below opts.max', 3) end
    if opts.step ~= nil and opts.step <= 0 then error(where .. ': opts.step must be above 0', 3) end
    if opts.unit ~= nil and (type(opts.unit) ~= 'string' or #opts.unit > 8) then
        error(where .. ': opts.unit must be a short string such as "°C"', 3)
    end
    if opts.readonly ~= nil and type(opts.readonly) ~= 'boolean' and type(opts.readonly) ~= 'function' then
        error(where .. ': opts.readonly must be true, false or a function', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    if opts.modes ~= nil and opts.modes ~= false and type(opts.modes) ~= 'table' then
        error(where .. ': opts.modes must be a list { {value=..., label="..."}, ... }, a map {value = "label"} or false', 3)
    end
    local readonly = opts.readonly == true
    local f, modes, getMode, setMode
    if isThermostat(fns) then
        f = thermostatFns(fns, readonly)
        local own
        own, getMode, setMode = objectModes(fns)
        if opts.modes == false then
            own = nil
        elseif opts.modes ~= nil then
            if not own then
                error(where .. ': this thermostat has no setMode: for opts.modes pass a table'
                    .. ' {getCurrent, getTarget, getMode, setMode, ...} that switches the modes', 3)
            end
            -- the object's modes under the module's labels and order
            modes = thermostatModes(where, opts.modes)
            for i, m in ipairs(modes) do
                local o = modeEntry(own, m.value)
                if not o then
                    error(where .. ': opts.modes[' .. i .. '].value ' .. errText(m.value)
                        .. ' is not a mode of this thermostat (0 manual, 1 holiday, "off")', 3)
                end
                if m.label == nil then m.name = o.name end
                if m.icon == nil then m.icon = o.icon end
                if m.readonly == nil then m.readonly = o.readonly end
            end
        end
        modes = modes or own
    elseif type(fns) == 'table' and getmetatable(fns) ~= nil and rawget(fns, 'getCurrent') == nil then
        -- an object (it has methods), but not a thermostat: say which and what it lacks;
        -- a table of functions with a metatable (own getCurrent) stays a table of functions
        local missing = {}
        for _, m in ipairs({ 'getValue', 'getTarget', 'setSetpoint' }) do
            if type(fns[m]) ~= 'function' then missing[#missing + 1] = m end
        end
        local what = tostring(fns._objId or fns._name or 'the object')
        if fns._type then what = what .. ' (' .. tostring(fns._type) .. ')' end
        error(where .. ': ' .. what .. ' is not a thermostat: it has no ' .. table.concat(missing, ', ')
            .. '; pass a thermostat or a table {getCurrent, getTarget, setTarget?, ...}', 3)
    elseif type(fns) == 'table' then
        f = {}
        for k, v in pairs(fns) do
            if not THERMOSTAT_FNS[k] then
                error(where .. ': unknown key "' .. tostring(k) .. '" in fns (getCurrent, getTarget, setTarget, getState, getMode, setMode)', 3)
            end
            if type(v) ~= 'function' then error(where .. ': fns.' .. k .. ' must be a function', 3) end
            f[k] = v
        end
        if not f.getCurrent or not f.getTarget then error(where .. ': fns needs getCurrent and getTarget', 3) end
        if f.setMode and not opts.modes then error(where .. ': fns.setMode needs opts.modes (the modes it takes)', 3) end
        if opts.modes then
            if not f.setMode or not f.getMode then error(where .. ': opts.modes needs fns.getMode and fns.setMode', 3) end
            modes = thermostatModes(where, opts.modes)
            for i, m in ipairs(modes) do
                if not m.label then error(where .. ': opts.modes[' .. i .. '] needs a label', 3) end
            end
            getMode, setMode = f.getMode, f.setMode
        end
        f.setMode = nil
        if readonly then f.setTarget = nil end
    else
        if fns == nil then
            error(where .. ': no thermostat (nil): check the path in _:get(...), the object may not be imported', 3)
        end
        error(where .. ': fns must be {getCurrent, getTarget, setTarget?, getState?, getMode?} or a thermostat (RemoteThermostat), got ' .. type(fns), 3)
    end
    -- a readonly function locks and unlocks the buttons while the dashboard runs; readonly = true
    -- keeps the modes for the state line, without the switch
    if readonly or not modes then setMode = nil end
    if not modes then getMode = nil end
    return { id = id, type = 'thermostat', label = label, icon = icon or 'thermometer-half', fns = f,
        readonly = type(opts.readonly) == 'function' and opts.readonly or nil,
        modes = modes, getMode = getMode, setMode = setMode, objectModes = modes ~= nil and isThermostat(fns),
        min = min, max = max, step = opts.step or 0.5, unit = opts.unit or '°C', opts = opts }
end

-- A finite number from fn, nil before the first report; err when fn fails
local function thermostatRead(fn)
    if type(fn) ~= 'function' then return nil end
    local ok, v = pcall(fn)
    if not ok then return nil, __dash_error_text(v) end
    if type(v) == 'boolean' then return v and 1 or 0 end
    v = tonumber(v)
    if v ~= nil and v - v == 0 then return v end
end

-- opts.readonly as a function: true (or failing) locks the target and the modes
local function thermostatLocked(w)
    if not w.readonly then return false end
    local ok, ro = pcall(w.readonly)
    if not ok or ro then return true end
    return false
end

-- The mode the switch shows: a number or a string, nil before a report; err when getMode fails
local function thermostatMode(w)
    local ok, v = pcall(w.getMode)
    if not ok then return nil, errText(v) end
    if type(v) == 'number' and v - v == 0 then return v end
    if type(v) == 'string' and v ~= '' then return v end
end

-- The target may be written: there is setTarget, nothing locks it and the mode allows it: with modes
-- one not marked readonly (one not in the list does not); an object's own mode manual (0, or not known
-- yet), also while it is off; a failing getMode or readonly says no
local function thermostatCanSet(w)
    local fns = w.fns
    if type(fns.setTarget) ~= 'function' then return false end
    if thermostatLocked(w) then return false end
    if w.modes then
        local mode, err = thermostatMode(w)
        if err then return false end
        if mode ~= nil then
            local m = modeEntry(w.modes, mode)
            if m == nil or m.readonly then return false end
        end
        if not w.objectModes then return true end
    end
    if type(fns.getMode) ~= 'function' then return true end
    local mode, err = thermostatRead(fns.getMode)
    return err == nil and (mode == nil or mode == 0)
end

-- What the tile shows: {current, target, state, mode, set}, error when getCurrent or getTarget fails
local function thermostatState(w)
    local f = w.fns
    local cur, err1 = thermostatRead(f.getCurrent)
    local target, err2 = thermostatRead(f.getTarget)
    local e = { current = cur and math.floor(cur * 10 + 0.5) / 10, target = target,
        state = (thermostatRead(f.getState)), set = thermostatCanSet(w) }
    if w.modes then
        e.mode = (thermostatMode(w))
    else
        e.mode = (thermostatRead(f.getMode))
    end
    -- false, not nil: the page merges values, so a missing field would keep the last true
    if w.readonly then e.locked = thermostatLocked(w) end
    e.error = err1 or err2
    return e
end

-- ==========================================================================
-- Gauge: a value on an arc or a bar between min and max
-- ==========================================================================

local GAUGE_KEYS = { min = true, max = true, unit = true, decimals = true, style = true, thresholds = true,
    target = true, icon = true, disabled = true, visible = true, span = true, size = true, color = true, remote = true }
local GAUGE_COLORS = { accent = true, success = true, warning = true, danger = true, info = true, primary = true }

local function finite(v) return type(v) == 'number' and v - v == 0 end

-- A colour the page can use as is: a name it knows, #hex, rgb()/hsl()
local function gaugeColor(c)
    if type(c) ~= 'string' then return false end
    return GAUGE_COLORS[c] or c:match('^#%x%x%x%x?$') or c:match('^#%x%x%x%x%x%x$') or c:match('^#%x%x%x%x%x%x%x%x$')
        or c:match('^rgba?%([%d%.%%,%s/]+%)$') or c:match('^hsla?%([%d%.%%,%s/]+%)$') or false
end

local function gaugeWidget(id, label, getValue, opts)
    local where = 'section:gauge("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:gauge: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if type(getValue) ~= 'function' then error(where .. ': getValue must be a function, got ' .. type(getValue), 3) end
    if opts ~= nil and type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    opts = opts or {}
    for k in pairs(opts) do
        if not GAUGE_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k)
                .. '" (min, max, unit, decimals, style, thresholds, target, icon, disabled, visible, span, size, color, remote)', 3)
        end
    end
    for _, k in ipairs({ 'min', 'max' }) do
        if opts[k] ~= nil and not finite(opts[k]) then error(where .. ': opts.' .. k .. ' must be a number', 3) end
    end
    local min, max = opts.min or 0, opts.max or 100
    if min >= max then error(where .. ': opts.min must be below opts.max', 3) end
    checkDecimals('section:gauge', id, opts, 4)
    if opts.unit ~= nil and (type(opts.unit) ~= 'string' or #opts.unit > 8) then
        error(where .. ': opts.unit must be a short string such as "kW"', 3)
    end
    if opts.style ~= nil and opts.style ~= 'arc' and opts.style ~= 'bar' then
        error(where .. ': opts.style must be "arc" or "bar"', 3)
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    if opts.color ~= nil and not gaugeColor(opts.color) then
        error(where .. ': opts.color must be accent, success, warning, danger, info, primary, #hex, rgb() or hsl()', 3)
    end
    if opts.target ~= nil and not finite(opts.target) and type(opts.target) ~= 'function' then
        error(where .. ': opts.target must be a number or a function', 3)
    end
    local thresholds = {}
    if opts.thresholds ~= nil then
        local n = 0
        if type(opts.thresholds) == 'table' then for _ in pairs(opts.thresholds) do n = n + 1 end end
        if type(opts.thresholds) ~= 'table' or n ~= #opts.thresholds then
            error(where .. ': opts.thresholds must be a list of { value, color }', 3)
        end
        for i, t in ipairs(opts.thresholds) do
            if type(t) ~= 'table' or not finite(t[1]) then
                error(where .. ': threshold ' .. i .. ' must be { value, color } with a number value', 3)
            end
            if not gaugeColor(t[2]) then
                error(where .. ': threshold ' .. i .. ': colour must be accent, success, warning, danger, info, primary, #hex, rgb() or hsl()', 3)
            end
            if i > 1 and t[1] <= thresholds[i - 1].value then
                error(where .. ': thresholds must be in ascending order of value', 3)
            end
            thresholds[i] = { value = t[1], color = t[2] }
        end
    end
    return { id = id, type = 'gauge', label = label, icon = opts.icon or 'speedometer2', getValue = getValue,
        min = min, max = max, style = opts.style or 'arc', thresholds = thresholds, opts = opts }
end

-- A decimal numeral ("12", "-3.5", ".5"), not hex or other forms tonumber takes
local function decimalNumber(s)
    if s:match('^%s*[-+]?%d+%.?%d*%s*$') or s:match('^%s*[-+]?%.%d+%s*$') then return tonumber(s) end
end

-- Target functions that failed, logged once by "dashboard/widget"
local _gaugeLogged = {}

-- What the tile shows: {value, target, error}; nil is left out (a poll is the whole state, the page
-- reads a missing field as none), error when getValue fails or gives what is not a number
local function gaugeState(dashId, w)
    local e = {}
    local ok, v = pcall(w.getValue)
    if not ok then
        local okS, msg = pcall(__dash_error_text, v)
        e.error = okS and msg or 'getValue failed'
    else
        if type(v) == 'string' then v = decimalNumber(v) or v end
        if finite(v) then
            e.value = v
        elseif v ~= nil then
            local what = type(v) == 'number' and 'a number that is not finite' or type(v)
            e.error = 'section:gauge("' .. tostring(w.id) .. '"): getValue must return a finite number or nil, got ' .. what
        end
    end
    local t = w.opts.target
    if type(t) == 'function' then
        local okT, tv = pcall(t)
        if not okT then
            local key = tostring(dashId) .. '/' .. tostring(w.id)
            if not _gaugeLogged[key] then
                _gaugeLogged[key] = true
                local okS, msg = pcall(tostring, tv)
                Logger:getShared():warn("[DASHBOARD] Gauge target of '%s' failed: %s", key, okS and msg or '?')
            end
            tv = nil
        end
        if type(tv) == 'string' then tv = decimalNumber(tv) end
        if finite(tv) then e.target = tv end
    else
        e.target = t
    end
    return e
end

-- ==========================================================================
-- Colour temperature: a warm-to-cool slider in kelvin
-- ==========================================================================

local COLOR_TEMP_FNS = { getKelvin = true, setKelvin = true, isOn = true, switchOn = true, switchOff = true,
    getBrightness = true, setBrightness = true }
local COLOR_TEMP_KEYS = { min = true, max = true, step = true, unit = true, icon = true, disabled = true,
    visible = true, span = true, size = true, color = true, remote = true }
local COLOR_TEMP_MIN, COLOR_TEMP_MAX, COLOR_TEMP_STEP = 2700, 6500, 50

-- A number, or a string of decimal digits ("3000", not "0x10"); nil otherwise
local function decimalValue(v)
    if type(v) == 'string' then
        if not v:match('^%s*%-?%d+%.?%d*%s*$') then return nil end
        v = tonumber(v)
    end
    if type(v) == 'number' and v - v == 0 then return v end
end

-- An object with getColorTemp/setColorTemp (kelvin) as the widget's functions; the rest when it has them
local function colorTempObjectFns(o)
    local function m(name)
        if type(o[name]) == 'function' then return function(...) return o[name](o, ...) end end
    end
    return { getKelvin = m('getColorTemp'), setKelvin = m('setColorTemp'), isOn = m('isOn'),
        switchOn = m('switchOn'), switchOff = m('switchOff'),
        getBrightness = m('getBrightness'), setBrightness = m('setBrightness') }
end

-- opts.unit = "mired": the functions speak mireds, the widget kelvin (1e6 / x, rounded)
local function colorTempMired(f)
    local function conv(v)
        v = decimalValue(v)
        if v and v > 0 then return math.floor(1e6 / v + 0.5) end
    end
    local out = {}
    for k, v in pairs(f) do out[k] = v end
    local get, set = f.getKelvin, f.setKelvin
    out.getKelvin = function() return conv(get()) end
    out.setKelvin = function(k) return set(conv(k)) end
    return out
end

local function colorTempWidget(id, label, fns, opts)
    local where = 'section:colorTemp("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:colorTemp: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if opts ~= nil and type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    opts = opts or {}
    for k in pairs(opts) do
        if not COLOR_TEMP_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (min, max, step, unit, icon, disabled, visible, span, size, color, remote)', 3)
        end
    end
    for _, k in ipairs({ 'min', 'max', 'step' }) do
        local v = opts[k]
        if v ~= nil and (type(v) ~= 'number' or v - v ~= 0) then error(where .. ': opts.' .. k .. ' must be a number', 3) end
    end
    local min, max = opts.min or COLOR_TEMP_MIN, opts.max or COLOR_TEMP_MAX
    if min <= 0 then error(where .. ': opts.min must be above 0 K', 3) end
    if min >= max then error(where .. ': opts.min must be below opts.max', 3) end
    if opts.step ~= nil and opts.step <= 0 then error(where .. ': opts.step must be above 0', 3) end
    if opts.unit ~= nil and opts.unit ~= 'kelvin' and opts.unit ~= 'mired' then
        error(where .. ': opts.unit must be "kelvin" or "mired"', 3)
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    local f
    if type(fns) == 'table' and rawget(fns, 'getKelvin') == nil and type(fns.getColorTemp) == 'function' then
        if type(fns.setColorTemp) ~= 'function' then error(where .. ': the object has getColorTemp but no setColorTemp', 3) end
        f = colorTempObjectFns(fns)
    elseif type(fns) == 'table' then
        f = {}
        for k, v in pairs(fns) do
            if not COLOR_TEMP_FNS[k] then
                error(where .. ': unknown key "' .. tostring(k) .. '" in fns (getKelvin, setKelvin, isOn, switchOn, switchOff, getBrightness, setBrightness)', 3)
            end
            if type(v) ~= 'function' then error(where .. ': fns.' .. k .. ' must be a function', 3) end
            f[k] = v
        end
        if not f.getKelvin or not f.setKelvin then
            error(where .. ': fns needs getKelvin and setKelvin, or pass an object with getColorTemp/setColorTemp', 3)
        end
    else
        if fns == nil then error(where .. ': no light (nil): check the path in _:get(...), the object may not be imported', 3) end
        error(where .. ': fns must be {getKelvin, setKelvin, ...} or an object with getColorTemp/setColorTemp, got ' .. type(fns), 3)
    end
    if opts.unit == 'mired' then f = colorTempMired(f) end
    return { id = id, type = 'colorTemp', label = label, icon = opts.icon or 'lightbulb', fns = f,
        min = min, max = max, step = opts.step or COLOR_TEMP_STEP, opts = opts }
end

-- What the tile shows: {kelvin, on, brightness}; a failing function gives error, nothing else
local function colorTempState(w)
    local ok, res = pcall(function()
        local f = w.fns
        local e = {}
        local k = decimalValue(f.getKelvin())
        -- a reading out of min..max is shown as it is; the slider stops at its end
        if k and k > 0 then e.kelvin = math.floor(k + 0.5) end
        if f.getBrightness then
            local b = decimalValue(f.getBrightness())
            if b then e.brightness = math.floor(math.max(0, math.min(100, b)) + 0.5) end
        end
        if f.isOn then
            local on = f.isOn()
            if on ~= nil then e.on = on == true or (decimalValue(on) or 0) > 0 end
        elseif e.brightness then
            e.on = e.brightness > 0
        end
        return e
    end)
    if ok then return res end
    local okS, msg = pcall(tostring, res)
    return { error = okS and msg or 'error' }
end

-- ==========================================================================
-- Rooms from the house model (section:area, dash:floor)
-- ==========================================================================

-- Kinds that have a widget; a thermostat (climate) only through kinds, as switch and lock
local AREA_KINDS = { 'light', 'switch', 'dimmer', 'cover', 'temperature', 'humidity', 'lock', 'climate' }
local AREA_DEFAULT_KINDS = { 'light', 'dimmer', 'cover', 'temperature', 'humidity' }
local AREA_KEYS = { 'kinds', 'skip' }
local FLOOR_KEYS = { 'kinds', 'order', 'rooms', 'skip', 'titles', 'visible' }
local AREA_ID = 'area:'

local function isList(t, kind)
    if type(t) ~= 'table' then return false end
    for k, v in pairs(t) do
        if type(k) ~= 'number' or type(v) ~= kind then return false end
    end
    return true
end

local function has(list, v)
    for _, x in ipairs(list) do if x == v then return true end end
    return false
end

-- Checked options of section:area / dash:floor; errors name the module's line (level)
local function areaSpec(where, opts, keys, level)
    opts = opts or {}
    if type(opts) ~= 'table' then error(where .. ': options must be a table', level) end
    for k in pairs(opts) do
        if not has(keys, k) then
            error(where .. ': unknown option "' .. tostring(k) .. '" (' .. table.concat(keys, ', ') .. ')', level)
        end
    end
    if opts.kinds ~= nil then
        if not isList(opts.kinds, 'string') then error(where .. ': kinds expects a list of kinds', level) end
        for _, k in ipairs(opts.kinds) do
            if not has(AREA_KINDS, k) then
                error(where .. ': kind "' .. k .. '" has no widget (' .. table.concat(AREA_KINDS, ', ') .. ')', level)
            end
        end
    end
    if opts.skip ~= nil and not isList(opts.skip, 'string') then error(where .. ': skip expects a list of paths', level) end
    if opts.order ~= nil and not isList(opts.order, 'string') then error(where .. ': order expects a list of areas', level) end
    if opts.titles ~= nil and type(opts.titles) ~= 'table' then error(where .. ': titles expects { [area] = title }', level) end
    if opts.rooms ~= nil and type(opts.rooms) ~= 'boolean' then error(where .. ': rooms must be true or false', level) end
    if opts.visible ~= nil and type(opts.visible) ~= 'function' then error(where .. ': visible must be a function', level) end
    return { kinds = opts.kinds or AREA_DEFAULT_KINDS, skip = opts.skip, order = opts.order, titles = opts.titles or {},
        rooms = opts.rooms == true, visible = opts.visible }
end

-- nil stays nil: an unknown state is not off
local function isOn(v)
    if v == nil then return nil end
    local n = tonumber(v)
    return v == true or (n ~= nil and n > 0)
end

-- Paths already warned about: dashboard = true on a kind without a widget
local _noWidgetWarned = {}

-- A widget for an exposed object, or nil for a kind without one; off() also disables it (a room tile's)
local function areaWidget(h, id, off)
    local o, kind = h.object, h.type
    if type(o) ~= 'table' then return nil end
    local function m(name)
        if type(o[name]) == 'function' then return function(...) return o[name](o, ...) end end
    end
    local w = { id = id, label = h.options.name or h.path, _h = h,
        opts = { disabled = function() return h.options.readonly == true or (off ~= nil and off()) end } }
    local rgb = o._objId and type(o.setColor) == 'function' and type(o.getColor) == 'function'
    local dims = type(o.getBrightness) == 'function' and type(o.setBrightness) == 'function'
    local cct = type(o.getColorTemp) == 'function' and type(o.setColorTemp) == 'function'
    if (kind == 'light' or kind == 'dimmer') and rgb then
        w.type, w.icon, w.fns = 'color', 'palette', lightColorFns(o)
    elseif (kind == 'light' or kind == 'dimmer') and cct then
        w.type, w.icon, w.fns = 'colorTemp', 'lightbulb', colorTempObjectFns(o)
        w.min, w.max, w.step = COLOR_TEMP_MIN, COLOR_TEMP_MAX, COLOR_TEMP_STEP
    elseif kind == 'dimmer' or (kind == 'light' and dims) then
        w.type, w.icon = 'dimmer', 'lightbulb'
        w.fns = {
            get = function()
                if dims then return o:getBrightness() end
                local v = tonumber(h:getValue())
                return v and math.floor(v * 100 + 0.5)
            end,
            set = function(p) if dims then o:setBrightness(p) else o:setValue(p / 100) end end,
            switchOn = m('switchOn'), switchOff = m('switchOff'),
        }
    elseif kind == 'light' or kind == 'switch' or kind == 'lock' then
        w.type = 'toggle'
        w.icon = (kind == 'lock' and 'lock') or (kind == 'switch' and 'power') or 'lightbulb'
        w.getValue = function() return isOn(h:getValue()) end
        w.onToggle = function(v)
            -- a pulse switch (a gate) pulses through its handle, never stays on
            if h.options and h.options.pulse then
                if not h:setValue(v and 1 or 0) then error('cannot switch ' .. h.path) end
            elseif v and o.switchOn then o:switchOn()
            elseif not v and o.switchOff then o:switchOff()
            elseif o.setValue then o:setValue(v and 1 or 0)
            elseif not h:setValue(v and 1 or 0) then error('cannot switch ' .. h.path) end
        end
    elseif kind == 'cover' then
        w.type, w.icon = 'cover', 'window'
        -- a Grenton roller keeps its movement aside; without a position the state is the movement
        w.fns = { getPosition = m('getPosition'), getState = o._hasPosition and m('getState') or nil,
            open = m('open'), close = m('close'), stop = m('stop'), set = m('setPosition'),
            getTilt = m('getTilt'), setTilt = m('setTilt') }
    elseif kind == 'temperature' or kind == 'humidity' then
        w.type = 'status'
        w.icon = kind == 'temperature' and 'thermometer-half' or 'droplet'
        w.unit = kind == 'temperature' and '°C' or '%'
        w.getValue = function() return h:getValue() end
    elseif kind == 'climate' and isThermostat(o) then
        -- the expose options' range, as Home Assistant clamps a target; readonly disables the widget
        local min, max = tonumber(h.options.min) or THERMOSTAT_MIN, tonumber(h.options.max) or THERMOSTAT_MAX
        if min >= max then min, max = THERMOSTAT_MIN, THERMOSTAT_MAX end
        local step = tonumber(h.options.step)
        w.type, w.icon, w.fns = 'thermostat', 'thermometer-half', thermostatFns(o)
        w.modes, w.getMode, w.setMode = objectModes(o)
        w.objectModes = w.modes ~= nil
        w.min, w.max, w.step, w.unit = min, max, (step and step > 0) and step or 0.5, '°C'
    else
        if h.options.dashboard == true and not _noWidgetWarned[h.path] then
            _noWidgetWarned[h.path] = true
            Logger:getShared():warn("[DASHBOARD] %s: dashboard = true, but a %s has no widget (%s)",
                h.path, tostring(kind), table.concat(AREA_KINDS, ', '))
        end
        return nil
    end
    return w
end

local function escapeId(s)
    return (s:gsub('[^%w%._:%-]', function(c) return string.format('%%%02X', c:byte()) end))
end

-- A path in an id: other bytes as %XX, so two paths never give one id
local function idOf(path)
    return AREA_ID .. escapeId(path)
end

-- base, or base#2, #3... when taken
local function claimId(used, base)
    local id, n = base, 1
    while used[id] do n = n + 1; id = base .. '#' .. n end
    used[id] = true
    return id
end

-- Widgets of the devices in areas (on floor, when given); ids from the path, the same on every
-- read; "#n" only for the same device shown again
local function areaWidgets(spec, areas, used, floor, off)
    local E = ExposedObjects
    if not (E and E._inArea) then return {} end
    local out = {}
    for _, f in ipairs(E:_inArea(areas, { kinds = spec.kinds, skip = spec.skip, floor = floor, flag = 'dashboard' })) do
        local base = idOf(f.path)
        local id, n = base, 1
        while used[id] do n = n + 1; id = base .. '#' .. n end
        local w = areaWidget(f.handle, id, off)
        if w then
            used[id] = true
            out[#out + 1] = w
        end
    end
    return out
end

-- Temperature and humidity devices of a room (dashboard = false and skip leave them out)
local function roomSensors(spec, areas, floor)
    local E = ExposedObjects
    local out = { temperature = {}, humidity = {} }
    if not (E and E._inArea) then return out end
    for _, f in ipairs(E:_inArea(areas, { kinds = { 'temperature', 'humidity' }, skip = spec.skip, floor = floor, flag = 'dashboard' })) do
        local list = out[f.handle.type]
        if list then list[#list + 1] = f.handle end
    end
    return out
end

local function coverCall(c, name)
    if type(c[name]) ~= 'function' then return nil end
    local ok, v = pcall(c[name], c)
    if ok then return tonumber(v) end
end

-- Tilt only where the object has both methods and reports an angle
local function coverTilt(c)
    if type(c.getTilt) ~= 'function' or type(c.setTilt) ~= 'function' then return nil end
    return coverCall(c, 'getTilt')
end

-- A cover with a position (a Grenton roller without one has _hasPosition = false)
local function coverCanSet(c)
    return type(c.setPosition) == 'function' and c._hasPosition ~= false
end

-- Counts of covers by state; not moving and no position is unknown
local function coverCounts(readings)
    local s = { open = 0, moving = 0, closed = 0, unknown = 0 }
    for _, r in ipairs(readings) do
        if r.state == 1 or r.state == 2 then s.moving = s.moving + 1
        elseif r.position == nil then s.unknown = s.unknown + 1
        elseif r.position > 0 then s.open = s.open + 1
        else s.closed = s.closed + 1 end
    end
    return s
end

local function coverReading(c)
    return { position = coverCall(c, 'getPosition'), state = coverCall(c, 'getState') }
end

-- What a group tile shows: counts, the average position and tilt, whether a slider can set them
local function coversEntry(covers)
    local readings, posSum, posN, tiltSum, tiltN, canSet = {}, 0, 0, 0, 0, false
    for i, c in ipairs(covers) do
        local r = coverReading(c)
        readings[i] = r
        if r.position ~= nil then posSum = posSum + r.position; posN = posN + 1 end
        local t = coverTilt(c)
        if t ~= nil then tiltSum = tiltSum + t; tiltN = tiltN + 1 end
        if coverCanSet(c) then canSet = true end
    end
    local e = coverCounts(readings)
    if posN > 0 then e.position = math.floor(posSum / posN + 0.5) end
    if tiltN > 0 then e.tilt = math.floor(tiltSum / tiltN + 0.5) end
    e.set = canSet
    return e, readings
end

-- Series of commands by "dashboard/widget/move" and ".../tilt": the first now, the next ones
-- COVERS_SPACING_MS apart on timers; a new one of the same kind drops what is left of the old
local _coversRuns = {}
local function coversCancel(key)
    local prev = _coversRuns[key]
    if prev and prev.timer then TIMERS:clearTimer(prev.timer) end
    _coversRuns[key] = nil
end

-- stopIf() true before a later step (the widget got disabled) drops the rest
local function coversSeries(key, covers, fn, stopIf)
    coversCancel(key)
    local run = { timer = nil }
    _coversRuns[key] = run
    local function step(i)
        if _coversRuns[key] ~= run then return end
        run.timer = nil
        if i > 1 and stopIf and stopIf() then
            Logger:getShared():info("[DASHBOARD] '%s': disabled, %d covers not moved", key, #covers - i + 1)
            _coversRuns[key] = nil
            return
        end
        local ok, err = pcall(fn, covers[i])
        if not ok then Logger:getShared():warn("[DASHBOARD] '%s': cover %d: %s", key, i, tostring(err)) end
        if i >= #covers then
            _coversRuns[key] = nil
            return
        end
        local id = TIMERS:setTimeout(COVERS_SPACING_MS, function() step(i + 1) end)
        if not id or id < 0 then
            Logger:getShared():warn("[DASHBOARD] '%s': no timer, %d covers not moved", key, #covers - i)
            _coversRuns[key] = nil
            return
        end
        run.timer = id
    end
    if #covers > 0 then step(1) else _coversRuns[key] = nil end
end

-- ==========================================================================
-- Media player: artwork, title, artist, transport and volume
-- ==========================================================================

local PLAYER_KEYS = { icon = true, disabled = true, visible = true, span = true, size = true, color = true, remote = true }
local PLAYER_FNS = { 'getState', 'play', 'pause', 'next', 'previous', 'setVolume', 'setMute', 'on', 'off' }
local PLAYER_FN_SET = {}
for i = 1, #PLAYER_FNS do PLAYER_FN_SET[PLAYER_FNS[i]] = true end

-- A MusicCast device (@vclu/musiccast) by its methods, not the plugin's internals
local function isMusicCast(v)
    return type(v.getState) == 'function' and type(v.getTrack) == 'function'
        and type(v.setVolume) == 'function' and type(v.play) == 'function'
end

-- The device's methods as the player's functions; its getState mapped to the tile's
local function musicCastFns(dev)
    local fns = {
        getState = function()
            local s = dev:getState()
            if type(s) ~= 'table' then return s end
            local t = type(s.track) == 'table' and s.track or {}
            return { playing = s.playback == 'play', title = t.title, artist = t.artist, album = t.album,
                artwork = t.artwork, volume = s.volume, muted = s.mute, power = s.power, online = s.online }
        end,
    }
    for i = 2, #PLAYER_FNS do
        local name = PLAYER_FNS[i]
        if type(dev[name]) == 'function' then
            -- the device's methods take an optional callback after their arguments
            if name == 'setVolume' or name == 'setMute' then
                fns[name] = function(v) dev[name](dev, v) end
            else
                fns[name] = function() dev[name](dev) end
            end
        end
    end
    return fns
end

local function playerWidget(id, label, src, opts)
    local where = 'section:player("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:player: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if opts ~= nil and type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    opts = opts or {}
    for k in pairs(opts) do
        if not PLAYER_KEYS[k] then error(where .. ': unknown option "' .. tostring(k) .. '" (icon, disabled, visible, span, size, color, remote)', 3) end
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    if type(src) ~= 'table' then
        error(where .. ': src must be a MusicCast device or a table of functions {getState, play, pause, ...}, got ' .. type(src), 3)
    end
    local fns
    if isMusicCast(src) then
        fns = musicCastFns(src)
    else
        if type(src.getState) ~= 'function' then error(where .. ': src.getState must be a function returning the state', 3) end
        fns = {}
        for k, v in pairs(src) do
            if not PLAYER_FN_SET[k] then
                error(where .. ': unknown key "' .. tostring(k) .. '" in src (' .. table.concat(PLAYER_FNS, ', ') .. ')', 3)
            end
            if type(v) ~= 'function' then error(where .. ': src.' .. k .. ' must be a function', 3) end
        end
        -- by name: a plugin's table of functions is a handle, which pairs does not walk
        for _, name in ipairs(PLAYER_FNS) do
            if type(src[name]) == 'function' then fns[name] = src[name] end
        end
    end
    return { id = id, type = 'player', label = label, icon = opts.icon or 'music-note-beamed', fns = fns, opts = opts }
end

-- The controls the functions allow; a missing one hides its button
local function playerCapabilities(fns)
    local function has(k) return type(fns[k]) == 'function' end
    return { play = has('play'), pause = has('pause'), next = has('next'), previous = has('previous'),
        volume = has('setVolume'), mute = has('setMute'), power = has('on') and has('off') }
end

-- Text for the page: a string or a number, cut to a sane length (not mid-character)
local function playerText(v)
    if type(v) == 'number' then v = tostring(v) end
    if type(v) ~= 'string' or v == '' then return nil end
    if #v <= 300 then return v end
    v = v:sub(1, 300)
    -- drop a last UTF-8 character the cut left incomplete
    local i = #v
    while i > 1 and v:byte(i) >= 128 and v:byte(i) < 192 do i = i - 1 end
    local b = v:byte(i)
    local need = b >= 240 and 4 or b >= 224 and 3 or b >= 192 and 2 or 1
    if #v - i + 1 < need then v = v:sub(1, i - 1) end
    return v
end

-- The page sets it as an <img> src: only an absolute http(s) URL or media:<name>
local function playerArtwork(v, dashId, wid)
    if type(v) == 'string' and v:sub(1, 6) == 'media:' then
        local url = Dashboard._mediaUrl(v, dashId, wid)
        return url ~= '' and url or nil
    end
    if type(v) ~= 'string' or #v > 2048 or not v:lower():match('^https?://[^/%s]') or v:find('[%c%s"<>\\]') then
        return nil
    end
    return v
end

-- What the tile shows: {playing, title, artist, album, artwork, volume, muted, power, online}, or {error}
local function playerState(w, dashId)
    local ok, s = pcall(w.fns.getState)
    if not ok then return { error = __dash_error_text(s) } end
    if type(s) ~= 'table' then
        return { error = 'section:player("' .. tostring(w.id) .. '"): getState must return a table, got ' .. type(s) }
    end
    local function bool(v) if type(v) == 'boolean' then return v end end
    local vol = tonumber(s.volume)
    if vol and vol - vol == 0 then vol = math.floor(math.max(0, math.min(100, vol)) + 0.5) else vol = nil end
    return { playing = s.playing == true, title = playerText(s.title), artist = playerText(s.artist),
        album = playerText(s.album), artwork = playerArtwork(s.artwork, dashId, w.id), volume = vol,
        muted = bool(s.muted), power = bool(s.power), online = bool(s.online) }
end

-- ==========================================================================
-- Weather forecast: the next days and a chart of the next hours
-- ==========================================================================

local FORECAST_KEYS = { days = true, hours = true, unit = true, icon = true, disabled = true, visible = true,
    span = true, size = true, color = true, remote = true }

local function forecastWidget(id, label, src, opts)
    local where = 'section:forecast("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:forecast: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if opts ~= nil and type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    opts = opts or {}
    for k in pairs(opts) do
        if not FORECAST_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (days, hours, unit, icon, disabled, visible, span, size, color, remote)', 3)
        end
    end
    local function count(k, lo, hi)
        local v = opts[k]
        if v ~= nil and (type(v) ~= 'number' or v ~= math.floor(v) or v < lo or v > hi) then
            error(where .. ': opts.' .. k .. ' must be a whole number ' .. lo .. '-' .. hi, 4)
        end
    end
    count('days', 1, 7)
    count('hours', 0, 48)
    if opts.unit ~= nil and (type(opts.unit) ~= 'string' or #opts.unit > 8) then
        error(where .. ': opts.unit must be a short string such as "°C"', 3)
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    local fn
    if type(src) == 'function' then
        fn = src
    elseif type(src) == 'table' and type(src.getForecast) == 'function' then
        -- the Weather plugin (@vclu/weather): its getForecast gives the same table
        fn = function() return src:getForecast() end
    else
        error(where .. ': src must be a function returning { days, hours } or the Weather plugin (Plugin.getPlugin("@vclu/weather")), got ' .. type(src), 3)
    end
    return { id = id, type = 'forecast', label = label, icon = opts.icon or 'cloud-sun', fn = fn, opts = opts }
end

-- A finite number rounded to one decimal, or nil
local function round1(v)
    v = tonumber(v)
    if not v or v - v ~= 0 then return nil end
    return math.floor(v * 10 + 0.5) / 10
end

-- A Bootstrap icon name from the data; anything else is a cloud
local function forecastIcon(v)
    if type(v) == 'string' and #v <= 40 and v:match('^[%w%-]+$') then return v end
    return 'cloud'
end

-- What the tile shows: {days, hours, updated}, {none = true} before the first fetch, or {error}
local function forecastState(w)
    local ok, f = pcall(w.fn)
    if not ok then return { error = __dash_error_text(f) } end
    if f == nil then return { none = true } end
    if type(f) ~= 'table' then
        return { error = 'section:forecast("' .. tostring(w.id) .. '"): src must return a table or nil, got ' .. type(f) }
    end
    local today = datetime.now().date
    local days = {}
    for i, d in ipairs(type(f.days) == 'table' and f.days or {}) do
        if type(d) == 'table' and type(d.date) == 'string' and d.date:match('^%d%d%d%d%-%d%d%-%d%d$') and d.date >= today then
            local pop = tonumber(d.pop)
            -- 0..1 is a fraction; above 1 it is a percent already
            if pop and pop - pop == 0 then
                pop = math.floor(math.max(0, math.min(100, pop > 1 and pop or pop * 100)) + 0.5)
            else
                pop = nil
            end
            local rain = round1(d.rain)
            days[#days + 1] = { date = d.date, icon = forecastIcon(d.iconName or d.icon), min = round1(d.min),
                max = round1(d.max), rain = rain and math.max(0, rain), pop = pop }
        end
    end
    table.sort(days, function(a, b) return a.date < b.date end)
    for i = #days, (w.opts.days or 5) + 1, -1 do days[i] = nil end

    -- the current hour and limit-1 after it: exactly limit points of hourly data
    local hours = {}
    local limit = w.opts.hours or 24
    local now = math.floor(__go_time_ms() / 1000)
    for i, h in ipairs(limit > 0 and type(f.hours) == 'table' and f.hours or {}) do
        local at = type(h) == 'table' and tonumber(h.at)
        if at and at - at == 0 and at > now - 3600 and at <= now + (limit - 1) * 3600 then
            local rain = round1(h.rain)
            hours[#hours + 1] = { at = math.floor(at), temp = round1(h.temp), rain = rain and math.max(0, rain) or 0 }
        end
    end
    table.sort(hours, function(a, b) return a.at < b.at end)

    local updated = tonumber(f.updated)
    return { days = days, hours = hours, updated = updated and updated - updated == 0 and math.floor(updated) or nil }
end

-- ==========================================================================
-- Table: rows from a function, columns from opts
-- ==========================================================================

local TABLE_KEYS = { columns = true, sort = true, desc = true, limit = true, color = true, icon = true,
    disabled = true, visible = true, span = true, size = true, remote = true }
local TABLE_COLUMN_KEYS = { key = true, label = true, unit = true, decimals = true, align = true }
-- rows sent to the page at most, whatever limit says
local TABLE_MAX_ROWS = 200

local function tableWidget(id, label, rows, opts)
    local where = 'section:table("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:table: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if type(rows) ~= 'function' then error(where .. ': rows must be a function returning a list of rows, got ' .. type(rows), 3) end
    if type(opts) ~= 'table' then error(where .. ': opts with columns is required', 3) end
    for k in pairs(opts) do
        if not TABLE_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (' .. quoted(TABLE_KEYS) .. ')', 3)
        end
    end
    if type(opts.columns) ~= 'table' or #opts.columns == 0 then
        error(where .. ': opts.columns must be a list of { key, label, unit?, decimals?, align? }', 3)
    end
    local columns, seen = {}, {}
    for i, c in ipairs(opts.columns) do
        local at = where .. ': column ' .. i
        if type(c) ~= 'table' then error(at .. ' must be a table', 3) end
        for k in pairs(c) do
            if not TABLE_COLUMN_KEYS[k] then
                error(at .. ': unknown key "' .. tostring(k) .. '" (' .. quoted(TABLE_COLUMN_KEYS) .. ')', 3)
            end
        end
        if type(c.key) ~= 'string' or c.key == '' then error(at .. ': key must be a non-empty string', 3) end
        if seen[c.key] then error(at .. ': key "' .. c.key .. '" is used twice', 3) end
        seen[c.key] = true
        if c.label ~= nil and type(c.label) ~= 'string' then error(at .. ': label must be a string', 3) end
        if c.unit ~= nil and (type(c.unit) ~= 'string' or #c.unit > 8) then
            error(at .. ': unit must be a short string such as "°C"', 3)
        end
        local d = c.decimals
        if d ~= nil and (type(d) ~= 'number' or d % 1 ~= 0 or d < 0 or d > 6) then
            error(at .. ': decimals must be a whole number 0-6', 3)
        end
        if c.align ~= nil and c.align ~= 'left' and c.align ~= 'right' then
            error(at .. ': align must be "left" or "right"', 3)
        end
        columns[i] = { key = c.key, label = c.label or c.key, unit = c.unit, decimals = d, align = c.align }
    end
    if opts.sort ~= nil and not seen[opts.sort] then
        error(where .. ': opts.sort must be the key of a column, got ' .. tostring(opts.sort), 3)
    end
    if opts.desc ~= nil and type(opts.desc) ~= 'boolean' then error(where .. ': opts.desc must be a boolean', 3) end
    if opts.desc and opts.sort == nil then error(where .. ': opts.desc needs opts.sort', 3) end
    local n = opts.limit
    if n ~= nil and (type(n) ~= 'number' or n % 1 ~= 0 or n < 1 or n > TABLE_MAX_ROWS) then
        error(where .. ': opts.limit must be a whole number 1-' .. TABLE_MAX_ROWS, 3)
    end
    if opts.color ~= nil and type(opts.color) ~= 'function' then
        error(where .. ': opts.color must be a function(row, key) -> colour or nil', 3)
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    return { id = id, type = 'table', label = label, icon = opts.icon or 'table', fn = rows, columns = columns, opts = opts }
end

-- ==========================================================================
-- Widgets with their own state: a text input, an editable list (small apps: a shopping list),
-- a CLU's event scheduler
-- ==========================================================================

local TextW = {}
-- In a function of its own, as the scheduler below: the chunk is at Lua's limit of registers
;(function()
TextW.INPUT_KEYS = { placeholder = true, button = true, maxLength = true, disabled = true, visible = true, span = true,
    remote = true }
TextW.LIST_KEYS = { onToggle = true, onDelete = true, onAdd = true, onEdit = true, placeholder = true, empty = true, icon = true,
    maxItems = true, maxLength = true, disabled = true, visible = true, span = true, remote = true }
TextW.TEXT_MAX = 1000
TextW.LIST_MAX_ITEMS = 1000
end)()

-- The event scheduler widget: the rules of a CLU's EventScheduler (RemoteEventScheduler). In a
-- function of its own: the chunk is at Lua's limit of constants and registers.
;(function()
TextW.SCHEDULER_KEYS = { span = true, visible = true, disabled = true, remote = true }

function TextW.schedulerWidget(id, label, obj, opts)
    local where = 'section:eventScheduler("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:eventScheduler: id must be a non-empty string', 3) end
    if obj == nil then
        error(where .. ': no event scheduler (nil): check the path in _:get(...), the object may not be imported', 3)
    end
    if type(obj) ~= 'table' or getmetatable(obj) ~= RemoteEventScheduler then
        error(where .. ': expected an event scheduler (RemoteEventScheduler), got ' .. type(obj), 3)
    end
    opts = opts or {}
    if type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    for k in pairs(opts) do
        if not TextW.SCHEDULER_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (' .. quoted(TextW.SCHEDULER_KEYS) .. ')', 3)
        end
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    return { id = id, type = 'event_scheduler', label = label, icon = 'clock', obj = obj, opts = opts }
end

-- What the widget shows of its scheduler: the rules as read (none yet: loading), the next and the
-- just-fired rule by id, whether it runs, and whether this viewer may change it.
function TextW.schedulerState(w, readonly)
    local o = w.obj
    local entry = { max = RemoteEventScheduler.MAX_RULES, readonly = readonly or o:isReadOnly() }
    entry.running = o:isRunning()
    local rules = o:getRules()
    if not rules then
        -- read but no list (no answer, or not a rule list): unknown, not loading
        if o._readAt then entry.error = 'no rule list from the CLU' else entry.loading = true end
        return entry
    end
    local list = {}
    for i, r in ipairs(rules) do
        list[i] = { id = r.id, enabled = r.enabled, hour = r.hour, minute = r.minute, days = r.days, rule = r.rule }
    end
    entry.rules, entry.count = list, #list
    local n, c = o:getNextRule(), o:getCurrentRule()
    entry.next = n and n.id or nil
    entry.nextIn = n and TextW.daysUntil(n) or nil
    entry.current = c and c.id or nil
    return entry
end

-- Whole days from the house's today to the rule's next run (0 today .. 7 the same day next week);
-- nil for a rule without a time
function TextW.daysUntil(r)
    if not r.hour or not r.minute then return nil end
    local now = datetime.now()
    local today = (now.weekday + 6) % 7 -- 0 Monday, as the rule's days
    local later = r.hour * 60 + r.minute > now.hour * 60 + now.minute
    local on = {}
    for _, d in ipairs(r.days or { 0, 1, 2, 3, 4, 5, 6 }) do on[d] = true end
    for k = 0, 7 do
        if (k > 0 or later) and on[(today + k) % 7] then return k end
    end
    return nil
end

-- A whole number lo..hi, or nil
function TextW.whole(v, lo, hi)
    v = tonumber(v)
    if not v or v ~= math.floor(v) or v < lo or v > hi then return nil end
    return v
end

-- add's value { hour, minute, days } as the rule's text; days nil or all seven: every day
function TextW.schedulerRule(v)
    if type(v) ~= 'table' then return nil, 'value expected as { hour, minute, days }' end
    local hour, minute = TextW.whole(v.hour, 0, 23), TextW.whole(v.minute, 0, 59)
    if not hour then return nil, 'hour is 0-23, got ' .. tostring(v.hour) end
    if not minute then return nil, 'minute is 0-59, got ' .. tostring(v.minute) end
    local days = '*'
    if v.days ~= nil then
        if type(v.days) ~= 'table' then return nil, 'days expected as a list of 0-6' end
        local seen, list = {}, {}
        for _, d in ipairs(v.days) do
            local n = TextW.whole(d, 0, 6)
            if not n then return nil, 'a day of the week is 0-6, got ' .. tostring(d) end
            if not seen[n] then seen[n] = true; list[#list + 1] = n end
        end
        if #list == 0 then return nil, 'choose at least one day' end
        table.sort(list)
        if #list < 7 then days = table.concat(list, ',') end
    end
    return minute .. ' ' .. hour .. ' * * ' .. days
end

-- An event scheduler widget's add, delete, enable, disable, start and stop: the dashboard's
-- checks are done; a refusal has its HTTP status and the scheduler's reason.
function TextW.schedulerAction(w, action, value, ctx)
    local function fail(status, msg) return JSON.encode({ error = msg, status = status }) end
    local o = w.obj
    if o:isReadOnly() then return fail(403, 'readonly') end
    if type(ctx.valueJSON) == 'string' then
        local ok, v = pcall(JSON.decode, ctx.valueJSON)
        if ok then value = v end
    end
    local ok, why
    if action == 'add' then
        local text, bad = TextW.schedulerRule(value)
        if not text then return fail(400, bad) end
        ok, why = o:addRule(text)
    elseif action == 'delete' or action == 'enable' or action == 'disable' then
        local id = type(value) == 'table' and TextW.whole(value.id, 1, RemoteEventScheduler.MAX_RULES)
        if not id then return fail(400, 'value expected as { id } with a rule id 1-' .. RemoteEventScheduler.MAX_RULES) end
        ok, why = o[action .. 'Rule'](o, id)
    elseif action == 'start' or action == 'stop' then
        ok, why = o[action](o)
    else
        return fail(400, 'Invalid action for event_scheduler (add, delete, enable, disable, start, stop)')
    end
    if not ok then return fail(400, tostring(why)) end
    return JSON.encode({ success = true })
end
end)()

-- The week tile on a CLU's scheduler (RemoteScheduler): the same answers as a calendar's
-- schedule, and running with start and stop
;(function()
local function clean(e) return (tostring(e):gsub('^[^\n]-:%d+: ', '')) end

-- Values: the value now and the next change as text, the version, running, readonly, and how
-- the last write ended (write = { id, ok, why }; ok nil while it is on its way)
function TextW.cluWeekState(o)
    local lw = o._lastWrite
    local write = lw and { id = lw.id, ok = lw.ok, why = lw.why } or nil
    local ok, wk = pcall(o.week, o)
    if not ok then return { error = clean(wk), version = o._version > 0 and o._version or nil, write = write } end
    local entry = { version = wk.version, running = wk.running, readonly = o:isReadOnly() or nil, write = write }
    local now = o:getValue()
    if now == nil then entry.value = '…' return entry end
    entry.now = o:_text(now)
    local text = entry.now
    local n = o:nextChange()
    if n then
        local at = datetime.fromTimestamp(n.at)
        local fmt = datetime.format(at, '2006-01-02') == datetime.format(datetime.now(), '2006-01-02') and '15:04' or '02.01 15:04'
        text = text .. ' → ' .. n.value .. ' ' .. datetime.format(at, fmt)
    end
    entry.value = text
    return entry
end

-- /schedule: the week for this viewer (editable: the dashboard lets them and the object is not read-only)
function TextW.cluWeek(o, may)
    local ok, wk = pcall(o.week, o)
    if not ok then return JSON.encode({ error = clean(wk), status = 404 }) end
    wk.editable = may and not o:isReadOnly()
    wk.now = o:getValue() ~= nil and o:_text(o:getValue()) or nil
    wk.zone = __go_calendar_zone()
    return JSON.encode(wk)
end

-- set { week, version }, start and stop; every answer has its HTTP status
function TextW.cluWeekAction(o, action, valueJSON, may)
    local function fail(status, msg, extra)
        local out = extra or {}
        out.error, out.status = msg, status
        return JSON.encode(out)
    end
    if action ~= 'set' and action ~= 'start' and action ~= 'stop' then
        return fail(400, 'Invalid action for a CLU scheduler (set, start, stop)')
    end
    if o:isReadOnly() then return fail(403, 'readonly') end
    if not may then return fail(403, 'not allowed to edit this schedule') end
    if action ~= 'set' then
        local ok, why = o[action](o)
        if not ok then return fail(400, tostring(why)) end
        return JSON.encode({ success = true })
    end
    local value
    if type(valueJSON) == 'string' then
        local ok, v = pcall(JSON.decode, valueJSON)
        if ok then value = v end
    end
    if type(value) ~= 'table' or type(value.version) ~= 'number' then return fail(400, 'value expected as { week, version }') end
    local ok, wk = pcall(o.week, o)
    if not ok then return fail(404, clean(wk)) end
    if value.version ~= wk.version then return fail(409, 'the week changed', { week = wk }) end
    local sent, res = pcall(o.setWeek, o, value.week, { version = value.version })
    if not sent and tostring(res):find(RemoteScheduler.BUSY, 1, true) then return fail(409, 'the week changed', { week = wk }) end
    if not sent then return fail(400, clean(res)) end
    return JSON.encode({ success = true, value = { version = res, write = o._lastWrite and o._lastWrite.id } })
end
end)()

-- The options both share: a whitelist, placeholder, maxLength (1-1000, default 200), disabled
function TextW.textOpts(where, opts, keys)
    for k in pairs(opts) do
        if not keys[k] then error(where .. ': unknown option "' .. tostring(k) .. '" (' .. quoted(keys) .. ')', 4) end
    end
    if opts.placeholder ~= nil and type(opts.placeholder) ~= 'string' then error(where .. ': opts.placeholder must be a string', 4) end
    local n = opts.maxLength
    if n ~= nil and (type(n) ~= 'number' or n % 1 ~= 0 or n < 1 or n > TextW.TEXT_MAX) then
        error(where .. ': opts.maxLength must be a whole number 1-' .. TextW.TEXT_MAX, 4)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 4) end
    return n or 200
end

local function inputWidget(id, label, icon, onSubmit, opts)
    local where = 'section:input("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:input: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if icon ~= nil and (type(icon) ~= 'string' or not icon:match('^[%w%-]+$')) then
        error(where .. ': icon must be a Bootstrap icon name (letters, digits and -) or nil', 3)
    end
    if type(onSubmit) ~= 'function' then error(where .. ': onSubmit must be a function(text), got ' .. type(onSubmit), 3) end
    if opts == nil then opts = {} end
    if type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    local max = TextW.textOpts(where, opts, TextW.INPUT_KEYS)
    if opts.button ~= nil and type(opts.button) ~= 'string' then error(where .. ': opts.button must be a string', 3) end
    return { id = id, type = 'input', label = label, icon = icon or 'input-cursor-text', onSubmit = onSubmit,
        maxLength = max, opts = opts }
end

local function listWidget(id, label, getItems, opts)
    local where = 'section:list("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:list: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if type(getItems) ~= 'function' then error(where .. ': getItems must be a function returning a list of items, got ' .. type(getItems), 3) end
    if opts == nil then opts = {} end
    if type(opts) ~= 'table' then error(where .. ': opts must be a table', 3) end
    local max = TextW.textOpts(where, opts, TextW.LIST_KEYS)
    for _, k in ipairs({ 'onToggle', 'onDelete', 'onAdd', 'onEdit' }) do
        if opts[k] ~= nil and type(opts[k]) ~= 'function' then error(where .. ': opts.' .. k .. ' must be a function', 3) end
    end
    if opts.empty ~= nil and type(opts.empty) ~= 'string' then error(where .. ': opts.empty must be a string', 3) end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    local n = opts.maxItems
    if n ~= nil and (type(n) ~= 'number' or n % 1 ~= 0 or n < 1 or n > TextW.LIST_MAX_ITEMS) then
        error(where .. ': opts.maxItems must be a whole number 1-' .. TextW.LIST_MAX_ITEMS, 3)
    end
    return { id = id, type = 'list', label = label, icon = opts.icon or 'list-check', fn = getItems,
        maxItems = n or 100, maxLength = max, opts = opts }
end

-- The list's reading and actions, in a function of their own too (registers)
;(function()
-- getItems() checked: {list = items as given, shown = what the page gets, total} or {error}
function TextW.listRead(w)
    local where = 'section:list("' .. tostring(w.id) .. '")'
    local ok, list = pcall(w.fn)
    if not ok then return { error = __dash_error_text(list) } end
    if list == nil then list = {} end
    if type(list) ~= 'table' then return { error = where .. ': getItems must return a list, got ' .. type(list) } end
    local n, keys = 0, 0
    for _ in ipairs(list) do n = n + 1 end
    for _ in pairs(list) do keys = keys + 1 end
    if keys ~= n then return { error = where .. ': getItems must return a list (keys 1..n without holes)' } end
    local shown, seen = {}, {}
    for i, it in ipairs(list) do
        local at = where .. ': item ' .. i
        if type(it) ~= 'table' then return { error = at .. ' must be a table, got ' .. type(it) } end
        local idv = it.id
        if not (type(idv) == 'string' or (type(idv) == 'number' and idv - idv == 0)) then
            return { error = at .. ': id must be a string or a number' }
        end
        local key = tostring(idv)
        if seen[key] then return { error = at .. ': id "' .. key .. '" is used twice' } end
        seen[key] = true
        if type(it.label) ~= 'string' then return { error = at .. ': label must be a string' } end
        if it.done ~= nil and type(it.done) ~= 'boolean' then return { error = at .. ': done must be a boolean or nil' } end
        if it.note ~= nil and type(it.note) ~= 'string' then return { error = at .. ': note must be a string or nil' } end
        if i <= w.maxItems then
            shown[i] = { id = idv, label = it.label, done = it.done == true, note = it.note }
        end
    end
    return { list = list, shown = shown, total = n }
end

-- What a poll sends: {items, total} or {error}
function TextW.listState(w)
    local r = TextW.listRead(w)
    if r.error then return { error = r.error } end
    return { items = r.shown, total = r.total }
end

-- Text from the page: control characters as spaces, trimmed; nil and why when refused
function TextW.textValue(w, value)
    if type(value) ~= 'string' then return nil, 'Value must be text' end
    local s = value:gsub('%c', ' '):match('^%s*(.-)%s*$')
    if s == '' then return nil, 'Empty text' end
    -- characters, not bytes: a UTF-8 continuation byte is not one
    local _, chars = s:gsub('[^\128-\191]', '')
    if chars > w.maxLength then return nil, 'Text longer than ' .. w.maxLength .. ' characters' end
    return s
end

-- onSubmit/onAdd/onEdit: false or nil with a message refuses (the message under the field), a string is a toast
function TextW.submitText(fn, ...)
    local ok, ret, msg = pcall(fn, ...)
    if not ok then return { error = __dash_error_text(ret), field = true } end
    if ret == false or (ret == nil and msg ~= nil) then
        return { error = msg ~= nil and tostring(msg) or 'Not accepted', field = true }
    end
    local result = { success = true }
    if type(ret) == 'string' then result.message = ret end
    return result
end

-- A list's action: add, or toggle/delete/edit of an item getItems() gives now; the answer as a table
function TextW.listAction(widget, action, value)
    local result
    if action == 'add' then
        if type(widget.opts.onAdd) ~= 'function' then return { error = 'No onAdd function' } end
        local text, why = TextW.textValue(widget, value)
        if not text then return { error = why, field = true } end
        result = TextW.submitText(widget.opts.onAdd, text)
    elseif action == 'toggle' or action == 'delete' or action == 'edit' then
        local name = action == 'toggle' and 'onToggle' or action == 'delete' and 'onDelete' or 'onEdit'
        local fn = widget.opts[name]
        if type(fn) ~= 'function' then return { error = 'No ' .. name .. ' function' } end
        local key = type(value) == 'table' and value.id
        if type(key) == 'number' then key = tostring(key) end
        if type(key) ~= 'string' then return { error = 'Value must be {id}' } end
        local done = type(value) == 'table' and value.done
        if action == 'toggle' and type(done) ~= 'boolean' then return { error = 'Value must be {id, done}' } end
        local text, why
        if action == 'edit' then
            if type(value.text) ~= 'string' then return { error = 'Value must be {id, text}' } end
            text, why = TextW.textValue(widget, value.text)
            if not text then return { error = why, field = true } end
        end
        -- the id must be one getItems() gives now; the callback gets it as getItems gave it
        local items = TextW.listRead(widget)
        if items.error then return { error = items.error } end
        local itemId
        for _, it in ipairs(items.list) do
            if tostring(it.id) == key then itemId = it.id; break end
        end
        if itemId == nil then return { error = 'Unknown item' } end
        if action == 'edit' then
            result = TextW.submitText(fn, itemId, text)
        else
            local ok, ret
            if action == 'toggle' then ok, ret = pcall(fn, itemId, done) else ok, ret = pcall(fn, itemId) end
            if not ok then return { error = tostring(ret) } end
            result = { success = true }
            if type(ret) == 'string' then result.message = ret end
        end
    else
        return { error = 'Invalid action for list' }
    end
    -- the list as it is now, so the page shows the change without waiting for a poll
    if result.success then
        local st = TextW.listState(widget)
        result.items, result.total = st.items, st.total
    end
    return result
end
end)()

-- ==========================================================================
-- Energy flow: PV, grid, battery and home with the power between them
-- ==========================================================================

local ENERGY_KEYS = { pv = true, grid = true, battery = true, batterySoc = true, home = true, unit = true,
    invert = true, today = true, icon = true, disabled = true, visible = true, span = true, remote = true }
local ENERGY_SOURCES = { 'pv', 'grid', 'battery', 'batterySoc', 'home' }
local ENERGY_INVERT = { grid = true, battery = true }
local ENERGY_TODAY = { pv = 'pv', grid_import = 'grid', grid_export = 'grid', home = 'home' }
-- the lines between nodes; a positive power flows from the first to the second
local ENERGY_FLOWS = { { 'pv', 'home' }, { 'pv', 'grid' }, { 'pv', 'battery' },
    { 'grid', 'home' }, { 'grid', 'battery' }, { 'battery', 'home' } }

local function energyWidget(id, label, opts)
    local where = 'section:energy("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:energy: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(where .. ': label must be a string', 3) end
    if type(opts) ~= 'table' then error(where .. ': opts must be a table with pv, grid, battery or home', 3) end
    for k in pairs(opts) do
        if not ENERGY_KEYS[k] then
            error(where .. ': unknown option "' .. tostring(k) .. '" (pv, grid, battery, batterySoc, home, unit, invert, today, icon, disabled, visible, span, remote)', 3)
        end
    end
    for i, k in ipairs(ENERGY_SOURCES) do
        if opts[k] ~= nil and type(opts[k]) ~= 'function' then
            error(where .. ': opts.' .. k .. ' must be a function, got ' .. type(opts[k]), 3)
        end
    end
    if not opts.pv and not opts.grid and not opts.battery then
        error(where .. ': give at least one of opts.pv, opts.grid, opts.battery', 3)
    end
    if opts.batterySoc and not opts.battery then error(where .. ': opts.batterySoc needs opts.battery', 3) end
    if opts.unit ~= nil and opts.unit ~= 'W' and opts.unit ~= 'kW' then
        error(where .. ': opts.unit must be "W" or "kW" (what the functions return)', 3)
    end
    if opts.invert ~= nil then
        if type(opts.invert) ~= 'table' then error(where .. ': opts.invert must be a table such as { grid = true }', 3) end
        for k, v in pairs(opts.invert) do
            if not ENERGY_INVERT[k] then error(where .. ': opts.invert: unknown key "' .. tostring(k) .. '" (grid, battery)', 3) end
            if type(v) ~= 'boolean' then error(where .. ': opts.invert.' .. k .. ' must be true or false', 3) end
        end
    end
    if opts.today ~= nil then
        if type(opts.today) ~= 'table' then error(where .. ': opts.today must be a table of functions', 3) end
        for k, v in pairs(opts.today) do
            if not ENERGY_TODAY[k] then
                error(where .. ': opts.today: unknown key "' .. tostring(k) .. '" (pv, grid_import, grid_export, home)', 3)
            end
            if type(v) ~= 'function' then error(where .. ': opts.today.' .. k .. ' must be a function', 3) end
            if k ~= 'home' and not opts[ENERGY_TODAY[k]] then
                error(where .. ': opts.today.' .. k .. ' needs opts.' .. ENERGY_TODAY[k], 3)
            end
        end
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    if opts.span ~= nil and (type(opts.span) ~= 'number' or opts.span % 1 ~= 0 or opts.span < 1 or opts.span > 6) then
        error(where .. ': opts.span must be a whole number 1-6', 3)
    end
    local nodes = {}
    for i, k in ipairs({ 'pv', 'grid', 'battery', 'home' }) do
        if opts[k] or k == 'home' then nodes[#nodes + 1] = k end
    end
    local today = {}
    for i, k in ipairs({ 'pv', 'grid_import', 'grid_export', 'home' }) do
        if opts.today and opts.today[k] then today[#today + 1] = k end
    end
    return { id = id, type = 'energy', label = label, icon = opts.icon or 'lightning-charge', opts = opts,
        nodes = nodes, today = today, scale = opts.unit == 'kW' and 1000 or 1 }
end

-- A reading as a finite number (a decimal string counts, "1,5" too), nil without one, or nil and the error
local function energyRead(fn)
    local ok, v = pcall(fn)
    if not ok then
        local okS, msg = pcall(tostring, v)
        return nil, okS and msg or 'error'
    end
    if v == nil then return nil end
    if type(v) == 'string' and v:match('^%s*%-?%d+,%d+%s*$') then v = v:gsub(',', '.') end
    if type(v) == 'string' and (v:match('^%s*%-?%d+%.?%d*%s*$') or v:match('^%s*%-?%.%d+%s*$')) then v = tonumber(v) end
    if type(v) ~= 'number' then return nil, 'expected a number, got ' .. type(v) end
    if v ~= v or v - v ~= 0 then return nil, 'expected a finite number, got ' .. tostring(v) end
    return v
end

local function roundTo(v, places)
    local m = 10 ^ places
    return math.floor(v * m + 0.5) / m
end

-- What the tile shows: each node's power in W ({power}, {none} or {error}), the battery's SoC,
-- the power on each line between nodes, and the kWh of today
local function energyState(w)
    local opts, where = w.opts, 'section:energy("' .. tostring(w.id) .. '"): '
    local nodes, power, known = {}, {}, true
    for i, k in ipairs({ 'pv', 'grid', 'battery', 'home' }) do
        if opts[k] then
            local v, err = energyRead(opts[k])
            if err then
                nodes[k] = { error = where .. k .. ': ' .. err }
            elseif v == nil then
                nodes[k] = { none = true }
            else
                v = v * w.scale
                if k == 'pv' or k == 'home' then v = math.max(0, v) end
                if opts.invert and opts.invert[k] then v = -v end
                power[k] = roundTo(v, 0)
                nodes[k] = { power = power[k] }
            end
            -- PV without a reading (an inverter asleep at night) counts as 0; an error does not
            if power[k] == nil and k ~= 'home' and not (k == 'pv' and nodes.pv.none) then known = false end
        end
    end
    -- home from the balance, unknown when grid or battery is
    if not opts.home then
        if known then
            power.home = math.max(0, (power.pv or 0) + (power.grid or 0) - (power.battery or 0))
            nodes.home = { power = power.home, computed = true }
        else
            nodes.home = { none = true, computed = true }
        end
    end
    if opts.batterySoc then
        local v, err = energyRead(opts.batterySoc)
        if err then
            nodes.battery.socError = where .. 'batterySoc: ' .. err
        elseif v ~= nil then
            nodes.battery.soc = roundTo(math.max(0, math.min(100, v)), 0)
        end
    end

    -- PV goes to the battery first, then out to the grid, the rest to the home; a discharging
    -- battery feeds the home, what it gives beyond that goes to the grid
    local pv, grid, bat = power.pv or 0, power.grid or 0, power.battery or 0
    local import, export = math.max(grid, 0), math.max(-grid, 0)
    local charge, discharge = math.max(bat, 0), math.max(-bat, 0)
    local pvBattery = math.min(pv, charge)
    local pvGrid = math.min(pv - pvBattery, export)
    local batteryGrid = math.min(discharge, export - pvGrid)
    local gridBattery = math.min(import, charge - pvBattery)
    local f = {
        pv_home = pv - pvBattery - pvGrid,
        pv_grid = pvGrid,
        pv_battery = pvBattery,
        grid_home = import - gridBattery,
        grid_battery = gridBattery - batteryGrid,
        battery_home = discharge - batteryGrid,
    }
    -- a measured home: the lines into it scaled to what it takes
    local into = f.pv_home + f.grid_home + f.battery_home
    if opts.home and power.home ~= nil and into > 0 then
        local scale = power.home / into
        f.pv_home = f.pv_home * scale
        f.grid_home = f.grid_home * scale
        f.battery_home = f.battery_home * scale
    end
    local flows = {}
    for i, pair in ipairs(ENERGY_FLOWS) do
        local a, b = pair[1], pair[2]
        -- a line exists between two nodes; it carries a power only when both are read
        if nodes[a] and nodes[b] and power[a] ~= nil and power[b] ~= nil then
            local v = f[a .. '_' .. b]
            -- grid_battery goes both ways: below zero the battery feeds the grid
            if a ~= 'grid' or b ~= 'battery' then v = math.max(0, v) end
            flows[a .. '_' .. b] = roundTo(v, 0)
        end
    end

    local today = {}
    for i, k in ipairs(w.today) do
        local v = energyRead(opts.today[k])
        if v ~= nil then today[k] = roundTo(math.max(0, v), 1) end
    end
    return { nodes = nodes, flows = flows, today = today }
end

-- The dashboard as the API reads it: area sections filled from what is exposed, a floor one
-- section per area (or one of room tiles); reused until something is exposed, unexposed or its
-- options change (widgets read the objects live). A room tile's overlay is a hidden section
-- after the visible ones, so its widgets go through values and actions like any other.
local function expandAreas(dash)
    if not dash or not dash._hasAreas then return dash end
    local E = ExposedObjects
    local gen = E and E._generation or 0
    if dash._areaView and dash._areaGen == gen then return dash._areaView end
    local used, sections, overlays = {}, {}, {}
    local function add(sec, widgets)
        local c = {}
        for k, v in pairs(sec) do c[k] = v end
        c.widgets = widgets
        sections[#sections + 1] = c
    end
    -- the tile with what it counts; ids of its overlay are given after the visible sections'
    local function room(w, spec, areas, floor)
        local c = {}
        for k, v in pairs(w) do c[k] = v end
        local off = function() return type(w.opts.disabled) == 'function' and w.opts.disabled() == true end
        c._items = areaWidgets(spec, areas, {}, floor, off)
        c._sensors = roomSensors(spec, areas, floor)
        if not c.link then overlays[#overlays + 1] = c end
        return c
    end
    for _, sec in ipairs(dash._sections) do
        local spec = sec._floor
        if spec and spec.rooms then
            local tiles = {}
            for _, a in ipairs(E and E._areasOn and E:_areasOn(spec.floor, spec.order) or {}) do
                local t = room({ id = AREA_ID .. '@' .. escapeId(a), type = 'room', label = spec.titles[a] or a,
                    icon = 'door-open', opts = {} }, spec, { a }, spec.floor)
                local s = t._sensors
                if #t._items > 0 or #s.temperature > 0 or #s.humidity > 0 then
                    t.id = claimId(used, t.id)
                    tiles[#tiles + 1] = t
                else
                    overlays[#overlays] = nil
                end
            end
            if #tiles > 0 then add({ name = sec.name, icon = sec.icon, _visible = spec.visible, _part = sec._part }, tiles) end
        elseif spec then
            for _, a in ipairs(E and E._areasOn and E:_areasOn(spec.floor, spec.order) or {}) do
                local widgets = areaWidgets(spec, { a }, used, spec.floor)
                if #widgets > 0 then add({ name = spec.titles[a] or a, icon = sec.icon, _visible = spec.visible, _part = sec._part }, widgets) end
            end
        else
            local widgets = sec._area and areaWidgets(sec._area, sec._area.areas, used) or {}
            local rooms = false
            for _, w in ipairs(sec.widgets) do
                if w.type == 'room' then
                    rooms = true
                    w = room(w, w._spec, w._spec.areas)
                end
                widgets[#widgets + 1] = w
            end
            if sec._area or rooms then add(sec, widgets) else sections[#sections + 1] = sec end
        end
    end
    for _, t in ipairs(overlays) do
        for _, w in ipairs(t._items) do w.id = claimId(used, idOf(w._h.path)) end
        sections[#sections + 1] = { name = t.label, icon = t.icon, widgets = t._items, _room = t.id }
    end
    local view = setmetatable({ _sections = sections }, { __index = dash })
    dash._areaView, dash._areaGen = view, gen
    return view
end

-- section:group's options: a table with visible only; level as error()'s
local function groupOpts(label, opts, level)
    if opts == nil then return {} end
    local where = 'section:group("' .. tostring(label) .. '")'
    if type(opts) ~= 'table' then error(where .. ': opts must be a table', level) end
    for k in pairs(opts) do
        if k ~= 'visible' then error(where .. ': unknown option "' .. tostring(k) .. '" (visible)', level) end
    end
    return opts
end

function SectionHandle:new(builder, sectionIndex)
    local h = { _builder = builder, _sectionIndex = sectionIndex }
    setmetatable(h, self)
    return h
end

--- Add a button widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "power", "door-open")
-- @param onTap function Callback fired on button press: function()
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool, confirm=string, hold=true|ms (press and hold 800 ms or 300-5000 ms; not with confirm)}
-- @api public
function SectionHandle:button(id, label, icon, onTap, opts)
    self._builder:_addWidget(self._sectionIndex, holdWidget('section:button', {
        id = id, type = 'button', label = label, icon = icon,
        onTap = onTap, opts = opts or {}
    }, 3))
    return self
end

--- Add a toggle widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "lightbulb", "lamp")
-- @param getValue function Returns current state: function() -> boolean|number (truthy=on)
-- @param onToggle function Called with desired state: function(bool) — use switchOn/switchOff, NOT toggle()
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool, hold=true|ms (press and hold 800 ms or 300-5000 ms to switch)}
-- @api public
function SectionHandle:toggle(id, label, icon, getValue, onToggle, opts)
    self._builder:_addWidget(self._sectionIndex, holdWidget('section:toggle', {
        id = id, type = 'toggle', label = label, icon = icon,
        getValue = getValue, onToggle = onToggle, opts = opts or {}
    }, 3))
    return self
end

--- Add a slider widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param min number Minimum slider value
-- @param max number Maximum slider value
-- @param getValue function Returns current value: function() -> number
-- @param onSet function Called with new value: function(number)
-- @param opts table Optional: {step=number, unit=string, icon=string, disabled=function()->bool, visible=function()->bool}
-- @api public
function SectionHandle:slider(id, label, min, max, getValue, onSet, opts)
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'slider', label = label,
        min = min, max = max,
        getValue = getValue, onSet = onSet, opts = opts or {}
    })
    return self
end

--- Add a status widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "thermometer-half", "droplet")
-- @param getValue function Returns current value: function() -> number|string
-- @param unit string Unit suffix displayed after value (e.g., "°C", "%", "lx")
-- @param opts table Optional: {decimals=0-6 (a number is shown rounded to that many places), disabled=function()->bool, visible=function()->bool, color=string|function()->string|nil}
-- @api public
function SectionHandle:status(id, label, icon, getValue, unit, opts)
    checkDecimals('section:status', id, opts)
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'status', label = label, icon = icon,
        getValue = getValue, unit = unit or '', opts = opts or {}
    })
    return self
end

--- Add a tile with the page's round trip to vCLU, measured by the page itself (in the header,
-- a chip): "24 ms", red over 300 ms, "offline" with no connection. Over the WebSocket it is a
-- ping and its answer; while the page polls, the time of a poll (which includes reading the values).
-- vCLU computes nothing for it, and it has no value in getValues.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (default "speedometer2")
-- @param opts table Optional: {span=number, size='large'}
-- @api public
function SectionHandle:latency(id, label, icon, opts)
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'latency', label = label, icon = icon or 'speedometer2', opts = opts or {}
    })
    return self
end

-- A link's address: http(s):// or a path as is (not // or /\), a dashboard id as /d/<id>; tel
-- also takes tel: and mailto:. Anything else is an error at level (default 3), or nil and why with no where
local function checkLink(where, link, level, tel)
    local why
    local low = type(link) == 'string' and link:lower() or ''
    if low == '' then
        why = 'must be a URL or a dashboard id'
    elseif link:match('^/[/\\]') then
        why = '"' .. link .. '" leaves the site; give an http(s):// URL'
    elseif low:match('^https?://') or link:sub(1, 1) == '/' or (tel and (low:match('^tel:') or low:match('^mailto:'))) then
        return link
    elseif link:find('[:%s/?#]') then
        why = 'must be http(s)://..., ' .. (tel and 'tel:, mailto:, ' or '')
            .. 'a path starting with / or a dashboard id, got "' .. link .. '"'
    else
        return '/d/' .. link
    end
    if where then error(where .. ' ' .. why, level or 3) end
    return nil, why
end

--- Add a link widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name
-- @param url string|function http(s):// URL, a path starting with /, tel:, mailto: or a dashboard id; or function() -> one of these (anything else: no link, the tile disabled)
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function SectionHandle:link(id, label, icon, url, opts)
    if type(url) ~= 'function' then url = checkLink('link("' .. tostring(id) .. '"): url', url, 3, true) end
    self._builder:_addWidget(self._sectionIndex, { id = id, type = 'link', label = label, icon = icon,
        url = url, opts = opts or {} })
    return self
end

--- Add a chart widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label (e.g., "Temperatura 24h")
-- @param metricPath string Metric path registered via metric() (e.g., "temp:salon", "salda:outsideAir"), or one vCLU writes itself: "vclu:disk_free_bytes", "vclu:history_bytes", "vclu:log_bytes_per_hour" (every 15 min), "runtime:memory_mb", "runtime:goroutines" (every minute), "matter:devices", "matter:fabrics", "matter:sessions", "matter:commands", "matter:failures" (every minute while the Matter bridge runs; commands and failures in that minute), "runtime:busy_percent", "runtime:loop_lag_ms" (every 10 s)
-- @param opts table Optional: {range=string (any duration such as "30m", "2h", "24h", "7d"; default "2h", or the first of ranges; 30m/2h/24h/7d have tuned refresh, others refresh every 60 s), ranges={durations up to "366d"} (the viewer switches between them on the chart, e.g. {"24h", "7d", "30d", "90d", "365d"}; beyond what vCLU keeps the chart comes from the cloud for metrics with cloud = true), unit=string ("B" or "B/h": bytes shown in KB, MB, GB or TB), min=n, max=n (Y axis), fill=bool (default true), refresh=seconds, span=n, color=string, visible=function()->bool}
-- @api public
function SectionHandle:chart(id, label, metricPath, opts)
    self._builder:_addWidget(self._sectionIndex, chartWidget(id, label, metricPath, opts))
    return self
end

--- Add a bar chart of a metric to this section: one bar per hour, day, week or month of the house's zone.
-- @param id string Unique widget identifier
-- @param label string Display label (e.g., "Energia dziennie")
-- @param metricPath string Metric path registered via metric() (e.g., "energia:licznik"), or one vCLU writes itself (see chart), or a function returning the samples itself: function() -> {{t = unix seconds, v = number}, ...} (any order, up to 10000, read when the page asks, kept as long as the function keeps them; e.g. a plugin's manual meter readings)
-- @param opts table Optional: {range=string (a duration up to "366d"; default "7d"), bucket="1h"|"1d"|"1w"|"1mo" (weeks from Monday, calendar months; default "1h" below 2 days, "1d" up to 62, "1w" up to 182, else "1mo"; at most 744 bars), agg="avg"|"sum"|"max"|"min"|"delta" (default "avg", the mean of the samples; sum depends on the sampling interval; delta: what a growing counter such as a kWh meter added in each bar, a single bad reading or a reset adds nothing), unit=string ("B" or "B/h": bytes shown in KB, MB, GB or TB), decimals=0-6, color=string, compare=metricPath or function (a second bar beside each), compareLabel=string, visible=function()->bool, span=n, size=string, refresh=seconds (at least 30)}; samples are kept metrics.retentionDays (default 7) days, older ones come from the cloud for metrics with cloud = true
-- @api public
function SectionHandle:bars(id, label, metricPath, opts)
    self._builder:_addWidget(self._sectionIndex, barsWidget(id, label, metricPath, opts))
    return self
end

--- Add a calendar widget to this section: a month grid and the day of a tapped date.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param cal table Calendar from Calendar.new(...):build(), or its id
-- @param opts table Optional: {view="month"|"day", tags={...}, schedules={ids drawn as 24 h bars in the day view} or true for all of the calendar's,
--   holidays=true (holiday names, on by default), namedays=false (name days in the day view),
--   sun=true (sunrise and sunset in the day view, with :location()), span=n, visible=function()->bool}; what is off is not sent to the browser
-- @api public
function SectionHandle:calendar(id, label, cal, opts)
    self._builder:_addWidget(self._sectionIndex, calendarWidget(id, label, cal, opts))
    return self
end

--- Add a schedule widget to this section: the week of an editable calendar schedule, edited
-- on the page by who the schedule's :roles() allow.
-- A CLU's scheduler takes the calendar's place: schedule(id, label, _:get("CLU212345678.SCH0001"), opts),
-- its week plan in steps of 15 minutes, with a switch to start and stop it.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param cal table Calendar from Calendar.new(...):build(), or its id; or a CLU's scheduler (RemoteScheduler)
-- @param scheduleId string An editable schedule of the calendar (:schedule(...):editable()); with a scheduler, opts
-- @param opts table Optional: {span=n, visible=function()->bool, disabled=function()->bool, remote=false|'readonly'}
-- @usage dash:section("Ogrzewanie"):schedule("tydzien", "Tydzień", _:get("CLU212345678.SCH0001"))
-- @api public
function SectionHandle:schedule(id, label, cal, scheduleId, opts)
    self._builder:_addWidget(self._sectionIndex, scheduleWidget(id, label, cal, scheduleId, opts))
    return self
end

--- Add an event scheduler widget: the rules of a CLU's event scheduler (EventScheduler), each
-- switched on and off and deleted, new ones added (time and days), the scheduler started and
-- stopped. The CLU keeps the rules: every change goes to it and the list is read back.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param obj table The scheduler, a RemoteEventScheduler: _:get("CLU212345678.SCH0001")
-- @param opts table Optional: {span=n, visible=function()->bool, disabled=function()->bool, remote=false|'readonly'}; a scheduler made readonly() is shown without controls
-- @usage dash:section("Ogród"):eventScheduler("podlewanie", "Podlewanie", _:get("CLU212345678.SCH0001"))
-- @api public
function SectionHandle:eventScheduler(id, label, obj, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:eventScheduler("' .. tostring(id) .. '"): an event scheduler goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, TextW.schedulerWidget(id, label, obj, opts))
    return self
end

--- Add a select widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name
-- @param options table Array of strings or {value=any, label=string} (a list, not a function)
-- @param getValue function Returns current selected value: function() -> any
-- @param onSelect function Called with selected value: function(any)
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function SectionHandle:select(id, label, icon, options, getValue, onSelect, opts)
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'select', label = label, icon = icon,
        options = options, getValue = getValue, onSelect = onSelect, opts = opts or {}
    })
    return self
end

--- Add an image widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param url string|function Image URL, "media:<name>" (a picture of Media in the panel), or function() -> either
-- @param opts table Optional: {refresh=seconds (reloads the image), height=px, align="center"|"right" (the label), camera=id (the Camera.register camera it shows when url is not Camera.snapshotUrl(id); false: not a camera), visible=function()->bool}
-- @api public
function SectionHandle:image(id, label, url, opts)
    if type(opts) == 'table' and opts.camera ~= nil and opts.camera ~= false and (type(opts.camera) ~= 'string' or opts.camera == '') then
        error('image: camera is the id given to Camera.register', 2)
    end
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'image', label = label,
        url = url, opts = opts or {}
    })
    return self
end

--- Add a framed page (a Grafana panel, a device's page) to this section. The viewer's browser loads it,
-- not vclu. Never sent through vclu cloud: remote viewers do not see it. Not on a plugin's dashboard.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param url string An http:// or https:// address, at most 2048 characters
-- @param opts table Optional: {height=px (50-2000, default 300), aspect="16:9" (instead of height), fullscreen=true (a button opening the page over the whole dashboard), visible=function()->bool, span=n}
-- @api public
function SectionHandle:frame(id, label, url, opts)
    self._builder:_addWidget(self._sectionIndex, frameWidget(id, label, url, opts, self._builder._plugin))
    return self
end

--- Add a group label widget to this section.
-- @param label string Group heading text
-- @param icon string Bootstrap icon name (optional)
-- @param opts table Optional: {visible=function()->bool (false or nil hides the label and the widgets after it, up to the next group)}
-- @api public
function SectionHandle:group(label, icon, opts)
    self._builder:_addWidget(self._sectionIndex, {
        id = '_group_' .. tostring(#self._builder._sections[self._sectionIndex].widgets),
        type = 'group', label = label, icon = icon, opts = groupOpts(label, opts, 3)
    })
    return self
end

--- Add a cover widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "arrows-expand")
-- @param fns table {getPosition=function()->number|nil, getState=function()->number|nil, open=function(), close=function(), stop=function(), set=function(position), getTilt=function()->number|nil, setTilt=function(angle)}
--   Buttons up/stop/down call open/stop/close. With set, a 0-100% slider is shown under them.
--   With setTilt, a 0-90° slat slider is shown while getTilt gives a number (0 = open, 90 = closed, as in Grenton).
--   Position 0 = closed, 100 = open, as in Grenton; nil (not reported yet) is shown as --.
--   getState lights the button of the movement: 0 = stopped, 1 = up, 2 = down.
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function SectionHandle:cover(id, label, icon, fns, opts)
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'cover', label = label, icon = icon,
        fns = fns, opts = opts or {}
    })
    return self
end

--- Add a cover group: one tile moving several covers, with their counts and average position.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param list table Covers (RemoteCover, VirtualCover) or their paths, _:byTag(...), or a function returning one (read each time; missing paths skipped)
--   Buttons up/stop/down call open/stop/close on each cover, the slider setPosition on those with a position,
--   the slat slider (shown when a cover reports getTilt) setTilt on those with a tilt; commands go out 50 ms apart
--   and a new movement (or slat) command drops what is left of the previous one; stop ends both.
-- @param opts table Optional: {icon=string (default "window"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function SectionHandle:covers(id, label, list, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:covers("' .. tostring(id) .. '"): a cover group goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, coversWidget(id, label, list, opts))
    return self
end

--- Add a gate (or a door lock): its state, Open, Close and Stop. Open and Close are pressed and held
-- (Close shown only with close), Stop is a tap.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param opts table {open=function() (required), close=function()?, stop=function()?, state=function()->"open"|"closed"|"opening"|"closing"|"moving"|nil, hold=true|false|ms (default true = 800 ms; 300-5000), icon=string (default "door-closed"), disabled=function()->bool, visible=function()->bool, span=n}
-- @api public
function SectionHandle:gate(id, label, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:gate("' .. tostring(id) .. '"): a gate goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, gateWidget(id, label, opts))
    return self
end

--- Add a media player: artwork, title and artist, previous/play-pause/next, volume, mute and power.
-- @param id string Unique widget identifier
-- @param label string Display label (e.g. the room)
-- @param src table A MusicCast device (Plugin.getPlugin("@vclu/musiccast"):create{...}) or a table of functions
--   {getState=function()->{playing, title, artist, album, artwork (http(s) URL or "media:<name>"), volume (0-100), muted, power, online},
--   play?, pause?, next?, previous?, setVolume?(percent), setMute?(bool), on?, off?}; a missing function hides its button
-- @param opts table Optional: {icon=string (default "music-note-beamed"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function SectionHandle:player(id, label, src, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:player("' .. tostring(id) .. '"): a player goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, playerWidget(id, label, src, opts))
    return self
end

--- Add a weather forecast: the next days (icon, max/min, rain) and a chart of the next hours.
-- src gives {days={{date='YYYY-MM-DD', iconName (or icon), min, max, rain (mm), pop (0-1, or a percent when above 1)}},
-- hours={{at (unix s), temp, rain}}, updated (optional unix s, shown as "odświeżono HH:MM")},
-- or nil while there is no forecast yet; days before today in the house's time zone are dropped;
-- opts.hours counts hours: the current one and hours-1 after it (hourly data gives exactly that many points).
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param src function A function returning the forecast, or the Weather plugin (Plugin.getPlugin("@vclu/weather"))
-- @param opts table Optional: {days=1-7 (default 5), hours=0-48 (default 24, 0 hides the chart), unit=string (default "°C"), icon=string (default "cloud-sun"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function SectionHandle:forecast(id, label, src, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:forecast("' .. tostring(id) .. '"): a forecast goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, forecastWidget(id, label, src, opts))
    return self
end

--- Add a table: rows from a function, read on every poll, in the columns of opts.columns.
-- Numbers are rounded to the column's decimals, booleans show as ✓ and —, nil as an empty cell;
-- a header tap sorts on the page; on a phone each row is a card. rows must be a list (1..n, no holes);
-- the first 1000 are read and sorted, at most 200 go to the page.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param rows function Returns the rows: function() -> { {key=value, ...}, ... } (nil or {} shows "brak danych")
-- @param opts table {columns={{key=string, label=string?, unit=string?, decimals=0-6?, align="left"|"right"?}, ...} (required), sort=column key (ascending, before limit, empty cells last; default: the order rows gives), desc=true (sort descending), limit=1-200, color=function(row, key)->colour name|#hex|rgb()|hsl()|nil (the cell's colour), icon=string (default "table"), disabled=function()->bool, visible=function()->bool, span=n, size=string}
-- @api public
function SectionHandle:table(id, label, rows, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:table("' .. tostring(id) .. '"): a table goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, tableWidget(id, label, rows, opts))
    return self
end

--- Add an energy flow: PV, grid, battery and home as nodes, with the power flowing between them.
-- Each function returns the power now (W, or kW with unit="kW"), nil while there is no reading;
-- pv is 0 or more, grid is + taken from the grid and - given to it, battery + charging and
-- - discharging (invert flips one that counts the other way). A node without its function is
-- left out (a house without a battery); home without one is pv + grid - battery, at least 0
-- (PV without a reading counts as 0). A function that fails shows "—" on its node, the rest of the tile stays.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param opts table {pv=fn, grid=fn, battery=fn, batterySoc=fn (%), home=fn, unit="W"|"kW" (default "W"), invert={grid=bool, battery=bool}, today={pv=fn, grid_import=fn, grid_export=fn, home=fn} (kWh today, shown under the nodes), icon=string (default "lightning-charge"), disabled=function()->bool, visible=function()->bool, span=n (default 2)}
-- @api public
function SectionHandle:energy(id, label, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:energy("' .. tostring(id) .. '"): an energy flow goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, energyWidget(id, label, opts))
    return self
end

--- Add a dimmer widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "brightness-high")
-- @param fns table {get=function()->number(0-100), set=function(number 0-100), switchOn=function()?, switchOff=function()?, isOn=function()->bool? (default: get() > 0)}
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function SectionHandle:dimmer(id, label, icon, fns, opts)
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'dimmer', label = label, icon = icon,
        fns = fns, opts = opts or {}
    })
    return self
end

--- Add a color picker widget to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "palette")
-- @param fns table {getColor=function()->{r,g,b}, setColor=function(r,g,b), get?/set? brightness 0-100,
--   switchOn?, switchOff?, isOn?, getWhite?/setWhite? white 0-100}, or a RemoteRGBLight (white when it has one)
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function SectionHandle:color(id, label, icon, fns, opts)
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'color', label = label, icon = icon,
        fns = colorFns(fns), opts = opts or {}
    })
    return self
end

--- Add a colour temperature slider (warm to cool white) to this section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param fns table {getKelvin=function()->number|nil, setKelvin=function(kelvin), isOn?, switchOn?, switchOff?,
--   getBrightness?/setBrightness? 0-100}, or an object with getColorTemp/setColorTemp in kelvin (and its
--   switchOn/switchOff/getBrightness/setBrightness when it has them); a two-channel warm/cold white: require("lib/cct").mix(warm, cold)
--   The slider runs warm to cool over a gradient; the value shows as "3000 K" and a word (warm, neutral, cool).
--   A set outside min..max is clamped to it; a reading outside is shown as it is. A toggle when there are
--   switchOn and switchOff, a brightness slider when there are getBrightness and setBrightness.
-- @param opts table Optional: {min=2700, max=6500, step=50, unit="kelvin"|"mired" (the functions speak mireds, e.g. Zigbee color_temp), icon=string (default "lightbulb"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function SectionHandle:colorTemp(id, label, fns, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:colorTemp("' .. tostring(id) .. '"): a colour temperature goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, colorTempWidget(id, label, fns, opts))
    return self
end

--- Add a thermostat: current temperature, target and +/- for the target.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string|nil Bootstrap icon name (default "thermometer-half")
-- @param fns table {getCurrent=function()->number|nil, getTarget=function()->number|nil, setTarget=function(number)?,
--   getState=function()->number|bool? (1/true active, 0/false off), getMode=function()->number? (0 manual, 1 holiday,
--   2 schedule, 3 heat-up), setMode=function(value)? (with opts.modes)}, or a thermostat object (RemoteThermostat,
--   VirtualThermostat: getValue, getTarget, setSetpoint, getState, getMode, setMode?)
--   Shows the current temperature and the target ("--" until reported); + and - change the target by step and
--   setTarget is called once, 1 s after the last tap; the chosen value shows until the thermostat reports a
--   new target, at most 90 s. Without setTarget (or opts.readonly) there are no buttons; with getMode the
--   target is set only in manual mode (0), as lib/panel does. The action endpoint refuses a set outside min..max.
--   Modes: a switch under the target. A thermostat object gets the modes in its MODES and "off" (stop; another
--   mode starts it again) by itself: a VirtualThermostat manual (0) and holiday (1), a RemoteThermostat
--   manual, holiday and schedule (2, the CLU's AutoMode). A table of functions gets one with
--   fns.getMode, fns.setMode and opts.modes; getMode gives one of the values, setMode(value) gets the chosen one.
--   In a mode marked readonly (holiday, schedule) there are no + and -. opts.readonly locks the switch too.
-- @param opts table Optional: {min=5, max=35, step=0.5, unit="°C", readonly=bool or function()->bool (true: no buttons and no mode switch; a function locks them while it returns true), modes={ {value=number|string, label=string, icon=string?, readonly=bool? (no + and - in this mode)}, ... } or {[value]=label} (ordered by value) or false (no switch for an object), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function SectionHandle:thermostat(id, label, icon, fns, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:thermostat("' .. tostring(id) .. '"): a thermostat goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, thermostatWidget(id, label, icon, fns, opts))
    return self
end

--- Add a gauge: a value on an arc or a bar between min and max, coloured by thresholds.
-- style="arc" (default) is a 240° arc with the value in the middle, "bar" a horizontal bar with the value at its right;
-- from each threshold's value on the fill takes its colour; a value outside min..max is drawn at the end, the number shows it as it is.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param getValue function Returns the value: function() -> number|nil (nil shows a dash)
-- @param opts table Optional: {min=0, max=100 (above min), unit=string, decimals=0-6, style="arc"|"bar", thresholds={{value, color}, ...} (ascending), target=number|function()->number|nil (a marker, e.g. a power limit), icon=string (default "speedometer2"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string (the fill below the first threshold)}
-- @api public
function SectionHandle:gauge(id, label, getValue, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:gauge("' .. tostring(id) .. '"): a gauge goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, gaugeWidget(id, label, getValue, opts))
    return self
end

--- Add a text field with a send button: onSubmit(text) gets the trimmed text (empty text is not sent).
-- onSubmit may return false, "message" (or nil, "message") to refuse: the message shows under the field
-- and the text stays; otherwise the field clears (a returned string is a toast).
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string|nil Bootstrap icon name (default "input-cursor-text")
-- @param onSubmit function Called with the text: function(text) -> nil | string | false, message
-- @param opts table Optional: {placeholder=string, button=string (a text button; default an icon), maxLength=1-1000 (default 200, checked by vCLU too), disabled=function()->bool, visible=function()->bool, span=n}
-- @api public
function SectionHandle:input(id, label, icon, onSubmit, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:input("' .. tostring(id) .. '"): a text field goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, inputWidget(id, label, icon, onSubmit, opts))
    return self
end

--- Add an editable list: items from getItems(), a checkbox with onToggle, a delete button with onDelete,
-- a text field below with onAdd (as section:input's onSubmit), the item's text edited in place with onEdit.
-- Items keep the order getItems gives;
-- done ones are struck through. An item id the page sends is checked against getItems() before a callback runs.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param getItems function Returns the items: function() -> { {id=string|number, label=string, done=bool?, note=string?}, ... }
-- @param opts table Optional: {onToggle=function(itemId, done), onDelete=function(itemId), onAdd=function(text) -> nil | string | false, message, onEdit=function(itemId, text) -> as onAdd (a tap on the item's text edits it), placeholder=string, empty=string (no items, default "—"), icon=string (default "list-check"), maxItems=1-1000 (shown, default 100), maxLength=1-1000 (onAdd's and onEdit's text, default 200), disabled=function()->bool, visible=function()->bool, span=n}
-- @api public
function SectionHandle:list(id, label, getItems, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:list("' .. tostring(id) .. '"): a list goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, listWidget(id, label, getItems, opts))
    return self
end

--- Add a scene: a drawing described by data (docs/scene-contract.md) that the panel and the apps draw
-- and animate. draw(s) builds it once per definition (a reload, a dynamic dashboard's period) with
-- s:size, s:rect{...}, s:group{...} and the other node methods (core.Draw); values() gives the variables
-- its bindings read, on every poll; a tap or a drag runs opts.actions[action](value) through the usual
-- access checks (readonly, remote confirm, roles), with the value a region of the scene can send.
-- A scene that does not build (an unknown key, a region without a label, over the limits) is the tile's
-- error with the module's line, logged once; the rest of the dashboard stays.
-- @param id string Unique widget identifier
-- @param label string Display label (a client that cannot draw scenes shows it on a plain tile)
-- @param draw function Builds the scene: function(s) s:size(w, h); s:rect{...} end
-- @param opts table Optional: {values=function()->{name=number|boolean|string}, actions={name=function(value)->nil|string}, icon=string (the plain tile's, default "easel"), visible=function()->bool, span=n, size=string, remote=false|"readonly"|{confirm=true}}
-- @usage section:scene('akwa', 'Akwarium', function(s) s:size(400, 240); s:rect{ w = 400, h = 240, fill = '#2f8f86' } end, { values = function() return { temp = 25.5 } end })
-- @api public
function SectionHandle:scene(id, label, draw, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:scene("' .. tostring(id) .. '"): a scene goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, Draw._widget(self._builder, id, label, draw, opts))
    return self
end

--- Add a widget a plugin (plugin:widget) or a module (Draw.widget) defines: a scene drawn from
-- the options given here, which the type checks at this line (unknown, missing or of the wrong
-- type). A plugin's code gets value options as their value of the moment and object options
-- read-only; it changes a home object only through an action mapped here in opts.actions, which
-- runs as this module's code; a mapped function checks value itself: the plugin's scene decides what
-- a tap or drag sends. A type whose plugin is not running is the tile's error, not the module's.
-- @param wtype string "<short id>.<name>" (the short id is the part after the slash; "@ns/short.name" when two plugins share it), or a module's "<set>.<name>"
-- @param id string Unique widget identifier
-- @param label string Display label (a client that cannot draw scenes shows it on a plain tile)
-- @param options table|nil The widget's options, as its type declares them
-- @param opts table|nil {actions={name=function(value)->nil|string} (yours, in place of the plugin's), icon, visible, span, size, remote=false|"readonly"|{confirm=true}}
-- @usage section:widget('aquarium.aquarium', 'akwa', 'Akwarium', { size = { 400, 240 }, temp = _:get('CLU212345678.ONE0001'), light = _:get('CLU212345678.DOU0012') }, { actions = { toggle_light = function() _:get('CLU212345678.DOU0012'):switch() end } })
-- @api public
function SectionHandle:widget(wtype, id, label, options, opts)
    if self._builder._sections[self._sectionIndex]._isHeader then
        error('section:widget("' .. tostring(id) .. '"): a widget goes in a section, not the header', 2)
    end
    self._builder:_addWidget(self._sectionIndex, Draw._placed(self._builder, wtype, id, label, options, opts))
    return self
end

local CHIP_KEYS = { color = true, link = true, disabled = true, visible = true, remote = true }

local ROOM_KEYS = { 'color', 'disabled', 'humidity', 'icon', 'kinds', 'link', 'remote', 'size', 'skip', 'span', 'temperature',
    'title', 'visible' }

-- A room tile: the area's name, what is on and its climate; a tap opens its widgets (or opts.link).
-- Errors name the module's line: level 3 is the caller of section:room / dash:room.
local function roomWidget(id, area, opts)
    local where = 'section:room("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:room: id must be a non-empty string', 3) end
    local areas = type(area) == 'table' and area or { area }
    if (type(area) ~= 'string' and type(area) ~= 'table') or #areas == 0 or not isList(areas, 'string') then
        error(where .. ': expected an area name or a list of them, got ' .. type(area), 3)
    end
    local spec = areaSpec(where, opts, ROOM_KEYS, 4)
    opts = opts or {}
    spec.areas = areas
    for _, k in ipairs({ 'temperature', 'humidity' }) do
        local v = opts[k]
        if v ~= nil and type(v) ~= 'function' and (type(v) ~= 'string' or v == '') then
            error(where .. ': opts.' .. k .. ' must be a path or a function returning a number', 3)
        end
    end
    if opts.title ~= nil and type(opts.title) ~= 'string' then error(where .. ': opts.title must be a string', 3) end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(where .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then error(where .. ': opts.disabled must be a function', 3) end
    local link = opts.link ~= nil and checkLink(where .. ': opts.link', opts.link, 4) or nil
    return { id = id, type = 'room', label = opts.title or areas[1], icon = opts.icon or 'door-open', link = link,
        opts = opts, _spec = spec, _temperature = opts.temperature, _humidity = opts.humidity }
end

--- Add a chip to the header: an icon and a short text from fn, hidden while fn returns nil.
-- @param id string Unique widget identifier
-- @param icon string Bootstrap icon name (e.g., "alarm", "water", "shield")
-- @param fn function function() -> string|nil|{text=string, icon=string, color=string}; nil hides the chip
-- @param opts table Optional: {color=string|function()->string|nil, link=URL or dashboard id, disabled=function()->bool, visible=function()->bool}
-- @api public
function SectionHandle:chip(id, icon, fn, opts)
    local where = 'header:chip("' .. tostring(id) .. '")'
    if not self._builder._sections[self._sectionIndex]._isHeader then
        error(where .. ': chips go in the header only, add them after dash:header()', 2)
    end
    if type(id) ~= 'string' or id == '' then error('header:chip: id must be a non-empty string', 2) end
    if type(icon) ~= 'string' or not icon:match('^[%w%-]+$') then
        error(where .. ': icon must be a Bootstrap icon name (letters, digits and -)', 2)
    end
    if type(fn) ~= 'function' then error(where .. ': fn must be a function returning the text or nil', 2) end
    if opts ~= nil and type(opts) ~= 'table' then error(where .. ': opts must be a table', 2) end
    opts = opts or {}
    for k in pairs(opts) do
        if not CHIP_KEYS[k] then error(where .. ': unknown option "' .. tostring(k) .. '" (color, link, disabled, visible, remote)', 2) end
    end
    if opts.color ~= nil and type(opts.color) ~= 'string' and type(opts.color) ~= 'function' then
        error(where .. ': opts.color must be a colour or a function', 2)
    end
    if opts.disabled ~= nil and type(opts.disabled) ~= 'function' then
        error(where .. ': opts.disabled must be a function', 2)
    end
    local link = opts.link ~= nil and checkLink(where .. ': opts.link', opts.link) or nil
    self._builder:_addWidget(self._sectionIndex, {
        id = id, type = 'chip', icon = icon, chipFn = fn, link = link, opts = opts
    })
    return self
end

--- Fill this section with a widget for every device expose() put in an area, picked by kind:
-- a light, switch or lock a toggle, a dimmer a dimmer, an RGB light the colour widget, a light
-- with getColorTemp/setColorTemp the colour temperature (2700-6500 K), a cover a cover, temperature and
-- humidity a status; lights first, then covers, then the rest by name.
-- Filled when something is exposed or unexposed, so devices a plugin exposes later show up;
-- widgets added by hand come after them; a read-only device's widget is disabled. Like the
-- panel, expose(obj, type, { dashboard = false }) keeps an object off dashboards and
-- dashboard = true puts one of those kinds on them even when kinds leaves it out (other kinds
-- have no widget and log a warning). Widget ids are "area:" .. path, other bytes as %XX.
-- Anyone who can open the dashboard controls what is exposed in the area later: use
-- :auth('session') or 'pin'; access profiles of MQTT, HomeKit and MCP do not apply here.
-- @param area string Area name, or a list of names (one room under two names)
-- @param opts table Optional: {kinds={"light","dimmer","cover","temperature","humidity"} (also "switch", "lock"), skip={path, ...}}
-- @api public
function SectionHandle:area(area, opts)
    local sec = self._builder._sections[self._sectionIndex]
    local areas = type(area) == 'table' and area or { area }
    if (type(area) ~= 'string' and type(area) ~= 'table') or #areas == 0 or not isList(areas, 'string') then
        error('section:area: expected an area name or a list of them, got ' .. type(area), 2)
    end
    if sec._area then error('section:area: this section already shows an area; pass a list for several', 2) end
    if self._builder._car then error('dash:car: a car dashboard has its own widgets, no area', 2) end
    sec._area = areaSpec('section:area', opts, AREA_KEYS, 3)
    sec._area.areas = areas
    self._builder._hasAreas = true
    self._builder._areaView = nil
    return self
end

--- Add one section per area on a floor (delegates to DashboardBuilder:floor).
-- @api public
function SectionHandle:floor(floor, opts)
    local b = self._builder:_floor(floor, opts) -- no tail call: errors count the levels
    return b
end

--- Add a room tile: the area's name, how many lights and switches are on and covers open, its
-- temperature and humidity ("Sypialnia · 2 włączone · 21,5 °C · 60 %"); a tap opens the room's
-- widgets, chosen as section:area does (same kinds, skip and ids), over the page. Lights,
-- dimmers and switches count as on above 0, covers as open above 0 or while moving; only what the
-- room shows is counted. Temperature and humidity default to the area's devices of that kind
-- (the average of several, left out with none).
-- @param id string Unique widget identifier
-- @param area string Area name, or a list of names (one room under two names)
-- @param opts table Optional: {title=string, temperature=path|function()->number, humidity=path|function()->number, kinds, skip (as section:area), icon=string, link=dashboard id|/path|http(s) URL (opens it instead of the room), disabled=function()->bool (also disables the room's widgets), visible=function()->bool, span=n, size=string, color=string}
-- @api public
function SectionHandle:room(id, area, opts)
    local sec = self._builder._sections[self._sectionIndex]
    if sec._isHeader then error('section:room("' .. tostring(id) .. '"): a room tile goes in a section, not the header', 2) end
    self._builder:_addWidget(self._sectionIndex, roomWidget(id, area, opts))
    self._builder._hasAreas = true
    return self
end

--- Conditional block: only execute fn if current time matches any of the given periods.
-- @param periods table Array of period names ("morning","afternoon","evening","night")
-- @param fn function Receives self (SectionHandle) as argument
-- @api public
function SectionHandle:when(periods, fn)
    self._builder:when(periods, fn)
    return self
end

--- Start a new section (delegates to DashboardBuilder:section).
-- @api public
function SectionHandle:section(name, icon, opts)
    local h = self._builder:_section(name, icon, opts) -- no tail call: errors count the levels
    return h
end

--- Start a header section (delegates to DashboardBuilder:header).
-- @api public
function SectionHandle:header()
    return self._builder:header()
end

--- Finalize and register the dashboard (delegates to DashboardBuilder:build).
-- @api public
function SectionHandle:build()
    local b = self._builder:_build(3) -- no tail call: errors count the levels
    return b
end

--- Set dashboard name (delegates to DashboardBuilder:name).
-- @api public
function SectionHandle:name(s)  self._builder:name(s);  return self end
--- Set dashboard theme (delegates to DashboardBuilder:theme).
-- @api public
function SectionHandle:theme(t) self._builder._setTheme(self._builder, t, 3); return self end
--- Set dashboard poll interval (delegates to DashboardBuilder:poll).
-- @api public
function SectionHandle:poll(n)  self._builder:poll(n);  return self end
--- Add dashboard to a tab group (delegates to DashboardBuilder:tabGroup).
-- @api public
function SectionHandle:tabGroup(g) self._builder:tabGroup(g); return self end

--- Make the dashboard reachable through vclu cloud (see DashboardBuilder:remote).
-- @api public
function SectionHandle:remote(spec)
    local ok, err = pcall(self._builder.remote, self._builder, spec)
    if not ok then error(err, 2) end
    return self
end

--- Who sees the remote dashboard in vclu cloud (see DashboardBuilder:roles).
-- @api public
function SectionHandle:roles(...)
    local ok, err = pcall(self._builder.roles, self._builder, ...)
    if not ok then error(err, 2) end
    return self
end

--- Set the page width (delegates to DashboardBuilder:width).
-- @api public
function SectionHandle:width(w) setWidth(self._builder, w, 3); return self end

--- Set how much of the page's width this section takes, so sections stand side by side: 'half', 'third'
-- or 'quarter' of a wide screen (a third or a quarter takes half on a portrait tablet; on a phone every
-- section takes the whole width), 'full' (default) the whole width. A third or a quarter shows its tiles
-- in at most 2 columns unless section(name, icon, { columns = n }) says otherwise. :width() is the page's.
-- @param p string "full", "half", "third" or "quarter"
-- @api public
function SectionHandle:part(p)
    SectionHandle._setPart(self._builder._sections[self._sectionIndex], p, 3)
    return self
end

-- :part() of a section; level points the error at the module's line
function SectionHandle._setPart(sec, p, level)
    if not sec then error(':part(): call it after dash:section() or dash:floor()', level) end
    if sec._isHeader then
        error(':part(): the header is not a section; dash:header():side() puts it beside the sections', level)
    end
    if p ~= 'full' and p ~= 'half' and p ~= 'third' and p ~= 'quarter' then
        error(":part(): expected 'full', 'half', 'third' or 'quarter', got "
            .. (type(p) == 'string' and "'" .. p .. "'" or type(p)), level)
    end
    sec._part = p ~= 'full' and p or nil
end

--- Put the header in a column beside the sections on a wide screen (wall tablets): on the left
-- (default) or the right; on a phone and a portrait tablet it stays above them.
-- @param where string "left" (default, also without an argument) or "right"
-- @api public
function SectionHandle:side(where)
    if not self._builder._sections[self._sectionIndex]._isHeader then
        error(':side(): only the header goes to the side; call it after dash:header()', 2)
    end
    where = where or 'left'
    if where ~= 'left' and where ~= 'right' then
        error(":side(): expected 'left' or 'right', got "
            .. (type(where) == 'string' and "'" .. where .. "'" or type(where)), 2)
    end
    self._builder._sections[self._sectionIndex]._side = where
    return self
end

-- ==========================================================================
-- DashboardBuilder
-- ==========================================================================

local DashboardBuilder = {}
DashboardBuilder.__index = DashboardBuilder

function DashboardBuilder:new(id)
    if type(id) ~= 'string' or id == '' then
        error('Dashboard.new() requires a non-empty string ID')
    end
    local b = {
        _id = id,
        _name = id,
        _icon = 'grid',
        _columns = 3,
        _auth = 'public',
        _pin = nil,
        _poll = 2,
        _theme = nil,
        _sections = {},    -- { {name, icon, widgets={}} }
        _currentSection = nil, -- index into _sections
        _groups = {},
        _groupSet = {},    -- dedup lookup
    }
    setmetatable(b, self)
    return b
end

--- Set the display name for this dashboard.
-- @param s string Display name shown in navigation
-- @api public
function DashboardBuilder:name(s)
    self._name = s
    return self
end

--- Set the icon for this dashboard.
-- @param s string Bootstrap icon name (e.g., "house", "thermometer", "camera-video")
-- @api public
function DashboardBuilder:icon(s)
    self._icon = s
    return self
end

--- Set the number of grid columns.
-- @param n number Number of columns (default 3)
-- @api public
function DashboardBuilder:columns(n)
    self._columns = n
    return self
end

--- Set the page width: 'full' fills the screen edge to edge (wall tablets), 'normal' (default) keeps wide screens centred.
-- @param w string "full" or "normal"
-- @api public
function DashboardBuilder:width(w)
    setWidth(self, w, 3)
    return self
end

--- Set the authentication mode ("public", "pin").
-- @param s string Auth mode: "public" (no auth) or "pin" (requires PIN)
-- @api public
function DashboardBuilder:auth(s)
    self._auth = s
    self._authSet = true
    return self
end

--- Set the PIN code: without :auth(...) the panel asks for it too (auth "pin"); :auth("public") keeps the panel open and the PIN only for remote{pin = true}.
-- @param s string PIN code
-- @api public
function DashboardBuilder:pin(s)
    self._pin = s
    if s ~= nil and not self._authSet then self._auth = 'pin' end -- a PIN given is asked for in the panel too
    return self
end

--- Set the poll interval in seconds. A page gets state changes at once over its WebSocket;
-- values that no state change shows (the time, a variable) are read again every n seconds,
-- and a page without the socket polls them that often.
-- @param n number Poll interval in seconds (default 2)
-- @api public
function DashboardBuilder:poll(n)
    self._poll = n
    return self
end

--- Set the dashboard theme: a table, or a function returning one that vclu calls each time the page
-- or its definition is served (an error or no table: no theme, logged once until it gives one again).
-- @param t table {accent, background, cardBg, text (CSS colours), wallpaper ("media:<name>", a /path of this vclu or an https:// address; anything else is dropped with a log line)}, or a function returning it
-- @api public
function DashboardBuilder:theme(t)
    DashboardBuilder._setTheme(self, t, 3)
    return self
end

function DashboardBuilder._setTheme(b, t, level)
    if t ~= nil and type(t) ~= 'table' and type(t) ~= 'function' then
        error(':theme(): expected a table or a function returning one, got ' .. type(t), level)
    end
    b._theme = t
end

--- Add this dashboard to a named tab group for navigation.
-- @param name string Tab group name (dashboards with same group show as tabs)
-- @api public
function DashboardBuilder:tabGroup(name)
    if not self._groupSet[name] then
        self._groupSet[name] = true
        table.insert(self._groups, name)
    end
    return self
end

-- vclu cloud (docs/protocol.md in vclu-cloud, section 8). Who sees a remote dashboard is the
-- cloud's to decide: the roles named in :roles() are labels the owner gives people there.
-- one local for the chunk: it is at gopher-lua's register limit
local REMOTE = { KEYS = { pin = true, poll = true, lan = true, cloud = true }, POLL = 5, POLL_MIN = 2 }

-- Whether a spec offers the dashboard through the cloud: false for { lan = true } (only on the
-- home network), true without lan; nil and why for anything else (only lan = true for now).
function DashboardBuilder._remoteCloud(spec)
    if spec.cloud ~= nil or (spec.lan ~= nil and spec.lan ~= true) then
        return nil, 'only { lan = true } is supported for now (the dashboard only on the home network)'
    end
    return spec.lan ~= true
end

--- Make the dashboard reachable from the apps: :remote() (or true) through vclu cloud and on the home network, :remote(false) to take it back, or a table {pin = true (remote viewers also enter the PIN), poll = seconds (default 5, at least 2), lan = true (only on the home network, never through the cloud)}. Every member of the home sees it, or with :roles(...) only those given one of those roles in the cloud. Without it the dashboard never leaves the house. Widgets narrow it with opts.remote: false (not sent), 'readonly', or {confirm = true}.
-- @param spec boolean|table|nil nothing or true, false, or the options
-- @api public
function DashboardBuilder:remote(spec)
    local where = 'dash:remote'
    if spec == false then
        self._remote = nil
        return self
    end
    if spec == nil or spec == true then spec = {} end
    if type(spec) ~= 'table' then error(where .. ': expects nothing, true, false or a table', 2) end
    for k in pairs(spec) do
        if not REMOTE.KEYS[k] then error(where .. ': unknown option "' .. tostring(k) .. '" (pin, poll, lan)', 2) end
    end
    if spec.pin ~= nil and type(spec.pin) ~= 'boolean' then error(where .. ': pin must be true or false', 2) end
    local poll = spec.poll
    if poll ~= nil and (type(poll) ~= 'number' or poll - poll ~= 0) then error(where .. ': poll must be a number of seconds', 2) end
    local cloud, why = DashboardBuilder._remoteCloud(spec)
    if cloud == nil then error(where .. ': ' .. why, 2) end
    self._remote = { roles = self._remote and self._remote.roles or {}, pin = spec.pin == true,
        poll = math.max(poll or REMOTE.POLL, REMOTE.POLL_MIN), cloud = cloud }
    return self
end

-- The first role name that the cloud would not take, nil when all are fine
local function badRole(list)
    for _, r in ipairs(list) do
        if type(r) ~= 'string' or #r > 32 or not r:match('^[a-z0-9][a-z0-9_%-]*$') then return tostring(r) end
    end
end

--- Who sees the remote dashboard in vclu cloud: people given one of these roles there (e.g. 'domownicy', 'gosia'). The cloud decides; vCLU only passes the names on. Without it every member of the home sees it. A function instead of names decides again and again (e.g. the cleaner only on Tuesdays 9-13): it returns the roles as a table, and the cloud gets each change within about 15 s; nil, an empty table or an error hide the dashboard from everyone in the cloud.
-- @param ... string|function Role names: a-z, 0-9, - and _, as in the cloud; or one function returning them
-- @api public
function DashboardBuilder:roles(...)
    local where = 'dash:roles'
    if not self._remote then error(where .. ': call :remote() first', 2) end
    local list = { ... }
    if #list == 0 then error(where .. ': expects at least one role', 2) end
    if type(list[1]) == 'function' then
        if #list > 1 then error(where .. ': expects role names or one function', 2) end
        self._remote.roles = list[1]
        return self
    end
    local bad = badRole(list)
    if bad then error(where .. ': invalid role "' .. bad .. '" (a-z, 0-9, - and _, as in the cloud)', 2) end
    self._remote.roles = list
    return self
end

-- Car dashboards (#468): a few one-tap widgets the apps show on a car's screen. In a function of
-- its own: the chunk is at Lua's limit of constants and registers.
;(function()
function DashboardBuilder._carLimits()
    return { max = 6, label = 12, name = 60, types = { toggle = true, button = true, gate = true, cover = true } }
end

--- Mark the dashboard for the apps' car screen: at most 6 widgets in one section (no header), only toggle, button, gate (with hold = false) and cover, no hold, no visible, no remote = false, no lan = true (a car is away from home); it must be :remote(). It may have :remote({ pin = true }) with its :pin(): the apps keep the PIN on the phone behind Face ID or the fingerprint and send it with the action; it is never typed in the car. Checked when the module loads; it stays an ordinary dashboard too. A label over 12 characters is cut in the car (a warning).
-- @api public
function DashboardBuilder:car()
    self:_markCar(3)
    return self
end

--- Mark the dashboard for the apps' car screen (see DashboardBuilder:car).
-- @api public
function SectionHandle:car()
    self._builder:_markCar(3)
    return self
end

-- :car(); level points the errors at the module's line
function DashboardBuilder:_markCar(level)
    local where = 'dash:car'
    if self._dynamic then error(where .. ': a car dashboard is built once (Dashboard.new, not Dashboard.dynamic)', level) end
    local n = 0
    for _, sec in ipairs(self._sections) do
        if sec._isHeader or sec._floor or sec._area then
            error(where .. ': a car dashboard has one section of its own widgets, no header, floor or area', level)
        end
        if sec._visible then error(where .. ': visible is not for the car screen, its grid is fixed', level) end
        for _, w in ipairs(sec.widgets) do
            n = n + 1
            self:_carWidget(w, n, level + 1)
        end
    end
    if #self._sections > 1 then error(where .. ': a car dashboard has one section', level) end
    self._car = true
end

-- Refuses a widget a car screen cannot show or tap; w is the n-th, level as error()'s
function DashboardBuilder:_carWidget(w, n, level)
    local car = DashboardBuilder._carLimits()
    local where = 'dash:car: widget "' .. tostring(w.id) .. '"'
    if n > car.max then error('dash:car: at most ' .. car.max .. ' widgets on a car dashboard', level) end
    if not car.types[w.type] then
        error(where .. ': a ' .. tostring(w.type) .. ' is not for the car screen (toggle, button, gate, cover)', level)
    end
    if type(w.id) ~= 'string' or #w.id > 64 or not w.id:match('^[A-Za-z0-9_%-]+$') then
        error(where .. ': the id of a car widget is letters, digits, - and _ (at most 64)', level)
    end
    if w.hold then
        error(where .. (w.type == 'gate' and ': a gate holds Open and Close unless hold = false, and a car only taps'
            or ': hold is not for the car screen, a car only taps'), level)
    end
    if type(w.opts) == 'table' and w.opts.remote == false then
        error(where .. ': remote = false would be an empty tile in the car', level)
    end
    if type(w.opts) == 'table' and w.opts.visible ~= nil then
        error(where .. ': visible is not for the car screen, its grid is fixed', level)
    end
    if w.type == 'cover' and (type(w.fns) ~= 'table' or type(w.fns.open) ~= 'function') then
        error(where .. ': a cover in the car needs fns.open', level)
    end
    if type(w.label) == 'string' and select(2, w.label:gsub('[^\128-\191]', '')) > car.label then
        Logger:getShared():warn("[DASHBOARD] %s: car widget '%s': label '%s' is cut in the car after about %d characters",
            tostring(self._id), w.id, w.label, car.label)
    end
end

-- A car dashboard's widgets as the car's grid draws them: no state; confirm and readonly from the widget
function DashboardBuilder._carItems(dash)
    local items, max = {}, DashboardBuilder._carLimits().name
    for _, sec in ipairs(dash._sections) do
        for _, w in ipairs(sec.widgets) do
            local opts = type(w.opts) == 'table' and w.opts or {}
            -- remote = false was refused when added; an opts table changed later still stays out
            if opts.remote ~= false then items[#items + 1] = DashboardBuilder._carItem(w, opts, max) end
        end
    end
    return items
end

-- One widget as an item; its name cut at max characters, as the cloud cuts it
function DashboardBuilder._carItem(w, opts, max)
    local r = opts.remote
    local name = tostring(w.label or ''):match('^%s*(.-)%s*$')
    if select(2, name:gsub('[^\128-\191]', '')) > max then
        local cut, n = {}, 0
        for ch in name:gmatch('[^\128-\191][\128-\191]*') do
            n = n + 1
            if n > max then break end
            cut[n] = ch
        end
        name = table.concat(cut):match('^(.-)%s*$')
    end
    local it = { id = w.id, name = name ~= '' and name or w.id, type = w.type }
    if type(w.icon) == 'string' and #w.icon <= 40 and w.icon:match('^[a-z0-9][a-z0-9-]*$') then it.icon = w.icon end
    if opts.confirm or (type(r) == 'table' and r.confirm) then it.confirm = true end
    if r == 'readonly' then it.readonly = true end
    local fns = w.type == 'gate' and opts or w.type == 'cover' and w.fns or nil
    if fns then
        it.close = type(fns.close) == 'function' or nil
        it.stop = type(fns.stop) == 'function' or nil
    end
    return it
end
end)()

-- The roles in effect now: the list, or what the function returns; nil hides the dashboard
local function remoteRoles(id, roles)
    if type(roles) ~= 'function' then return roles end
    local ok, list = pcall(roles)
    local bad = ok and type(list) == 'table' and badRole(list)
    if not ok or bad then
        Logger:getShared():warn("[DASHBOARD] roles of '" .. id .. "': "
            .. (ok and ('invalid role "' .. bad .. '"') or tostring(list)))
        return nil
    end
    if type(list) ~= 'table' or #list == 0 then return nil end
    return list
end

--- Start a header section (must be called before any section).
-- @api public
function DashboardBuilder:header()
    if self._car then error('dash:car: a car dashboard has no header', 2) end
    if #self._sections > 0 then
        error('header() must be called before any section()')
    end
    local sec = { name = '', icon = '', widgets = {}, _isHeader = true }
    table.insert(self._sections, sec)
    self._currentSection = #self._sections
    return SectionHandle:new(self, self._currentSection)
end

--- Start a new named section for grouping widgets.
-- @param name string Section title
-- @param icon string Bootstrap icon name
-- @param opts table Optional: {columns=number, covers=true (the header counts the section's covers open, moving and closed), visible=function()->bool (false or nil hides the section; it also goes when none of its widgets is shown)}
-- @return SectionHandle Handle for adding widgets to this section
-- @api public
function DashboardBuilder:section(name, icon, opts)
    local h = self:_section(name, icon, opts) -- no tail call: errors count the levels
    return h
end

-- Errors name the module that called section() on the builder or a section
function DashboardBuilder:_section(name, icon, opts)
    opts = opts or {}
    if self._car and #self._sections > 0 then error('dash:car: a car dashboard has one section', 3) end
    if self._car and opts.visible ~= nil then error('dash:car: visible is not for the car screen, its grid is fixed', 3) end
    if opts.visible ~= nil and type(opts.visible) ~= 'function' then
        error('section("' .. tostring(name) .. '"): opts.visible must be a function', 3)
    end
    local sec = { name = name, icon = icon or '', widgets = {}, _columns = opts.columns, _covers = opts.covers == true or nil,
        _visible = opts.visible }
    table.insert(self._sections, sec)
    self._areaView = nil
    self._currentSection = #self._sections
    return SectionHandle:new(self, self._currentSection)
end

--- Add one section per area on a floor (expose(..., { area = "Salon", floor = "Parter" })),
-- each filled as section:area; areas with nothing to show are left out. Read each time the
-- dashboard is, so new areas show up. Start a section() to add widgets by hand after it.
-- With rooms = true: one section named after the floor with a room tile per area (section:room).
-- @param floor string Floor name
-- @param opts table Optional: {order={area, ...} (first, in this order; the rest by name), titles={[area]=title}, kinds, skip, rooms=true, visible=function()->bool (each of its sections)}
-- @api public
function DashboardBuilder:floor(floor, opts)
    local b = self:_floor(floor, opts) -- no tail call: errors count the levels
    return b
end

--- Set the part of the page the last section takes (see SectionHandle:part); after dash:floor(), each of its sections.
-- @param p string "full", "half", "third" or "quarter"
-- @api public
function DashboardBuilder:part(p)
    SectionHandle._setPart(self._sections[#self._sections], p, 3)
    return self
end

--- Add a room tile to the current section (see SectionHandle:room).
-- @param id string Unique widget identifier
-- @param area string Area name, or a list of names
-- @param opts table Optional: as SectionHandle:room
-- @api public
function DashboardBuilder:room(id, area, opts)
    if not self._currentSection then
        error('section:room: call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:room("' .. tostring(id) .. '"): a room tile goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, roomWidget(id, area, opts))
    self._hasAreas = true
    return self
end

-- Errors name the module that called floor() on the builder or a section
function DashboardBuilder:_floor(floor, opts)
    if self._car then error('dash:car: a car dashboard has its own widgets, no floor', 3) end
    if type(floor) ~= 'string' or floor == '' then
        error('dash:floor: expected a floor name, got ' .. type(floor), 3)
    end
    local spec = areaSpec('dash:floor', opts, FLOOR_KEYS, 4)
    spec.floor = floor
    table.insert(self._sections, { name = floor, icon = '', widgets = {}, _floor = spec })
    self._areaView = nil
    self._currentSection = nil
    self._hasAreas = true
    return self
end

-- Internal: add widget to a section
function DashboardBuilder:_addWidget(sectionIndex, widget)
    local sec = self._sections[sectionIndex]
    if not sec then
        error('No section at index ' .. tostring(sectionIndex))
    end
    -- _group_N and _section_N are the page's own keys, area: is section:area's; level 3: the module calling a widget method
    if widget.type ~= 'group' and type(widget.id) == 'string'
        and (widget.id:sub(1, 7) == '_group_' or widget.id:sub(1, 9) == '_section_') then
        error('widget id "' .. widget.id .. '": ids starting with _group_ or _section_ are reserved', 3)
    end
    if type(widget.id) == 'string' and widget.id:sub(1, #AREA_ID) == AREA_ID then
        error('widget id "' .. widget.id .. '": ids starting with "' .. AREA_ID .. '" are kept for section:area', 3)
    end
    if widget.id == '_hidden' then error('widget id "_hidden" is reserved', 3) end
    if type(widget.opts) == 'table' and widget.opts.visible ~= nil and type(widget.opts.visible) ~= 'function' then
        local name = 'widget "' .. tostring(widget.id) .. '"'
        if widget.type == 'group' then name = 'group "' .. tostring(widget.label) .. '"' end
        error(name .. ': opts.visible must be a function', 3)
    end
    local r = type(widget.opts) == 'table' and widget.opts.remote
    if r ~= nil and r ~= false and r ~= 'readonly'
        and not (type(r) == 'table' and next(r) == 'confirm' and next(r, 'confirm') == nil and type(r.confirm) == 'boolean') then
        error('widget "' .. tostring(widget.id) .. '": opts.remote is false, "readonly" or { confirm = true }', 3)
    end
    if type(r) == 'table' and widget.type ~= 'button' and widget.type ~= 'scene' then
        error('widget "' .. tostring(widget.id) .. '": opts.remote = { confirm = true } is for buttons and scenes', 3)
    end
    if self._car then self:_carWidget(widget, #sec.widgets + 1, 4) end
    table.insert(sec.widgets, widget)
    self._areaView = nil
end

--- Add a button widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "power", "door-open")
-- @param onTap function Callback fired on button press: function()
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool, confirm=string, hold=true|ms (press and hold 800 ms or 300-5000 ms; not with confirm)}
-- @api public
function DashboardBuilder:button(id, label, icon, onTap, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, holdWidget('section:button', {
        id = id, type = 'button', label = label, icon = icon,
        onTap = onTap, opts = opts or {}
    }, 3))
    return self
end

--- Add a toggle widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "lightbulb", "lamp")
-- @param getValue function Returns current state: function() -> boolean|number (truthy=on)
-- @param onToggle function Called with desired state: function(bool) — use switchOn/switchOff, NOT toggle()
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool, hold=true|ms (press and hold 800 ms or 300-5000 ms to switch)}
-- @api public
function DashboardBuilder:toggle(id, label, icon, getValue, onToggle, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, holdWidget('section:toggle', {
        id = id, type = 'toggle', label = label, icon = icon,
        getValue = getValue, onToggle = onToggle, opts = opts or {}
    }, 3))
    return self
end

--- Add a slider widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param min number Minimum slider value
-- @param max number Maximum slider value
-- @param getValue function Returns current value: function() -> number
-- @param onSet function Called with new value: function(number)
-- @param opts table Optional: {step=number, unit=string, icon=string, disabled=function()->bool, visible=function()->bool}
-- @api public
function DashboardBuilder:slider(id, label, min, max, getValue, onSet, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, {
        id = id, type = 'slider', label = label,
        min = min, max = max,
        getValue = getValue, onSet = onSet, opts = opts or {}
    })
    return self
end

--- Add a status widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "thermometer-half", "droplet")
-- @param getValue function Returns current value: function() -> number|string
-- @param unit string Unit suffix displayed after value (e.g., "°C", "%", "lx")
-- @param opts table Optional: {decimals=0-6 (a number is shown rounded to that many places), disabled=function()->bool, visible=function()->bool, color=string|function()->string|nil}
-- @api public
function DashboardBuilder:status(id, label, icon, getValue, unit, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    checkDecimals('dash:status', id, opts)
    self:_addWidget(self._currentSection, {
        id = id, type = 'status', label = label, icon = icon,
        getValue = getValue, unit = unit or '', opts = opts or {}
    })
    return self
end

--- Add a link widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name
-- @param url string|function http(s):// URL, a path starting with /, tel:, mailto: or a dashboard id; or function() -> one of these (anything else: no link, the tile disabled)
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function DashboardBuilder:link(id, label, icon, url, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if type(url) ~= 'function' then url = checkLink('link("' .. tostring(id) .. '"): url', url, 3, true) end
    self:_addWidget(self._currentSection, { id = id, type = 'link', label = label, icon = icon,
        url = url, opts = opts or {} })
    return self
end

--- Add a chart widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label (e.g., "Temperatura 24h")
-- @param metricPath string Metric path registered via metric() (e.g., "temp:salon", "salda:outsideAir"), or one vCLU writes itself: "vclu:disk_free_bytes", "vclu:history_bytes", "vclu:log_bytes_per_hour" (every 15 min), "runtime:memory_mb", "runtime:goroutines" (every minute), "matter:devices", "matter:fabrics", "matter:sessions", "matter:commands", "matter:failures" (every minute while the Matter bridge runs; commands and failures in that minute), "runtime:busy_percent", "runtime:loop_lag_ms" (every 10 s)
-- @param opts table Optional: {range=string (any duration such as "30m", "2h", "24h", "7d"; default "2h", or the first of ranges; 30m/2h/24h/7d have tuned refresh, others refresh every 60 s), ranges={durations up to "366d"} (the viewer switches between them on the chart, e.g. {"24h", "7d", "30d", "90d", "365d"}; beyond what vCLU keeps the chart comes from the cloud for metrics with cloud = true), unit=string ("B" or "B/h": bytes shown in KB, MB, GB or TB), min=n, max=n (Y axis), fill=bool (default true), refresh=seconds, span=n, color=string, visible=function()->bool}
-- @api public
function DashboardBuilder:chart(id, label, metricPath, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, chartWidget(id, label, metricPath, opts))
    return self
end

--- Add a bar chart of a metric to the current section: one bar per hour, day, week or month of the house's zone.
-- @param id string Unique widget identifier
-- @param label string Display label (e.g., "Energia dziennie")
-- @param metricPath string Metric path registered via metric() (e.g., "energia:licznik"), or one vCLU writes itself (see chart), or a function returning the samples itself: function() -> {{t = unix seconds, v = number}, ...} (any order, up to 10000, read when the page asks, kept as long as the function keeps them; e.g. a plugin's manual meter readings)
-- @param opts table Optional: {range=string (a duration up to "366d"; default "7d"), bucket="1h"|"1d"|"1w"|"1mo" (weeks from Monday, calendar months; default "1h" below 2 days, "1d" up to 62, "1w" up to 182, else "1mo"; at most 744 bars), agg="avg"|"sum"|"max"|"min"|"delta" (default "avg", the mean of the samples; sum depends on the sampling interval; delta: what a growing counter such as a kWh meter added in each bar, a single bad reading or a reset adds nothing), unit=string ("B" or "B/h": bytes shown in KB, MB, GB or TB), decimals=0-6, color=string, compare=metricPath or function (a second bar beside each), compareLabel=string, visible=function()->bool, span=n, size=string, refresh=seconds (at least 30)}; samples are kept metrics.retentionDays (default 7) days, older ones come from the cloud for metrics with cloud = true
-- @api public
function DashboardBuilder:bars(id, label, metricPath, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, barsWidget(id, label, metricPath, opts))
    return self
end

--- Add a calendar widget to the current section: a month grid and the day of a tapped date.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param cal table Calendar from Calendar.new(...):build(), or its id
-- @param opts table Optional: {view="month"|"day", tags={...}, schedules={ids drawn as 24 h bars in the day view} or true for all of the calendar's,
--   holidays=true (holiday names, on by default), namedays=false (name days in the day view),
--   sun=true (sunrise and sunset in the day view, with :location()), span=n, visible=function()->bool}; what is off is not sent to the browser
-- @api public
function DashboardBuilder:calendar(id, label, cal, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, calendarWidget(id, label, cal, opts))
    return self
end

--- Add a schedule widget to the current section: the week of an editable calendar schedule,
-- edited on the page by who the schedule's :roles() allow.
-- A CLU's scheduler takes the calendar's place: schedule(id, label, _:get("CLU212345678.SCH0001"), opts),
-- its week plan in steps of 15 minutes, with a switch to start and stop it.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param cal table Calendar from Calendar.new(...):build(), or its id; or a CLU's scheduler (RemoteScheduler)
-- @param scheduleId string An editable schedule of the calendar (:schedule(...):editable()); with a scheduler, opts
-- @param opts table Optional: {span=n, visible=function()->bool, disabled=function()->bool, remote=false|'readonly'}
-- @usage dash:section("Ogrzewanie"):schedule("tydzien", "Tydzień", _:get("CLU212345678.SCH0001"))
-- @api public
function DashboardBuilder:schedule(id, label, cal, scheduleId, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, scheduleWidget(id, label, cal, scheduleId, opts))
    return self
end

--- Add an event scheduler widget: the rules of a CLU's event scheduler (EventScheduler), each
-- switched on and off and deleted, new ones added (time and days), the scheduler started and
-- stopped. The CLU keeps the rules: every change goes to it and the list is read back.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param obj table The scheduler, a RemoteEventScheduler: _:get("CLU212345678.SCH0001")
-- @param opts table Optional: {span=n, visible=function()->bool, disabled=function()->bool, remote=false|'readonly'}; a scheduler made readonly() is shown without controls
-- @usage dash:section("Ogród"):eventScheduler("podlewanie", "Podlewanie", _:get("CLU212345678.SCH0001"))
-- @api public
function DashboardBuilder:eventScheduler(id, label, obj, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:eventScheduler("' .. tostring(id) .. '"): an event scheduler goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, TextW.schedulerWidget(id, label, obj, opts))
    return self
end

--- Add a select widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name
-- @param options table Array of strings or {value=any, label=string} (a list, not a function)
-- @param getValue function Returns current selected value: function() -> any
-- @param onSelect function Called with selected value: function(any)
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function DashboardBuilder:select(id, label, icon, options, getValue, onSelect, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, {
        id = id, type = 'select', label = label, icon = icon,
        options = options, getValue = getValue, onSelect = onSelect, opts = opts or {}
    })
    return self
end

--- Add an image widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param url string|function Image URL, "media:<name>" (a picture of Media in the panel), or function() -> either
-- @param opts table Optional: {refresh=seconds (reloads the image), height=px, align="center"|"right" (the label), camera=id (the Camera.register camera it shows when url is not Camera.snapshotUrl(id); false: not a camera), visible=function()->bool}
-- @api public
function DashboardBuilder:image(id, label, url, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if type(opts) == 'table' and opts.camera ~= nil and opts.camera ~= false and (type(opts.camera) ~= 'string' or opts.camera == '') then
        error('image: camera is the id given to Camera.register', 2)
    end
    self:_addWidget(self._currentSection, {
        id = id, type = 'image', label = label,
        url = url, opts = opts or {}
    })
    return self
end

--- Add a framed page (a Grafana panel, a device's page) to the current section. The viewer's browser loads it,
-- not vclu. Never sent through vclu cloud: remote viewers do not see it. Not on a plugin's dashboard.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param url string An http:// or https:// address, at most 2048 characters
-- @param opts table Optional: {height=px (50-2000, default 300), aspect="16:9" (instead of height), fullscreen=true (a button opening the page over the whole dashboard), visible=function()->bool, span=n}
-- @api public
function DashboardBuilder:frame(id, label, url, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, frameWidget(id, label, url, opts, self._plugin))
    return self
end

--- Add a group label widget to the current section.
-- @param label string Group heading text
-- @param icon string Bootstrap icon name (optional)
-- @param opts table Optional: {visible=function()->bool (false or nil hides the label and the widgets after it, up to the next group)}
-- @api public
function DashboardBuilder:group(label, icon, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, {
        id = '_group_' .. tostring(#self._sections[self._currentSection].widgets),
        type = 'group', label = label, icon = icon, opts = groupOpts(label, opts, 3)
    })
    return self
end

--- Add a cover widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "arrows-expand")
-- @param fns table {getPosition=function()->number|nil, getState=function()->number|nil, open=function(), close=function(), stop=function(), set=function(position), getTilt=function()->number|nil, setTilt=function(angle)}
--   Buttons up/stop/down call open/stop/close. With set, a 0-100% slider is shown under them.
--   With setTilt, a 0-90° slat slider is shown while getTilt gives a number (0 = open, 90 = closed, as in Grenton).
--   Position 0 = closed, 100 = open, as in Grenton; nil (not reported yet) is shown as --.
--   getState lights the button of the movement: 0 = stopped, 1 = up, 2 = down.
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function DashboardBuilder:cover(id, label, icon, fns, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, {
        id = id, type = 'cover', label = label, icon = icon,
        fns = fns, opts = opts or {}
    })
    return self
end

--- Add a gate (or a door lock) to the current section: its state, Open, Close and Stop. Open and Close are pressed and held
-- (Close shown only with close), Stop is a tap.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param opts table {open=function() (required), close=function()?, stop=function()?, state=function()->"open"|"closed"|"opening"|"closing"|"moving"|nil, hold=true|false|ms (default true = 800 ms; 300-5000), icon=string (default "door-closed"), disabled=function()->bool, visible=function()->bool, span=n}
-- @api public
function DashboardBuilder:gate(id, label, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:gate("' .. tostring(id) .. '"): a gate goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, gateWidget(id, label, opts))
    return self
end

--- Add a cover group to the current section: one tile moving several covers, with their counts and average position.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param list table Covers (RemoteCover, VirtualCover) or their paths, _:byTag(...), or a function returning one (read each time; missing paths skipped)
--   Buttons up/stop/down call open/stop/close on each cover, the slider setPosition on those with a position,
--   the slat slider (shown when a cover reports getTilt) setTilt on those with a tilt; commands go out 50 ms apart
--   and a new movement (or slat) command drops what is left of the previous one; stop ends both.
-- @param opts table Optional: {icon=string (default "window"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function DashboardBuilder:covers(id, label, list, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:covers("' .. tostring(id) .. '"): a cover group goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, coversWidget(id, label, list, opts))
    return self
end

--- Add a media player to the current section: artwork, title and artist, previous/play-pause/next, volume, mute and power.
-- @param id string Unique widget identifier
-- @param label string Display label (e.g. the room)
-- @param src table A MusicCast device or a table of functions {getState, play?, pause?, next?, previous?, setVolume?, setMute?, on?, off?}
-- @param opts table Optional: {icon=string, disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function DashboardBuilder:player(id, label, src, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:player("' .. tostring(id) .. '"): a player goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, playerWidget(id, label, src, opts))
    return self
end

--- Add a weather forecast to the current section: the next days and a chart of the next hours.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param src function A function returning {days={...}, hours={...}, updated?} or nil, or the Weather plugin
-- @param opts table Optional: {days=1-7, hours=0-48, unit=string, icon=string, disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function DashboardBuilder:forecast(id, label, src, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:forecast("' .. tostring(id) .. '"): a forecast goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, forecastWidget(id, label, src, opts))
    return self
end

--- Add a table to the current section: rows from a function, in the columns of opts.columns.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param rows function Returns the rows: function() -> { {key=value, ...}, ... }
-- @param opts table {columns={{key, label?, unit?, decimals?, align?}, ...} (required), sort, desc, limit=1-200, color=function(row, key), icon, disabled, visible, span, size}
-- @api public
function DashboardBuilder:table(id, label, rows, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:table("' .. tostring(id) .. '"): a table goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, tableWidget(id, label, rows, opts))
    return self
end

--- Add an energy flow to the current section: PV, grid, battery and home with the power between them.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param opts table {pv=fn, grid=fn, battery=fn, batterySoc=fn, home=fn, unit="W"|"kW", invert={grid, battery}, today={pv, grid_import, grid_export, home}, icon=string, disabled=function()->bool, visible=function()->bool, span=n}
-- @api public
function DashboardBuilder:energy(id, label, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:energy("' .. tostring(id) .. '"): an energy flow goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, energyWidget(id, label, opts))
    return self
end

--- Add a dimmer widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "brightness-high")
-- @param fns table {get=function()->number(0-100), set=function(number 0-100), switchOn=function()?, switchOff=function()?, isOn=function()->bool? (default: get() > 0)}
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function DashboardBuilder:dimmer(id, label, icon, fns, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, {
        id = id, type = 'dimmer', label = label, icon = icon,
        fns = fns, opts = opts or {}
    })
    return self
end

--- Add a color picker widget to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string Bootstrap icon name (e.g., "palette")
-- @param fns table {getColor=function()->{r,g,b}, setColor=function(r,g,b), get?/set? brightness 0-100,
--   switchOn?, switchOff?, isOn?, getWhite?/setWhite? white 0-100}, or a RemoteRGBLight (white when it has one)
-- @param opts table Optional: {disabled=function()->bool, visible=function()->bool}
-- @api public
function DashboardBuilder:color(id, label, icon, fns, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    self:_addWidget(self._currentSection, {
        id = id, type = 'color', label = label, icon = icon,
        fns = colorFns(fns), opts = opts or {}
    })
    return self
end

--- Add a gauge to the current section: a value on an arc or a bar between min and max.
-- style="arc" (default) is a 240° arc with the value in the middle, "bar" a horizontal bar with the value at its right;
-- from each threshold's value on the fill takes its colour; a value outside min..max is drawn at the end, the number shows it as it is.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param getValue function Returns the value: function() -> number|nil (nil shows a dash)
-- @param opts table Optional: {min=0, max=100 (above min), unit=string, decimals=0-6, style="arc"|"bar", thresholds={{value, color}, ...} (ascending), target=number|function()->number|nil (a marker, e.g. a power limit), icon=string (default "speedometer2"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string (the fill below the first threshold)}
-- @api public
function DashboardBuilder:gauge(id, label, getValue, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:gauge("' .. tostring(id) .. '"): a gauge goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, gaugeWidget(id, label, getValue, opts))
    return self
end

--- Add to the current section a text field with a send button: onSubmit(text) gets the trimmed text (empty text is not sent).
-- onSubmit may return false, "message" (or nil, "message") to refuse: the message shows under the field
-- and the text stays; otherwise the field clears (a returned string is a toast).
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string|nil Bootstrap icon name (default "input-cursor-text")
-- @param onSubmit function Called with the text: function(text) -> nil | string | false, message
-- @param opts table Optional: {placeholder=string, button=string (a text button; default an icon), maxLength=1-1000 (default 200, checked by vCLU too), disabled=function()->bool, visible=function()->bool, span=n}
-- @api public
function DashboardBuilder:input(id, label, icon, onSubmit, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:input("' .. tostring(id) .. '"): a text field goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, inputWidget(id, label, icon, onSubmit, opts))
    return self
end

--- Add an editable list to the current section: items from getItems(), a checkbox with onToggle, a delete button with onDelete,
-- a text field below with onAdd (as section:input's onSubmit), the item's text edited in place with onEdit.
-- Items keep the order getItems gives;
-- done ones are struck through. An item id the page sends is checked against getItems() before a callback runs.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param getItems function Returns the items: function() -> { {id=string|number, label=string, done=bool?, note=string?}, ... }
-- @param opts table Optional: {onToggle=function(itemId, done), onDelete=function(itemId), onAdd=function(text) -> nil | string | false, message, onEdit=function(itemId, text) -> as onAdd (a tap on the item's text edits it), placeholder=string, empty=string (no items, default "—"), icon=string (default "list-check"), maxItems=1-1000 (shown, default 100), maxLength=1-1000 (onAdd's and onEdit's text, default 200), disabled=function()->bool, visible=function()->bool, span=n}
-- @api public
function DashboardBuilder:list(id, label, getItems, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:list("' .. tostring(id) .. '"): a list goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, listWidget(id, label, getItems, opts))
    return self
end

--- Add a colour temperature slider (warm to cool white) to the current section.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param fns table {getKelvin=function()->number|nil, setKelvin=function(kelvin), isOn?, switchOn?, switchOff?,
--   getBrightness?/setBrightness? 0-100}, or an object with getColorTemp/setColorTemp in kelvin (and its
--   switchOn/switchOff/getBrightness/setBrightness when it has them); a two-channel warm/cold white: require("lib/cct").mix(warm, cold)
--   The slider runs warm to cool over a gradient; the value shows as "3000 K" and a word (warm, neutral, cool).
--   A set outside min..max is clamped to it; a reading outside is shown as it is. A toggle when there are
--   switchOn and switchOff, a brightness slider when there are getBrightness and setBrightness.
-- @param opts table Optional: {min=2700, max=6500, step=50, unit="kelvin"|"mired" (the functions speak mireds, e.g. Zigbee color_temp), icon=string (default "lightbulb"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function DashboardBuilder:colorTemp(id, label, fns, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:colorTemp("' .. tostring(id) .. '"): a colour temperature goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, colorTempWidget(id, label, fns, opts))
    return self
end

--- Add a thermostat to the current section: current temperature, target and +/- for the target.
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param icon string|nil Bootstrap icon name (default "thermometer-half")
-- @param fns table {getCurrent=function()->number|nil, getTarget=function()->number|nil, setTarget=function(number)?,
--   getState=function()->number|bool? (1/true active, 0/false off), getMode=function()->number? (0 manual, 1 holiday,
--   2 schedule, 3 heat-up), setMode=function(value)? (with opts.modes)}, or a thermostat object (RemoteThermostat,
--   VirtualThermostat: getValue, getTarget, setSetpoint, getState, getMode, setMode?)
--   Shows the current temperature and the target ("--" until reported); + and - change the target by step and
--   setTarget is called once, 1 s after the last tap; the chosen value shows until the thermostat reports a
--   new target, at most 90 s. Without setTarget (or opts.readonly) there are no buttons; with getMode the
--   target is set only in manual mode (0), as lib/panel does. The action endpoint refuses a set outside min..max.
--   Modes: a switch under the target. A thermostat object gets the modes in its MODES and "off" (stop; another
--   mode starts it again) by itself: a VirtualThermostat manual (0) and holiday (1), a RemoteThermostat
--   manual, holiday and schedule (2, the CLU's AutoMode). A table of functions gets one with
--   fns.getMode, fns.setMode and opts.modes; getMode gives one of the values, setMode(value) gets the chosen one.
--   In a mode marked readonly (holiday, schedule) there are no + and -. opts.readonly locks the switch too.
-- @param opts table Optional: {min=5, max=35, step=0.5, unit="°C", readonly=bool or function()->bool (true: no buttons and no mode switch; a function locks them while it returns true), modes={ {value=number|string, label=string, icon=string?, readonly=bool? (no + and - in this mode)}, ... } or {[value]=label} (ordered by value) or false (no switch for an object), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}
-- @api public
function DashboardBuilder:thermostat(id, label, icon, fns, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:thermostat("' .. tostring(id) .. '"): a thermostat goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, thermostatWidget(id, label, icon, fns, opts))
    return self
end

--- Add a scene to the current section: a drawing described by data that the panel and the apps
-- draw and animate (as section:scene).
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param draw function Builds the scene: function(s) s:size(w, h); s:rect{...} end
-- @param opts table Optional: {values=function()->table, actions={name=function(value)}, icon, visible, span, size, remote}
-- @api public
function DashboardBuilder:scene(id, label, draw, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:scene("' .. tostring(id) .. '"): a scene goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, Draw._widget(self, id, label, draw, opts))
    return self
end

--- Add a widget a plugin or a module defines to the current section (as section:widget).
-- @param wtype string "<plugin>.<name>" or a module's "<set>.<name>"
-- @param id string Unique widget identifier
-- @param label string Display label
-- @param options table|nil The widget's options
-- @param opts table|nil {actions, icon, visible, span, size, remote}
-- @api public
function DashboardBuilder:widget(wtype, id, label, options, opts)
    if not self._currentSection then
        error('Call :section() before adding widgets (dash:floor() ends the current section)', 2)
    end
    if self._sections[self._currentSection]._isHeader then
        error('section:widget("' .. tostring(id) .. '"): a widget goes in a section, not the header', 2)
    end
    self:_addWidget(self._currentSection, Draw._placed(self, wtype, id, label, options, opts))
    return self
end

--- Conditional block: only execute fn if current time matches any of the given periods.
-- @param periods table|string Period name(s): "morning","afternoon","evening","night"
-- @param fn function Receives self (DashboardBuilder) as argument
-- @api public
function DashboardBuilder:when(periods, fn)
    if type(periods) == 'string' then periods = {periods} end
    local current = Dashboard.timeOfDay()
    for _, p in ipairs(periods) do
        if p == current then
            fn(self)
            return self
        end
    end
    return self
end

--- Finalize and register the dashboard in the global registry.
-- @api public
function DashboardBuilder:build()
    local b = self:_build(3) -- no tail call: errors count the levels
    return b
end

-- build(); level points a car dashboard's errors at the module's line
;(function()
function DashboardBuilder:_build(level)
    if self._remote and self._remote.pin and self._pin == nil then
        error('dash:remote({ pin = true }) needs the PIN: add :pin("1234"), or the apps never get this dashboard', level)
    end
    if self._car then
        if not self._remote then error('dash:car: a car dashboard is for the apps: call :remote()', level) end
        if self._remote.cloud == false then
            error('dash:car: a car is away from home: no remote({ lan = true }) on a car dashboard', level)
        end
        local sec = self._sections[1]
        if not sec or #sec.widgets == 0 then error('dash:car: a car dashboard needs a widget', level) end
    end
    -- Validate unique widget IDs (skip auto-generated group labels)
    local seen = {}
    for _, sec in ipairs(self._sections) do
        for _, w in ipairs(sec.widgets) do
            if w.type ~= 'group' then
                if seen[w.id] then
                    error('Duplicate widget ID "' .. w.id .. '" in dashboard "' .. self._id .. '"')
                end
                seen[w.id] = true
            end
        end
    end

    -- Store in global registry (idempotent — replaces previous)
    _dashboards[self._id] = self

    -- Track insertion order (avoid duplicates on rebuild)
    local found = false
    for _, oid in ipairs(_dashboardOrder) do
        if oid == self._id then found = true; break end
    end
    if not found then
        table.insert(_dashboardOrder, self._id)
    end

    return self
end
end)()

-- ==========================================================================
-- DashboardAPI — called from Go via LuaEngine.Execute()
-- ==========================================================================

local DashboardAPI = {}

-- Safe value getter: wraps getValue in pcall
local function safeGetValue(fn)
    if type(fn) ~= 'function' then return nil end
    local ok, val = pcall(fn)
    if ok then
        -- Remote CLU calls return strings via __go_send_command;
        -- convert numeric strings to numbers so JSON encodes them unquoted
        if type(val) == 'string' then
            local num = tonumber(val)
            if num then return num, nil end
        end
        return val, nil
    else
        return nil, __dash_error_text(val)
    end
end

-- A cover tile's slat angle: with setTilt, while getTilt gives a number
local function coverWidgetTilt(fns)
    if type(fns.setTilt) ~= 'function' then return nil end
    local v = tonumber((safeGetValue(fns.getTilt)))
    if v and v - v == 0 then return math.floor(math.max(0, math.min(90, v)) + 0.5) end
end

-- A group's covers and what its tile shows, read once per request
local function coversState(dashId, w, cache)
    local st = cache[w]
    if st then return st end
    local covers = coversResolve(dashId, w)
    local entry, readings = coversEntry(covers)
    st = { covers = covers, entry = entry, readings = readings }
    cache[w] = st
    return st
end

-- Header counts of a section with covers = true: each cover once within groups; a cover tile
-- counts on its own (its fns cannot be matched to an object)
local function sectionCoverCounts(dashId, sec, cache, hidden)
    local seen, readings = {}, {}
    for _, w in ipairs(sec.widgets) do
        if hidden[w] then
            -- a hidden tile is not counted
        elseif w.type == 'cover' and type(w.fns) == 'table' and not seen[w.fns] then
            seen[w.fns] = true
            readings[#readings + 1] = { position = tonumber((safeGetValue(w.fns.getPosition))),
                state = tonumber((safeGetValue(w.fns.getState))) }
        elseif w.type == 'covers' then
            local st = coversState(dashId, w, cache)
            for i, c in ipairs(st.covers) do
                if not seen[c] then
                    seen[c] = true
                    readings[#readings + 1] = st.readings[i]
                end
            end
        end
    end
    return coverCounts(readings)
end

-- Colour errors already logged, by "dashboard/widget"; a link tile's refused address as "link:dashboard/widget"
local _colorErrorLogged = {}

-- Safe colour: a string as is, a status tile's function's current string result, nil on error
local function safeColor(dashId, w)
    local c = w.opts.color
    if type(c) ~= 'function' then return c end
    if w.type ~= 'status' and w.type ~= 'chip' then return nil end
    local ok, val = pcall(c)
    if ok then
        if type(val) == 'string' then return val end
        return nil
    end
    local key = tostring(dashId) .. '/' .. tostring(w.id)
    if not _colorErrorLogged[key] then
        _colorErrorLogged[key] = true
        Logger:getShared():warn("[DASHBOARD] Color error for '%s': %s", key, tostring(val))
    end
    return nil
end

-- Safe disabled check
local function safeDisabled(opts)
    if not opts or type(opts.disabled) ~= 'function' then return false end
    local ok, val = pcall(opts.disabled)
    if ok then return val == true end
    return false
end

-- Visibility errors already logged, by "dashboard/key"
local _visibleErrorLogged = {}

-- opts.visible's answer: hidden while it returns false or nil; an error shows it (logged once)
local function safeVisible(dashId, key, fn)
    if type(fn) ~= 'function' then return true end
    local ok, val = pcall(fn)
    if ok then return val ~= nil and val ~= false end
    local k = tostring(dashId) .. '/' .. tostring(key)
    if not _visibleErrorLogged[k] then
        _visibleErrorLogged[k] = true
        Logger:getShared():warn("[DASHBOARD] Visible error for '%s': %s", k, tostring(val))
    end
    return true
end

-- A group label goes with its own visible, or when none of its widgets is shown
local function groupHidden(keys, skey, g)
    if g.w and (not g.own or (g.count > 0 and g.shown == 0)) then keys[skey .. '/' .. g.w.id] = true end
end

-- What visible hides in section si: hidden[widget] = true, keys as the page knows them (widget
-- ids, "_section_N", "_section_N/_group_M"); a section with no widget left goes too. State in
-- tables, no closures: a caught error in visible splits upvalues in gopher-lua
local function sectionHidden(dashId, si, sec, hidden, keys)
    -- a room's overlay goes with its tile (sections after the tiles')
    if sec._room then
        if keys[sec._room] then
            for _, w in ipairs(sec.widgets) do hidden[w] = true end
        end
        return
    end
    local skey = '_section_' .. (si - 1)
    local s = { shown = safeVisible(dashId, skey, sec._visible), count = 0, visible = 0 }
    local g = { own = true, count = 0, shown = 0 }
    for _, w in ipairs(sec.widgets) do
        if w.type == 'group' then
            groupHidden(keys, skey, g)
            g = { w = w, own = s.shown and safeVisible(dashId, skey .. '/' .. w.id, w.opts.visible), count = 0, shown = 0 }
        else
            local on = s.shown and g.own and safeVisible(dashId, w.id, w.opts.visible)
            s.count = s.count + 1
            g.count = g.count + 1
            if on then
                s.visible = s.visible + 1
                g.shown = g.shown + 1
            else
                hidden[w] = true
                -- a hidden chip is one without a state
                if w.type ~= 'chip' then keys[w.id] = true end
            end
        end
    end
    groupHidden(keys, skey, g)
    if not sec._isHeader and (not s.shown or (s.count > 0 and s.visible == 0)) then keys[skey] = true end
end

local function dashHidden(dashId, dash)
    local hidden, keys = {}, {}
    for si, sec in ipairs(dash._sections) do sectionHidden(dashId, si, sec, hidden, keys) end
    return hidden, keys
end

-- What fn gives goes into a class and a CSS value: an icon name, a colour name, #hex or rgb()/hsl()
local function chipIcon(v)
    if type(v) == 'string' and v:match('^[%w%-]+$') then return v end
end
local function chipColor(v)
    if type(v) ~= 'string' then return nil end
    if v:match('^%a+$') or v:match('^#%x+$') or v:match('^rgba?%([%d%.%%,%s]+%)$')
        or v:match('^hsla?%([%d%.%%,%s]+%)$') then
        return v
    end
end

-- A chip's state: {text, icon, color} as the page needs it, {error} when fn fails, nil hides it
local function chipState(dashId, w)
    local ok, val = pcall(w.chipFn)
    if not ok then return { error = __dash_error_text(val) } end
    if val == nil then return nil end
    local s = {}
    if type(val) == 'table' then
        -- no text: an icon-only chip (and a JSON object, never [])
        s.text = val.text ~= nil and tostring(val.text) or ''
        s.icon = chipIcon(val.icon)
        s.color = chipColor(val.color)
    elseif type(val) == 'string' or type(val) == 'number' then
        s.text = val
    else
        return { error = 'header:chip("' .. tostring(w.id) .. '"): fn must return a string, a table or nil, got ' .. type(val) }
    end
    if s.color == nil then s.color = chipColor(safeColor(dashId, w)) end
    return s
end

-- rows read and sorted at most; more are cut (and logged once)
local TABLE_MAX_INPUT = 1000
-- Inputs already cut, by "dashboard/widget"
local _tableCutLogged = {}

-- Text the way the page sorts it: case does not matter, digit runs compare as numbers ("2" < "10");
-- letters outside ASCII in byte order
local function naturalLess(a, b)
    a = a:lower()
    b = b:lower()
    local i, j = 1, 1
    while i <= #a and j <= #b do
        local _, ea = a:find('^%d+', i)
        local _, eb = b:find('^%d+', j)
        if ea and eb then
            local na, nb = tonumber(a:sub(i, ea)), tonumber(b:sub(j, eb))
            if na ~= nb then return na < nb end
            i = ea + 1
            j = eb + 1
        else
            local ca, cb = a:sub(i, i), b:sub(j, j)
            if ca ~= cb then return ca < cb end
            i = i + 1
            j = j + 1
        end
    end
    return i > #a and j <= #b
end

-- Sort order of table cells: numbers, text, booleans, empty last
local TABLE_RANK = { number = 1, string = 2, boolean = 3 }
local function tableRank(v)
    if type(v) == 'number' and v - v ~= 0 then return 4 end
    return TABLE_RANK[type(v)] or 4
end
local function tableLess(a, b)
    local ra, rb = tableRank(a), tableRank(b)
    if ra ~= rb then return ra < rb end
    if ra == 3 then return a == false and b == true end
    if ra == 4 then return false end
    if ra == 2 then return naturalLess(a, b) end
    return a < b
end

-- A decimal numeral ("21.5", "-3"), not hex, an exponent or "inf"
local function decimalText(s)
    return s:match('^%s*[-+]?[%d%.]+%s*$') ~= nil
end

-- tableState without the guard: any error here is the tile's error
local function tableRows(dashId, w)
    local where = 'section:table("' .. tostring(w.id) .. '")'
    local list = w.fn()
    if list == nil then list = {} end
    if type(list) ~= 'table' then return { error = where .. ': rows must return a list of tables, got ' .. type(list) } end
    -- a list 1..n: a map or a list with holes would lose rows without a word
    local n, keys = 0, 0
    for _ in ipairs(list) do n = n + 1 end
    for _ in pairs(list) do keys = keys + 1 end
    if keys ~= n then
        return { error = where .. ': rows must return a list (keys 1..n without holes), got ' .. keys .. ' keys and ' .. n .. ' in a row' }
    end
    if n > TABLE_MAX_INPUT then
        local logKey = tostring(dashId) .. '/' .. tostring(w.id)
        if not _tableCutLogged[logKey] then
            _tableCutLogged[logKey] = true
            Logger:getShared():warn("[DASHBOARD] Table '%s': %d rows, only the first %d are read", logKey, n, TABLE_MAX_INPUT)
        end
    end
    local rows = {}
    for i = 1, math.min(n, TABLE_MAX_INPUT) do
        local r = list[i]
        if type(r) ~= 'table' then
            return { error = where .. ': row ' .. i .. ' must be a table, got ' .. type(r) }
        end
        local v = {}
        for _, col in ipairs(w.columns) do
            local x = r[col.key]
            -- a Remote object's value comes as text: a column with decimals is a number
            if type(x) == 'string' and col.decimals and decimalText(x) then x = tonumber(x) or x end
            if type(x) == 'number' and x - x ~= 0 then x = nil end
            if x ~= nil and type(x) ~= 'number' and type(x) ~= 'string' and type(x) ~= 'boolean' then
                return { error = where .. ': row ' .. i .. ' "' .. col.key .. '" must be a number, text or boolean, got ' .. type(x) }
            end
            v[col.key] = x
        end
        rows[i] = { r = r, v = v, i = i }
    end
    local key, desc = w.opts.sort, w.opts.desc == true
    if key then
        -- stable: equal cells keep the order rows gave them; empty cells last both ways
        table.sort(rows, function(a, b)
            local x, y = a.v[key], b.v[key]
            local ex, ey = tableRank(x) == 4, tableRank(y) == 4
            if ex ~= ey then return ey end
            if desc then
                x = b.v[key]
                y = a.v[key]
            end
            if tableLess(x, y) then return true end
            if tableLess(y, x) then return false end
            return a.i < b.i
        end)
    end
    local out = {}
    local limit = math.min(w.opts.limit or TABLE_MAX_ROWS, TABLE_MAX_ROWS)
    for i = 1, math.min(#rows, limit) do
        local row = rows[i]
        local c = {}
        if w.opts.color then
            for _, col in ipairs(w.columns) do
                local okc, cv = pcall(w.opts.color, row.r, col.key)
                if okc then
                    c[col.key] = chipColor(cv)
                else
                    local logKey = tostring(dashId) .. '/' .. tostring(w.id)
                    if not _colorErrorLogged[logKey] then
                        _colorErrorLogged[logKey] = true
                        Logger:getShared():warn("[DASHBOARD] Color error for '%s': %s", logKey, tostring(cv))
                    end
                end
            end
        end
        -- no colours: no key (an empty table would go out as [])
        if next(c) then out[i] = { v = row.v, c = c } else out[i] = { v = row.v } end
    end
    return { rows = out, total = n }
end

-- A table's rows as the page needs them: {rows = {{v = {key = value}, c = {key = colour}}}, total},
-- or {error} when rows fails, gives something that is not a list of tables, or a row cannot be read
local function tableState(dashId, w)
    local ok, st = pcall(tableRows, dashId, w)
    if not ok then return { error = __dash_error_text(st) } end
    return st
end

-- Problems with a room's temperature or humidity already logged, by "dashboard/widget/kind"
local _roomLogged = {}

-- A finite number to one decimal, or nil
local function round1n(v)
    v = tonumber(v)
    if v == nil or v - v ~= 0 then return nil end
    return math.floor(v * 10 + 0.5) / 10
end

-- A room's temperature or humidity: opts as a path (exposed, else in the registry) or a
-- function, else the average of the area's devices of that kind; nil when there is none
local function roomClimate(dashId, w, kind)
    local src = w['_' .. kind]
    local function fail(msg)
        local key = tostring(dashId) .. '/' .. tostring(w.id) .. '/' .. kind
        if not _roomLogged[key] then
            _roomLogged[key] = true
            Logger:getShared():warn("[DASHBOARD] Room '%s/%s': %s %s", tostring(dashId), tostring(w.id), kind, msg)
        end
    end
    if type(src) == 'function' then
        local ok, v = pcall(src)
        if not ok then fail('failed: ' .. tostring(v)); return nil end
        return round1n(v)
    elseif type(src) == 'string' then
        local h = ExposedObjects and ExposedObjects:get(src)
        local o = h or (_registry and _registry:get(src))
        if type(o) ~= 'table' or type(o.getValue) ~= 'function' then fail("path '" .. src .. "' not found"); return nil end
        local ok, v = pcall(o.getValue, o)
        return ok and round1n(v) or nil
    end
    local sum, n = 0, 0
    for _, h in ipairs(w._sensors[kind]) do
        local v = round1n(h:getValue())
        if v then sum = sum + v; n = n + 1 end
    end
    if n > 0 then return round1n(sum / n) end
end

-- What a room tile shows: lights, dimmers and switches on, covers open (moving counts), how many
-- are unknown (not reported, or their CLU does not answer), its climate
local function roomState(dashId, w)
    local on, unknown, readings = 0, 0, {}
    for _, x in ipairs(w._items) do
        local h = x._h
        local counted = h.type == 'cover' or h.type == 'light' or h.type == 'dimmer' or h.type == 'switch'
        if counted and not h:isAvailable() then
            unknown = unknown + 1
        elseif h.type == 'cover' then
            readings[#readings + 1] = coverReading(h.object)
        elseif counted then
            local ok, v = pcall(h.getValue, h)
            if ok and v == nil then unknown = unknown + 1
            elseif ok and isOn(v) then on = on + 1 end
        end
    end
    local c = coverCounts(readings)
    return { on = on, open = c.open + c.moving, moving = c.moving, unknown = unknown + c.unknown,
        temperature = roomClimate(dashId, w, 'temperature'), humidity = roomClimate(dashId, w, 'humidity') }
end

--- Internal: resolve a dashboard entry. For dynamic dashboards, rebuilds fresh.
-- bare: without filling area sections (auth and PIN need no widgets)
local function resolveDashboard(id, bare)
    local entry = _dashboards[id]
    if not entry or entry._off then return nil end -- a plugin's dashboard its user turned off
    if not entry._isDynamic then return bare and entry or expandAreas(entry) end

    -- Dynamic: create fresh builder, call user function, auto-build
    local builder = DashboardBuilder:new(id)
    builder._dynamic = true -- a scene is built again only when the period changes
    local ok, err = pcall(entry._builderFn, builder)
    if not ok then
        Logger:getShared():warn("[DASHBOARD] Dynamic build error for '" .. id .. "': " .. tostring(err))
        return nil
    end
    -- Auto-build if the function didn't call build()
    if not _dashboards[id] or _dashboards[id]._isDynamic then
        ok, err = pcall(builder.build, builder) -- a refused dashboard is this one's error, not every list's
        if not ok then
            _dashboards[id] = entry
            Logger:getShared():warn("[DASHBOARD] Dynamic build error for '" .. id .. "': " .. tostring(err))
            return nil
        end
    end
    local result = _dashboards[id]
    -- Restore the dynamic sentinel so next call rebuilds again
    _dashboards[id] = entry
    return bare and result or expandAreas(result)
end

-- ---------- schedule widget ----------

-- The calendar and the week of a schedule widget, or nil and the error.
local function scheduleOf(w)
    local cal = Calendar and Calendar.get(w.calendar)
    if not cal then return nil, nil, 'calendar "' .. w.calendar .. '" not built' end
    local ok, wk = pcall(cal.week, cal, w.schedule)
    if not ok then return nil, nil, (tostring(wk):gsub('^[^\n]-:%d+: ', '')) end
    return cal, wk
end

-- Values of a schedule widget: the value now and the next change as text (for a client that
-- does not know the type), the value and the week's version.
local function scheduleState(w)
    if w.obj then return TextW.cluWeekState(w.obj) end
    local cal, wk, err = scheduleOf(w)
    if not cal then return { error = err } end
    local now = cal:value(w.schedule)
    if now == nil then return { value = '…', version = wk.version } end
    local text = tostring(now)
    local n = cal:nextChange(w.schedule)
    if n then
        local at = datetime.fromTimestamp(n.at)
        local fmt = cal:day(n.at).date == cal:day().date and '15:04' or '02.01 15:04'
        text = text .. ' → ' .. tostring(n.value) .. ' ' .. datetime.format(at, fmt)
    end
    return { value = text, now = now, color = cal:color(w.schedule), version = wk.version }
end

-- The request's context as Go passes it: role (the membership role through the cloud, nil for
-- the house), roles (the home roles as JSON text, when the house knows them), client (a client
-- of the device API), valueJSON (an action's value as JSON text).
local function ctxRoles(ctx)
    if type(ctx.roles) ~= 'string' then return nil end
    local ok, list = pcall(JSON.decode, ctx.roles)
    if ok and type(list) == 'table' then return list end
    return nil
end

-- Whether this viewer may change what widget w shows (a schedule's week, a calendar's events)
-- that names roles (nil: none); the same answer for the flag the page shows and for the action.
local function mayEdit(dash, w, roles, ctx)
    if safeDisabled(w.opts) then return false end
    if ctx.role == nil then
        -- the house: a page anyone on the LAN opens does not get round the roles
        return roles == nil or dash._auth == 'pin' or dash._auth == 'session'
    end
    if ctx.client == true or dash._readonly[w] then return false end
    if roles == nil or ctx.role == 'owner' or ctx.role == 'admin' then return true end
    for _, r in ipairs(ctxRoles(ctx) or {}) do
        for _, x in ipairs(roles) do
            if r == x then return true end
        end
    end
    return false
end

local function mayEditSchedule(dash, w, wk, ctx) return mayEdit(dash, w, wk.roles, ctx) end

local function mayEditCalendar(dash, w, cal, ctx) return cal.editable and mayEdit(dash, w, cal.roles, ctx) end

local function findWidget(dash, widgetId, wtype)
    for _, sec in ipairs(dash._sections) do
        for _, x in ipairs(sec.widgets) do
            if x.id == widgetId and (wtype == nil or x.type == wtype) then return x end
        end
    end
end

-- Remote viewers (vclu cloud, docs/protocol.md in vclu-cloud, section 8). Go passes the role
-- only for requests through the cloud's tunnel or with a local token; nil is the house.

-- The way the current remote request came ("lan" or "cloud"), set by DashboardAPI._via; nil
-- when the caller did not say (only the list decides then)
local _viewWay

-- The role of a remote request, noting the way it came for remoteAccess
function DashboardAPI._via(role, way)
    _viewWay = (way == 'lan' or way == 'cloud') and way or nil
    return role
end

-- 'full' or nil: whether a remote viewer sees the dashboard. Which people may is the cloud's
-- (its roles); here whether it leaves the house at all, and on the request's way.
local function remoteAccess(dash)
    local r = dash._remote
    if not r then return nil end
    if _viewWay == 'cloud' and r.cloud == false then return nil end
    if r.pin and not dash._pin then return nil end -- asks for a PIN it does not have: closed
    return 'full'
end

local function widgetRemote(w)
    if w.type == 'frame' then return false end -- a framed page stays at home (#374)
    if type(w.opts) == 'table' then return w.opts.remote end -- false is an answer, not "no"
    return nil
end

-- What a remote viewer gets of a resolved dashboard: widgets with remote = false left out,
-- the ones it cannot act on in _readonly (by widget, as the original tables are cache keys).
local function remoteView(dash, role)
    local access = remoteAccess(dash)
    if not access then return nil end
    local sections, readonly = {}, {}
    for i, sec in ipairs(dash._sections) do
        local widgets = {}
        for _, w in ipairs(sec.widgets) do
            local r = widgetRemote(w)
            if r ~= false then
                if access == 'readonly' or r == 'readonly' then readonly[w] = true end
                widgets[#widgets + 1] = w
            end
        end
        sections[i] = setmetatable({ widgets = widgets }, { __index = sec })
    end
    return setmetatable({ _sections = sections, _readonly = readonly, _access = access }, { __index = dash })
end

-- The dashboard as the house (role nil) or a remote viewer sees it; nil when it may not.
local function resolveFor(id, role, bare)
    local dash = resolveDashboard(id, bare)
    if not dash or role == nil then return dash end
    return remoteView(dash, role)
end

-- Whether a remote viewer of dash gets a tab to otherId: it is offered on every way dash is, so
-- a tab never names a dashboard the viewer's way does not serve (a LAN-only one through the cloud)
function DashboardBuilder._tabFor(otherId, role, dash)
    local other = resolveFor(otherId, role, true)
    local a = other and other._remote
    return a and (a.cloud ~= false or dash._remote.cloud == false)
end

-- The auth a viewer passes: remotely only the PIN, and only with remote{pin = true}.
local function authFor(dash, role)
    if role == nil then return dash._auth end
    return dash._remote.pin and 'pin' or 'public'
end

--- Get auth type and poll interval for a dashboard (lightweight, no getValue calls)
-- @param id string Dashboard ID
-- @param role string|nil The remote viewer's role, nil for the house
-- @return string JSON {auth, poll}
function DashboardAPI.getAuth(id, role)
    local dash = resolveFor(id, role, true)
    if not dash then
        return JSON.encode({ error = 'Dashboard not found' })
    end
    return JSON.encode({ auth = authFor(dash, role), poll = dash._poll })
end

--- The dashboards reachable from the apps: way "cloud" for the cloud's "dashboards" message (only
-- those offered there, nothing else of them), nil for all of them (the LAN listener)
-- @return string JSON array of {id, name, icon, roles, pin, car?, items?} (roles empty for every member),
--   with lan = true on those only on the home network unless way is "cloud"; a car dashboard (:car())
--   carries its widgets as items, never its PIN
function DashboardAPI.remoteList(way)
    local out = {}
    for _, id in ipairs(_dashboardOrder) do
        local dash = _dashboards[id] and resolveDashboard(id, true)
        local r = dash and dash._remote
        local on = r and (way ~= 'cloud' or r.cloud ~= false)
        local roles = on and not (r.pin and not dash._pin) and remoteRoles(id, r.roles)
        if roles then
            local e = { id = id, name = tostring(dash._name), icon = dash._icon, roles = roles, pin = r.pin }
            if r.cloud == false then
                e.lan = true
            elseif dash._car then
                e.car, e.items = true, DashboardBuilder._carItems(dash)
            end
            out[#out + 1] = e
        end
    end
    return JSON.encode(out)
end

-- Whether dashboard id is offered to the apps only on the LAN (:remote({lan = true})): its id
-- must not reach the cloud, not even in a notification's open; and whether it is a dashboard
function DashboardAPI._lanOnly(id)
    local known = type(id) == 'string' and _dashboards[id] ~= nil
    local dash = known and resolveDashboard(id, true)
    return dash and dash._remote and dash._remote.cloud == false or false, known
end

--- Whether a camera is on a dashboard this remote viewer sees (an image widget showing it)
-- @param onlyJSON string|nil JSON array of the dashboard ids the viewer's roles reach (Go checks
--   :roles() against the person), nil for any remote one
-- @return string JSON {used=bool, dashboards=[ids showing it]} (dashboards only when used)
function DashboardAPI.remoteCamera(cam, role, onlyJSON)
    -- only a camera Lua registers now: Go may still know one removed before a reload
    if Camera == nil or Camera._registry[cam] == nil then return JSON.encode({ used = false }) end
    local only
    if onlyJSON ~= nil then
        local ok, list = pcall(JSON.decode, onlyJSON)
        if not ok or type(list) ~= 'table' then return JSON.encode({ used = false }) end
        only = {}
        for _, id in ipairs(list) do only[id] = true end
    end
    local found = {}
    for _, id in ipairs(_dashboardOrder) do
        local dash = _dashboards[id] and (not only or only[id]) and resolveFor(id, role)
        if dash and not dash._plugin then -- a plugin's dashboard has no camera of the house
            local shown = false
            for _, sec in ipairs(dash._sections) do
                for _, w in ipairs(sec.widgets) do
                    if not shown and w.type == 'image' then
                        local url = w.url
                        if type(url) == 'function' then
                            local ok, u = pcall(url)
                            url = ok and u or nil
                        end
                        shown = Camera ~= nil and Camera._ofImage(w.opts, url) == cam
                    end
                end
            end
            if shown then found[#found + 1] = id end
        end
    end
    if #found == 0 then return JSON.encode({ used = false }) end
    return JSON.encode({ used = true, dashboards = found })
end

--- Whether the dashboard's theme is a function, as its last definition had it (a dynamic one's
-- too): its definition is not kept between requests
function DashboardAPI.themeLive(id)
    return Dashboard._themeLive[tostring(id)] == true
end

--- What the home-screen app of a dashboard needs: no widgets or values, any auth may read it
-- @param id string Dashboard ID
-- @return string JSON {name, auth, width, background} or {error}
function DashboardAPI.getAppInfo(id, role)
    local dash = resolveFor(id, role, true)
    if not dash then
        return JSON.encode({ error = 'Dashboard not found' })
    end
    -- the manifest is read without auth: a function's answer only for a public dashboard
    local theme = (type(dash._theme) ~= 'function' or authFor(dash, role) == 'public') and Dashboard._themeOf(dash, id) or {}
    return JSON.encode({
        name = tostring(dash._name),
        auth = authFor(dash, role),
        width = dash._width,
        background = type(theme.background) == 'string' and theme.background or nil,
    })
end

--- Whether the dashboard draws this metric (chart or status sparkline)
-- @return string JSON {used=bool, ranges=[...]} or {error=...}
function DashboardAPI.usesMetric(id, path, role)
    local dash = resolveFor(id, role)
    if not dash then
        return JSON.encode({ error = 'Dashboard not found' })
    end
    local ranges = {}
    local hidden = dashHidden(id, dash)
    for _, sec in ipairs(dash._sections) do
        for _, w in ipairs(sec.widgets) do
            if hidden[w] then
                -- a hidden chart or sparkline gets no data
            elseif w.type == 'chart' and w.metricPath == path then
                table.insert(ranges, w.range or w.opts.range or '2h')
                for _, r in ipairs(w.opts.ranges or {}) do table.insert(ranges, r) end
            elseif w.type == 'status' and w.opts and w.opts.spark == path then
                table.insert(ranges, w.opts.sparkRange or '2h')
            end
        end
    end
    if #ranges == 0 then return JSON.encode({ used = false }) end
    return JSON.encode({ used = true, ranges = ranges })
end

--- What a bars widget aggregates: its metrics, buckets and the house's zone
-- @return string JSON {path, compare, bucket, buckets, agg, zone} or {error, status}
--- Whether visible() hides the widget now: the server asks before it answers from its cache
-- @return boolean
function DashboardAPI.widgetHidden(id, widgetId, role)
    local dash = resolveFor(id, role)
    if not dash then return false end
    local hidden = dashHidden(id, dash)
    for i, sec in ipairs(dash._sections) do
        for j, w in ipairs(sec.widgets) do
            if w.id == widgetId then return hidden[w] == true end
        end
    end
    return false
end

function DashboardAPI.barsSpec(id, widgetId, role)
    -- A bars source function's samples, sorted: {{t, v}, ...}, or nil, error
    local function barsSamples(fn, where)
        local ok, list = pcall(fn)
        if not ok then return nil, tostring(list) end
        if list == nil then return {} end
        if type(list) ~= 'table' then return nil, where .. ': the function must return a list of {t, v}, got ' .. type(list) end
        local out = {}
        for i, smp in ipairs(list) do
            local t, v = type(smp) == 'table' and smp.t, type(smp) == 'table' and smp.v
            if type(t) ~= 'number' or t % 1 ~= 0 or type(v) ~= 'number' or v ~= v or v - v ~= 0 then
                return nil, where .. ': sample ' .. i .. ' must be {t = unix seconds, v = number}'
            end
            if t > 1e11 then return nil, where .. ': sample ' .. i .. ': t is unix seconds, not milliseconds' end
            if t < 0 then return nil, where .. ': sample ' .. i .. ': t is unix seconds, not below 0' end
            if i > 10000 then return nil, where .. ': more than 10000 samples' end
            out[i] = { t = t, v = v }
        end
        -- a hole or a key past the list would be left out without a word
        local n = 0
        for _ in pairs(list) do
            n = n + 1
            if n > #out then return nil, where .. ': the function must return a list of {t, v}, without holes or keys' end
        end
        table.sort(out, function(a, b) return a.t < b.t end)
        return out
    end
    local dash = resolveFor(id, role)
    if not dash then return JSON.encode({ error = 'Dashboard not found', status = 404 }) end
    for _, sec in ipairs(dash._sections) do
        for _, w in ipairs(sec.widgets) do
            if w.id == widgetId and w.type == 'bars' then
                if dashHidden(id, dash)[w] then return JSON.encode({ error = 'bars widget is hidden', status = 403 }) end
                local spec = { bucket = w.bucket, buckets = w.buckets, agg = w.agg, zone = __go_calendar_zone() }
                -- a function gives its samples here; a metric path is read by the server
                for key, src in pairs({ path = w.metricPath, compare = w.opts.compare }) do
                    if type(src) == 'function' then
                        local smp, err = barsSamples(src, 'section:bars("' .. tostring(w.id) .. '")')
                        if not smp then return JSON.encode({ error = err, status = 500 }) end
                        spec[key .. 'Samples'], spec[key .. 'Fn'] = smp, true
                    elseif dash._plugin and src ~= nil then
                        -- a plugin's bars come only from its own function
                        return JSON.encode({ error = 'bars widget reads no metric on a plugin dashboard', status = 403 })
                    else
                        spec[key] = src
                    end
                end
                return JSON.encode(spec)
            end
        end
    end
    return JSON.encode({ error = 'bars widget not on this dashboard', status = 403 })
end

local CALENDAR_CHIPS = 3      -- a month cell shows 3 events and "+n"
local CALENDAR_DAY_MAX = 300  -- events in one day view

--- Occurrences of a calendar widget's calendar for the days from..to ('YYYY-MM-DD', at most 42)
-- @return string JSON {today, now, ready, days=[{date, weekday, workday, holiday}], items=[...]},
--   or {error, status} with the HTTP status of a bad request
function DashboardAPI.calendarRange(id, widgetId, from, to, role, ctx)
    ctx = type(ctx) == 'table' and ctx or {}
    ctx.role = role
    local function fail(status, msg) return JSON.encode({ error = msg, status = status }) end
    local dash = resolveFor(id, role)
    if not dash then return fail(404, 'Dashboard not found') end
    local w
    for _, sec in ipairs(dash._sections) do
        for _, x in ipairs(sec.widgets) do
            if x.id == widgetId and x.type == 'calendar' then w = x end
        end
    end
    if not w then return fail(403, 'calendar widget not on this dashboard') end
    if dashHidden(id, dash)[w] then return fail(403, 'calendar widget is hidden') end
    local cal = Calendar.get(w.calendar)
    if not cal then return fail(404, 'calendar "' .. w.calendar .. '" not built') end
    local okA, a = pcall(cal.day, cal, from)
    local okB, b = pcall(cal.day, cal, to)
    if not okA or not okB or b.starts < a.starts then return fail(400, 'from and to expected as YYYY-MM-DD') end
    if a.date < '2000-01-01' or b.date > '2100-12-31' then return fail(400, 'dates from 2000 to 2100') end
    local today = cal:day()

    -- what the author switched off is not sent at all (a public page would show the house's location)
    local showHol, showNames, showSun = w.opts.holidays ~= false, w.opts.namedays == true, w.opts.sun ~= false
    local function minute(ts) return ts and math.floor(ts / 60 + 0.5) * 60 end
    local days = {}
    local d = a
    while d.starts <= b.starts do
        if #days == 42 then return fail(400, 'at most 42 days') end
        local one = a.date == b.date
        local sun = one and showSun and cal:sun(d.date) or nil
        days[#days + 1] = { date = d.date, weekday = d.weekday, workday = d.workday,
            holiday = showHol and d.holiday or false, holidayName = showHol and d.holidayName or nil,
            namedays = one and showNames and d.namedays or nil,
            sunrise = sun and minute(sun.sunrise), sunset = sun and minute(sun.sunset), polar = sun and sun.polar }
        d = cal:day(d.ends)
    end
    local items = {}
    -- who may edit also sees the skipped days, to bring them back, when the page asks: a client
    -- that does not know them would draw them as events
    local editable = mayEditCalendar(dash, w, cal, ctx)
    local ok, list = pcall(cal.between, cal, a.date, b.date, { tags = w.opts.tags, skipped = editable and ctx.skipped == true or nil })
    if not ok then
        Logger:getShared():error('[DASHBOARD] %s calendar %s: %s', tostring(id), tostring(widgetId), tostring(list))
        return fail(500, 'calendar unavailable')
    end
    -- a range sends what its cells draw and each day's count: a busy calendar stays small
    -- (and under gopher-lua's limit on the values table.concat can join)
    local byDate, shown = {}, {}
    for _, day in ipairs(days) do byDate[day.date] = day; day.count = 0; shown[day.date] = 0 end
    local cap = a.date == b.date and CALENDAR_DAY_MAX or CALENDAR_CHIPS
    for _, e in ipairs(list) do
        local keep = false
        for _, day in ipairs(days) do
            if day.date >= e.date and day.date <= (e.last or e.date) then
                day.count = day.count + 1
                if shown[day.date] < cap then shown[day.date] = shown[day.date] + 1; keep = true end
            end
        end
        if keep then
            local item = { id = e.id, title = e.title, icon = e.icon, at = e.at, ends = e.ends,
                allDay = e.allDay, date = e.date, last = e.last, paused = e.paused, source = e.source, skipped = e.skipped }
            -- the fields of a person's own event, for the page's form
            if editable and e.source == 'user' then
                local o = cal:_saved(e.id)
                if o then
                    item.edit = {}
                    for k in pairs(CAL_EVENT_KEYS) do item.edit[k] = o[k] end
                end
                local who = cal:_who(e.id)
                if who and who.by then item.added = { by = who.by, at = who.at } end
            end
            items[#items + 1] = item
        end
    end
    -- schedules as 24 h bars: only for a single day (the day view)
    local schedules
    if w.opts.schedules and a.date == b.date and cal:isReady() then
        local titles, ids = {}, w.opts.schedules
        if ids == true then ids = {} end
        for _, sc in ipairs(cal:info().schedules) do
            titles[sc.id] = sc.title
            if w.opts.schedules == true then ids[#ids + 1] = sc.id end
        end
        schedules = {}
        for _, sid in ipairs(ids) do
            local okS, segs = pcall(cal.segments, cal, sid, a.date)
            if okS then
                for _, sg in ipairs(segs) do sg.value = tostring(sg.value) end
                schedules[#schedules + 1] = { id = sid, title = titles[sid], segments = segs }
            end
        end
    end
    return JSON.encode({ today = today.date, now = math.floor(__go_time_ms() / 1000), zone = __go_calendar_zone(),
        ready = cal:isReady(), days = days, items = items, schedules = schedules, editable = editable or nil })
end

--- The week of a schedule widget for this viewer: Cal:week's fields, editable (whether this
-- viewer may change it) and segments (the values in effect today and the next 6 days).
-- @param ctx table|nil {role, roles, client} as for executeAction
-- @return string JSON, or {error, status}
function DashboardAPI.scheduleWeek(id, widgetId, ctx)
    ctx = type(ctx) == 'table' and ctx or {}
    local function fail(status, msg) return JSON.encode({ error = msg, status = status }) end
    local dash = resolveFor(id, ctx.role)
    if not dash then return fail(404, 'Dashboard not found') end
    local w = findWidget(dash, widgetId, 'schedule')
    if not w then return fail(403, 'schedule widget not on this dashboard') end
    if dashHidden(id, dash)[w] then return fail(403, 'schedule widget is hidden') end
    if w.obj then return TextW.cluWeek(w.obj, mayEdit(dash, w, nil, ctx)) end
    local cal, wk, err = scheduleOf(w)
    if not cal then return fail(404, err) end
    wk.editable = mayEditSchedule(dash, w, wk, ctx)
    wk.roles = nil   -- who may is the house's business, the flag is enough
    if not wk.editable then wk.by = nil end   -- who saved: only for who may save too
    wk.now = cal:value(w.schedule)
    wk.zone = __go_calendar_zone()
    if cal:isReady() then
        local today = cal:day()
        local last = today
        for _ = 1, 6 do last = cal:day(last.ends) end
        local ok, segs = pcall(cal.segments, cal, w.schedule, today.date, last.date)
        if ok then wk.segments = segs end
    end
    return JSON.encode(wk)
end

-- A schedule widget's set and reset: every answer has its HTTP status.
local function scheduleAction(id, dash, w, action, ctx)
    local function fail(status, msg, extra)
        local out = extra or {}
        out.error, out.status = msg, status
        return JSON.encode(out)
    end
    if dashHidden(id, dash)[w] then return fail(403, 'Widget is hidden') end
    if w.obj then return TextW.cluWeekAction(w.obj, action, ctx.valueJSON, mayEdit(dash, w, nil, ctx)) end
    if action ~= 'set' and action ~= 'reset' then return fail(400, 'Invalid action for schedule (set, reset)') end
    local cal, wk, err = scheduleOf(w)
    if not cal then return fail(404, err) end
    if not mayEditSchedule(dash, w, wk, ctx) then return fail(403, 'not allowed to edit this schedule') end
    local value
    if type(ctx.valueJSON) == 'string' then
        local ok, v = pcall(JSON.decode, ctx.valueJSON)
        if ok then value = v end
    end
    if type(value) ~= 'table' or type(value.version) ~= 'number' then
        return fail(400, 'value expected as { week, version }')
    end
    if value.version ~= wk.version then
        wk.roles = nil
        return fail(409, 'the week changed', { week = wk })
    end
    local ok, res
    if action == 'set' then
        ok, res = pcall(cal.setWeek, cal, w.schedule, value.week, { version = value.version })
    else
        ok, res = pcall(cal.resetWeek, cal, w.schedule, { version = value.version })
    end
    if not ok then return fail(400, (tostring(res):gsub('^[^\n]-:%d+: ', ''))) end
    return JSON.encode({ success = true, value = { version = res } })
end

local CAL_EVERY = { day = true, mo = true, tu = true, we = true, th = true, fr = true, sa = true, su = true }

local function calendarEventOpts(w, v)
    if type(v) ~= 'table' then return nil, 'value expected as { title, date, ... }' end
    local opts = {}
    for k, x in pairs(v) do
        if k ~= 'id' then
            if not CAL_EVENT_KEYS[k] then return nil, 'unknown field "' .. tostring(k) .. '" (title, date, time, duration, every, from, to)' end
            opts[k] = x
        end
    end
    -- characters, not bytes: 80 Polish letters fit as the page allows them
    if type(opts.title) ~= 'string' or opts.title == '' or select(2, opts.title:gsub('[^\128-\191]', '')) > 80 then
        return nil, 'title expected, at most 80 characters'
    end
    for _, k in ipairs({ 'date', 'time', 'duration', 'from', 'to' }) do
        if opts[k] ~= nil and type(opts[k]) ~= 'string' then return nil, k .. ' must be text' end
    end
    for _, k in ipairs({ 'date', 'from', 'to' }) do
        if opts[k] ~= nil and not opts[k]:match('^%d%d%d%d%-%d%d%-%d%d$') and not opts[k]:match('^%d%d%d%d%-%d%d%-%d%d%.%.%d%d%d%d%-%d%d%-%d%d$') then
            return nil, k .. ' expected as YYYY-MM-DD'
        end
    end
    if opts.every ~= nil then
        local list = type(opts.every) == 'table' and opts.every or { opts.every }
        if #list == 0 or #list > 7 then return nil, 'every expects day or weekdays' end
        for _, e in ipairs(list) do
            if not CAL_EVERY[e] then return nil, 'every expects day or weekdays (mo..su)' end
        end
    end
    local tags = w.opts.tags
    if tags ~= nil then opts.tags = type(tags) == 'table' and tags or { tags } end
    return opts
end

-- Whether a calendar widget shows an event: all of them, or those with one of its tags.
local function shownOn(w, ev)
    local tags = w.opts.tags
    if tags == nil then return true end
    for _, t in ipairs(type(tags) == 'table' and tags or { tags }) do
        for _, et in ipairs(ev.tags or {}) do
            if t == et then return true end
        end
    end
    return false
end

local function skipInReach(cal, date)
    if not date:match('^%d%d%d%d%-%d%d%-%d%d$') then return true end   -- the calendar names the error
    local noon = cal:day().starts + 12 * 3600
    return date >= cal:day(noon - CAL_SKIP_BACK * 86400).date and date <= cal:day(noon + CAL_SKIP_AHEAD * 86400).date
end

-- A calendar widget's add, update, remove, skip and unskip: every answer has its HTTP status.
local function calendarAction(id, dash, w, action, value, ctx)
    local function fail(status, msg) return JSON.encode({ error = msg, status = status }) end
    if dashHidden(id, dash)[w] then return fail(403, 'Widget is hidden') end
    local cal = Calendar.get(w.calendar)
    if not cal then return fail(404, 'calendar "' .. w.calendar .. '" not built') end
    if not mayEditCalendar(dash, w, cal, ctx) then return fail(403, 'not allowed to edit this calendar') end
    if type(ctx.valueJSON) == 'string' then
        local okJ, v = pcall(JSON.decode, ctx.valueJSON)
        value = okJ and v or nil
    end
    if type(value) ~= 'table' then return fail(400, 'value expected as a table') end
    local function clean(err) return (tostring(err):gsub('^[^\n]-:%d+: ', '')) end
    local evId = value.id
    local ev = evId ~= nil and cal._byId[evId]
    if action ~= 'add' and (type(evId) ~= 'string' or not ev or not ev.rule or not shownOn(w, ev)) then return fail(404, 'no such event') end
    local ok, res
    if action == 'add' or action == 'update' then
        if action == 'update' and ev.source ~= 'user' then return fail(403, 'the module\'s events change in the module') end
        local opts, err = calendarEventOpts(w, value)
        if not opts then return fail(400, err) end
        if action == 'update' then
            -- what the page does not set (remind, icon, tags of a module's cal:add) stays; hours
            -- is the page's time or all day
            local saved = cal:_saved(evId) or {}
            for k, x in pairs(saved) do
                if not CAL_EVENT_KEYS[k] and k ~= 'hours' then opts[k] = x end
            end
            opts.tags = saved.tags
        end
        if action == 'add' then cal:_prune() end
        if action == 'add' and cal:_livePageEvents() >= Calendar.PAGE_EVENTS then
            return fail(400, 'the calendar has ' .. Calendar.PAGE_EVENTS .. ' events ahead: remove some first')
        end
        if action == 'add' then ok, res = pcall(cal.add, cal, opts) else ok, res = pcall(cal.update, cal, evId, opts) end
        if action == 'add' and ok then cal:_markPage(res) end
    elseif action == 'remove' then
        if ev.source ~= 'user' then return fail(403, 'the module\'s events change in the module') end
        ok, res = pcall(cal.remove, cal, evId)
    elseif action == 'skip' or action == 'unskip' then
        if type(value.date) ~= 'string' then return fail(400, 'date expected as YYYY-MM-DD') end
        if not skipInReach(cal, value.date) then
            return fail(400, 'a day from ' .. CAL_SKIP_BACK .. ' days back to ' .. CAL_SKIP_AHEAD .. ' days ahead')
        end
        ok, res = pcall(cal[action], cal, evId, value.date)
    else
        return fail(400, 'Invalid action for calendar (add, update, remove, skip, unskip)')
    end
    if not ok then return fail(400, clean(res)) end
    return JSON.encode({ success = true, value = { id = action == 'add' and res or evId } })
end

--- List all dashboards with widget details
-- @return string JSON array of dashboard summaries including widgets array
function DashboardAPI.list()
    local result = {}
    -- Collect IDs first to avoid iterator issues with dynamic resolution
    local ids = {}
    for id in pairs(_dashboards) do
        table.insert(ids, id)
    end
    table.sort(ids)

    for _, id in ipairs(ids) do
        local dash = resolveDashboard(id)
        if dash then
            local widgetCount = 0
            local widgets = {}
            -- visible sections only: a room tile's widgets are not on the page until it is tapped
            for _, sec in ipairs(dash._sections) do
                if not sec._room then
                    widgetCount = widgetCount + #sec.widgets
                    for _, w in ipairs(sec.widgets) do
                        table.insert(widgets, {
                            id = w.id,
                            type = w.type,
                            label = w.label,
                            icon = w.icon,
                        })
                    end
                end
            end
            table.insert(result, {
                id = id,
                name = dash._name,
                icon = dash._icon,
                auth = dash._auth,
                plugin = dash._plugin, -- set by plugin:dashboard
                car = dash._car,
                widgetCount = widgetCount,
                widgets = widgets,
            })
        end
    end
    return JSON.encode(result)
end

--- Get full dashboard definition with current values
-- @param id string Dashboard ID
-- @return string JSON definition or error
function DashboardAPI.getDefinition(id, role)
    local dash = resolveFor(id, role)
    if not dash then
        return JSON.encode({ error = 'Dashboard not found' })
    end

    local sections = {}
    local widgets = {}
    local covers = {}
    local hidden, hiddenKeys = dashHidden(id, dash)

    for si, sec in ipairs(dash._sections) do
        local secDef = { name = sec.name, icon = sec.icon }
        if sec._isHeader then secDef.isHeader = true end
        if sec._columns then secDef.columns = sec._columns end
        if sec._part then secDef.part = sec._part end
        if sec._side then secDef.side = sec._side end
        if sec._covers and not hiddenKeys['_section_' .. (si - 1)] then
            secDef.covers = sectionCoverCounts(id, sec, covers, hidden)
        end
        -- a room tile's overlay: drawn when the tile is tapped
        if sec._room then secDef.room = sec._room end
        table.insert(sections, secDef)

        for _, w in ipairs(sec.widgets) do
            -- a hidden widget is described, not read: its values come with the poll that shows it
            local live = not hidden[w]
            local widget = {
                id = w.id,
                type = w.type,
                label = w.label,
                icon = w.icon,
                section = si - 1, -- 0-indexed for JS
                span = w.opts.span,
                size = w.opts.size,
            }
            if w.type ~= 'chip' and (live or type(w.opts.color) ~= 'function') then widget.color = safeColor(id, w) end

            -- Get current value
            if not live then
                -- nothing read
            elseif w.type == 'toggle' or w.type == 'slider' or w.type == 'status' or w.type == 'select' then
                local val, err = safeGetValue(w.getValue)
                if err then
                    widget.value = JSON.null
                    widget.error = err
                else
                    widget.value = val
                end
            end

            -- Slider-specific fields
            if w.type == 'slider' then
                widget.min = w.min
                widget.max = w.max
            end

            -- Status unit + sparkline
            if w.type == 'status' then
                widget.unit = w.unit
                widget.decimals = w.opts.decimals
                if w.opts.spark then
                    widget.spark = w.opts.spark
                    widget.sparkRange = w.opts.sparkRange or '2h'
                end
            end

            -- Link URL: a function's answer checked on every read; none (nil, refused, an error) disables the tile
            if w.type == 'link' and type(w.url) ~= 'function' then
                widget.url = w.url
            elseif w.type == 'link' and live then
                local ok, u = pcall(w.url)
                local why
                if ok and u ~= nil then widget.url, why = checkLink(nil, u, nil, true) end
                if not ok then why = __dash_error_text(u) end
                local key = tostring(id) .. '/' .. tostring(w.id)
                if why and not _colorErrorLogged['link:' .. key] then
                    _colorErrorLogged['link:' .. key] = true
                    Logger:getShared():warn("[DASHBOARD] Link '%s' has no address: %s", key, tostring(why))
                end
            end

            -- Chip: the link, and its state as a poll gives it; none while fn gives nil
            if w.type == 'chip' then
                widget.link = w.link
                if live then widget.chip = chipState(id, w) end
            end

            -- Chart fields (no getValue — frontend fetches directly)
            if w.type == 'chart' then
                widget.metricPath = w.metricPath
                widget.range = w.range or w.opts.range or '2h'
                widget.ranges = w.opts.ranges
                widget.refresh = w.opts.refresh
                widget.unit = w.opts.unit or ''
                widget.min = w.opts.min
                widget.max = w.opts.max
                widget.fill = w.opts.fill
            end

            -- Bars: the page asks /bars for the widget's own series, not for a metric
            if w.type == 'bars' then
                widget.range, widget.bucket, widget.agg = w.range, w.bucket, w.agg
                widget.unit = w.opts.unit or ''
                widget.decimals = w.opts.decimals
                widget.refresh = w.opts.refresh
                widget.compare = w.opts.compare ~= nil
                widget.compareLabel = w.opts.compareLabel
            end

            if w.type == 'schedule' then
                widget.calendar, widget.schedule, widget.format = w.calendar, w.schedule, 1
                widget.step = w.obj and RemoteScheduler.STEP or w.opts.step or 30
            end

            -- Event scheduler: its rules as a poll gives them; the zone names the weekday nextIn days on
            if w.type == 'event_scheduler' then
                if live then
                    for k, v in pairs(TextW.schedulerState(w, role ~= nil and dash._readonly[w] == true)) do widget[k] = v end
                end
                widget.zone = __go_calendar_zone()
            end

            if w.type == 'calendar' then
                widget.calendar = w.calendar
                widget.view = w.opts.view or 'month'
                -- defaults; a viewer can switch them on the widget
                widget.holidays = w.opts.holidays ~= false
                widget.namedays = w.opts.namedays == true
                widget.sun = w.opts.sun ~= false
            end

            -- Select widget: options list
            if w.type == 'select' then
                -- Normalize options to {value, label} format
                local opts_list = {}
                for _, opt in ipairs(w.options or {}) do
                    if type(opt) == 'string' then
                        table.insert(opts_list, { value = opt, label = opt })
                    elseif type(opt) == 'table' then
                        table.insert(opts_list, { value = opt.value, label = opt.label or opt.value })
                    end
                end
                widget.options = opts_list
            end

            -- Image widget: URL (static string or dynamic function)
            if w.type == 'image' then
                if type(w.url) == 'function' and not live then
                    widget.url = ''
                elseif type(w.url) == 'function' then
                    local ok, u = pcall(w.url)
                    widget.url = ok and Dashboard._mediaUrl(u, id, w.id) or ''
                else
                    widget.url = Dashboard._mediaUrl(w.url or '', id, w.id)
                end
                widget.refresh = w.opts.refresh
                widget.height = w.opts.height
                widget.align = w.opts.align
                -- a registered camera of the house: the quick view, and its streams in the apps
                local cam = not dash._plugin and Camera and Camera._ofImage(w.opts, live and widget.url or w.url)
                local streams = cam and Camera._streamNames(cam)
                if streams then
                    widget.camera = cam
                    if #streams > 0 then widget.streams = streams end
                end
            end

            -- Framed page: the address and how tall it is; the browser loads it
            if w.type == 'frame' then
                widget.url = w.url
                widget.height = w.opts.height
                widget.aspect = w.opts.aspect
                widget.fullscreen = w.opts.fullscreen == true or nil
            end

            -- Group label: spans full width, no interaction
            if w.type == 'group' then
                -- label and icon already set above
            end

            -- Cover widget
            if w.type == 'cover' then
                local fns = w.fns or {}
                if live then
                    widget.position = safeGetValue(fns.getPosition)
                    local state = safeGetValue(fns.getState)
                    widget.state = (state ~= nil) and state or 0
                    widget.tilt = coverWidgetTilt(fns)
                end
                widget.capabilities = {
                    set = type(fns.set) == 'function'
                }
            end

            -- an area widget of a CLU object (or a Matter device): false while it does not answer
            if live and w._h and w._h:_linkId() then widget.available = w._h:isAvailable() end

            -- Room tile: what is on, its climate, where a tap goes when not to the room
            if w.type == 'room' then
                if live then
                    for k, v in pairs(roomState(id, w)) do widget[k] = v end
                end
                widget.link = w.link
            end

            -- Cover group: counts, average position and tilt
            if live and w.type == 'covers' then
                for k, v in pairs(coversState(id, w, covers).entry) do widget[k] = v end
            end

            -- Media player: its state and the controls it has
            if w.type == 'player' then
                if live then
                    for k, v in pairs(playerState(w, id)) do widget[k] = v end
                end
                widget.capabilities = playerCapabilities(w.fns)
            end

            -- Forecast: its days and hours, and how many hours the chart shows
            if w.type == 'forecast' then
                if live then
                    for k, v in pairs(forecastState(w)) do widget[k] = v end
                end
                widget.unit = w.opts.unit or '°C'
                widget.chartHours = w.opts.hours or 24
                widget.zone = __go_calendar_zone()
            end

            -- Table: its columns, the first sort and the rows
            if w.type == 'table' then
                if live then
                    for k, v in pairs(tableState(id, w)) do widget[k] = v end
                end
                widget.columns = w.columns
                widget.sort = w.opts.sort
                widget.desc = w.opts.desc
            end

            -- Text input: its texts and limit; no value
            if w.type == 'input' then
                widget.placeholder, widget.button, widget.maxLength = w.opts.placeholder, w.opts.button, w.maxLength
            end

            -- List: its items as a poll gives them, and which controls it has
            if w.type == 'list' then
                if live then
                    for k, v in pairs(TextW.listState(w)) do widget[k] = v end
                end
                widget.placeholder, widget.empty, widget.maxLength = w.opts.placeholder, w.opts.empty or '—', w.maxLength
                widget.capabilities = { toggle = w.opts.onToggle ~= nil, delete = w.opts.onDelete ~= nil, add = w.opts.onAdd ~= nil,
                    edit = w.opts.onEdit ~= nil }
            end

            -- Gauge: value and target as a poll gives them, its range and how it is drawn
            if w.type == 'gauge' then
                if live then
                    for k, v in pairs(gaugeState(id, w)) do widget[k] = v end
                end
                widget.min, widget.max, widget.style, widget.thresholds = w.min, w.max, w.style, w.thresholds
                widget.unit, widget.decimals = w.opts.unit or '', w.opts.decimals
            end

            -- Energy flow: which nodes and today's counters it has, their readings and the lines
            if w.type == 'energy' then
                if live then
                    for k, v in pairs(energyState(w)) do widget[k] = v end
                end
                widget.nodeList = w.nodes
                widget.todayList = w.today
            end

            -- Thermostat: current, target, state, mode; its range and whether it can be set at all
            if w.type == 'thermostat' then
                if live then
                    for k, v in pairs(thermostatState(w)) do widget[k] = v end
                end
                widget.min, widget.max, widget.step, widget.unit = w.min, w.max, w.step, w.unit
                widget.capabilities = { set = type(w.fns.setTarget) == 'function', mode = type(w.setMode) == 'function' }
                if w.modes then
                    widget.modes = {}
                    for i, m in ipairs(w.modes) do
                        widget.modes[i] = { value = m.value, label = m.label, name = m.name, icon = m.icon }
                    end
                end
            end

            -- Colour temperature: kelvin, on, brightness; its range and what it can do
            if w.type == 'colorTemp' then
                if live then
                    for k, v in pairs(colorTempState(w)) do widget[k] = v end
                end
                widget.min, widget.max, widget.step = w.min, w.max, w.step
                local f = w.fns
                widget.capabilities = { toggle = f.switchOn ~= nil and f.switchOff ~= nil,
                    brightness = f.getBrightness ~= nil and f.setBrightness ~= nil }
            end

            -- Dimmer widget
            if w.type == 'dimmer' then
                local fns = w.fns or {}
                if live then
                    widget.value = safeGetValue(fns.get)
                    local isOn = safeGetValue(fns.isOn)
                    if isOn ~= nil then
                        widget.on = (isOn == true)
                    elseif widget.value ~= nil then
                        widget.on = (widget.value > 0)
                    end
                end
                widget.capabilities = {
                    toggle = type(fns.switchOn) == 'function' and type(fns.switchOff) == 'function'
                }
            end

            -- Color picker widget
            if w.type == 'color' then
                local fns = w.fns or {}
                if live then
                    local clr = safeGetValue(fns.getColor)
                    if type(clr) == 'table' then
                        widget.rgb = {
                            r = clr.r or clr[1] or 0,
                            g = clr.g or clr[2] or 0,
                            b = clr.b or clr[3] or 0
                        }
                    end
                    widget.brightness = safeGetValue(fns.get)
                    widget.white = safeGetValue(fns.getWhite)
                    local isOn = safeGetValue(fns.isOn)
                    if isOn ~= nil then
                        widget.on = (isOn == true)
                    elseif widget.brightness ~= nil then
                        widget.on = (widget.brightness > 0)
                    end
                end
                local presets = (w.opts and w.opts.presets) or {
                    {label='Warm White', r=255, g=180, b=100},
                    {label='Cool White', r=224, g=232, b=255},
                    {label='Red', r=255, g=68, b=68},
                    {label='Green', r=68, g=255, b=68},
                    {label='Blue', r=68, g=68, b=255},
                    {label='Purple', r=170, g=68, b=255},
                    {label='Orange', r=255, g=140, b=0},
                    {label='Cyan', r=0, g=206, b=209},
                }
                widget.presets = presets
                widget.capabilities = {
                    brightness = type(fns.get) == 'function' and type(fns.set) == 'function',
                    white = type(fns.getWhite) == 'function' and type(fns.setWhite) == 'function',
                    toggle = type(fns.switchOn) == 'function' and type(fns.switchOff) == 'function'
                }
            end

            -- Gate: its state and the buttons it has
            if w.type == 'gate' then
                if live then
                    for k, v in pairs(gateState(w)) do widget[k] = v end
                end
                widget.capabilities = { close = type(w.opts.close) == 'function', stop = type(w.opts.stop) == 'function' }
            end

            -- Scene: the drawing (or why it is not drawn); its variables come with the values only
            if w.type == 'scene' then
                local r = role ~= nil and widgetRemote(w)
                Draw._define(id, w, widget, type(r) == 'table' and r.confirm == true)
            end

            -- Confirm dialog text (for buttons)
            if w.opts.confirm then
                widget.confirm = w.opts.confirm
            end

            -- Press and hold, in ms
            widget.hold = w.hold

            -- Disabled state; a link with no address has nothing to open
            widget.disabled = live and safeDisabled(w.opts)
            if live and w.type == 'link' and widget.url == nil then widget.disabled = true end

            -- A remote viewer: what it may not change is shown without controls; a confirmed
            -- button asks first (and executeAction wants confirmed)
            if role ~= nil then
                if dash._readonly[w] then
                    -- an event scheduler hides its controls, the tile is not greyed
                    widget.readonly = true
                    if w.type ~= 'event_scheduler' then widget.disabled = true end
                end
                local r = widgetRemote(w)
                if type(r) == 'table' and r.confirm then
                    widget.confirm = widget.confirm or 'Na pewno?'
                end
            end

            table.insert(widgets, widget)
        end
    end

    local def = {
        id = dash._id,
        name = dash._name,
        icon = dash._icon,
        columns = dash._columns,
        auth = authFor(dash, role),
        poll = role ~= nil and dash._remote.poll or dash._poll,
        readonly = role ~= nil and dash._access == 'readonly' or nil,
        theme = Dashboard._themeOut(dash, id),
        width = dash._width,
        car = dash._car,
        period = Dashboard.timeOfDay(),
        sections = sections,
        widgets = widgets,
    }
    -- what visible hides now, as in values
    if next(hiddenKeys) then def.hidden = hiddenKeys end

    -- Compute group tabs for navigation
    if dash._groups and #dash._groups > 0 then
        local groupTabs = {}
        for _, grp in ipairs(dash._groups) do
            local tabs = {}
            for _, otherId in ipairs(_dashboardOrder) do
                local otherDb = _dashboards[otherId]
                if otherDb and otherDb._off then otherDb = nil end
                if otherDb and role ~= nil and not DashboardBuilder._tabFor(otherId, role, dash) then
                    otherDb = nil -- not for this remote viewer, or not on every way this one is
                end
                if otherDb then
                    local otherGroups = otherDb._groups or {}
                    -- For dynamic dashboards, resolve to read _groups
                    if otherDb._isDynamic then
                        local resolved = resolveDashboard(otherId, true)
                        if resolved then
                            otherGroups = resolved._groups or {}
                            -- Also read name/icon from resolved
                            for _, otherGrp in ipairs(otherGroups) do
                                if otherGrp == grp then
                                    tabs[#tabs+1] = {
                                        id = otherId,
                                        name = resolved._name or otherId,
                                        icon = resolved._icon or 'grid',
                                        active = (otherId == id)
                                    }
                                    break
                                end
                            end
                        end
                    else
                        for _, otherGrp in ipairs(otherGroups) do
                            if otherGrp == grp then
                                tabs[#tabs+1] = {
                                    id = otherId,
                                    name = otherDb._name or otherId,
                                    icon = otherDb._icon or 'grid',
                                    active = (otherId == id)
                                }
                                break
                            end
                        end
                    end
                end
            end
            if #tabs >= 2 then
                groupTabs[#groupTabs+1] = { name = grp, tabs = tabs }
            end
        end
        if #groupTabs > 0 then
            def.groupTabs = groupTabs
        end
    end

    return JSON.encode(def)
end

--- Get widget values for polling
-- @param id string Dashboard ID
-- @return string JSON map of widgetId -> {value, disabled}
function DashboardAPI.getValues(id, role)
    local dash = resolveFor(id, role)
    if not dash then
        return JSON.encode({ error = 'Dashboard not found' })
    end

    local result = {}
    local covers = {}
    -- a hidden widget is not read; _hidden tells the page what to hide
    local hidden, hiddenKeys = dashHidden(id, dash)
    if next(hiddenKeys) then result._hidden = hiddenKeys end
    for si, sec in ipairs(dash._sections) do
        -- a section's cover counts, by its 0-based index as in the definition
        if sec._covers and not hiddenKeys['_section_' .. (si - 1)] then
            result['_section_' .. (si - 1)] = sectionCoverCounts(id, sec, covers, hidden)
        end
        for _, w in ipairs(sec.widgets) do
            if hidden[w] then
                -- left out
            elseif w.type == 'scene' then
                -- only its variables: readonly is in the definition
                result[w.id] = Draw._values(id, w)
            elseif w.type == 'covers' then
                local entry = coversState(id, w, covers).entry
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'room' then
                local entry = roomState(id, w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'table' then
                local entry = tableState(id, w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'schedule' then
                local entry = scheduleState(w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'event_scheduler' then
                local entry = TextW.schedulerState(w, role ~= nil and dash._readonly[w] == true)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'player' or w.type == 'forecast' then
                local entry = w.type == 'player' and playerState(w, id) or forecastState(w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'list' then
                local entry = TextW.listState(w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'gauge' then
                local entry = gaugeState(id, w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'colorTemp' then
                local entry = colorTempState(w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'energy' then
                local entry = energyState(w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'thermostat' then
                local entry = thermostatState(w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'gate' then
                local entry = gateState(w)
                entry.disabled = safeDisabled(w.opts)
                result[w.id] = entry
            elseif w.type == 'chip' then
                -- a hidden chip is left out; disabled only when it can change
                local entry = chipState(id, w)
                if entry then
                    if type(w.opts.disabled) == 'function' then entry.disabled = safeDisabled(w.opts) end
                    result[w.id] = entry
                end
            elseif w.getValue then
                local entry = {}
                local val, err = safeGetValue(w.getValue)
                if err then
                    entry.value = JSON.null
                    entry.error = err
                else
                    entry.value = val
                end
                entry.disabled = safeDisabled(w.opts)
                -- false: the function gave no colour, the page drops it
                if w.type == 'status' and type(w.opts.color) == 'function' then
                    entry.color = safeColor(id, w) or false
                end
                result[w.id] = entry
            elseif w.type == 'cover' then
                local fns = w.fns or {}
                local entry = { disabled = safeDisabled(w.opts) }
                entry.position = safeGetValue(fns.getPosition)
                local state = safeGetValue(fns.getState)
                entry.state = (state ~= nil) and state or 0
                entry.tilt = coverWidgetTilt(fns)
                result[w.id] = entry
            elseif w.type == 'dimmer' then
                local fns = w.fns or {}
                local entry = { disabled = safeDisabled(w.opts) }
                entry.value = safeGetValue(fns.get)
                local isOn = safeGetValue(fns.isOn)
                if isOn ~= nil then
                    entry.on = (isOn == true)
                elseif entry.value ~= nil then
                    entry.on = (entry.value > 0)
                end
                result[w.id] = entry
            elseif w.type == 'color' then
                local fns = w.fns or {}
                local entry = { disabled = safeDisabled(w.opts) }
                local clr = safeGetValue(fns.getColor)
                if type(clr) == 'table' then
                    entry.rgb = {
                        r = clr.r or clr[1] or 0,
                        g = clr.g or clr[2] or 0,
                        b = clr.b or clr[3] or 0
                    }
                end
                entry.brightness = safeGetValue(fns.get)
                entry.white = safeGetValue(fns.getWhite)
                local isOn = safeGetValue(fns.isOn)
                if isOn ~= nil then
                    entry.on = (isOn == true)
                elseif entry.brightness ~= nil then
                    entry.on = (entry.brightness > 0)
                end
                result[w.id] = entry
            elseif w.opts and type(w.opts.disabled) == 'function' then
                -- Button with disabled callback
                result[w.id] = { disabled = safeDisabled(w.opts) }
            end
            -- an area widget of a CLU object (or a Matter device): false while it does not answer
            if w._h and type(result[w.id]) == 'table' and w._h:_linkId() then
                result[w.id].available = w._h:isAvailable()
            end
            if role ~= nil and dash._readonly[w] and type(result[w.id]) == 'table' and w.type ~= 'scene'
                and w.type ~= 'event_scheduler' then
                result[w.id].disabled = true
            end
        end
    end

    return JSON.encode(result)
end

-- The actions a widget with opts.hold runs only after a full press
local function holdAction(w, action)
    if not w.hold then return false end
    if w.type == 'button' then return action == 'tap' end
    if w.type == 'toggle' then return action == 'toggle' end
    if w.type == 'gate' then return action == 'open' or action == 'close' end
    return false
end

--- Execute a widget action
-- @param id string Dashboard ID
-- @param widgetId string Widget ID
-- @param action string Action type (tap, toggle, set)
-- @param value any Action value (for toggle: bool, for set: number)
-- @param ctx table|nil The request's context: {held=true} when the page held the press for opts.hold; through vclu cloud
-- also role (the remote viewer's role) and confirmed (the person confirmed a remote = { confirm = true } button)
-- @return string JSON result
function DashboardAPI.executeAction(id, widgetId, action, value, ctx)
    local held = type(ctx) == 'table' and ctx.held == true
    local role = type(ctx) == 'table' and ctx.role or nil
    local dash = resolveFor(id, role)
    if not dash then
        return JSON.encode({ error = 'Dashboard not found' })
    end

    -- Find widget by ID
    local widget = nil
    for _, sec in ipairs(dash._sections) do
        for _, w in ipairs(sec.widgets) do
            if w.id == widgetId then
                widget = w
                break
            end
        end
        if widget then break end
    end

    if not widget then
        return JSON.encode({ error = 'Widget not found' })
    end

    if widget.type == 'schedule' then return scheduleAction(id, dash, widget, action, type(ctx) == 'table' and ctx or {}) end
    if widget.type == 'calendar' then return calendarAction(id, dash, widget, action, value, type(ctx) == 'table' and ctx or {}) end

    -- A hidden widget is not on the page to tap, and its disabled() is not read
    local hidden = dashHidden(id, dash)
    if hidden[widget] then
        return JSON.encode({ error = 'Widget is hidden' })
    end

    if role ~= nil then
        if dash._readonly[widget] then
            return JSON.encode({ error = 'readonly', status = 403 })
        end
        local r = widgetRemote(widget)
        if type(r) == 'table' and r.confirm and not (type(ctx) == 'table' and ctx.confirmed == true) then
            return JSON.encode({ error = 'confirmation required', status = 400 })
        end
    end

    -- Check disabled
    if safeDisabled(widget.opts) then
        return JSON.encode({ error = 'Widget is disabled' })
    end

    -- held is what the page says: it stops a stray tap or a naive script, not someone sending it on purpose
    if holdAction(widget, action) and not held then
        return JSON.encode({ error = 'Press and hold to confirm' })
    end

    if widget.type == 'event_scheduler' then
        return TextW.schedulerAction(widget, action, value, type(ctx) == 'table' and ctx or {})
    end

    -- Validate action matches widget type
    if widget.type == 'button' then
        if action ~= 'tap' then
            return JSON.encode({ error = 'Invalid action for button' })
        end
        local ok, ret = pcall(widget.onTap)
        if not ok then
            return JSON.encode({ error = tostring(ret) })
        end
        -- onTap can return a string message for toast notification
        local result = { success = true }
        if type(ret) == 'string' then result.message = ret end
        return JSON.encode(result)

    elseif widget.type == 'toggle' then
        if action ~= 'toggle' then
            return JSON.encode({ error = 'Invalid action for toggle' })
        end
        local boolVal = value == true or value == 'true'
        local ok, ret = pcall(widget.onToggle, boolVal)
        if not ok then
            return JSON.encode({ error = tostring(ret) })
        end
        local result = { success = true, value = boolVal }
        if type(ret) == 'string' then result.message = ret end
        return JSON.encode(result)

    elseif widget.type == 'slider' then
        if action ~= 'set' then
            return JSON.encode({ error = 'Invalid action for slider' })
        end
        local numVal = tonumber(value)
        if not numVal then
            return JSON.encode({ error = 'Value must be a number' })
        end
        if numVal < widget.min or numVal > widget.max then
            return JSON.encode({ error = 'Value out of range [' .. widget.min .. ', ' .. widget.max .. ']' })
        end
        local ok, ret = pcall(widget.onSet, numVal)
        if not ok then
            return JSON.encode({ error = tostring(ret) })
        end
        local result = { success = true, value = numVal }
        if type(ret) == 'string' then result.message = ret end
        return JSON.encode(result)

    elseif widget.type == 'select' then
        if action ~= 'select' then
            return JSON.encode({ error = 'Invalid action for select' })
        end
        local ok, ret = pcall(widget.onSelect, value)
        if not ok then
            return JSON.encode({ error = tostring(ret) })
        end
        local result = { success = true, value = value }
        if type(ret) == 'string' then result.message = ret end
        return JSON.encode(result)

    elseif widget.type == 'input' then
        if action ~= 'submit' then return JSON.encode({ error = 'Invalid action for input' }) end
        local text, why = TextW.textValue(widget, value)
        if not text then return JSON.encode({ error = why, field = true }) end
        return JSON.encode(TextW.submitText(widget.onSubmit, text))

    elseif widget.type == 'list' then
        return JSON.encode(TextW.listAction(widget, action, value))
    elseif widget.type == 'scene' then
        return JSON.encode(Draw._action(widget, action, value))

    elseif widget.type == 'status' or widget.type == 'gauge' then
        return JSON.encode({ error = 'Read-only widget' })

    elseif widget.type == 'link' then
        return JSON.encode({ error = 'Link widget has no server action' })

    elseif widget.type == 'image' then
        return JSON.encode({ error = 'Image widget has no server action' })

    elseif widget.type == 'frame' then
        return JSON.encode({ error = 'Frame widget has no server action' })

    elseif widget.type == 'group' then
        return JSON.encode({ error = 'Group label has no server action' })

    elseif widget.type == 'chip' then
        return JSON.encode({ error = 'Chip has no server action' })

    elseif widget.type == 'room' then
        return JSON.encode({ error = 'Room tile has no server action' })

    elseif widget.type == 'gate' then
        if action ~= 'open' and action ~= 'close' and action ~= 'stop' then
            return JSON.encode({ error = 'Invalid action for gate' })
        end
        local fn = widget.opts[action]
        if type(fn) ~= 'function' then return JSON.encode({ error = 'No ' .. action .. ' function' }) end
        local ok, ret = pcall(fn)
        if not ok then return JSON.encode({ error = tostring(ret) }) end
        local result = { success = true }
        if type(ret) == 'string' then result.message = ret end
        return JSON.encode(result)

    elseif widget.type == 'cover' then
        local fns = widget.fns or {}
        if action == 'open' then
            if type(fns.open) ~= 'function' then return JSON.encode({ error = 'No open function' }) end
            local ok, ret = pcall(fns.open)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        elseif action == 'close' then
            if type(fns.close) ~= 'function' then return JSON.encode({ error = 'No close function' }) end
            local ok, ret = pcall(fns.close)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        elseif action == 'stop' then
            if type(fns.stop) ~= 'function' then return JSON.encode({ error = 'No stop function' }) end
            local ok, ret = pcall(fns.stop)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        elseif action == 'set' then
            if type(fns.set) ~= 'function' then return JSON.encode({ error = 'No set function' }) end
            local numVal = tonumber(value)
            if not numVal then return JSON.encode({ error = 'Value must be a number' }) end
            if numVal < 0 or numVal > 100 then return JSON.encode({ error = 'Value out of range [0, 100]' }) end
            local ok, ret = pcall(fns.set, numVal)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true, value = numVal })
        elseif action == 'tilt' then
            if type(fns.setTilt) ~= 'function' then return JSON.encode({ error = 'No setTilt function' }) end
            -- as the group tile: only a cover reporting an angle has slats
            if coverWidgetTilt(fns) == nil then return JSON.encode({ error = 'No tilt' }) end
            local numVal = tonumber(value)
            if not numVal or numVal - numVal ~= 0 then return JSON.encode({ error = 'Value must be a number' }) end
            numVal = math.max(0, math.min(90, numVal))
            local ok, ret = pcall(fns.setTilt, numVal)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        else
            return JSON.encode({ error = 'Invalid action for cover' })
        end

    elseif widget.type == 'covers' then
        local covers = coversResolve(id, widget)
        local fn, numVal
        if action == 'open' or action == 'close' or action == 'stop' then
            fn = function(c) c[action](c) end
        elseif action == 'set' or action == 'tilt' then
            numVal = tonumber(value)
            if not numVal then return JSON.encode({ error = 'Value must be a number' }) end
            local max = action == 'set' and 100 or 90
            if numVal < 0 or numVal > max then return JSON.encode({ error = 'Value out of range [0, ' .. max .. ']' }) end
            local only = {}
            for _, c in ipairs(covers) do
                if action == 'set' and coverCanSet(c) or action == 'tilt' and coverTilt(c) ~= nil then only[#only + 1] = c end
            end
            if #only == 0 then
                return JSON.encode({ error = action == 'set' and 'No cover with a position' or 'No cover with a tilt' })
            end
            covers = only
            if action == 'set' then
                fn = function(c) c:setPosition(numVal) end
            else
                fn = function(c) c:setTilt(numVal) end
            end
        else
            return JSON.encode({ error = 'Invalid action for covers' })
        end
        -- movement and slats are separate series; stop ends both
        local key = tostring(id) .. '/' .. tostring(widgetId)
        if action == 'stop' then coversCancel(key .. '/tilt') end
        coversSeries(key .. (action == 'tilt' and '/tilt' or '/move'), covers, fn,
            function() return safeDisabled(widget.opts) end)
        if action == 'set' then return JSON.encode({ success = true, value = numVal }) end
        return JSON.encode({ success = true })

    elseif widget.type == 'thermostat' then
        if action == 'mode' then
            if type(widget.setMode) ~= 'function' or thermostatLocked(widget) then
                return JSON.encode({ error = 'Read-only thermostat' })
            end
            local m
            if type(value) == 'number' or type(value) == 'string' then m = modeEntry(widget.modes, value) end
            if not m then return JSON.encode({ error = 'Unknown mode' }) end
            local ok, ret = pcall(widget.setMode, m.value)
            if not ok then return JSON.encode({ error = errText(ret) }) end
            -- the tile as it is now (a holiday target, no + and -, the mode read back); a sensor's
            -- error is for the next poll, not a failed change
            local reply = thermostatState(widget)
            reply.error = nil
            reply.success, reply.value = true, m.value
            return JSON.encode(reply)
        end
        if action ~= 'set' then return JSON.encode({ error = 'Invalid action for thermostat' }) end
        local fns = widget.fns
        if type(fns.setTarget) ~= 'function' or thermostatLocked(widget) then
            return JSON.encode({ error = 'Read-only thermostat' })
        end
        if type(value) ~= 'number' or value - value ~= 0 then return JSON.encode({ error = 'Value must be a number' }) end
        if value < widget.min or value > widget.max then
            return JSON.encode({ error = 'Value out of range [' .. widget.min .. ', ' .. widget.max .. ']' })
        end
        if not thermostatCanSet(widget) then return JSON.encode({ error = 'Thermostat is not in manual mode' }) end
        local ok, ret = pcall(fns.setTarget, value)
        if not ok then return JSON.encode({ error = errText(ret) }) end
        return JSON.encode({ success = true, value = value })

    elseif widget.type == 'player' then
        local name, arg
        if action == 'play' or action == 'pause' or action == 'next' or action == 'previous' then
            name = action
        elseif action == 'volume' then
            arg = tonumber(value)
            if not arg or arg ~= arg then return JSON.encode({ error = 'Value must be a number' }) end
            if arg < 0 or arg > 100 then return JSON.encode({ error = 'Value out of range [0, 100]' }) end
            name = 'setVolume'
        elseif action == 'mute' or action == 'power' then
            if value == true or value == 'true' then arg = true
            elseif value == false or value == 'false' then arg = false
            else return JSON.encode({ error = 'Value must be true or false' }) end
            name = action == 'mute' and 'setMute' or (arg and 'on' or 'off')
        else
            return JSON.encode({ error = 'Invalid action for player' })
        end
        local fn = widget.fns[name]
        if type(fn) ~= 'function' then return JSON.encode({ error = 'No ' .. name .. ' function' }) end
        local ok, ret = pcall(fn, arg)
        if not ok then return JSON.encode({ error = tostring(ret) }) end
        if action == 'volume' then return JSON.encode({ success = true, value = arg }) end
        return JSON.encode({ success = true })

    elseif widget.type == 'colorTemp' then
        local fns = widget.fns
        local name, arg
        if action == 'setKelvin' then
            arg = decimalValue(value)
            if not arg then return JSON.encode({ error = 'Value must be a number' }) end
            arg = math.floor(math.max(widget.min, math.min(widget.max, arg)) + 0.5)
            name = 'setKelvin'
        elseif action == 'set' then
            arg = decimalValue(value)
            if not arg then return JSON.encode({ error = 'Value must be a number' }) end
            if arg < 0 or arg > 100 then return JSON.encode({ error = 'Value out of range [0, 100]' }) end
            name = 'setBrightness'
        elseif action == 'switchOn' or action == 'switchOff' then
            name = action
        else
            return JSON.encode({ error = 'Invalid action for colorTemp' })
        end
        if type(fns[name]) ~= 'function' then return JSON.encode({ error = 'No ' .. name .. ' function' }) end
        local ok, ret = pcall(fns[name], arg)
        if not ok then
            local okS, msg = pcall(tostring, ret)
            return JSON.encode({ error = okS and msg or 'error' })
        end
        if arg ~= nil then return JSON.encode({ success = true, value = arg }) end
        return JSON.encode({ success = true })

    elseif widget.type == 'dimmer' then
        local fns = widget.fns or {}
        if action == 'set' then
            if type(fns.set) ~= 'function' then return JSON.encode({ error = 'No set function' }) end
            local numVal = tonumber(value)
            if not numVal then return JSON.encode({ error = 'Value must be a number' }) end
            if numVal < 0 or numVal > 100 then return JSON.encode({ error = 'Value out of range [0, 100]' }) end
            local ok, ret = pcall(fns.set, numVal)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true, value = numVal })
        elseif action == 'switchOn' then
            if type(fns.switchOn) ~= 'function' then return JSON.encode({ error = 'No switchOn function' }) end
            local ok, ret = pcall(fns.switchOn)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        elseif action == 'switchOff' then
            if type(fns.switchOff) ~= 'function' then return JSON.encode({ error = 'No switchOff function' }) end
            local ok, ret = pcall(fns.switchOff)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        else
            return JSON.encode({ error = 'Invalid action for dimmer' })
        end

    elseif widget.type == 'color' then
        local fns = widget.fns or {}
        if action == 'setColor' then
            if type(fns.setColor) ~= 'function' then return JSON.encode({ error = 'No setColor function' }) end
            if type(value) ~= 'table' then return JSON.encode({ error = 'Value must be {r, g, b}' }) end
            local function channel(v) return math.floor(math.max(0, math.min(255, tonumber(v) or 0)) + 0.5) end
            local ok, ret = pcall(fns.setColor, channel(value.r), channel(value.g), channel(value.b))
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        elseif action == 'set' then
            if type(fns.set) ~= 'function' then return JSON.encode({ error = 'No set function' }) end
            local numVal = tonumber(value)
            if not numVal then return JSON.encode({ error = 'Value must be a number' }) end
            if numVal < 0 or numVal > 100 then return JSON.encode({ error = 'Value out of range [0, 100]' }) end
            local ok, ret = pcall(fns.set, numVal)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true, value = numVal })
        elseif action == 'setWhite' then
            if type(fns.setWhite) ~= 'function' then return JSON.encode({ error = 'No setWhite function' }) end
            local numVal = tonumber(value)
            if not numVal then return JSON.encode({ error = 'Value must be a number' }) end
            if numVal < 0 or numVal > 100 then return JSON.encode({ error = 'Value out of range [0, 100]' }) end
            local ok, ret = pcall(fns.setWhite, numVal)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true, value = numVal })
        elseif action == 'switchOn' then
            if type(fns.switchOn) ~= 'function' then return JSON.encode({ error = 'No switchOn function' }) end
            local ok, ret = pcall(fns.switchOn)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        elseif action == 'switchOff' then
            if type(fns.switchOff) ~= 'function' then return JSON.encode({ error = 'No switchOff function' }) end
            local ok, ret = pcall(fns.switchOff)
            if not ok then return JSON.encode({ error = tostring(ret) }) end
            return JSON.encode({ success = true })
        else
            return JSON.encode({ error = 'Invalid action for color' })
        end
    end

    return JSON.encode({ error = 'Unknown widget type' })
end

--- Verify PIN for a dashboard
-- @param id string Dashboard ID
-- @param pin string PIN to verify
-- @return string JSON result
function DashboardAPI.verifyPin(id, pin, role)
    local dash = resolveFor(id, role, true)
    if not dash then
        return JSON.encode({ valid = false })
    end
    if authFor(dash, role) ~= 'pin' or not dash._pin then
        return JSON.encode({ valid = false })
    end
    -- :pin(1234) is a number, the typed PIN a string
    return JSON.encode({ valid = (tostring(pin) == tostring(dash._pin)), has_pin = true })
end

--- PIN of a 'pin' dashboard, for checking cookies server-side (never sent to pages)
-- @return string JSON {pin=...} or {}
function DashboardAPI.getPin(id, role)
    local dash = resolveFor(id, role, true)
    if not dash or authFor(dash, role) ~= 'pin' or not dash._pin then
        return JSON.encode({})
    end
    return JSON.encode({ pin = tostring(dash._pin) })
end

-- ==========================================================================
-- Module interface
-- ==========================================================================

local Dashboard = {}

--- Create a new DashboardBuilder for the given ID.
-- @api public
function Dashboard.new(id)
    return DashboardBuilder:new(id)
end

--- Register a dynamic dashboard that rebuilds on every definition request.
-- The builder function receives a fresh DashboardBuilder and should configure it.
-- build() is called automatically if the function doesn't call it.
-- @param id string Dashboard ID
-- @param builderFn function(DashboardBuilder) Builder function
-- @api public
function Dashboard.dynamic(id, builderFn)
    if type(id) ~= 'string' or id == '' then
        error('Dashboard.dynamic() requires a non-empty string ID')
    end
    if type(builderFn) ~= 'function' then
        error('Dashboard.dynamic() requires a builder function')
    end
    -- Store a sentinel with the builder function
    _dashboards[id] = { _isDynamic = true, _builderFn = builderFn, _id = id }

    -- Track insertion order
    local found = false
    for _, oid in ipairs(_dashboardOrder) do
        if oid == id then found = true; break end
    end
    if not found then
        table.insert(_dashboardOrder, id)
    end
end

--- Return current time-of-day period name.
-- @return string "morning"|"afternoon"|"evening"|"night"
-- @api public
function Dashboard.timeOfDay()
    local h = tonumber(os.date("%H"))
    if h >= 6 and h < 12 then return "morning"
    elseif h >= 12 and h < 17 then return "afternoon"
    elseif h >= 17 and h < 22 then return "evening"
    else return "night" end
end

--- Return human-friendly label for a period.
-- @api public
function Dashboard.periodLabel(period)
    local labels = {
        morning = "Rano", afternoon = "Popołudnie",
        evening = "Wieczór", night = "Noc",
    }
    return labels[period] or period
end

-- ==========================================================================
-- Plugins' dashboards: who may open them is the user's (Plugin.getPlugin(id):dashboard(id))
-- ==========================================================================

local DashAccess = {}
DashAccess.KEYS = { name = true, icon = true, auth = true, pin = true, remote = true }
DashAccess.AUTH = { session = true, pin = true, public = true, off = true }
DashAccess.REMOTE_KEYS = { pin = true, poll = true, roles = true, lan = true, cloud = true }

function DashAccess.chars(s)
    return select(2, s:gsub('[^\128-\191]', ''))
end

-- The checked grant, or nil and why
function DashAccess.spec(opts)
    if type(opts) ~= 'table' then return nil, 'opts is a table {name, auth, pin, remote}' end
    for k in pairs(opts) do
        if not DashAccess.KEYS[k] then return nil, 'unknown option "' .. tostring(k) .. '" (name, auth, pin, remote)' end
    end
    local a = {}
    if opts.name ~= nil then
        if type(opts.name) ~= 'string' or opts.name == '' or DashAccess.chars(opts.name) > 60 or opts.name:find('[%c]') then
            return nil, 'name is a text of 1 to 60 characters on one line'
        end
        a.name = opts.name
    end
    if opts.icon ~= nil then
        if type(opts.icon) ~= 'string' or not opts.icon:match('^[a-z0-9][a-z0-9-]*$') or #opts.icon > 40 then
            return nil, 'icon is a Bootstrap icon name, e.g. "cart"'
        end
        a.icon = opts.icon
    end
    if opts.auth ~= nil and not DashAccess.AUTH[opts.auth] then
        return nil, 'auth is "session", "pin", "public" or "off"'
    end
    a.auth = opts.auth
    if opts.pin ~= nil then
        if type(opts.pin) ~= 'string' or not opts.pin:match('^%d%d%d%d$') then
            return nil, 'pin is a text of 4 digits, e.g. "1234"'
        end
        a.pin = opts.pin
    end
    local r = opts.remote
    if r ~= nil and r ~= false then
        if r == true then r = {} end
        if type(r) ~= 'table' then return nil, 'remote is false, true or {pin, poll, lan, roles}' end
        for k in pairs(r) do
            if not DashAccess.REMOTE_KEYS[k] then return nil, 'remote: unknown option "' .. tostring(k) .. '" (pin, poll, lan, roles)' end
        end
        local cloud, why = DashboardBuilder._remoteCloud(r)
        if cloud == nil then return nil, 'remote: ' .. why end
        if r.pin ~= nil and type(r.pin) ~= 'boolean' then return nil, 'remote.pin is true or false' end
        local roles = r.roles
        if roles == nil then
            roles = {}
        elseif type(roles) == 'table' then
            local list = {}
            for i, v in ipairs(roles) do list[i] = v end
            local bad = badRole(list)
            if bad then return nil, 'remote.roles: invalid role "' .. bad .. '" (a-z, 0-9, - and _, as in the cloud)' end
            roles = list
        elseif type(roles) ~= 'function' then
            return nil, 'remote.roles is a list of roles or a function returning them'
        end
        if r.poll ~= nil and (type(r.poll) ~= 'number' or r.poll - r.poll ~= 0) then return nil, 'remote.poll is a number of seconds' end
        a.remote = { pin = r.pin == true, roles = roles, poll = math.max(r.poll or REMOTE.POLL, REMOTE.POLL_MIN),
            cloud = cloud }
    end
    if (a.auth == 'pin' or (a.remote and a.remote.pin)) and not a.pin then
        return nil, 'a PIN is asked for: give pin = "1234"'
    end
    return a
end

-- Sets a plugin's dashboard from what the plugin chose (_pluginOwn) and what the user granted
function Dashboard._applyAccess(b)
    local own = b._pluginOwn
    if not own then return end
    local a = (_dashboardAccess[b._plugin] or {})[b._pluginDash]
    local off = a ~= nil and a.auth == 'off'
    b._off = off or nil
    b._name = (a and a.name) or own.name
    b._icon = (a and a.icon) or own.icon or b._icon
    b._auth = (a and not off and a.auth) or own.auth
    b._pin = a and a.pin or nil
    local r = not off and a and a.remote
    b._remote = r and { pin = r.pin, roles = r.roles, poll = r.poll, cloud = r.cloud } or nil
end

-- A module's builder for a plugin's declared dashboard (Plugin.getPlugin(id):dashboard(id)): the
-- chain of Dashboard.new for who may open it; each call applies at once, no :build(). The widgets
-- are the plugin's. A PIN asked for and not given keeps the dashboard closed until it is. Its state
-- lives in the closure, not in fields: holding the builder is the grant, nothing on it to re-aim.
DashAccess.METHODS = { name = true, icon = true, auth = true, pin = true, remote = true, roles = true }

-- Stores the grant opts make and applies it; a PIN asked for and missing closes the dashboard
function DashAccess.store(pluginId, id, opts)
    local spec = DashAccess.spec(opts)
    local closed = spec == nil
    if closed then spec = { auth = 'off' } end
    _dashboardAccess[pluginId] = _dashboardAccess[pluginId] or {}
    _dashboardAccess[pluginId][id] = spec
    for _, d in pairs(_dashboards) do
        if d._plugin == pluginId and d._pluginDash == id then Dashboard._applyAccess(d) end
    end
    return spec, closed
end

function Dashboard._accessBuilder(pluginId, id, guard)
    local opts, b = {}, {}
    local spec, checking

    local function pinCheck()
        local defer = rawget(_G, 'after')
        if checking or type(defer) ~= 'function' then return end
        checking = true
        local mine = spec
        defer(0, function()
            checking = false
            local now = _dashboardAccess[pluginId]
            if now and now[id] == mine and spec == mine then
                Logger:getShared():error("[DASHBOARD] " .. pluginId .. " " .. id .. ': a PIN is asked for and not given '
                    .. '(:pin("1234")): the dashboard stays closed')
            end
        end)
    end

    -- levels: set 1, the method 2, its caller 3
    local function set(self, key, where, v)
        if self ~= b then error(where .. ': call it as a method, :' .. key .. '(...)', 3) end
        guard(where)
        local old = opts[key]
        opts[key] = v
        local _, err = DashAccess.spec(opts)
        if err and not err:find('PIN is asked', 1, true) then
            opts[key] = old -- a refused value leaves the chain as it was
            error(where .. ': ' .. err, 3)
        end
        local closed
        spec, closed = DashAccess.store(pluginId, id, opts)
        if closed then pinCheck() end
        return b
    end

    local methods = {}
    function methods.name(self, s) local r = set(self, 'name', 'dash:name', s); return r end
    function methods.icon(self, s) local r = set(self, 'icon', 'dash:icon', s); return r end
    function methods.auth(self, s) local r = set(self, 'auth', 'dash:auth', s); return r end
    function methods.pin(self, s) local r = set(self, 'pin', 'dash:pin', s); return r end
    function methods.remote(self, r)
        if self ~= b then error('dash:remote: call it as a method, :remote(...)', 2) end
        if r == nil or r == true then r = {} end
        if r ~= false then
            if type(r) ~= 'table' then error('dash:remote: expects nothing, true, false or a table', 2) end
            local copy = {}
            for k, v in pairs(r) do
                if not REMOTE.KEYS[k] then error('dash:remote: unknown option "' .. tostring(k) .. '" (pin, poll, lan)', 2) end
                copy[k] = v
            end
            copy.roles = type(opts.remote) == 'table' and opts.remote.roles or nil
            r = copy
        end
        local res = set(self, 'remote', 'dash:remote', r)
        return res
    end
    function methods.roles(self, ...)
        if self ~= b then error('dash:roles: call it as a method, :roles(...)', 2) end
        if type(opts.remote) ~= 'table' then error('dash:roles: call :remote() first', 2) end
        local list = { ... }
        if #list == 0 then error('dash:roles: expects at least one role', 2) end
        if type(list[1]) == 'function' then
            if #list > 1 then error('dash:roles: expects role names or one function', 2) end
            list = list[1]
        end
        local copy = {}
        for k, v in pairs(opts.remote) do copy[k] = v end
        copy.roles = list
        local res = set(self, 'remote', 'dash:roles', copy)
        return res
    end

    setmetatable(b, {
        __index = function(_, key)
            if methods[key] then return methods[key] end
            if DashboardBuilder[key] ~= nil then
                return function()
                    error('dash:' .. tostring(key) .. ": a plugin's dashboard is built by the plugin; a module sets "
                        .. 'only who opens it (name, icon, auth, pin, remote, roles)', 2)
                end
            end
        end,
        __newindex = function(_, key) error('dash: the builder has no field ' .. tostring(key) .. ' to set', 2) end,
        __metatable = false,
    })
    spec = DashAccess.store(pluginId, id, opts) -- a new chain is the whole grant, as Dashboard.new again
    return b
end

-- ==========================================================================
-- Media: "media:<name>" wherever a picture's address goes (#372)
-- ==========================================================================

-- Names a dashboard's functions gave (an image's url, artwork): [dashboard][name][widget] = true
Dashboard._mediaSeen = {}
-- Missing names and dropped wallpapers already logged, by "dashboard/place/value"; at most 200
Dashboard._mediaLogged = { ['#'] = 0 }

function Dashboard._mediaLog(key, fmt, ...)
    local logged = Dashboard._mediaLogged
    if logged[key] or logged['#'] > 200 then return end
    logged['#'] = logged['#'] + 1
    if logged['#'] > 200 then
        Logger:getShared():warn('[DASHBOARD] more missing media names, not logged until a reload')
        return
    end
    logged[key] = true
    Logger:getShared():warn(fmt, ...)
end

--- "media:<name>" as its /media/ address: '' when there is no such picture (logged once);
-- any other value as it is
function Dashboard._mediaUrl(v, dashId, where)
    if type(v) ~= 'string' or v:sub(1, 6) ~= 'media:' then return v end
    local name = v:sub(7)
    local seen = Dashboard._mediaSeen[dashId] or { ['#'] = 0 }
    Dashboard._mediaSeen[dashId] = seen
    where = where == nil and '?' or tostring(where)
    local places = seen[name]
    if not (places and places[where]) and seen['#'] < 100 then
        places = places or {}
        places[where] = true
        seen[name] = places
        seen['#'] = seen['#'] + 1
    end
    local url = __go_media_url and __go_media_url(name)
    if url then return url end
    Dashboard._mediaLog(tostring(dashId) .. '/' .. tostring(where) .. '/' .. name,
        '[DASHBOARD] %s/%s: no picture media:%s (Media in the panel)', tostring(dashId), tostring(where), name)
    return ''
end

-- Dashboards whose theme function failed, logged once until it gives a table again
Dashboard._themeFailing = {}
-- Dashboards whose last definition had a theme function (a dynamic one's too)
Dashboard._themeLive = {}

--- The theme now: the table, or what its function returns (string values only); nil after an
-- error or a value that is not a table
function Dashboard._themeOf(dash, dashId)
    local t = dash._theme
    if type(t) ~= 'function' then return t end
    local ok, v = pcall(t)
    local key = tostring(dashId)
    if ok and type(v) == 'table' then
        Dashboard._themeFailing[key] = nil
        local out = {}
        for k, x in pairs(v) do
            if type(k) == 'string' and type(x) == 'string' then out[k] = x end
        end
        return out
    end
    if not Dashboard._themeFailing[key] then
        Dashboard._themeFailing[key] = true
        local okS, msg = pcall(__dash_error_text, v)
        Logger:getShared():warn('[DASHBOARD] %s: no theme, its function %s', key,
            ok and ('returned ' .. type(v) .. ', not a table') or ('failed: ' .. (okS and tostring(msg):sub(1, 200) or '?')))
    end
    return nil
end

--- The theme as the page gets it: the wallpaper only as media:<name>, a path of this vclu or https://
function Dashboard._themeOut(dash, dashId)
    Dashboard._themeLive[tostring(dashId)] = type(dash._theme) == 'function' or nil
    local t = Dashboard._themeOf(dash, dashId)
    if type(t) ~= 'table' or (t.wallpaper == nil and t == dash._theme) then return t end
    local out = {}
    for k, v in pairs(t) do out[k] = v end
    local wp = Dashboard._mediaUrl(t.wallpaper, dashId, 'theme')
    local ok = type(wp) == 'string' and #wp <= 2048 and not wp:find('[%c%s"\'\\<>()]')
        and ((wp:sub(1, 1) == '/' and wp:sub(2, 2) ~= '/' and #wp > 1) or wp:lower():match('^https://[^/]') ~= nil)
    if ok then
        out.wallpaper = wp
    else
        out.wallpaper = nil
        if wp ~= nil and wp ~= '' then
            Dashboard._mediaLog(tostring(dashId) .. '/theme/' .. tostring(t.wallpaper):sub(1, 100),
                '[DASHBOARD] %s: wallpaper dropped, it takes media:<name>, a /path or https:// only', tostring(dashId))
        end
    end
    -- an empty table would go out as a JSON array
    return next(out) ~= nil and out or nil
end

--- The pictures dashboards name: media name -> [{dashboard, widget}] ("theme": the wallpaper)
-- @param role string|nil a remote viewer's role: only remote dashboards and the widgets they show remotely
-- @return string JSON
function DashboardAPI.media(role)
    local out = {}
    local function add(name, dashId, where)
        local list = out[name] or {}
        out[name] = list
        for _, u in ipairs(list) do
            if u.dashboard == dashId and u.widget == where then return end
        end
        list[#list + 1] = { dashboard = dashId, widget = where }
    end
    local function named(v, dashId, where)
        if type(v) == 'string' and v:sub(1, 6) == 'media:' then add(v:sub(7), dashId, where) end
    end
    local ids = {}
    for id in pairs(_dashboards) do ids[#ids + 1] = id end
    table.sort(ids)
    local shown = {} -- [dashboard][widget id]: the places this viewer gets
    for _, id in ipairs(ids) do
        local dash = role == nil and resolveDashboard(id) or resolveFor(id, role)
        if dash then
            shown[id] = { theme = true }
            if type(dash._theme) == 'table' then named(dash._theme.wallpaper, id, 'theme') end
            for _, sec in ipairs(dash._sections) do
                for _, w in ipairs(sec.widgets) do
                    shown[id][tostring(w.id)] = true
                    if w.type == 'image' then named(w.url, id, tostring(w.id)) end
                end
            end
        end
    end
    for dashId, names in pairs(Dashboard._mediaSeen) do
        for name, places in pairs(names) do
            if name ~= '#' then
                for where in pairs(places) do
                    if role == nil or (shown[dashId] and shown[dashId][tostring(where)]) then
                        add(name, dashId, where)
                    end
                end
            end
        end
    end
    return JSON.encode(out)
end

-- Attach API for Go calls
Dashboard.API = DashboardAPI

return Dashboard
