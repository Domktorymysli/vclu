# #374: Dashboards: a framed page (`:frame`) for a Grafana panel or another page on the home network

- **Type:** feature
- **Area:** web
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A house's own dashboard shows another page (a Grafana panel, a device's page, another dashboard) in a tile, in a sandbox, without vclu carrying that page anywhere.

## Context
The narrow part of #357 point 3: a framed page, not an HTML widget with an API to the house. The image widget (`:image` in `pkg/lua/runtime/core/Dashboard.lua`, drawn in `web/static/js/dashboard.js`) is the shape to follow. The page loads from the viewer's device. The tile stays at home: the cloud carries neither it nor its address, so remote viewers and the apps do not get it.

## Files
- `pkg/lua/runtime/core/Dashboard.lua` (builder, checks, serialisation)
- `web/static/js/dashboard.js`, `web/static/css/` (the tile)
- docs: dashboards (widgets), `docs/ai/` reference

## Acceptance criteria
- [x] `:frame(id, label, url, opts)` takes `http://` or `https://` up to 2048 characters, `opts.height` (px) or `opts.aspect` (`"16:9"`), `opts.fullscreen`; anything else is refused at the line that sets it (`TestDashboardFrame`).
- [x] A plugin's dashboard cannot add one (`TestDashboardFramePluginRefused`).
- [x] The definition carries the widget; the panel draws an iframe with `sandbox` (scripts, forms; no top navigation), `allow-same-origin` only when the address is on another origin than vclu, `referrerpolicy="no-referrer"`, `loading="lazy"`.
- [x] A page that cannot be shown leaves the label and an "Open" link.
- [x] A remote viewer's definition has no frame (`TestDashboardFrameNotRemote`); `opts.remote` is refused.
- [x] Docs say the page loads from the viewer's device, not from vclu, and that the tile is not shown through the cloud.
- [x] `go test ./...` and `go test -race ./...` pass.
- [x] A changelog entry in `changelog.d/0374-dashboard-frame.md`.

## Contract impact
A new widget type in the local dashboard definition only; the remote definition never has it (dashboard definition contract, additive; nothing for the apps).
