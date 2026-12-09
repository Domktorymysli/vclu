# #228: Plugins draw their own dashboard widgets (`plugin:widget` and scenes)

- **Type:** feature
- **Area:** plugins, lua-runtime, web, apps
- **Size:** L (in stages, one PR each)
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** no

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
People define their own sets of dashboard widgets in Lua: a heat recovery unit, an aquarium, round
buttons, buttons with animations, an energy flow diagram, the devices of a switchboard. A plugin
ships a set; a user's own module can define one too. Every client of the dashboard definition
(the panel, the Android and iOS apps) draws them, natively, without a new release of that client.

## Context
- Every widget type today has its own renderer in `web/static/js/dashboard.js`, and a native
  client has its own code per type; a type it does not know is a placeholder tile. A widget from a
  plugin would need a release of every client.
- Instead the definition gets **one** new type, `scene`: a description of a drawing made of a
  small, fixed set of shapes, behaviours and bindings. Clients implement that set once. A plugin
  only produces scenes, so a new widget is new data, never new client code.
- The Lua runs on vclu; a client may be far away on a weak network. Lua therefore never draws
  frame by frame: it describes the scene once, the client animates it, and only variables travel
  with the values (polling `/values` or the dashboard WebSocket).
- The scene is data, not code: nothing a plugin writes runs on the client. Logic (efficiency,
  direction of a flow, states) stays in the widget's `values()` in Lua, so the vocabulary needs no
  expression language.
- Nothing here is new: shapes and `symbol`/`use` are SVG's, bindings to variables are the
  "dynamics" of HMI/SCADA symbol libraries, behaviours are particle and flock systems. No existing
  format does all of it at once (generated from Lua, drawn natively, bound to live values,
  animated on the client): Lottie has no bindings or input, Rive is authored in its own editor,
  Home Assistant's cards are JavaScript in a WebView. Names and attributes stay close to SVG, so a
  drawing from Inkscape or Figma carries over.
- A prototype renderer (canvas, about 600 lines) drew nine widgets from this vocabulary: aquarium,
  thermostat and blind, floor plan, heat recovery unit, round buttons, animated buttons, energy
  flow, switchboard, and a widget composed of three others. It is the starting point of stage 2.

### The plugin's side (proposal)

```lua
local plugin = Plugin:new("aquarium", { name = "Aquarium", version = "1.0.0" })

plugin:widget("aquarium", {
    -- what the user passes; checked by the core, errors at the user's line
    options = {
        size  = { type = "numbers", count = 3, required = true },
        water = { type = "color", default = "#2f8f86" },
        temp  = { type = "value" },    -- a function or an object with :value()
        light = { type = "object" },
        fish  = { type = "list" },
    },

    -- builds the scene once per definition (Lua reload, period change), not per frame
    draw = function(s, o)
        local w, h = o.size[1], o.size[2]
        s:rect{ w = w, h = h, fill = Draw.linear(o.water, Draw.darken(o.water, .3)) }
        for _, f in ipairs(o.fish or {}) do
            s:group{ z = .1, behave = Draw.school{ bounds = { 0, 0, w, h * .9 }, count = f.count,
                                                   speed = Draw.bind("temp", { 18, 30 }, { .4, 1.5 }) } }
             :ellipse{ rx = 9, ry = 4, fill = f.color }
        end
        s:rect{ w = w, h = h, fill = "#000", opacity = Draw.bind("light", { [true] = 0, [false] = .6 }) }
        s:group{ x = w - 26, y = 26, tap = { action = "toggle_light",
                 label = Draw.bind("light", { [true] = "Światło w akwarium, włączone",
                                              [false] = "Światło w akwarium, wyłączone" }) } }
         :icon{ name = "bulb", fill = "$text" }
    end,

    -- the variables the scene binds to, read on every poll
    values = function(o)
        return { temp = o.temp:value(), light = o.light:value() == 1 }
    end,

    actions = {
        toggle_light = function(o) o.light:switch() end,
    },

    -- translations of the strings the scene uses; Polish is the source
    strings = { en = { ["Światło w akwarium, włączone"] = "Aquarium light, on",
                       ["Światło w akwarium, wyłączone"] = "Aquarium light, off" } },
})
```

### The user's side

```lua
d:widget("aquarium.aquarium", "akwa", "Akwarium", {
    size  = { 100, 50, 40 },
    temp  = _:get("CLU212345678.ONE0001"),
    light = _:get("CLU212345678.DOU0012"),
    fish  = { { color = "#3fa9f5", count = 8 } },
})
```

The names (`plugin:widget`, `d:widget`, `Draw`, `s:embed`) are proposals; settle them in stage 1.
Settled in `dev/decisions/0003-scene-vocabulary.md`: `section:scene(id, label, draw, opts)` with the
`Draw` builder; a scene that does not build is its tile's error, not the module's.

### The vocabulary (version 1, to be settled in stage 1)

- **Shapes:** `rect` (with radius), `ellipse` (with `arc`: start and end angle, the end may be
  bound), `path` (SVG path data), `text` (one line), `icon` (by name, from a set every client
  ships), `image` (see below), `group` (translate, scale, rotate, opacity, `z`, `fog`, `clip`).
- **Reuse:** `symbol` defines a drawing once per scene, `use` places it with parameters
  (`{p = "label"}` in values, `"$state"` as a variable name in bindings). A switchboard of 29
  devices is 9 symbols.
- **Fills:** a colour, a linear or radial gradient. A colour is a hex value or a **theme token**
  (`$bg`, `$surface`, `$surface2`, `$raised`, `$border`, `$dim`, `$text`, `$text2`, `$accent`,
  `$onAccent`, `$warn`, `$danger`, `$ok`), optionally with an alpha (`$accent/55`). Each client
  maps the tokens to its light and dark theme, so widgets from different plugins match the app and
  each other. Fixed colours remain for things that have one (water, a breaker's red window).
- **Depth:** `z` from 0 (front) to 1 (back) scales a group and mixes its colours towards the fog
  colour (the scene's `fog`, or a group's), so a scene can have perspective without 3D.
- **Clip:** a group's `clip` is a shape in its own coordinates (its size may be bound): a water
  level in an irregular tank, a blind inside its window frame.
- **Images:** `image` with `x`, `y`, `w`, `h` and `href`: a file the plugin ships (served by vclu
  with the plugin, cacheable) or a data URI within a size limit. `href` may be bound to a variable.
  A floor plan (#357) is an image with live elements placed on it.
- **Behaviours** (the client animates them, seeded so two screens show the same):
  `sway` (plants), `wander` (random movement inside bounds), `school` (`wander` for a group that
  keeps together), `emit` (bubbles, drops, arrows), `spin` (a fan, at a bound speed), `pulse`
  (scale and opacity breathing, or expanding `ring`s, while a condition holds), `flow` on a
  stroke (dashes moving along a path, speed and direction from a bound value: energy, air, water),
  `tween` (a smooth change when a bound value changes, so values arriving once a second move
  smoothly).
- **Bindings:** a property follows a variable through an explicit mapping (a value to a value
  with `map`, a range to a range, a range to colours, a number to text with `format` and `abs`),
  never an expression language. `show` hides a node by a binding.
- **Taps:** a region runs a plugin action (with an argument) or opens a layer of ordinary widgets
  (as `room` does); `press` gives the visual feedback.
- **Drag:** a region sets a value by dragging, along `x`, `y` or an `angle` around a centre, into
  a range with a step: a thermostat dial, a dimmer ring, a blind. While dragging the client shows
  its own value at once; the action gets the value on release.
- **Labels:** every tap and drag region has a `label` (text, or a binding); a region without one
  fails validation. Clients expose one accessible element per region (TalkBack, VoiceOver, the
  keyboard on the web; a drag is a slider with its value).
- **Language:** strings in a scene are Polish; the scene carries their translations
  (`i18n = { en = {...} }`, only the strings it uses, from the plugin's `strings`) and the client
  picks by its language, numbers included (`21,5` / `21.5`). One definition serves every viewer,
  so its ETag stays the same.

Anything a client does not know (a newer shape or behaviour) is skipped for that node, not the whole
tile.

### Composition

A widget can be made of other widgets: in `draw`, `s:embed("<plugin>.<name>", options, { x, y,
scale })` builds the other widget's scene into a group. The core prefixes its variables, actions
and symbols (`aq.light`, `aq.toggle_light`), merges its translations and routes its `values()`
and actions by the prefix. Clients see one ordinary scene; composing needs nothing from them.

### Versioning

- The scene carries the vocabulary version it needs (`draw: 1`). The core computes it as the
  highest version of the elements the scene uses; an author never writes it, and a scene that uses
  only old elements keeps working on old apps after vclu is updated.
- The vocabulary only grows: a new element gets the next version, an existing one never changes
  meaning. This is a contract (a decision record and a row in `CONTRIBUTING.md`).
- A client that knows a lower version than the scene's shows the placeholder tile asking to update
  the app, not a scene with parts missing. Skipping unknown nodes in a known version is a safety
  net, not a way to grow.
- A breaking change would be a new widget type (`scene2`); there is no plan for one.

## Stages
Each stage is its own PR against this ticket; the ticket stays open until the last.

1. **Scene contract and `Draw` in Lua.** The JSON of a scene, the version 1 vocabulary above,
   limits, validation with errors at the module's line (unknown keys, wrong types, regions without
   a label, scenes over the limits); a `scene` widget a dashboard can add directly
   (`section:scene(...)`); **fixtures**: scenes with values, next to the dashboard definition tests,
   which every client draws in its own tests. A decision record in `dev/decisions/` for the
   vocabulary, the theme tokens and versioning.
2. **Renderer in the panel** (`web/static/js/scene.js`, canvas): shapes, fills, tokens, depth,
   clip, images, bindings, taps, drag, labels as accessible elements; paused off screen and in a
   background tab; `prefers-reduced-motion` stops the behaviours.
3. **Behaviours** in the panel: `sway`, `wander`, `school`, `emit`, `spin`, `pulse`, `flow`, `tween`.
4. **`plugin:widget`**: options checked by the core, `draw` / `values` / `actions` / `strings`,
   `s:embed`, the widget's type namespaced by its plugin (`<plugin>.<name>`) so plugins cannot take
   over core types or each other's; actions go through the usual dashboard action path (access,
   `readonly`, `confirm`, remote roles). The same API for a user's own module.
   Partly done: everything but `s:embed` and layers, which move to stage 7. Until then a tap with
   a layer is drawn as a plain shape, with nothing to press.
5. **Native renderers** in the Android and iOS apps (their own tickets there), drawing the stage 1
   fixtures, with screenshot tests at a fixed time.
6. **Proof plugins** in `vclu-plugins`: the aquarium (behaviours) and the switchboard (symbols,
   many devices, states), and a page in the plugin docs on writing a widget.
7. **Composition and layers:** `s:embed` (prefixing, routing, what a type may hand another) and
   a tap's `layer` of ordinary widgets: how a layer is defined and how every client opens it.

## Files
- `pkg/lua/runtime/core/Dashboard.lua` (the `scene` widget, `d:widget`)
- `pkg/lua/runtime/core/Draw.lua` (new: the scene builder, validation, version)
- `pkg/lua/runtime/core/PluginAPI.lua` (`plugin:widget`), `PluginSandbox.lua` (what a plugin may call)
- `web/static/js/scene.js` (new), `web/static/js/dashboard.js` (the `scene` type)
- `pkg/lua/testdata/scenes/` (new: fixtures), `pkg/lua/dashboard_scene_test.go`, `pkg/lua/plugin_widget_test.go` (new)
- `dev/decisions/NNNN-scene-vocabulary.md` (new)

## Acceptance criteria
- [ ] A scene with every version 1 shape, fill, token, behaviour, binding, tap, drag, clip and
      image is in the definition as `type = "scene"`, frozen by a fixture; unknown keys, wrong
      types, regions without a label and scenes over the limits fail at the module's line, naming
      the valid keys.
- [ ] Only the variables travel in the values; a scene's definition changes only on reload or a
      period change (its ETag stays the same between polls and between languages).
- [ ] `draw` is computed from the elements used; a client with a lower version shows the
      placeholder tile.
- [ ] The panel draws every fixture in the light and dark theme and in both languages; a node of
      an unknown kind is skipped and the rest of the tile is drawn; nothing animates off screen or
      in a hidden tab; every region is reachable with the keyboard and named for screen readers.
- [ ] A drag shows its value while dragging and sends one action with the value on release.
- [ ] A plugin's widget is usable as `d:widget("<plugin>.<name>", ...)`; a plugin cannot register
      a core type or another plugin's name; its actions are refused like other widgets' for
      `readonly`, `confirm` without confirmation and roles that may not act; an embedded widget's
      variables and actions do not collide with its host's.
- [ ] The aquarium and the switchboard from stage 6 work in the panel and in both apps.
- [ ] A contract row in `CONTRIBUTING.md` for scenes and plugin widgets.
- [ ] `go test ./...` and `go test -race ./...` pass; a changelog entry in `changelog.d/` per stage
      users notice.

## Contract impact
New: the `scene` widget type in the dashboard definition, with its own version and theme tokens,
and the `plugin:widget` API for plugins. Both become contracts (a decision record and a row in
`CONTRIBUTING.md`); existing widget types do not change.

## Open questions
- Limits: nodes per scene, animated nodes and particles (the aquarium keeps fish to 40),
  definition size, image size.
- Whether purely decorative nodes may be marked `optional`, so that they do not raise `draw`.
- How a plugin's image files are served and cached (with the plugin's version in the URL?).

## Later (the contract must leave room for these)
- **Data series:** a `plot` drawing a line or bars from an array in the values.
- **Client-side time:** a binding to the current time, for countdowns between polls, clock hands,
  the sun's position.
- **Triggered animations:** play once when a value changes (a doorbell, an alarm going off).
- **Repetition from data:** `repeat` over an array whose length changes at run time.
- **Zoom and pan** for large scenes, fit modes, a scene per orientation; multi-line text.
- **Permissions on the drawing:** a `$can.<action>` value, to show a lock when a role may not act.
- Out of scope on purpose: shaders, 3D, physics, any code from the plugin. Animations drawn by a
  designer can come later as a separate `rive` widget; pages of one's own are #357's HTML widget.
