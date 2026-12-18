---
--- ZWave - Z-Wave networks driven by the Go controller (pkg/zwave).
--- A module declares the network; Go keeps the connection, the node table and the S2 keys.
--- Commands are queued in Go; reports, inclusion progress and call results come back as
--- events drained by pollEvents() every 100 ms. See dev/decisions/0005-zwave-lua-api.md.
--
-- Usage:
--   local zw = ZWave.new("dom"):serial("/dev/ttyACM0"):region("eu_lr")
--   expose(zw:node(5):dimmer(), "light")
--   zw:onDsk(function(req) req:pin("12345") end)
--   zw:include()
-- @module ZWave
---

local ZWave = {}
ZWave._nets = {}

local SOURCE = { origin = "physical", actor = "device:zwave" }
local REGIONS = { eu = true, eu_lr = true, us = true, us_lr = true, anz = true, hk = true,
    india = true, israel = true, russia = true, china = true, japan = true, korea = true }

local Net = {}
Net.__index = Net
local Node = {}
Node.__index = Node
local Endpoint = {}
Endpoint.__index = Endpoint
local Inclusion = {}
Inclusion.__index = Inclusion
local DskRequest = {}
DskRequest.__index = DskRequest

-- the prefix differs per Lua state: Go keeps results across reloads, a new state must not take them
local seq = { n = 0, prefix = string.format("zw%x%04x-", os.time(), math.random(0, 65535)) }
local function nextId()
    seq.n = seq.n + 1
    return seq.prefix .. seq.n
end

local function decode(s)
    if not s or s == "" then return nil end
    return JSON:decode(s)
end

local function bridge()
    return type(__go_zwave_call) == "function"
end

-- Queues an operation in Go; cb(value, err) runs when its result event arrives.
local function call(net, op, args, cb)
    if not bridge() then
        if cb then cb(nil, "zwave: controller not available") end
        return false, "zwave: controller not available"
    end
    local req = nextId()
    if cb then net._pending[req] = cb end
    local ok, err = __go_zwave_call(net.name, op, JSON:encode(args or {}), req)
    if not ok then
        net._pending[req] = nil
        if cb then cb(nil, err) end
        Logger:warn("[zwave] %s %s failed: %s", net.name, op, tostring(err))
    end
    return ok, err
end

local function defer(fn)
    EventBus:getShared():setTimeout(fn, 0)
end

-- ==========================================================================
-- Objects: subclasses of the virtual objects, so expose/HomeKit/HA/history work unchanged
-- ==========================================================================

local function command(obj, value)
    call(obj._zw.net, "command", { node = obj._zw.node, ep = obj._zw.ep, fn = obj._zw.fn, value = value })
end

ZWaveSwitch = setmetatable({}, {__index = VirtualSwitch})
ZWaveSwitch.__index = ZWaveSwitch

--- Switches on: the command goes to the device, the state follows optimistically.
function ZWaveSwitch:switchOn() command(self, 1); self:updateState(1) end

--- Switches off.
function ZWaveSwitch:switchOff() command(self, 0); self:updateState(0) end

--- Sets 0/1.
function ZWaveSwitch:setValue(v)
    if v == 1 or v == true then self:switchOn() else self:switchOff() end
end

--- Toggles.
function ZWaveSwitch:toggle()
    if self._state == 1 then self:switchOff() else self:switchOn() end
end

ZWaveDimmer = setmetatable({}, {__index = VirtualDimmer})
ZWaveDimmer.__index = ZWaveDimmer

--- Sets the brightness 0.0-1.0 on the device.
function ZWaveDimmer:setValue(v)
    v = tonumber(v) or 0
    if v < 0 then v = 0 elseif v > 1 then v = 1 end
    if v > 0 then self._lastBrightness = v elseif self._state > 0 then self._lastBrightness = self._state end
    command(self, v)
    self:updateState(v)
end

--- Sets the brightness in percent.
function ZWaveDimmer:setBrightness(percent) self:setValue((tonumber(percent) or 0) / 100) end

--- Restores the last brightness.
function ZWaveDimmer:switchOn() self:setValue(self._lastBrightness or 1.0) end

--- Switches off, remembering the brightness.
function ZWaveDimmer:switchOff() self:setValue(0) end

--- Toggles.
function ZWaveDimmer:toggle()
    if (self._state or 0) > 0 then self:switchOff() else self:switchOn() end
end

-- A read-only measurement: sensor, meter, battery
ZWaveSensor = setmetatable({}, {__index = VirtualObject})
ZWaveSensor.__index = ZWaveSensor

local SENSOR_TYPES = { temperature = "ONE_WIRE", humidity = "HUMIDITY_SENSOR", illuminance = "LIGHT_SENSOR_LUX" }

--- Creates a measurement object.
function ZWaveSensor:new(name, kind)
    local obj = VirtualObject.new(self, name)
    obj._type = SENSOR_TYPES[kind] or "ZWAVE_SENSOR"
    obj._allowedMethods = {"getValue", "getUnit"}
    return obj
end

--- Current value (nil until the first report).
-- @api public
function ZWaveSensor:getValue() return self._state end

--- Unit from the last report ("°C", "W", "kWh", "%"...).
-- @api public
function ZWaveSensor:getUnit() return self._unit end

--- Exposed read-only, whatever the options.
function ZWaveSensor:expose(options)
    local opts = {}
    for k, v in pairs(options or {}) do opts[k] = v end
    opts.readonly = true
    return VirtualObject.expose(self, opts)
end

-- ==========================================================================
-- Nodes and endpoints
-- ==========================================================================

local function label(node, ep, fn)
    local base = node._name or ("Z-Wave " .. node.net.name .. " " .. node.id)
    if ep > 0 then base = base .. " " .. ep end
    if fn == "switch" or fn == "dimmer" then return base end
    return base .. " " .. fn
end

local function create(node, ep, fn)
    local name = label(node, ep, fn)
    local kind, sub = fn:match("^(%a+)%.?(.*)$")
    local obj
    if fn == "switch" then
        obj = ZWaveSwitch:new(name)
    elseif fn == "dimmer" then
        obj = ZWaveDimmer:new(name)
    elseif kind == "notification" then
        obj = VirtualSensor:new(name)
    elseif kind == "scene" then
        obj = VirtualClick:new(name)
    elseif kind == "sensor" or kind == "meter" or fn == "battery" then
        obj = ZWaveSensor:new(name, sub)
    else
        error("zwave: unknown function " .. tostring(fn), 3)
    end
    local path = "zwave." .. node.net.name .. ".n" .. node.id
    if ep > 0 then path = path .. ".e" .. ep end
    path = path .. "." .. fn
    obj._zw = { net = node.net, node = node.id, ep = ep, fn = fn, path = path }
    if registerObject then registerObject(path, obj) end
    return obj
end

local function object(node, ep, fn)
    local key = ep .. ":" .. fn
    local obj = node._objects[key]
    if not obj then
        obj = create(node, ep, fn)
        node._objects[key] = obj
    end
    return obj
end

-- Object accessors of a node or endpoint (created on first use, the same object after):
--   node:switch(), node:dimmer(), node:sensor("temperature"), node:meter("power"),
--   node:notification("access_control"), node:scene(1), node:battery() (node only)
local function endpointApi(owner, node, ep)
    function owner:switch() return object(node, ep, "switch") end
    function owner:dimmer() return object(node, ep, "dimmer") end
    function owner:sensor(kind) return object(node, ep, "sensor." .. tostring(kind)) end
    function owner:meter(kind) return object(node, ep, "meter." .. tostring(kind)) end
    function owner:notification(kind) return object(node, ep, "notification." .. tostring(kind)) end
    function owner:scene(n) return object(node, ep, "scene." .. tostring(n)) end
end

--- Returns the node handle (created on first use; the device may not be included yet).
-- Its objects: node:switch(), node:dimmer(), node:sensor("temperature"), node:meter("power"),
-- node:notification("access_control"), node:scene(1), node:battery(); registry path
-- zwave.<network>.n<id>[.e<ep>].<function>, e.g. zwave.dom.n5.dimmer.
-- @api public
function Net:node(id)
    id = tonumber(id)
    if not id or id < 1 or id > 4000 or id % 1 ~= 0 then error("zwave: node id must be 1-4000", 2) end
    local node = self._nodes[id]
    if not node then
        node = setmetatable({ net = self, id = id, _objects = {}, _endpoints = {}, _frame = {}, _info = nil }, Node)
        endpointApi(node, node, 0)
        self._nodes[id] = node
    end
    return node
end

--- Names the node's objects (display name).
-- @api public
function Node:name(name)
    self._name = name
    for key, obj in pairs(self._objects) do
        local ep, fn = key:match("^(%d+):(.+)$")
        obj._name = label(self, tonumber(ep), fn)
        if registerObject then registerObject(obj._zw.path, obj) end
    end
    return self
end

--- A Multi Channel endpoint.
-- @api public
function Node:endpoint(ep)
    ep = tonumber(ep)
    if not ep or ep < 1 or ep > 127 then error("zwave: endpoint must be 1-127", 2) end
    local h = self._endpoints[ep]
    if not h then
        h = setmetatable({ node = self, ep = ep }, Endpoint)
        endpointApi(h, self, ep)
        self._endpoints[ep] = h
    end
    return h
end

--- Battery level object (0-100 %).
-- @api public
function Node:battery() return object(self, 0, "battery") end

--- What the interview found: manufacturer, product, classes, security, listening, lr, state.
-- @api public
function Node:info() return self._info end

--- Sets a configuration parameter; size (1, 2, 4) defaults to the one the interview found.
-- @api public
function Node:setParam(param, value, size, cb)
    if type(size) == "function" then cb, size = size, nil end
    call(self.net, "setParam", { node = self.id, param = param, value = value, size = size }, cb)
    return self
end

--- Reads a configuration parameter: cb(value, err).
-- @api public
function Node:getParam(param, cb)
    call(self.net, "getParam", { node = self.id, param = param }, cb)
    return self
end

--- Sends a raw command (class, command, payload bytes); S2 is applied by Go when the node has it.
-- @api public
function Node:send(cc, cmd, payload, cb)
    call(self.net, "send", { node = self.id, ep = 0, cc = cc, cmd = cmd, payload = payload or {} }, cb)
    return self
end

--- Every frame from the node, known class or not: fn(cc, cmd, payload, ep).
-- @api public
function Node:onFrame(fn)
    table.insert(self._frame, fn)
    return self
end

--- Interviews the node again.
-- @api public
function Node:refresh()
    call(self.net, "refresh", { node = self.id })
    return self
end

--- Sends a raw command to this endpoint (Multi Channel encapsulated).
-- @api public
function Endpoint:send(cc, cmd, payload, cb)
    call(self.node.net, "send", { node = self.node.id, ep = self.ep, cc = cc, cmd = cmd, payload = payload or {} }, cb)
    return self
end

-- ==========================================================================
-- Network
-- ==========================================================================

--- Returns the network named `name`, creating it on first use (same name = same network).
-- @api public
function ZWave.new(name)
    if type(name) ~= "string" or not name:match("^[%w_]+$") then
        error("ZWave.new(name): name must be letters, digits or _", 2)
    end
    local net = ZWave._nets[name]
    if net then return net end
    net = setmetatable({ name = name, _region = "eu", _nodes = {}, _pending = {}, _handlers = {},
        _connected = false }, Net)
    ZWave._nets[name] = net
    return net
end

--- A network declared with ZWave.new, or nil.
-- @api public
function ZWave.get(name) return ZWave._nets[name] end

local function scheduleOpen(net)
    if net._openScheduled then return end
    net._openScheduled = true
    defer(function()
        net._openScheduled = false
        if not net._kind or type(__go_zwave_open) ~= "function" then return end
        local ok, err = __go_zwave_open(net.name, net._kind, net._addr, net._region)
        if not ok then Logger:warn("[zwave] %s: open failed: %s", net.name, tostring(err)) end
    end)
end

--- Controller on a serial port (USB stick).
-- @api public
function Net:serial(path)
    self._kind, self._addr = "serial", path
    scheduleOpen(self)
    return self
end

--- Controller over TCP (HA Connect ZWA-2 in Wi-Fi/PoE mode).
-- @api public
function Net:tcp(host, port)
    if type(host) ~= "string" or tonumber(port) == nil then error("zwave: tcp(host, port)", 2) end
    self._kind, self._addr = "tcp", tostring(host) .. ":" .. tostring(port)
    scheduleOpen(self)
    return self
end

--- RF region: eu (default), eu_lr, us, us_lr, anz, ...
-- @api public
function Net:region(r)
    if not REGIONS[r] then error("zwave: unknown region " .. tostring(r), 2) end
    self._region = r
    if self._kind then scheduleOpen(self) end
    return self
end

--- Whether the controller is connected.
-- @api public
function Net:isConnected() return self._connected end

--- Handles of all known nodes.
-- @api public
function Net:nodes()
    local out = {}
    for i, node in pairs(self._nodes) do
        if not node._excluded then table.insert(out, node) end
    end
    table.sort(out, function(a, b) return a.id < b.id end)
    return out
end

--- Starts inclusion on the next tick; :insecure() or :longRange() change how.
-- @api public
function Net:include()
    local inc = setmetatable({ net = self, mode = "default" }, Inclusion)
    defer(function() call(self, "include", { mode = inc.mode }) end)
    return inc
end

--- Never grant security keys to the included device.
-- @api public
function Inclusion:insecure() self.mode = "insecure"; return self end

--- Include as a Long Range node (S2 only).
-- @api public
function Inclusion:longRange() self.mode = "lr"; return self end

--- Starts exclusion.
-- @api public
function Net:exclude() call(self, "exclude", {}); return self end

--- Stops inclusion or exclusion.
-- @api public
function Net:stop() call(self, "stop", {}); return self end

--- Removes a node that no longer answers.
-- @api public
function Net:removeFailed(id, cb) call(self, "removeFailed", { node = id }, cb); return self end

function Net:_on(event, fn)
    self._handlers[event] = self._handlers[event] or {}
    table.insert(self._handlers[event], fn)
    return self
end

function Net:_emit(event, ...)
    for i, fn in ipairs(self._handlers[event] or {}) do
        local ok, err = pcall(fn, ...)
        if not ok then Logger:error("[zwave] %s %s handler: %s", self.name, event, tostring(err)) end
    end
end

--- S2 inclusion asks for the device's PIN: fn(req), answer req:pin("12345") or req:reject().
-- @api public
function Net:onDsk(fn) return self:_on("dsk", fn) end

--- A device joined: fn(node).
-- @api public
function Net:onIncluded(fn) return self:_on("included", fn) end

--- A device left: fn(nodeId).
-- @api public
function Net:onExcluded(fn) return self:_on("excluded", fn) end

--- Inclusion progress: fn(state, info); state "including", "excluding", "stopped" or
--- "s2_failed" (info.node, info.reason: the device joined without security).
-- @api public
function Net:onInclusion(fn) return self:_on("inclusion", fn) end

--- The controller connected.
-- @api public
function Net:onConnected(fn) return self:_on("connected", fn) end

--- The controller disconnected.
-- @api public
function Net:onDisconnected(fn) return self:_on("disconnected", fn) end

--- Answers the S2 PIN request with the first 5 digits of the device's DSK.
-- @api public
function DskRequest:pin(pin)
    if self._answered then return end
    self._answered = true
    -- a PIN Go refused at once (mistyped) can be given again
    if not call(self.net, "dsk", { req = self.id, pin = tostring(pin) }) then self._answered = false end
end

--- Refuses the device.
-- @api public
function DskRequest:reject()
    if self._answered then return end
    self._answered = true
    call(self.net, "dsk", { req = self.id, reject = true })
end

--- The object a node already has for a function, or nil (the plugin sandbox creates none).
function ZWave._object(node, ep, fn) return node._objects[ep .. ":" .. fn] end

--- Drops the handlers and pending callbacks in fns (fn -> true) from every network: the
--- plugin sandbox, when a plugin stops.
function ZWave._off(fns)
    local function prune(list)
        for i = #list, 1, -1 do
            if fns[list[i]] then table.remove(list, i) end
        end
    end
    for name, net in pairs(ZWave._nets) do
        for event, list in pairs(net._handlers) do prune(list) end
        for id, node in pairs(net._nodes) do prune(node._frame) end
        for req, cb in pairs(net._pending) do
            if fns[cb] then net._pending[req] = nil end
        end
    end
end

-- ==========================================================================
-- Events from Go
-- ==========================================================================

local function apply(obj, method, ...)
    StateChange.applyFrom(obj, SOURCE, method, obj, ...)
end

-- A node included again after an exclusion: the module's objects come back to the registry.
local function revive(node)
    if node._excluded then
        node._excluded = nil
        for key, obj in pairs(node._objects) do
            if registerObject then registerObject(obj._zw.path, obj) end
        end
    end
    return node
end

local CLICKS = { pressed = "single", double = "double", held = "long" }

local function onValue(net, ev)
    local node = revive(net:node(ev.node))
    local obj = object(node, ev.ep or 0, ev.fn)
    if ev.unit then obj._unit = ev.unit end
    if getmetatable(obj) == VirtualClick then
        local kind = CLICKS[ev.value]
        if kind then obj:click(kind) end
        return
    end
    local m = getmetatable(obj)
    local update = (m == ZWaveSwitch and VirtualSwitch.updateState)
        or (m == ZWaveDimmer and VirtualDimmer.updateState) or obj.updateState
    apply(obj, update, ev.value)
end

local function onNode(net, ev)
    local info = ev.node or {}
    local node = revive(net:node(info.id))
    node._info = info
    for i, f in ipairs(info.functions or {}) do object(node, f.ep or 0, f.fn) end
end

--- Dispatches one event from Go.
function ZWave._dispatch(ev)
    local net = ZWave._nets[ev.net]
    if not net then return end
    local t = ev.type
    if t == "value" then
        onValue(net, ev)
    elseif t == "frame" then
        local node = net._nodes[ev.node]
        for i, fn in ipairs(node and node._frame or {}) do
            local ok, err = pcall(fn, ev.cc, ev.cmd, ev.payload or {}, ev.ep or 0)
            if not ok then Logger:error("[zwave] onFrame: %s", tostring(err)) end
        end
    elseif t == "node" then
        onNode(net, ev)
    elseif t == "result" then
        local cb = net._pending[ev.req]
        net._pending[ev.req] = nil
        if not ev.ok then Logger:warn("[zwave] %s: %s", net.name, tostring(ev.err)) end
        if cb then
            local cbErr = nil
            if not ev.ok then cbErr = ev.err or "failed" end
            local ok, err = pcall(cb, ev.value, cbErr)
            if not ok then Logger:error("[zwave] callback: %s", tostring(err)) end
        end
    elseif t == "dsk" then
        local req = setmetatable({ net = net, id = ev.req, dsk = ev.dsk, keys = ev.keys }, DskRequest)
        net:_emit("dsk", req)
    elseif t == "included" then
        net:_emit("included", net:node(ev.node))
    elseif t == "excluded" then
        local node = net._nodes[ev.node]
        if node then
            -- the handle and objects stay with the module; they leave the registry until a new inclusion
            if removeByPrefix then removeByPrefix("zwave." .. net.name .. ".n" .. ev.node .. ".") end
            node._excluded = true
            node._info = nil
        end
        net:_emit("excluded", ev.node)
    elseif t == "inclusion" then
        if ev.state == "s2_failed" then
            Logger:warn("[zwave] %s: node %s joined without security: %s", net.name, tostring(ev.node), tostring(ev.reason))
        end
        net:_emit("inclusion", ev.state, { node = ev.node, reason = ev.reason })
    elseif t == "connected" then
        net._connected = true
        net.homeId = ev.homeId
        Logger:info("[zwave] %s connected, home %s", net.name, tostring(ev.homeId))
        net:_emit("connected")
    elseif t == "disconnected" then
        net._connected = false
        Logger:warn("[zwave] %s disconnected: %s", net.name, tostring(ev.message))
        net:_emit("disconnected")
    end
end

--- Drains pending events (at most 50 per tick).
function ZWave.pollEvents()
    if type(__go_zwave_poll_event) ~= "function" then return end
    for i = 1, 50 do
        local ev = decode(__go_zwave_poll_event())
        if not ev then break end
        local ok, err = pcall(ZWave._dispatch, ev)
        if not ok then Logger:error("[zwave] event: %s", tostring(err)) end
    end
end

return ZWave
