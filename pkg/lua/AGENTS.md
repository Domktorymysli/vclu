# pkg/lua: Lua runtime

The VM is gopher-lua. Runtime files live in `runtime/`; Go glue and tests in this directory.

## gopher-lua is Lua 5.1, with its own quirks
No `string.pack`, no `bit32`, no `//`. `math.huge` is the largest float, not infinity
(`math.huge * 2 == math.huge` is false). A number is finite when `v - v == 0`; NaN alone is
`v ~= v`. Never compare with `math.huge`. See `runtime/utils/JSON.lua`.

## A caught error can split a closure's shared variable
In gopher-lua, when `pcall` catches an error, the running function's open upvalues are closed too
early: closures created before and after no longer share the variable.
`local n=0; local f=function() n=n+1 end; pcall(function() error("x") end); f(); return n` gives 0.
Keep shared mutable state in a table (`c.n = c.n + 1`), in tests and in modules.

## `_` is the registry, not a throwaway name
`for _, v in ipairs(t)` or a parameter named `_` hides the global registry in that scope:
`_:get(...)` inside it fails with `attempt to index a non-table object`. The plugin sandbox's `_`
proxy had `__index = function(_, key) ... _[key]` and recursed into itself until #82. Name loop
indexes `i` and parameters `self` in code that uses the registry.

## Dashboard.lua is at Lua's 200 locals
A main chunk holds at most 200 local variables; `Dashboard.lua` uses them all. One more `local`
at its top level stops it compiling (`register overflow`), the bootstrap logs it and every test
needing `Dashboard` fails with `attempt to index a nil value`. Its registers are full too: even a
new top-level `function TextW.x` overflows. Put new code inside an existing function, or in the
module it serves (`Camera._ofImage` in `Camera.lua`, #310).

## Scenes: `Draw.lua` builds, `pkg/scene` checks (#228)
`section:scene` lives in `runtime/core/Draw.lua` (Dashboard.lua has no locals left); Dashboard.lua
only dispatches (`Draw._widget`, `_define`, `_values`, `_action`). The drawing is checked by
`pkg/scene.Validate` through `__go_scene_check` on the JSON a client gets, never by a second
checker in Lua; a problem's path (`nodes[3].children[0].fill`) is turned into the line of the node
that has it (`lineOf`), so keep recording `st.lines[node]` for every node a method adds. A broken
scene is the tile's `error` and one log line, not a failed module. Actions take only a value a region
of the scene can send (`regionIndex`). The nine fixtures of `pkg/scene/testdata/fixtures` are drawn
in Lua in `testdata/scenes/*.lua` (written by `gen.go` there) and must come out equal:
`dashboard_scene_fixtures_test.go`. A plugin's dashboard has no `scene` or `widget`.
JSON.lua, not Go, encodes the definition: keep a scene in the hundreds of nodes (2000 nodes cost
~110 ms per definition).

Widget types (`plugin:widget`, `Draw.widget`, placed with `section:widget`) are in Draw.lua too:
a placed tile is a `scene` whose build is resolved lazily (`Draw._builtOf`): the type of now, built
again when its entry changes (a plugin reloaded) or, on a dynamic dashboard, per period. Builders
keep their state in `priv`, never in fields, and close when draw returns: a plugin's draw gets the builder, so nothing reachable
from it may change a checked scene. Tests: `plugin_widget_test.go` (decision 0003, addendum).

## Load order in the bootstrap matters
`runtime/bootstrap_go.lua` loads files in a fixed order; later files use globals set by earlier
ones. A wrong place shows as `attempt to index a nil value` at startup. After adding or moving a
runtime file, start vCLU and read the log, not only the tests.

## State changes go through StateBus
`runtime/utils/StateBus.lua` gives every change its `origin` and `actor` and delivers it to
history, HomeKit, Home Assistant and MQTT. Never publish state to an integration directly; change
the object. Contract: `state_change_test.go`, `state_context_test.go`.

## The Lua API is a contract, keep it small
User scripts and agents depend on every public function in `runtime/`. Build a feature from
existing functions first. Mechanisms belong in the core (watch, persist, history); ready-made
policies belong in libraries. Changing a signature needs a migration and a `Contract change:` note.

## Every callback runs under a deadline (#114)
`runLimited` (`callback_limit.go`) gives each timer callback, work item, HTTP endpoint handler and
metric collection a context with the limit (`lua.callbackTimeoutSeconds`, default 60 s: above
the synchronous waits in runtime code, autoSubscribe's 30 s budgets among them). Once it is done,
every next VM instruction raises, also inside `pcall`, so:
- one deadline per item: a looping event handler also stops the handlers after it, and runtime
  code it was called from does not finish; runtime code that plans its next run after user code
  plans a fallback first (`Cal:_tick`'s guard, the poller's tick timeout);
- Lua that Go runs after the item (`StateContext.truncate`) must run after the context is removed,
  as `withStateContext`'s restore does;
- an item with its own timeout uses `executeSlowNoLimit` + `withOwnTimeout`, which puts the previous
  context back (never `RemoveContext`); system work that blocks by design runs without the limit:
  `LoadCLUData` (`executeAsNoLimit`) and `RemoteSubscription.autoSubscribe` (`__vclu_without_limit`),
  cut half-way it would leave the CLUs unsubscribed or skip the user modules;
- a guard over one callback (`VirtualPresence`'s `_busy`) holds `__go_callback_seq()`, so one left
  by a stopped callback is stale in the next; `RemotePanel`'s `_busy` spans timers and is not guarded;
- a Go function is not interrupted: a new blocking one takes `L.Context()` (sync HTTP does);
  `__go_send_command` (5 s) and `os.execute` run to their end;
- gopher-lua binds a coroutine to the context it was created under; `registerCoroutineContext`
  rebinds it on every resume, so it lives across callbacks and is stopped with the resumer.
Cost: a `select` per VM instruction, about 12% on a compute loop (`BenchmarkCallbackLimit`).
Contract: `callback_limit_test.go`.

Plugin code has a budget inside that limit (`plugin_budget.go`): 2 s of one callback, 10 s while
the loader runs its init (`__go_plugin_budget_loading`), `plugins.callbackTimeoutMs` in the master
config. With a plugin registered, `runLimited` (also without a limit) and `withOwnTimeout` put a
`budgetCtx` on the state: every 4096 instructions its `Done` walks the stack, charges the time since
the last sample to the plugin whose environment owns the innermost plugin frame (a module's frame
above it is the module's time; runtime files and `<string>` pass through), and once the plugin is
over, `Done` is closed only while that plugin has a frame on the stack, so its `pcall`s cannot hold
it and the module that called it goes on. A Go call runs between two instructions, where the samples
see nothing (a callback of a few instructions is never sampled): the string library's functions, the
plugin's copy and the methods of every string (`isolateStringMethods`), are `timedGoFunction`s, and
each call's time less what the samples charged inside it is the plugin's. Only the Lua goroutine may ask it: Go code passing the
context on uses `baseContext(L.Context())`. 3 overruns in 10 min suspend the plugin
(`SetOnPluginSuspend`: the loader unloads it and keeps it off until `/api/plugins/:id/resume`).
Cost: nothing measurable on a module's loop (`BenchmarkPluginBudget`). Contract: `plugin_budget_test.go`.

## Test harnesses
`newPersistEngine` (`persist_test.go`), `newHistoryEngine` with a step clock (`history_test.go`),
an `httptest` stand-in for httpbin (`fake_httpbin_test.go`). Reuse them.

A new engine parses the ~1 MB runtime (0.4 s under `-race`). pkg/lua's tests share the compiled
files (`runtime_cache.go`, turned on in `runtime_cache_test.go`), which keeps the package around
80 s under `-race`; vCLU leaves it off, as the cache keeps ~30 MB that the MCP sandbox's memory
guard counts (#209).

## runtime/grenton: talking to Grenton CLUs

### The CLU drops bursts of UDP messages without a word
A CLU drops packets when it gets several `clientRegister` calls back to back; roughly the first
4-5 of a burst arrive. A subscription whose renewal was lost expires after its TTL (60 s) and the
CLU stops reporting; nothing tells vCLU. Space every series of messages to a CLU by 30-100 ms
(`batchDelay` in `runtime/grenton/protocol/RemoteSubscription.lua`) without blocking the run loop. A dead
subscription shows as no `[CLIENT-REPORT]` from that session in the log.

### One clientRegister carries many entries
Object Manager registers 28 entries in one `clientRegister` and the CLU answers with all 28 values
(capture in [opengr8on `docs/COMMUNICATION.md`](https://github.com/psobiech/opengr8on/blob/c9c408734493fbb44068ab0a9b026be890782a48/docs/COMMUNICATION.md#L112-L117)),
so `RemoteSubscription.MAX_BATCH_SIZE` is 28. Measured on 2026-10-23: 4 CLUs with 4, 271, 282 and 176
objects at batch size 28 (29 sessions, 11 on the largest CLU) kept every object updating for over
4 hours. No limit on entries or sessions per CLU is known:
[opengr8on](https://github.com/psobiech/opengr8on) and [opengr8on-node](https://github.com/psobiech/opengr8on-node)
only emulate the CLU side and read real CLUs by polling, so they say nothing about it. Fewer,
larger sessions mean fewer renewals to space.

### A lost report is corrected by the renewal, not by a push
A change is reported with one UDP packet and no retry. The CLU answers every renewal
(`clientRegister`, every TTL/2) with the session's current values; `SendCommandNoReply` reads that
answer and `RemoteSubscription.applyRenewAnswer` applies it, except to objects published after the
renewal was sent (the answer is older). Keep renewals going through `refresh`, or a lost report
stays wrong until another object in the session changes. Contract: `pkg/server/renew_reply_test.go`.

### Values and scales
A dimmer's value is 0..1, a digital output is 1/0. HomeKit and Home Assistant count brightness
0..100: convert at the integration edge and test both directions. A cover's position is
0 = closed .. 100 = open everywhere: Grenton, vCLU, Home Assistant and HomeKit.

### Feature and method indexes come from Object Manager
Object Manager ships the definition of every Grenton object as XML: on macOS in
`Object Manager.app/Contents/Eclipse/configuration/com.grenton.om/device-interfaces/`
(`module_*.xml`). Each lists the features (index, get/set, range), methods (`execute` or `set`,
index, parameters) and events of an object class. Take indexes and scales from there, not from
memory; when the English and Polish hints disagree, the feature's own description decides.
`ROLLER_SHUTTER` (class 24): feature 0 State, 7 Position, 8 LamelPosition; methods 0 MoveUp,
1 MoveDown, 3 Stop, 9 SetLamelPosition, 10 SetPosition; feature 13 ReversePosition flips the
scale in the installation. The first firmware (fv01) has no Position. om.lua tells it apart by
the settable feature 1 MaxTime (`ROL…:set(1, ms)`; fv02+ has MaxTime as feature 9), so the OM
import marks class 24 with `_hasPosition = true` unless that line is there (#186).
Slats: feature 8 LamelPosition is degrees, 0 = open .. 90 = closed (HA tilt the other way,
converted in `HAStatePublisher.coverTiltToHA`/`FromHA`); feature 10 LamelMoveTimeout is 0 without
slats, and om.lua writes it (`ROL…:set(10, ms)`), so the import marks `_hasTilt` when it is above 0.
`ROLLER_SH` (class 11) has no position.
`DIMMER` (class 5): feature 0 Value (0..1, settable), 1 RampTime; execute 0 Hold, 1 Switch,
2 SwitchOn, 3 SwitchOff. It has no SetValue with a ramp.
`LEDRGB` (class 9, LED RGB and LED RGBW 2.0) numbers its methods otherwise: Value is read-only,
execute 0 SetValue, 1 SetHue, 2 SetSaturation, 6 SetRGBvalue, 7 HoldValue, 9 SwitchOn,
10 SwitchOff, 11 Switch, 12 SetWhiteValue (feature 15 WhiteValue, RGBW only). An RGBW module
is told apart in om.lua by its module type (third argument of the module's `OBJECT:new`): 0x18
LED RGBW DIN, 0x1d LED RGBW FM, 0x04 the old LED RGB. `LED_CHANNEL` (class 49, four per RGBW
module): feature 0 Value 0..255, read-only; execute 0 SetValue(0..255, ramp), 1 SwitchOn,
2 SwitchOff, 3 Switch, 4 HoldValue. `RemoteLedChannel` converts to 0..1 in `fromFeature`. A subclass
inherits its parent's indexes: check them (`RemoteLight.METHODS`). Feature 6 RGB is reported
as a quoted string (`"#7c0000"`) and is the colour the module outputs, scaled by Value: a red at
0.49 is `#7c0000`, off is `#000000` (LED RGBW DIN fv01, 2026-10-19). `RemoteRGBLight` subscribes
to the value before the colour and divides by it. The other way too: SetRGBvalue makes the
brightest channel / 255 the value (`#00005a` gave 0.35, `#0000ff` 1), so `setColor` sends the
colour scaled by the brightness; SwitchOn goes to full brightness, the colour stays. `RemoteRGBLight` subscribes
feature 6 RGB (and 15 on `_hasWhite`) next to its value and keeps them aside; Home Assistant
listens for `OnColorChange`.

### A class's traits live in one table
What a Grenton class is for an integration (a dimmer, a light, a cover) is declared once:
`runtime/utils/TypeMap.lua` for Lua, `MQTTType()` in `pkg/omparser/types.go` for Go. Code asks
the table (`TypeMap.getExposeType(t) == "dimmer"`); a new class that needs its name added to an
`if` or a `case` elsewhere is a design error.
A subscription reports one feature per entry: an object that needs more than its feature 0 lists
them in `subscribeFeatures()` and turns each into its value with `fromFeature()` (`RemoteCover`).
What such an object keeps aside from its value changes with an event listed in `CHANGE_EVENTS`
(`OnMovementChange`, `OnSettingsChange`), which `lib/panel` redraws on.
`Thermostat` (class 18, a CLU's own object `THE…`, `object_thermostat_v2.xml`): features
3 PointValue (set by hand, settable with set 3), 6 State (1 active), 8 Mode (0 PointValue,
1 holiday, 2 auto from the schedule, 3 heat-up), 10 Min, 11 Max, 12 TargetTemp (in effect,
with the mode), 14 CurrentTemp; execute 0 Start, 1 Stop, 4 HeatUp(°C 0-15, minutes),
5/6 HolidayModeStart/Stop, 7/8 AutoModeStart/Stop, the same in v1 (`object_thermostat_v1.xml`);
set 8 SetMode is v2 only, so `setMode` goes by the execute methods. `RemoteThermostat` subscribes to
3, 6, 8, 12 and 14 (five subscription entries); its value is CurrentTemp. Thermostat v1
(CLU firmware 197 and 1f5, FwType 3) has no feature 14.
Which version a CLU runs and whether its thermostats are subscribed or polled is one table,
`RemoteThermostat.FIRMWARE`: rows by om.lua FwType/FwVersion (the OM import writes
`CLU…._omFirmware`) and by the firmware the CLU reports for `CLU…:get(17)` (`clu:firmware()`;
only an answer like `04.08.05` counts). It is an allowlist: a thermostat is subscribed only
when get(17) says 5.x and om.lua does not say FwType 4 (CLU v1.0); 4.x, no answer, another
major are polled with `get` every `pollInterval` s until the hardware test says which features
are safe. A new firmware rule is a row there, not an `if`.
`autoSubscribe` blocks on get(17) once per CLU in a Lua state (`_firmwareAsked`, within
`FIRMWARE_CHECK_SECONDS`); then the poll chain asks without blocking, and a CLU that turns
out safe gets only its polled objects subscribed (`subscribeUpgraded`). Only no answer to
get(17) skips the CLU for the run; an answer that is not a version (`_firmwareAnswered`) is
polled (#130). The poll and renew chains wait for each other, so they never interleave on a CLU.
Hardware test on CLU220000592 (04.08.05), 2026-10-24 (#67): no reset from each feature in its own
fresh session, from one session with all five (or eight, batch 8), nor from a full `autoSubscribe`
with both thermostats subscribed and renewed for two minutes. The 2026-10-19 resets did not come
back, so their trigger is still unknown and 4.x stays polled.
Reads follow the version too (a read of a feature an object lacks can reset the CLU: 27
BusVoltage on CLU220000592, 4.08, 2026-11-25). `RemoteObject.refusal` asks `obj:_lacksFeature(index)`,
so `get`/`set` and Wire refuse CurrentTemp on a v1 thermostat before anything is sent. The CLU
object's own features are `CLU_REMOTE.FEATURES` (last index by firmware API version, from the
`clu_*.xml` of Object Manager's device-interfaces: 4.08 ends at 23, 5.15 at 35; 4 and 14 are no
feature on any); `Wire.feature("CLU…", n)` past `FEATURES_ALL` (17) asks get(17) first when
om.lua has no firmware: one get(17) in flight per CLU, and a CLU that did not answer is not asked
again for `FIRMWARE_RETRY_SECONDS` (its reads are refused meanwhile). A raw script
(`clu:execute(0, "CLU…:get(n)")`) is outside this check. User features (`"name"` entries, #309)
are names, not versioned.
Feature 0 is Source (the sensor binding), so a thermostat must never be exposed as a switch:
TypeMap makes `THERMOSTAT` a `climate`, and `ExposedHandle:setValue` on a climate calls
`setSetpoint`, never `set(0)`.

`EventScheduler` (class 43, a CLU's own object, newer firmware only; `RemoteEventScheduler`): features
0 RuleList (text `{{id, state, "rule"},...}`), 1 CurrentRule (for a minute, then `N\A`), 2 NextRule,
3 RuleCount, 4 RuleAvailableCount, 5 State (settable); execute 0 Start, 1 Stop, 2 AddRule(text),
3 DeleteRule(id), 4 GetRule, 5 EnableRule, 6 DisableRule. Rule ids 1-16. Method 9 (delete all) is
off in the definition: never send it. After a change the list is read again with `get(0)` in the
background (`refresh`), never from a plugin's call (it has no clu permission): reads start on a timer.

`Scheduler` (class 16, a CLU's own object; `RemoteScheduler`): features 0 Data (the plan, settable),
1 State, 2 Value, 3 Min, 4 Max; execute 0 Start, 1 Stop; set 0 the plan. Data as Object Manager's
editor writes it: 7 days (0 Sunday) x 96 quarter-hours, two base-90 digits a slot (0-8099), then the
scale `+00:kk` (value = code / k) or `+00*kk`; 1350 characters, so `set(0, Data)` fits one packet
(about 1370 bytes of script) and the answer to `get(0)` stays under 2047. Subscribe only 2 and 1,
never 0; `_lacksFeature` refuses 5 and up. A write first reads Data again and goes only onto the plan it
was made on; a second edit before the read-back is a conflict (409). A save names all 7 days; how it
ended is `_lastWrite` (the tile's `write`), as the action answers before the write. Min or Max that
does not read back as itself is not offered. `CLU_REMOTE:executeAsync` returns false when nothing was
sent (no sender): no answer comes, so a chain of reads must end there. The decoded plan is `_decoded`:
an object field `_plan` is RemoteSubscription's firmware hook (a method). Unchecked on a CLU.

`PresenceSensor` (class 40, `PRE…`, Z-Wave CLUs only; `RemotePresenceSensor`): the value is feature 2
PresenceDetected, not 0 (Timeout). v1 ends at feature 3, v2 adds 4 DetectionDelay, 5 Locked, 6 Mode, so
only 0-3 are read. Events 2 and 3 mean different things in v1 and v2: follow the feature, not events.
Kept only on a CLU Z-Wave (FwType 3 HwType 0x13, or 4/0), as no other CLU has the class. Not checked on hardware.

### A thermostat in Home Assistant (`climate`, #61)
An object is a thermostat when it has `getValue` (temperature), `getTarget` and `setSetpoint`;
`getState`, `CHANGE_EVENTS`, `start`/`stop`, `getMode` with `setMode` and `MODES` (the modes
`setMode` takes), and `heatUp(delta, minutes)` are optional. Decisions, kept by HomeKit (#62) too:
both take the mode from `ExposedObjects.climateMode`, the range from the expose options:
- `exposeRegistry()` and `group:expose()` without a type leave climates out (`explicitOnly` in
  the capabilities): only `expose(th)` shows one, writable unless `readonly`. It is heating, so an
  update must not hand it to every integration: `grenton.exposeThermostats` (the Grenton page, off by
  default, `__go_expose_thermostats`) lets `exposeRegistry()` take a CLU's one (`_exposeWhenOn`), as
  writable as a switch; never a `VirtualThermostat`, never `group:expose()`. Exposing subscribes nothing new and sends nothing to the
  CLU (`TestHAClimateExposeSubscribesNothingNew`); subscribing a thermostat can reset an old CLU (#67).
- `hvac_mode`: `off` when `getState()` is 0, otherwise `cool` when the optional
  `getDirection()` says so (VirtualThermostat), else `heat` (ControlDirection, feature 7, is not
  subscribed). HA sets it (`mode/set`, announced with `start`/`stop`): `off` calls `stop()`, the
  mode when on `start()`. HomeKit still only shows it.
- Mode as an HA preset (`ExposedObjects.climatePreset`/`climatePresets`): 0 set point is HA's
  `none`, 1 holiday `away`, 2 auto `schedule`, 3 heat-up `boost`. Presets are announced when the
  object has `setMode` and 0 in `MODES` (it can go back); `boost` with `heatUp`, unless the expose
  option `boost = false` (`boost = { delta, minutes }`, default 2 °C for 60 min). A preset is
  published only when it is announced: a heat-up with `boost = false` publishes none. A preset does
  not start a stopped thermostat (HA has `hvac_mode` for that; the dashboard's switch does).
- `RemoteThermostat`'s `start`/`stop`/`setMode`/`heatUp` show the new state and mode at once, as
  `setSetpoint` shows the set point; the CLU's next report or renewal answer has the last word.
  To set point: HolidayModeStop and AutoModeStop; to auto: HolidayModeStop and AutoModeStart (holiday
  may outrank auto on the CLU). The CLU has no stop for a heat-up, and neither the other modes nor
  Stop/Start end it (seen on a CLU 05.17.06): from mode 3, `setMode` first sends HeatUp(0 °C, 1 min)
  (`HEAT_UP_END`), which replaces it and ends it a minute later (seen there too).
  Their commands go one per `SEND_SPACING_MS` (per CLU queue in `_send`), also those of different
  thermostats: a CLU drops a burst, and one HA scene switches a whole house
  (`TestRemoteThermostatWholeHouseIsSpaced`). A newer command of the same kind (state, mode)
  replaces the thermostat's waiting ones, never a waiting heat-up end. A set point goes at once.
  Verified on one CLU (05.17.06, Thermostat v2); v1 is not.
- Matter's SystemMode calls `start`/`stop` of any climate that has them (`mt.active` in
  `pkg/matter/lua/command.lua`), so it switches a Grenton thermostat off too; read-only refuses it.
- A read-only climate (expose option or access level) announces no command topic and refuses every
  command on the handle (`setValue`, `setClimateMode`, `setClimatePreset`) and in `HACommands`.
- `mode/set` and `preset_mode/set` go through `onCommand` in `HACommands.setup`, as every `/set`:
  a retained one runs nothing (#416), or a retained `off` would stop the heating at every subscribe.
  A new command topic subscribes with `onCommand` too (`TestContract_HA_RetainedClimateCommandIgnored`).
- The target shown is `getTarget()` as the CLU reports it, never the value just sent: in holiday
  or auto mode a set point does not change the target. A target from HA is clamped to `min`/`max`
  of the expose options (default 5..35).
- A renewal answer older than a set point can carry the old PointValue and TargetTemp
  (`applyRenewAnswer` skips only objects that published their value). HA keeps showing the
  reported target, so at worst the old one comes back until the next report or renewal (TTL/2).
Contract: `ha_exposed_climate_test.go`, `ha_climate_modes_test.go`, `ha_climate_readonly_test.go`.

### `onChange` is not a reading
`onChange` fires on a change only, and a Remote object's first report (old value nil) fires
nothing. `VirtualThermostat` counts a change as a reading (`staleAfter` is time without one) and
picks the first report up on its tick; a value present when it is created (VirtualNumber's
default 0, a value kept over a reload) does not count. A change the source's expose `filter` swallows
fires no `onChange`, so the tick also takes `_rawChanges` (counted in `updateState` before the filter). Contract: `virtual_thermostat_test.go`.
Before a Lua state goes away (reload, `RunLoop` stop, `Close` before the loop ran) Go calls
the internal `__vclu_release_thermostats()` (`releaseOutputs` in `history.go`), before MQTT and the other
managers close; a Grenton command opens its own UDP socket, so `Server.Stop` closing
`commandConn` first does not stop it. Contract: `virtual_thermostat_release_test.go`.
`expose():maxOn` (`core/OutputGuard.lua`) is not released there on purpose: a reload must not
stop a running pump. Its start is in `persist("outputguard")`; the new state goes on from it.
Contract: `expose_maxon_test.go`.
A timed `RemoteSwitch:switchOn(ms)` leaves an expected switch-off (`StateChange.expectLater`);
`VirtualThermostat`'s `lease` renews with it and forgets that right after, or a change from Grenton
near the lease's end would be recorded as vCLU's. Contract: `virtual_thermostat_lease_test.go`.

### Smart Panel (SMART_PANEL_FM_4)
Indices from the Object Manager definition, fv05 and fv07. PANEL (class 29) execute: 0 SwitchOnDisplay,
2 ClearScreen, 3 PrintText(x, y, text, font 1-3), 4 DrawLine, 5 DrawPoint, 6 DrawIcon(x, y, file),
7 DisplayContent, 20 PrintFloat, 21 SetBeep(freq, ms, volume, 0), 22 SetPageNr, 30 DrawBox (fv05 on),
31 StartCleaningMode (fv07 only); features 13 BuzzerValue, 20 PageControlMode; events
0-3 gestures, 4 OnProximityDetect, 6 OnDisplayOn. PANEL_BUTTON (class 30, 16 = 4 buttons × 4 pages)
execute 1 LedSwitchOn, 2 LedSwitchOff, 3 SetLabel; events 3 OnShortPress, 4 OnLongPress, 5 OnHold,
6 OnClick. Screen 128 × 64, text up to 15 characters. PANEL_PAGE (class 19) is Grenton's own page
and is not imported.

Measured on a Smart Panel WiFi (its own CLU, `GATE:new` in om.lua, Gate firmware 1.0.2, panel
module fv05) on 2026-10-18:
- The CLU runs **one expression per message**: two statements side by side run nothing. `RemotePanel`
  wraps every message in `(function() ... end)()`. Messages of 337 characters went through whole;
  `RemotePanel.MAX_MESSAGE` is 300. A frame of 14 DrawLine calls in two messages 150 ms apart arrived.
- `PrintText`: y is the top of the text; font 1 is 10 px high (capitals), font 2 14 px, font 3 28 px.
  Every letter gets a black cell behind it, so text does not invert and nothing draws on top of it.
  The fonts are proportional and keep leading spaces: a row of 128 px holds 16 digits in font 1 and
  13 in font 2. In font 1 most digits and capitals take 8 px; from a photo of a test screen: 1 and
  F 7, % 9, `.` `[` `]` 4, a space about 6 (`Panel.layout.narrow`, used to right-align values). Place a column by x (the menu cursor `>` is drawn on its own at
  x 0, the label at `Panel.layout.indent`), never by padding with spaces. Text past the right edge is
  cut, and a glyph at y 0 or at the bottom row loses a pixel or two.
- `DrawBox` (30) draws nothing, with (x, y, w, h, color) and with end coordinates alike; it is not in
  fv04 (the bus panels). `DrawLine` and `ClearScreen` work; a frame needs `DisplayContent` at the end.
- Buttons: OnClick does not fire after a long press, so OnClick and OnLongPress are enough.
  The OnClick configured in Object Manager tends to pass the button's id as the first argument of `click()`, so
  `RemotePanel.click` accepts a panel or one of its buttons. The Gate sends the call as broadcast and
  unicast in turn; every press arrived (4 presses in 1.5 s).
- `DrawIcon` (6) draws the panel's own `.bmp` files (64 × 32, arrows 16 × 16) by name without the
  extension.
- Not yet measured: gestures, OnHold, the proximity range, the width of font 3, which button sits in
  which corner.
A frame is several calls in one script, so keep each message under `RemotePanel.MAX_MESSAGE` and
spaced by `SPACING_MS`; the CLU drops bursts.

### GATE Alarm (#214)
A GATE Alarm (om.lua FwType 00000002, HwType 00000012; an HTTP GATE has the same HwType, a
Smart Panel WiFi the same FwType) declares its Satel and Jablotron objects as GATE objects
(`SAT0001 = GATE:new(100, "SAT0001")`); `runtime/objects/RemoteGateAlarm.lua` has their numbers.
Grenton's SatelZone is a Satel partition and its SatelInput a Satel zone, so these classes are
`RemoteGate*`, never the Satel integration's names. Their guards (disarm, secret features) sit
in `RemoteObject`'s `get`/`set`/`execute` (a guard given once by `RemoteObject._setGuard`, kept
out of reach of scripts with its own copy of the tables), and Wire asks `RemoteObject.refusal` for
a read it sends past the proxy; a new way to send a script for an object must ask it too.

### GATE MODBUS
A GATE MODBUS (om.lua FwType 00000001, HwType 00000012) declares its Modbus registers as GATE
objects (`MOD0001 = GATE:new(203, "MOD0001")`, classes 200, 201, 203, 205; 202, 204, 206 are the
GATE as a slave or server and are not registered). The parser gives each a kind from its
settings (register type, access): `RemoteGateModbusSensor`, `...BinarySensor`, `...Switch`,
`...Number` in `runtime/objects/RemoteGateModbus.lua`, which has the feature numbers per class.
The value feature differs between classes, so the class is the last argument of `new`. The guard
reads only the value and error features (a CLU resets when asked for a feature it has not) and
writes only the value of a switch or number; `StripGateSettings` keeps these objects' settings.

### User features (#281)
A user feature picked on the Grenton page is a `RemoteFeature` (`runtime/objects/`) at
`CLU<serial>.<name>`, made by `runtime/grenton/protocol/RemoteFeatures.lua`. It is subscribed with
the CLU's objects: in `SYSTEM:clientRegister` its entry is the quoted name (`{{DOU0001, 0},
"ha_test"}`), as Object Manager sends it, in the same sessions, renewals and batches.
Measured on 2026-11-28 on two CLUs (5.15 and CLU220000592): the answer and pushes carry numbers
bare, booleans as `true`/`false`, texts quoted, and a name the CLU does not have as `nil`, with
no reset and the session going on for its other entries; a change is pushed about 1 s later.
CLU220000592 ends a report with `\n\r` and does not answer `clientDestroy` (destroy is
fire-and-forget). So a report's parsers (`parseValues` here, `parseClientReportValues` in
`pkg/server`) skip commas inside quotes and keep a text quoted and `nil` as the word, so every
entry keeps its place; `RemoteFeature:fromFeature` unquotes. The objects are made after the
proxy files (`LoadProxyFiles` calls `RemoteFeatures.attach()`), as the Sync config arrives
before the CLUs exist. `setValue` writes with `setVar`, at most `MAX_VALUE` bytes of text.
A session's clientRegister is cut at `RemoteSubscription.MAX_SCRIPT` bytes as well as at
`batchSize`; its answer, though, must fit the CLU's 2047 characters, which many long text
features in one session can pass (untested: a longer answer comes empty).
Contract: `remote_features_test.go`.

`CLU:bind` (#235) is `bind(obj, feature, { oneWay = true })` plus a write again whenever the CLU
reports another value: a restart or an OM configuration shows only as the next report or renewal
answer (nothing else tells Lua), so a bound feature must be subscribed (one bind adds after
the start is, by `RemoteFeatures.resubscribeSoon`). Its writes go through a
per-CLU queue (`_writeBound`, one message per `BIND_FLUSH_MS`), since a restart puts every bound
feature back at once and the CLU drops bursts. A virtual object at its default (`_seeded == false` and
never set, `_set`; a reload without persist) is not written: the CLU's value seeds it, except
with `map`. `_set` is separate so a set to the default is no meter reading. Contract: `remote_clu_bind_test.go`.

### Does the CLU answer (#418)
`CLU_REMOTE:_answered()` (any reply, report, renewal answer, poll) and `_unreachable()` (a missed
renewal, poll or firmware answer) keep `_available`; a change is StateBus `availability_changed`.
One lost UDP answer must not flap HA and HomeKit: offline takes `OFFLINE_MISSES` misses in a row
and `OFFLINE_SECONDS` since the last answer (`_unreachable(true)` only for a send that failed here).
A renewal is fire-and-forget, so an unplugged CLU shows only as a renewal still unanswered at the
next one with nothing else heard since (`refresh`: `sub.renewMarks` and `clu._answers`). A new
path that reads a CLU's answer calls `_answered()`. Contract: `clu_availability_test.go`.

### Untested on hardware
`RemoteLight` (dimmer), `RemoteLedChannel`, the colour of `RemoteRGBLight`, `RemoteCover` (roller) and
`RemoteGateAlarm` (GATE Alarm), `RemoteGateModbus` (GATE MODBUS), `RemoteFeature` (user features) and `CLU_REMOTE:bind` follow the documentation, not a real module. Say so in the PR when you change them; a hardware report is welcome.

## runtime/integrations: Home Assistant, MQTT, HTTP

### Read-only and hidden must hold on commands, not only in discovery
Discovery and command handling are separate paths. An object hidden from an integration must also
refuse a command sent to its topic. Check access where the command executes, with the path as the
object is registered, and add a test that sends the command. Contract: `pkg/lua/access_*_test.go`,
`pkg/lua/ha_*readonly_test.go`.

### Discovery again after a reconnect (#434)
The republish goes out `REPUBLISH_BATCH` (25) objects every `REPUBLISH_BATCH_MS` (100): a thousand
configs at once, while HA was busy with its own resubscribe, kept it from answering its broker, so
it reconnected, said `online` again and got the next burst (a loop seen on a real house). A
request while one runs joins it; a drop stops it and the next connect asks again.
`hookReconnect` in `StatePublisher.lua` hooks the default client once per Lua state: a connect
after a drop, or a non-retained `online` on `homeassistant/status`, publishes the exposed objects
once after 1-5 s, at most once per `REPUBLISH_INTERVAL_MS`, without `reconcile` (that is the
panel's `refresh()`). Only a connect event within `SKIP_CONNECT_MS` of a setup that found the link
open (read before its first publish) is skipped. HA listens through `onMessage` + `MQTT:_listen`,
so a module's `subscribe`/`unsubscribe` of that topic does not take it. paho's `IsConnected` is
true while a connect is still retrying, so `MQTTManager.IsConnected` and `Stats` ask
`IsConnectionOpen`. Contract: `pkg/lua/ha_rediscovery_test.go`.

### A write through the generic path skips an object's own methods
`ExposedHandle:setValue` ends in `obj:set(0, v)` (`runtime/core/ExposedObjects.lua`). Objects whose real
action is a method (a dimmer's `setBrightness`, a cover's `setPosition`, Satel arming) need that
method called. Map the command to the method when the object has one.

### Meter types: power, energy, voltage, current
Read-only HA sensors whose `device_class` is the type and `state_class` comes from
`METER_STATE_CLASS` in `StatePublisher.lua` (`total_increasing` for energy); the unit is the
expose option, else the object's (`VirtualNumber:getMeta`), else W/kWh/V/A, and must be one of
`units` in the capabilities. The value is never converted. HomeKit leaves them out, like `number`. An `energy` object at
its default (`VirtualObject._seeded == false`) is not published: 0 after a restart is a meter
reset to HA.
Contract: `pkg/lua/expose_energy_test.go`.

### Click: an event, not a state
`click` listens to the source's named events (`TypeMap.clickEvents`: OnClick, OnDoubleClick,
OnLongPress), hooked once per object in `expose()`; a press goes to StateBus as `clicked`, never
as `state_changed`. The source's own value changes still are state changes with type `click`:
the HomeKit hook in `bootstrap_go.lua` skips them and `publishExposedState` publishes nothing
for a click, or a DIN going 1 would be taken for a press. The HA event is not retained.
Contract: `pkg/lua/expose_click_test.go`, `pkg/homekit/click_test.go`.

### Scales
Home Assistant sends brightness 0..100 (`brightness_scale`); a dimmer's value is 0..1; an on/off
light has no brightness at all. See `runtime/integrations/homeassistant/Commands.lua`.

## Notify: senders, channels, routes (decision 0006)
`runtime/core/Notify.lua` keeps the channels and the code's routes and tells Go after every change
(`__go_notify_registry`); Go keeps the page's routes and mutes and answers per notification
(`__go_notify_plan`: the page's route if set, muted). Lua resolves page, code, then default; one
resolver, so the draft sandbox (no plan, `__sandbox_notify` reports instead of sending) and
production agree. `JSON.encode({})` gives `[]`, which Go refuses as an object: Go reads Lua's
tables with `notify.unmarshalLua`, and a request whose fields may all be nil keeps one always set
(`priority`). Contract: `notify_routes_test.go`.
