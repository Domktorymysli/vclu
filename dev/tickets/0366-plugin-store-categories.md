# #366: Plugins: categories, search and permissions on the cards of available plugins

- **Type:** feature
- **Area:** plugins
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A person finds a plugin among many by category or search, and sees on its card where it comes from and what it may reach, before installing.

## Context
The Available tab renders one flat list of cards (`web/static/js/plugins.js`, `_renderPluginCard`) from `/api/plugins/available`. plugin.json has `tags`; the repository index (`plugins.json`) lists the plugins. Every repository looks the same on the card: no label sets one above another.

## Files
- `pkg/plugins/manifest.go`, `index.go` (`category`)
- `pkg/web/handle_web_plugins.go` (available list: category, repository, permissions summary)
- `web/static/js/plugins.js`, `web/templates/plugins.html`, `web/locales/*.json`
- `plugins.json` of the vclu-plugins repository (categories of its plugins, separate PR there)
- docs: plugin.json fields

## Acceptance criteria
- [ ] `category` is one of `devices`, `energy`, `security`, `notifications`, `dashboards`, `apps`, `tools`; missing or unknown is shown as Other, never refused (`TestPluginCategory`).
- [ ] The available list carries category, the repository the plugin is downloaded from, and a permission summary (`lan`, `internet`, `mqtt`, `modbus`, `udp`, `tcp`, `clu`, module code, none) (`TestAvailablePluginSummary`).
- [ ] The panel shows search (name, description, tags, id), category chips with counts after the search, sections per category under All, a repository filter; one column on a phone, chips scroll sideways.
- [ ] The repository label looks the same for every repository.
- [ ] `go test ./...` passes.
- [ ] A changelog entry in `changelog.d/0366-plugin-store-categories.md`.

## Contract impact
plugin.json and plugins.json get an optional field; an older vclu ignores it (a plain manifest field, not a constraint).
