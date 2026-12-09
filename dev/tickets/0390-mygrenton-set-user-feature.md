# #390: myGrenton import: widgets that set a CLU user feature

- **Type:** bug
- **Area:** grenton
- **Size:** S
- **Epic:** #219
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** a CLU with a user feature defined in Object Manager, and a myGrenton page that sets it

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
Dashboards imported from the myGrenton interface keep the widgets that set a CLU user feature.

## Context
- Object Manager writes a command to a user feature as a `VARIABLE` call, like a read of one:
  `cluId`, `objectName` (the CLU), `index` (the feature's name), `value` (a number, a string, or
  `$value$`). The import (#219, `pkg/omproject/mygrenton.go`) read it, but left the command out
  ("is no command"), so an on/off on a user feature became a status and a slider was dropped.
- The command is taken only for a feature the project defines on that CLU (`definedFeaturesList`).
  A feature of another object, one not in the project, or a name that is no Lua identifier is left
  out with the reason.
- `dashspec.SetVar` is the model's action; the page calls `Wire.setVariable(clu, name, value)`,
  which sends `setVar("name", value)` without waiting, as `Wire.script` does. The value goes through
  `CLU_REMOTE._setScript`, which escapes it as a Lua literal.
- The value is written as the feature's type from the project: on a boolean 1/0 and "true"/"false"
  become true/false (0 and "false" are true in the CLU's Lua), an entered value is left out; on a
  string a number becomes text; on a number a text is left out. The widget shows the written value at once; an
  answer to a read sent before the write is ignored, and the feature is asked again.
- Other commands to the CLU itself (`PSEUDO_METHOD` with `objectName` the CLU) stay left out.

## Files
- `pkg/omproject/mygrenton.go`
- `pkg/dashspec/spec.go`, `pkg/dashspec/lua.go`
- `pkg/lua/runtime/grenton/Wire.lua`
- `docs/ai/examples.md`, `docs/ai/lua-api-reference.md`

## Acceptance criteria
- [x] An ON_OFF on a user feature imports as a toggle, a VALUE with `$value$` and a range as a
      slider (`TestReadInterfaceUserFeatures`).
- [x] A feature not defined on that CLU, one of another object, and a name that is code are left out
      with the reason (`TestReadInterfaceUserFeatures`, `TestCheck`).
- [x] A boolean feature is written true/false, a string feature as text (`TestReadInterfaceUserFeatures`).
- [x] The generated page sends `setVar("away", 1)` and `setVar("setpoint", 22.5)`
      (`TestWireActions`, `TestPageLuaKinds`), also after uploading a project and creating the
      dashboards (`TestDashboardsSetUserFeature`).
- [x] The widget shows the written value; a late answer to an earlier read does not bring the old
      one back (`TestWireSetVariableShown`).
- [ ] Checked on a CLU: a user feature set from an imported page changes on the CLU.
- [x] `go test ./...` and `go test -race ./...` pass; a changelog entry in `changelog.d/`.

## Contract impact
`Wire.setVariable` is a new public Lua function (the generated pages call it). Additive.
