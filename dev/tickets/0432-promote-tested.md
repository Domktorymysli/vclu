# #432: MCP: promote only a draft that passed its test, or with an explicit untested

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
An agent cannot put a module into production untested without saying so: `vclu_draft_promote` takes a
draft only after a passing `vclu_draft_test` of its current content, or with an explicit, logged `untested`.

## Context
When `vclu_draft_test` kept timing out, an agent promoted anyway ("checking live"). The server
instructions ask for a test first (`mcpInstructionsBase` in `pkg/mcp/server.go`), but nothing tied
the promote to a result. Promote: `handleDraftPromote` in `pkg/mcp/tools_sandbox.go`.

## Files
- `pkg/mcp/draft_tests.go`, `pkg/mcp/tools_sandbox.go`, `pkg/mcp/types.go`
- `pkg/mcp/server.go` (instructions), `pkg/mcp/prompts.go`
- `pkg/mcp/promote_tested_test.go`

## Acceptance criteria
- [ ] The last result per draft path and content hash is kept in memory.
- [ ] Promote after a passing test works; after a failed or timed-out test, with no test, and after an
  edit following a test it is refused with the reason.
- [ ] `untested: true` with a `reason` promotes, the result says so, and the audit log has an untested
  promote with the reason.
- [ ] `promote "all"` (and a path list) checks each file and lists the untested ones.
- [ ] The instructions say: when the test environment does not answer, tell the user and ask before
  an untested promote.
- [ ] The panel's own promote is not affected.
- [ ] `go test ./...` and `go test -race ./pkg/mcp` pass.
- [ ] A changelog entry in `changelog.d/0432-promote-tested.md`.

## Contract impact
The MCP tool contract of `vclu_draft_promote`: a promote that worked before may now be refused.
