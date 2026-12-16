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

**The library.** Matter itself is written as a separate Go library,
[`vclu-loom`](https://github.com/Domktorymysli/vclu-loom) (Apache-2.0, stdlib and golang.org/x only). It is built from the Matter Core specification and
checked against the official connectedhomeip test vectors, chip-tool, the CSA certification test
scripts and Home Assistant's Matter server as a second admin. Its milestones:
- M0 data, TLV, generated clusters, pairing codes, crypto: done;
- M1 chip-tool commissions a loom device over IP and reads Basic Information: done;
- M2 subscriptions, events, a dimmable light that survives restart, a second admin: done
  (tested with Home Assistant; Apple Home needs a hub and is not tested yet);
- M3 bridge: aggregator, bridged devices added and removed at runtime, stable endpoints: done;
- M5 controller: commissions devices over IP (QR or manual code), reads, subscribes, invokes,
  writes, multi-admin: done (tested with CHIP's example apps, chip-tool and Home Assistant's Matter
  server); no Wi-Fi/Thread network setup and no DCL trust list yet.

Scope 1-7 below can start now.

**Behaviour already fixed in the library** (vclu only supplies the callbacks):
- a Matter command is answered SUCCESS only after vclu confirms it (the CLU executed it); on an
  error or after 5 s the controller gets a failure and the attribute goes back to its old value;
- a device vclu marks unreachable answers every command with FAILURE at once;
- the endpoint number stays with the object's path forever, also after removal and re-adding;
- the UniqueID the ecosystems see is a keyed hash, so CLU serial numbers do not leave the house.
vclu uses the library through its public API only; Matter fixes go to the library, not to vclu.

**What is exposed lives in code**, like HomeKit: `expose()` decides what goes to Matter. The
bridge itself is managed on a **Matter page in the panel** (scope 5), like the Grenton, Satel and
HomeKit pages, and is **off by default** (decided 15.12.2026), so an update changes nothing on the network
of users who do not turn it on. Pairing data (fabrics, operational keys, ACLs, endpoint numbers) is runtime state
the library persists in `data/`, with 0600 and never logged, exported or exposed to Lua or MCP.

**Lua API sketch** (match `expose` and the HomeKit bridge before fixing names; no option tables):

```lua
expose(CLU212345678.DOU0001, "light")        -- in HA, HomeKit and, when the bridge is on, Matter

Matter.bridge():name("vclu")                  -- turns the bridge on from code (or the panel), unless switched off on the panel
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
5. **Matter page in the panel** (like `pkg/web/handle_web_homekit.go` and the Satel page):
   - bridge on/off, name, port, status (running, device count, paired ecosystems); off on the
     page wins over `Matter.bridge()` in code across reloads and restarts, with a hint while
     code asks for the bridge the page keeps off;
   - QR and manual pairing code; "open pairing window for 15 min" to add another ecosystem;
   - paired ecosystems (fabrics) with the date added and a remove button;
   - devices in the bridge: name, type, endpoint number, state, reachable; a switch to leave one
     out of Matter without editing code (stored like other panel settings, not in `expose()`);
     why a device is hidden or read-only (access profile, Satel, `expose()`).
   - access profiles: integration `matter` as HomeKit has (a column on the access page); hidden
     objects are not bridged, readonly ones refuse commands; changes apply without a restart.
6. **MCP**: the same status and the pairing code as a tool; never keys or the passcode verifier.
7. **Controller.** `Matter.device(...)` objects for commissioned devices, in the
   registry like any other, so `expose`, history, dashboards and MCP work; plugin permission
   `matter` for raw cluster access. On the Matter page: "add a Matter device" (enter the code from
   the box) and a list of those devices. Then vclu-plugins#27 is deprecated.

Out of scope: Thread and BLE commissioning (loom M6), certification, OTA of devices, more than
one bridge (one bridge only; several bridges with different device sets may come later).

## Files
- `pkg/matter/` (new: bridge, mapping, `AGENTS.md`)
- `pkg/lua/runtime/core/` (`Matter` object; `expose` hook)
- `pkg/web/` (Matter page: `handle_web_matter.go`, template, i18n), `pkg/mcp/` (status and pairing tool)
- `go.mod` (the library)

## Acceptance criteria
- [ ] `go test ./pkg/matter/...`: each mapped object type against the library's in-memory node; endpoint numbers survive restart and are not reused.
- [ ] chip-tool commissions vclu, reads and writes a bridged light (script in `dev/`, run by hand).
- [ ] Home Assistant (from an iPhone or the HA UI) adds the bridge; lights, a plug and sensors work and survive a vclu restart; a second ecosystem added through the pairing window; removing it on the Matter page leaves the first working.
- [ ] Matter page: on/off, QR code, fabrics list with remove, device list with the leave-out switch; the panel pages' existing tests pattern.
- [ ] Off on the Matter page stays off after a Lua reload and a restart with `Matter.bridge():name()` in code (test).
- [ ] The Matter access profile: a hidden object is not in the Aggregator's PartsList, a readonly one answers FAILURE without a Lua call, a change applies without a restart (test).
- [ ] Apple Home, when a hub is available: the same as Home Assistant.
- [ ] Pairing secrets absent from logs, Lua and MCP (test).
- [ ] HomeKit and Matter run together without breaking each other's discovery.
- [ ] `pkg/matter/AGENTS.md` with the traps found on hardware.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/428-matter.md`.

## Contract impact
New Lua API (`Matter`) and, for the controller part, a plugin permission `matter`: a decision
record in `dev/decisions/` fixes the names before code lands. `expose()` gains a third target
without changing its signature.
