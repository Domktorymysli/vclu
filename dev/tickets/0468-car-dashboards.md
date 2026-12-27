# #468: Car dashboards: a dashboard marked for the car screen

- **Type:** feature
- **Area:** web
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A dashboard marked `:car()` is checked when the module loads and reaches the apps with its widgets as items, so a phone in the car shows a grid of up to 6 one-tap controls of the house.

## Context
Settles #406 ("own builder or a dashboard marked as a car one"): a car set is a dashboard, so roles, `:remote()`, `confirm`, `readonly`, the PIN rules and the checks on every action stay the dashboards'. Shortcuts on ordinary dashboards stay #405.

- Lua: `Dashboard.new(id):car()`, in the chain like the rest. Checked at the module's line: at most 6 widgets, one section, no header; kinds `toggle`, `button`, `gate`, `cover` only; no `hold` (a gate needs `hold = false`); no `visible`; no `remote = false` widget; no `remote({ pin = true })`; it must be `:remote()`. A label over 12 characters is a warning.
- The definition carries `car: true`; `remoteList()` carries `car` and `items` (`{id, name, icon, type, confirm?, close?, stop?, readonly?}`, no state) on a car dashboard without a remote PIN.
- The cloud gets `car` and `items` only when `welcome.enable` has the hello capability `car`; vclu never sends what the cloud's bounds would change (6 items of those types, widget ids, names up to 60 characters, icons up to 40).
- The LAN lists (`GET /api/v1/dashboards`, and `GET /api/local/dashboards` once it exists) carry the same fields.
- Actions from the car are the widget's, through the remote action path: roles, readonly and confirm as on any dashboard. An action's `source` (`car`, later #405's) grants nothing.

## Files
- `pkg/lua/runtime/core/Dashboard.lua`, `pkg/lua/runtime/core/PluginSandbox.lua` (a plugin's dashboard is no car one)
- `pkg/cloud/proto/messages.go`, `pkg/cloud/client.go`
- `pkg/web/clients.go`, `web/templates/dashboards.html`, `web/api/swagger.json`
- `docs/ai/examples.md`, `docs/ai/lua-api-reference.md`

## Acceptance criteria
- [ ] `:car()` with the limits above, checked at load; tests for each refusal at the module's line and for a valid car dashboard (`pkg/lua/dashboard_car_test.go`).
- [ ] `car` in the definition and `car` + `items` in `remoteList()`, the `dashboards` message and `GET /api/v1/dashboards`; tests (`cmd/vclu/cloud_car_test.go`, `pkg/web/car_test.go`).
- [ ] The hello capability `car`; car fields only when enabled (`pkg/cloud/car_test.go`).
- [ ] Actions from a car dashboard do no more than the widget: roles, readonly, confirm (`pkg/web/car_test.go`).
- [ ] The label warning above 12 characters.
- [ ] The panel's dashboards list marks a car dashboard.
- [ ] Docs with the example; a changelog entry in `changelog.d/0468-car-dashboards.md`.
- [ ] `go test ./...` and `go test -race ./...` pass.

Later: `source` kept in the history, the panel showing a car dashboard as the car's grid.

## Contract impact
None: a new mark; existing dashboards and lists are unchanged (the new fields are left out when false).
