# #300: Grenton frames handled only under the key a CLU accepts them with

- **Type:** bug
- **Area:** grenton
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** Object Manager (1.13.1 and 1.14.1) to check pairing and sending a project end to end

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
vclu handles each frame type only under the key a CLU accepts it with, and ignores the frame
otherwise, the way a CLU does.

## Context
- A CLU decrypts with its current key and, when that fails, tries the discovery key; under the
  discovery key it handles only `req_discovery_clu`. After discovery it switches to the temporary
  key (PIN and the IV from its answer), which carries `req_set_clu_ip` and `set_key`; `set_key`
  moves it to the project key, used for everything else (`req:` Lua, `req_start_ftp`, `req_reset`,
  TFTP start).
- vclu tries the discovery key and the project key for every frame and dispatches whatever it can
  read (`processBroadcastCommand` in `pkg/server/server.go`). A unicast frame that the unicast keys
  cannot read falls through to the same path. Only `StartTFTPd` checks which key it came under.
- The table, one row per frame type:

  | Frame | Discovery key | Temporary key | Project key |
  |---|---|---|---|
  | `req_discovery_clu`, `dscvr` | yes | yes | yes |
  | `req_set_clu_ip` | — | yes | yes |
  | `set_key` | — | yes | yes |
  | `req:` (Lua) | — | — | yes |
  | `req_start_ftp`, `StartTFTPd` | — | — | yes |
  | `req_reset` | — | — | yes |

  A CLU holds one key at a time and takes any frame under it; vclu holds the temporary and the
  project key together, so the temporary key carries only what pairing needs.
  Check the `req_set_clu_ip` row against Object Manager first: the log in `handleSetCluIP` records
  the key it came under; if some Object Manager flow sends it under the discovery key, keep that
  and note it here.
- A frame refused by the table gets no answer and one log line naming the frame type and the key
  (never the key itself; `keyName`).
- Replies keep using the key the request came under.

## Files
- `pkg/server/server.go` (`processBroadcastCommand`, `processUnicastCommand`)
- `pkg/server/server_discovery.go` (`handleSetKeyRequest`)
- `pkg/server/handle_set_clu_ip.go`, `handle_start_ftp.go`, `handle_reset.go`,
  `handle_lua_script_request.go`
- tests in `pkg/server`

## Acceptance criteria
- [ ] A test sends every frame type in the table under each of the three keys, unicast and
      broadcast, and checks which ones get an answer and change state (key, IP, TFTP, reset, Lua run).
- [ ] Pairing in a test runs discovery → `req_set_clu_ip` → `set_key` → `req:` and ends with the
      new project key in use.
- [ ] Checked with Object Manager 1.13.1 and 1.14.1: discovery, PIN, IP, sending the project,
      clearing, the diagnostic pack.
- [ ] Remote CLUs calling vclu (`VCLU:execute`) and vclu e2e pairing tests still pass.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/300-frame-keys.md`.

## Contract impact
Grenton protocol behaviour of vclu as a CLU: frames a CLU ignores are now ignored. No config change,
no decision record.
