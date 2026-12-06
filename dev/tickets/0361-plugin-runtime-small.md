# #361: Plugins: small runtime fixes (setTimeout fallback, OM paths, lanSubnets)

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
Plugin authors stop working around the timer order, OM path syntax and a hardcoded `192.168.1`.

## Context
- `PluginAPI.lua` `Plugin:setTimeout` falls back to the global `setTimeout(delayMs, callback)`; `utils/Helpers.lua` defines `setTimeout(callback, ms)` (and `setInterval` the same way). The sandbox path (`PluginSandbox.lua`, `api.setTimeout(ms, callback)`) is right.
- Object Manager writes paths as `CLU1->DOU0012`; the registry uses `CLU1.DOU0012`.
- Secrets are the user's (`plugin:secret`); a token the plugin refreshes belongs in `kvSet(key, v, {secure = true})`, which keeps it out of logs and the panel. No `setSecret`: it would add nothing to that.
- Plugins that find devices by id scan a /24 they guess.

## Files
- `pkg/lua/runtime/core/PluginAPI.lua`, `PluginSandbox.lua`, `utils/Helpers.lua`
- the registry's `get` (Lua `_:get` and its Go side)
- `pkg/lua/lan_subnets.go` (new), `pkg/lua/lua.go`
- docs: `docs/ai` plugin pages, `content/docs/plugins/api.md` in the docs repo

## Acceptance criteria
- [ ] `Plugin:setTimeout` and `setInterval` call the global helpers with their real argument order; a test runs the fallback path.
- [ ] `_:get("CLU1->DOU0012")` returns the same object as `_:get("CLU1.DOU0012")`, in modules and plugins.
- [ ] `plugin:lanSubnets()` returns vclu's own IPv4 networks as `{ {address=, prefix=} }`, no loopback, no container bridges.
- [ ] The plugin API docs list `plugin:mqttClient` and `lanSubnets`, say a refreshed token goes to secure KV, and say only files in `files` are installed.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0361-plugin-runtime-small.md`.

## Contract impact
Plugin API 2: one new method (`lanSubnets`, with `lan`); `_:get` accepts one more path spelling. Nothing removed.
