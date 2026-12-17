# #443: One access table component for /access and the integration pages

- **Type:** refactor
- **Area:** access-control
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
Access levels are edited with one reusable component: an overview of every integration on /access and a one-column table on each integration's own page.

## Context
/access is one wide table with a `<select>` per integration (MQTT/HA, HomeKit, cloud, automations) plus MCP bot columns, and each new integration (Matter next) means edits in the template, the JS and the handler. A user setting up HomeKit looks for its objects on /homekit, not on /access.

## Files
- `pkg/web/access_columns.go`: the one list of integration columns
- `pkg/web/handle_web_access.go`, `handle_web_homekit.go`, `handle_web_mqtt.go`
- `web/templates/_access_table.html`, `access.html`, `homekit.html`, `mqtt.html`
- `web/static/js/access.js`, `homekit.js`

## Acceptance criteria
- [ ] Integration columns are defined once in Go; `/api/access` builds levels from that list and returns `columns` (key, icon, label, hint, lua), with the existing fields unchanged.
- [ ] One template partial `access_table` is used by /access, /homekit and /mqtt.
- [ ] `AccessControl` takes `integrations`, `cell` (`badge`/`select`), `filter`, `bots`, `onChange` and finds its elements inside its own root.
- [ ] /access shows compact F/R/H badges; clicking one changes the level; a column header sets that column for the selected rows.
- [ ] Lua-decided cloud and automations cells stay non-editable; bot columns and `/api/access/bot` work as before.
- [ ] A new integration is one entry in the column list plus one partial include on its page.
- [ ] `go test ./...` and `go test -race ./...` pass.

## Contract impact
None: `/api/access` only gains a `columns` field.
