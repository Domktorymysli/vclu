# pkg/zwave: native Z-Wave controller

Go side of `ZWave.lua` (decision `dev/decisions/0005-zwave-lua-api.md`, ticket #411).

| Package | What |
|---|---|
| `serialapi` | Serial API frames (INS12350), one transaction at a time, serial/TCP transports |
| `cc` | Command class codecs, pure functions; an unknown class decodes to `Unknown` |
| `security` | S2 crypto primitives; key types redact themselves and refuse JSON |
| `sim` | A simulated stick with scripted nodes; every test above `serialapi` runs against it |
| `.` | `Manager` (Lua bridge), `network` (one stick), inclusion, interview, reports, `Store` |

## Threads of a network
`run` owns the connection; a reader goroutine handles unsolicited frames (`handleFrame`) and must
never wait on the stick; the worker runs Lua's operations and interviews one at a time and may
wait (`ask`). Work the reader needs done on the stick (Supervision replies, finishing an
inclusion, a wake-up) goes through `enqueue`. A new blocking call on the reader deadlocks the
network as soon as the reply it waits for queues behind it.

## Sleeping nodes
`sleeps` is true once the stick gave the node's protocol info (`Generic != 0`) and the node is
neither listening nor FLiRS; `whenAwake` queues work until its Wake Up Notification. Before the
first interview finished, a battery node is still treated as sleeping (`TestSleepingNodeInterviewedAtWakeUp`).

## State and keys
`data/zwave/<homeId>.json` is the node table, `<homeId>.keys` the S2 keys (0600). MCP cannot read
either (`pkg/mcp/file_provider.go` allowlist); the backup carries both. Keys never go into an event,
a log line or Lua.

## Spec sources
The Serial API guide is public; the Z-Wave Alliance specs were not reachable while writing this, so
constants were checked against Z-Wave JS (MIT) and noted where used. Never read GPL/AGPL Z-Wave code;
Silicon Labs' MSLA repos are not open source either. Unverified on hardware: Long Range node list
request format, RemoveNode status layout with 16-bit ids, the Done status after stopping inclusion.

## Plugins (`zwave` permission)
The sandbox facade (`zwaveFacade` in `PluginSandbox.lua`) hands out only known nodes and read-only
objects. Known limits: a stopped plugin's commands already queued for a sleeping node still go out
at its wake-up; the grant's network list does not hide other networks' objects from `getObject`,
which every plugin reads under decision 0004.
