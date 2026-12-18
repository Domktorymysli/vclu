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
    It runs at every load of the script.
  - **The panel's off wins over code** (decided 16.12.2026). The Matter page's switch has three
    states in effect: never touched, on, off (`matter.panelOff` in `.vclu.json`). `:name()` sets
    the name and turns the bridge on unless the page switched it off; then it does nothing, and
    the bridge stays off across reloads and restarts until switched on on the page. The page
    shows a hint while code asks for a bridge it keeps off (`status().keptOff`).
  - `:status()` returns `{ enabled, running, name, port, devices, fabrics, windowOpen, error, keptOff }`.
  - No `:pairing()` (decided 18.12.2026): the codes never reach Lua.
  - `:name()` does not turn on a bridge never paired (decided 18.12.2026): its first start opens
    pairing, which needs a person logged in to the panel (not the API key, Lua or MCP).
  - `:fabrics()` returns `{ index, name, vendorId, added }` per paired ecosystem.
- **What goes in is `expose()`**, with no new option: every exposed object of a type the
  library has a device for. Leaving one out is its Matter access level Hidden (decided
  17.12.2026), set in the access table on the Matter or access page, not in code. The old
  `matter.excluded` list of `.vclu.json` is moved to Hidden once at start and cleared.
- **Matter respects the access profiles** as HomeKit does (decided 16.12.2026): integration
  `matter` in `access_control.yaml`, full-access by default, a Matter column on the access
  page. Hidden: not on the bridge. Readonly: on the bridge, every command answered FAILURE
  before Lua. A change applies without a restart (the page syncs the bridge; endpoint numbers
  stay reserved). An object hidden for MQTT, HomeKit and the cloud is not auto-exposed at all,
  so it is not in Matter either, whatever the Matter column says.
- **Pairing is the panel's:** opening the window and removing an ecosystem are on the Matter
  page (a web session, never the API key) and not in Lua or MCP. Every pairing window has a new
  code, shown only there (decided 18.12.2026); MCP's `vclu_matter` gives the status only, also
  with Dev Mode.
- **A device guarded by a PIN or a confirmation is read-only in Matter** (decided 18.12.2026):
  Matter has no way to ask for either.
- **Plugins get no `Matter`**: the plugin sandbox lists its globals and this is not one of them.
- Off by default (15.12.2026); settings in `.vclu.json` `matter` (enabled, panelOff, name, port,
  interface); pairing state in `data/matter/`.

## Consequences

`expose()` gains a third target without changing its signature. A plugin permission `matter`
(raw clusters, the controller, scope 7) is a later decision.
