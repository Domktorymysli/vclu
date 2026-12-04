# #345: Plugins: a new version shows on the plugins page at once

- **Type:** bug
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A plugin version released in a GitHub repository shows on the plugins page at the next visit,
not after up to 15 minutes.

## Context
vclu keeps no copy of `plugins.json`: the plugins page reads it on every visit
(`pkg/plugins/index.go`). It reads it from `raw.githubusercontent.com/<owner>/<repo>/main/`, and
GitHub serves a branch's files with `max-age=300` from many caches, so an old list is seen for
5 to 15 minutes after a release. A query string does not get past that cache.

A file under a commit (`.../<sha>/plugins.json`) never changes, so no cache can serve it stale.
The commit main is on comes from `api.github.com/repos/<owner>/<repo>/commits/main` with
`Accept: application/vnd.github.sha` (40 characters). That API allows 60 requests an hour
without a token per address, so vclu asks it at most every 30 seconds per repository. When it
says no or waits more than 3 seconds, vclu keeps the last commit it named (up to 15 minutes, so
the list does not go back to main's old copy), else reads main as before. A commit
raw.githubusercontent.com does not serve yet also reads main.

A plugin without a `gitTag` (and the fallback when a tag cannot be read) is downloaded from the
same commit, so its files match the list's checksums; its configuration form and docs on the
plugins page come from it too.

The bell's plugin notice is not changed: it is checked with the vclu version, every ~6 hours.

## Files
- `pkg/plugins/index.go`, `pkg/plugins/loader.go`, `pkg/web/handle_web_plugins.go`

## Acceptance criteria
- [ ] `plugins.json` and a root `plugin.json` of a GitHub repository are read from the commit main is on; `RepositoryIndex.Ref` names it.
- [ ] A refused, failed or odd answer from the API keeps the last commit for 15 minutes, then reads main; the API is asked at most every 30 s per repository; a repository not on github.com never asks it.
- [ ] Preview, download, form and docs of a plugin without a tag, and a tag that cannot be read, take the files from that commit.
- [ ] e2e: a version published in the repository shows as an update on the next `GET /api/plugins/available`.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/345-plugin-index-fresh.md`.

## Contract impact
None.
