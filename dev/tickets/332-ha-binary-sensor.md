# #332: `expose(obj, "binary_sensor")` is a sensor in Home Assistant

- **Type:** bug
- **Area:** home-assistant
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
An object exposed as `binary_sensor` is a Home Assistant `binary_sensor` with ON/OFF, and the
`sensor` announced for it before is removed.

## Context
`TypeMap.exposeToHA` had no `binary_sensor` key, so `getHAComponent` fell back to `sensor`:
discovery under `homeassistant/sensor/...`, state topic `.../sensor/...`, payload `0`/`1`
(`formatExposedState` did not treat it as binary). Hits every object exposed explicitly as
`binary_sensor` (virtual, Remote*, DIN, plugin objects) and GPIO_DIN, whose registry expose type is
`binary_sensor`. A Grenton DIN exposed as `sensor` was already a `binary_sensor`.
`reconcile()` clears stale components only for registry objects, so the discovery of a
`binary_sensor` also clears the retained `sensor` config and state of its id.

## Files
- `pkg/lua/runtime/utils/TypeMap.lua`
- `pkg/lua/runtime/integrations/homeassistant/StatePublisher.lua`
- `pkg/lua/ha_binary_sensor_test.go`

## Acceptance criteria
- [ ] `go test ./pkg/lua -run TestHAExposeBinarySensor`: discovery under `homeassistant/binary_sensor/`, state ON/OFF, the old `sensor` config and state cleared.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/332-ha-binary-sensor.md`.

## Contract impact
None: HA discovery output for `binary_sensor` changes to what the type promised; other types unchanged.
