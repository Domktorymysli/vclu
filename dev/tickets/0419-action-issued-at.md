# #419: A late or repeated action does not run after a restart

- **Type:** feature
- **Area:** web
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A dashboard action that carries `issuedAt` runs only while it is fresh and only if it was issued after vclu started, so a resend after a restart cannot pulse a gate twice.

## Context
`actionReplay` (`pkg/web/action_replay.go`) answers a repeated `actionId` with the first answer for
2 min, in memory only. After a vclu restart the memory is empty: the phone app resends the same id
(the iOS app up to 3 times within 20 s) and the action runs again. Nothing checks age either; the
body has no timestamp (`widgetId, action, value, confirmed, held, actionId, check`). The tunnel does
not queue requests (an offline home gets 503 at once), so a late action comes from the client's
resends, not the transport.

Change:
- Optional `issuedAt` (unix ms) in the action body.
- With `issuedAt` and a trusted clock (`calendar.ClockTrusted`, not the year check), refuse when
  older than 60 s or from before process start: its first send may have run before the restart.
  Answer 409 `{"error":"expired","reason":"expired"}`. A clock that is not trusted skips the check.
- Without `issuedAt`, behaviour as today (older apps).
- Advertise support (a cap in `/api/local/ping` and the tunnel `hello`) so apps send it only to a
  vclu that knows it; an older vclu ignores the unknown field anyway.
- The same check on `/api/v1/cmd` and plugin actions (`/api/plugins/:id/actions/:name`), which
  today have neither dedupe nor freshness.
- The web dashboard (`dashboard.js`) sends `issuedAt`. The apps follow in their own repos.

Not in this ticket: persisting `actionId`s to disk for clients without `issuedAt` (a write per
action on the Pi's card).

## Files
- `pkg/web/action_replay.go` (process start, freshness), `pkg/web/handle_web_dashboard.go` (`IssuedAt`)
- `pkg/web/clients.go`, `pkg/web/handle_web_plugins_actions.go`
- `pkg/web/local.go` (ping cap), `pkg/cloud` (`hello` cap)
- `web/static/js/dashboard.js`
- `docs/ai/lua-api-reference.md` or the HTTP API doc that lists the action body

## Acceptance criteria
- [ ] `issuedAt` 61 s old → 409 `expired`, action not run; 5 s old → runs (`TestDashboardActionIssuedAt`).
- [ ] `issuedAt` before process start → 409 `expired`, also for an `actionId` never seen.
- [ ] Clock not trusted → `issuedAt` ignored; no `issuedAt` → same as today (existing `TestDashboardActionReplay` passes unchanged).
- [ ] The same three cases for `/api/v1/cmd` and a plugin action.
- [ ] Ping and `hello` report the cap.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0419-action-issued-at.md`.

## Contract impact
HTTP action body: one optional field and a new 409 reason; nothing removed. Clients keep working
without it.
