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

## Consequences

- A new widget needs no client release while it uses the vocabulary; a vocabulary addition needs
  one in every client, so additions are batched and versioned.
- Effects the vocabulary cannot describe (shaders, 3D, physics) are out; a `rive` widget for
  animations drawn by a designer, or #357's HTML widget, are separate types if they come.
- Changing a result in `vectors.json` is a contract change.
