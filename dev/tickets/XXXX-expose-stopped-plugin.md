# #XXXX: A stopped plugin's object fails the whole list of exposed objects

- **Type:** bug
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A module that exposes a plugin's object keeps the rest of the house listed when that plugin
stops (disabled, updated, suspended) until the next reload.

## Context
A module holds a plugin's object as a handle (`PluginSandbox.lua`, `moduleHandle`). Once the
plugin stops, reading any public field of the handle raised `"<id>: stopped"`. The core reads
fields of every exposed object without a pcall (`ExposedObjects:toJSON`: `getBrightness`,
`_satel`, `getColor`), so one stopped plugin failed the whole list: HomeKit's bridge
(`toJSON({homekit = true})`) lost every accessory, and the panel's and MCP's lists failed.

Decisions:
- A field of a stopped plugin's object reads as `nil`; calling its methods still raises
  `stopped`. Nothing of the plugin is reachable after it stops, and every reader of fields in
  the core is covered at once, instead of a pcall at each.
- The exposed object's value is `nil` while its plugin is stopped.

## Files
- `pkg/lua/runtime/core/PluginSandbox.lua`
- `pkg/lua/expose_stopped_plugin_test.go`

## Acceptance criteria
- [ ] After the plugin stops, `ExposedObjects:toJSON()` and `toJSON({homekit = true})` list the
  other objects (`TestExposedPluginObjectAfterThePluginStopped`).
- [ ] A field of the stopped handle is `nil`, a method call raises `stopped` (same test).
- [ ] `go test ./...` and `go test -race ./pkg/lua/...` pass.
- [ ] A changelog entry in `changelog.d/XXXX-expose-stopped-plugin.md`.

## Contract impact
A module reading a field of a stopped plugin's object gets `nil` instead of an error; methods
are unchanged. No decision record.
