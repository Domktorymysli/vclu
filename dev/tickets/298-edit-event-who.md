# #298: Who made a change, by name, in a calendar's edit event

- **Type:** feature
- **Area:** lua-runtime
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A calendar's `edit` event says who made the change with a name a module can put in a push
("Anna added: Dentist, 2026-12-03"), not only `cloud:<id>` or `user:<login>`.

## Context
- `Cal:_edited` (`pkg/lua/runtime/core/Calendar.lua`) fills `e.origin` and `e.actor` from
  `StateContext.current()`. The actor comes from `requestActor` (`pkg/web/state_context.go`):
  `cloud:<id>` through the cloud (`proto.HeaderActor`), `user:<login>` for the panel, the PIN
  page's fallback for a public dashboard, `client:...` for the device API.
- Names are already known in Lua for people who share their presence: `Cloud.presence()` gives
  `{ user = "cloud:<id>", name, ... }`. A pressed notification button gets `name` from the cloud
  (`Cloud._action`). A request through the tunnel carries only the actor and the role.
- Example that needs it: tutorial 12 (docs), the push when someone adds an entry to a family
  calendar.

## What to do
- `e.by`: the person's name when it is known, otherwise a short readable fallback (`panel` for
  `user:<login>`, the dashboard's name for a PIN page, `nil` for the module's own changes).
  `e.actor` stays as it is.
- Where the name comes from, in this order: a name the cloud sends with the request (a new
  header next to `HeaderActor`, if the cloud sends one), then `Cloud.presence()` by `cloud:<id>`.
  Decide in the PR whether the header is worth it or presence is enough for the first version;
  a person who does not share presence and no header gives `nil`, never the id.
- Decided: no header. A web request through the cloud takes the name from the cloud's members
  list vclu already has (`LocalAccess.PersonName`: the member's name as the calendar widget's `byName`, without a cloud app's),
  passed with the cause (`lua.StateCause.Name`); presence stays the fallback for changes that do
  not come as a web request (a notification button, `onPresence`). A person neither list names
  gives `nil`.
- Put the name into the state context (`StateContext.push({ ..., name = ... })`) so other events
  that read the context can use it later; only the calendar `edit` event exposes it now.
- Docs: `runtime/calendar.md` (the `edit` event) and the example in tutorial 12 use `e.by`.

## Files
- `pkg/lua/runtime/core/Calendar.lua`
- `pkg/lua/runtime/core/StateContext.lua`
- `pkg/web/state_context.go`, `pkg/web/tunnel.go` (if the header is added)
- `pkg/lua/*calendar*_test.go`

## Acceptance criteria
- [ ] An entry added through the cloud by a person who shares presence fires `edit` with
      `e.by` = their name (test with a stubbed presence list).
- [ ] An entry added from the panel gives `e.by = 'panel'`; one added by the module gives `nil`.
- [ ] `e.actor` and `e.origin` are unchanged for existing handlers.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/298-edit-event-who.md`.

## Contract impact
Lua API: a new field on the calendar `edit` event (additive). If a header is added, the
vclu cloud protocol gets one optional header.
