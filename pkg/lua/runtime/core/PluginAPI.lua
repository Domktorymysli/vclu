--- Plugin API for vCLU.
-- API for creating and managing plugins in vCLU.
-- @module PluginAPI
-- @usage
--   local plugin = Plugin:new("weather", {
--       name = "Weather Plugin",
--       version = "1.0.0"
--   })
--   plugin:onInit(function(config)
--       -- initialization code
--   end)

-- Load PluginHelpers
local PluginHelpers = require("PluginHelpers")

--- Plugin class.
-- Base class for all vCLU plugins.
-- @table Plugin
Plugin = {}
Plugin.__index = Plugin
Plugin.instances = {}
Plugin.apiVersion = 2 -- the highest plugin API this runtime runs (PluginAPIMax in pkg/plugins)

--- Create a new plugin instance
-- @param id string Plugin identifier (short id). If __plugin_id is set by loader, it will be used as fullId.
-- @param metadata table Plugin metadata (name, version, description)
-- @return Plugin New plugin instance
-- @usage local myPlugin = Plugin:new("my-plugin", {name = "My Plugin", version = "1.0.0"})
function Plugin:new(id, metadata)
    local instance = setmetatable({}, Plugin)

    -- Use fullId from loader if available, otherwise use provided id
    local fullId = __plugin_id or id
    instance.id = fullId
    instance.shortId = id

    -- Parse namespace from fullId (@namespace/id)
    if fullId:sub(1, 1) == "@" then
        local slashPos = fullId:find("/")
        if slashPos then
            instance.namespace = fullId:sub(2, slashPos - 1)
            instance.shortId = fullId:sub(slashPos + 1)
        end
    end

    instance.name = metadata.name or id
    instance.version = metadata.version or "0.0.0"
    instance.description = metadata.description or ""
    instance.config = {}
    instance.timers = {}
    instance.subscriptions = {}
    instance._initCallback = nil
    instance._cleanupCallback = nil
    instance._exposedHandles = {}  -- Track exposed objects for cleanup

    -- Get sandbox reference if running in sandbox
    instance._sandbox = nil
    if PluginSandbox and PluginSandbox.sandboxes and PluginSandbox.sandboxes[fullId] then
        instance._sandbox = PluginSandbox.sandboxes[fullId]
    end

    -- Mark as plugin for inspect/type detection
    instance._isPlugin = true

    -- Store instance by fullId
    Plugin.instances[fullId] = instance

    -- Register in global _registry so _:get("@vclu/weather") works
    if _registry then
        _registry[fullId] = instance
    end

    Logger:info("[PLUGIN] Registered: " .. instance.name .. " v" .. instance.version .. " (" .. fullId .. ")")
    return instance
end

--- Set initialization callback
-- @param callback function Called when the plugin is loaded: callback(config, info), info =
--   { version, previousVersion }; previousVersion is set on the first start after an update,
--   until an init succeeds (a place to move old settings or KV data)
-- @return Plugin self for chaining
-- @usage plugin:onInit(function(config, info) if info.previousVersion then migrate(info.previousVersion) end end)
function Plugin:onInit(callback)
    self._initCallback = callback
    return self
end

--- Set cleanup callback (called when plugin is unloaded)
-- @param callback function Function called before plugin is unloaded
-- @return Plugin self for chaining
-- @usage plugin:onCleanup(function() print("Cleaning up...") end)
function Plugin:onCleanup(callback)
    self._cleanupCallback = callback
    return self
end

--- Initialize the plugin with config
-- @param config table Configuration values from user
-- @param info table { version, previousVersion } from the loader
function Plugin:init(config, info)
    self.config = config or {}
    if self._initCallback then
        self._initCallback(self.config, info or { version = self.version })
    end
end

--- Cleanup the plugin
function Plugin:cleanup()
    -- Cancel all timers
    for _, timerId in ipairs(self.timers) do
        if clearInterval then clearInterval(timerId) end
        if clearTimeout then clearTimeout(timerId) end
    end
    self.timers = {}

    -- Remove subscriptions
    for _, sub in ipairs(self.subscriptions) do
        -- Unsubscribe logic if available
    end
    self.subscriptions = {}

    -- Unexpose all exposed objects
    for _, handle in ipairs(self._exposedHandles) do
        if handle and handle.unexpose then
            handle:unexpose()
        end
    end
    self._exposedHandles = {}

    -- Alternative: use ExposedObjects batch cleanup
    if ExposedObjects and ExposedObjects.unexposeByPlugin then
        ExposedObjects:unexposeByPlugin(self.id)
    end

    if self._cleanupCallback then
        self._cleanupCallback()
    end

    -- Remove from global _registry
    if _registry and self.id then
        _registry[self.id] = nil
    end

    Logger:info("[PLUGIN] Unloaded: " .. self.name)
end

--- Get config value
-- @param key string Config key
-- @param default any Default value if key not found
-- @return any Config value or default
-- @usage local apiKey = plugin:getConfig("apiKey", "")
function Plugin:getConfig(key, default)
    if self.config[key] ~= nil then
        return self.config[key]
    end
    return default
end

--- Create a repeating timer for this plugin
-- Uses sandbox API if available for automatic resource tracking
-- @param intervalMs number Interval in milliseconds
-- @param callback function Function to call on each interval
-- @return number Timer ID
-- @usage local timerId = plugin:setInterval(60000, function() fetchData() end)
function Plugin:setInterval(intervalMs, callback)
    local timerId
    if self._sandbox and self._sandbox.api then
        -- Use sandbox API (automatic tracking + pcall protection)
        timerId = self._sandbox.api.setInterval(intervalMs, callback)
    else
        -- Fallback to global function
        timerId = setInterval(callback, intervalMs)
        table.insert(self.timers, timerId)
    end
    return timerId
end

--- Create a one-shot timer for this plugin
-- Uses sandbox API if available for automatic resource tracking
-- @param delayMs number Delay in milliseconds
-- @param callback function Function to call after delay
-- @return number Timer ID
-- @usage plugin:setTimeout(5000, function() print("5 seconds later") end)
function Plugin:setTimeout(delayMs, callback)
    local timerId
    if self._sandbox and self._sandbox.api then
        -- Use sandbox API (automatic tracking + pcall protection)
        timerId = self._sandbox.api.setTimeout(delayMs, callback)
    else
        -- Fallback to global function
        timerId = setTimeout(callback, delayMs)
        table.insert(self.timers, timerId)
    end
    return timerId
end

--- Clear a timer
-- @param timerId number Timer ID to clear
function Plugin:clearTimer(timerId)
    if self._sandbox and self._sandbox.api then
        self._sandbox.api.clearTimer(timerId)
    else
        if clearInterval then clearInterval(timerId) end
        if clearTimeout then clearTimeout(timerId) end
    end

    -- Remove from tracked timers (for non-sandbox case)
    for i, id in ipairs(self.timers) do
        if id == timerId then
            table.remove(self.timers, i)
            break
        end
    end
end

--- Register an event handler
-- Uses sandbox API if available for automatic resource tracking
-- @param eventName string Name of the event to listen for
-- @param callback function Handler function
-- @return Plugin self for chaining
-- @usage plugin:on("registry:changed", function(path, value) ... end)
function Plugin:on(eventName, callback)
    if self._sandbox and self._sandbox.api then
        -- Use sandbox API (automatic tracking + pcall protection)
        self._sandbox.api.on(eventName, callback)
    elseif EventBus then
        EventBus:on(eventName, callback)
        table.insert(self.subscriptions, {type = "event", name = eventName, callback = callback})
    end
    return self
end

--- Log a message with plugin prefix
-- @param level string Log level (info, warn, error, debug)
-- @param message string Message to log
function Plugin:log(level, message)
    -- in a sandbox through its logger, which masks the plugin's secrets
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.log(level, message)
    end
    -- Use shortId for cleaner log output
    local prefix = "[" .. (self.shortId or self.id):upper() .. "] "
    if level == "error" then
        Logger:error(prefix .. message)
    elseif level == "warn" then
        Logger:warn(prefix .. message)
    elseif level == "debug" then
        Logger:debug(prefix .. message)
    else
        Logger:info(prefix .. message)
    end
end

--- Create a data object for this plugin (stored locally, not in global _registry)
-- @param path string Object path (relative to plugin)
-- @param objectData table Object data
-- @return table The created object
-- @usage local sensor = plugin:createObject("temperature", {value = 0, unit = "C"})
function Plugin:createObject(path, objectData)
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.createObject(path, objectData)
    end
    -- Fallback: store in _dataObjects
    self._dataObjects = self._dataObjects or {}
    self._dataObjects[path] = objectData
    return objectData
end

--- Get a data object by path
-- @param path string Object path (relative to plugin, or full registry path)
-- @return table|nil The object or nil if not found
-- @usage local sensor = plugin:getObject("temperature")
function Plugin:getObject(path)
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.getObject(path)
    end
    -- Fallback: check local data objects
    if self._dataObjects and self._dataObjects[path] then
        return self._dataObjects[path]
    end
    return nil
end

--- Make an HTTP GET request (plugin API 1; API 2 uses plugin:httpRequest)
-- Uses sandbox API if available for pcall protection
-- @param url string URL to fetch
-- @param callback function Callback with (response, error)
-- @usage plugin:httpGet("https://api.example.com/data", function(resp, err)
--     if err then print("Error:", err) else print("Data:", resp) end
-- end)
function Plugin:httpGet(url, callback)
    if self._sandbox and self._sandbox.api then
        if not self._sandbox.api.httpGet then
            error("plugin:httpGet is plugin API 1: use plugin:httpRequest", 2)
        end
        self._sandbox.api.httpGet(url, callback)
        return
    end

    -- Fallback
    if HttpClient then
        HttpClient:new()
            :get(url)
            :onResponse(function(response)
                callback(response, nil)
            end)
            :onError(function(err)
                callback(nil, err)
            end)
            :send()
    else
        callback(nil, "HttpClient not available")
    end
end

--- Make an HTTP POST request (plugin API 1; API 2 uses plugin:httpRequest)
-- Uses sandbox API if available for pcall protection
-- @param url string URL to post to
-- @param data table Data to send (will be JSON encoded)
-- @param callback function Callback with (response, error)
function Plugin:httpPost(url, data, callback)
    if self._sandbox and self._sandbox.api then
        if not self._sandbox.api.httpPost then
            error("plugin:httpPost is plugin API 1: use plugin:httpRequest", 2)
        end
        self._sandbox.api.httpPost(url, data, callback)
        return
    end

    -- Fallback
    if HttpClient then
        HttpClient:new()
            :post(url, data)
            :onResponse(function(response)
                callback(response, nil)
            end)
            :onError(function(err)
                callback(nil, err)
            end)
            :send()
    else
        callback(nil, "HttpClient not available")
    end
end

--- Publish to MQTT
-- Uses sandbox API if available
-- @param topic string MQTT topic
-- @param payload string|table Payload (tables will be JSON encoded)
-- @param options table Optional publish options (retain, qos)
-- @usage plugin:mqttPublish("home/weather/temperature", {value = 22.5})
function Plugin:mqttPublish(topic, payload, options)
    options = options or {}

    if self._sandbox and self._sandbox.api then
        self._sandbox.api.mqttPublish(topic, payload, options.retain, options.qos)
        return
    end

    -- Fallback
    local payloadStr = payload
    if type(payload) == "table" then
        payloadStr = JSON:encode(payload)
    end

    if MQTT and MQTT.publish then
        MQTT:publish(topic, payloadStr, options.qos or 0, options.retain or false)
    end
end

--- Subscribe to MQTT topic
-- Uses sandbox API if available for automatic resource tracking. Several callbacks may share
-- a topic, each gets every message; the last one unsubscribed releases the subscription.
-- @param topic string MQTT topic pattern
-- @param callback function Handler function(topic, payload)
-- @return function Unsubscribes this callback (true if it was subscribed)
-- @usage local off = plugin:mqttSubscribe("home/+/set", function(topic, payload) ... end)
function Plugin:mqttSubscribe(topic, callback)
    if self._sandbox and self._sandbox.api then
        local off = self._sandbox.api.mqttSubscribe(topic, callback) -- no tail call: errors count the levels
        return off
    end

    -- Fallback
    if MQTT and MQTT.subscribe then
        MQTT:subscribe(topic, callback)
        table.insert(self.subscriptions, {type = "mqtt", topic = topic, callback = callback})
    end
    return function() return MQTT ~= nil and MQTT:unsubscribe(topic) end
end

--- Whether vclu's MQTT client is connected to the broker
-- @return boolean
-- @usage if not plugin:mqttConnected() then state.online = false end
function Plugin:mqttConnected()
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.mqttConnected()
    end
    return MQTT ~= nil and MQTT:isConnected() == true
end

--- Set the callback for changes of the MQTT connection (a later call replaces it). Called only
-- on a change, not for the state at registration: read that with plugin:mqttConnected().
-- @param callback function Called with true once the client is connected and has sent its
--   subscriptions again (the broker may still be confirming them), false when it loses the broker
-- @return Plugin self for chaining
-- @usage plugin:onMqttConnection(function(connected) state.online = connected end)
function Plugin:onMqttConnection(callback)
    if self._sandbox and self._sandbox.api then
        self._sandbox.api.onMqttConnection(callback)
    elseif MQTT then
        MQTT:_on("resubscribed", function() callback(true) end)
        MQTT:onDisconnect(function() callback(false) end)
    end
    return self
end

-- ============================================
-- Wizard: secrets, discover, module code
-- ============================================

--- A secret field of the plugin's form (a token, a password); nil when not set
-- @param name string The field name in form.json
-- @return string|nil
-- @usage local token = plugin:secret("apiToken")
function Plugin:secret(name)
    if not self._sandbox then error("secret is only for plugins", 2) end
    local secrets = self._sandbox.secrets or {}
    return secrets[name]
end

--- Finds devices for step 2 of the wizard: fn(config, done), then done(rows) or done(nil, err).
-- Rows have the fields of "devices" in form.json; the user picks which to keep.
-- @param fn function
-- @usage plugin:discover(function(cfg, done) done({ {id = "1", name = "Lamp"} }) end)
function Plugin:discover(fn)
    if type(fn) ~= "function" then error("discover(fn): fn is a function", 2) end
    self._discover = fn
    return self
end

--- Signs the user in from the wizard: fn(config, show, done). show{qr = text} or
-- show{code = "ABCD-1234", url = "https://..."} (with an optional hint) shows it in the panel;
-- done(secrets) saves them as the plugin's secrets, done(nil, err) shows err. Both return false
-- once the sign-in is over (cancelled, timed out): stop polling then.
-- @param fn function
-- @usage plugin:login(function(cfg, show, done) show({qr = "..."}) ... done({token = t}) end)
function Plugin:login(fn)
    if type(fn) ~= "function" then error("login(fn): fn is a function", 2) end
    self._login = fn
    return self
end

--- Lua for a module from the saved devices (step 3): fn(config, devices) returns the code.
-- The user sees a diff and confirms before vclu writes modules/plugins/<plugin>.lua.
-- @param fn function
function Plugin:moduleCode(fn)
    if type(fn) ~= "function" then error("moduleCode(fn): fn is a function", 2) end
    self._moduleCode = fn
    return self
end

local function sandboxAPI(self, name)
    if not (self._sandbox and self._sandbox.api) then
        error(name .. " is only for plugins", 3)
    end
    return self._sandbox.api
end

-- ============================================
-- Apps: the plugin's own dashboards and actions (no permission)
-- ============================================

--- A dashboard of the plugin's own: the builder of Dashboard.new (name, icon, auth, poll,
-- section, widgets, build). Its id is <shortId>_<id> ("-" as "_"), at /d/<that id>, with a suffix when
-- another plugin has it already (declared dashboards; the id then stays); auth is "session" unless set. Widgets reaching the house by name (area, floor, room, covers, calendar,
-- schedule, chart, bars) are not available, nor scene: :widget(name, id, label, options, opts) places
-- the plugin's own plugin:widget (by its name; no object options, no "user" actions, no opts.actions;
-- plugin:has("dashboard:widget")). Removed when the plugin stops.
-- In a module, Plugin.getPlugin(id):dashboard(id) is the same chain for who opens a dashboard
-- the plugin declares in plugin.json "dashboards": name, icon, auth ("session", "pin", "public",
-- "off": not served, not listed), pin, remote and roles, as on Dashboard.new; each call applies at
-- once (no :build()), a new chain replaces the last, a Lua reload clears it. The widgets stay the
-- plugin's; a plugin never sets this for itself or another plugin. The dashboard plugin.json
-- "panel" names is also the plugin's page under Integracje (/integrations/<plugin id>).
-- @param id string Lower-case letters, digits and _ (in a module: the id in plugin.json "dashboards")
-- @return table DashboardBuilder (in a module: the access chain)
-- @usage plugin:dashboard("lista"):name("Zakupy"):section("Lista", "cart"):button("clear", "Wyczyść", "trash", function() items = {} end):build()
-- @usage plugin:dashboard("dzis"):section("Dziś", "check2-square"):input("nowe", "Co trzeba zrobić?", "plus-lg", add):widget("lista", "lista", "Dziś", { rows = 6 }):build()
-- @usage Plugin.getPlugin("@vclu/zakupy"):dashboard("lista"):name("Zakupy"):auth("public"):remote({ pin = false }):roles("domownicy")
-- @api public
function Plugin:dashboard(id)
    return sandboxAPI(self, "dashboard").dashboard(id)
end

--- A named action agents and voice assistants call (HTTP POST /api/plugins/:id/actions/:name,
-- MCP vclu_app_action). On API 2 the action is declared in plugin.json "actions" (description,
-- params, confirm) and the code only binds it: plugin:action(name, fn). fn(params) gets the
-- checked params and returns the result (text, number, true/false or a plain table) or nil, err.
-- @param name string An action declared in plugin.json
-- @param spec table|function On API 2 the function; on API 1 {description, params}, then fn
-- @param fn function fn(params) -> result | nil, err (API 1)
-- @usage plugin:action("add", function(p) return add(p.item) end)
function Plugin:action(name, spec, fn)
    sandboxAPI(self, "action").action(name, spec, fn)
    return self
end

--- A dashboard widget the user places on a dashboard of theirs: section:widget("<shortId>.<name>",
-- id, label, options, opts). The core checks the options at the user's line; draw(s, o, given)
-- builds the scene once per definition (Draw's builder, docs/scene-contract.md), values(o) gives its
-- variables on every poll, actions[name](o, value) runs on a tap or a drag after the dashboard's
-- checks, and strings translates the scene's Polish strings. In o a "value" option is its value of
-- the moment (nil before a home object's first report: given.name is true for every option the user
-- gave, so draw keeps the part it needs) and an "object" option a home object read-only: the
-- plugin changes only its own objects; an action marked "user" is one the user maps in opts.actions
-- to act on the house. The plugin places it on its own dashboard too: plugin:dashboard(id) ... :widget(name, ...).
-- Removed when the plugin stops.
-- @param name string Lower-case letters, digits and _; the type is "<shortId>.<name>"
-- @param spec table { options = { name = { type = "number"|"numbers"|"string"|"color"|"bool"|"list"|"value"|"object", required, default, count } }, draw = function(s, o, given), values = function(o), actions = { name = function(o, value) | "user" }, strings = { en = { ["Polish"] = "English" } } }
-- @return string The type's full name, "<plugin id>.<name>"
-- @usage plugin:widget("aquarium", { options = { temp = { type = "value" } }, draw = function(s, o) s:size(400, 240); s:text{ x = 200, y = 120, text = Draw.bind("temp", { format = "%.1f °C" }) } end, values = function(o) return { temp = o.temp } end })
-- @api public
function Plugin:widget(name, spec)
    return sandboxAPI(self, "widget").widget(name, spec)
end

-- ============================================
-- Notifications: notify and notifyChannel permissions
-- ============================================

--- A notification (permission notify). Its sender is the plugin ("plugin:<id>"): where it goes is
-- the user's route for it on the Powiadomienia page, a push to the admins by default; the plugin
-- names no channel or person. The user may mute it. Limited to 2 a minute and 10 an hour.
-- plugin.json declares "requires": {"vclu": ">=1.17.0"}: an older vclu refuses the permission.
-- @param opts table { title, body, priority = "normal"|"high", tag (a newer one with it replaces
--   the older in the app), open (a dashboard of plugin.json "dashboards") }
-- @return string|nil The notification's id; nil and why when no channel took it
-- @usage plugin:notify({ title = "Zmywarka", body = "Skończyła", tag = "dishwasher" })
-- @api public
function Plugin:notify(opts)
    return sandboxAPI(self, "notify").notify(opts)
end

--- A channel notifications can go through (permission notifyChannel), id "<plugin id>:<name>":
-- the user routes senders to it on the Powiadomienia page. Where it delivers (a chat id, an
-- address) is the plugin's own config: one recipient more is one channel more. send(msg) gets only
-- what is routed to it, msg = { id, title, body, priority, tag, link, from } (link: the dashboard's
-- path, "/d/<id>", or nil, also for a LAN-only one; from: the sender's id), and returns true when delivered, or false and
-- why; an error or anything but true (nil too) is tried once more. At most 4 channels a plugin. plugin.json declares
-- "requires": {"vclu": ">=1.17.0"}: an older vclu refuses the permission.
-- @param name string Lower-case letters, digits and _
-- @param spec table { label = "Telegram: rodzina", send = function(msg) end }
-- @return string The channel's id
-- @usage plugin:notifyChannel("rodzina", { label = "Telegram: rodzina", send = function(msg) local ok, err = sendMessage(config.chat, msg.title .. "\n" .. (msg.body or "")); return ok == true, err end })
-- @api public
function Plugin:notifyChannel(name, spec)
    return sandboxAPI(self, "notifyChannel").notifyChannel(name, spec)
end

-- ============================================
-- udp, tcp, clu, tftp, serial: only in a plugin's sandbox, with the permission
-- ============================================

--- A UDP socket for devices on the local network (permission udp); not to the CLU's ports
-- @param opts table|nil {port = 0}: 0 for any free port, hearing only answers; a port of
--   plugin.json's permissions.udp.listen hears any device on the local network
-- @return table|nil socket:send(ip, port, bytes) to a port in plugin.json's permissions.udp.ports,
--   socket:broadcast(port, bytes) to one in udp.broadcast, socket:onReceive(function(bytes, ip, port) end),
--   socket:close(); nil, err if not bound
-- @usage local s = plugin:udpSocket() s:onReceive(function(b, ip) end) s:broadcast(7000, '{"t":"scan"}')
function Plugin:udpSocket(opts)
    return sandboxAPI(self, "udpSocket").udpSocket(opts)
end

--- vclu's own IPv4 networks in the house (permission lan): private addresses on interfaces that
-- are up, without loopback and container bridges
-- @return table { {address = "192.168.1.10", prefix = 24}, ... }, empty when there is none
-- @usage for _, n in ipairs(plugin:lanSubnets()) do plugin:log("info", n.address .. "/" .. n.prefix) end
function Plugin:lanSubnets()
    return sandboxAPI(self, "lanSubnets").lanSubnets()
end

--- A TCP connection to a device on the local network (permission tcp), to a port in
-- plugin.json's permissions.tcp.ports
-- @param opts table {host = "192.168.1.20", port = 23, timeout = 5}: an IPv4 address, seconds 1-30
-- @return table|nil conn:send(bytes) after onConnect, conn:onConnect(function() end),
--   conn:onReceive(function(bytes) end), conn:onClose(function(reason) end) when the device or
--   the network ends it, conn:isOpen(), conn:close(); nil, err if refused
-- @usage local c = plugin:tcpConnect({host = "192.168.1.20", port = 23}) c:onConnect(function() c:send("hi\r\n") end)
function Plugin:tcpConnect(opts)
    return sandboxAPI(self, "tcpConnect").tcpConnect(opts)
end

--- A WebSocket client (ws:// or wss://) to where the plugin's HTTP may go: internet hosts on
-- the permissions.internet list, local ones with lan on its ports; a service on this machine
-- (127.0.0.1, its LAN address) only on a port in lan.ports, never vclu's own; no permission of its own
-- @param url string "wss://example.com/events"
-- @param opts table|nil {headers = {Authorization = "..."}, protocols = {"json"}, timeout = 10}
-- @return table|nil ws:send(data, {binary = true}?) after onOpen, ws:onOpen(function(protocol) end),
--   ws:onMessage(function(data, binary) end), ws:onClose(function(code, reason) end),
--   ws:isOpen(), ws:close(code?, reason?); nil, err if refused
-- @usage local ws = plugin:websocket("wss://example.com/events") ws:onMessage(function(m) end)
function Plugin:websocket(url, opts)
    return sandboxAPI(self, "websocket").websocket(url, opts)
end

--- An MQTT client of a broker on the internet (mqtts://, ssl://), on the permissions.internet
-- list; TLS only, never a local address; no permission of its own. It does not reconnect:
-- after onClose the plugin opens a new one
-- @param url string "mqtts://m1.tuyaeu.com:8883"
-- @param opts table|nil {clientId = "...", username = "...", password = "...", keepAlive = 60, timeout = 10}
-- @return table|nil client:subscribe(filter, qos?) (also before onConnect, sent again on each
--   connect), client:unsubscribe(filter), client:publish(topic, payload, qos?, retain?) after
--   onConnect, client:onConnect(function() end), client:onMessage(function(topic, payload) end),
--   client:onClose(function(reason) end), client:isOpen(), client:close(); nil, err if refused
-- @usage local mq = plugin:mqttClient("mqtts://m1.tuyaeu.com:8883", {clientId = id, username = u, password = p})
function Plugin:mqttClient(url, opts)
    return sandboxAPI(self, "mqttClient").mqttClient(url, opts)
end

--- A UDP socket of the plugin's own (permission clu)
-- @param opts table|nil {port = 0}: 0 for any free port
-- @return table|nil socket:send(ip, port, bytes), socket:broadcast(port, bytes),
--   socket:onReceive(function(bytes, ip, port) end), socket:close(); nil, err if not bound
-- @usage local s = plugin:grentonSocket() s:onReceive(function(b, ip) end) s:broadcast(1234, frame)
function Plugin:grentonSocket(opts)
    return sandboxAPI(self, "grentonSocket").grentonSocket(opts)
end

--- The CLU cipher, AES-CBC (permission clu)
-- @param key string 16 bytes raw or base64, as in the CLU's configuration
-- @param iv string 16 bytes raw or base64
-- @return table cipher:encrypt(bytes), cipher:decrypt(bytes): bytes or nil, err
function Plugin:grentonCipher(key, iv)
    return sandboxAPI(self, "grentonCipher").grentonCipher(key, iv)
end

--- A TFTP client (permission tftp)
-- @param ip string the device
-- @param opts table|nil {port = 69}
-- @return table client:get(name, function(bytes, err) end), client:put(name, bytes, function(ok, err) end)
function Plugin:tftp(ip, opts)
    return sandboxAPI(self, "tftp").tftp(ip, opts)
end

--- A serial port the user assigned to the plugin (permission serial)
-- @param path string e.g. "/dev/ttyUSB0"
-- @param opts table|nil {baud = 9600, data = 8, parity = "none"|"even"|"odd", stop = 1}
-- @return table|nil port:write(bytes), port:onData(function(bytes, err) end), port:close();
--   nil, err if it cannot be opened. onData gets (nil, err) once when the port fails.
function Plugin:serialOpen(path, opts)
    return sandboxAPI(self, "serialOpen").serialOpen(path, opts)
end

-- ============================================
-- NEW API: HTTP, URL, Auth helpers
-- ============================================

--- Make an HTTP request with full options (NEW API)
-- @param opts table Request options (see PluginHelpers.httpRequest)
-- @param callback function Callback(response, err); response.cookies has every cookie it set, by name
function Plugin:httpRequest(opts, callback)
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.httpRequest(opts, callback)
    end
    PluginHelpers.httpRequest(self.id, opts, callback)
end

--- What this vclu offers a plugin: a method ("websocket"), a permission it knows
-- ("permission:udp", "permission:lan.ports"), a form field type ("form:host") or a dashboard
-- feature ("widget:bars", "dashboard:widget": its own widgets on its own dashboard); never errors
-- @param name string
-- @return boolean
function Plugin:has(name)
    if self._sandbox and self._sandbox.api and self._sandbox.api.has then
        return self._sandbox.api.has(name)
    end
    return PluginHelpers.has(name)
end

--- Build URL with sorted query parameters
-- @param base string Base URL
-- @param params table Query parameters
-- @return string Full URL
function Plugin:url(base, params)
    return PluginHelpers.buildUrl(base, params)
end

--- Build Basic Auth header value
-- @param username string
-- @param password string
-- @return string "Basic xxx"
function Plugin:basicAuth(username, password)
    return PluginHelpers.basicAuth(username, password)
end

--- Build Bearer Auth header value
-- @param token string
-- @return string "Bearer xxx"
function Plugin:bearerAuth(token)
    return PluginHelpers.bearerAuth(token)
end

--- Safely decode JSON
-- @param str string JSON string
-- @return any|nil Decoded value
-- @return string|nil Error message
function Plugin:decodeJson(str)
    return PluginHelpers.decodeJson(str)
end

--- Safely encode JSON
-- @param data any Data to encode
-- @return string|nil JSON string
-- @return string|nil Error message
function Plugin:encodeJson(data)
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.encodeJson(data)
    end
    return PluginHelpers.encodeJson(data)
end

-- ============================================
-- NEW API: Coercion helpers
-- ============================================

--- Coerce value to number
-- @param val any Value to coerce
-- @param default number Default if coercion fails
-- @return number
function Plugin:coerceNumber(val, default)
    return PluginHelpers.coerceNumber(val, default)
end

--- Coerce value to string
-- @param val any Value to coerce
-- @param default string Default if coercion fails
-- @return string
function Plugin:coerceString(val, default)
    return PluginHelpers.coerceString(val, default)
end

--- Coerce value to boolean
-- @param val any Value to coerce
-- @param default boolean Default if coercion fails
-- @return boolean
function Plugin:coerceBool(val, default)
    return PluginHelpers.coerceBool(val, default)
end

-- ============================================
-- NEW API: Poller
-- ============================================

--- Create a poller for periodic data fetching
-- @param name string Poller name
-- @param opts table Poller options
-- @return table Poller object
function Plugin:poller(name, opts)
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.createPoller(name, opts)
    end
    return PluginHelpers.createPoller(self.id, name, opts)
end

-- ============================================
-- NEW API: Registry with validation
-- ============================================

--- Update a data object (shallow merge, fails if not exists)
-- @param path string Object path
-- @param patch table Fields to update
-- @return boolean Success
-- @return string|nil Error message
function Plugin:updateObject(path, patch)
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.updateObject(path, patch)
    end
    -- Fallback: local data objects
    self._dataObjects = self._dataObjects or {}
    local obj = self._dataObjects[path]
    if not obj then
        local err = "updateObject: object '" .. path .. "' does not exist. Use createObject() first."
        Logger:error("[" .. (self.shortId or self.id):upper() .. "] " .. err)
        return false, err
    end
    for k, v in pairs(patch) do obj[k] = v end
    obj._lastUpdate = os.time()
    return true, nil
end

--- Upsert a data object (create or update)
-- @param path string Object path
-- @param data table Object data
-- @return table The object
function Plugin:upsertObject(path, data)
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.upsertObject(path, data)
    end
    -- Fallback: local data objects
    self._dataObjects = self._dataObjects or {}
    local obj = self._dataObjects[path]
    if obj then
        for k, v in pairs(data) do obj[k] = v end
        obj._lastUpdate = os.time()
    else
        data._lastUpdate = os.time()
        data._created = os.time()
        self._dataObjects[path] = data
        obj = data
    end
    return obj
end

-- ============================================
-- NEW API: Events with throttling
-- ============================================

--- Emit event with optional throttling and coalescing
-- @param eventName string Event name (format: "namespace:action")
-- @param data table Event data
-- @param opts table Options {throttle, key, coalesce, leading, trailing}
-- @return boolean|string true=emitted, false=dropped, "pending"=queued
function Plugin:emit(eventName, data, opts)
    if opts and (opts.throttle or opts.coalesce or opts.leading ~= nil or opts.trailing) then
        if self._sandbox and self._sandbox.api then
            self._sandbox.api.checkEvent(eventName)
        end
        -- Use throttled emit
        local emitFn = function(event, payload)
            if self._sandbox and self._sandbox.api then
                self._sandbox.api.emit(event, payload)
            elseif EventBus then
                EventBus:emit(event, payload)
            end
        end
        return PluginHelpers.emitThrottled(self.id, emitFn, eventName, data, opts)
    else
        -- Direct emit (original behavior)
        if self._sandbox and self._sandbox.api then
            self._sandbox.api.emit(eventName, data)
        elseif EventBus then
            EventBus:emit(eventName, data)
        end
        return true
    end
end

-- ============================================
-- NEW API: Logging with redaction
-- ============================================

--- Log with optional secret redaction
-- @param level string Log level
-- @param msg string Message
-- @param fields table Optional fields (logged as key=value)
-- @param redact boolean Redact secrets (default true)
function Plugin:logSafe(level, msg, fields, redact)
    if self._sandbox and self._sandbox.api then
        return self._sandbox.api.logSafe(level, msg, fields, redact)
    end
    PluginHelpers.logSafe(Logger, self.shortId or self.id, level, msg, fields, redact)
end

-- ============================================
-- NEW API: Expose Objects (MQTT/HomeKit)
-- ============================================

--- Expose an object to MQTT and HomeKit
-- Creates a unified exposure that works with both MQTT discovery
-- and HomeKit accessories without requiring the plugin to know
-- about these integrations.
-- @param obj table Object to expose (must implement get(0) at minimum)
-- @param objType string Type: switch, light, dimmer, sensor, motion, occupancy, temperature, humidity, cover, scene, number,
--   power, energy, voltage, current (read-only meter readings), button, click (presses: an object firing
--   OnClick, OnDoubleClick, OnLongPress)
-- @param options table Optional settings: name, path, id, readonly, hidden, mqtt, homekit, group
-- @return ExposedHandle Handle for managing the exposed object; on API 2 its :remote, :roles, :pin and
--   :confirm are the user's module's (Plugin.getPlugin(id):getExposed()), not the plugin's
-- @usage
--   local handle = plugin:expose(mySwitch, "switch", { name = "Living Room Light" })
--   handle:unexpose()  -- to remove later
function Plugin:expose(obj, objType, options)
    if not ExposedObjects then
        self:log("error", "ExposedObjects not available")
        return nil
    end

    options = options or {}

    -- Set plugin context for path generation
    ExposedObjects:setPluginContext(self.id)

    -- If no name provided, generate from path or plugin name
    if not options.name then
        options.name = (options.id or objType) .. " (" .. self.shortId .. ")"
    end

    -- Expose the object
    local handle = ExposedObjects:expose(obj, objType, options)

    -- Clear plugin context
    ExposedObjects:setPluginContext(nil)

    -- Track handle for cleanup
    if handle and handle:isExposed() then
        table.insert(self._exposedHandles, handle)
    end

    return handle
end

--- Unexpose an object by handle or path
-- @param handleOrPath ExposedHandle|string Handle returned by expose() or path string
-- @return boolean Success
function Plugin:unexpose(handleOrPath)
    if not ExposedObjects then
        return false
    end

    local handle
    if type(handleOrPath) == "string" then
        handle = ExposedObjects:get(handleOrPath)
    else
        handle = handleOrPath
    end

    if handle and handle.unexpose then
        handle:unexpose()

        -- Remove from tracked handles
        for i, h in ipairs(self._exposedHandles) do
            if h == handle then
                table.remove(self._exposedHandles, i)
                break
            end
        end

        return true
    end

    return false
end

--- Get list of exposed objects from this plugin
-- @return table Array of ExposedHandle
function Plugin:getExposed()
    local result = {}
    for _, handle in ipairs(self._exposedHandles) do
        if handle and handle:isExposed() then
            table.insert(result, handle)
        end
    end
    return result
end

-- ============================================
-- Sensor & Control Factory
-- ============================================

-- Internal storage for sensors/controls
Plugin._sensors = nil
Plugin._controls = nil

--- Create a read-only sensor object
-- @param id string Unique identifier for this sensor
-- @param getter function Function that returns current value
-- @return table Sensor object with get() interface
-- @usage
--   plugin:sensor("temperature", function() return state.temp end)
--   -- Later in user.lua:
--   expose(plugin:get("temperature"), "temperature", { name = "Temp" })
--- Emit OnChange(value, old) when the getter's value changed since last call.
-- Plugins call sensor:_notify() after updating their state.
local function notifyChange(self)
    local ok, value = pcall(self._getter)
    if not ok or value == self._notified then return end
    local old = self._notified
    self._notified = value
    self:emit("OnChange", value, old)
end

-- onChange returns an unsubscribe function, which unexpose() calls.
local function onChangeUnsubscribe(self, callback)
    self:on("OnChange", callback)
    return function()
        local handlers = self._eventHandlers["OnChange"] or {}
        for i, cb in ipairs(handlers) do
            if cb == callback then table.remove(handlers, i) return end
        end
    end
end

function Plugin:sensor(id, getter)
    if not self._sensors then self._sensors = {} end

    local sensor = {
        _type = "sensor",
        _id = self.id .. ":" .. id,
        _name = id,
        _getter = getter,
        _eventHandlers = {},

        get = function(self, feature)
            return self._getter()
        end,

        on = function(self, event, callback)
            if not self._eventHandlers[event] then
                self._eventHandlers[event] = {}
            end
            table.insert(self._eventHandlers[event], callback)
            return self
        end,

        emit = function(self, event, ...)
            local handlers = self._eventHandlers[event]
            if handlers then
                for _, cb in ipairs(handlers) do
                    pcall(cb, ...)
                end
            end
        end,

        onChange = onChangeUnsubscribe,

        _notify = notifyChange,
    }

    self._sensors[id] = sensor
    -- a link from the wizard waiting for it
    if PluginBindings and self._isPlugin then PluginBindings:objectAdded(self.id, id) end
    return sensor
end

--- Create a read-write control object
-- @param id string Unique identifier for this control
-- @param getter function Function that returns current value
-- @param setter function Function that sets value
-- @return table Control object with get()/set() interface
-- @usage
--   plugin:control("fanSpeed",
--       function() return state.fanSpeed end,
--       function(v) setFanSpeed(v) end
--   )
--   -- Later in user.lua:
--   expose(plugin:get("fanSpeed"), "number", { name = "Fan", min = 0, max = 4 })
function Plugin:control(id, getter, setter)
    if not self._controls then self._controls = {} end

    local control = {
        _type = "control",
        _id = self.id .. ":" .. id,
        _name = id,
        _getter = getter,
        _setter = setter,
        _eventHandlers = {},

        get = function(self, feature)
            return self._getter()
        end,

        set = function(self, feature, value)
            -- Support both set(value) and set(feature, value)
            -- If value is nil and feature is not a number, treat feature as the value
            if value == nil then
                value = feature
            end
            self._setter(value)
        end,

        on = function(self, event, callback)
            if not self._eventHandlers[event] then
                self._eventHandlers[event] = {}
            end
            table.insert(self._eventHandlers[event], callback)
            return self
        end,

        emit = function(self, event, ...)
            local handlers = self._eventHandlers[event]
            if handlers then
                for _, cb in ipairs(handlers) do
                    pcall(cb, ...)
                end
            end
        end,

        onChange = onChangeUnsubscribe,

        _notify = notifyChange,
    }

    self._controls[id] = control
    -- a link from the wizard waiting for it
    if PluginBindings and self._isPlugin then PluginBindings:objectAdded(self.id, id) end
    return control
end

--- Get a sensor or control by id
-- @param id string Sensor/control identifier
-- @return table Sensor or control object, or nil if not found
function Plugin:get(id)
    -- Plugin.get("@vclu/x") with a dot lands here with a string as self,
    -- because the class table doubles as the instance method table. Indexing a
    -- string yields nil rather than raising, so the mistake used to surface
    -- much later as a call on a nil plugin.
    if type(self) ~= "table" then
        error("Plugin.get is an instance method that returns a sensor. "
            .. "To fetch a plugin instance use Plugin.getPlugin(\""
            .. tostring(self) .. "\") instead.", 2)
    end
    if self._sensors and self._sensors[id] then
        return self._sensors[id]
    end
    if self._controls and self._controls[id] then
        return self._controls[id]
    end
    return nil
end

--- List all sensors and controls
-- @return table { sensors = {...}, controls = {...} }
function Plugin:listSensorsAndControls()
    local sensors = {}
    local controls = {}

    if self._sensors then
        for id, _ in pairs(self._sensors) do
            table.insert(sensors, id)
        end
    end
    if self._controls then
        for id, _ in pairs(self._controls) do
            table.insert(controls, id)
        end
    end

    return { sensors = sensors, controls = controls }
end

--- Get plugin statistics for monitoring
-- @return table Statistics including timers, sensors, controls, memory
-- @usage local stats = plugin:stats()
function Plugin:stats()
    -- Count timers (check both direct and sandbox)
    local timerCount = 0
    if self._sandbox and self._sandbox.timers then
        for _ in pairs(self._sandbox.timers) do
            timerCount = timerCount + 1
        end
    elseif self.timers then
        timerCount = #self.timers
    end

    -- Count subscriptions (check both direct and sandbox)
    local subCount = 0
    if self._sandbox then
        if self._sandbox.eventSubscriptions then
            subCount = subCount + #self._sandbox.eventSubscriptions
        end
        if self._sandbox.mqttSubscriptions then
            subCount = subCount + #self._sandbox.mqttSubscriptions
        end
    elseif self.subscriptions then
        subCount = #self.subscriptions
    end

    local stats = {
        id = self.id,
        name = self.name,
        version = self.version,
        timers = timerCount,
        sensors = 0,
        controls = 0,
        subscriptions = subCount,
        exposed = self._exposedHandles and #self._exposedHandles or 0,
    }

    -- Count sensors
    if self._sensors then
        for _ in pairs(self._sensors) do
            stats.sensors = stats.sensors + 1
        end
    end

    -- Count controls
    if self._controls then
        for _ in pairs(self._controls) do
            stats.controls = stats.controls + 1
        end
    end

    return stats
end

-- ============================================
-- NEW API: Key-Value Persistence
-- ============================================

--- Get a value from persistent storage
-- @param key string Key to retrieve
-- @param default any Default value if key not found or expired
-- @return any Value or default
-- @usage local cursor = plugin:kvGet("cursor", 0)
function Plugin:kvGet(key, default)
    if not __go_kv_get then
        self:log("warn", "KV store not available")
        return default
    end

    local value, exists = __go_kv_get(self.id, key)
    if not exists then
        return default
    end
    return value
end

--- Set a value in persistent storage
-- @param key string Key to store
-- @param value any Value to store (string, number, boolean, or table)
-- @param opts table Optional settings {secure=bool, ttl=seconds}
-- @return boolean Success
-- @return string|nil Error message
-- @usage plugin:kvSet("token", "abc123", {secure=true, ttl=3600})
function Plugin:kvSet(key, value, opts)
    if not __go_kv_set then
        self:log("warn", "KV store not available")
        return false, "KV store not available"
    end

    opts = opts or {}
    local secure = opts.secure or false
    local ttl = opts.ttl or 0

    local err = __go_kv_set(self.id, key, value, secure, ttl)
    if err then
        return false, err
    end
    return true, nil
end

--- Delete a key from persistent storage
-- @param key string Key to delete
-- @return boolean Success
-- @return string|nil Error message
-- @usage plugin:kvDelete("cache")
function Plugin:kvDelete(key)
    if not __go_kv_delete then
        self:log("warn", "KV store not available")
        return false, "KV store not available"
    end

    local err = __go_kv_delete(self.id, key)
    if err then
        return false, err
    end
    return true, nil
end

--- Check if a key exists (and is not expired)
-- @param key string Key to check
-- @return boolean Exists
-- @usage if plugin:kvHas("token") then ... end
function Plugin:kvHas(key)
    if not __go_kv_has then
        return false
    end
    return __go_kv_has(self.id, key)
end

--- List keys in persistent storage
-- @param prefix string Optional prefix to filter keys
-- @return table List of keys
-- @usage local keys = plugin:kvList("cache:")
function Plugin:kvList(prefix)
    if not __go_kv_list then
        return {}
    end
    return __go_kv_list(self.id, prefix or "")
end

--- Get all values from persistent storage
-- Secure values are replaced with "[SECURE]" placeholder
-- @return table Key-value pairs
-- @usage local store = plugin:kvGetAll()
function Plugin:kvGetAll()
    if not __go_kv_get_all then
        return {}
    end
    return __go_kv_get_all(self.id)
end

-- Initialize plugin from config (called by Go loader)
-- pluginId is the fullId (e.g., "@vclu/weather")
function Plugin.initFromConfig(pluginId, config, info)
    local instance = Plugin.instances[pluginId]
    if instance and instance._sandbox and PluginSandbox then
        -- the loader logs and shows the error: without the plugin's secrets
        local ok, err = pcall(instance.init, instance, config, info)
        if not ok then error(PluginSandbox:mask(pluginId, tostring(err)), 0) end
    elseif instance then
        instance:init(config, info)
    else
        Logger:warn("[PLUGIN] Cannot init unknown plugin: " .. pluginId)
    end
end

-- The instance by fullId or shortId, as the core holds it
function Plugin._lookup(pluginId)
    -- Try fullId first
    if Plugin.instances[pluginId] then
        return Plugin.instances[pluginId]
    end
    -- By shortId: the official one, else the only one; two others are ambiguous
    local found
    for id, instance in pairs(Plugin.instances) do
        if instance.shortId == pluginId then
            if instance.namespace == "vclu" then return instance end
            if found then return nil end
            found = instance
        end
    end
    return found
end

-- Get a plugin by fullId or shortId. On plugin API 2 a module gets its facade: the plugin's
-- methods and the core's get, on, getExposed, dashboard (who opens it); values cross as copies,
-- objects with functions as handles (PluginSandbox.moduleFacade).
-- Note: Use Plugin.getPlugin() instead of Plugin.get() to avoid conflict with instance method
function Plugin.getPlugin(pluginId)
    local instance = Plugin._lookup(pluginId)
    if instance and PluginSandbox and PluginSandbox.moduleView then return PluginSandbox.moduleView(instance) end
    return instance
end

-- List all registered plugins
function Plugin.list()
    local result = {}
    for id, instance in pairs(Plugin.instances) do
        table.insert(result, {
            id = id,  -- fullId
            shortId = instance.shortId,
            namespace = instance.namespace,
            name = instance.name,
            version = instance.version,
            description = instance.description
        })
    end
    return result
end

-- Get stats for all plugins (for monitoring/debugging)
function Plugin.allStats()
    local result = {
        plugins = {},
        totals = {
            count = 0,
            timers = 0,
            sensors = 0,
            controls = 0,
            subscriptions = 0,
            exposed = 0,
        },
        lua = {
            memoryKB = (collectgarbage and collectgarbage("count")) or 0,
        }
    }

    for id, instance in pairs(Plugin.instances) do
        local stats = instance:stats()
        result.plugins[id] = stats
        result.totals.count = result.totals.count + 1
        result.totals.timers = result.totals.timers + stats.timers
        result.totals.sensors = result.totals.sensors + stats.sensors
        result.totals.controls = result.totals.controls + stats.controls
        result.totals.subscriptions = result.totals.subscriptions + stats.subscriptions
        result.totals.exposed = result.totals.exposed + stats.exposed
    end

    return result
end

Logger:info("[CORE] PluginAPI loaded")
return Plugin
