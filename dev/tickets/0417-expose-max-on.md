# #417: :maxOn() — an output is switched off after a set time, whoever switched it on

- **Type:** feature
- **Area:** lua-runtime
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** Grenton DOU (check of an ON from a CLU button)

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
`CLU212345678.DOU0001:expose():maxOn(1800)` switches the output off 30 min after it went on, whether a dashboard, HA, HomeKit, MCP, module code, an OM script or a wall button switched it on, and also across a vclu restart.

## Context
Pumps, valves, heaters and contactors get a hand-written auto-off in each module today. The
`critical`/`noAutoOff` tags do nothing at runtime (hints in `pkg/mcp/prompts.go` only). The `pulse`
expose option covers the exposed ways in only, not module code or the CLU. `VirtualThermostat` has
its own `maxOn` on a 10 s tick (`objects/VirtualThermostat.lua`); this is the same idea for any
switchable output.

API follows `:pin()`/`:confirm()` in `core/ExposedObjects.lua`: value kept on the handle, checked
with an error at the caller's line, `maxOn` rejected as an option key in `checkOptions` (as `pin`).
`:maxOn(false)` removes it.

Behaviour:
- A small core module (e.g. `core/OutputGuard.lua`) watches the object through `onChange`, not
  through the expose callback, so any source counts.
- On the change to ON it stores the start in `persist("outputguard")[path]` (wall-clock ms,
  `__go_time_ms()`); a repeated ON while on keeps the start, so it never extends the limit.
- At the deadline it calls `switchOff()` and logs a warning naming the origin of the ON. The entry
  is cleared only when an OFF is reported; a failed or unanswered off is retried with backoff,
  logged at error level and sent as a notification.
- Restart: after the first values from the CLU, an ON with an entry continues its window, an expired
  one is switched off at once, an ON without an entry starts a new window. The first value after
  boot fires no `onChange` (`RemoteObject.lua` `updateState`), so read `_lastState` there.
- A Lua reload does not switch anything off (a running pump would stop on every promote); persist is
  flushed and the new state continues. Unlike the thermostat release, on purpose: document it.
- vclu only sees an ON made on the CLU when the object is synced (`RemoteSubscription.lua`
  whitelist, off by default). `:maxOn` adds the path to the subscription.

Not in this ticket: a CLU-side backstop (`switchOn(remainingMs)` so the CLU ends it if vclu is
down). It races with an OFF made in between and turns the output back on; a separate decision.

## Files
- `pkg/lua/runtime/core/ExposedObjects.lua` (`:maxOn`, `checkOptions`)
- `pkg/lua/runtime/core/OutputGuard.lua` (new), `pkg/lua/runtime/bootstrap_go.lua`
- `pkg/lua/runtime/grenton/protocol/RemoteSubscription.lua` (subscribe a guarded path)
- `docs/ai/lua-api-reference.md`, `docs/ai/examples.md`, `CONTRIBUTING.md` (behaviour table), `pkg/mcp/prompts.go` (replace the `noAutoOff` hint)

## Acceptance criteria
Tests on the virtual clock, like `virtual_thermostat_test.go` (`expose_maxon_test.go`):
- [ ] An ON reported by the CLU (origin `grenton`) is switched off after the limit; an ON from module code too.
- [ ] A second ON halfway does not move the deadline.
- [ ] Restart with a running window keeps the original deadline; with an expired one, off at once; ON with no entry starts a new window.
- [ ] A reload during the window does not switch off and keeps the deadline.
- [ ] An off that fails (CLU offline) is retried, logged at error level and notified; the entry stays until OFF.
- [ ] A Virtual switch is guarded the same way.
- [ ] `maxOn` as an option key, a non-number and a value ≤ 0 raise an error at the caller's line.
- [ ] `TestContract_ExposeMaxOn` like `expose_remote_contract_test.go`.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0417-expose-max-on.md`.

## Contract impact
Lua API of `expose()`: one new chain method, nothing removed. Behaviour table in `CONTRIBUTING.md`
gets a row. No decision record unless the CLU-side backstop is added.
