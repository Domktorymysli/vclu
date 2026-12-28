# pkg/mcp: MCP server and the draft sandbox

## The sandbox is a contract
`vclu_draft_test` must have no real side effects and run on a virtual clock (`sandbox_*_test.go`).
CLU calls are recorded, not sent. Anything new a draft can reach must be faked here too.

## Sandbox parity
A draft that passes `vclu_draft_test` must behave the same on the house. `SandboxEngine.load`
follows production's load: bootstrap, user.lua, om.lua, `SYSTEM.Init`, proxies,
`RemoteFeatures.attach`, the drafts in `LoadUserModules` order (init.lua first, then by name),
`OutputGuard.prune` and `exposeRegistry`. From the live runtime (`SandboxObjects.export`) it takes
the Satel objects, the CLU objects' last values (`_cluValues`: `CLU_FIELDS` only, set after
the drafts load as the first reports, no events or CLU calls), user features, offline CLUs, the firmware string, AccessControl rules, the
installed plugins and the calendars; a plugin is a stand-in whose methods are blocked calls
(`lua/plugins.lua`), a calendar a read-only copy built from `Calendar._export` with its saved state
in the sandbox KV, whose changes are blocked calls that stay in the sandbox (`lua/calendars.lua`).
Pure libraries run as in production; anything that leaves the process is a blocked stub that
fails in production's shape (HTTP: status 0 and an error). Left out on purpose: plugins' own code,
other production modules unless required, KV, persist (but the calendars' saved state) and history (empty at the start), metric
collection, MQTT/HA setup, subscribing to CLUs, the per-callback limit (one limit for the run).
The result goes to the bot, so the sandbox gives it no more than its own tools: live objects
and CLU values pass its read access (`SandboxScenario.CanRead`), and a draft reads only files `mcpAllowedPath`
allows plus data under modules/ and the drafts (`sandboxReadable`), never the secrets.

Every new production global, `__go_` function or load step needs a decision here: mirrored, a
blocked stub, or an entry with the reason in `sandboxExcluded`, `sandboxExcludedGlobals` or
`sandboxLoadSteps` (`sandbox_runtime.go`). A new system-clock read in pkg/lua goes through
`clockNow(L)` or into `wallClockFiles`. Enforced by `sandbox_parity_test.go`:
`TestSandboxGoFunctionsMatchProduction`, `TestSandboxGlobalsMatchProduction` (both ways, table
fields too), `TestSandboxLoadStepsMatchProduction`, `TestSandboxClockCoversWallClockReads`.

## Timeouts in tests
The sandbox stops a draft after `sandboxTimeout` of draft time and above `sandboxMemoryLimit`;
building the environment (every load up to the drafts) has `sandboxStartTimeout`
(`sandbox_budget.go`). Under the race detector Lua runs several times slower, so `TestMain` raises
the timeout for race builds; a test of the timeout itself sets its own value. Do not assert
wall-clock bounds tighter than that.

## Compiled runtime files are shared between runs
Runtime files (bootstrap and every `require` under the runtime directory) run from chunks compiled
once (`pkg/lua/runtime_cache.go`): a `FunctionProto` is read-only, every run still builds its own
state. Drafts, `om.lua`, proxies and modules are never cached. `RunScenario` warms the cache before
the memory guard's base; it is dropped after `runtimeChunksIdle` without a test.

## The memory guard confirms with a GC
`guardMemory` (`sandbox.go`) confirms a crossing with a forced GC and subtracts what was allocated
during it: a draft that churns garbage under CPU load must not be stopped as a leak. Test changes
here under load (see the `fix-flaky-test` skill).

## Promote needs a passing test
`vclu_draft_promote` takes a Lua draft only if its current content (sha256) passed its last
`vclu_draft_test` (`draft_tests.go`, in memory: a restart needs a new test). Otherwise it refuses
with each file and why; `untested: true` with a `reason` promotes anyway and adds a
`promote_untested` audit entry. The panel's own promote (`pkg/web`) is a person's and not checked.

## A tool reads only the arguments in its schema
`addTool` (`tools.go`) refuses an argument the schema does not name and a missing required one,
before the handler runs. A `number` argument reaches the handler as float64 (a numeric string
is converted, anything else refused). A handler that reads a new argument needs it in the schema
too (`tool_args_test.go`).

## Sandbox logs leave out the start-up
`print` output in `load()` before the drafts load is the runtime's and is dropped unless `verbose`
(only `[WARN]`/`[ERROR]` lines stay). A message from the sandbox itself goes through `run.warn` or
`__sandbox_log`, which are always kept (`TestDraftTest_LeavesOutStartupLines`).

## Media tools take bytes, never an address
`vclu_media_upload` takes the picture as base64 (at most `maxMediaUpload`, 2 MB decoded) and runs
the panel's processing (`pkg/media`); vclu never fetches a picture from a URL an agent gives. The
media tools are gated as the draft tools (`requireDevMode`); `vclu_media_update` renames without
changing dashboards, it lists those naming the old name (`rename_in`). Contract: `tool_media_test.go`.
