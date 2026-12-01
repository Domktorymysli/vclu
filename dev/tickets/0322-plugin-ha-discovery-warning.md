# #322: Warn when a plugin reads every device's Home Assistant announcements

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
The install dialog says plainly when a plugin reads the Home Assistant discovery announcements
of every device on the MQTT broker, so the user knows it sees their names, rooms and topics.

## Context
A plugin that learns its devices from their Home Assistant announcements (`@vclu/boneio`)
subscribes `homeassistant/+/+/+/config`: an announcement's topic says nothing about the device,
so it gets those of Zigbee2MQTT, Tasmota and the others too. It reads them only: controlling
another device needs a publish grant on its topics, and sending them out the internet
permission, which `mqtt_internet` already warns about.

A grant narrowed to the announcements of the plugin's own devices was written and set aside: a
lot of code for a read-only risk, while it is open whether boneIO stays a plugin.

## Decisions
- `Permissions.Warnings()` adds `mqtt_discovery_all` when an mqtt subscribe filter covers
  `homeassistant/+/+/config` or `homeassistant/+/+/+/config`, or the plugin asks for any topic.
- Only the default prefix `homeassistant`.

## Files
- `pkg/plugins/manifest.go`, `pkg/plugins/manifest_test.go`
- `web/locales/pl.json`, `web/locales/en.json`, `web/templates/plugins.html`

## Acceptance criteria
- [ ] `homeassistant/+/+/+/config`, `homeassistant/#`, `#` and any topic are warned about;
      `boneio/#` and `homeassistant/light/+/+/config` are not (`TestMQTTDiscoveryAllWarning`).
- [ ] The dialog shows the sentence in Polish and English.
- [ ] `go test ./...` passes.
- [ ] A changelog entry in `changelog.d/0322-plugin-ha-discovery-warning.md`.

## Contract impact
None: one more warning in the install dialog.
