# #235: Bind an object to a CLU user feature

- **Type:** feature
- **Area:** grenton, lua-runtime
- **Size:** M
- **Epic:** —
- **Blocked by:** #222
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** a Grenton CLU with a user feature and a script defined in OM

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
One call keeps a CLU user feature equal to an object's value:
`CLU221000290:bind("ha_temp_balkon", balkon)` and
`CLU221000290:bind("ha_pralka", pralka, { script = "HaZmiana" })`.

## Context
A value from outside Grenton (Home Assistant, Satel, Modbus, Zigbee, a thermostat) often has to
land in a CLU user feature, so Object Manager scripts and myGrenton can use it. Since 1.11.0 a
module does it with `CLU:set` (#217), which blocks until the CLU answers; after a CLU restart or
a configuration sent from OM the feature is back at its OM value and nothing writes it again;
a feature has no "on change" event on the CLU, so each module calls an OM script by hand.

Since #281 a user feature is an object `CLU<serial>.<name>` (`RemoteFeature`), subscribed with
the CLU's objects: the CLU reports its changes, and every renewal answer carries its value, also
after a restart. So `CLU:bind` is `bind(obj, feature, { oneWay = true })` (#222) plus a write
again whenever the CLU reports a value other than the bound one. A feature not ticked on the
Grenton page is added by `bind` for the Lua state only: the module declares it, and the config
on disk stays the user's.

Motivation: tutorial 21 (Home Assistant → vclu → CLU user feature) for installers who do not know
Lua. A Home Assistant source plugin is a separate ticket: Domktorymysli/vclu-plugins#21.

## Files
- `pkg/lua/runtime/grenton/modules/CLU_REMOTE.lua`, `pkg/lua/runtime/grenton/protocol/RemoteFeatures.lua`,
  `pkg/lua/runtime/objects/RemoteFeature.lua`
- `pkg/lua/remote_clu_bind_test.go`
- `docs/ai/examples.md`, `docs/ai/lua-api-reference.md`, `web/static/js/lua-completions.json`

## Acceptance criteria
- [ ] `clu:bind(name, obj [, { script = "Name", type = "number", map = fn }])` writes the object's
      value when it changes, not on every report of the same value, without blocking the run loop.
- [ ] The feature is the one picked on the Grenton page, or one added for this Lua state (not
      saved); it is subscribed with the CLU's objects, one added after the start a few seconds
      later. A type changed on the Grenton page moves the binding to the new object.
- [ ] A bound feature the CLU reports at another value (restart, OM configuration) is written
      again, without the script; features written again together go in one message.
- [ ] `script` runs an OM script on the CLU after a write caused by a change, in the same message.
- [ ] `nil` is not written; `bind` returns a function that removes the binding; binding a name
      again replaces the binding.
- [ ] The feature and script names must be Lua identifiers, not keywords; values are quoted like `set`.
- [ ] Bindings and added features do not survive a Lua reload.
- [ ] Checked on a real CLU: the write after a restart and after a configuration sent from OM.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0235-clu-bind.md`.

## Contract impact
Lua API: new public method `CLU_REMOTE:bind`. A contract row in CONTRIBUTING.md. No decision
record needed.
