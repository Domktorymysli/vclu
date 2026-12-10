# #393: App action params worth asking for (`ask`), the calendar's time first

- **Type:** feature
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
vclu tells the cloud which optional action parameters are worth asking for when a voice command
did not say them, and the calendar's `add` marks its `time` so: "Dodaj do kalendarza dziś
spotkanie" is asked "Powiedz też: co to za wydarzenie, godzina początku." instead of adding an
all-day event at once.

## Context
The cloud's protocol got `AppActionParam.ask` (vclu cloud v1.7.3, its `docs/protocol.md`,
section `app_actions`): an optional parameter with `"ask": true` is asked for once, in the first
question of a voice conversation, together with a missing required one; an answer without it
("cały dzień") leaves it out. Without the field nothing changes, so an older vclu keeps working.

A parameter's `description` is read up to its first comma when the cloud asks for it
(`"godzina początku, bez niej cały dzień"` → "godzina początku"): the part after the comma is
for the model, not the question. The calendar's descriptions already follow this.

- `pkg/cloud/proto/messages.go`: `AppActionParam` (copied from the cloud's `proto/`).
- `pkg/lua/runtime/core/Calendar.lua`: the `add` action's params in the remote list
  (`time = { type = 'time', description = ... }`).
- Plugin actions (`pkg/plugins/actions.go`, `plugin.json` params): pass an `ask` a plugin
  declares on to the list, as `required` is.

## Files
- `pkg/cloud/proto/messages.go`
- `pkg/lua/runtime/core/Calendar.lua`
- `pkg/plugins/actions.go` (and where plugin.json params are read)
- `docs/` where plugin action params are described

## Acceptance criteria
- [ ] `AppActionParam` has `Ask bool \`json:"ask,omitempty"\``, the same as the cloud's
      `proto/app_actions.go`, with its comment.
- [ ] A remote calendar's `add` lists `time` with `ask = true`; `duration` and `list`'s `date`
      do not have it. A test reads the list and checks it.
- [ ] A plugin action param with `"ask": true` in `plugin.json` is listed with it; without it
      the field is left out. A test checks both.
- [ ] Plugin docs say what `ask` is for and how a description is read (up to the first comma).
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/<ticket>-voice-ask-params.md`: voice in the app asks for
      the time when a calendar entry is added without one.

## Contract impact
The cloud protocol (`pkg/cloud/proto`): one optional field added, the same in both copies.
Plugin `plugin.json` params: one optional key added. No decision record.
