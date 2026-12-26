# #474: A draft test starts with the CLU objects' last known values

- **Type:** bug
- **Area:** mcp
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
In `vclu_draft_test` a CLU object (`CLU220000592.DIN0095`) has the value the house last saw, as integration objects (Satel zones) already do, so an agent does not take `nil` for "the module cannot reach this object".

## Context
On the house `_:get('CLU220000592.DIN0095'):getValue()` is `1`; in a draft test the same object exists and answers `nil`. CLU objects in the sandbox come from `imports/proxy_*.lua` and start empty; only integration objects take the live snapshot (`SandboxObjects.export()`, `pkg/mcp/sandbox.go`). A user's agent checking presence sensors on DIN inputs concluded that modules do not see them, while the Sync list and production Lua did.

## Design
- At the start of a draft test, each CLU object of the sandbox takes its last value from the live runtime's snapshot (the one integration objects come from); an object production has no value for stays `nil`.
- `fixtures` and `set` steps still win: a step sets the value as a CLU report does.
- Only values are copied, never subscriptions, timers or anything that talks to a CLU; `clu_calls` stay recorded, not sent.
- The tool description says that CLU objects start with the house's last values and that `set` changes them.

## Files
- `pkg/mcp/sandbox.go` (snapshot and the sandbox's CLU objects)
- `pkg/lua/runtime` where `SandboxObjects` exports and imports
- `pkg/mcp` tool description of `vclu_draft_test`

## Acceptance criteria
- [ ] A draft reading a CLU object the house has a value for gets that value; one without a value gets `nil`.
- [ ] A `set` step and `fixtures` override the copied value.
- [ ] Nothing is sent to a CLU and no production object changes (test that production's value is untouched after a draft `set`).
- [ ] The snapshot does not extend the start time noticeably on a house of ~2000 objects (number in the PR).
- [ ] The sandbox parity test passes.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0474-sandbox-clu-values.md`.

## Contract impact
Draft test results can differ from before for drafts that read CLU objects without setting them first: they now see the house's values. Mention in the changelog for agents.
