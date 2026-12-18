# 0005: Z-Wave is driven from Lua, the network state stays in Go

- **Status:** proposed
- **Date:** 2026-12-13

## Context

#411 adds a native Z-Wave controller. Everything else in vclu is configured in code, and a
future plugin should be able to build an inclusion wizard or a parameter editor on top. Z-Wave
also has state nobody writes by hand: node IDs, interview results and the S2 network keys.

## Decision

**Configuration is code.** A module opens the network; the chain configures, the connection opens
after the chain ends (next tick), so the order of calls does not matter:

```lua
local zw = ZWave.new("dom"):serial("/dev/ttyACM0"):region("eu_lr")
-- ZWave.new("dom"):tcp("192.168.0.70", port)
```

`ZWave.new` with a name that is already open returns that network; a changed address or region
reconnects it. The Go side keeps connections across module reloads, like MQTT and Modbus.
`ZWave.get("dom")` returns an open network (for other modules and plugins).

**Nodes and objects.** `zw:node(5)` is a node handle. The interview creates one registry object per
function, at `zwave.<network>.n<id>.<function>` (`switch`, `dimmer`, `sensor.<type>`,
`meter.<type>`, `battery`, `notification.<type>`, `scene`), subclasses of the existing virtual
objects (`VirtualSwitch`, `VirtualDimmer`, `VirtualSensor`, `VirtualNumber`), so `expose`, HomeKit,
HA, history, dashboards and MCP need no Z-Wave code. Accessors return them:
`zw:node(5):switch()`, `:dimmer()`, `:sensor("temperature")`, `:meter("power")`, `:battery()`;
Multi Channel endpoints through `zw:node(5):endpoint(2):switch()`. `node:name("lampa_salon")` sets
the display name of the node's objects. A command (`on`, `setBrightness`) is sent to the device and
the state updates optimistically; the device's report or Supervision result confirms or corrects it.

**Management is calls and events**, named like the existing API (`onConnected`, callbacks as
`function(result, err)` like Modbus), no option tables:

```lua
zw:include()                 -- S2 when the device asks for it, else without security
zw:include():insecure()      -- never grant keys
zw:include():longRange()     -- Long Range (S2 only)
zw:exclude()
zw:stop()                    -- ends inclusion or exclusion
zw:removeFailed(5)
zw:onDsk(function(req) req:pin("12345") end)   -- or req:reject(); S2 needs it within 240 s
zw:onIncluded(function(node) end)
zw:onExcluded(function(nodeId) end)
zw:onInclusion(function(state, info) end)       -- including, excluding, stopped, s2_failed
zw:onConnected(fn) / zw:onDisconnected(fn)
zw:nodes()                   -- handles of all nodes
node:info()                  -- manufacturer, product, classes, security, listening, LR, interview state
node:setParam(3, 10)         -- size from the interview, or node:setParam(3, 10, 2)
node:getParam(3, function(value, err) end)
node:send(0x25, 0x01, {0xFF}, function(ok, err) end)   -- raw, S2 encapsulated automatically
node:onFrame(function(cc, cmd, payload) end)            -- every frame, also unknown classes
node:refresh()               -- re-interview
```

**State the user does not write stays in Go**: `data/zwave/<homeId>.json` (nodes, interview,
granted keys) and `data/zwave/<homeId>.keys` (S2 network keys, mode 0600). Keys never cross into
Lua, logs, MCP or the API; the backup carries both files, since a restored controller without its
keys loses every S2 device.

**Plugins** see `ZWave.get` and everything above except `ZWave.new` only with the `zwave`
permission. A plugin can start inclusion and answer `onDsk`, which grants a device access to the
network, so the permission prompt says so.

## Consequences

A device the core does not know works through `setParam`, `send` and `onFrame`, as a Modbus device
does through `Modbus.request`. A network removed from the code stays connected until vclu restarts
(closing on reload would drop it during every edit). The API names above are a contract once
released; a UI comes as a plugin, not in the core.
