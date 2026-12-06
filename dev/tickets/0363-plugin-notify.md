# #363: Plugins: plugin:notify, notifications to the app with a permission

- **Type:** feature
- **Area:** plugins
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A plugin sends a notification to the vclu app without a module, with a permission the user sees.

## Context
Modules call `Cloud.notify` (`core/Cloud.lua`); the plugin sandbox has no `Cloud`. Permissions are declared in plugin.json and shown on install (`pkg/plugins/permissions.go`, `grants.go`).

## Files
- `pkg/plugins/manifest.go`, `permissions.go`, `grants.go`
- `pkg/lua/runtime/core/PluginSandbox.lua`, `PluginAPI.lua`, `Cloud.lua`
- `web/static/js/plugins.js`, `web/templates/plugins.html`, `web/locales/*.json`
- docs: `plugins/api.md`, `plugins/permissions.md`

## Acceptance criteria
- [ ] `plugin:notify{title, body, tag, open}` works with `"notify": {"why": ...}` in plugin.json and is refused without it.
- [ ] Recipients come from the user's setting in the panel (owner by default, or chosen roles); the plugin cannot name recipients.
- [ ] The `Cloud.notify` limits apply; a plugin over them gets an error, other plugins and modules are not affected.
- [ ] Without vclu cloud the call returns false and logs the reason once.
- [ ] An update adding `notify` waits for the user's consent, like other new permissions.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0363-plugin-notify.md`.

## Contract impact
Plugin API 2: a new permission and method; an older vclu refuses a plugin.json with `notify` as written for a newer one.
