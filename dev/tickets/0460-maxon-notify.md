# #460: maxOn: the notification about an output that did not switch off

- **Type:** bug
- **Area:** lua-runtime
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
When `:maxOn` cannot switch an output off, the household gets a notification it understands, sent as the owner agreed.

## Context
`pkg/lua/runtime/core/OutputGuard.lua` (#417, v1.16.0) retries a failed off with backoff (10 s doubling up to 5 min). From the second failure it logs at error level and sends `Cloud.notify` once: title "Output not switched off", body "<path> is on past its maxOn and did not switch off (<why>). vclu keeps trying." When the output finally goes off it sends a second one, "Output switched off". A missing value for 60 s while a window is open sends "Output state unknown".

What is wrong:
- the texts are English and name the registry path (`CLU212345678.DOU0001`), not the device; a Polish household reads "is on past its maxOn";
- the reason (`why`) is an internal error string;
- when to notify (from the second failure, a second notification after the off) was not agreed with the owner: ticket #417 only said "retried with backoff, logged at error level and sent as a notification".

The docs (tutorial 30, expose API) leave the notification out until this is settled.

## To decide (owner) before implementing
1. When the first notification goes: at the first failed off, or from the second (today).
2. Whether a notification follows once the output is off (today: yes).
3. Who gets it: since #363 the route of the sender `system:maxOn` (a push to everyone in the home by default; the Powiadomienia page or `Notify.route('system:maxOn', {...})` changes it), or a default of admins only.

## Files
- `pkg/lua/runtime/core/OutputGuard.lua`
- its tests (`pkg/lua/*outputguard*_test.go` or wherever #417's are)

## Acceptance criteria
- [ ] The notification names the device by its `expose()` name (and area when set), falls back to the path only without one.
- [ ] Texts in the home's language (Polish and English), short, no internal error strings: e.g. "Pompa (Kotłownia) nie wyłączyła się po 30 min. vclu próbuje dalej." and "Pompa (Kotłownia) jest już wyłączona."
- [ ] "Output state unknown" gets the same treatment.
- [ ] Timing and recipients as decided above; a test for each notification (when it goes, when it does not).
- [ ] The log lines keep the path (for support) and stay in English.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0460-maxon-notify.md`.
- [ ] Once merged, the notification is described in docs.vclu.pl (tutorial 30, expose API).

## Contract impact
None: the notification text is not a contract.
