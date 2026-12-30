# #426: Plugins: the phone vclu runs on (battery, power loss, SMS, speech) through Termux:API

- **Type:** feature
- **Area:** plugins, sandbox
- **Size:** M
- **Epic:** —
- **Blocked by:** #414 (parts 1 and 2: vclu installed in Termux, DNS working)
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** an arm64 Android phone with a SIM card, Termux and Termux:API from the same source (F-Droid or GitHub)

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
When vclu runs in Termux (#414), a plugin can read the phone's battery and charging state, send
SMS and speak, so a phone that is the only controller in a place (a summer house, a garage)
reports a power or internet loss by SMS on its own battery and LTE.

## Context
- **Where it makes sense.** The plugin sees only the phone vclu runs on. In a home where vclu runs
  on a Pi, a wall tablet is not reached by this; that is the Android app's job, not this ticket's.
  The case here is a phone that is the controller: battery as a UPS, LTE as the uplink, Wi-Fi
  hotspot for Tasmota or Shelly devices over the embedded MQTT broker.
- **Termux:API** is a set of commands that talk to the Termux:API app:
  `termux-battery-status` (JSON: percentage, plugged, status, temperature), `termux-sms-send -n
  <number> <text>`, `termux-tts-speak <text>`. Each takes from a fraction of a second to several
  seconds; none may run on the Lua run loop.
- **Plugins cannot start processes**, and must not get a general one: a plugin with a shell owns
  the host (#190 keeps `shell()` out of `PluginSandbox`). The closest existing pattern is the
  `serial` permission: a Go-side capability (`pkg/lua/plugin_serial.go`), a `Plugin:serialOpen`
  in `core/PluginAPI.lua`, a key in `plugin.json` with a `why` (`pkg/plugins/manifest.go`,
  `grants.go`), the user's consent in the panel.
- **Asynchronous work** has a pattern without #190: `ModbusManager.AsyncRequest`
  (`pkg/lua/modbus.go`) runs on a goroutine and Lua collects the result. Use it, or the #190
  primitive if that is merged first.
- **SMS costs money.** A wrong or hostile plugin sending SMS in a loop is a real bill, so sending
  is its own permission with a hard limit, separate from reading the battery.
- Plugin security changes get a separate review before merge (sandbox, consents, limits).

## Proposal
**Core (`vclu`).**
- `pkg/lua/plugin_phone.go`: a fixed list of operations, each mapped by Go to one Termux:API
  command with arguments Go builds (no string from Lua reaches a shell): `battery`, `sms_send`,
  `speak`. A missing `termux-*` command or Termux:API app gives a clear error, not a hang
  (timeout per call, proposal 15 s).
- Two permissions in `plugin.json`: `"phone": {"why": "..."}` for `battery` and `speak`,
  `"sms": {"why": "...", "per_hour": 10}` for `sms_send`. The limit is enforced in Go per plugin,
  with a hard ceiling (proposal 30 per hour) whatever the manifest says. Both are wide
  permissions in the consent dialog; `sms` names the cost.
- Lua side in `core/PluginAPI.lua`: `plugin:phoneBattery(cb)`, `plugin:smsSend(number, text, cb)`,
  `plugin:speak(text, cb)` (names to match existing plugin API style), all with callbacks.
- MCP sandbox: blocked and listed in `blocked_calls`, with a canned result a test step can
  deliver.
- On a host that is not Termux the operations return "not available" at once.

**Plugin `android` (`vclu-plugins`).**
- Devices made by `create()` in code (as the other plugins do, not from config): battery level
  (%), charging (bool), battery temperature (°C), refreshed every minute and at once when
  charging changes.
- A power-loss signal: charging went from true to false and stayed false for a configurable time
  (proposal 2 min), and back. Exposed as a device value, so automations and notifications use it
  like any other sensor; the plugin does not decide who gets an SMS.
- Actions: send an SMS (number, text), speak (text).
- An example module in the plugin's README: power loss → SMS to one number; charge limit 40–80 %
  through a Tasmota or Shelly plug the phone's charger is in.

## Out of scope
Camera, torch, IR transmit, light sensor, accelerometer, location. Add them by a later PR only
with a scenario that needs them.

## Files
- `pkg/lua/plugin_phone.go` and tests
- `pkg/plugins/manifest.go`, `pkg/plugins/grants.go` (permissions `phone`, `sms`)
- `pkg/lua/runtime/core/PluginAPI.lua`, `core/PluginSandbox.lua`
- `pkg/mcp/sandbox.go`
- web consent dialog strings (pl, en)
- `vclu-plugins`: `plugins/android/`

## Acceptance criteria
- [ ] A contract test: a plugin without `phone` or `sms` gets a permission error; with them, the
      calls reach a fake Termux:API command and the callback gets the parsed result.
- [ ] The SMS limit holds per plugin and the hard ceiling holds over a manifest asking for more; a
      test.
- [ ] No Lua string reaches a shell: arguments are passed as an argv list; a test with `;`, `$()`
      and quotes in the text and the number.
- [ ] On the phone: the battery device updates within a minute, unplugging the charger raises the
      power-loss value after the set time, an SMS arrives, the phone speaks.
- [ ] Not Termux: the calls fail at once with "not available".
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/426-plugin-phone.md`.

## Contract impact
Plugin API (two permissions, three functions): a plugin contract, recorded in the plugin API
reference. No change to existing permissions.
