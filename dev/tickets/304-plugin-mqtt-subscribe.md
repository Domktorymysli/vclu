# #304: Several MQTT callbacks per topic, and the broker connection state, for plugins

- **Type:** feature
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A plugin subscribes several callbacks to one MQTT topic and unsubscribes each on its own, and
knows whether vclu's MQTT client is connected to the broker.

## Context
- Plugins for MQTT integrations (Tasmota, Zigbee2MQTT, devices announcing themselves through
  Home Assistant discovery) feed many objects from one topic: one JSON message, dozens of fields.
  Today `plugin:mqttSubscribe` holds one callback per topic (a second call replaces it), so each
  such plugin keeps its own listener table.
- The shared client (`pkg/lua/runtime/integrations/mqtt/MqttClient.lua`) keeps one callback per
  topic in `_subscriptions`; the sandbox (`PluginSandbox.lua`, `api.mqttSubscribe`) refuses a topic
  a module or another plugin holds. `MQTT:onConnect`/`onDisconnect` exist on the client, but a
  plugin on API 2 has no `MQTT` global and nothing tells it the broker is gone, so its objects
  keep the last values.

## What to do
- `plugin:mqttSubscribe(topic, fn)`: the sandbox subscribes the topic once with its own
  dispatcher and calls every callback of the plugin on it; the same function twice is called once;
  a failing callback is logged and does not stop the others. It returns a function that
  unsubscribes that callback (`true`, then `false`); the last one out unsubscribes the topic on
  the client, only while the client still holds the plugin's dispatcher. After cleanup it does nothing.
- API 1's `MQTT:subscribe` and `MQTT:unsubscribe` keep their meaning (replace, remove all).
- `plugin:mqttConnected()` returns the shared client's state; `plugin:onMqttConnection(fn)`
  (chainable, a later call replaces the callback) is called with `true`/`false` once per change;
  `true` comes after the client has sent its subscriptions again (an internal `resubscribed`
  event after `connect`, so modules' `onConnect` keeps its order), no call at registration.
  Both need the `mqtt` permission and fail like the other MQTT calls without it. Cleanup removes
  the hooks from the client.

## Files
- `pkg/lua/runtime/core/PluginSandbox.lua`, `pkg/lua/runtime/core/PluginAPI.lua`
- `pkg/lua/plugin_mqtt_contract_test.go`
- `pkg/plugins/AGENTS.md`, `CONTRIBUTING.md` (contract row), `web/static/js/lua-completions.json`

## Acceptance criteria
- [ ] Two callbacks on one topic both get a message; the broker sees one subscribe and one
      unsubscribe after both are removed (`TestContract_PluginMqttSubscribeSeveralCallbacks`).
- [ ] A callback may unsubscribe itself or another one during delivery; an error in one does not
      stop the next (`TestContract_PluginMqttSubscribeDelivery`).
- [ ] After cleanup the returned function leaves a module's later subscription in place.
- [ ] API 1's `MQTT:subscribe` still replaces (`TestContract_PluginMqttAPI1SubscribeReplaces`).
- [ ] `mqttConnected` / `onMqttConnection` follow connect and disconnect, once per change, and
      are refused without `mqtt`.
- [ ] Existing tests of plugin MQTT topics, grants and cleanup pass unchanged.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/304-plugin-mqtt-subscribe.md`.

## Contract impact
Plugin API (additive): `mqttSubscribe` returns a function and a second callback on a topic is
added instead of replacing the first; two new methods. New contract row "Plugin MQTT".
