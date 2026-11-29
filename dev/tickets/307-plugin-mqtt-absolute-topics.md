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

## Assumptions
- One shared MQTT client (the built-in `MQTT`) serves all plugins; its prefix is the only one.
- Builds on #304 (PR #306): the sandbox keeps one entry per topic (`mqttEntry`) with several
  callbacks; the entry gets a field saying the topic is absolute.

## Proposal (to review)
1. **Declaration.** One switch in the plugin's MQTT permission:
   `"mqtt": {"subscribe": [...], "publish": [...], "prefix": false}`. `false`: the plugin's topics
   are used as written; missing or `true`: today's behaviour. API 2 only; on API 1 the key is
   ignored with a log line. One switch is enough for the integrations seen so far; per-topic
   marking is left out.
2. **What the permission shows.** With `"prefix": false` the install dialog and the plugins page
   show the filters as full topics, marked as such (for example "subscribe zigbee2mqtt/# (full
   topic, without the MQTT prefix)"). Without the key and with a prefix set, the page shows the
   effective topic (`grenton/zigbee2mqtt/#`).
3. **Grant.** The grant records the key next to the lists (`MQTTGrant`), so a later change of the
   client's prefix does not change what was allowed. A missing key in an existing grant means
   "with the prefix". Adding the key or setting it to `false` in an update widens the request and
   waits for the user, like a new topic. Removing it (back to the prefix) narrows the request and
   applies without waiting.
4. **Runtime.** The sandbox hands absolute topics to the client without the prefix, through an
   internal client call that skips `_applyPrefix`, not a public option on `MQTT:subscribe`.
5. **Ownership of full topics.** Ownership (`mqttHolder`) is decided on the full topic. A
   plugin's absolute topic and a module's prefixed one that end up as the same full topic are the
   same subscription: the existing rule applies and the second one is refused ("subscribed
   already"), as for two relative topics today.
6. **Prefix boundary.** `_applyPrefix` today checks the prefix as a plain string start, so with
   prefix `grenton` a topic `grentonic/x` counts as already prefixed. Decision: fix it to match
   only `grenton` itself or `grenton/...` (a level boundary), in this ticket, before the plugins
   page shows effective topics. Modules relying on the old match are unlikely; the changelog
   mentions it.
7. **Topics under the client's prefix.** Publishing under the client's prefix (where vclu
   publishes the objects it exposes and their commands) stays outside what a plugin with
   `"prefix": false` may publish, whatever its filters say (`#` included); a later, separate and
   explicit permission may allow it. Subscribing there follows the plugin's filters as today.
8. **Home Assistant discovery of vclu.** The discovery topics vclu publishes for its own exposed
   objects (`homeassistant/<component>/<vclu node>/...`) are not publishable by a plugin, and a
   plugin's retained message cannot replace them. Reading other devices' announcements stays
   possible within the plugin's filters.
9. **Own messages.** A plugin subscribed to a filter that covers what it publishes (`#`) gets its
   own messages and retained ones back, as any MQTT client does; the sandbox does not filter them.
10. **Existing plugins.** Nothing changes for a plugin without the key: its topics keep the
    prefix and its grant stays valid.

## Questions for the review
- Is the level-boundary fix of `_applyPrefix` (point 6) safe for modules, or should it be opt-in?
- Exactly which topics count as "under the client's prefix" and "vclu's discovery" for points 7
  and 8 when the prefix is empty (the rule then reduces to vclu's discovery topics and state topics).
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
- [ ] A plugin's absolute topic equal to a module's prefixed full topic is refused as
      "subscribed already" (test).
- [ ] With prefix `grenton`, `grentonic/x` gets the prefix and `grenton/x` does not (test).
- [ ] A plugin with `"prefix": false` and publish filter `#` cannot publish under the client's
      prefix nor on vclu's discovery topics; publishing elsewhere works (test).
- [ ] Grants: an existing grant without the key means the prefix; an update adding the key or
      setting `false` waits for the user; an update removing it applies without waiting (tests in
      `pkg/plugins`).
- [ ] The install dialog and the plugins page show full topics as such, and effective topics
      with a prefix.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/307-plugin-mqtt-absolute-topics.md`.

## Contract impact
Plugin permissions (`plugin.json`, grants in `.vclu.json`) and what the user is asked to allow:
a new optional key that widens what a plugin can reach. Needs a decision record if the review
asks for one; existing plugins and grants stay valid.
