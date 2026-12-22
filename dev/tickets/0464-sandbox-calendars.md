# #464: vclu_draft_test knows the house's calendars

- **Type:** bug
- **Area:** sandbox
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A draft that reads a calendar defined in another module passes `vclu_draft_test` as it runs in production.

## Context
The sandbox runs only the drafts. A calendar made with `Calendar.new('dom')` in another module does not exist there: `Calendar.get('dom')` is `nil` in `vclu_draft_test` and a calendar in production, so a draft calling `Calendar.get('dom'):today()` fails the test although it works live (checked 21.12 with a probe draft). An agent takes the failure for a missing feature. Same kind of gap as #455; the sandbox already takes live objects from the running runtime (`pkg/mcp/sandbox_live.go`).

## Files
- `pkg/mcp/sandbox*.go`
- `pkg/lua/runtime/core/Calendar.lua` (what a snapshot of a calendar needs)
- the parity test in `pkg/mcp`

## Acceptance criteria
- [ ] The sandbox gets the live calendars (events, schedules, editable weeks, location, holidays) as read-only copies; `Calendar.get(id)` returns them and their reads follow the test's virtual clock.
- [ ] A draft that defines a calendar with the same id replaces the copy, as in production after a promote.
- [ ] Changes a draft makes to a copied calendar (add an event, set a week) stay in the sandbox and are listed in `blocked_calls`.
- [ ] Without a live runtime (no snapshot) the test says the calendars are not available instead of failing on nil.
- [ ] The parity test covers `Calendar.get`.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0464-sandbox-calendars.md`.

## Contract impact
None.
