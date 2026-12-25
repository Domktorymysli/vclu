# #431: Draft tests start from compiled runtime, and the time limit counts the draft only

- **Type:** bug
- **Area:** sandbox
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
`vclu_draft_test` of a module on a slow machine or in a house of hundreds of modules has its full time
for the draft, and its start no longer parses the whole runtime every time.

## Context
Every draft test builds a new Lua state (`(*sandboxRun).load` in `pkg/mcp/sandbox.go`); about 80% of
an empty test was `parse.Parse` and `Compile` of ~1.6 MB of runtime Lua. `pkg/lua/runtime_cache.go`
shares compiled chunks (`*lua.FunctionProto`, read-only) between states, used only by pkg/lua's tests.
The time limits per phase (`pkg/mcp/sandbox_budget.go`, `timing` in the result) came in #433.

## Files
- `pkg/lua/runtime_cache.go`
- `pkg/mcp/sandbox.go`
- `pkg/mcp/sandbox_perf_test.go`, `pkg/mcp/sandbox_compiled_test.go`, `pkg/mcp/sandbox_start_test.go`

## Acceptance criteria
- [x] The 5 s limit starts when the drafts load; the start has its own limit and error (#433).
- [x] `timing` splits the result by phase (#433).
- [ ] Runtime files (bootstrap and every `require` under the runtime directory) run from compiled chunks;
  drafts, `om.lua`, proxies and user modules are never cached.
- [ ] The memory guard's base is taken after the cache is warm; `TestSandbox_MemoryGuard*` pass unchanged.
- [ ] A runtime file changed on disk is compiled again on the next test.
- [ ] No Lua state is shared between runs: what a draft changes in a runtime table is gone in the next run.
- [ ] `BenchmarkDraftTestMCP` (a generated house of 400 modules, a large `om.lua`, 8 proxies) reports the
  phases and runs in CI; an empty draft test is at least 3× faster than before.
- [ ] A draft using most of its limit passes after a start longer than that limit.
- [ ] `go test ./...` and `go test -race ./pkg/mcp ./pkg/lua` pass.
- [ ] A changelog entry in `changelog.d/0431-sandbox-compiled-runtime.md`.

## Contract impact
None: the sandbox's behaviour and parity with production stay the same.
