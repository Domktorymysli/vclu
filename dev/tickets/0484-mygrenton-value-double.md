# #484: Dashboards from myGrenton show the two-value widget

- **Type:** bug
- **Area:** grenton
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A myGrenton widget with two values on one tile (`VALUE_DOUBLE`, e.g. a weather station's temperature and humidity) is imported as dashboard widgets instead of being skipped.

## Context
The import of myGrenton interfaces (`pkg/omproject/mygrenton.go`) skips `VALUE_DOUBLE` as "widget type not supported"; a user's weather station page lost all five of its tiles. The widget has a left and a right half (`componentLeft`, `componentRight`), each with `label`, `unit`, `valueType`, `precision` and a `value` read like `VALUE_V2`'s.

## Design
- Each half becomes a status widget of its own (ids `w<n>_1`, `w<n>_2`), with its label (the widget's label when the half has none), unit and decimals as `VALUE_V2`.
- A half left empty in Object Manager (no CLU in its value) gives no widget and no left-out note.

## Files
- `pkg/omproject/mygrenton.go`
- `pkg/omproject/mygrenton_test.go`

## Acceptance criteria
- [ ] A `VALUE_DOUBLE` with two bound halves gives two status widgets with their labels, units and decimals (test).
- [ ] A half without a label takes the widget's; an empty half is skipped quietly (test).
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0484-mygrenton-value-double.md`.

## Contract impact
None.
