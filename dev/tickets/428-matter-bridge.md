# #428: Matter in the core: vclu as a Matter bridge, and later a controller, in Go

- **Type:** feature
- **Area:** matter (new), homekit, lua-runtime, plugins
- **Size:** L
- **Epic:** —
- **Blocked by:** the Matter library reaching its bridge milestone (see Context)
- **Skill:** —
- **Needs hardware:** an Apple Home hub (HomePod or Apple TV), a second ecosystem for multi-admin
  (Google Home or Alexa); for the controller part, one Matter-over-Wi-Fi device (a plug)

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
Objects exposed with `expose()` also appear in Apple Home, Google Home and Alexa through Matter,
served by vclu itself in Go, with no matter-server, Python or Node.js beside it; later, vclu also
commissions and drives Matter devices the same way, replacing the matter-server plugin.

## Context
**Why native.** Today Matter devices reach vclu only through the plugin vclu-plugins#27, which
talks to matter-server (Python) over a WebSocket (#338). That is a second service on every install,
and it does not make vclu a Matter device at all. HomeKit works natively (`pkg/homekit`), but only
for Apple; Matter covers Apple, Google and Alexa with one bridge.

**The library.** Matter itself is written as a separate Go library, `vclu-loom`
(Apache-2.0, stdlib and golang.org/x only, not yet public). It is built from the Matter Core
specification and checked against the official connectedhomeip test vectors and chip-tool. Its
milestones:
- M0 data, TLV, generated clusters, pairing codes, crypto: done;
- M1 chip-tool commissions a loom device over IP and reads Basic Information;
- M2 a dimmable light in Apple Home, survives restart, a second admin;
- M3 bridge: aggregator, bridged devices added and removed at runtime, stable endpoints;
- M5 controller: commission and drive other devices (replaces matter-server).

This ticket starts at M3 (bridge, scope 1-4 below); the controller part (scope 5) waits for M5.
vclu uses the library through its public API only; Matter fixes go to the library, not to vclu.

**Configuration lives in code**, like HomeKit: what is exposed comes from `expose()`, not from
a settings page. Pairing data (fabrics, operational keys, ACLs, endpoint numbers) is runtime state
the library persists in `data/`, with 0600 and never logged, exported or exposed to Lua or MCP.

**Lua API sketch** (match `expose` and the HomeKit bridge before fixing names; no option tables):

```lua
-- the bridge starts when anything is exposed, as HomeKit does
expose(CLU212345678.DOU0001, "light")        -- now in HA, HomeKit and Matter

Matter.bridge():name("vclu")                  -- optional: bridge name, off switch
Matter.bridge():pairing()                     -- QR and manual code for the panel or an agent
Matter.bridge():fabrics()                     -- who is paired (Apple, Google...), remove one
```

**Endpoint numbers are forever**, like HomeKit accessory ids: rooms and automations in the
ecosystems hang on them. Keep them per path, never reuse one of a removed object (same rule as
`pkg/homekit/aid_store.go`).

**Device type mapping** follows what `pkg/homekit/accessory_factory.go` already does per object
type: light (On/Off, Dimmable, Color), switch/outlet, cover (Window Covering), thermostat,
sensors (temperature, humidity, contact, occupancy), button (Generic Switch). Satel stays
read-only, as in HomeKit.

## Scope, in order
1. **Bridge.** `pkg/matter`: start the library node with an Aggregator, map exposed objects to
   bridged endpoints, state from vclu to Matter attributes, commands from Matter to `set`/`execute`.
2. **Commissioning.** QR and manual code shown in the panel and returned by MCP; commissioning
   window opened on request; list and remove fabrics.
3. **Persistence and identity.** Fabrics, keys and endpoint map in `data/`; vendor and product
   IDs are the test ones (0xFFF1) until certification is decided.
4. **Coexistence with HomeKit.** Both bridges can run at once; mDNS for both without conflicts.
5. **Controller (after loom M5).** `Matter.device(...)` objects for commissioned devices, in the
   registry like any other, so `expose`, history, dashboards and MCP work; plugin permission
   `matter` for raw cluster access. Then vclu-plugins#27 is deprecated.

Out of scope: Thread and BLE commissioning (loom M6), certification, OTA of devices.

## Files
- `pkg/matter/` (new: bridge, mapping, `AGENTS.md`)
- `pkg/lua/runtime/core/` (`Matter` object; `expose` hook)
- `pkg/web/` (pairing code in the panel), `pkg/mcp/` (pairing tool)
- `go.mod` (the library)

## Acceptance criteria
- [ ] `go test ./pkg/matter/...`: each mapped object type against the library's in-memory node; endpoint numbers survive restart and are not reused.
- [ ] chip-tool commissions vclu, reads and writes a bridged light (script in `dev/`, run by hand).
- [ ] Hardware: Apple Home adds the bridge, lights, a cover and a thermostat work and survive a vclu restart; Google Home or Alexa added as a second admin.
- [ ] Pairing secrets absent from logs, Lua and MCP (test).
- [ ] HomeKit and Matter run together without breaking each other's discovery.
- [ ] `pkg/matter/AGENTS.md` with the traps found on hardware.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/428-matter.md`.

## Contract impact
New Lua API (`Matter`) and, for the controller part, a plugin permission `matter`: a decision
record in `dev/decisions/` fixes the names before code lands. `expose()` gains a third target
without changing its signature.
