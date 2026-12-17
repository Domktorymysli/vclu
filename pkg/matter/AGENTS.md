# pkg/matter: Matter bridge

The Matter stack is the library `github.com/Domktorymysli/vclu-loom`; vclu uses its public API
only. A Matter bug is fixed in the library, not worked around here.

## A start must not drive the CLU
A device built on `bridge.Env()` is bridged (`endpoint.Env.Bridged`): creating it sends no
stored value to the output, so a start does not switch the lights to what Matter last saw.
vclu reports the CLU's state after Add (`TestStartDrivesNothing`).

## Who may wait for whom
Three loops: the node's (`running.loop`), Lua's, and the library's Driver goroutines of the outputs.
- The node loop never waits for Lua; output callbacks (Driver goroutines) do.
- Code called on the Lua loop (`LuaStatus`, `LuaPairing`, `LuaFabrics`, `NotifyStateChange`)
  never waits for `syncMu` and only `TryRLock`s `use`: `Stop` holds `use` while the node loop
  ends and `Sync` holds `syncMu` while it reads Lua.
- `Matter.bridge():name()` starts the bridge on another goroutine: the start reads the exposed
  objects from Lua.
- `node.Do` waits forever when its post is dropped: every call that reaches the node holds
  `use` (read), so `Stop` closes the loop only after them.

## Panel off wins over code
`Configure(false)` stores `matter.panelOff`; `Enable` (`Matter.bridge():name()`) then does
nothing until the page switches it on. `LuaEnable` notes the request for the page's hint and
`LuaReset` (a new Lua state) forgets it (`TestPanelOffSurvivesReload`).

## Access profiles
`fetchExposed` stamps each object with its `matter` level; hidden ones are removed like left-out
ones, readonly ones are built read-only. `command` reads the level again before Lua, since the
profile may change between Syncs (`TestAccessProfile`). The access page calls `Sync`.

## A command is answered after vclu ran it
`command` runs `lua/command.lua` through `ExecuteAs("matter", ...)`; the library answers the
controller when it returns (FAILURE and the old value back on an error, TIMEOUT after
`InvokeTimeout`, 10 s). A Grenton write is fire-and-forget (`RemoteObject:set`), so "confirmed"
means vclu accepted and sent it, not that the CLU acknowledged it.

## Covers, thermostats, fans, scenes
- A cover or a thermostat reaches the bridge whole: `__go_matter_state(path, json)` with the
  fields of `ExposedObjects:toJSON` (`_matterState`), from `state_changed` and the object's
  `CHANGE_EVENTS` (movement, slats, target, mode). `command.lua` returns the same after a
  command (`ok {json}`); it is queued, so it is reported after the callback returned.
- Matter's lift is inverted: percent100ths 0 = open, 10000 = closed; vclu's position 0 = closed.
  Slats: Grenton 0..90° = open..closed.
- A roller's movement is reported only when it changes. A Stopped reported right after a
  command makes the library settle the target where the cover still is, before the CLU
  reports it moving (a command's own motion stays until then).
- A thermostat only heats (a cooling one stays out); Off and Heat are the object's stop and
  start, one without stop refuses Off. A fan's value is its speed 0..4, as in HomeKit.
- A scene is a plug that runs it on On and reports Off at once.

## Shutdown
`running.close` closes the node on its loop before the UDP socket: `Node.Close` sends
CloseSession, so a controller's first command after a restart opens a new session instead of
timing out (`TestCommissionAndToggleExposedLight`). `main.go` stops Matter before HomeKit.

## Level while off
Matter sends a level with Off (the level to restore) and a CLU dimmer lights at any brightness
it is given: `mt.level` keeps a level asked while the light is off for the next `mt.on`
(`TestBridgeOnRealLua`).

## Endpoints are forever
The library keeps the endpoint number per UniqueID (the path, or its hash past 64 bytes) and
turns the UniqueID into an HMAC before an ecosystem sees it. A missing object stays on the
bridge after a reload, as in HomeKit; it goes when left out on the Matter page or at the next
start (`Prune`), and keeps its number for when it comes back (`TestEndpointsForever`).

## Secrets
`data/matter/` (0700, files 0600) holds the library's state and `vclu.setup` (the passcode).
The QR and manual codes are shown on the Matter page, to Lua and to MCP bots with Dev Mode;
keys, the verifier and the passcode alone are never logged or returned (`TestStatusHasNoSecrets`).
