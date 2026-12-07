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
DrawHandle.__index = DrawHandle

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
    return setmetatable({ _st = st, _list = list, _node = node, _root = root }, DrawHandle)
end

-- Adds a node of kind to the handle's list; levels: add 1, the method 2, the drawing 3
local function add(self, kind, t)
    if getmetatable(self) ~= DrawHandle then error('s:' .. kind .. ': call it as a method, s:' .. kind .. '{ ... }', 3) end
    if t == nil and kind == 'group' then t = {} end
    if type(t) ~= 'table' then error('s:' .. kind .. ' takes a table of the node\'s keys: s:' .. kind .. '{ ... }', 3) end
    if t.kind ~= nil then error('s:' .. kind .. ': the method gives the kind, leave kind out', 3) end
    if t.children ~= nil then
        error('s:' .. kind .. ': children are added through the group: local g = s:group{ ... }; g:rect{ ... }', 3)
    end
    local st = self._st
    st.count = st.count + 1
    if st.count > (__go_scene_max_nodes or 2000) then
        error('s:' .. kind .. ': more than ' .. tostring(__go_scene_max_nodes or 2000) .. ' nodes in one scene', 3)
    end
    local ok, node = pcall(copy, t, 0, kind)
    if not ok then error('s:' .. kind .. ': ' .. tostring(node), 3) end
    node.kind = kind
    local list = self._list
    if not list then
        list = {}
        self._node.children = list
        self._list = list
    end
    list[#list + 1] = node
    st.lines[node] = where(3)
    return node
end

local function rootOnly(self, name)
    if getmetatable(self) ~= DrawHandle then error('s:' .. name .. ': call it as a method, s:' .. name .. '(...)', 3) end
    if not self._root then error(':' .. name .. ' is the scene\'s, not a group\'s or a symbol\'s: call it on s', 3) end
end

--- The scene's size in its own units; the tile keeps its aspect ratio and scales it to its width.
-- @param w number Width above 0
-- @param h number Height above 0
-- @return table the scene (s), for a chain
-- @api public
function DrawHandle:size(w, h)
    rootOnly(self, 'size')
    if not finite(w) or not finite(h) then error('s:size takes two numbers above 0', 2) end
    self._st.scene.w = w
    self._st.scene.h = h
    self._st.top.size = where(2)
    return self
end

--- The tile's background: a colour or a theme token (default "$surface").
-- @param color string "#rrggbb", "#rrggbbaa" or a token such as "$surface2", "$accent/55"
-- @return table the scene (s)
-- @api public
function DrawHandle:bg(color)
    rootOnly(self, 'bg')
    if type(color) ~= 'string' then error('s:bg takes a colour or a theme token', 2) end
    self._st.scene.bg = color
    self._st.top.bg = where(2)
    return self
end

--- The colour depth fades towards (a group's z); a group's own fog takes over inside it.
-- @param color string A colour or a theme token
-- @return table the scene (s)
-- @api public
function DrawHandle:fog(color)
    rootOnly(self, 'fog')
    if type(color) ~= 'string' then error('s:fog takes a colour or a theme token', 2) end
    self._st.scene.fog = color
    self._st.top.fog = where(2)
    return self
end

--- Translations of the scene's strings (texts, labels, map results, formats); Polish is the source.
-- Several calls add up.
-- @param langs table { en = { ["Salon"] = "Living room", ["%.1f °C"] = "%.1f °C" } }
-- @return table the scene (s)
-- @api public
function DrawHandle:i18n(langs)
    rootOnly(self, 'i18n')
    if type(langs) ~= 'table' then error('s:i18n takes { en = { ["Polish"] = "English" } }', 2) end
    local sc = self._st.scene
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
    self._st.top.i18n = where(2)
    return self
end

--- A drawing defined once and placed by s:use{ symbol = name, x, y, scale, params }. Inside it
-- {p = "name"} is a parameter's value, and a binding to "$name" reads the variable the parameter names.
-- @param name string The symbol's name
-- @return table the symbol's builder: its node methods add to the symbol
-- @usage local mcb = s:symbol('mcb'); mcb:rect{ w = 21, h = 84, fill = Draw.bind('$state', { map = { [true] = '#d9343c', [false] = '#2fae5f' } }) }
-- @api public
function DrawHandle:symbol(name)
    rootOnly(self, 'symbol')
    if type(name) ~= 'string' or name == '' then error('s:symbol: the name is a non-empty string', 2) end
    local sc = self._st.scene
    sc.symbols = sc.symbols or {}
    if sc.symbols[name] then error('s:symbol: "' .. name .. '" is already defined', 2) end
    local sym = { nodes = {} }
    sc.symbols[name] = sym
    self._st.lines[sym] = where(2)
    return handle(self._st, sym.nodes, nil, false)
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
    return handle(self._st, nil, node, false)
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

-- Builds the scene: {scene, regions, media, hrefVars} or {error} with the module's line
function Draw._build(draw, line, actions)
    local st = { scene = { nodes = {} }, lines = {}, top = {}, count = 0, line = line }
    local ok, err = pcall(draw, handle(st, st.scene.nodes, nil, true))
    if not ok then
        local okS, msg = pcall(tostring, err)
        return { error = okS and msg or 'the drawing failed' }
    end
    local sc = st.scene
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

-- Errors already logged, by "dashboard/widget/message"; at most 200
Draw._logged = { ['#'] = 0 }

function Draw._log(key, fmt, ...)
    local logged = Draw._logged
    if logged[key] or logged['#'] >= 200 then return end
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
    local b = w._built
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
    local fn = w.opts.values
    if w._built.error or type(fn) ~= 'function' then return nil end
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
    local out, n = {}, 0
    for k, v in pairs(vals) do
        if n >= Draw.MAX_VARIABLES then
            Draw._log(key .. '/count', '[DASHBOARD] %s: more than %d variables, the rest left out', key, Draw.MAX_VARIABLES)
            break
        end
        if type(k) == 'string' and scalar(v) then
            -- a text longer than an action may send is cut as the panel would never show it
            if type(v) == 'string' and #v > 1000 then v = v:sub(1, 1000) end
            if w._built.hrefVars[k] and type(v) == 'string' then v = Dashboard._mediaUrl(v, dashId, w.id) end
            out[k] = v
            n = n + 1
        else
            Draw._log(key .. '/' .. tostring(k), '[DASHBOARD] %s: variable %s left out: a variable is named by text and is a number, true/false or text',
                key, tostring(k))
        end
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
    local b = w._built
    if b.error then return { error = 'The scene is not drawn' } end
    local r = type(action) == 'string' and b.regions[action]
    if not r then return { error = 'Invalid action for scene' } end
    if not allowed(r, value) then
        return { error = #r.ranges > 0 and 'Value out of range' or 'Value not allowed' }
    end
    -- a dynamic dashboard's scene is cached: its opts of now may lack the function
    local fn = type(w.opts.actions) == 'table' and w.opts.actions[action]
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

return Draw
