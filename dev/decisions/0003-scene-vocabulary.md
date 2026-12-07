# 0003: Scene widgets: one vocabulary of data for every client

- **Status:** proposed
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
