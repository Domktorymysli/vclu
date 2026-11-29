# #312: Expose types for meters: power, energy, voltage, current

- **Type:** feature
- **Area:** home-assistant
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A meter exposed as `power`, `energy`, `voltage` or `current` reaches the Home Assistant Energy
dashboard and long-term statistics without device or state classes written by hand.

## Context
Meters from Modbus, Tasmota, inverters are exposed as `number` with a unit; Home Assistant needs
`device_class` and `state_class` for them, which only the passthrough options give today
(`StatePublisher.lua`). HomeKit has no characteristic for power or energy.

Decisions:
- `device_class` is the type; `state_class` is `measurement`, for energy `total_increasing`.
  The `device_class` / `state_class` expose options still win (a meter counting both ways: `total`).
- The unit is the expose option `unit`, else the object's (`VirtualNumber:getMeta().unit`), else
  W, kWh, V, A. Only units Home Assistant takes for the class are allowed (W, kW; kWh, Wh, MWh;
  V, mV, kV; A, mA); another raises at `expose()`. The value is not converted: Home Assistant
  converts between its units itself, and the value stays the same in history and dashboards.
- Read-only: an HA `sensor` with no `command_topic`, and a command to its topic is refused.
  HomeKit leaves them out, like `number`.
- An `energy` virtual object holding only its default (no `initial`, nothing persisted, never
  set) is not published: 0 after a restart and then the total would be a meter reset in HA.

## Files
- `pkg/lua/runtime/core/ExposedObjects.lua`, `pkg/lua/runtime/utils/TypeMap.lua`
- `pkg/lua/runtime/integrations/homeassistant/StatePublisher.lua`
- `pkg/lua/runtime/lib/panel.lua`, `web/locales/`, `pkg/mcp/tools_dev.go`
- `pkg/lua/expose_energy_test.go`, `pkg/homekit/stage1_test.go`
- `docs/ai/examples.md`, `docs/integrating.md`, `pkg/lua/AGENTS.md`

## Acceptance criteria
- [ ] The HA discovery of each type carries `device_class`, `unit_of_measurement`, `state_class`
  and no `command_topic`, under `homeassistant/sensor/` (`TestHADiscoveryMeterTypes`).
- [ ] An energy total is published only after its first value, a command is refused
  (`TestHAEnergyWaitsForReading`, `TestHAMeterRefusesCommand`).
- [ ] A unit Home Assistant does not take is refused (`TestExposeMeterUnitRefused`).
- [ ] A `number` publishes the same discovery as before (`TestHADiscoveryNumberUnchanged`,
  `TestHADiscoveryEnergyClasses`).
- [ ] HomeKit makes no accessory for them (`TestTypesWithoutAccessoryAreLeftOut`).
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0312-expose-energy-types.md`.

## Contract impact
New expose types, so new behaviour for scripts; `number` is unchanged. No decision record.
