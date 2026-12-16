# 0005: The Matter bridge's Lua API and where its settings live

- **Status:** proposed
- **Date:** 2026-12-16

## Context

Ticket #428 adds a Matter bridge in the core (vclu-loom). Scripts need to turn it on and read
its state; pairing and what goes in must stay where people manage them.

## Decision

- **One global, one bridge:** `Matter.bridge()` returns the bridge; its methods chain like
  `Dashboard.new`, no option tables.
  - `:name(n)` turns the bridge on with that name (NodeLabel, at most 32 bytes) and returns it.
    It runs at every load of the script; turning the bridge off is removing the call and the
    switch on the Matter page.
  - `:status()` returns `{ enabled, running, name, port, devices, fabrics, windowOpen, error }`.
  - `:pairing()` returns `{ qr, manual, windowOpen }` or `nil, err` when off.
  - `:fabrics()` returns `{ index, name, vendorId, added }` per paired ecosystem.
- **What goes in is `expose()`**, with no new option: every exposed object of a type the
  library has a device for. Leaving one out is a switch on the Matter page, stored in
  `.vclu.json` (`matter.excluded`), not in code.
- **Pairing is the panel's:** opening the window and removing an ecosystem are on the Matter
  page (a web session, never the API key) and not in Lua or MCP. MCP's `vclu_matter` gives the
  status, and the codes to a bot with Dev Mode.
- **Plugins get no `Matter`**: the plugin sandbox lists its globals and this is not one of them.
- Off by default (15.12.2026); settings in `.vclu.json` `matter` (enabled, name, port,
  interface, excluded); pairing state in `data/matter/`.

## Consequences

`expose()` gains a third target without changing its signature. A plugin permission `matter`
(raw clusters, the controller, scope 7) is a later decision.
