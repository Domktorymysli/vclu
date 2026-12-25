--- Draw - scene widgets: a drawing described by data that the panel and the apps draw and
-- animate themselves (ticket #228, docs/scene-contract.md). A dashboard adds one with
-- section:scene(id, label, draw, opts); draw(s) builds the scene once per definition (a Lua
-- reload, a dynamic dashboard's period), opts.values() gives its variables on every poll and
-- opts.actions its taps and drags. Every node is a table of the contract's keys.
-- @module core.Draw
--
-- Usage:
--   dash:section('Salon', 'house')
--       :scene('termostat', 'Termostat', function(s)
--           s:size(220, 220)
--           s:group{ x = 110, y = 110, drag = { bind = 'setpoint', action = 'set', axis = 'angle',
--                    angles = { -135, 135 }, range = { 16, 26 }, step = 0.5, area = { -100, -100, 200, 200 },
--                    label = 'Nastawa', value = '%.1f °C' } }
--               :ellipse{ rx = 92, fill = '$surface2', stroke = '$border' }
--               :text{ text = Draw.bind('setpoint', { format = '%.1f°' }), size = 34, weight = 700 }
--       end, {
--           values = function() return { setpoint = th:getTarget() } end,
--           actions = { set = function(v) th:setSetpoint(v) end },
--       })

local Draw = {}

--- The builder draw(s) gets: s is the scene, s:group{...} and s:symbol(name) give builders of
-- their own children with the same node methods.
local DrawHandle = {}
-- A builder is an empty table: its state stays here, out of reach of the drawing (a plugin's too)
local priv = setmetatable({}, { __mode = 'k' })
local HandleMeta = {
    __index = DrawHandle,
    __newindex = function() error('a scene builder has no fields to set: call its methods, s:rect{ ... }', 2) end,
    __metatable = false,
}

local SCENE_KEYS = { values = true, actions = true, icon = true, visible = true, span = true, size = true, remote = true }
local MAX_DEPTH = 16 -- tables inside one node's keys
-- A placeholder of the media library's form: "media:<name>" is checked as a picture, given its address per definition
local MEDIA_CHECK = '/media/' .. string.rep('0', 64) .. '.png'

-- "file:line" of the code level frames above the caller of where (error()'s levels)
local function where(level)
    local info = debug and debug.getinfo and debug.getinfo(level + 1, 'Sl')
    if not info or not info.currentline or info.currentline < 0 then return '?' end
    return tostring(info.short_src or info.source) .. ':' .. tostring(info.currentline)
end

local function finite(v) return type(v) == 'number' and v - v == 0 end

-- characters (code points) of a text
local function utf8len(s) local _, n = s:gsub('[^\128-\191]', '') return n end

local function scalar(v)
    local t = type(v)
    return t == 'string' or t == 'boolean' or finite(v)
end

-- A node's keys copied: the scene is data, so functions are refused; a binding's map gets string keys
local function copy(v, depth, path)
    local t = type(v)
    if t == 'function' or t == 'userdata' or t == 'thread' then
        error(path .. ' is a ' .. t .. ': a scene is data, its variables come from opts.values', 0)
    end
    if t ~= 'table' then return v end
    if depth > MAX_DEPTH then error(path .. ': tables nested deeper than ' .. MAX_DEPTH, 0) end
    local out = {}
    for k, x in pairs(v) do out[k] = copy(x, depth + 1, path .. '.' .. tostring(k)) end
    if out.bind ~= nil and type(out.map) == 'table' then
        local m = {}
        for k, x in pairs(out.map) do m[tostring(k)] = x end -- "true", "2.5", as the contract's keys
        out.map = m
    end
    return out
end

local function handle(st, list, node, root)
    local h = setmetatable({}, HandleMeta)
    priv[h] = { st = st, list = list, node = node, root = root }
    return h
end

-- Adds a node of kind to the handle's list; levels: add 1, the method 2, the drawing 3
local function add(self, kind, t)
    local p = priv[self]
    if not p then error('s:' .. kind .. ': call it as a method, s:' .. kind .. '{ ... }', 3) end
    if p.st.closed then error('s:' .. kind .. ': the scene is built; nodes are added only while draw runs', 3) end
    if t == nil and kind == 'group' then t = {} end
    if type(t) ~= 'table' then error('s:' .. kind .. ' takes a table of the node\'s keys: s:' .. kind .. '{ ... }', 3) end
    if t.kind ~= nil then error('s:' .. kind .. ': the method gives the kind, leave kind out', 3) end
    if t.children ~= nil then
        error('s:' .. kind .. ': children are added through the group: local g = s:group{ ... }; g:rect{ ... }', 3)
    end
    local st = p.st
    st.count = st.count + 1
    if st.count > (__go_scene_max_nodes or 2000) then
        error('s:' .. kind .. ': more than ' .. tostring(__go_scene_max_nodes or 2000) .. ' nodes in one scene', 3)
    end
    local ok, node = pcall(copy, t, 0, kind)
    if not ok then error('s:' .. kind .. ': ' .. tostring(node), 3) end
    node.kind = kind
    local list = p.list
    if not list then
        list = {}
        p.node.children = list
        p.list = list
    end
    list[#list + 1] = node
    st.lines[node] = where(3)
    return node
end

local function rootOnly(self, name)
    local p = priv[self]
    if not p then error('s:' .. name .. ': call it as a method, s:' .. name .. '(...)', 3) end
    if not p.root then error(':' .. name .. ' is the scene\'s, not a group\'s or a symbol\'s: call it on s', 3) end
    if p.st.closed then error('s:' .. name .. ': the scene is built; it changes only while draw runs', 3) end
    return p.st
end

--- The scene's size in its own units; the tile keeps its aspect ratio and scales it to its width.
-- @param w number Width above 0
-- @param h number Height above 0
-- @return table the scene (s), for a chain
-- @api public
function DrawHandle:size(w, h)
    local st = rootOnly(self, 'size')
    if not finite(w) or not finite(h) then error('s:size takes two numbers above 0', 2) end
    st.scene.w = w
    st.scene.h = h
    st.top.size = where(2)
    return self
end

--- The tile's background: a colour or a theme token (default "$surface").
-- @param color string "#rrggbb", "#rrggbbaa" or a token such as "$surface2", "$accent/55"
-- @return table the scene (s)
-- @api public
function DrawHandle:bg(color)
    local st = rootOnly(self, 'bg')
    if type(color) ~= 'string' then error('s:bg takes a colour or a theme token', 2) end
    st.scene.bg = color
    st.top.bg = where(2)
    return self
end

--- The colour depth fades towards (a group's z); a group's own fog takes over inside it.
-- @param color string A colour or a theme token
-- @return table the scene (s)
-- @api public
function DrawHandle:fog(color)
    local st = rootOnly(self, 'fog')
    if type(color) ~= 'string' then error('s:fog takes a colour or a theme token', 2) end
    st.scene.fog = color
    st.top.fog = where(2)
    return self
end

--- Translations of the scene's strings (texts, labels, map results, formats); Polish is the source.
-- Several calls add up.
-- @param langs table { en = { ["Salon"] = "Living room", ["%.1f °C"] = "%.1f °C" } }
-- @return table the scene (s)
-- @api public
function DrawHandle:i18n(langs)
    local st = rootOnly(self, 'i18n')
    if type(langs) ~= 'table' then error('s:i18n takes { en = { ["Polish"] = "English" } }', 2) end
    local sc = st.scene
    sc.i18n = sc.i18n or {}
    for lang, strs in pairs(langs) do
        if type(lang) ~= 'string' or type(strs) ~= 'table' then
            error('s:i18n takes { en = { ["Polish"] = "English" } }', 2)
        end
        sc.i18n[lang] = sc.i18n[lang] or {}
        for k, v in pairs(strs) do
            if type(k) ~= 'string' or type(v) ~= 'string' or utf8len(v) > 200 then
                error('s:i18n: ' .. lang .. '["' .. tostring(k) .. '"]: a translation is text to text, at most 200 characters', 2)
            end
            sc.i18n[lang][k] = v
        end
    end
    st.top.i18n = where(2)
    return self
end

--- A drawing defined once and placed by s:use{ symbol = name, x, y, scale, params }. Inside it
-- {p = "name"} is a parameter's value, and a binding to "$name" reads the variable the parameter names.
-- @param name string The symbol's name
-- @return table the symbol's builder: its node methods add to the symbol
-- @usage local mcb = s:symbol('mcb'); mcb:rect{ w = 21, h = 84, fill = Draw.bind('$state', { map = { [true] = '#d9343c', [false] = '#2fae5f' } }) }
-- @api public
function DrawHandle:symbol(name)
    local st = rootOnly(self, 'symbol')
    if type(name) ~= 'string' or name == '' then error('s:symbol: the name is a non-empty string', 2) end
    local sc = st.scene
    sc.symbols = sc.symbols or {}
    if sc.symbols[name] then error('s:symbol: "' .. name .. '" is already defined', 2) end
    local sym = { nodes = {} }
    sc.symbols[name] = sym
    st.lines[sym] = where(2)
    return handle(st, sym.nodes, nil, false)
end

--- A rectangle: x, y (0), w, h, r (corner radius), fill and stroke (stroke, sw, cap, dash, flow);
-- show, opacity; tap or drag makes it a region (it needs a fill and a label).
-- @param t table The node's keys
-- @return table the same builder, for a chain
-- @api public
function DrawHandle:rect(t) add(self, 'rect', t); return self end

--- An ellipse: cx, cy (0), rx, ry (= rx), arc = {start, end} (degrees, 0 at the top, clockwise;
-- only a stroke), fill and stroke; tap or drag on a full ellipse.
-- @param t table The node's keys
-- @return table the same builder
-- @api public
function DrawHandle:ellipse(t) add(self, 'ellipse', t); return self end

--- A path: d (SVG path data, starting with M), fill and stroke; flow = {speed, dash, idle} moves
-- dashes along it.
-- @param t table The node's keys
-- @return table the same builder
-- @api public
function DrawHandle:path(t) add(self, 'path', t); return self end

--- One line of text: text (a string or a binding with format), x, y (its middle), size (12),
-- weight (400), align ("left", "center", "right"), mono, maxW (shrinks to fit), fill ("$text").
-- @param t table The node's keys
-- @return table the same builder
-- @api public
function DrawHandle:text(t) add(self, 'text', t); return self end

--- An icon every client ships, by name (alert, bulb, drop, fan, filter, flame, home, lock, power,
-- pylon, shield, sun, thermo, unlock, walk): x, y (its centre), size (24), sw (2), fill ("$text").
-- @param t table The node's keys
-- @return table the same builder
-- @api public
function DrawHandle:icon(t) add(self, 'icon', t); return self end

--- A picture stretched to x, y, w, h: href = "media:<name>" (the media library) or a PNG or JPEG
-- data URI up to 256 KiB; a binding's value "media:<name>" is given its address too.
-- @param t table The node's keys
-- @return table the same builder
-- @api public
function DrawHandle:image(t) add(self, 'image', t); return self end

--- Places a symbol: symbol (its name), x, y, scale, params = {name = value} for its {p = name}
-- and "$name" bindings. Not inside a symbol.
-- @param t table The node's keys
-- @return table the same builder
-- @api public
function DrawHandle:use(t) add(self, 'use', t); return self end

--- A group: x, y, rotate, scale, z (0 front .. 1 back), fog, clip (a rect, ellipse or path table
-- with kind), behave (sway, wander, school, emit, spin, pulse, or a list), press, tap or drag with
-- area = {x, y, w, h}. Its children are added through the builder it returns.
-- @param t table|nil The group's keys
-- @return table the group's builder: its node methods add children
-- @usage s:group{ x = 336, y = 25, press = 0.86, tap = { action = 'pump', label = 'Pompa', area = { -18, -18, 36, 36 } } }:ellipse{ rx = 16, fill = '$accent' }:icon{ name = 'drop', size = 18 }
-- @api public
function DrawHandle:group(t)
    local node = add(self, 'group', t)
    return handle(priv[self].st, nil, node, false)
end

--- A binding: the property follows the widget's variable name through the form's mapping
-- (map, range with to or colors, format, abs, tween), as {bind = name, ...}.
-- @param name string The variable from opts.values ("$name" inside a symbol: the variable its parameter names)
-- @param form table|nil { map = { [true] = 1, [false] = 0, ["else"] = 0.5 } } or { range = {16, 26}, to = {-135, 135}, tween = 120 } or { format = "%.1f °C" }
-- @return table the binding
-- @usage s:text{ text = Draw.bind('temp', { format = '%.1f °C' }) }
-- @api public
function Draw.bind(name, form)
    if type(name) ~= 'string' or name == '' then error('Draw.bind: the variable is a non-empty string', 2) end
    if form ~= nil and type(form) ~= 'table' then
        error('Draw.bind("' .. name .. '"): the form is a table (map, range, to, colors, format, abs, tween)', 2)
    end
    local b = {}
    for k, v in pairs(form or {}) do b[k] = v end
    if b.bind ~= nil then error('Draw.bind("' .. name .. '"): the variable is the first argument, not form.bind', 2) end
    b.bind = name
    return b
end

-- ==========================================================================
-- The widget: built once, values per poll, actions through the dashboard's path
-- ==========================================================================

-- The line of a problem's path (nodes[3].children[0].fill): the deepest node the drawing made on it
local function lineOf(st, path)
    local top = path:match('^(%a+)')
    if top == 'w' or top == 'h' then return st.top.size or st.line end
    if st.top[top] then return st.top[top] end
    local line, obj = st.line, st.scene
    for seg in path:gmatch('[^%.]+') do
        local key, rest = seg:match('^([^%[]*)(.*)$')
        if type(obj) == 'table' and key ~= '' then obj = obj[key] end
        if st.lines[obj] then line = st.lines[obj] end
        for i in rest:gmatch('%[(%d+)%]') do
            obj = type(obj) == 'table' and obj[tonumber(i) + 1] or nil
            if st.lines[obj] then line = st.lines[obj] end
        end
    end
    return line
end

-- What a scene's regions may send: action -> {ranges, args, any, none, line}
local function regionIndex(st)
    local idx = {}
    local function entry(action, n)
        local r = idx[action]
        if not r then
            r = { ranges = {}, args = {}, line = st.lines[n] or st.line }
            idx[action] = r
        end
        return r
    end
    local function region(n, params)
        local t = n.tap
        if type(t) == 'table' and type(t.action) == 'string' then
            local r = entry(t.action, n)
            local a = t.arg
            if type(a) == 'table' and a.p ~= nil and params then a = params[a.p] end
            if a == nil then r.none = true
            elseif scalar(a) then r.args[type(a) .. ':' .. tostring(a)] = true
            else r.any = true end -- a binding: the value of the moment
        end
        local d = n.drag
        if type(d) == 'table' and type(d.action) == 'string' and type(d.range) == 'table' then
            local r = entry(d.action, n)
            r.ranges[#r.ranges + 1] = { math.min(d.range[1], d.range[2]), math.max(d.range[1], d.range[2]) }
        end
    end
    local function walk(list, params)
        for _, n in ipairs(list or {}) do
            region(n, params)
            if n.kind == 'group' then walk(n.children, params) end
            if n.kind == 'use' and st.scene.symbols then
                local sym = st.scene.symbols[n.symbol]
                walk(sym and sym.nodes, type(n.params) == 'table' and n.params or {})
            end
        end
    end
    walk(st.scene.nodes, nil)
    return idx
end

-- Images named "media:<name>" and the variables bound to an href: given addresses per definition and poll
local function mediaRefs(st)
    local refs, vars = {}, {}
    local function walk(list)
        for _, n in ipairs(list or {}) do
            if n.kind == 'image' then
                if type(n.href) == 'string' and n.href:sub(1, 6) == 'media:' then
                    refs[#refs + 1] = { node = n, name = n.href }
                    n.href = MEDIA_CHECK
                elseif type(n.href) == 'table' and type(n.href.bind) == 'string' then
                    vars[n.href.bind] = true
                end
            end
            if n.kind == 'group' then walk(n.children) end
        end
    end
    walk(st.scene.nodes)
    for _, sym in pairs(st.scene.symbols or {}) do walk(sym.nodes) end
    return refs, vars
end

-- Every string in v: what a widget's strings are looked up against
local function usedStrings(v, out, depth)
    if type(v) == 'string' then out[v] = true
    elseif type(v) == 'table' and depth < 40 then
        for k, x in pairs(v) do
            if k ~= 'i18n' then usedStrings(x, out, depth + 1) end
        end
    end
    return out
end

-- Translations of a widget's strings, only those the scene uses; the drawing's own s:i18n wins
local function addStrings(sc, strings)
    if type(strings) ~= 'table' then return end
    local used = usedStrings(sc, {}, 0)
    for lang, strs in pairs(strings) do
        -- only text to text, as s:i18n takes; anything else of a type's strings is left out
        for k, v in pairs(type(lang) == 'string' and type(strs) == 'table' and strs or {}) do
            if used[k] and type(v) == 'string' and utf8len(v) <= 200 then
                sc.i18n = sc.i18n or {}
                sc.i18n[lang] = sc.i18n[lang] or {}
                if sc.i18n[lang][k] == nil then sc.i18n[lang][k] = v end
            end
        end
    end
end

-- Builds the scene: {scene, regions, media, hrefVars} or {error} with the module's line;
-- strings: a widget type's translations
function Draw._build(draw, line, actions, strings)
    local st = { scene = { nodes = {} }, lines = {}, top = {}, count = 0, line = line }
    local ok, err = pcall(draw, handle(st, st.scene.nodes, nil, true))
    st.closed = true -- a builder kept past draw changes nothing
    if not ok then
        local okS, msg = pcall(tostring, err)
        return { error = okS and msg or 'the drawing failed' }
    end
    local sc = st.scene
    addStrings(sc, strings)
    if sc.i18n and next(sc.i18n) == nil then sc.i18n = nil end
    local refs, vars = mediaRefs(st)
    local encoded, js = pcall(JSON.encode, sc)
    if not encoded then return { error = line .. ': the scene could not be written as JSON: ' .. tostring(js) } end
    local version, problems = __go_scene_check(js)
    if #problems > 0 then
        local msgs = {}
        for i, p in ipairs(problems) do
            if i > 5 then
                msgs[#msgs + 1] = '(' .. (#problems - 5) .. ' more)'
                break
            end
            msgs[#msgs + 1] = lineOf(st, p.path) .. ': ' .. p.path .. ': ' .. p.msg
        end
        return { error = table.concat(msgs, '\n') }
    end
    sc.draw = version
    local idx = regionIndex(st)
    for name, r in pairs(idx) do
        if type(actions) ~= 'table' or type(actions[name]) ~= 'function' then
            local have = {}
            for k in pairs(type(actions) == 'table' and actions or {}) do have[#have + 1] = tostring(k) end
            table.sort(have)
            return { error = r.line .. ': action "' .. name .. '" has no function in opts.actions ('
                .. (#have > 0 and table.concat(have, ', ') or 'none') .. ')' }
        end
    end
    return { scene = sc, regions = idx, media = refs, hrefVars = vars }
end

-- Built scenes of dynamic dashboards, by dashboard and widget: rebuilt when the period changes
Draw._built = {}

-- Errors already logged, by "dashboard/widget/message": at most LOG_PER_WIDGET per widget, so
-- one noisy tile leaves the others theirs, and LOG_ALL in all
Draw._logged = { ['#'] = 0 }
Draw._loggedBy = {}
local LOG_PER_WIDGET, LOG_ALL = 10, 2000

function Draw._log(key, fmt, ...)
    local logged = Draw._logged
    if logged[key] or logged['#'] >= LOG_ALL then return end
    local scope = key:match('^[^/]*/[^/]*') or key
    local n = Draw._loggedBy[scope] or 0
    if n >= LOG_PER_WIDGET then return end
    Draw._loggedBy[scope] = n + 1
    logged['#'] = logged['#'] + 1
    logged[key] = true
    Logger:getShared():warn(fmt, ...)
end

-- section:scene's widget; errors in its arguments at the module's line (level 3), a broken
-- drawing as the widget's error, so the rest of the dashboard stays
function Draw._widget(builder, id, label, draw, opts)
    local w = 'section:scene("' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:scene: id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(w .. ': label must be a string', 3) end
    if type(draw) ~= 'function' then error(w .. ': draw must be a function(s) building the scene, got ' .. type(draw), 3) end
    if opts ~= nil and type(opts) ~= 'table' then error(w .. ': opts must be a table', 3) end
    opts = opts or {}
    for k in pairs(opts) do
        if not SCENE_KEYS[k] then
            error(w .. ': unknown option "' .. tostring(k) .. '" (actions, icon, remote, size, span, values, visible)', 3)
        end
    end
    if opts.values ~= nil and type(opts.values) ~= 'function' then error(w .. ': opts.values must be a function returning the variables', 3) end
    if opts.actions ~= nil then
        if type(opts.actions) ~= 'table' then error(w .. ': opts.actions must be a table { name = function(value) }', 3) end
        for k, fn in pairs(opts.actions) do
            if type(k) ~= 'string' or type(fn) ~= 'function' then
                error(w .. ': opts.actions must be a table { name = function(value) }', 3)
            end
        end
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(w .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    -- a problem of the scene itself (its size) is at the drawing's first line
    local info = debug and debug.getinfo and debug.getinfo(draw, 'S')
    local line = info and info.linedefined and info.linedefined > 0
        and tostring(info.short_src or info.source) .. ':' .. info.linedefined or where(3)
    local built
    if builder._dynamic then
        local key, period = tostring(builder._id) .. '\0' .. id, Dashboard.timeOfDay()
        local c = Draw._built[key]
        if c and c.period == period then
            built = c.built
        else
            built = Draw._build(draw, line, opts.actions)
            Draw._built[key] = { period = period, built = built }
        end
    else
        built = Draw._build(draw, line, opts.actions)
    end
    if built.error then
        Draw._log(tostring(builder._id) .. '/' .. id .. '/' .. built.error, '[DASHBOARD] %s/%s: the scene is not drawn: %s',
            tostring(builder._id), id, built.error)
    end
    return { id = id, type = 'scene', label = label, icon = opts.icon or 'easel', opts = opts, _built = built }
end

-- The widget's part of the definition: the scene (pictures given their addresses) or its error;
-- for a viewer asked to confirm, the actions that ask (contract, section 1)
function Draw._define(dashId, w, widget, confirm)
    local b = Draw._builtOf(w)
    if b.error then
        widget.error = b.error
        return
    end
    for _, r in ipairs(b.media) do r.node.href = Dashboard._mediaUrl(r.name, dashId, w.id) end
    widget.scene = b.scene
    if confirm and next(b.regions) then
        widget.actions = {}
        for name in pairs(b.regions) do widget.actions[name] = { confirm = true } end
    end
end

-- Variables one scene sends in a poll; more are left out
Draw.MAX_VARIABLES = 500

-- The widget's entry in a poll: its variables (numbers, true/false, text), nil without any
function Draw._values(dashId, w)
    local b = Draw._builtOf(w)
    local fn = b.values or w.opts.values
    if b.error or type(fn) ~= 'function' then return nil end
    local key = tostring(dashId) .. '/' .. w.id
    local ok, vals = pcall(fn)
    if not ok then
        local okS, msg = pcall(tostring, vals)
        Draw._log(key .. '/' .. (okS and msg or '?'), '[DASHBOARD] %s: values failed: %s', key, okS and msg or '?')
        return nil
    end
    if type(vals) ~= 'table' then
        Draw._log(key .. '/table', '[DASHBOARD] %s: values must return a table of variables, got %s', key, type(vals))
        return nil
    end
    -- every entry looked at counts, also the ones left out: a huge table costs a bounded scan
    local out, n, scanned, left = {}, 0, 0, {}
    for k, v in pairs(vals) do
        scanned = scanned + 1
        if scanned > Draw.MAX_VARIABLES then
            Draw._log(key .. '/count', '[DASHBOARD] %s: more than %d variables, the rest left out', key, Draw.MAX_VARIABLES)
            break
        end
        if type(k) == 'string' and scalar(v) then
            -- a text longer than an action may send is cut as the panel would never show it
            if type(v) == 'string' and #v > 1000 then v = v:sub(1, 1000) end
            if b.hrefVars[k] and type(v) == 'string' then v = Dashboard._mediaUrl(v, dashId, w.id) end
            out[k] = v
            n = n + 1
        elseif #left < 3 then
            left[#left + 1] = tostring(k)
        end
    end
    if #left > 0 then
        table.sort(left)
        Draw._log(key .. '/left', '[DASHBOARD] %s: variables left out (%s): a variable is named by text and is a number, true/false or text',
            key, table.concat(left, ', '))
    end
    if n == 0 then return nil end
    return out
end

-- Whether value is one the scene's regions of that action can send
local function allowed(r, value)
    if value == nil then return r.none == true or r.any == true end
    if finite(value) then
        for _, rg in ipairs(r.ranges) do
            if value >= rg[1] and value <= rg[2] then return true end
        end
    end
    if not scalar(value) or (type(value) == 'string' and #value > 1000) then return false end
    return r.any == true or r.args[type(value) .. ':' .. tostring(value)] == true
end

-- An action of a tap or a drag, after the dashboard's access checks
function Draw._action(w, action, value)
    local b = Draw._builtOf(w)
    if b.error then return { error = 'The scene is not drawn' } end
    local r = type(action) == 'string' and b.regions[action]
    if not r then return { error = 'Invalid action for scene' } end
    if not allowed(r, value) then
        return { error = #r.ranges > 0 and 'Value out of range' or 'Value not allowed' }
    end
    -- a dynamic dashboard's scene is cached: its opts of now may lack the function
    local acts = b.actions or w.opts.actions
    local fn = type(acts) == 'table' and acts[action]
    if type(fn) ~= 'function' then return { error = 'No ' .. action .. ' function' } end
    local ok, ret = pcall(fn, value)
    if not ok then
        local okS, msg = pcall(tostring, ret)
        return { error = okS and msg or 'error' }
    end
    local result = { success = true, value = value }
    if type(ret) == 'string' then result.message = ret end
    return result
end

-- ==========================================================================
-- Widget types: plugin:widget and Draw.widget define one, section:widget places it
-- ==========================================================================

local OPTION_TYPES = { number = true, numbers = true, string = true, color = true, bool = true, list = true,
    value = true, object = true }
local OPTION_KEYS = { type = true, required = true, default = true, count = true }
local SPEC_KEYS = { options = true, draw = true, values = true, actions = true, strings = true }
local PLACED_KEYS = { actions = true, icon = true, visible = true, span = true, size = true, remote = true }
local NAME = '^[a-z][a-z0-9_]*$'
local MAX_OPTIONS, MAX_TYPE_ACTIONS, MAX_STRING, MAX_TYPE_STRINGS = 32, 32, 1000, 2000

-- Types by key: a plugin's "<plugin id>.<name>", a module's "<set>.<name>"
local pluginTypes, moduleTypes = {}, {}

local function sortedList(t)
    local out = {}
    for k in pairs(t) do out[#out + 1] = tostring(k) end
    table.sort(out)
    return out
end

local function sortedKeys(t) return table.concat(sortedList(t), ', ') end

-- Plain data a list option may hold: numbers, text, true/false and tables of them
local function plainData(v, depth)
    local t = type(v)
    if t == 'string' or t == 'boolean' then return true end
    if t == 'number' then return finite(v) end
    if t ~= 'table' or getmetatable(v) ~= nil or depth > 8 then return false end
    for k, x in pairs(v) do
        if (type(k) ~= 'string' and type(k) ~= 'number') or not plainData(x, depth + 1) then return false end
    end
    return true
end

local function deepCopy(v)
    if type(v) ~= 'table' then return v end
    local out = {}
    for k, x in pairs(v) do out[k] = deepCopy(x) end
    return out
end

local function callable(obj, name)
    local ok, f = pcall(function() return obj[name] end)
    return ok and type(f) == 'function'
end

-- Why v is not a value of the option, nil when it is
local function optionProblem(spec, v)
    local t = spec.type
    if t == 'number' then
        if not finite(v) then return 'a number, got ' .. type(v) end
    elseif t == 'numbers' then
        if type(v) ~= 'table' or getmetatable(v) ~= nil then return 'a list of numbers, got ' .. type(v) end
        local n = 0
        for _ in pairs(v) do n = n + 1 end
        if n ~= #v then return 'a list of numbers { 1, 2 }, not a table with names' end
        for i = 1, #v do
            if not finite(v[i]) then return 'a list of numbers; item ' .. i .. ' is ' .. type(v[i]) end
        end
        if spec.count and #v ~= spec.count then return spec.count .. ' numbers, got ' .. #v end
    elseif t == 'string' then
        if type(v) ~= 'string' then return 'a text, got ' .. type(v) end
        if #v > MAX_STRING then return 'a text up to ' .. MAX_STRING .. ' bytes' end
    elseif t == 'color' then
        if type(v) ~= 'string' then return 'a colour ("#rrggbb", "#rgb", "#rrggbbaa" or a token such as "$accent"), got ' .. type(v) end
        local why = __go_scene_color(v) -- the scene's own check: a typo in a token fails here
        if why then return why end
    elseif t == 'bool' then
        if type(v) ~= 'boolean' then return 'true or false, got ' .. type(v) end
    elseif t == 'list' then
        if type(v) ~= 'table' or not plainData(v, 0) then
            return 'a list of plain data (numbers, text, true/false and tables of them), got ' .. type(v)
        end
    elseif t == 'value' then
        if type(v) == 'function' or scalar(v) then return nil end
        if type(v) == 'table' and (callable(v, 'getValue') or callable(v, 'value')) then return nil end
        return 'a function returning the value, an object with getValue, or a constant; got ' .. type(v)
    elseif t == 'object' then
        if type(v) ~= 'table' or getmetatable(v) == nil then
            return 'a home object, as _:get("CLU212345678.DOU0001") gives it; got ' .. type(v)
        end
    end
    return nil
end

-- A spec of plugin:widget or Draw.widget, checked; errors without a position (the caller adds one)
local function checkSpec(where, spec)
    if type(spec) ~= 'table' then error(where .. ': the spec is a table { options, draw, values, actions, strings }', 0) end
    for k in pairs(spec) do
        if not SPEC_KEYS[k] then
            error(where .. ': unknown key "' .. tostring(k) .. '" (actions, draw, options, strings, values)', 0)
        end
    end
    if type(spec.draw) ~= 'function' then error(where .. ': draw is a function(s, o) building the scene', 0) end
    if spec.values ~= nil and type(spec.values) ~= 'function' then
        error(where .. ': values is a function(o) returning the variables', 0)
    end
    local options, n = {}, 0
    if spec.options ~= nil and type(spec.options) ~= 'table' then error(where .. ': options is a table { name = { type = ... } }', 0) end
    for name, o in pairs(spec.options or {}) do
        local w = where .. ': option ' .. tostring(name)
        if type(name) ~= 'string' or not name:match(NAME) then error(w .. ': a name is a lower-case letter, then letters, digits and _', 0) end
        if type(o) ~= 'table' then error(w .. ': { type = "number" | "numbers" | "string" | "color" | "bool" | "list" | "value" | "object" }', 0) end
        for k in pairs(o) do
            if not OPTION_KEYS[k] then error(w .. ': unknown key "' .. tostring(k) .. '" (count, default, required, type)', 0) end
        end
        if not OPTION_TYPES[o.type] then
            error(w .. ': type is one of bool, color, list, number, numbers, object, string, value; got ' .. tostring(o.type), 0)
        end
        if o.required ~= nil and type(o.required) ~= 'boolean' then error(w .. ': required is true or false', 0) end
        if o.count ~= nil and (o.type ~= 'numbers' or not finite(o.count) or o.count < 1 or o.count % 1 ~= 0) then
            error(w .. ': count is a whole number of a "numbers" option', 0)
        end
        local opt = { type = o.type, required = o.required == true, count = o.count }
        if o.default ~= nil then
            if o.type == 'object' or o.type == 'value' then error(w .. ': an ' .. o.type .. ' option has no default', 0) end
            local why = optionProblem(opt, o.default)
            if why then error(w .. ': default: ' .. why, 0) end
            opt.default = deepCopy(o.default)
        end
        n = n + 1
        if n > MAX_OPTIONS then error(where .. ': at most ' .. MAX_OPTIONS .. ' options', 0) end
        options[name] = opt
    end
    local actions, na = {}, 0
    if spec.actions ~= nil and type(spec.actions) ~= 'table' then
        error(where .. ': actions is a table { name = function(o, value) | "user" }', 0)
    end
    for name, a in pairs(spec.actions or {}) do
        if type(name) ~= 'string' or not name:match(NAME) then
            error(where .. ': action ' .. tostring(name) .. ': a name is a lower-case letter, then letters, digits and _', 0)
        end
        if type(a) ~= 'function' and a ~= 'user' then
            error(where .. ': action ' .. name .. ' is a function(o, value), or "user" for one the user maps', 0)
        end
        na = na + 1
        if na > MAX_TYPE_ACTIONS then error(where .. ': at most ' .. MAX_TYPE_ACTIONS .. ' actions', 0) end
        actions[name] = a
    end
    local strings = {}
    if spec.strings ~= nil and type(spec.strings) ~= 'table' then error(where .. ': strings is { en = { ["Polish"] = "English" } }', 0) end
    for lang, strs in pairs(spec.strings or {}) do
        if type(lang) ~= 'string' or not lang:match('^[a-z][a-z]$') or type(strs) ~= 'table' then
            error(where .. ': strings is { en = { ["Polish"] = "English" } }, a language by its two letters', 0)
        end
        strings[lang] = {}
        local count = 0
        for k, v in pairs(strs) do
            count = count + 1
            if count > MAX_TYPE_STRINGS then error(where .. ': strings.' .. lang .. ': at most ' .. MAX_TYPE_STRINGS .. ' strings', 0) end
            if type(k) ~= 'string' or type(v) ~= 'string' or #k > MAX_STRING or #v > MAX_STRING then
                error(where .. ': strings.' .. lang .. ': text to text, up to ' .. MAX_STRING .. ' bytes', 0)
            end
            strings[lang][k] = v
        end
    end
    local info = debug and debug.getinfo and debug.getinfo(spec.draw, 'S')
    local line = info and info.linedefined and info.linedefined > 0
        and tostring(info.short_src or info.source) .. ':' .. info.linedefined or where
    return { options = options, draw = spec.draw, values = spec.values, actions = actions, strings = strings, line = line }
end

-- A plugin's type (PluginSandbox, for plugin:widget): spec checked here, its functions wrapped
-- there. view(v) gives an object option as the plugin may hold it.
function Draw._registerPlugin(pluginId, name, spec, wrap, view)
    local where = 'plugin:widget(' .. tostring(name) .. ')'
    if type(name) ~= 'string' or #name > 64 or not name:match(NAME) then
        error('plugin:widget: name ' .. tostring(name) .. ' is a lower-case letter, then letters, digits and _'
            .. ' (the type is "<plugin>.<name>")', 0)
    end
    local e = checkSpec(where, spec)
    e.draw = wrap(e.draw, 'draw')
    if e.values then e.values = wrap(e.values, 'values') end
    for k, a in pairs(e.actions) do
        if type(a) == 'function' then e.actions[k] = wrap(a, 'action ' .. k) end
    end
    e.owner, e.name, e.view = pluginId, name, view
    e.shortId = pluginId:match('^@[^/]+/(.+)$') or pluginId
    e.key = pluginId .. '.' .. name
    pluginTypes[e.key] = e
    return e.key
end

-- Removes a plugin's types (cleanup); its tiles show that the widget is not available
function Draw._unregisterPlugin(pluginId)
    for k, e in pairs(pluginTypes) do
        if e.owner == pluginId then pluginTypes[k] = nil end
    end
end

--- Defines a widget type in a module, placed with section:widget("<set>.<name>", ...). The
-- spec is plugin:widget's: options checked at the user's line, draw(s, o, given) builds the scene
-- once per definition (given: { name = true } for each option the user gave, also a value option
-- that reads nil for now), values(o) gives its variables on every poll, actions = { name =
-- function(o, value) } run on its taps and drags, strings = { en = {...} } translates its Polish
-- strings. A module's type goes before a plugin's of the same name.
-- @param name string "<set>.<name>", lower-case letters, digits and _
-- @param spec table { options = { size = { type = "numbers", count = 2, required = true } }, draw = function(s, o, given) end, values = function(o) end, actions = {}, strings = {} }
-- @usage Draw.widget("dom.kafel", { options = { kolor = { type = "color", default = "$accent" } }, draw = function(s, o) s:size(100, 40); s:rect{ w = 100, h = 40, fill = o.kolor } end })
-- @api public
function Draw.widget(name, spec)
    if type(name) ~= 'string' or not name:match('^[a-z][a-z0-9_]*%.[a-z][a-z0-9_]*$') then
        error('Draw.widget: the name is "<set>.<name>": lower-case letters, digits and _ (got ' .. tostring(name) .. ')', 2)
    end
    local ok, e = pcall(checkSpec, 'Draw.widget("' .. name .. '")', spec)
    if not ok then error(e, 2) end
    e.key, e.name = name, name:match('%.(.+)$')
    e.view = function(v) return v end
    moduleTypes[name] = e
end

-- The type a name places: a module's first, then a plugin's by its full id or its short one;
-- on a plugin's own dashboard (owner) only that plugin's
local function resolve(name, owner)
    if type(name) ~= 'string' then return nil end
    if owner then
        local e = pluginTypes[name]
        return e and e.owner == owner and e or nil
    end
    if moduleTypes[name] then return moduleTypes[name] end
    if pluginTypes[name] then return pluginTypes[name] end
    if name:sub(1, 1) == '@' then return nil end
    local short, wname = name:match('^(.+)%.([^%.]+)$')
    local found = {}
    for k, e in pairs(pluginTypes) do
        if e.shortId == short and e.name == wname then found[#found + 1] = k end
    end
    table.sort(found)
    if #found > 1 then
        return nil, 'widget type "' .. name .. '" is defined by more than one plugin (' .. table.concat(found, ', ')
            .. '): write the full name, "' .. found[1] .. '"'
    end
    return found[1] and pluginTypes[found[1]] or nil
end

-- What the widget's code gets as o: options with defaults, a value option's value of the
-- moment, an object option as entry.view gives it, tables copied
local function optionsFor(entry, given, logKey)
    local o = {}
    for name, spec in pairs(entry.options) do
        local v = given[name]
        if v == nil then v = spec.default end
        if v ~= nil then
            if spec.type == 'value' then
                local ok, r
                if type(v) == 'function' then ok, r = pcall(v)
                elseif type(v) == 'table' then
                    if callable(v, 'getValue') then ok, r = pcall(function() return v:getValue() end)
                    else ok, r = pcall(function() return v:value() end) end
                else ok, r = true, v end
                if not ok then
                    Draw._log(logKey .. '/' .. name .. '/' .. tostring(r), '[DASHBOARD] %s: option %s not read: %s', logKey, name, tostring(r))
                end
                if not ok or not scalar(r) then v = nil else v = r end
            elseif spec.type == 'object' then
                v = entry.view(v)
            else
                v = deepCopy(v)
            end
        end
        o[name] = v
    end
    return o
end

-- The user's options and mapped actions against the type; an error names the problem
local function checkPlaced(w, entry)
    local name = 'widget "' .. w.id .. '"'
    local given = w._options
    for k in pairs(given) do
        if not entry.options[k] then
            error(name .. ': ' .. w._wtype .. ' has no option "' .. tostring(k) .. '" (' ..
                (next(entry.options) and sortedKeys(entry.options) or 'none') .. ')', 0)
        end
    end
    for k, spec in pairs(entry.options) do
        local v = given[k]
        if v == nil then
            if spec.required then error(name .. ': option ' .. k .. ' is required (' .. spec.type .. ')', 0) end
        else
            local why = optionProblem(spec, v)
            if why then error(name .. ': option ' .. k .. ': ' .. why, 0) end
            if spec.type == 'object' then
                local ok, e = pcall(entry.view, v)
                if not ok then error(name .. ': option ' .. k .. ': ' .. tostring(e), 0) end
            end
        end
    end
    local mapped = type(w.opts.actions) == 'table' and w.opts.actions or {}
    for k in pairs(mapped) do
        if not entry.actions[k] then
            error(name .. ': ' .. w._wtype .. ' has no action "' .. tostring(k) .. '" (' ..
                (next(entry.actions) and sortedKeys(entry.actions) or 'none') .. ')', 0)
        end
    end
    for k, a in pairs(entry.actions) do
        if a == 'user' and type(mapped[k]) ~= 'function' then
            error(name .. ': action ' .. k .. ' is yours to map: opts.actions = { ' .. k .. ' = function(value) ... end }', 0)
        end
    end
end

-- Builds a placed widget with its type of now
local function buildPlaced(w, entry)
    local ok, err = pcall(checkPlaced, w, entry)
    if not ok then return { error = w._line .. ': ' .. tostring(err) } end
    local logKey = tostring(w._dash) .. '/' .. w.id
    local given = w._options
    local okO, o = pcall(optionsFor, entry, given, logKey)
    if not okO then return { error = w._line .. ': widget "' .. w.id .. '": ' .. tostring(o) } end
    local mapped = type(w.opts.actions) == 'table' and w.opts.actions or {}
    local actions = {}
    for k, a in pairs(entry.actions) do
        if type(mapped[k]) == 'function' then
            actions[k] = mapped[k] -- the user's own: the module's rights, not the plugin's
        elseif type(a) == 'function' then
            actions[k] = function(value) return a(optionsFor(entry, given, logKey), value) end
        end
    end
    -- draw's third argument: the options the user gave, also a value that reads nil before a first report
    local set = {}
    for k in pairs(given) do set[k] = true end
    local built = Draw._build(function(s) entry.draw(s, o, set) end, entry.line, actions, entry.strings)
    built.actions = actions
    if entry.values then
        built.values = function() return entry.values(optionsFor(entry, given, logKey)) end
    end
    return built
end

-- The built scene of a widget: a scene's own, or a placed type's for its type of now (built
-- again when the plugin defines it again, or for a dynamic dashboard's new period)
function Draw._builtOf(w)
    if not w._wtype then return w._built end
    local entry, why = resolve(w._wtype, w._owner)
    local key = tostring(w._dash) .. '/' .. w.id
    if not entry then
        local msg = w._line .. ': ' .. (why or ('widget type "' .. w._wtype
            .. '" is not available: its plugin is not running or does not define it'))
        Draw._log(key .. '/' .. msg, '[DASHBOARD] %s: %s', key, msg)
        return { error = msg }
    end
    local period = w._dynamic and Dashboard.timeOfDay() or nil
    local cache = w._dynamic and Draw._built[tostring(w._dash) .. '\0' .. w.id] or w._cache
    if cache and cache.entry == entry and cache.period == period then return cache.built end
    local built = buildPlaced(w, entry)
    cache = { entry = entry, period = period, built = built }
    if w._dynamic then Draw._built[tostring(w._dash) .. '\0' .. w.id] = cache else w._cache = cache end
    if built.error then
        Draw._log(key .. '/' .. built.error, '[DASHBOARD] %s: the widget is not drawn: %s', key, built.error)
    end
    return built
end

local MAX_PLUGIN_DATA = 2000

-- A copy of plain data within left[1] values and 8 levels, nil past them or for anything else
local function boundedCopy(v, depth, left)
    if type(v) ~= 'table' then return v end
    if getmetatable(v) ~= nil or depth > 8 then return nil end
    local out = {}
    for k, x in pairs(v) do
        left[1] = left[1] - 1
        if left[1] < 0 then return nil end
        local c = boundedCopy(x, depth + 1, left)
        if c == nil then return nil end
        out[k] = c
    end
    return out
end

-- A plugin's dashboard (#481): the full name of a type the plugin itself defined, by its short
-- name or a full one; anything else, or a type that reaches the house, is an error
local function ownType(owner, wtype, id, options, opts)
    local short = owner:match('^@[^/]+/(.+)$') or owner
    local name = type(wtype) == 'string' and (wtype:match(NAME) and wtype
        or wtype:sub(1, #owner + 1) == owner .. '.' and wtype:sub(#owner + 2)
        or wtype:sub(1, #short + 1) == short .. '.' and wtype:sub(#short + 2)) or nil
    local w = 'section:widget("' .. tostring(wtype) .. '", "' .. tostring(id) .. '")'
    if not name or not name:match(NAME) then
        error(w .. ': a plugin\'s dashboard places only the widgets the plugin defines with plugin:widget'
            .. ' (by its name, as "' .. (name or 'lista') .. '"), not another plugin\'s or a module\'s', 3)
    end
    local key = owner .. '.' .. name
    local entry = resolve(key, owner)
    if not entry then
        error(w .. ': the plugin defines no widget "' .. name .. '": plugin:widget("' .. name .. '", spec) before placing it', 3)
    end
    if type(opts) == 'table' and opts.actions ~= nil then
        error(w .. ': opts.actions maps actions to a module\'s code; on a plugin\'s dashboard the widget\'s own actions run', 3)
    end
    for _, k in ipairs(sortedList(entry.actions)) do
        if entry.actions[k] == 'user' then
            error(w .. ': action ' .. k .. ' is "user", one the user maps on a dashboard of theirs:'
                .. ' a plugin\'s dashboard has no module to map it', 3)
        end
    end
    local given = type(options) == 'table' and options or {}
    for _, k in ipairs(sortedList(entry.options)) do
        local t, v = entry.options[k].type, given[k]
        if t == 'object' and v ~= nil then
            error(w .. ': option ' .. k .. ': an object option reaches the house; a plugin\'s dashboard gives no home object', 3)
        elseif t == 'value' and v ~= nil and type(v) ~= 'function' and not scalar(v) then
            error(w .. ': option ' .. k .. ': a constant or the plugin\'s function, not ' .. type(v), 3)
        elseif type(v) == 'table' then
            -- data copied once, bounded: every poll copies it again in the core's time
            local left = { MAX_PLUGIN_DATA }
            local c = boundedCopy(v, 0, left)
            if c == nil then
                error(w .. ': option ' .. k .. ': plain data up to ' .. MAX_PLUGIN_DATA .. ' values, 8 levels deep', 3)
            end
            given[k] = c
        end
    end
    return key
end

-- section:widget's widget: arguments checked at the module's line (level 3); with the type
-- defined now its options too, else the tile tells why once the dashboard is read
function Draw._placed(builder, wtype, id, label, options, opts)
    local owner = builder._plugin
    if owner then
        -- copied first: the plugin keeps its tables, a later change never passes the checks
        local function shallow(t)
            if type(t) ~= 'table' or getmetatable(t) ~= nil then return t end
            local c = {}
            for k, v in pairs(t) do c[k] = v end
            return c
        end
        options, opts = shallow(options), shallow(opts)
        wtype = ownType(owner, wtype, id, options, opts)
    end
    if type(wtype) ~= 'string' or not wtype:match('^.+%.[a-z][a-z0-9_]*$') then
        error('section:widget: the type is "<plugin>.<name>" (or a module\'s "<set>.<name>"), got ' .. tostring(wtype), 3)
    end
    local w = 'section:widget("' .. wtype .. '", "' .. tostring(id) .. '")'
    if type(id) ~= 'string' or id == '' then error('section:widget("' .. wtype .. '"): id must be a non-empty string', 3) end
    if type(label) ~= 'string' then error(w .. ': label must be a string', 3) end
    if options ~= nil and (type(options) ~= 'table' or getmetatable(options) ~= nil) then
        error(w .. ': options must be a table of the widget\'s options', 3)
    end
    if opts ~= nil and type(opts) ~= 'table' then error(w .. ': opts must be a table', 3) end
    opts = opts or {}
    for k in pairs(opts) do
        if not PLACED_KEYS[k] then
            error(w .. ': unknown option "' .. tostring(k) .. '" (actions, icon, remote, size, span, visible);'
                .. ' the widget\'s own options go in the fourth argument', 3)
        end
    end
    if opts.actions ~= nil then
        if type(opts.actions) ~= 'table' then error(w .. ': opts.actions must be a table { name = function(value) }', 3) end
        for k, fn in pairs(opts.actions) do
            if type(k) ~= 'string' or type(fn) ~= 'function' then
                error(w .. ': opts.actions must be a table { name = function(value) }', 3)
            end
        end
    end
    if opts.icon ~= nil and (type(opts.icon) ~= 'string' or not opts.icon:match('^[%w%-]+$')) then
        error(w .. ': opts.icon must be a Bootstrap icon name (letters, digits and -)', 3)
    end
    local placed = {
        id = id, type = 'scene', label = label, icon = opts.icon or 'easel', opts = opts,
        _wtype = wtype, _options = options or {}, _line = where(3), _dash = builder._id, _dynamic = builder._dynamic,
        _owner = owner,
    }
    local entry, why = resolve(wtype, owner)
    if why then error(w .. ': ' .. why, 3) end
    if entry then
        local ok, err = pcall(checkPlaced, placed, entry)
        if not ok then error(tostring(err), 3) end
        Draw._builtOf(placed) -- drawn at the module's load, as a scene
    end
    return placed
end

return Draw
