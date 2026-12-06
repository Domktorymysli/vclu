# #366: Plugins: categories and search among available plugins; module code shown before install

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
A person finds a plugin among hundreds by category or search, sees on its card where it comes from, and knows before installing whether the plugin will write a module.

## Context
The Available tab renders one flat list of cards (`web/static/js/plugins.js`, `_renderPluginCard`) from `/api/plugins/available`, which knows only the repository index (`plugins.json`), not each plugin's plugin.json. The plugin's author picks the category; vclu does not guess it from tags. Every repository looks the same on the card: no label sets one above another, and the repository's configured name (e.g. the default one's) is not shown.

Permissions are not summarised on the card: the list has no reliable source for them before install, and the install dialog already shows the real ones.

A plugin with `"code": true` in form.json writes a module (`plugin:moduleCode`) that runs as any module of the house, outside the plugin's sandbox. Today the install dialog does not say so; the person learns it on the wizard's last step. On uninstall the module stays on disk with its require line commented out.

## Files
- `pkg/plugins/manifest.go` (`category`, known manifest keys), `index.go` (listing, single-plugin repository)
- `pkg/plugins/loader.go` (`Preview`: writes a module)
- `pkg/web/handle_web_plugins.go` (available list: category, namespace; preview; installed list)
- `web/static/js/plugins.js`, `web/templates/plugins.html`, `web/locales/*.json`
- vclu-plugins repository (separate PR there): `category` in every plugin.json and in `plugins.json`, CI check that it is from the list and the same in both
- docs: plugin.json fields

## Acceptance criteria
- [ ] `category` in plugin.json is one of `devices`, `energy`, `security`, `notifications`, `dashboards`, `apps`, `tools`, chosen by the author. Missing, unknown or differently cased (`"Energy"`) is Other; a plugin is never refused for it (`TestPluginCategory`).
- [ ] The available list takes the category from the repository index; a repository without `plugins.json` takes it from its single plugin.json; an index entry without it is Other (`TestAvailablePluginCategory`).
- [ ] `category` is a known manifest key: vclu logs nothing about it.
- [ ] The card shows the plugin's namespace (`@vclu`, `@author`) as its origin, styled the same for every repository; the repository's name is not shown.
- [ ] The panel shows search (name, description, tags, id), category chips with counts after the search, sections per category under All with Other always last, a namespace filter; one column on a phone, chips scroll sideways.
- [ ] The install dialog says, from one more fetch of the form file plugin.json names (checked against the index's digest), when the plugin writes a module that runs outside its sandbox, and that it could not check when the form cannot be read (`TestPreviewWritesModule`).
- [ ] The install refuses (`changed_since_preview`) a downloaded plugin that writes a module the dialog did not show, also when the dialog could not check (`TestInstallRefusesModuleNotSeen`).
- [ ] An installed plugin that writes a module has a mark on its card; the uninstall confirmation says its module stays in `modules/plugins/` turned off.
- [ ] Category names, Other, the search placeholder, the filter and the empty result are in `pl.json` and `en.json`.
- [ ] `go test ./...` passes.
- [ ] A changelog entry in `changelog.d/0366-plugin-store-categories.md`.

## Contract impact
plugin.json and plugins.json get an optional field. An older vclu installs such a plugin and logs one line that it does not read `category`; the index field is ignored silently.
