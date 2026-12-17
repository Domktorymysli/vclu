# #418: An unknown state is never shown as off

- **Type:** bug
- **Area:** homekit
- **Size:** L
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** Grenton CLU (unplug its network cable to check offline)

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A value vclu does not know (before the first report, or with its CLU unreachable) is shown as unknown or not responding in HomeKit, Home Assistant, dashboards, panels and MCP, never as off, 0, closed or 0 °C.

## Context
Objects keep "unknown" as `nil` (`RemoteObject` `_lastState`, `applyValue` ignores nil), and HA, the
cloud and MCP mostly respect it. Some surfaces turn nil into off:

- HomeKit: a nil value leaves hap's default: On = false, CurrentPosition = 0, CurrentTemperature =
  0 °C, ContactSensorState = Detected (`pkg/homekit/accessory_factory.go`). Only the switch answers
  "not responding" (`JsonStatusServiceCommunicationFailure`), and only for values below 0.
  `refreshAllStates` skips an object without a state, so the default stays.
  `bootstrap_go.lua` sends `tonumber(value) or 0` to `__go_homekit_notify` (Go side `CheckNumber`),
  and `or 0` on colour and climate changes.
- Dashboards: area toggle `isOn(nil)` → false (`Dashboard.lua`); the room tile counts nil as off
  and `dashboard.js` shows "All off" when every item is unknown.
- Panels: `lib/panel.lua` menu toggle and dimmer `getBrightness() or 0`.
- HA: a value below 0 becomes `None` for switch and sensor only; light, dimmer and fan get `OFF`.

Nothing tracks whether a CLU answers. After it drops, every surface keeps the last value with no
sign that it is stale. HA has one availability topic for the whole of vclu (`vclu/status`).

Change:
1. Remove the coercions above; `__go_homekit_notify` takes nil (unknown) as well as a number.
2. HomeKit: every accessory's primary characteristic answers "not responding" while its value is
   unknown (one `ValueRequestFunc` wrapper, generalising the switch's), from start until the first
   value, and again when its CLU is offline.
3. CLU reachability in `CLU_REMOTE`: online on any answer (command reply, report, refresh, poll),
   offline on a failed refresh, a poll run marking it down, or a failed firmware check. Exposed as
   `ExposedHandle:isAvailable()` and a StateBus `availability_changed` event.
4. HA: retained `vclu/clu/<serial>/availability`; discovery lists it next to `vclu/status` with
   `availability_mode: all`. Values below 0 are `None` for every type.
5. Dashboards: an unknown entry has `null` state and `available=false` when its CLU is offline;
   the room tile counts unknown items and shows "unknown" when nothing is known to be on.
6. Panels show an unknown value as "—".
7. MCP `vclu_devices` / `vclu_device_get`: `available` and `last_seen`.

## Files
- `pkg/homekit/accessory_factory.go`, `pkg/homekit/server.go`, `pkg/lua/lua.go` (`__go_homekit_notify`)
- `pkg/lua/runtime/bootstrap_go.lua`
- `pkg/lua/runtime/grenton/protocol/RemoteSubscription.lua`, `.../CLU_REMOTE.lua`, `pkg/lua/runtime/core/ExposedObjects.lua`
- `pkg/lua/runtime/integrations/homeassistant/StatePublisher.lua`
- `pkg/lua/runtime/core/Dashboard.lua`, `web/static/js/dashboard.js`, `pkg/lua/runtime/lib/panel.lua`
- `pkg/lua/runtime/integrations/mcp/MCP.lua`, `pkg/mcp/device_provider.go`

## Acceptance criteria
- [ ] HomeKit: for each accessory type, a nil value answers not responding, not the default (`TestNilValueNoResponse`, table like `TestSwitchUnknownValueNoResponse`); a later value clears it.
- [ ] A refresh failure marks the CLU offline and its objects unavailable; the next answer marks them available (`TestCluOfflineMarksUnavailable`).
- [ ] HA: per-CLU availability published retained and listed in discovery; `-1` on a light is `None` (`TestHAUnknownNotOff`, `TestHAPerCluAvailability`).
- [ ] Dashboard: area toggle of an unknown object is `null`, a room of unknown items is not "All off" (`TestDashboardAreaUnknownNotOff`).
- [ ] MCP device answer has `state: null` and `available` for an unknown object.
- [ ] No `or 0` / `or false` on a value left in the files above, except Virtual objects seeded in `_setup`.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0418-unknown-is-not-off.md`.

## Contract impact
HomeKit and HA behaviour (an unknown accessory is not responding instead of off), HA discovery gains
an availability topic, MCP device answers gain two fields. No decision record.
