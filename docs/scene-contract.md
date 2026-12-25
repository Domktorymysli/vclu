# Scene widgets: the contract for clients

A scene is a dashboard widget described by data: shapes, colours, behaviours and bindings to the
widget's variables. vclu builds it in Lua (ticket #228); every client draws it the same way: the
panel, the Android app and the iOS app. A plugin that brings a new widget (an aquarium, a heat
recovery unit, a switchboard) brings new data, never new client code.

This document is what a client implements. Where a rule is a computation, `pkg/scene` holds it as
Go code, and `pkg/scene/testdata` holds what a client tests itself against:

| File | What it is |
|---|---|
| `pkg/scene/testdata/vectors.json` | Inputs and results of every computation below: hashing, random numbers, formatting, colours, bindings, tweens, dragging and its value text, behaviours, SVG path data, hit tests |
| `pkg/scene/testdata/fixtures/*.json` | Nine widgets as a client gets them (scene, values of one poll) and the tap and drag regions with their labels in Polish and English |
| `pkg/scene/testdata/invalid.json` | Broken scenes: which ones a client refuses whole (with a code) and which it draws, skipping the problem (section 13) |
| `pkg/scene/testdata/reference/scene.js` | The prototype renderer (canvas 2D) the fixtures were drawn with: a reference for porting, not shipped |

Vocabulary version 1. The JSON below is what `pkg/scene` validates.

## 1. In the dashboard API

- **Definition** (`GET /api/dashboard/:id`): a widget `{"id": "akwa", "type": "scene", "label":
  "Akwarium", "icon": "easel", "scene": {...}}`, with `label` and `icon` as every widget has them
  (a client without scenes shows them on its placeholder tile). The scene changes only when Lua
  reloads or the period changes, so the definition's ETag stays the same between polls and between
  languages. A scene vclu could not build comes without `scene` and with `error` (the message, with
  the line of the module): the client shows its error tile.
- **Values** (`/values` or the dashboard WebSocket): the widget's entry is an object of its
  variables, `{"temp": 25.5, "light": true, "dir": "pobór"}`, nothing else (no `disabled`; a
  scene without variables has no entry). It is the whole set every time:
  replace, never merge. The socket's `patch` carries the whole entry of every widget that
  changed, never a difference inside one; a widget in its `removed` has no values, so its
  bindings have no result and properties fall back to their defaults. Values are numbers,
  booleans or strings: at most 500 of them, a text at most 1000 bytes.
- **Actions** (`POST /api/dashboard/:id/action`): `{"widgetId": "akwa", "action": "<the region's
  action>", "value": <the tap's arg, or the dragged number>}`, with `actionId`, `issuedAt`,
  `confirmed` and `held` as for every widget. `issuedAt` (unix ms, cap `issued_at`) is stamped in
  vclu's time, the client's clock corrected by the `Date` header of vclu's answers as `dashboard.js`
  does, not the phone's raw clock: more than 60 s from vclu's now either way, or before vclu
  started, answers 409 `{"error":"expired","reason":"expired"}`; 0 or none is not checked. Access, `readonly`, `confirm`, PIN and remote roles answer as they do
  for other widgets. vclu runs an action only with a value a region with that action can send: a
  drag's number within its `range`, a tap's `arg` (none for a tap without one); others are refused.
  A tap whose `arg` is a binding takes any number, true/false or text up to 1000 characters.
- **Actions that ask first:** the widget's definition may describe its actions next to the scene,
  `"actions": {"open": {"hold": 800, "confirm": true}}`. Every region with that action needs the
  press held for `hold` ms (the client shows the progress and sends `held: true`) or a question
  answered first (`confirmed: true`), as the other widgets' `hold` and `confirm`. The server checks
  both; a client that skips them gets the action refused. vclu writes `{"confirm": true}` for
  every action of a scene with `remote = { confirm = true }` to a viewer through the cloud; `hold`
  and per-action settings are not sent yet (#228).
- **Widgets from plugins and modules** (`plugin:widget`, placed with `section:widget`, or by the
  plugin on its own dashboard with `:widget`) come as ordinary scenes, `"type": "scene"`: a client draws them with nothing more.
- **Unknown version:** a scene whose `draw` is higher than the client knows shows the placeholder
  tile with a request to update the app (section 12).

## 2. The scene

```json
{
  "draw": 1, "w": 400, "h": 240,
  "bg": "$surface", "fog": "#1a5a60",
  "symbols": { "mcb": { "nodes": [ ... ] } },
  "i18n": { "en": { "Salon": "Living room" } },
  "nodes": [ ... ]
}
```

| Key | Meaning |
|---|---|
| `draw` | The vocabulary version the scene needs (computed by vclu) |
| `w`, `h` | The scene's size in its own units. The tile keeps this aspect ratio and scales the scene to its width: `scale = tileWidth / w` |
| `bg` | The tile's background, default `$surface` |
| `fog` | The colour depth fades towards (section 7) |
| `symbols` | Drawings defined once and placed by `use` (section 4) |
| `i18n` | Translations of the scene's strings by language (section 10) |
| `nodes` | What to draw, back to front |

Coordinates: x to the right, y down. `rotate` is in degrees, clockwise. Arc angles (`arc`, drag
`angles`) are in degrees with 0 at the top (12 o'clock), clockwise.

## 3. Nodes

Every node has a `kind`; it may have `show` (a node whose `show` is not truthy is not drawn and has
no region) and `opacity` (0..1, multiplied down the tree). Any number or colour property may be a
constant, a binding (section 5) or, inside a symbol, a parameter `{"p": "name"}`.

| Kind | Keys (defaults) |
|---|---|
| `rect` | `x`, `y` (0), `w`, `h`, `r` corner radius (0, at most half the side), fill and stroke |
| `ellipse` | `cx`, `cy` (0), `rx`, `ry` (= `rx`), `arc` `[start, end]` (only the arc, for strokes; a missing start is 0, a missing end 360; nothing when end ≤ start), fill and stroke |
| `path` | `d`: SVG path data (section 3.3); fill and stroke |
| `text` | `text`, `x`, `y`, `size` (12), `weight` (400), `align` `left` / `center` / `right` (center), `mono` (false), `maxW`, `fill` (`$text`). One line, vertically centred on `y`, the system sans (or monospace) font. A text wider than `maxW` shrinks to fit, down to 60 % of `size`, then is cut with an ellipsis |
| `icon` | `name` (section 3.1), `x`, `y` (the centre), `size` (24), `sw` (2), `fill` (`$text`, the stroke colour) |
| `image` | `href`, `x`, `y`, `w`, `h`: the picture stretched to the box (section 3.2) |
| `group` | `x`, `y`, `rotate`, `scale` (1), `z`, `fog`, `clip`, `behave`, `press`, `children` |
| `use` | `symbol`, `x`, `y`, `scale` (1), `params`: draws the symbol's nodes there with these parameters |

**Fill and stroke:** `fill` (filled by the nonzero rule; an open subpath fills as if closed),
`stroke` (colours, section 6), `sw` stroke width (1), `cap` `butt` / `round` / `square` (butt),
joins always round, `dash` a dash pattern, `flow` (section 8). A gradient is `{"linear": [x0, y0,
x1, y1], "stops": [[0, "#3fb5ad"], [1, "#0b2e38"]]}` or `{"radial": [cx, cy, r], "stops": [...]}`,
in the node's coordinates.

**A group** applies, in this order: translate `x`, `y` (or the behaviour's position), rotate
`rotate` plus `sway` and `spin`, scale `scale` × depth × pulse × press × facing (`wander` turns the
group with `scale(-1, 1)` when moving left), then `clip` (a `rect`, `ellipse` or `path` in the
group's coordinates, its size may be bound), then its children. An emitter draws its children once
per live particle, inside the group's transform.

**A school** is different: the group itself is not placed. For each member the client translates to
the member's position (section 8), then scales by `scale` × depth × pulse × the member's `sz` ×
facing, and draws the children; the group's opacity (a pulse's included) applies to all of them. A
wandering group takes its position from `wander`. So a group with `school` has no `x`, `y`,
`rotate`, `clip`, `sway`, `spin`, `wander` or `emit`, and one with `wander` no `x` or `y`;
validation refuses them rather than letting clients ignore them.

### 3.1 Icons

The icon set is `scene.Icons` in `pkg/scene/validate.go`: SVG path data on a 24 × 24 grid, stroked
with round caps and joins in the icon's colour, `sw` wide in grid units, scaled to `size` and
centred on `x`, `y`. Names: alert, bulb, drop, fan, filter, flame, home, lock, power, pylon, shield,
sun, thermo, unlock, walk. A new icon is a vocabulary addition (a new version).

### 3.2 Pictures

`href` is one of:

- a picture of the media library: `/media/<sha256>.jpg` or `.png`. Lua writes `"media:plan"`; vclu
  puts the stored file's address in the definition. The file at an address never changes, so a
  client keeps it by its name for as long as it likes, fetches it once, and may ask for a smaller
  one with `?w=320`, `640`, `1080` or `2048` (a picture narrower than the width comes as it is; any
  other query is refused; an answer is at most 2.5 MB, a larger picture comes as its largest copy
  within that). It is served to the people who see the dashboards, on the LAN and
  through the cloud, within hourly limits per member and per home (429 above them).
- a small PNG or JPEG as a `data:` URI in base64, within the limit of section 13.

No SVG: drawings are `path` nodes, which scale and take the theme's colours. A client that cannot
load a picture leaves its box empty.

### 3.3 Path data

`d` is SVG 1.1 path data: `M L H V C S Q T A Z` in both cases, numbers as SVG writes them (`1-2`,
`.5.5`, `1e-3`), arc flags without spaces (`a1 1 0 01 2 2`), repeated arguments repeating the
command (after `M`, a line), arcs whose radii are too small scaled up (SVG 1.1 F.6.6), radii of
zero drawn as a line. A path starts with `M`. `scene.ParsePath` (`pkg/scene/path.go`) is the
reference; `vectors.json` lists paths with their bounds and points inside and outside.

## 4. Symbols

`symbols` maps a name to `{"nodes": [...]}`. A `use` draws those nodes translated to its `x`, `y`
and scaled, with its `params`: inside the symbol, `{"p": "name"}` is the parameter's value and a
binding to `"$name"` binds to the variable whose name the parameter holds (`"$state"` with
`params.state = "mcb5"` reads `values.mcb5`). Parameters are resolved where the `use` is. A symbol
does not use other symbols.

## 5. Bindings

A binding is `{"bind": "variable", ...}`; it reads the variable from the widget's values and maps
it. `pkg/scene/binding.go` (`Ctx.Eval`) is the reference.

| Form | Result |
|---|---|
| `{"bind": "v"}` | the value itself |
| `"map": {"true": a, "false": b, "else": c}` | the entry for the value: booleans as `"true"` / `"false"`, numbers in their shortest form (`"2"`, `"2.5"`), strings as they are; else `else`; else no value |
| `"range": [a0, a1], "to": [b0, b1]` | `b0 + (b1 - b0) × k`, `k = clamp((v - a0) / (a1 - a0), 0, 1)`; `to` defaults to `[0, 1]`; no value when `v` is not a number |
| `"range": [a0, a1], "colors": [c0, c1, ...]` | the colour at `k` on evenly spaced colours, mixed per channel in sRGB, alpha too |
| `"format": "%.1f °C"` | the value written by the format (section 5.1) |
| `"abs": true` | (with any form) the absolute value of a number first |
| `"tween": 600` | (with any form) the shown value moves towards the result (section 8) |

A binding with no value leaves the property at its default. Booleans and strings are not numbers.
A result that is a theme token (`"$accent"`) is resolved as a colour. Truthy (for `show` and a
pulse's `when`): a number above 0.5, `true`, a non-empty string other than `"false"`.

### 5.1 Formats

`%d`, `%.Nf` (N from 0 to 6), `%s` and `%%`; anything else is text (a bare `%f` included).
Numbers are rounded half away from zero on their exact binary value (JavaScript's `toFixed`: 2.5
→ 3, −2.5 → −3, 1.005 → 1.00), and a negative number that rounds to zero loses its sign. Polish
writes a decimal comma, English a point. `%d` and `%.Nf` of a value that is not a number give `–`
(U+2013); `%s` gives a string as it is and `–` for anything else. The format is translated (section
10) before the value goes in.

## 6. Colours and the theme

A colour is `#rgb`, `#rgba`, `#rrggbb`, `#rrggbbaa`, or a theme token `$name` / `$name/AA` (AA the
alpha in hex). Tokens follow the app's theme, so a widget matches the app in light and dark mode
and widgets from different plugins match each other. Fixed colours remain for things that have
one (water, a breaker's red window).

A token names a role, not a colour. A client maps each role to its own palette, the one the
viewer chose included; the values below are the defaults (the panel's), `scene.Themes` in
`pkg/scene/color.go`, and screenshots of fixtures are compared with them.

vclu sends tokens as they are, never as colours. The client resolves a token when it draws, a
binding's result included, and again when its look changes (light or dark, higher contrast), so a
role may follow the system's own colours.

| Token | Role | Dark | Light |
|---|---|---|---|
| `bg` | the app's background | `#141A21` | `#F2F5F8` |
| `surface` | a tile's surface | `#1B2430` | `#FFFFFF` |
| `surface2` | a surface on a surface | `#1E2833` | `#EEF2F5` |
| `raised` | a raised element (an off button) | `#26313D` | `#E4E9EE` |
| `border` | outlines and dividers (a line) | `#2A3441` | `#D4DAE0` |
| `dim` | the fill of something off or unused (an unlit lamp, the low end of a scale); may differ from `border` | `#2A3441` | `#C9D0D6` |
| `text` | text and icons | `#E6EDF3` | `#141A21` |
| `text2` | secondary text | `#9DA7B3` | `#6B7785` |
| `accent` | on, active, the app's accent | `#27C2A8` | `#1FA88E` |
| `onAccent` | text and icons on the accent | `#10161C` | `#FFFFFF` |
| `warn` | a warning | `#FF7A45` | `#E8692F` |
| `danger` | an error, an alarm | `#F2545B` | `#D93F46` |
| `ok` | a good state | `#2FAE5F` | `#2A9D57` |

## 7. Depth

A group's `z` (0 front .. 1 back) scales it by `1 − 0.45 z` and moves every colour inside it
towards the fog colour by `0.75 z` (the largest of its own and its parents'), keeping each colour's
alpha. The fog colour is the nearest group's `fog`, else the scene's. A scene gets perspective
without 3D.

## 8. Behaviours

`behave` on a group is one behaviour or a list. Each behaviour keeps its own clock, advanced by the
frame's time (at most 50 ms per frame) times its speed, so a change of a bound speed never makes a
node jump. With reduced motion (the system setting, and if the client wants, battery saving) the
clocks stand still and particles stop being born; tweens still run.

**Node ids and seeds.** Behaviours are seeded so that every screen shows the same: the seed of a
node is `Hash(widgetID + nodeID)`, `Hash` FNV-1a 32-bit over UTF-8 bytes, random numbers from
mulberry32 (`pkg/scene/rand.go`). The node id is `n` for the scene, then `/i` per child index
(counting every child, drawn or not), the same inside a symbol under its `use`. A school's member
`i` is `<id>~i`, a particle `<id>~(n mod 1000)` (n counts the emitter's particles from 1), a group's
clip `<id>.clip`.

| Behaviour | Keys | What the client does (`pkg/scene/motion.go`) |
|---|---|---|
| `sway` | `amp` (5, may be bound), `period` (3) | rotate by `amp × sin(2π t / period + phase)`, `phase = SwayPhase(seed)` |
| `wander` | `bounds` `[x, y, w, h]`, `speed` (1) | the group's position is `Wander(seed, bounds, t)`; it faces left while `vx < −0.004`, right while `vx > 0.004` |
| `school` | `bounds`, `speed` (1), `count` (1 to 60, required), `spread` `[sx, sy]` (`[30, 15]`) | the centre wanders as above; member `i` of `School(seed + "m", count)` is at centre + `Offset(w, spread)` (`w` the frame clock, not scaled by speed), scaled by its `sz`, all facing the centre's way |
| `emit` | `from` `[x, y, width]`, `rate` per second (may be bound), `life` (2), `vel` `[vx, vy]` (`[0, −20]`), `drift` (0), `max` (40, ≤ 80) | particles as `Emit` gives them, born while the rate clock passes whole numbers and fewer than `max` live; drawn at age `a` at `(x + vx a + drift sin(2.5 a + ph), y + vy a)`, scaled by `sz`, faded by `ParticleAlpha(a / life)` |
| `spin` | `speed` revolutions per second (may be bound) | rotate by the accumulated `360 × speed × dt` (kept modulo 360) |
| `pulse` | `period` (1.5, may be bound, at least 0.05), `phase` (0), `mode` (`ring` or none), `scale` `[s0, s1]`, `opacity` `[o0, o1]`, `when` | while `when` is truthy (or absent) the phase advances by `dt / period`; `k = Pulse(phase, ring)`; scale and opacity are multiplied by their value at `k`; when off, `k = 0`, and a ring is hidden |

**Flow** (on a stroke): `{"speed": ..., "dash": [6, 10], "idle": 0.5}` draws the stroke dashed and
moves the dashes along the path at `speed` scene units per second; a negative speed moves them
backwards. Below `idle` the stroke is not drawn. `dash: [1, 12]` with round caps gives dots.

**Tween:** a binding with `tween: ms` shows a value that follows its result:
`shown += (target − shown) × (1 − e^(−dt × 1000 / (ms / 3)))` (`Tween`), colours channel by channel.
The first frame shows the result.

## 9. Tapping, dragging and screen readers

A `rect`, `ellipse`, `path` or `group` may have a `tap` or a `drag`. The region of a shape is its
fill by the nonzero rule (the stroke does not count), so a shape with a region has a `fill`
(`#00000000` is invisible) and an `ellipse` with `arc` cannot have one; a group's region is its
`area` `[x, y, w, h]` in the group's coordinates. A node hidden by `show`, or inside a group whose
opacity is 0, has no region. A group with `school` or `emit` has no region, and nothing inside it
has one (validation refuses them). `pkg/scene/regions.go` lists a scene's regions in order; the
fixtures list them for every widget, `vectors.json` has hit tests of shapes.

**Which region a touch goes to:** the last region drawn that contains the point. A client may make
regions smaller than its platform's minimum touch target larger for touch, without changing the
drawing: when no region contains the point, the touch goes to the enlarged region whose centre is
nearest. Authors keep regions at least about a ninth of the scene's shorter side.

- **Tap:** `{"action": "toggle", "arg": ..., "label": ..., "state": ..., "area": ...}` sends the
  action with `arg` as its value; `state` (truthy, usually a binding) makes it a switch that is on
  or off, which a screen reader says in the client's own words; `{"layer": "battery", ...}` is
  meant to open the widget's layer of ordinary widgets instead. Layers are not defined yet: a
  client draws a tap with a layer as a plain shape, not touched, pressed or focused, its label at
  most plain text for screen readers; it is still listed among the regions (section 14). A group
  with a tap that has an action and `press` (0.94) scales to `press` while the finger is down (a
  90 ms tween).
- **Drag:** `{"bind": "setpoint", "action": "set_temp", "axis": "angle", "center": [0, 0], "angles":
  [-135, 135], "range": [16, 26], "step": 0.5, "label": ..., "area": ...}`, or `axis` `x` / `y` with
  `track` `[start, end]` in the region's coordinates. The point is taken into the region's
  coordinates (the inverse of its transform) and mapped by `Drag.Value` (`pkg/scene/drag.go`): an
  angle beyond the ends counts as the nearest end, the value is rounded to the step, then to 4
  decimals, both half away from zero, as formats round (section 5.1), and kept in the range. While
  dragging the client shows its own value for `bind` at once; on release it sends one action with
  the value and goes back to the polled values. A value set from the keys (or a screen reader's increment) is sent
  once they rest; when the action needs `hold`, it stays shown until the press is held (in the
  panel Enter or Space for `hold` ms), and Escape, letting go early or leaving the element goes back
  to the polled values. `value` is how its value is said: a format such as
  `"%.1f °C"`, translated like the others; without it the number has as many decimals as the step
  (`Drag.ValueText`).
- **Labels:** every region has a `label` (a string, a binding or a parameter), translated (section
  10). A client exposes one accessible element per region in drawing order: a tap as a button (a
  switch with its state when it has `state`; a tap with a layer as plain text), a drag as an adjustable element (slider) whose
  increment and decrement move by `step`, with the label as its name and the value text as its
  value. TalkBack and VoiceOver read the scene by these; the canvas itself is hidden
  from them.

## 10. Language

The strings in a scene are Polish. `i18n` carries their translations, only the strings the scene
uses: `{"en": {"Filtr %d%%": "Filter %d%%", "pobór": "import"}}`. A client in another language
looks up every string it shows (texts, labels, values a `map` gives, plain string values) and every
format before writing the value into it; a string without a translation stays Polish. Numbers
follow the language (section 5.1).

## 11. Frames

A client animates a scene only while the tile is visible: off screen, in a background tab or app,
nothing runs, and on return the clocks go on (a frame's time is at most 50 ms). The first frame of
a tile is complete: tweens start at their results, behaviours at their clocks' zero.

**Static surfaces.** A client that shows a scene where nothing moves and nothing is touched (a
home screen widget, a preview) draws the first frame with reduced motion, or its usual plain tile
with the widget's name; the choice is the client's. Such a surface has no regions.

## 12. Versions and unknown elements

- `draw` is the vocabulary version the scene needs: the highest version of its elements, computed
  by vclu (`scene.NeededVersion`). A scene using only version 1 elements says 1 even on a newer vclu.
- The vocabulary only grows: a new element gets the next version, an existing one never changes
  meaning. A breaking change would be a new widget type.
- A client that knows a lower version than `draw` shows the placeholder tile asking to update the
  app, not a scene with parts missing.
- In a version it knows, a client skips a node of a kind it does not know (and its region), an
  unknown behaviour and an unknown icon, and draws the rest. vclu never sends one; this is a safety
  net. The `aquarium` and `composite` fixtures carry such a node (`caustics`) to test it.

## 13. Limits and broken scenes

vclu refuses scenes over them (`pkg/scene/scene.go`): 2000 nodes (symbols' counted once, not per
`use`), 5000 nodes drawn in a frame, 24 groups inside each other (24 pass, the 25th is refused), 60
members per school, 80 live particles per emitter, 200 characters per text (Unicode code points),
256 KiB per picture given as a data URI (the whole `href`), 1 MiB of JSON per scene.

Nodes drawn in a frame (`scene.Drawn`) count every node once, a group's `clip` as one more, a `use`
as one plus its symbol's nodes, and a group's children once per school member (`count`) or
particle (`max`, 40 if not given). The largest fixture draws 433.

A client checks a scene before drawing it. It refuses the whole scene, drawing an error tile
instead of any part of it, when the scene breaks a limit, a symbol uses a symbol, `w` or `h` is not
a number above 0, `draw` is not a whole number from 1, `nodes` is not a list or the JSON is not an
object. A `draw` above the version the client knows shows the update tile of section 12 instead.
Anything else wrong (an unknown node, behaviour, icon, key or token, a bad colour, a region
without a label) the client skips and draws the rest, as section 12 says. vclu sends neither kind;
the check keeps a broken scene from taking down the app.

`testdata/invalid.json` lists such scenes, and the ones at the edges of the limits, with the
`path` of the problem (`nodes[0].children[2]`, as `scene.Validate` names it). The ones with a
`code` are refused whole: `bad_json`, `scene_too_big` (given as `bytes`, a scene's length, instead
of a scene), `bad_draw`, `draw_newer`, `missing_size`, `no_nodes`, `too_many_nodes`,
`too_many_drawn`, `too_deep`, `symbol_nested`, `school_too_big`, `too_many_particles`,
`text_too_long`, `image_too_big`. The codes never change; a client may log them. The ones without
a code must draw: with a `path`, skipping the problem there; without one, whole.

## 14. Testing a client

1. Unit-test the computations against `vectors.json`: `hash`, `rand`, `format`, `token`, `mix`,
   `eval` (bindings, with their values, parameters, language and theme), `tween`, `drag`,
   `valueText`, `wander`, `school`, `sway`, `emit`, `pulse`, `particleAlpha`, `depth`, `path`
   (parse, bounds within 0.05, inside and outside; `error` ones refused) and `hit`. Floats agree
   within 1e-9, colours within 1 per channel (alpha 0.01).
2. For every fixture and both languages, list the regions of `scene` with `values` and compare with
   `regions`: ids, order, kind, label, action, layer, arg, bind, value, state.
3. For every case of `invalid.json`, the client refuses the scene with its `code` (and the error
   tile; the update tile for `draw_newer`) or, without a code, draws it.
4. Draw every fixture in both themes at the first frame and keep screenshots; a change in them is
   reviewed like code. The fixtures with unknown nodes must still draw everything else.
5. Drag: for the `thermostat` fixture, dragging the dial to its top gives 21, beyond the left end
   16; the blind's top 0 and bottom 100; a screen reader says the dial as "21,5 °C" in Polish.

A change of a result in `vectors.json` or of a fixture's regions is a contract change in vclu
(`Contract change:` in the PR) and needs a new version when it alters what an existing scene shows.
