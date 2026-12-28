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
host); backups have it, so a restored vclu keeps its pairings (a restore stops the bridge,
replaces the directory and starts it again).
The pairing code (passcode and discriminator) is drawn for each run and kept in memory only, and
offered in one window at most: `OpenWindow` after a window that offered it restarts the node with
a new one (the library has no window with another passcode), so every window has a new code
(`TestNewCodeEveryWindow`). The QR and manual codes are shown only on the Matter page in a web
session while vclu's window is open; never to the API key (which also cannot save, open the
window or remove an ecosystem), Lua or MCP, also with Dev Mode. Keys, the verifier and the
passcode are never logged or returned (`TestStatusHasNoSecrets`).

# pkg/matter/controller: Matter controller

The other direction: vclu pairs other vendors' Matter devices (a Shelly Plug) onto its own
fabric and controls them. Library: vclu-loom's `controller` and `client`.

## Pairing
- `Commission` checks the code (`ParsePayload`), or a passcode with the address where the device
  waits (`CommissionRequest.target`; never both), the one running job and the hourly limit, then
  returns a `Job`; the code or passcode lives only in that job's goroutine and is never logged,
  stored or returned (`TestPairControlRestartRemove` pairs both ways and greps the logs and every
  stored file for them).
- The same device asked again while its pairing runs (a client that retries the same request)
  gets that job, not busy: the job keeps only an HMAC of the code, or of the passcode with the
  address and port, under a random salt, both dropped when it ends (`TestCommissionAskedAgain`).
- A link-local address without a zone goes out on `Options.Interface`, else the first LAN
  interface with a link-local address (`withZone`, `TestLinkLocalZone`): the phone's zone means
  nothing here.
- Errors carry a code of `Codes` (`classify`): clients and the page show them, never the text.
  PASE failing on a found device is `invalid_payload`, on no answer `unreachable`; AddNOC's
  FabricConflict is `already_commissioned`, TableFull `fabric_full` (loom's `NOCError`).
- A device with the same vendor, product and serial paired again (after a reset) keeps its id,
  name and area; its old node is forgotten.
- The interview reads Descriptor of every endpoint: `functionsOf` makes the functions,
  actuators first, so `matter.<id>` is the plug or the light. At most 64 endpoints and 32
  functions; a device with none is unpaired again at once.

## Attestation
- `trust` is the TrustStore: the embedded DCL snapshot (`paa/dcl-paa.pem`, regenerate with
  `go run ./tools/dclpaa`), plus a later DCL download kept as `vclu-paa-dcl`. Its `PAA` runs on
  the library's loop: it never touches the network; a miss is noted, and the job downloads the
  DCL's roots (at most every 6 h, `refreshFrom`) and pairs once more.
- CD keys are loom's (the CSA's). Test PAAs and development CDs only with
  `matter.controllerTestDevices` in .vclu.json, never from the panel or the API.

## Subscriptions and commands
- One subscription per device (`subscribeRequest`: the functions' attributes and
  CommissionedFabrics), max interval 60 s. `client.Node.Subscribe` returns only once the first
  one is established; a device that is off at start is retried with backoff (5 s to 5 min), and
  so is one the library gave up on (`OnError` with a negative retry).
- Commands go through a channel per device, so they run in order; their result is an event.
- Lua polls events (`PollEvent`, `MatterDevices.pollEvents` every 100 ms), as Satel does; a
  device added or removed reloads Lua (`OnDevicesChanged`), a rename is an event.

## Lua objects (pkg/lua/runtime/integrations/matter/MatterDevices.lua)
- Paths are `matter.<id>` and `matter.<id>.<key>`; the id is made from the name at pairing and
  never changes (a rename keeps scripts working).
- Availability: objects carry `_link = "matter.<id>"` and `_offline`; `ExposedHandle:_linkId`
  and `isAvailable` treat the link as a CLU, so `availability_changed {clu = "matter.<id>"}`
  reaches HomeKit, the Matter bridge, Home Assistant and dashboards.
- A device paired here and also exposed to vclu's own bridge shows twice in Apple Home if it is
  in Apple Home itself; the Matter access column decides.

## Who may pair
Panel: a session (never the API key). Tunnel and LAN listener: owner and admin by the house's
own members list (`LocalAccess.MemberRole`), not the cloud's role header. An API client on the
LAN listener only with *Matter pairing* on its page (`APIClient.MatterPairing`, off by default
and for clients made before it); `lanClientViewer` puts the client, read from the config for
this request, in `ctxClient`. `matterCtlMayChange` is the one decision; it also gives the ping's
`matter_commission` cap (`TestMatterCtlClientPairing`).

API (`pkg/web/handle_web_matter_controller.go`, the same on the panel, the tunnel and the LAN
listener): `GET /api/matter/controller` (commission: may this person pair), `GET .../areas`,
`GET .../devices`, `POST .../commission` (`{payload}` or `{passcode, address, port?, vendorId?,
productId?}`, with name and area; 202 and a job), `GET .../commission/{id}`, `PATCH` and
`DELETE .../devices/{id}` (15 s, then 503 `unreachable` unless `force=1`). A DELETE of a device whose
removal runs waits for it and answers the same; the removal runs off the request's context
(`TestMatterCtlRemoveTwice`).

## Hardware notes
Shelly Plug M Gen3 (VID 0x1490, PID 0x1865, fw 1.3.0): attests with the DCL roots; PASE over
IPv6 link-local, CASE over IPv4; OnOff on endpoint 1. With Matter on and no fabric it may still
advertise no commissioning window until pairing is turned on (or Matter reset) in its own app.

## Docs (draft for docs.vclu.pl)

> **Urządzenia Matter w vclu.** vclu może sam sterować urządzeniami Matter innych firm, na
> przykład gniazdkiem Shelly. Na stronie *Matter › Urządzenia Matter* wpisz kod z naklejki
> (tekst kodu QR `MT:…` albo 11-cyfrowy kod), nazwę i pomieszczenie. Urządzenie musi być w
> trybie parowania: nowe zwykle przyciskiem albo w aplikacji producenta, a takie, które już jest
> w Apple Home czy Google Home, przez „Udostępnij” / „Włącz tryb parowania” tam (wtedy działa w
> obu miejscach). Każde urządzenie staje się obiektem `matter.<id>`: gniazdko to przełącznik,
> a jego moc i energia to osobne odczyty (`matter.<id>.power`, `matter.<id>.energy`). W Lua:
> `Matter.device("gniazdko_salon"):switchOn()`. Obiekty pojawiają się w Kontroli dostępu jak
> inne, więc trafiają do Home Assistant, HomeKit i na dashboardy. vclu sprawdza, czy urządzenie
> ma certyfikat Matter (lista producentów CSA); urządzenia testowe są odrzucane.
