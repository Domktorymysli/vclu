# #487: A list widget's item can be edited in place

- **Type:** feature
- **Area:** web
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A tap on an item's text in a `section:list` opens a field with that text; saving it calls the module's or plugin's `onEdit(itemId, text)`, in the panel and in the apps.

## Context
The list widget has `onToggle`, `onDelete` and `onAdd` (`pkg/lua/runtime/core/Dashboard.lua`, `TextW.LIST_KEYS`, the `list` branch of the action handler). A plugin (a shopping list) has no way to fix a typo in an item but a separate "fix an item" field where the user retypes the whole item. The apps (iOS, Android) draw the list from the same widget JSON and send the same actions.

## Design
- `opts.onEdit = function(itemId, text)`: return values as `onAdd`/`input`'s `onSubmit` (false or nil with a message refuses, shown under the field; a string is a toast).
- The widget's `capabilities` gain `edit` (true when `onEdit` is set); an app or panel without edit support ignores it.
- Action `edit` with value `{id, text}`: the id must be one `getItems()` gives now (as `toggle`/`delete`), the text passes the same checks as `add` (`maxLength`, trimmed, not empty).
- Panel: a tap on the item's text, when `capabilities.edit`, turns it into a field with the current text; Enter saves, Esc or leaving the field cancels; the checkbox and delete button stay as they are.
- Apps: the same, in a follow-up of each app; the contract is the widget JSON above.
- Through the cloud the action goes like the other list actions; `readonly` refuses it like `add`.

## Files
- `pkg/lua/runtime/core/Dashboard.lua` (LIST_KEYS, capabilities, action `edit`)
- `pkg/mcp/tools_dev.go` (the `list` description)
- the dashboard page's list widget in `web/`
- the docs page for the list widget

## Acceptance criteria
- [ ] `onEdit` gets the item's id as `getItems` gave it and the trimmed text; an unknown id, a missing `onEdit` or a text over `maxLength` is refused (Lua tests).
- [ ] `capabilities.edit` is true only with `onEdit` (test).
- [ ] A readonly viewer cannot edit (test).
- [ ] In the panel a tap on the text edits it; Enter saves, Esc cancels (e2e).
- [ ] The sandbox parity test passes.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0487-list-edit.md`.

## Contract impact
Dashboard widget JSON: a new capability and action (additive). The apps need a release to offer it; older apps go on without it.
