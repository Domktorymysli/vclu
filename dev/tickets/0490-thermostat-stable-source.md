# #490: Thermostat: a stable temperature is taken for a lost sensor

- **Type:** bug
- **Area:** lua-runtime
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A `VirtualThermostat` with a Grenton source (e.g. `CLU212345678.ONE0001`) keeps working while the temperature is stable and the CLU answers; it goes stale only when vclu stops hearing from the source.

## Context
The thermostat counted only changes of the source's value as readings (`_rawChanges`). A CLU pushes a value only when it changes, so a stable room temperature gave no change for `staleAfter` (900 s): fault `stale`, heating off. The CLU does repeat the value: every subscription renewal (about every 30 s) is answered with the session's values, and a polled object is read every `pollInterval`; both go through `RemoteSubscription`'s `applyValue`, which sets `last_seen`, but the same value was no change.

## Design
- `applyValue` counts every value that reaches the object in `obj._reports` (a counter, not a time: the thermostat runs on the runtime clock, `last_seen` on `os.time`).
- The thermostat's tick takes a changed `_reports` as a reading, as it takes `_rawChanges`; it ends a `stale` fault, not a `maxOn` stop.
- Other sources (virtual objects, plugins) still count changes only.

## Files
- `pkg/lua/runtime/grenton/protocol/RemoteSubscription.lua`
- `pkg/lua/runtime/objects/VirtualThermostat.lua`
- `pkg/lua/virtual_thermostat_test.go`
- `docs/ai/examples.md`, `docs/ai/lua-api-reference.md`

## Acceptance criteria
- [ ] A Grenton source with the same value for 1 h, the CLU answering renewals: output keeps working, no fault, no warning (test).
- [ ] No report for `staleAfter`: `stale`, output off, one warning; the next answer with the same value takes it back (test).
- [ ] `go test ./...` passes.
- [ ] A changelog entry in `changelog.d/0490-thermostat-stable-source.md`.

## Contract impact
None.
