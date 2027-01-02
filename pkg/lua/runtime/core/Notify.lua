--- Notify - one notification API: channels, senders and the routes between them (#363, decision 0006).
--
--   Notify.send("Pralka", "Skończyła")                                   -- sender "general"
--   Notify.new("Alarm!"):body("Strefa 2: ruch"):priority("high"):tag("alarm"):open("alarm")
--       :actions{ { label = "Rozbrój", roles = { "admin" }, run = function(who) Satel.partition(1):disarm() end } }
--       :from("alarm"):send()
--   Notify.channel("ntfy_jan", { label = "ntfy: Jan", send = function(msg) ... return true end })
--   Notify.route("alarm", { "push", "@vclu/telegram:rodzina", { "ntfy_jan", high = true } })
--
-- A sender says what, a channel knows where, a route joins them. A route set on the Powiadomienia
-- page wins over the code's; a sender with neither sends a push to every member, a plugin to the
-- admins. Built-in channels: "push" (every member in the app) and "push:admins"; buttons go with
-- push only. Senders: "general" (Notify.send, Cloud.notify), a module's :from(id), "plugin:<id>",
-- "calendar:<id>", "system:maxOn".
--
-- Push goes at once; every other channel in a timer of its own: one that fails is logged and tried
-- once more after RETRY_MS, the others go on. Mutes and counters are per sender (Go keeps them);
-- limits per sender: 5 a minute and 30 an hour, a plugin 2 and 10, all plugins together 3 and 20.
-- Title at most MAX_TITLE bytes, body MAX_BODY: a plugin's longer one is an error, a module's
-- (Cloud.notify too) is cut, with a warning once per sender. A channel's send must return true.
-- send() returns the id when at least one channel took it, else nil and why.
-- @module core.Notify

local Notify = { RETRY_MS = 10000, MAX_TITLE = 200, MAX_BODY = 2000, MAX_TAG = 120, MAX_FROM = 40, MAX_CHANNELS = 4,
    MAX_MODULE_CHANNELS = 16, MAX_ROUTE = 16,
    LIMITS = { minute = 5, hour = 30 }, PLUGIN_LIMITS = { minute = 2, hour = 10 },
    ALL_PLUGINS_LIMITS = { minute = 3, hour = 20 } }

local PUSH = { push = 'all', ['push:admins'] = 'admins' } -- built-in channels: the cloud's audience
local channels = {}   -- id -> { id, owner, plugin, module, label, send }
local routes = {}     -- sender -> { { channel, high }, ... }: Notify.route
local senders = {}    -- plugin id -> true: plugins allowed "notify"
local labels = {}     -- sender -> its name on the page before it sends (a calendar's)
local windows = {}    -- sender -> { times = { unix s, ... } }
local warned = {}     -- what was logged once: "push" -> reason, "missing:<channel>" -> true
local seq = { n = 0 }

local function log() return Logger:getShared() end
local function count(sender, event, channel, why)
    if __go_notify_count then __go_notify_count(sender, event, channel or '', why and tostring(why) or '') end
end
local function now() return __go_time_ms and __go_time_ms() / 1000 or os.time() end

-- s cut to max bytes, not inside a UTF-8 character
local function clip(s, max)
    if type(s) ~= 'string' or #s <= max then return s end
    local cut = max
    while cut > 0 and s:byte(cut + 1) and s:byte(cut + 1) >= 0x80 and s:byte(cut + 1) < 0xC0 do cut = cut - 1 end
    return s:sub(1, cut)
end

-- A module's title and body over the limits are cut (a plugin's never get here), warned once per sender
local function fitText(sender, n)
    for field, max in pairs({ title = Notify.MAX_TITLE, body = Notify.MAX_BODY }) do
        local v = n[field]
        if type(v) == 'string' and #v > max then
            n[field] = clip(v, max)
            if not warned['long:' .. field .. ':' .. sender] then
                warned['long:' .. field .. ':' .. sender] = true
                log():warn('[NOTIFY] %s from %s: %d bytes cut to %d', field, sender, #v, max)
            end
        end
    end
end

local function registry()
    if not __go_notify_registry then return end
    local out = { channels = {}, senders = {}, code = {} }
    for id, ch in pairs(channels) do
        out.channels[#out.channels + 1] = { id = id, label = ch.label, owner = ch.owner, plugin = ch.plugin, module = ch.module }
    end
    table.sort(out.channels, function(a, b) return a.id < b.id end)
    for id in pairs(senders) do out.senders[#out.senders + 1] = id end
    table.sort(out.senders)
    for s, list in pairs(routes) do out.code[s] = list end
    out.labels = labels
    __go_notify_registry(JSON.encode(out))
end

-- A plugin's id as the loader takes it: [@namespace/]name, lower-case letters, digits and . _ -
local function validPlugin(id)
    local function part(p) return p:match('^[a-z0-9][a-z0-9._-]*$') ~= nil and not p:match('[._-]$') end
    local ns, name = id:match('^@([^/]+)/(.+)$')
    if ns then return part(ns) and part(name) end
    return id:sub(1, 1) ~= '@' and part(id)
end

-- A sender's id: a module's :from() text (no ':'), or plugin:<id>, calendar:<id>, system:<name>
local function validSender(s)
    if type(s) ~= 'string' or s == '' or #s > 160 or s:find('%c') or s ~= s:match('^%s*(.-)%s*$') then return false end
    local kind, rest = s:match('^([^:]*):(.*)$')
    if not kind then return #s <= Notify.MAX_FROM end
    if kind == 'plugin' then return validPlugin(rest) end
    return (kind == 'calendar' or kind == 'system') and rest ~= '' and not rest:find(':', 1, true)
end

local function validChannel(id)
    if type(id) ~= 'string' or #id > 200 then return false end
    if PUSH[id] then return true end
    local owner, name = id:match('^([^:]+):([a-z][a-z0-9_]*)$')
    if owner then return owner ~= 'push' and #name <= 32 and validPlugin(owner) end
    return id:match('^[a-z][a-z0-9_]*$') ~= nil and #id <= 32
end

-- A route's list as Notify.route takes it: { "push", { "email", high = true } }
local function parseRoute(list, where)
    if type(list) ~= 'table' then error(where .. ': the route is a list of channel ids', 3) end
    if #list > Notify.MAX_ROUTE then error(where .. ': at most ' .. Notify.MAX_ROUTE .. ' channels', 3) end
    local out, seen = {}, {}
    for i, e in ipairs(list) do
        local id, high = e, nil
        if type(e) == 'table' then id, high = e[1], e.high end
        if not validChannel(id) then
            error(where .. ': ' .. tostring(id) .. ' is not a channel id ("push", "push:admins", a module\'s channel or "<plugin id>:<name>")', 3)
        end
        if high ~= nil and type(high) ~= 'boolean' then error(where .. ': high is true or false', 3) end
        if seen[id] then error(where .. ': ' .. id .. ' twice', 3) end
        seen[id] = true
        out[i] = { channel = id, high = high or nil }
    end
    return out
end

-- Whether sender may send one more now within lim; counts it when add (key: its window, default sender)
local function fits(sender, lim, add, key)
    local t = now()
    key = key or sender
    local w = windows[key]
    if not w then w = { times = {} } windows[key] = w end
    local kept, inMinute = {}, 0
    for _, at in ipairs(w.times) do
        if at > t - 3600 then
            kept[#kept + 1] = at
            if at > t - 60 then inMinute = inMinute + 1 end
        end
    end
    w.times = kept
    if inMinute >= lim.minute then
        return false, 'rate limited: at most ' .. lim.minute .. ' notifications a minute from ' .. sender
    end
    if #kept >= lim.hour then
        return false, 'rate limited: at most ' .. lim.hour .. ' notifications an hour from ' .. sender
    end
    if add then kept[#kept + 1] = t end
    return true
end

-- Every sender has its window; plugins also share one (a key no sender has), so they leave pushes for the rest
local function allow(sender, isPlugin)
    if not isPlugin then return fits(sender, Notify.LIMITS, true) end
    local ok, why = fits(sender, Notify.PLUGIN_LIMITS, false)
    if ok then ok, why = fits('plugins', Notify.ALL_PLUGINS_LIMITS, false, ' plugins') end
    if not ok then return false, why end
    fits(sender, Notify.PLUGIN_LIMITS, true)
    return fits('plugins', Notify.ALL_PLUGINS_LIMITS, true, ' plugins')
end

-- The page's word on n from Go: { page, route, muted }; {} without Go (the draft sandbox)
local function plan(sender, n)
    if not __go_notify_plan then return {} end
    local js, err = __go_notify_plan(JSON.encode({ sender = sender, priority = n.priority or 'normal', label = n.label }))
    if not js then return nil, err end
    local ok, p = pcall(JSON.decode, js)
    if ok and type(p) == 'table' then return p end
    return nil, 'bad plan'
end

-- The route in effect: the page's, the code's, or the default; and which
local function resolve(sender, p, plugin)
    if p.page then return p.route or {}, 'page' end
    if routes[sender] then return routes[sender], 'code' end
    return { { channel = plugin and 'push:admins' or 'push' } }, 'default'
end

-- Whether dashboard id is LAN-only (:remote({lan = true})), and whether it is a dashboard
local function lanOnly(id)
    local api = Dashboard and Dashboard.API
    if not (api and api._lanOnly) then return false, true end
    return api._lanOnly(id)
end

--- A notification's open as "/d/<id>": ' sejf', '/d/sejf?x=1' and 'sejf/' are 'sejf'; nil and a warning when it names none (Cloud.notify, :open).
function Notify._dashboard(open, title, tag)
    local d = tostring(open):match('^%s*(.-)%s*$'):gsub('^/d/', ''):match('^[^/?#]*')
    if d == '' then
        log():warn('[%s] notification "%s": open = "%s" names no dashboard, left out', tag, tostring(title), tostring(open))
        return nil
    end
    if not select(2, lanOnly(d)) then
        log():warn('[%s] notification "%s": open = "%s" is no dashboard yet, sent as it is', tag, tostring(title), d)
    end
    return '/d/' .. d
end

-- What a channel gets: text only, whatever a module put in n; no link to a LAN-only dashboard
local function message(id, n, sender)
    local function text(v) return type(v) == 'string' and v or nil end
    local link = text(n.open)
    local d = link and link:gsub('^/d/', '')
    if d and lanOnly(d) then
        if not warned['lan:' .. d] then
            warned['lan:' .. d] = true
            log():warn('[NOTIFY] notification "%s": open = "%s" is a LAN-only dashboard, left out of other channels', tostring(n.title), d)
        end
        link = nil
    end
    return { id = tostring(id), title = tostring(n.title), body = text(n.body), priority = n.priority == 'high' and 'high' or 'normal',
        tag = text(n.tag), link = link, from = sender }
end

-- One call of a channel's send with a fresh copy of msg: nil when it took it, else why
local function call(ch, msg)
    local copy = {}
    for k, v in pairs(msg) do copy[k] = v end
    local ok, r1, r2 = pcall(ch.send, copy)
    if not ok then return tostring(r1) end
    if r1 == true then return nil end
    if r1 == false then return type(r2) == 'string' and r2 or 'refused' end
    if not warned['notrue:' .. ch.id] then
        warned['notrue:' .. ch.id] = true
        log():warn('[NOTIFY] channel %s: send returned %s, only true counts as delivered', ch.id, tostring(r1))
    end
    return 'send returned no true'
end

-- One try of channel id (looked up again: a restarted plugin's new channel takes the retry)
local function attempt(id, msg, try, sender)
    local ch = channels[id]
    local why = 'the channel stopped'
    if ch then why = call(ch, msg) end
    if not why then
        count(sender, 'delivered', id)
        return
    end
    if try == 1 and ch then
        log():warn('[NOTIFY] %s from %s: %s; trying again in %d s', id, sender, why, math.floor(Notify.RETRY_MS / 1000))
        TIMERS:setTimeout(Notify.RETRY_MS, function() attempt(id, msg, 2, sender) end, 'Notify.retry')
    else
        log():error('[NOTIFY] %s from %s: not delivered: %s', id, sender, why)
        count(sender, 'failed', id, why)
    end
end

local function push(id, n, cid, sender)
    local to = PUSH[cid]
    local users
    if cid == 'push' and n.to then to, users = n.to, n.users end -- Cloud.notify's to narrows it
    local ok, e = Cloud._push(id, n, { to = to ~= 'all' and to or nil, users = users })
    if ok then
        warned.push = nil
        count(sender, 'delivered', cid)
        return true
    end
    if warned.push ~= e then
        warned.push = e
        log():warn('[NOTIFY] push not sent: %s', tostring(e))
    end
    count(sender, 'failed', cid, e)
    return false, e
end

--- Sends n from sender (Cloud.notify, the chain, plugin:notify and vclu's own senders).
-- n: { title, body, priority, tag, open ("/d/<id>"), actions, expires, id, label, to, users };
-- plugin: the sending plugin's id (its sender is plugin:<id>).
function Notify._deliver(sender, n, plugin)
    fitText(sender, n)
    local p, perr = plan(sender, n)
    if not p then
        log():error('[NOTIFY] no plan for %s: %s', sender, tostring(perr))
        return nil, perr
    end
    if p.muted then
        count(sender, 'muted')
        return nil, 'muted: ' .. sender .. ' is muted on the Powiadomienia page'
    end
    local ok, why = allow(sender, plugin ~= nil)
    if not ok then
        log():warn('[NOTIFY] %s', why)
        count(sender, 'limited')
        return nil, why
    end
    local list, source = resolve(sender, p, plugin)
    local high = n.priority == 'high'
    local targets, all = {}, false
    for _, r in ipairs(list) do
        if high or not r.high then
            targets[#targets + 1] = r.channel
            if r.channel == 'push' and n.to ~= 'users' then all = true end
        end
    end
    if __sandbox_notify then
        __sandbox_notify(JSON.encode({ sender = sender, title = n.title, priority = n.priority or 'normal',
            channels = targets, route = source }))
        return nil, 'blocked: sandbox mode'
    end
    if #targets == 0 then
        count(sender, 'dropped')
        return nil, 'no channel for ' .. sender .. ' at this priority'
    end
    seq.n = seq.n + 1
    local id = n.id or string.format('n%d-%d', math.floor(now()), seq.n)
    local took, err = false, nil
    local msg, narrowed
    for _, cid in ipairs(targets) do
        if cid == 'push' then narrowed = true end
    end
    for _, cid in ipairs(targets) do
        if PUSH[cid] then
            if not (cid == 'push:admins' and all) then -- push reaches the admins already
                -- one id per push: the admins' push beside a narrowed one gets its own
                local pid = id
                if cid == 'push:admins' and narrowed then pid = tostring(id):sub(1, 57) .. ':admins' end
                local pok, e = push(pid, n, cid, sender)
                took, err = took or pok, err or e
            end
        elseif channels[cid] then
            msg = msg or message(id, n, sender)
            local m, c = msg, cid
            TIMERS:setTimeout(0, function() attempt(c, m, 1, sender) end, 'Notify.send')
            took = true
        else
            if not warned['missing:' .. cid] then
                warned['missing:' .. cid] = true
                log():warn('[NOTIFY] channel %s is not running (its plugin is stopped or removed)', cid)
            end
            count(sender, 'failed', cid, 'not running')
            err = err or (cid .. ' is not running')
        end
    end
    if took then
        count(sender, 'sent')
        return id
    end
    return nil, err or 'no channel took it'
end

-- ============================================
-- Modules: channels, routes and the chain
-- ============================================

-- The module file (under modules/) that called, for the page
local function moduleFile()
    if not (debug and debug.getinfo) then return nil end
    for level = 3, 12 do
        local info = debug.getinfo(level, 'S')
        if not info then return nil end
        local file = tostring(info.source or ''):match('.*[/\\]modules[/\\](.+%.lua)$')
        if file then return file end
    end
end

--- A channel notifications can go through: send(msg) gets msg = { id, title, body, priority, tag, link, from } and returns true when delivered, or false and why; an error, false or anything but true (nil too) is tried once more. Routes name it by its name.
-- @param name string Lower-case letters, digits and _ (at most 32), not "push"
-- @param spec table { label = "ntfy: Jan", send = function(msg) ... return true end }
-- @return string The channel's id (its name)
-- @usage Notify.channel("ntfy_jan", { label = "ntfy: Jan", send = function(msg) return HTTP:new():post("https://ntfy.sh/dom-jan", msg.title).status == 200 end })
-- @api public
function Notify.channel(name, spec)
    if type(name) ~= 'string' or #name > 32 or not name:match('^[a-z][a-z0-9_]*$') or PUSH[name] then
        error('Notify.channel: name is lower-case letters, digits and _ (at most 32), not "push"', 2)
    end
    if type(spec) ~= 'table' or type(spec.send) ~= 'function' then
        error('Notify.channel(name, { label, send = function(msg) end })', 2)
    end
    for k in pairs(spec) do
        if k ~= 'label' and k ~= 'send' then error('Notify.channel: unknown field ' .. tostring(k) .. ' (label, send)', 2) end
    end
    if spec.label ~= nil and (type(spec.label) ~= 'string' or spec.label:match('^%s*$') or #spec.label > 60) then
        error('Notify.channel: label is a string of 1 to 60 bytes', 2)
    end
    if channels[name] then error('Notify.channel: ' .. name .. ' is already registered', 2) end
    local own = 0
    for _, ch in pairs(channels) do if ch.owner == 'module' then own = own + 1 end end
    if own >= Notify.MAX_MODULE_CHANNELS then error('Notify.channel: at most ' .. Notify.MAX_MODULE_CHANNELS .. ' channels from modules', 2) end
    channels[name] = { id = name, owner = 'module', module = moduleFile(), label = spec.label or name, send = spec.send }
    warned['missing:' .. name] = nil
    registry()
    return name
end

--- Where a sender's notifications go unless the Powiadomienia page says otherwise: a list of channel ids; { id, high = true } takes high priority only. Again replaces it.
-- @param sender string "general", a module's :from() id, "plugin:<id>", "calendar:<id>" or "system:maxOn"
-- @param list table Channel ids: "push", "push:admins", a module's channel, "<plugin id>:<name>"
-- @usage Notify.route("alarm", { "push", "@vclu/telegram:rodzina", { "ntfy_jan", high = true } })
-- @api public
function Notify.route(sender, list)
    if not validSender(sender) then
        error('Notify.route: ' .. tostring(sender) .. ' is not a sender ("general", a :from() id, "plugin:<id>", "calendar:<id>", "system:maxOn")', 2)
    end
    routes[sender] = parseRoute(list, 'Notify.route')
    registry()
end

local Builder = {}
Builder.__index = Builder

local function nonEmpty(s) return type(s) == 'string' and not s:match('^%s*$') end

--- A notification to build: :body(text), :priority("high"), :tag(t), :open(dashboardId), :actions{...}, :from(id), then :send(). A title over 200 bytes or a body over 2000 is cut, with a warning in the log.
-- @param title string The title
-- @return table The builder
-- @api public
function Notify.new(title)
    if not nonEmpty(title) then error('Notify.new: title is required', 2) end
    return setmetatable({ _n = { title = title } }, Builder)
end

--- The text under the title; over 2000 bytes it is cut. @api public
function Builder:body(text)
    if text ~= nil and type(text) ~= 'string' then error('Notify: body is a string', 2) end
    self._n.body = text
    return self
end

--- "normal" (default) or "high": a route's channels marked high get high only; high sounds at once in the app. @api public
function Builder:priority(p)
    if p ~= 'normal' and p ~= 'high' then error('Notify: priority is "normal" or "high"', 2) end
    self._n.priority = p
    return self
end

--- A newer notification with the same tag replaces the older (in the app). @api public
function Builder:tag(t)
    if type(t) ~= 'string' or #t > Notify.MAX_TAG then error('Notify: tag is a string of at most ' .. Notify.MAX_TAG .. ' bytes', 2) end
    self._n.tag = t
    return self
end

--- Who speaks ("alarm", "pralka"): its route, mute and counters; without it "general". @api public
function Builder:from(id)
    if not nonEmpty(id) or #id > Notify.MAX_FROM or id:find('[%c:]') or id ~= id:match('^%s*(.-)%s*$') then
        error('Notify: from is a name of at most ' .. Notify.MAX_FROM .. ' bytes, without ":" or spaces around', 2)
    end
    self._n.from = id
    return self
end

--- The dashboard a tap opens (its id, as Cloud.notify's open); other channels get it as msg.link, a LAN-only one (:remote({lan = true})) neither. @api public
function Builder:open(dashboardId)
    if not nonEmpty(dashboardId) then error('Notify: open takes a dashboard id', 2) end
    self._n.open = Notify._dashboard(dashboardId, self._n.title, 'NOTIFY')
    return self
end

--- Up to 3 buttons in the app (push only), as Cloud.notify's actions: { label, run = function(who) ... end, roles = { "admin" }, id }. @api public
function Builder:actions(list)
    self._n.actions = Cloud._checkActions(list, 'Notify', 3)
    return self
end

--- Sends it. @return string|nil The id; nil and why when no channel took it @api public
function Builder:send()
    return Notify._deliver(self._n.from or 'general', self._n)
end

--- Notify.new(title):body(body):send(), sender "general"; a title over 200 bytes or a body over 2000 is cut. @return string|nil The id; nil and why @api public
function Notify.send(title, body)
    if not nonEmpty(title) then error('Notify.send: title is required', 2) end
    if body ~= nil and type(body) ~= 'string' then error('Notify.send: body is a string', 2) end
    return Notify._deliver('general', { title = title, body = body })
end

-- ============================================
-- vclu's own senders, plugins and the page
-- ============================================

--- A notification from vclu itself (sender "system:maxOn", "calendar:<id>"): n as _deliver takes it.
function Notify._system(sender, n)
    return Notify._deliver(sender, n)
end

--- A calendar reminder's title, body and tag (Calendar's :notify(true) and Cloud.channel).
function Notify._reminder(e)
    local kinds = { reminder = 'Przypomnienie', start = 'Teraz', ['end'] = 'Koniec' }
    local when = e.at and os.date and os.date('%H:%M', math.floor(e.at)) or nil
    local body = kinds[e.kind] or e.kind
    if when and not e.allDay then body = (body and body .. ' · ' or '') .. when end
    return e.title or e.id or 'Kalendarz', body, 'calendar:' .. tostring(e.calendar) .. ':' .. tostring(e.id)
end

--- A plugin's notification (PluginSandbox's plugin:notify checked and masked it).
function Notify._plugin(pluginId, n)
    return Notify._deliver('plugin:' .. pluginId, n, pluginId)
end

--- A calendar with :notify(true) (Calendar's :build): its sender and name on the page before its first reminder; nil label drops it.
function Notify._calendar(id, label)
    local sender = 'calendar:' .. tostring(id)
    if not validSender(sender) then return end
    if labels[sender] == label then return end
    labels[sender] = label
    registry()
end

--- A plugin allowed "notify" (PluginSandbox:create), for the page's list of senders.
function Notify._sender(pluginId)
    senders[pluginId] = true
    registry()
end

--- A channel of a plugin (PluginSandbox's plugin:notifyChannel): spec { label, send }; id "<plugin id>:<name>".
function Notify._register(pluginId, name, spec)
    if pluginId == 'push' then return nil, 'a plugin named push offers no channels' end
    local id = pluginId .. ':' .. name
    if channels[id] then return nil, 'channel ' .. name .. ' is already registered' end
    local own = 0
    for _, ch in pairs(channels) do if ch.plugin == pluginId then own = own + 1 end end
    if own >= Notify.MAX_CHANNELS then return nil, 'at most ' .. Notify.MAX_CHANNELS .. ' channels a plugin' end
    channels[id] = { id = id, owner = 'plugin', plugin = pluginId, label = spec.label, send = spec.send }
    warned['missing:' .. id] = nil
    registry()
    return id
end

--- Drops a stopped plugin's channels and its sender entry (PluginSandbox:cleanup).
function Notify._dropPlugin(pluginId)
    for id, ch in pairs(channels) do
        if ch.plugin == pluginId then channels[id] = nil end
    end
    senders[pluginId] = nil
    registry()
end

--- The page's Test: one notification through channel id at once, no retry: JSON { ok, error }.
function Notify._test(id, title)
    seq.n = seq.n + 1
    local n = { id = string.format('t%d-%d', math.floor(now()), seq.n), title = nonEmpty(title) and title or 'Test' }
    local why
    if PUSH[id] then
        local ok, e = Cloud._push(n.id, n, { to = PUSH[id] ~= 'all' and PUSH[id] or nil })
        if not ok then why = tostring(e) end
    elseif channels[id] then
        why = call(channels[id], message(n.id, n, 'test'))
    else
        why = 'not running'
    end
    count('', why and 'failed' or 'delivered', id, why)
    return JSON.encode({ ok = why == nil, error = why })
end

registry()

return Notify
