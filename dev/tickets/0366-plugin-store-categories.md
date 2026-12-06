# #366: Plugins: categories and search among available plugins

- **Type:** feature
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A person finds a plugin among hundreds by category or search, and sees on its card where it comes from.

## Context
The Available tab renders one flat list of cards (`web/static/js/plugins.js`, `_renderPluginCard`) from `/api/plugins/available`, which knows only the repository index (`plugins.json`), not each plugin's plugin.json. The plugin's author picks the category; vclu does not guess it from tags. Every repository looks the same on the card: no label sets one above another, and the repository's configured name (e.g. the default one's) is not shown.

Permissions are not summarised on the card: the list has no reliable source for them before install, and the install dialog already shows the real ones.

## Files
- `pkg/plugins/manifest.go` (`category`, known manifest keys), `index.go` (listing, single-plugin repository)
- `pkg/web/handle_web_plugins.go` (available list: category, namespace)
- `web/static/js/plugins.js`, `web/templates/plugins.html`, `web/locales/*.json`
- vclu-plugins repository (separate PR there): `category` in every plugin.json and in `plugins.json`, CI check that it is from the list and the same in both
- docs: plugin.json fields

## Acceptance criteria
- [ ] `category` in plugin.json is one of `devices`, `energy`, `security`, `notifications`, `dashboards`, `apps`, `tools`, chosen by the author. Missing, unknown or differently cased (`"Energy"`) is Other; a plugin is never refused for it (`TestPluginCategory`).
- [ ] The available list takes the category from the repository index; a repository without `plugins.json` takes it from its single plugin.json; an index entry without it is Other (`TestAvailablePluginCategory`).
- [ ] `category` is a known manifest key: vclu logs nothing about it.
- [ ] The card shows the plugin's namespace (`@vclu`, `@author`) as its origin, styled the same for every repository; the repository's name is not shown.
- [ ] The panel shows search (name, description, tags, id), category chips with counts after the search, sections per category under All with Other always last, a namespace filter; one column on a phone, chips scroll sideways.
- [ ] Category names, Other, the search placeholder, the filter and the empty result are in `pl.json` and `en.json`.
- [ ] `go test ./...` passes.
- [ ] A changelog entry in `changelog.d/0366-plugin-store-categories.md`.

## Contract impact
plugin.json and plugins.json get an optional field. An older vclu installs such a plugin and logs one line that it does not read `category`; the index field is ignored silently.
