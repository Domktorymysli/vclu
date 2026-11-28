# #307: MQTT topics without the client's topic prefix, for plugins

- **Type:** feature
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** review of this specification (see below)
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

> **Needs review before implementation.** This changes what an MQTT permission means: today a
> plugin's topic filters are relative to the client's topic prefix, after this a plugin can ask
> for topics outside it. Agree on the decisions below (and record them in `dev/decisions/` if
> the review says so) before any code is written.

## Goal
A plugin on API 2 that talks to devices on fixed topics (Tasmota `stat/...`, `cmnd/...`,
Zigbee2MQTT `zigbee2mqtt/...`, Home Assistant discovery `homeassistant/...`) receives and sends
on exactly those topics, whatever topic prefix the user set on the MQTT client, and the user sees
those topics when allowing the permission.

## Context
- The shared client applies its prefix (`MQTT:setTopicPrefix`, usually in the user's module) to
  every topic in `subscribe` and `publish` (`MQTT:_applyPrefix` in
  `pkg/lua/runtime/integrations/mqtt/MqttClient.lua`), unless the topic already starts with it.
- The sandbox (`api.mqttSubscribe`/`api.mqttPublish` in `pkg/lua/runtime/core/PluginSandbox.lua`)
  checks the plugin's topic against its allowed filters (`limits.mqttSubscribe`/`mqttPublish`)
  before the prefix is added, then calls the client. So with a prefix `grenton`, a Zigbee2MQTT
  plugin allowed `zigbee2mqtt/#` subscribes `grenton/zigbee2mqtt/#` and gets nothing, without
  an error.
- `lib/tasmota.lua` (a library for modules) only logs a warning in that case; integration
  READMEs tell users to leave the prefix empty.
- Permissions: `"mqtt": {"subscribe": [...], "publish": [...]}` in `plugin.json`
  (`pkg/plugins/permissions.go`), recorded as `MQTTGrant` in `.vclu.json`, shown in the install
  dialog (`Seen.MQTTSubscribe`/`MQTTPublish` in `pkg/plugins/internet.go`) and on the plugins page.

## Proposal (to review)
1. **Declaration.** A new optional key in the plugin's MQTT permission:
   `"mqtt": {"subscribe": [...], "publish": [...], "prefix": false}`. `false` means the plugin's
   topics are used as written; missing or `true` keeps today's behaviour. API 2 only; on API 1
   the key is ignored (with a log line), since API 1 plugins have the `MQTT` global anyway.
   Alternative to decide in review: per-list marking (`"absolute": ["zigbee2mqtt/#"]`) instead of
   one switch. One switch is simpler and matches the integrations seen so far.
2. **What the permission shows.** With `"prefix": false` the install dialog and the plugins page
   show the filters as full topics, with a note that they ignore the client's prefix (for
   example "subscribe zigbee2mqtt/# (full topic, without the MQTT prefix)"). With the prefix
   in use the page may show the effective topic (`grenton/zigbee2mqtt/#`) so the user sees what
   the plugin reaches today.
3. **What changes in the grant.** A plugin that declares `"prefix": false` asks for a different
   thing than the same filters with the prefix: `allowedBy`/`pinGrant` treat a change of the key
   like a widened request, so an update that adds or flips it waits for the user, as a new topic
   does today. The grant records the key next to the lists (`MQTTGrant`), so a later change of the
   client's prefix does not change what was allowed.
4. **Runtime.** The sandbox passes such topics to the client without the prefix: a client call
   that skips `_applyPrefix` (for example an internal `subscribe`/`publish` variant), not a
   public option on `MQTT:subscribe`. The ownership check (`mqttHolder`) compares full topics,
   so a plugin's absolute topic and a module's prefixed one never collide by accident.
5. **Existing plugins.** Nothing changes for a plugin without the key: its topics keep the
   prefix and its grant stays valid. A plugin that wants the new behaviour declares it and goes
   through the permission prompt on update.
6. **Prefix visible to the plugin (optional).** `plugin:mqttTopicPrefix()` for plugins with
   `mqtt`, so a plugin that keeps relative topics can say in its wizard's `discover` why it
   receives nothing. Decide in review whether it is still needed once point 1 exists.

## Questions for the review
- Is one switch enough, or do plugins need relative and absolute topics at once?
- Should a plugin with `"prefix": false` be allowed to publish under the client's prefix
  (where vclu publishes its own exposed objects)? A filter `#` with `"prefix": false` covers
  every topic on the broker, also vclu's own; today such a filter covers only the prefix's subtree.
- Does the plugins page need a warning when a plugin asks for broad full topics (`#`, `+/#`)?

## Files
- `pkg/plugins/permissions.go`, `pkg/plugins/internet.go`, `pkg/config` (`MQTTGrant`)
- `pkg/lua/runtime/core/PluginSandbox.lua`, `pkg/lua/runtime/integrations/mqtt/MqttClient.lua`
- the plugins page (install dialog and permissions view) in `web/`
- `pkg/plugins/AGENTS.md`

## Acceptance criteria
- [ ] The review's decisions are recorded in this file (and in `dev/decisions/` if asked for).
- [ ] With a client prefix `grenton`, a plugin with `"prefix": false` and `zigbee2mqtt/#` receives
      a message on `zigbee2mqtt/lamp` and publishes `zigbee2mqtt/lamp/set` as written (test with
      the Lua client and a fake broker).
- [ ] The same plugin without the key behaves as today (contract test).
- [ ] An update that adds or flips the key waits for the user like a new topic.
- [ ] The install dialog and the plugins page show full topics as such.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/307-plugin-mqtt-absolute-topics.md`.

## Contract impact
Plugin permissions (`plugin.json`, grants in `.vclu.json`) and what the user is asked to allow:
a new optional key that widens what a plugin can reach. Needs a decision record if the review
asks for one; existing plugins and grants stay valid.
