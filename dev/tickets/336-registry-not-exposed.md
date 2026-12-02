# #336: vclu_registry lists imported objects that are not exposed

- **Type:** feature
- **Area:** mcp
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
An agent sees in `vclu_registry` which Object Manager objects exist but are not exposed, and how to expose them.

## Context
The OM import does not expose thermostats (a climate, by `expose()` only, #61), nor anything when
`exposeRegistry()` is not called. `vclu_registry` and `vclu_devices` list exposed objects only, so
an agent cannot tell a thermostat is there (a test house: 23 objects in OM, 21 listed). Nothing new
gets exposed; the answer only names them. Objects a module hid or unexposed, or the Access page
closes for every integration, stay out, and so does anything the bot's profile hides (judged on
the registry path, which `expose()` keeps).

## Files
- `pkg/lua/runtime/core/ExposedObjects.lua` (`notExposed`), `pkg/lua/runtime/integrations/mcp/MCP.lua`
- `pkg/mcp/tools_dev.go`, `pkg/mcp/device_provider.go`, `pkg/mcp/types.go`
- `docs/ai/examples.md`, `CONTRIBUTING.md`

## Acceptance criteria
- [ ] A not exposed thermostat is in `not_exposed` with path, class, type, name and an `expose(...)` hint; an exposed object is not (`TestContract_MCPRegistry_NotExposedThermostat`).
- [ ] An object the bot's profile hides, or a module exposed with `hidden = true`, is not listed.
- [ ] The list is capped at 100, `not_exposed_count` gives all (`TestRegistry_NotExposedCapped`).
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/336-registry-not-exposed.md`.

## Contract impact
MCP dev tool answers: a new `vclu_registry` field, nothing removed.
