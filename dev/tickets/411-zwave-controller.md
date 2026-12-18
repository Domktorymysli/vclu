# #411: Native Z-Wave controller in the core

- **Type:** feature
- **Area:** zwave (new), lua-runtime, plugins
- **Size:** L (2-3 weeks)
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** Home Assistant Connect ZWA-2 (EU, 800 series, EFR32ZG23); Shelly Wave Plug S LR, Shelly Wave Dimmer EU LR, Aeotec Door Window Sensor 8 (all S2 and Long Range, the Shellys also mesh)

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
vclu drives a Z-Wave network itself, in Go, through a Silicon Labs Serial API controller
(USB or TCP), with no Z-Wave JS, Node.js or MQTT bridge in between; the network, its nodes
and inclusion are declared and driven from Lua, like every other integration.

## Context
**Why native.** The alternative, Z-Wave JS UI over MQTT (the Zigbee2MQTT model), adds a Node.js
service to every install. A Go driver keeps vclu a single binary on a Raspberry Pi.

**Controller.** Any 800-series stick with the standard Silicon Labs Serial API firmware. Reference
stick: HA Connect ZWA-2. Notes for it:
- one SKU for all regions: the driver sets the RF region itself at start (`SetRFRegion`,
  EU or EU Long Range) and reads it back; Home Assistant does this for HA users, nobody does it for us;
- in its Wi-Fi/PoE mode the same Serial API is served over TCP, so the transport is an interface
  with a serial (`go.bug.st/serial`, already in `go.mod`) and a TCP implementation;
- the stick's own firmware is updated with Nabu Casa's tools, not by vclu.
Do not target 700-series sticks; they may work but are not tested.

**Sources.** Public: Silicon Labs INS12350 *Serial API Host Application Programming Guide*.
The current Z-Wave Alliance specifications (S2, Long Range) and the Compliance Test Tool are for
members only. Z-Wave JS (MIT) confirms layouts and constants; Z-Wave-Alliance/z-wave-tools-core
(BSD-3) gives real S2 frames as test vectors. Test vectors taken go into `THIRD-PARTY-NOTICES`;
no code is copied. Never read GPL/AGPL Z-Wave code; Silicon Labs' MSLA repositories may be read
for test ideas only, nothing is copied from them.

**Configuration lives in code.** No config forms, no settings page and no state the user edits in
the panel. A module declares the controller and names the nodes; inclusion, exclusion and parameters
are Lua calls (from a module, `vclu_exec` or an agent). The node table the stick and the interview
produce (home ID, node IDs, command classes, granted keys, S2 keys) is runtime state the driver
persists in `data/`; it is not user configuration. A UI (inclusion wizard, parameter editor,
network map) is a plugin built on this API later, so the API must give a plugin everything it
needs: node list and interview data, inclusion progress events, the S2 PIN/DSK request, parameter
read/write.

**Lua API** (fixed in `dev/decisions/0005-zwave-lua-api.md`; match the closest existing pattern before fixing names, see
`Dashboard.new(...):name()` and `expose`; no option-table variants):

```lua
local zw = ZWave.new("zwave"):serial("/dev/ttyACM0"):region("eu_lr")
-- or ZWave.new("zwave"):tcp("192.168.0.70", port)   -- port of the stick's TCP mode

zw:node(5):name("lampa_salon")          -- a registry object, exposable like any other
expose(zw:node(5):dimmer(), "light")

zw:include()                            -- starts inclusion; progress through events
zw:onDsk(function(req) req:pin("12345") end)   -- S2: first 5 digits of the DSK
zw:exclude()
zw:node(5):setParam(3, 10)              -- parameter 3 = 10 (size from the interview)

-- raw access, the Z-Wave counterpart of Modbus.request: any command class, any device
zw:node(5):send(0x25, 0x01, {0xFF})     -- CC, command, payload; S2 encapsulation automatic
zw:node(5):onFrame(function(cc, cmd, payload) end)   -- every frame, also unknown CCs
```

**Devices the core does not know** are handled in Lua the way Modbus devices are: device-specific
behaviour in Z-Wave is mostly Configuration parameters (generic `setParam`, numbers from the device
manual) and, rarely, a class outside the MVP or a manufacturer-proprietary one, which `send` and
`onFrame` cover. A module or plugin can implement a whole command class this way; the
security layer stays in Go, so raw frames never carry or reveal keys.

Node objects follow the registry and `get`/`set`/`execute` conventions of existing objects, so
`expose`, HomeKit, HA, history, dashboards and MCP work without Z-Wave-specific code.

**Plugins** reach Z-Wave only through a new plugin permission `zwave` (next to the reserved
`gpio`, `i2c` in `pkg/plugins/manifest.go`), granted by the user. Inclusion and S2 keys are
security-critical: a plugin may start inclusion and answer the PIN request, never read network keys.

## Scope, in order
1. **Transport and Serial API.** Frame layer (SOF/ACK/NAK/CAN, checksum, retransmissions with the
   spec timeouts), request/response/callback matching, a serialised send queue. Start-up:
   `GetCapabilities`, `GetControllerCapabilities`, `GetInitData`, region set/check, home ID and node list.
   Reconnect after the stick is unplugged or the TCP link drops.
2. **Network management without security.** Inclusion, exclusion, remove failed node, node
   interview (NIF, Version, Manufacturer Specific, Z-Wave Plus Info), interview persisted and
   resumed after restart. Wake Up queue for battery nodes.
3. **Command classes (MVP).** Basic, Binary Switch, Multilevel Switch, Multilevel Sensor, Meter,
   Notification, Battery, Wake Up, Configuration, Association, Multi Channel (endpoints as separate
   objects), Supervision, Central Scene. Unsupported classes are listed on the node, not fatal.
   Raw `send` and `onFrame` work for every class, known or not.
4. **S2 security.** Bootstrapping (KEX, ECDH X25519, DSK/PIN), key classes S2 Unauthenticated,
   Authenticated, Access Control; S2 encapsulation (AES-CCM, CMAC key derivation, CTR_DRBG, SPAN
   and MPAN, nonce resync). Network keys generated once, stored in `data/` with 0600 and never
   logged, exported or exposed to Lua. S0 is out of scope (legacy locks only).
5. **Long Range.** LR node IDs (16-bit), LR inclusion (S2 mandatory; inclusion
   with DSK is enough here; SmartStart is a follow-up).
6. **Simulator.** `pkg/zwave/sim`: a fake controller speaking Serial API over `net.Pipe`, with
   scripted nodes (switch, dimmer, battery sensor, S2 node), used by the unit and contract tests.

Out of scope: SmartStart provisioning list, OTA of device firmware, network heal/route editing,
association groups UI, a device database with parameter names (follow-up; check the Z-Wave JS
config DB licence first).

## Files
- `pkg/zwave/` (new: `serialapi/`, `security/`, `cc/`, `sim/`, `AGENTS.md`)
- `pkg/lua/runtime/integrations/zwave/` (new: `ZWave.lua`, node objects)
- `pkg/plugins/manifest.go` (permission `zwave`)
- `THIRD-PARTY-NOTICES` if anything is taken over

## Acceptance criteria
- [ ] `go test ./pkg/zwave/...`: frame layer (checksum, NAK/CAN retry, timeouts), start-up sequence and region set against the simulator.
- [ ] Inclusion, interview, restart with persisted interview, exclusion: tests against the simulator.
- [ ] Each MVP command class: encode/decode tests, including Z-Wave JS's byte examples; node objects reach the registry and change on reports.
- [ ] S2: crypto against published vectors (RFC 4493, RFC 3610, NIST CAVP, RFC 7748) and real S2 frames from z-wave-tools-core; full bootstrapping with the simulated S2 node, wrong PIN fails cleanly; network keys absent from logs, Lua and MCP (test).
- [ ] Raw access: a Lua module drives a simulated node with a class outside the MVP through `send` and `onFrame`, plain and under S2.
- [ ] Lua: a module with `ZWave.new(...)` loads in the sandbox without hardware (`vclu_draft_test`), a node can be `expose`d to HA and HomeKit.
- [ ] Plugin without the `zwave` permission gets no Z-Wave API (test).
- [ ] Hardware, ZWA-2 over USB: include a plug, a dimmer and a battery sensor without security, one device with S2 Authenticated and one Long Range device; control and reports work after a vclu restart. Same controller over TCP.
- [ ] `pkg/zwave/AGENTS.md` with the traps found on hardware.
- [ ] Security review of `security/` by a separate reviewer before merge.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/411-zwave.md`.

## Contract impact
New Lua API (`ZWave`) and a new plugin permission `zwave`: both are contracts, so a decision
record in `dev/decisions/` fixes the API names and what the permission allows before the code lands.
Registry, `expose` and plugin API 2 otherwise unchanged.
