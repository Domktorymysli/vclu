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
- `Matter.bridge():name()` (`LuaEnable`) only notes the name. `Loaded`, called off the Lua loop
  once a load is complete (main after `LoadInitialData`, the reload hook), starts or restarts the
  bridge then: a start mid-load would `Prune` every object exposed later in the same load
  (`TestNameMidLoadPrunesNothing`).
- `node.Do` waits forever when its post is dropped: every call that reaches the node holds
  `use` (read), so `Stop` closes the loop only after them.

## Unknown is not off
A value vclu does not know (nil from Lua, NaN in Go) or `available: false` (its CLU does not
answer) makes the bridged device unreachable (`Bridged.SetReachable`, `bridge.Device.Unreachable`
at Add): the ecosystems show no response and commands fail before vclu. A device is never shown
as Off, clear, open or Heat from nil. bootstrap_go.lua's `availability_changed` hook reports a CLU
going offline and back (`TestUnknownIsUnreachable`, `TestCluOfflineOnRealLua`).

## Panel off wins over code
`Configure(false)` stores `matter.panelOff`; `Enable` (`Matter.bridge():name()`) then does
nothing until the page switches it on. Nor does it turn on a bridge never paired: a start without
a fabric opens pairing, and the first start is the page's, in a logged-in session of a panel with
a password (`matterFirstStart`; `Paired` reads the fabrics also while off; `TestCodeDoesNotStartUnpaired`). `LuaEnable` notes the request for the page's hint and
`LuaReset` (a new Lua state) forgets it (`TestPanelOffSurvivesReload`). Removing the call from
code does not turn the bridge off: off is the page's switch. A save that changes nothing (on, name,
port, interface) does not restart the node (`TestSaveWithoutChangeKeepsNode`).

## Access profiles
`fetchExposed` stamps each object with its `matter` level; hidden ones are removed (that is how
an object is left out of Matter, no list of its own), readonly ones are built read-only. So is
one guarded by a PIN or a confirmation (`guarded` in toJSON; `command.lua` checks it again):
Matter cannot ask for either (`TestGuardedIsReadOnly`, `TestGuardedOnRealLua`). `command`
reads the level again before Lua, since the profile may change between Syncs (`TestAccessProfile`).
An access change in the panel calls `Sync`. The old `.vclu.json` `matter.excluded` list is moved
to Hidden once at start (`MigrateExcluded`, `TestMigrateExcluded`).

## A command is answered after vclu ran it
`command` runs `lua/command.lua` through `ExecuteAs("matter", ...)`; the library answers the
controller when it returns (FAILURE and the old value back on an error, TIMEOUT after
`InvokeTimeout`, 10 s). A Grenton write is fire-and-forget (`RemoteObject:set`), so "confirmed"
means vclu accepted and sent it, not that the CLU acknowledged it.

## Covers, thermostats, colour lights, fans, scenes
- A cover, a thermostat or a colour light reaches the bridge whole: `__go_matter_state(path,
  json)` with the fields of `ExposedObjects:toJSON` (`_matterState`), from `state_changed` and
  the object's `CHANGE_EVENTS` (movement, slats, target, mode) or `OnColorChange`. `command.lua` returns the same after a
  command (`ok {json}`); it is queued, so it is reported after the callback returned.
- Matter's lift is inverted: percent100ths 0 = open, 10000 = closed; vclu's position 0 = closed.
  Slats: Grenton 0..90° = open..closed.
- A roller's movement is reported only when it changes. A Stopped reported right after a
  command makes the library settle the target where the cover still is, before the CLU
  reports it moving (a command's own motion stays until then).
- A thermostat heats, or cools when `getDirection` says so (Cooling only; no vclu thermostat
  does both, so no Auto); Off and Heat (or Cool) are the object's stop and start (`mt.active`),
  one without stop refuses Off. Heating and cooling are different variants: a change rebuilds
  the device on its endpoint.
- An RGB light (`ExposedObjects.hasColor`, as HomeKit) is an Extended Color Light: hue,
  saturation, xy and colour temperature reach `mt.color` as RGB at full brightness, and the
  colour comes back as hue and saturation. A colour asked while off waits in `h._mtColor` for
  the next `mt.on`, as a level does, and `_matterState` shows it meanwhile. A dimmable light
  that gains a colour keeps its endpoint, but its device type changes (0x0101 to 0x010D).
- `illuminance` is a Light Sensor: lux on Matter's log scale, a negative value unknown. A fan's value is its speed 0..4, as in HomeKit.
- A scene is a plug that runs it on On and reports Off after a run, queued on the device's
  Driver: after the library took the outcome, so a failed run reverts to Off (`TestSceneOffAfterFailure`).

## Shutdown
`running.close` closes the node on its loop before the UDP socket: `Node.Close` sends
CloseSession, so a controller's first command after a restart opens a new session instead of
timing out (`TestCommissionAndToggleExposedLight`). `main.go` stops Matter before HomeKit.

## Level while off
Matter sends a level with Off (the level to restore) and a CLU dimmer lights at any brightness
it is given: `mt.level` keeps a level asked while the light is off for the next `mt.on`
(`TestBridgeOnRealLua`). It reads the cached value (never a get from the CLU on the Lua loop),
and the level is forgotten when the light goes on some other way (`TestLevelWhileOffOnRealLua`).
`mt.color` does the same with a colour (`TestColorCoolingLightSensorOnRealLua`).

## Changes while devices are added
The start queues changes from before it reads the objects; a Sync keeps the values of paths not
on the bridge yet (`running.late`) for the device it adds (`TestChangeWhileAddingIsKept`). A
device's path, kind and funcs never change; `obj` is `syncDevices`' only (`TestSyncWhileNotifying`).

## Endpoints are forever
The library keeps the endpoint number per UniqueID (the path, or its hash past 64 bytes) and
turns the UniqueID into an HMAC before an ecosystem sees it. A missing object stays on the
bridge after a reload, as in HomeKit; it goes when hidden for Matter or at the next
start (`Prune`), and keeps its number for when it comes back (`TestEndpointsForever`).

## Secrets
`data/matter/` (0700, files 0600) holds the library's state and `vclu.setup` (UniqueID, mDNS
host); backups leave it out (restored elsewhere, the bridge is paired again).
The pairing code (passcode and discriminator) is drawn for each run and kept in memory only, and
offered in one window at most: `OpenWindow` after a window that offered it restarts the node with
a new one (the library has no window with another passcode), so every window has a new code
(`TestNewCodeEveryWindow`). The QR and manual codes are shown only on the Matter page in a web
session while vclu's window is open; never to the API key (which also cannot save, open the
window or remove an ecosystem), Lua or MCP, also with Dev Mode. Keys, the verifier and the
passcode are never logged or returned (`TestStatusHasNoSecrets`).
