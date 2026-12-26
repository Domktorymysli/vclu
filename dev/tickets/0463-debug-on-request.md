# #463: Debug lines in the panel's log only when asked for; module supply voltage filtered

- **Type:** bug
- **Area:** web
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
The panel's log keeps hours of info, warnings and errors; debug lines are there only while someone asked for them.

## Context
#194 kept every line in the ring buffer (`logstream.NewLogStream(os.Stdout, 1000)` in `cmd/vclu/main.go`, `pkg/logstream`) so that the Debug page and MCP `vclu_logs` can show debug. On one installation 98% of the lines are debug (a report from the CLU, each MQTT and Home Assistant publish, each plugin HTTP request): 1000 lines last 3.5 minutes, so a warning from five minutes ago is gone. The Debug page (`web/static/js/debug.js`) shows every level by default and its level filter matches one level exactly. Users read this as "MQTT floods the log".

A Grenton module's supply voltage (`PowerSupplyVoltage`, synced from the CLU) reports every 0.1 V; with it on the Sync list it adds lines and history entries all the time. Users switch its sync off to quiet the log.

## Files
- `pkg/logstream`
- `cmd/vclu/main.go`
- `web/templates/debug.html`, `web/static/js/debug.js`
- `pkg/mcp` (`vclu_logs` with `level: "debug"`)
- the sensor default filter from #192 (where the import's defaults live)

## Acceptance criteria
- [ ] By default the ring buffer keeps info and above; a debug line is neither in it nor on stdout.
- [ ] The Debug page has "Show debug": it keeps debug in the buffer for 15 minutes (shown with the time left), then by itself stops; the setting is not persisted.
- [ ] `vclu_logs` with `level: "debug"` does the same for its request: debug is kept for 15 minutes from then and the answer says it started now if there were none.
- [ ] The Debug page's level filter shows that level and above; the default is info.
- [ ] A module's supply voltage from the import has a default filter (0.5 V, heartbeat 600 s) like the sensors in #192; an explicit filter in a module overrides it.
- [ ] Tests for the buffer with and without debug, the 15-minute window, the filter and the voltage default.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0463-debug-on-request.md`.

## Contract impact
The Debug page and `vclu_logs` show debug only on request: say so in the changelog and in the MCP instructions.
