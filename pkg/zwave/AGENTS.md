# pkg/zwave: native Z-Wave controller

Go side of `ZWave.lua` (decision `dev/decisions/0005-zwave-lua-api.md`, ticket #411).

| Package | What |
|---|---|
| `serialapi` | Serial API frames (INS12350), one transaction at a time, serial/TCP transports |
| `cc` | Command class codecs, pure functions; an unknown class decodes to `Unknown` |
| `security` | S2 crypto primitives; key types redact themselves and refuse JSON |
| `s2` | S2 command codec and `Engine` (SPAN table, sequence numbers, MPAN), shared by controller and sim |
| `sim` | A simulated stick with scripted nodes; every test above `serialapi` runs against it |
| `.` | `Manager` (Lua bridge), `network` (one stick), inclusion, interview, reports, `Store` |

## Threads of a network
`run` owns the connection; a reader goroutine handles unsolicited frames (`handleFrame`) and must
never wait on the stick; the worker runs Lua's operations and interviews one at a time and may
wait (`ask`). Work the reader needs done on the stick (Supervision replies, finishing an
inclusion, a wake-up) goes through `enqueue`. A new blocking call on the reader deadlocks the
network as soon as the reply it waits for queues behind it.

## S2
`secure.go`: `sendData` encapsulates for a node with granted classes (`s2Send`, one frame at a
time under `s2mu`) and never waits for the node. Commands (not key exchange) are kept for
`S2Verify`; a Nonce Report SOS counts a failure and one worker job (`resyncS2`) resends, after
the SOS reports in flight have arrived, one command per SOS under a fresh SPAN: resending per
SOS at once cascades, each resend sealed with an entropy input the next SOS already replaced.
Frames crossing on air use the same SPAN nonce; `Engine` accepts the peer's next frame under the
nonce it just sent (`TestCrossingFramesShareANonce`), without that back-to-back commands
desynchronise. Nonce Reports the
reader owes a node go out on their own goroutine (`transmitAsync`), never through `enqueue`:
during bootstrapping the worker is waiting for exactly the frame that needs that nonce.
Decrypted Security 2 commands (Network Key Report carries a key) never reach `emit`; a plain frame
from a secure node passes only for classes in `InsecureClasses` and not in `SecureClasses`
(`TestS2PlainReportFromSecureNodeIgnored`). While the PIN is awaited the node's KEX Set echo
cannot be decrypted and is dropped silently; once the temporary key is set the controller asks
for it again with a Nonce Report SOS, and two failures under that key mean a wrong PIN.
Recovering from a panic does not release `n.mu`: guards (`ready`) are the fix, `recover` only a
backstop.
A peer's sequence number is shared by Nonce Get, Nonce Report and Message Encapsulation:
`AnswerNonceGet` and `HandleNonceReport` drop a repeat, or a retransmitted Nonce Get replaces
the entropy input the node already sealed with (`TestS2DuplicateNonceGetAnsweredOnce`).
A singlecast follow-up (MGRP) advances the MPAN only when its multicast was missed
(`TestS2UnknownMulticastGroupResyncs`). Key exchange frames are never resent after a Nonce
Report SOS (the worker waits in `bootstrap`): a node that sends one twice as new frames can
end in a step timeout (`TestS2KEXCommandSentTwice`).
To test the controller's S2 without mirroring `s2.Engine`, script the node by hand
(`handnode_test.go`: frames from the security primitives) or with `sim.SecureNode.ScriptKEX`.

## Stick restart, payload size
A `SerialAPIStarted` mid-session fails the call in progress (`serialapi.ErrRestarted`) and resets
the id width to 8-bit in `Conn`; `restarted` clears inclusion and sets 16-bit ids again on the
same connection. No reconnect: the stick kept region, home id and nodes, and sticks that announce
a start on every port open would loop. The max payload is read at start (`readMaxPayload`);
`transmit` and `s2SendTry` refuse longer frames, `s2SendTry` resets the SPAN it just used.

## Sleeping nodes
`sleeps` is true once the stick gave the node's protocol info (`Generic != 0`) and the node is
neither listening nor FLiRS; `whenAwake` queues work until its Wake Up Notification. Before the
first interview finished, a battery node is still treated as sleeping (`TestSleepingNodeInterviewedAtWakeUp`).
A node that stops acknowledging (`txError`) ends the interview unfinished; a question acked but
not answered marks the node `Partial`, usable and interviewed again at start or wake-up, at most
`maxInterviewTries` times. Sim nodes answer Version and Manufacturer Specific; `Sim.Mute` silences a class.

## State and keys
`data/zwave/<homeId>.json` is the node table, `<homeId>.keys` the S2 keys (0600). MCP cannot read
either (`pkg/mcp/file_provider.go` allowlist); the backup carries both. Keys never go into an event,
a log line or Lua.

## Independent vectors
Real S2 frames from Z-Wave-Alliance/z-wave-tools-core (BSD-3) decrypt in `s2/vectors_ztc_test.go`
and our replies encrypt to the sniffed bytes: the 8-bit auth data layout, message length and SPAN
mixing agree with another implementation. Long Range auth data is not covered (its upstream
vector does not authenticate). Vectors only, never code; sources in THIRD-PARTY-NOTICES.

## S2 traps from the review
- A frame from a secure node is tried only with its highest granted key: trying every granted
  class let anyone with the shared Unauthenticated key forge an Authenticated node's reports
  (`TestReviewS2UnauthenticatedKeyCannotSpoofAuthenticatedNode`).
- Without the node's secure class list, every plain frame from it is dropped (fail closed).
- A late Serial API response after a timeout is dropped for one response timeout, so it never
  answers the next call of the same function (`TestReviewStaleResponseNotTakenByNextCall`).
- Seen once with the old blocking S2 send: the reader's Nonce Report and a resync crossing for the
  same node never settled. Not reproduced since sends stopped waiting; watch for it on hardware.

## Spec sources
The Serial API guide is public; the Z-Wave Alliance specs were not reachable while writing this, so
constants were checked against Z-Wave JS (MIT) and noted where used. Never read GPL/AGPL Z-Wave code;
Silicon Labs' MSLA repos are not open source either. Unverified on hardware: Long Range node list
request format, RemoveNode status layout with 16-bit ids, the Done status after stopping inclusion,
the one-byte max payload answers, KEX Fail Cancel as the answer to a CSA request,
everything S2 (the simulator shares `s2.Engine`, so a symmetric mistake passes the tests): the
auth data layout and message length, Long Range keys and 16-bit ids in the auth data, the
`S2Verify` window, nodes accepting S2 for classes they list only in the NIF.

## Plugins (`zwave` permission)
The sandbox facade (`zwaveFacade` in `PluginSandbox.lua`) hands out only known nodes and read-only
objects. Known limits: a stopped plugin's commands already queued for a sleeping node still go out
at its wake-up; the grant's network list does not hide other networks' objects from `getObject`,
which every plugin reads under decision 0004.
