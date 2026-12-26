# #473: Choose the way to the apps: :remote({ lan = ..., cloud = ... })

- **Type:** feature
- **Area:** web
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A dashboard chooses how it reaches the apps: over the home network, through vclu cloud, or both (`:remote({ lan = true, cloud = false })` keeps it, its values and its actions off the cloud; `{ lan = false, cloud = true }` keeps it off the LAN listener).

## Context
A user asked for a dashboard in the app without sharing it with the cloud. Today the apps show only dashboards with `:remote()` (`DashboardBuilder:remote`, `pkg/lua/runtime/core/Dashboard.lua`), and `:remote()` means both the cloud tunnel and the LAN listener (`pkg/web/local.go`, `pkg/web/tunnel.go`). `:roles()` narrows who sees a dashboard, not where from. The apps learn which dashboards exist from the cloud's home snapshot, so a LAN-only dashboard must be listed by vclu itself on the LAN listener.

## Design
- `:remote({ lan = bool, cloud = bool })`. A way named `true` means only the ways named `true`; a way named `false` means every way but those; so leaving a flag out never sends a dashboard somewhere the author did not ask for:

  | Spec | Ways |
  |---|---|
  | `:remote()` | LAN and cloud (unchanged) |
  | `{ lan = true }` | LAN only |
  | `{ cloud = true }` | cloud only |
  | `{ lan = false }` | cloud only |
  | `{ cloud = false }` | LAN only |
  | `{ lan = true, cloud = true }` | LAN and cloud |
  | `{ lan = false, cloud = false }` | error pointing to `:remote(false)` |

  Roles, PIN (`pin = true`) and widget `remote` options apply on every way it is offered.
- `cloud = false`: the cloud snapshot leaves it out entirely (no id, name, definition, values or actions); a tunnel request for it gets the same 404 as an unknown dashboard. The LAN listener lists it with `lan: true` so an app at home shows it and an app away hides it or marks it "only at home".
- `lan = false`: the LAN listener neither lists nor serves it (404 as unknown); the app reaches it through the cloud also at home.
- Identity stays the member's from the cloud token the LAN listener already checks; with `cloud = false` the cloud does not need to be online while the app is on the LAN.

## Files
- `pkg/lua/runtime/core/Dashboard.lua` (`remote` spec)
- the snapshot sent to the cloud (`pkg/cloud`), `pkg/web/tunnel.go`, `pkg/web/local.go` and the dashboard list the LAN listener serves
- docs: dashboards and the app's home network page

## Acceptance criteria
- [ ] Every row of the table above, as a test; an unknown key is still an error.
- [ ] With `cloud = false` the cloud snapshot never contains the dashboard or anything of it; a tunnel request for it is 404, as for an unknown one.
- [ ] With `lan = false` the LAN listener neither lists nor serves it (404); the tunnel works as today.
- [ ] On the LAN listener it is listed with `lan: true` and opens for a member its roles allow; actions and PIN work as for `:remote()`.
- [ ] Changing `lan`/`cloud` takes effect on reload; the cloud drops it within its usual update.
- [ ] Contract tests for the list, the snapshot and the tunnel 404.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0473-remote-ways.md`.

## Contract impact
The member dashboard list gains `lan: true`; clients that do not know it show the dashboard as usual when at home. Needs a note for client authors.
