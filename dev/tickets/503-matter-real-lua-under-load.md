# #503: Matter: bridge tests on real Lua fail under load

- **Type:** bug
- **Area:** matter
- **Size:** S
- **Epic:** #428
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
The Matter tests on vclu's real Lua pass on a loaded CI runner, and a thermostat, cover or colour light changed in vclu right after a command from Matter shows the newer state in Matter.

## Context
Seen on unrelated PRs (#478, #494, `fix/463-debug-on-request`, `feat/363-notify`, `tickets/1-16-1-reports`), mostly in the `race` job:

- `TestNewTypesOnRealLua`: `read 0x0201/0x001C: context deadline exceeded` (Heat from vclu), and `TestColorCoolingLightSensorOnRealLua` the same for Off from vclu. Not a slow runner: the log is silent for 20 s, the mode never reached Matter. A product bug: `Server.command` queued the state `command.lua` returned (`"ok " .. state`) after `ExecuteAs` returned. A write (SystemMode) is answered at once, so the test (or a module) can change the object in Lua before that: the older state then replaces the newer one in the notifier queue and Matter keeps showing Off (or Cool) until the next change.
- `TestBridgeOnRealLua`: `brightness 50, want 100`. MoveToLevelWithOnOff(127) from off runs `mt.on` (the last brightness, 100 %) and then `mt.level` (50 %); the notifier can show the 100 % after vclu-loom already set level 127, and a MoveToLevel(254) arriving in that moment is no command for the library (the level shown already). Matter settles at 50 % a moment later; the test sent 254 right then.

Both reproduce at once with a short sleep in the notifier (`pkg/matter/server.go`), not by load on a Mac.

Also under -race on #472: `pkg/media` `TestStore_ScaleMissingEnds` timed a minute of image scaling with its own clock; an endless loop is what `go test -timeout` catches.

## Files
- `pkg/matter/lua/command.lua`, `pkg/matter/server.go`
- `pkg/matter/real_lua_test.go`, `pkg/matter/commission_test.go`
- `pkg/media/scaled_test.go`

## Acceptance criteria
- [ ] `command.lua` queues the whole state through `__go_matter_state` on the Lua loop, in order with later changes; `Server.command` no longer queues it afterwards (`TestCommandStateQueuedOnLuaLoop`).
- [ ] `TestBridgeOnRealLua` asks a level other than the 100 % the on shows for a moment; `TestColorCoolingLightSensorOnRealLua` waits for the hue asked while off.
- [ ] `TestStore_ScaleMissingEnds` has no clock of its own.
- [ ] `go test -race ./pkg/matter` passes, also with the notifier slowed down.
- [ ] A changelog entry in `changelog.d/`.

## Contract impact
None. Left for later: `mt.on` from MoveToLevelWithOnOff lights a dimmer at its last brightness before the asked level (a short flash on hardware too).
