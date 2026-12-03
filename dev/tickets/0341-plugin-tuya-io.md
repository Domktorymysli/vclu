# #341: CRC-32, MQTT to a broker on the internet, UDP listen ports (Tuya)

- **Type:** feature
- **Area:** plugins
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** — (a Tuya device to check by hand)

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A plugin can talk to Tuya: push from its cloud over MQTT on TLS, local discovery by broadcast, and local 3.3 frames with their CRC-32.

## Context
The QR sign-in is `plugin:login` (#288). Tuya's sharing SDK gets the broker (`ssl://m1.tuyaeu.com:8883`), client id, user and password from `/v1.0/m/life/ha/access/config`; devices announce themselves on UDP 6666/6667. `mqtt` is vclu's own broker, `tcp` the local network only, and a plugin UDP socket hears only answers (`pkg/lua/plugin_io.go`, `answer`).

## Files
- `pkg/lua/crypto.go` (`Crypto.crc32`)
- `pkg/lua/plugin_mqtt.go` (new), `pkg/lua/plugin_io.go`, `pkg/lua/plugin_ws.go` (`SetOnPolicy`)
- `pkg/plugins/manifest.go`, `permissions.go`, `grants.go`, `internet.go`, `loader.go`, `pkg/config/config.go` (`udp.listen`)
- `pkg/lua/runtime/core/PluginSandbox.lua`, `PluginAPI.lua`, `PluginHelpers.lua`
- `web/static/js/plugins.js`, `web/templates/plugins.html`, `web/locales/*.json`

## Acceptance criteria
- [ ] `Crypto.crc32("123456789")` is 3421780262 (`TestCryptoCrc32`).
- [ ] `plugin:mqttClient` connects to a listed host over TLS, subscriptions made before it go on connect, messages carry their topic (`TestPluginMQTTClient`).
- [ ] Refused: plain MQTT, a host off the list, a local address before and after DNS, an untrusted certificate, a packet over 1 MiB; a host taken off the list closes it (`TestPluginMQTTClientRefused`, `...ChecksCertificate`, `...ListWithdrawn`, `TestMQTTLimitConn`).
- [ ] A `udp.listen` port binds and hears a device on the local network; a port off the list, vclu's own, 1234/69 or a `clu` socket are refused; this machine and the internet are not heard; the socket closes when its port goes (`TestPluginUDPListen*`).
- [ ] Listen ports are recorded on install, an update adding one waits, a grant from before them allows none (`TestUDPListenPortsInTheGrant`).
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0341-plugin-tuya-io.md`.

## Contract impact
Plugin API 2: a new method (`plugin:mqttClient`), a new field of the `udp` permission (`listen`), a new `Crypto` function; nothing removed. A plugin.json with `listen` is refused by an older vclu as written for a newer one.
