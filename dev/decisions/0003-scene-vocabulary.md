# 0003: Scene widgets: one vocabulary of data for every client

- **Status:** accepted
- **Date:** 2026-12-06

## Context

Ticket #228: people want their own sets of dashboard widgets (an aquarium, a heat recovery unit,
round and animated buttons, an energy flow, a switchboard). Every widget type has its own renderer
in the panel and in each app, so a widget from a plugin would need a release of every client. A
widget in HTML and JavaScript would run a plugin's code on the viewer and only in a WebView.

## Decision

- **Data, not code.** One widget type, `scene`, holds a drawing described by data: shapes close to
  SVG's, symbols, theme tokens, behaviours the client animates, bindings to the widget's variables
  without an expression language, tap and drag regions. Lua builds it once per definition; only
  variables travel with the values. Logic stays in the widget's `values()` in Lua.
- **One reference.** The rules a client computes are Go code in `pkg/scene`, with their results in
  `pkg/scene/testdata/vectors.json` and nine fixtures with their regions. The panel and the apps
  test against the same files. docs/scene-contract.md describes the format.
- **Accessibility and language are part of the format.** Every region has a label; the scene
  carries its translations; colours of the app's theme are tokens.
- **Versions only grow.** A scene says the version it needs (`draw`), computed by vclu from the
  elements it uses. A new element gets the next version; an existing one never changes meaning. A
  client that knows less shows a tile asking to update the app. Unknown nodes in a known version
  are skipped, as a safety net only.
- **Composition is Lua's.** A widget made of others is built in Lua into one scene, with the inner
  widgets' variables and actions prefixed; clients see one scene.

## In Lua (stage 1)

- **Names.** The builder is `Draw` (`runtime/core/Draw.lua`); a dashboard adds a scene with
  `section:scene(id, label, draw, opts)` (and `dash:scene`), as every widget: `draw(s)` builds the
  scene, `opts.values()` gives its variables, `opts.actions = { name = function(value) }` its
  taps and drags. `d:widget` and `s:embed` stay for `plugin:widget` (stage 4).
- **The vocabulary as it is.** A node is a table of the contract's keys and the method gives its
  kind: `s:rect{...}`, `s:ellipse{...}`, `s:path{...}`, `s:text{...}`, `s:icon{...}`,
  `s:image{...}`, `s:use{...}`; `s:group{...}` and `s:symbol(name)` return a builder with the same
  methods for their children. The scene's own keys are methods: `s:size(w, h)`, `s:bg(c)`,
  `s:fog(c)`, `s:i18n{...}`. `Draw.bind(variable, form)` is `{bind = variable, ...form}`; a map's
  keys become the contract's strings (`[true]` is `"true"`, `[2]` is `"2"`), also in a binding
  written as a table. No helpers for colours or gradients: they are the contract's tables.
- **One checker.** Lua encodes the scene and `pkg/scene.Validate` checks that JSON, the one a
  client gets; `draw` is `NeededVersion`. A problem's path is turned into the line of the node
  that has it.
- **A broken scene breaks only its tile.** Arguments of `section:scene` itself fail the module
  as every widget's do; a scene that does not build (its drawing fails, `Validate` refuses it, a
  region's action has no function) is the tile's `error` with the line, logged once, and the rest
  of the dashboard works, also in a dynamic dashboard that is built on every request.
- **Built once per definition.** A static dashboard draws at the module's load; a dynamic one once
  per period of `Dashboard.timeOfDay()`. Only the variables go out with the values.
- **Actions take what the scene can send.** A drag's value within one of its ranges, a tap's own
  `arg` (a parameter's value per `use`), any number, true/false or text for an `arg` bound to a
  variable, nothing for a tap without one; anything else is refused before the action runs.
- **Not in plugins yet.** A plugin's dashboard refuses `scene` until `plugin:widget` settles what a
  plugin's drawing may touch.

## Consequences

- A new widget needs no client release while it uses the vocabulary; a vocabulary addition needs
  one in every client, so additions are batched and versioned.
- Effects the vocabulary cannot describe (shaders, 3D, physics) are out; a `rive` widget for
  animations drawn by a designer, or #357's HTML widget, are separate types if they come.
- Changing a result in `vectors.json` is a contract change.

## Addendum: widgets from plugins and modules (stage 4, 2026-12-08)

- **Names.** A plugin defines a type with `plugin:widget(name, spec)`; a module with
  `Draw.widget("<set>.<name>", spec)`. The user places either with
  `section:widget(type, id, label, options, opts)` (and `dash:widget`): `options` are the type's,
  `opts` the core's (`actions`, `icon`, `visible`, `span`, `size`, `remote`), so a type's option
  can never shadow one of the tile's. In the definition it is an ordinary `scene`: clients need
  nothing new.
- **Namespaced by the plugin.** A plugin gives only the name; its type is `<plugin id>.<name>`,
  placed as `<short id>.<name>`. A plugin cannot name a core type (every placed type has a dot and
  becomes `scene`) or another plugin's (the key is its own id). Two plugins with the same short id
  make the short name an error at the user's line naming both full names
  (`@ns/short.name`), never one taking the other's place. A module's type of the same name goes
  first: the module is the user's.
- **Options checked by the core** at the user's line: `number`, `numbers` (`count`), `string`,
  `color`, `bool`, `list` (plain data), `value`, `object`; `required` and `default`. Unknown or
  missing options and mapped actions the type does not have stop the module, naming what is valid.
  A type not defined at that moment (its plugin not running) is the tile's error instead, and
  the tile is built again when the plugin defines it again, with the same checks as the tile's error.
- **What the plugin's code gets** (`draw(s, o, given)`, `values(o)`, `actions[name](o, value)`): a
  `value` option as its value of the moment (the core calls the user's function or `getValue` as
  the module's code); `given`, `{ name = true }` for each option the user gave, because draw runs
  once, often before a home object's first report, when such a value is still nil; an `object` option as the sandbox hands any home object to a plugin, the
  read-only proxy (reads only, a CLU request needs `clu`), a plugin's own object as itself, another
  plugin's refused; tables as copies. `s` is a builder with no fields: the scene's state is out of
  reach, so a plugin cannot change a scene after it was checked. Its environment has `Draw.bind`
  only.
- **Writing to the house is the user's.** A plugin's action changes the plugin's own objects and
  state. To act on a home object the plugin marks the action `"user"`, and the user maps it in
  `opts.actions`; a mapped action runs the user's function as the module's code, in place of the
  plugin's. No handle that writes reaches the plugin: this keeps the rule of 0004 (the core writes
  on a plugin's behalf only through links the user made) without a second kind of link.
- **The plugin's time and errors.** Its functions run on its budget and are wrapped as its
  dashboard's are: an error goes to its log once, masked, and is the tile's error with its line;
  values that fail give no entry. Actions go through the dashboard's path (hidden, `readonly`,
  remote `confirm`, `visible`) as every scene's.
- **Lifetime.** Cleanup (turned off, suspended, uninstalled, reloaded) removes the plugin's types;
  a placed tile says the type is not available, has no values and refuses actions.
- **Translations:** `strings` adds to the scene's `i18n` only the strings the scene uses; the
  drawing's own `s:i18n` wins.
- **A mapped action checks its value.** The plugin's scene decides what a tap or a drag sends (a
  drag's range, a tap's `arg`); the user's function gets that value and checks it itself. A type
  declaring an action's value range for the user's mapping is not yet.
- **Bounded for the core.** A type is defined once while its plugin runs (a second `plugin:widget`
  of the name is refused; cleanup clears it), so a plugin cannot make every read rebuild its tiles.
  A poll scans at most `Draw.MAX_VARIABLES` entries of what `values()` returns (the wrapper copies
  at most twice that), and the log keeps a cap per tile, so a noisy tile leaves others their lines.
  `strings` holds at most 2000 per language.
- **Option colours are the scene's.** A `color` option is checked by `pkg/scene`'s colour check
  (`__go_scene_color`), so a theme token the scene would refuse fails at the user's line.
- **Layers are not defined yet.** A tap with `layer` and no action is drawn as a plain shape: the
  panel makes no button of it and does not press it; its label stays as plain text for screen
  readers. The fixtures keep their layers, so clients list them as regions already.
- **Not yet:** layers, `s:embed` (composition across types and plugins: prefixing, routing and what a
  type may hand another need their own rules), per-action `hold` and `confirm` from a type, and
  widgets on a plugin's own dashboard (it still refuses `scene` and `widget`).
