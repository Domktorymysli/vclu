# #361: Plugins: small runtime fixes (setTimeout fallback, OM paths, setSecret, lanSubnets)

- **Type:** bug
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
Plugin authors stop working around the timer order, OM path syntax, refreshed tokens and a hardcoded `192.168.1`.

## Context
- `PluginAPI.lua` `Plugin:setTimeout` falls back to the global `setTimeout(delayMs, callback)`; `utils/Helpers.lua` defines `setTimeout(callback, ms)` (and `setInterval` the same way). The sandbox path (`PluginSandbox.lua`, `api.setTimeout(ms, callback)`) is right.
- Object Manager writes paths as `CLU1->DOU0012`; the registry uses `CLU1.DOU0012`.
- Secrets are set by the user only (`pkg/plugins/secrets.go`, `plugin:secret`); a plugin that refreshes a cloud token keeps it in KV.
- Plugins that find devices by id scan a /24 they guess.

## Files
- `pkg/lua/runtime/core/PluginAPI.lua`, `PluginSandbox.lua`, `utils/Helpers.lua`
- the registry's `get` (Lua `_:get` and its Go side)
- `pkg/plugins/secrets.go`, `pkg/lua/plugin_*.go`
- docs: `docs/ai` plugin pages, `content/docs/plugins/api.md` in the docs repo

## Acceptance criteria
- [ ] `Plugin:setTimeout` and `setInterval` call the global helpers with their real argument order; a test runs the fallback path.
- [ ] `_:get("CLU1->DOU0012")` returns the same object as `_:get("CLU1.DOU0012")`, in modules and plugins.
- [ ] `plugin:setSecret(name, value)` replaces a secret the plugin already has; a name the form does not declare, or another plugin's, is refused; the value never reaches logs or the registry.
- [ ] `plugin:lanSubnets()` returns vclu's own IPv4 networks as `{ {address=, prefix=} }`, no loopback, no container bridges.
- [ ] The plugin API docs list `plugin:mqttClient`, `setSecret`, `lanSubnets`, and say only files in `files` are installed.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0361-plugin-runtime-small.md`.

## Contract impact
Plugin API 2: two new methods (`setSecret`, `lanSubnets`); `_:get` accepts one more path spelling. Nothing removed.
