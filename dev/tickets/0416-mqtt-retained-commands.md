# #416: A retained MQTT command is not executed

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
A command left retained on a broker (`.../set`, brightness, position, tilt, target_temp) is ignored, so it does not switch a device again on every reconnect or restart of vclu.

## Context
vclu never publishes commands with retain (discovery sets no `retain`, `MqttClient.lua` defaults to
false), but HA with `retain: true`, Node-RED or `mosquitto_pub -r` can leave one on the broker. The
broker resends retained messages on every SUBSCRIBE: after a reconnect, a Lua reload, and twice per
reconnect (Go re-subscribes in `mqtt.go` Reconnect, Lua again in `connect_result`). vclu then runs
the command each time.

The flag reaches Lua: `mqtt.go` copies `m.Retained()`, `MQTT:_dispatchMessage` calls
`cb(topic, payload, qos, retain)`. It is lost in `Commands.lua` `setup`: all five callbacks and the
StateContext wrapper take `(topic, payload)` only.

Only command topics drop retained messages. State subscribers keep them, retained state is what they
want: `lib/tasmota.lua`, generated Zigbee2MQTT code, user `MQTT:subscribe` (already gets `retain`).

Plugins cannot tell today: `PluginSandbox.lua` wraps the callback as `function(t, payload)`, and the
plugin's own broker connection (`plugin_mqtt.go`) pushes `{data, topic}` only. Pass `qos` and
`retain` through so a plugin that takes commands can make the same decision.

Subscriptions are QoS 0 with clean session, so QoS 1 DUP redelivery does not occur; no time window
after reconnect is needed, the retain flag is exact.

## Files
- `pkg/lua/runtime/integrations/homeassistant/Commands.lua` (`setup`, StateContext wrapper)
- `pkg/lua/runtime/core/PluginSandbox.lua` (`mqttSubscribe` callback, `on.message`), `pkg/lua/plugin_mqtt.go`
- `pkg/lua/mqtt_registry_topics_removed_test.go` (`deliver` gets qos/retain), `pkg/lua/lua_contract_test.go`
- `docs/ai/lua-api-reference.md` (plugin callback arguments)

## Acceptance criteria
- [ ] A retained `/set` for a switch, brightness, position, tilt and target_temp writes nothing and logs one warning; the same message without retain writes (`TestHA_RetainedCommandIgnored`).
- [ ] With the embedded broker: a retained `ON` on an exposed object's `/set`, then a connect and a reconnect, leaves `_writes == 0` (`TestContract_HA_RetainedCommandIgnoredOnResubscribe`).
- [ ] A Tasmota state subscriber still handles a retained message.
- [ ] A plugin `mqttSubscribe` callback and the plugin connection's message event get `qos` and `retain`.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0416-mqtt-retained-commands.md`.

## Contract impact
HA command handling: a retained command stops working (by design). Plugin MQTT callbacks get two
more arguments, nothing removed. No decision record.
