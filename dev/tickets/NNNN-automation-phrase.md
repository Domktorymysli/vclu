# #NNNN: Automations: a spoken phrase as a trigger

- **Type:** feature
- **Area:** sandbox, web, mcp
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
An automation can wait for a phrase ("zapal kanapa"), and the cloud app can hand vCLU the words
someone said, which runs the automation that waits for them.

## Context
Today an automation starts from `on` (a device), `at` (a time) or `every` (an interval). A fourth
trigger, only at the top level:

```lua
local led = device("CLU212345678.DOU0001")

phrase({"zapal kanapa", "zapal kanapę"}, function() set(led, 0.4) end)
phrase({"zgaś kanapa", "zgaś kanapę"}, function() set(led, 0) end)
```

**Matching** is exact on the whole text, never a guess. Both sides are normalized: Unicode NFC,
lower case, punctuation to spaces, spaces collapsed and trimmed. Diacritics stay. Other word forms
are listed by the author. A phrase is 3 to 80 characters after normalizing; at most 10 per
automation, over all its `phrase()` calls.

**One phrase, one automation in the home.** Saving or enabling an automation whose phrase an
enabled one already has is refused with `phrase_taken`. The answer names that automation only when
the person may see it. Two that still meet (files edited by hand): neither runs, both say why.

**Running.** `POST /_cloud/automation-phrase` with `{"text": "..."}`, as the person in the actor
header. vCLU matches and runs in one call, so the cloud keeps no copy of the phrases
(the path is outside `/_cloud/automations/`, where "phrase" is a valid automation id):

- nothing matches: `{"matched": false}`
- it ran: `{"matched": true, "id": "...", "name": "...", "run": {...}}`, the run with its effects
- it matched but automations are paused: `matched` with `reason: "paused"`, no run

**Who may run it.** Anyone in the home, not only the author, who from the app has full access to
each declared device the automation may control and sees the others. For anyone else the answer is
`{"matched": false}`: it does not tell that the phrase exists. The run itself has the author's
access, as every run does, and the audit log says who said it. Gates, locks, alarm and heating stay
blocked for automations, so a phrase does not reach them either.

**Pitfalls in the code:**
- `core.maybeDone` ends an automation with no `subs` and no timers: one with only phrases would be
  `done` right after loading.
- `core.finishTriggers` has to drop phrases too, so `ends.runs = 1` works.
- `Simulate` has nothing to wait for in a phrase: it runs each `phrase()` callback once, from the
  state at the start, and shows what it would do.
- `SetAutomationViewer` answers who *sees* a device. Running needs the level (`MemberLevel`).

Out of scope: words inside a phrase as parameters ("kanapa na 30%"), other names for a device,
phrases from other voice assistants.

## Files
- `pkg/automation/` (`automation.go`, `core.go`, `engine.go`, `simulate.go`)
- `pkg/web/tunnel_automations.go`, `cmd/vclu/main.go`
- `pkg/cloud/proto/automations.go` (request, answer, `phrases` in `Automation`, `phrase_taken`,
  capability `automation_phrases`), `pkg/cloud/client.go` (hello)
- `pkg/mcp/tool_automations.go` (API description), `web/static/js/automations.js`, `docs/ai/`

## Acceptance criteria
- [ ] An automation with only `phrase()` stays `on` after loading and after a restart.
- [ ] "Zapal kanapę!" runs `"zapal kanapę"`; "zapal kanapę w salonie" and "zapal" do not.
- [ ] `phrase()` inside a callback, an empty or too long phrase and an 11th one are refused with a clear message.
- [ ] A phrase already taken is refused on save and on enable; an automation the person does not see is not named.
- [ ] A member with read-only access to one controlled device gets the same answer as for an unknown phrase, and nothing runs.
- [ ] Paused automations: `matched` with `paused`, nothing runs. Automations off: `off`, as the other routes.
- [ ] The simulation shows the effects of every phrase; `ends.runs = 1` ends the automation after one.
- [ ] The run log's cause names the phrase; the audit log names who said it.
- [ ] hello offers `automation_phrases` only together with `automations`.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/`.

## Contract impact
Additive: a new function in the automation sandbox, a new route, field, error and capability in the
cloud protocol (section 7b, kept in the cloud's repo). Existing automations do not change.
