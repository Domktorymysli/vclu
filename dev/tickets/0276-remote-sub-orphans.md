# #0276: Remote-CLU subscriptions: spaced clientDestroy, no orphaned sessions

- **Type:** bug
- **Area:** grenton
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** helpful for the final check (real CLU), not required for tests

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
vclu tears down remote-CLU client sessions reliably: every `clientDestroy` is sent without
waiting for an answer and spaced from the previous one, and no path drops a session locally
while leaving it registered on the CLU.

## Context
`pkg/lua/runtime/grenton/protocol/RemoteSubscription.lua` registers sessions on CLUs
(`SYSTEM:clientRegister`) and renews them in place. A CLU drops packets sent back-to-back (renews
are already spaced by `RENEW_MIN_SPACING_MS`). Paths that left sessions on the CLU until TTL:

1. `autoSubscribe` (start, "Sync now", a changed Sync list) destroyed the old sessions in a burst.
2. `destroyAll()` destroyed in a burst.
3. A failed renew in `refreshAll()` dropped the session locally without `clientDestroy`, then
   re-subscribed under a fresh `sessionID`.
4. A `clientRegister` whose answer was lost may still have created the session.

Some CLUs never answer `clientDestroy` (others answer with the session ID), so a destroy is
fire-and-forget and no answer is not an error.

The default `config.batchSize` (4) also made a CLU hold more sessions than needed; Object Manager
registers 28 entries per `clientRegister`.

## Files
- `pkg/lua/runtime/grenton/protocol/RemoteSubscription.lua`
- `pkg/config/config.go`, `web/templates/grenton.html` (default batch size)
- tests in `pkg/lua`

## Acceptance criteria
- [ ] All `clientDestroy` go through one queue, sent noreply, one per spacing (>= `RENEW_MIN_SPACING_MS`), also across series queued back to back — tests.
- [ ] Old sessions of a re-subscribe, a failed renew, an unanswered register and `destroyAll` are destroyed through that queue — tests and golden.
- [ ] Default `config.batchSize` raised to 8 (range 2–28 unchanged).
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] Changelog entry in `changelog.d/`.

## Contract impact
Grenton remote-subscription behaviour only; no external contract change.
