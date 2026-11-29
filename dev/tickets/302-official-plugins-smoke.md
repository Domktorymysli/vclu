# #302: CI runs the smoke test of the official plugins

- **Type:** test
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A change in the core that breaks an official plugin fails CI of the PR that made it.

## Context
`TestOfficialPluginsSmoke` (`pkg/lua/plugin_official_smoke_test.go`) loads, inits, runs the
factories of, unloads and reloads every plugin in `VCLU_PLUGINS_DIR`; without it the test is
skipped, so CI never ran it. `main` of vclu-plugins may hold a plugin whose `requires.vclu` is
newer than the core under test: with `VCLU_VERSION` (CI: the latest tag) such a plugin is skipped
and named in the log, and the loader checks the same version.

## Files
- `.github/workflows/test.yml`
- `pkg/lua/plugin_official_smoke_test.go`

## Acceptance criteria
- [ ] The `official-plugins` job checks out `main` of vclu-plugins and runs the test; it fails
      when the test is skipped, no release tag is found or no plugin was left to check.
- [ ] `VCLU_VERSION=1.12.0` skips every plugin of `>=1.13.0` with its name in the log.
- [ ] The job has `contents: read` only.
- [ ] `go test ./...` and `go test -race ./...` pass.

## Contract impact
None.
