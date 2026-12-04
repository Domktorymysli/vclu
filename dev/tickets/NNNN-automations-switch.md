# #NNNN: Automations: one switch for the home, and who may write them

- **Type:** feature
- **Area:** access-control
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
The user turns automations on or off for the home in the panel, and chooses which sources may
write them: each MCP bot on its own, and the cloud app as a whole.

## Context
What exists today:

- `automations.disabled` in `.vclu.json` stops the engine (`cmd/vclu/automations.go`). It has no
  place in the panel, and a missing key means "on".
- "Pause all" (`Engine.PauseAll`) is a brake for a while. It stays as it is.
- Which devices an automation may touch is decided by the Automations column on the Access page
  and `expose(...):automations()`. That stays as it is too.
- Who may write them is not decided anywhere. Every bot with a key gets the four automation
  tools. Every member of the home may use the app, unless the owner narrowed it with the roles in
  the cloud app settings.

The levels, each one narrowing the one before:

1. **The home switch.** Off means the feature is not there. The engine does not run, bots do not
   get the automation tools, and hello does not offer `CapAutomations`. The panel page shows only
   the switch. Files stay on disk. Turning it on or off takes effect without a vclu restart, and
   the cloud learns about it at once.
2. **Sources.**
   - The panel and the editor are always allowed (that is the admin).
   - Each MCP bot has a setting next to Dev Mode and Exec Mode: `off`, `on` or `only`.
     - `only` gives the bot the automation tools plus reading devices (`vclu_devices`,
       `vclu_device_get`, `vclu_device_history`, and the device and docs resources). It does not
       get device control, scenes, app actions, the dev tools, files, notes or incidents, and
       Dev Mode and Exec Mode are greyed out for it.
     - What its automations may touch is still bounded by its profiles.
   - The cloud app has one setting: on or off. Which members may write is chosen in the app (the
     cloud keeps those roles), not here.
3. **Devices:** no change.
4. **The author's own access:** no change.

Taking a source's right away moves its automations to `no_access` (like an author who left the
home). It does not delete them, and they come back on their own once the right is given back,
like an automation whose device is opened again.

Defaults:

- A new install starts with the switch off, the app off and new bots `off`.
- On upgrade, if `automations/` holds any automation, the switch and the app are on and existing
  bots are `on`, so nothing that runs today stops.
- The choice is written to `.vclu.json`, so a missing key is decided once and never flips again.
  `disabled: true` from an older config means off.

## Files
- `pkg/config/config.go` (`VCLUAutomationsConfig`, `MCPBot`), `cmd/vclu/automations.go`, `cmd/vclu/main.go`
- `pkg/automation` (stop, and `no_access` for an author whose source is off)
- `pkg/mcp/server.go`, `pkg/mcp/tool_automations.go` (tools per bot)
- `pkg/web/handle_web_automations.go`, `pkg/web/handle_web_mcp.go`, `pkg/web/tunnel_automations.go`, the panel templates and `i18n`
- `pkg/cloud/proto/automations.go`, `pkg/cloud/AGENTS.md` (the protocol's section 7b lives in the cloud's repo)

## Acceptance criteria
- [ ] With the switch off, the engine is stopped, `tools/list` has no automation tool, the tunnel answers `off`, and hello has no `CapAutomations`. Turning it on brings all of them back without a restart.
- [ ] Upgrade: a config without the key and an `automations/` dir with a file gives on, written to the config; an empty dir gives off.
- [ ] A bot set to `off` gets no automation tools. A bot set to `only` gets the automation and read tools only, and a call to `vclu_device_set` or a read of `vclu://files/...` is refused even when its profile allows it.
- [ ] With the app off, the tunnel refuses put, and a patch other than turning one's own off, with a new error `not_allowed` (403). It still serves the list, which carries `app_off` (missing from older vclu means allowed).
- [ ] Turning a source off moves its automations to `no_access`; allowed again, they run again.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/NNNN-automations-switch.md`.

## Contract impact
- `.vclu.json`: a new key `automations.app` and a bot field `automations`. The meaning of a missing `automations` section changes (see Defaults).
- The cloud protocol, section 7b: the error `not_allowed` and the field `app_off`, both additive.
- MCP: the tool list depends on the bot's setting.
- The defaults: `dev/decisions/0003-automations-switch.md`.
