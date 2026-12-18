# #442: What vclu shows each person: seen devices, the ones left out and why

- **Type:** feature
- **Area:** access-control | web
- **Size:** L
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A person, and the panel for any role, can see which devices and dashboards vclu gives them in
the app, which it leaves out and why, and what to change.

## Context
The issue (#442) has the format the cloud and the apps agreed: field names in camelCase, finding
ids `<code>:<device path>` or `<code>:<lower-case name>`, `docs` null until its page exists,
`suggestion` null and `fixable` false for now. Its last comment adds the three reasons an
automation from the app does not reach a device.

## Files
- `pkg/web/sees.go`, `pkg/web/tunnel.go`, `pkg/web/server.go`
- `pkg/lua/runtime/core/ExposedObjects.lua` (`_seesFacts`), `AccessControl.lua` (`named`), `Cloud.lua` (`_readable`)
- `web/templates/access.html`, `web/static/js/access.js`, `web/locales/*.json`
- `pkg/cloud/proto/messages.go` (`plugin_name`), `pkg/plugins/loader.go`, `cmd/vclu/cloud.go`

## Acceptance criteria
- [ ] `GET /api/sees` through the tunnel and the LAN listener answers the report for the person
      asking only; the query, the body and other headers are not used (`TestSeesOwnReportOnly`).
- [ ] A person's report lists only what they get; of the devices and dashboards they do not get,
      only the counts, no name, id or role (`TestSeesOthersOnlyCounted`). The reasons are the
      panel's view.
- [ ] Each reason, flag and name warning of the issue's "Done when" (`TestSeesContract`,
      `TestSeesRegistry`), the automations' three reasons (`TestSeesAutomations`).
- [ ] No PIN, token, password, address, MAC, serial number, plugin secret or file path in the
      apps' report (`TestSeesNoSecrets`); the module's file and line only in the panel's view.
- [ ] 10 a minute per person, 60 per home, 429 at the edge (`TestSeesRateLimits`); at most
      512 KB with whole counts (`TestSeesOversize`, `TestSeesOversizeApp`); `Cache-Control: private, no-store`.
- [ ] The panel's view for a role equals the report of a member with it, plus the reasons (`TestSeesPanelMatchesReport`).
- [ ] Codes and hints in English and Polish in `pkg/web/testdata/sees/codes.json` (`TestSeesCodesFixture`).
- [ ] `go test ./...` and `go test -race ./...` pass; `changelog.d/0442-what-vclu-sees.md`.

## Contract impact
A new remote route and report format (version 1); the cloud protocol's `app_actions` gain
`plugin_name`. Nothing existing changes.
