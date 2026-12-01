# #0317: Plugin actions reachable from the cloud, granted by the user's code

- **Type:** feature
- **Area:** plugins
- **Size:** L
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A user can let chosen plugin actions (`plugin:action`) be called through the vclu cloud, with
parameters and per role, by a line in their own module; nothing leaves the house without it.

## Context
Plugins register actions with `plugin:action(name, spec, fn)`; `pkg/plugins/actions.go`,
`PluginSandbox:listActions` / `callAction`, HTTP `/api/plugins/actions` and MCP
`vclu_app_actions` / `vclu_app_action` serve them on the LAN (types checked, `confirm` from
plugin.json). The cloud reaches devices (`snapshot` + `cmd`) and dashboards (tunnel,
`:remote()` with roles), not actions – so the app cannot run "add milk" on `@vclu/zakupy`.

Access is the user's code, as for plugin dashboards (`Plugin.getPlugin(id):dashboard(id)` in a
module, `pkg/plugins/AGENTS.md`): a plugin cannot grant itself anything.

### Lua (module only)
```lua
local zakupy = Plugin.getPlugin("@vclu/zakupy")
zakupy:action("*"):remote()                         -- every action
zakupy:action("clear_all"):remote(false)            -- but this one stays home
zakupy:action("list", "add"):remote()               -- or only these
zakupy:action("clear_all"):remote():roles("admin")  -- or this one for some roles only
zakupy:action("clear_all"):remote():pin("0420")     -- each call from the cloud needs this PIN
```
- `action(...)` takes one or more names or `"*"`; a name wins over `"*"` whatever the order of the
  lines. `:remote()` = reachable from the cloud, `:remote(false)` = not, `:roles(...)` = only
  these roles (as on dashboards), `:pin(p)` = each call needs this PIN (4 to 8 digits, as
  `expose:pin`; it stays in vclu, the list says only that one is needed, wrong ones lock the
  action as they lock a device). For an action the PIN is checked before the confirmation, and a
  named line without `:pin` overrides a `"*"` line with one, as any name wins over `"*"`. Each call applies at once; a later chain for the same name
  replaces the earlier one.
- An unknown name, or a name starting with `-`, is an error at the module's line (the message
  suggests `action("x"):remote(false)`).
- No line = local only (MCP, dashboards, HTTP on the LAN as today).
- The grant lives out of a plugin's reach (like `_dashboardAccess`); refused from plugin code
  (`refuseFromPlugin`); a plugin reload keeps it, a Lua reload starts empty.

### Cloud protocol (`pkg/cloud/proto`, copied in the cloud)
- vclu → cloud: the granted actions (plugin, name, description, params, confirm, roles) after
  welcome and after every Lua reload or grant change, like `dashboards`.
- cloud → vclu: a call (id, plugin, name, params, confirmed, the person and role); vclu checks
  the grant and the role again, the params as MCP does, `confirm` as MCP does, runs it as the
  person (`CallAs("remote", "cloud:<id>")`), at most once per id (`replays`), with a deadline;
  answers the plugin's result (e.g. `text` to read out) or the error code (`not_found`,
  `invalid`, `confirm`, `pin_required`, `pin_wrong`, `rate_limited`, `failed`, `forbidden`). An
  answer over 60 KB is refused whole (`error`), the list keeps the actions that fit in 60 KB.

### Panel
- Plugin wizard: an "Actions" step (each action: from the cloud yes/no, roles), written as the
  chain above into the module through the Code step with its diff, like the Dashboards step.
- Plugin updates: an action a new version adds waits for the user's permission in the plugin's
  settings (as every declared action), so `"*"` reaches it only once allowed – no extra dialog.

## Files
- `pkg/lua/runtime/core/PluginSandbox.lua` (module facade `action`), grant storage next to
  `listActions`
- `pkg/plugins/actions.go`, wizard step (`pkg/plugins`, `web/templates`)
- `pkg/cloud/proto`, `pkg/cloud` (list + call, replays), `cmd/vclu/cloud.go`
- tests in `pkg/lua`, `pkg/plugins`, `pkg/cloud`; `pkg/plugins/AGENTS.md`, `pkg/cloud/AGENTS.md`

## Acceptance criteria
- [ ] Grants: `"*"`, several names, `:remote(false)`, `:roles()`, name over `"*"` in either
      order, unknown name and `-name` errors at the module's line, refused from a plugin – tests.
- [ ] Without a grant no action reaches the cloud list and a call is `forbidden` – test.
- [ ] The cloud list follows grants and reloads; a call checks grant, role, params and confirm
      again and runs once per id – tests against the fake cloud in `client_test.go`.
- [ ] Wizard Actions step writes the chain through the Code step diff; an action not allowed yet
      stays out of `"*"` – tests.
- [ ] `@vclu/zakupy`: `add` called through the fake cloud adds a product; `clear_all` without
      `confirmed` is refused with `confirm`.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] Changelog entry in `changelog.d/`.

## Contract impact
Plugin API (module side: `Plugin.getPlugin(id):action(...)`) and the cloud protocol (new
messages, copied in the cloud). Needs a note in the plugin API contract.
