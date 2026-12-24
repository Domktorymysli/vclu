--- Notify - one notification API, whatever the channel (#363, decision 0006).
--
--   Notify.send("Pralka", "Skończyła")
--   Notify.new("Śmieci jutro"):topic("dom"):send()
--   Notify.new("Alarm!"):body("Strefa 2: ruch"):priority("high"):tag("alarm"):open("alarm")
--       :actions{ { label = "Rozbrój", roles = { "admin" }, run = function(who) Satel.partition(1):disarm() end } }
--       :to("admins")
--       :send()
--
-- Who gets it, and how (a push to the app, Telegram, an SMS), is the user's setting on the
-- Powiadomienia page, not the sender's code: each person has channels for normal and for high
-- priority. Nothing set: a push to the members, as Cloud.notify always did. A module may name the
-- people (:to("all" | "admins" | { "cloud:12", "contact:mama" })), never the channel. Buttons
-- work in the app only; other channels get the text and a link to the dashboard.
--
-- A topic says what it is about: a module's :topic("dom"), else "general"; each plugin's is its own
-- ("plugin:<id>"), a calendar's "calendar:<id>", :maxOn's "system:maxOn". On the page each person can
-- turn topics off and a topic can be muted; high priority is never held by a topic, nor by a mute
-- unless it comes from a plugin. Every outcome is counted per topic (__go_notify_count).
--
-- Push goes at once; each plugin channel (plugin:notifyChannel) in a timer of its own: one that
-- fails is logged and tried once more after RETRY_MS, the others go on. Every sender has its own
-- limit (a module's code, each plugin, each of vclu's own): 5 a minute and 30 an hour, a plugin 2
-- and 10, all plugins together 3 and 20. send() returns the notification's id when at least one channel took it, else nil and why.
-- @module core.Notify

local Notify = { RETRY_MS = 10000, MAX_TITLE = 200, MAX_BODY = 2000, MAX_TAG = 120, MAX_ADDRESS = 128, MAX_TOPIC = 40, MAX_CHANNELS = 4,
    LIMITS = { minute = 5, hour = 30 }, PLUGIN_LIMITS = { minute = 2, hour = 10 },
    ALL_PLUGINS_LIMITS = { minute = 3, hour = 20 } }

local channels = {}   -- "<plugin id>:<name>" -> { id, plugin, label, addressLabel, pattern, send }
local senders = {}    -- plugin id -> true: plugins allowed "notify"
local windows = {}    -- sender -> { times = { unix s, ... } }
local warned = {}     -- what was logged once: "push" -> reason, "missing:<channel>" -> true
local seq = { n = 0 }

local function log() return Logger:getShared() end
local function count(topic, event, channel)
    if __go_notify_count then __go_notify_count(topic, event, channel) end
end
local function now() return __go_time_ms and __go_time_ms() / 1000 or os.time() end

local function registry()
    if not __go_notify_registry then return end
    local out = { channels = {}, senders = {} }
    for id, ch in pairs(channels) do
        out.channels[#out.channels + 1] = { id = id, plugin = ch.plugin, label = ch.label, addressLabel = ch.addressLabel }
    end
    table.sort(out.channels, function(a, b) return a.id < b.id end)
    for id in pairs(senders) do out.senders[#out.senders + 1] = id end
    table.sort(out.senders)
    __go_notify_registry(JSON.encode(out))
end

-- Whether sender may send one more now within lim; counts it when count
local function fits(sender, lim, count)
    local t = now()
    local w = windows[sender]
    if not w then w = { times = {} } windows[sender] = w end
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
    if count then kept[#kept + 1] = t end
    return true
end

-- Every sender has its window; plugins also share one, so together they leave pushes for the rest
local function allow(sender, isPlugin)
    if not isPlugin then return fits(sender, Notify.LIMITS, true) end
    local ok, why = fits(sender, Notify.PLUGIN_LIMITS, false)
    if ok then ok, why = fits('plugins', Notify.ALL_PLUGINS_LIMITS, false) end
    if not ok then return false, why end
    fits(sender, Notify.PLUGIN_LIMITS, true)
    return fits('plugins', Notify.ALL_PLUGINS_LIMITS, true)
end

local function pushFailed(reason)
    if warned.push ~= reason then
        warned.push = reason
        log():warn('[NOTIFY] push not sent: %s', tostring(reason))
    end
end

-- Where n goes: the user's routes from Go, or the default (a push to whom the sender names)
local function plan(n, plugin, topic)
    local req = { plugin = plugin, to = n.to, users = n.users, priority = n.priority or 'normal', topic = topic,
        label = n.topicLabel }
    if __go_notify_plan then
        local js, err = __go_notify_plan(JSON.encode(req))
        if not js then return nil, err end
        local ok, p = pcall(JSON.decode, js)
        if ok and type(p) == 'table' then return p end
        return nil, 'bad plan'
    end
    if plugin then return { push = { to = 'admins' } } end
    if n.to ~= 'users' then return { push = { to = n.to } } end
    local users = {}
    for _, u in ipairs(n.users or {}) do
        if u:match('^cloud:') then users[#users + 1] = u end -- a contact has no app
    end
    if #users == 0 then return {} end
    return { push = { to = 'users', users = users } }
end

local function addressFits(ch, address)
    if type(address) ~= 'string' or address == '' or #address > Notify.MAX_ADDRESS then return false end
    if not ch.pattern then return true end
    local ok, found = pcall(string.find, address, ch.pattern)
    return ok and found ~= nil
end

local function message(id, n)
    return { id = id, title = n.title, body = n.body, priority = n.priority or 'normal', tag = n.tag,
        link = n.open }
end

-- One try of a channel; the first failure plans a second, the second is logged as an error
local function attempt(ch, msg, address, person, try, topic)
    if channels[ch.id] ~= ch then
        log():warn('[NOTIFY] %s for %s: the channel stopped, not delivered', ch.id, person)
        count(topic, 'failed', ch.id)
        return
    end
    local copy = {}
    for k, v in pairs(msg) do copy[k] = v end
    local ok, r1, r2 = pcall(ch.send, copy, address)
    local why
    if not ok then why = tostring(r1)
    elseif r1 == false then why = type(r2) == 'string' and r2 or 'refused' end
    if not why then return end
    if try == 1 then
        log():warn('[NOTIFY] %s for %s: %s; trying again in %d s', ch.id, person, why, math.floor(Notify.RETRY_MS / 1000))
        TIMERS:setTimeout(Notify.RETRY_MS, function() attempt(ch, msg, address, person, 2, topic) end, 'Notify.retry')
    else
        log():error('[NOTIFY] %s for %s: not delivered: %s', ch.id, person, why)
        count(topic, 'failed', ch.id)
    end
end

--- Sends n from sender (called by Cloud.notify, the chain, plugin:notify and vclu's own senders).
-- n: { title, body, priority, tag, open ("/d/<id>"), to, users, actions, expires, id, topic, topicLabel };
-- plugin: the sending plugin's id, whose audience is the user's setting and whose topic is its own.
function Notify._deliver(sender, n, plugin)
    local topic = plugin and ('plugin:' .. plugin) or n.topic or (sender == 'module' and 'general' or sender)
    local p, perr = plan(n, plugin, topic)
    if not p then
        log():error('[NOTIFY] no plan for %s: %s', sender, tostring(perr))
        return nil, perr
    end
    topic = p.topic or topic -- the routes' word on it (one they do not take is general)
    if p.muted then
        count(topic, 'muted')
        return nil, 'muted: ' .. topic .. ' is muted on the Powiadomienia page'
    end
    local ok, why = allow(sender, plugin ~= nil)
    if not ok then
        log():warn('[NOTIFY] %s', why)
        count(topic, 'limited')
        return nil, why
    end
    local t = now()
    seq.n = seq.n + 1
    local id = n.id or string.format('n%d-%d', math.floor(t), seq.n)
    local took, err = false, nil
    if p.push then
        local pok, e = Cloud._push(id, n, p.push)
        if pok then
            took, warned.push = true, nil
        else
            err = e
            pushFailed(e)
            count(topic, 'failed', 'push')
        end
    end
    local msg
    for _, s in ipairs(p.sends or {}) do
        local ch = channels[s.channel]
        if not ch then
            if not warned['missing:' .. tostring(s.channel)] then
                warned['missing:' .. tostring(s.channel)] = true
                log():warn('[NOTIFY] channel %s is not running (its plugin is stopped or removed)', tostring(s.channel))
            end
            count(topic, 'failed', tostring(s.channel))
        elseif not addressFits(ch, s.address) then
            log():warn('[NOTIFY] %s for %s: the address does not fit the channel, not sent', ch.id, tostring(s.person))
            count(topic, 'failed', ch.id)
        else
            msg = msg or message(id, n)
            local m, a, who = msg, s.address, tostring(s.person)
            TIMERS:setTimeout(0, function() attempt(ch, m, a, who, 1, topic) end, 'Notify.send')
            took = true
        end
    end
    if took then
        count(topic, 'sent')
        return id
    end
    if not p.push and #(p.sends or {}) == 0 then return nil, 'nobody gets notifications from ' .. sender end
    return nil, err or 'no channel took it'
end

-- ============================================
-- Modules: the chain
-- ============================================

local Builder = {}
Builder.__index = Builder

local function nonEmpty(s) return type(s) == 'string' and not s:match('^%s*$') end

--- A notification to build: :body(text), :priority("high"), :tag(t), :topic(name), :open(dashboardId), :actions{...}, :to(who), then :send().
-- @param title string The title
-- @return table The builder
-- @api public
function Notify.new(title)
    if not nonEmpty(title) then error('Notify.new: title is required', 2) end
    return setmetatable({ _n = { title = title } }, Builder)
end

--- The text under the title. @api public
function Builder:body(text)
    if text ~= nil and type(text) ~= 'string' then error('Notify: body is a string', 2) end
    self._n.body = text
    return self
end

--- "normal" (default) or "high": the person's channels for that priority; high sounds at once in the app. @api public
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

--- What it is about ("dom", "pranie"): on the Powiadomienia page each person can turn a topic off and a topic can be muted; high priority still comes. Without it: "general". @api public
function Builder:topic(name)
    if not nonEmpty(name) or #name > Notify.MAX_TOPIC or name:find('[%c:]') or name ~= name:match('^%s*(.-)%s*$') then
        error('Notify: topic is a name of at most ' .. Notify.MAX_TOPIC .. ' bytes, without ":" or spaces around', 2)
    end
    self._n.topic = name
    return self
end

--- The dashboard a tap opens (its id); other channels get it as a link. @api public
function Builder:open(dashboardId)
    if not nonEmpty(dashboardId) then error('Notify: open takes a dashboard id', 2) end
    local d = (tostring(dashboardId):gsub('^/d/', ''))
    self._n.open = '/d/' .. d
    return self
end

--- Up to 3 buttons in the app, as Cloud.notify's actions: { label, run = function(who) ... end, roles = { "admin" }, id }. @api public
function Builder:actions(list)
    self._n.actions = Cloud._checkActions(list, 'Notify', 3)
    return self
end

--- Who gets it: "all" (default), "admins" or a list of "cloud:<id>" (or numbers) and "contact:<id>". @api public
function Builder:to(who)
    if who == 'all' or who == 'admins' then
        self._n.to, self._n.users = who, nil
    elseif type(who) == 'table' then
        local out = {}
        for i, u in ipairs(who) do
            if type(u) == 'number' then
                out[i] = 'cloud:' .. string.format('%d', u)
            elseif type(u) == 'string' and (u:match('^cloud:%d+$') or u:match('^contact:[%w_-]+$')) then
                out[i] = u
            else
                error('Notify: to lists people as cloud:<id>, contact:<id> or numbers, got ' .. tostring(u), 2)
            end
        end
        self._n.to, self._n.users = 'users', out
    else
        error('Notify: to is "all", "admins" or a list of people', 2)
    end
    return self
end

--- Sends it. @return string|nil The id; nil and why when no channel took it @api public
function Builder:send()
    return Notify._deliver('module', self._n)
end

--- Notify.new(title):body(body):send(). @return string|nil The id; nil and why @api public
function Notify.send(title, body)
    if not nonEmpty(title) then error('Notify.send: title is required', 2) end
    if body ~= nil and type(body) ~= 'string' then error('Notify.send: body is a string', 2) end
    return Notify._deliver('module', { title = title, body = body })
end

-- ============================================
-- vclu's own senders and plugins
-- ============================================

--- A notification from vclu itself (sender "system:maxOn", "calendar:<id>", also its topic): n as _deliver takes it.
function Notify._system(sender, n)
    return Notify._deliver(sender, n)
end

--- A calendar reminder's title, body and tag (Calendar's default channel and Cloud.channel).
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

--- A plugin allowed "notify" (PluginSandbox:create), for the page's list of senders.
function Notify._sender(pluginId)
    senders[pluginId] = true
    registry()
end

--- A channel of a plugin (PluginSandbox's plugin:notifyChannel): spec { label, addressLabel, pattern, send }.
function Notify._register(pluginId, name, spec)
    local id = pluginId .. ':' .. name
    if channels[id] then return nil, 'channel ' .. name .. ' is already registered' end
    local own = 0
    for _, ch in pairs(channels) do if ch.plugin == pluginId then own = own + 1 end end
    if own >= Notify.MAX_CHANNELS then return nil, 'at most ' .. Notify.MAX_CHANNELS .. ' channels a plugin' end
    channels[id] = { id = id, plugin = pluginId, label = spec.label, addressLabel = spec.addressLabel,
        pattern = spec.pattern, send = spec.send }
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

--- Which addresses do not fit their channel's pattern (the page's save, called by Go): JSON
-- [{person, channel, address}] in, JSON [{person, channel}] out; a channel not running is not checked.
function Notify._badAddresses(json)
    local ok, list = pcall(JSON.decode, json)
    local out = {}
    if not ok or type(list) ~= 'table' then return JSON.encode(out) end
    for _, a in ipairs(list) do
        local ch = type(a) == 'table' and channels[a.channel]
        if ch and not addressFits(ch, a.address) then out[#out + 1] = { person = a.person, channel = a.channel } end
    end
    if #out == 0 then return '[]' end
    return JSON.encode(out)
end

registry()

return Notify
