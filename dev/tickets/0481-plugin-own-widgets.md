# #481: Plugins place their own scene widgets on their own dashboards

- **Type:** feature
- **Area:** plugins
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A plugin places its own scene widgets on its own dashboard, so a plugin that is an app (a shopping list, household jobs) works right after it is installed, without a module to paste.

## Context
A plugin defines a scene with `plugin:widget` (#228) and has dashboards with `plugin:dashboard`, but the two do not meet: `DASH_DENY` in `pkg/lua/runtime/core/PluginSandbox.lua` refuses `scene` and `widget` in a plugin's dashboard ("not available in a plugin's dashboard yet"). The user has to write a dashboard in a module that places the plugin's widgets and connects its text field to the plugin's function. For an app that touches nothing of the house this is only in the way, and the wizard's Dashboards step (who opens the dashboard, the phone apps, roles) does not help, because the dashboard is not the plugin's.

## Design
In a plugin's dashboard:

```lua
plugin:dashboard("dzis"):icon("check2-square"):poll(2)
  :section("Dziś", "check2-square")
    :input("nowe", "Co trzeba zrobić?", "plus-lg", submit)
    :widget("dzis", "lista", "Dziś", { rows = 6 })
  :build()
```

- `:widget(name, id, label, options, opts)`: `name` is a widget this plugin defined with `plugin:widget`, by its short name or its full type. Another plugin's or a module's type is an error at the plugin's line, also when it has the same name: a plugin's dashboard never runs somebody else's drawing.
- The widget reaches nothing new: `object` options are refused, a `value` option is a constant or the plugin's own function (run as the plugin's, as every callback of its dashboard), and an action marked `"user"` is an error naming the action, since there is no user's module to map it. `opts.actions` is refused.
- `:scene(...)` stays unavailable: one way to draw in a plugin, and its message points to `plugin:widget` and `:widget`.
- Who opens the dashboard stays the user's (`Plugin.getPlugin(id):dashboard(id)`, the wizard). `readonly`, `confirm`, PIN and roles apply to the scene's actions as on any dashboard.
- `plugin:has("dashboard:widget")` tells a plugin whether it can, so one plugin works on an older vclu too.
- Clients get an ordinary `"type": "scene"` widget: nothing changes in the panel or the apps.

## Files
- `pkg/lua/runtime/core/PluginSandbox.lua` (`dashboardFacade`, `DASH_DENY`), `pkg/lua/runtime/core/Draw.lua` (placing a type resolved within one plugin), `pkg/lua/runtime/core/PluginHelpers.lua` (`has`)
- `pkg/plugins/AGENTS.md`, docs: the plugin API page; `DEVELOPMENT.md` and `test/harness.lua` in vclu-plugins

## Acceptance criteria
- [ ] A plugin's dashboard with its own widget is served with the scene, its values change on a poll and its actions run, without any module.
- [ ] Another plugin's type, a module's type of the same name, an `object` option, `opts.actions` and a type with a `"user"` action are refused with a message naming the plugin's line and what is wrong; `:scene` is refused with the way to do it.
- [ ] An error in `draw`, `values` or an action goes to the plugin's log, with its secrets masked, and is the tile's error; the rest of the dashboard stays.
- [ ] Disabling, updating and reloading the plugin removes and rebuilds the dashboard with its widget; no type or tile is left behind.
- [ ] A remote viewer with `readonly`, with `confirm` and with a role that may not act is refused, as for the same widget on a module's dashboard.
- [ ] Contract tests for the definition, the values and an action of such a widget.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0481-plugin-own-widgets.md`.

## Contract impact
The plugin API gains `:widget` on a plugin's dashboard and `has("dashboard:widget")`. The dashboard and scene JSON do not change.
