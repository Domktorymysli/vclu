# #462: Virtual I/O modules take their object ids from the Object Manager project

- **Type:** bug
- **Area:** grenton
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** — (fakeclu and fakeom from vclu-e2e)

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
The panel's list of a virtual I/O module shows the object ids the Object Manager gave them, so a path copied from it works in a module.

## Context
A user added a virtual DOUT8T module on vclu (serial 331761139). vclu lists its outputs as `DOU4780`, `DOU7691`, …; the Object Manager shows the same output `x331761139_DOUT_01` as `CLU212345678->DOU5577`. `GenerateIOObjectsForModule` (`pkg/config/modules.go`) draws each object's id at random when the module is added; the Object Manager assigns its own when it discovers the module and sends them in `om.lua`. vclu runs the uploaded `om.lua`, so the runtime, registry, exposes and access levels already have the project's ids and a command from the project works; but the module list in `.vclu.json` keeps the drawn ids, shown on the panel's Modules tab and in `/api/wizard/state`, and a path copied from there (`CLU….DOU4780`) is nil in Lua.

`om.lua` names each object with its module and index (`pkg/omparser/parser.go`, `GrentonObject.ModuleID`, `Index`), so after a project upload vclu can match its module by serial and the object by type and index.

## Files
- `pkg/config/modules.go`
- the code that applies an uploaded `om.lua` (find where `omparser` results reach the device config)
- the panel's Modules tab (`web/templates/grenton.html`) if ids shown there change

## Acceptance criteria
- [ ] Reproduced first in vclu-e2e: a virtual module added on vclu, the project from fakeom names its outputs with other ids; the module list keeps the drawn ids (today) and shows the project's after the fix.
- [ ] After a project upload, every object of a virtual module takes the id from `om.lua`, matched by module serial, object type and index; objects the project does not name keep theirs.
- [ ] What referred to the old id (registry, exposes, access levels, dashboards bound by path) follows the new one or the change is logged with both ids so the user can fix a module; decide which in the PR.
- [ ] A virtual module the project does not contain is left as it is.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0462-virtual-module-ids.md`.

## Contract impact
Object paths of virtual modules can change once after an upgrade and a project upload: say so in the changelog.
