# #491: MQTT: a module's subscription made before its client is ready is lost

- **Type:** bug
- **Area:** mqtt
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A subscription a module makes before the built-in client exists takes effect when it connects, and the start logs no false "subscribe ... failed".

## Context
Modules load before `connectMQTT` (`pkg/server/server.go`), so `MQTT:subscribe` gets "client MQTT
not found"; Lua keeps the topic and subscribes it again on `connect_result` (#177). The quiet path
looked at `_props.connected`, which `MQTT:isConnected()` (HA setup) sets before the queued result
is polled. `connect_result` was sent without blocking, so a full event queue dropped it and the
kept subscriptions were never made.

## Files
- `pkg/lua/mqtt.go`, `pkg/lua/runtime/integrations/mqtt/MqttClient.lua`
- `pkg/lua/mqtt_start_race_test.go`

## Acceptance criteria
- [ ] A module's subscription made before `Reconnect`, with `isConnected()` asked before polling, is on the broker, gets messages and warns nothing (`TestMQTTModuleSubscribeBeforeBuiltInClient`).
- [ ] `connect_result` arrives with a full event queue (`TestMQTTConnectResultNotDroppedWhenQueueFull`).
- [ ] A failure of a topic never stored, or a broker error on a connected client, still warns (`TestMQTTSubscribeBeforeConnectIsQuiet`).
- [ ] `go test ./...` and `go test -race ./pkg/lua` pass; e2e `TestMQTTModuleSubscriptionAfterRestart` passes.
- [ ] A changelog entry in `changelog.d/491-mqtt-subscribe-before-client.md`.

## Contract impact
None.
