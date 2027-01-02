# Contributing to vCLU

Thanks for your interest in contributing! vCLU is an AI-native smart home runtime — a lightweight, programmable controller with a Lua scripting engine, built-in MCP server for AI agents, and a web-based dashboard. We welcome contributions of all kinds.

## Getting Started

### Prerequisites

- Go 1.26+
- Git

### Build

```bash
git clone https://github.com/Domktorymysli/vclu.git
cd vclu
go build ./cmd/vclu/...
```

### Run locally

```bash
# Auto-detect network interface
./vclu --auto --data-dir ./data

# Or specify interface
./vclu --interface en0 --data-dir ./data
```

Web UI at `http://localhost:8080`. On first run, the setup wizard will guide you through configuration.

### Run tests

```bash
go test ./...
```

## Making Changes

### Branch naming

```
feat/short-description    # new feature
fix/short-description     # bug fix
docs/short-description    # documentation only
chore/short-description   # maintenance, deps, CI
```

### Commit messages

We use [Conventional Commits](https://www.conventionalcommits.org/):

```
feat: add auto-backup scheduler
fix: prevent nil panic in client reporter
docs: add Docker installation guide
chore: update bootstrap to 5.3.3
```

- Use imperative mood ("add" not "added")
- Keep the first line under 72 characters
- One logical change per commit

### Pull requests

1. Fork the repo and create your branch from `main`
2. Make your changes
3. Ensure `gofmt -l .` prints nothing, `go vet ./...` reports no issues and `go test ./...` passes
4. Run `go test -race` on the packages you touched (CI runs it on everything)
5. If users notice the change, add a file to `changelog.d/` (see its README); do not edit `CHANGELOG.md`, the release assembles it
6. Open a PR against `main`

Keep PRs focused — one feature or fix per PR. If your change is large, consider splitting it into smaller PRs.

If the `vulncheck` job fails, upgrade the module that brings in the vulnerability (`go get module@fixed-version`, then `go mod tidy`). If there is no fixed version and vCLU does not use the vulnerable code, add the id to `.github/govulncheck-accepted.txt` with the review date and the reason.

The same checks guard a release (`.github/scan-release.sh`, before anything is published) and run weekly on `main` and the latest release (`security.yml`):

- **Linux binaries** (`govulncheck -mode=binary`): also the Go toolchain they are built with; a finding in the standard library needs a release built with a fixed Go.
- **The release image** (Trivy, `.github/imagescan.sh`): Alpine packages with a fixed HIGH or CRITICAL vulnerability; usually a newer `alpine` in `Dockerfile.release`.
- **Vendored web libraries** (`.github/vendorcheck.sh`, OSV): every directory in `web/static/vendor/` has its line in `web/static/vendor/VERSIONS`; update the line with the files.

Findings of the last two that are reviewed and accepted go to `.github/scan-accepted.txt`, in the same format. The logs are public: a finding that affects vCLU is reported as in `SECURITY.md`, not in an issue.

#### PR checklist

- [ ] Code builds without errors
- [ ] Tests pass, also with `-race`
- [ ] User-visible changes have an entry in `changelog.d/`
- [ ] New user-visible behaviour has a contract test (see [Contracts](#contracts))
- [ ] No contract test weakened or removed, or the PR says `Contract change:` and why
- [ ] No unrelated changes mixed in

## Code Style

- Follow standard Go conventions (`gofmt`, `go vet`)
- Keep functions short and focused
- Error messages: lowercase, no punctuation (`"failed to read config"` not `"Failed to read config."`)
- Avoid adding dependencies unless truly necessary — the project aims to stay lightweight

### Frontend

- Vanilla JS (no frameworks) — keep it simple
- Use the existing prototype pattern for JS modules (see `backup.js`, `dashboard.js`)
- All user-facing strings must use the i18n system (translations in `web/locales/`)
- CSS follows the existing Bootstrap 5 + dark theme conventions

### Lua runtime

- Files in `pkg/lua/runtime/core/` implement the object system
- User-facing modules go in `modules/` (auto-loaded at startup)
- Always test Lua changes with `go test ./pkg/lua/...`

## Contracts

vCLU runs real houses, and much of its code is written with AI agents. The
behaviour that user scripts, plugins and integrations rely on is pinned down by
contract tests. A change that breaks one of them breaks someone's house.

| Contract | Guarantees | Tests |
|---|---|---|
| State changes | One real change = exactly one `state_changed` event with `old`, `value`, `origin`, `actor`; the same value emits nothing | `pkg/lua/state_change_test.go` |
| Who changed it | Entry points (web, MCP, MQTT/HA, HomeKit, CLU, Satel, modules, plugins) set `origin`/`actor`; timers keep the context they were created in | `pkg/lua/state_context_test.go`, `pkg/mcp/state_context_test.go`, `pkg/web/state_context_test.go` |
| Access control | `readonly`/`hidden` are enforced where commands execute; hidden objects never show up for bots, history included | `pkg/lua/access_*_test.go`, `pkg/lua/ha_*readonly_test.go`, `pkg/mcp/device_history_c0_test.go` |
| Expose | `expose()` options, `filter` thresholds (and the defaults `exposeRegistry()` gives sensors), events of exposed objects | `pkg/lua/exposed_objects_test.go`, `pkg/lua/state_filter_test.go`, `pkg/lua/sensor_default_filter_test.go`, `pkg/lua/lua_contract_test.go` |
| Output time limit | `expose():maxOn(s)` switches the output off s after it went on, whatever switched it on (a CLU report, module code, an integration, a Virtual object); it subscribes the object, also with Sync off, and reads one with no value; a repeated ON keeps the deadline, timed on a monotonic clock; the start survives a restart (an expired window is switched off at the first value, an untrusted wall clock opens a new one) and a Lua reload, which switches nothing off; an off is checked 5 s later and retried with backoff, from the second failure logged at error level and notified, the start kept until an OFF; starts no guard watches are dropped a minute after a clean load; its offs and reads go to each CLU one by one, spaced by `batchDelay`; `maxOn` as an option, a non-number or a value <= 0 fail at the caller's line | `pkg/lua/expose_maxon_test.go` |
| Clicks | `expose(obj, "click")` takes the source's OnClick, OnDoubleClick and OnLongPress as single, double and long, only the listed `kinds` (the option, else the object's `CLICK_KINDS`, else all); the source's value changes are no clicks; Home Assistant gets an `event` entity with `event_types` and each press as `{"event_type": kind}`, not retained, nothing at discovery, commands and `setValue` refused; HomeKit a StatelessProgrammableSwitch with the kinds as valid values and every press in order; no history entry | `pkg/lua/expose_click_test.go`, `pkg/homekit/click_test.go` |
| Retained commands | A command on an exposed object's `/set` topics (state, brightness, position, tilt, target_temp, a climate's mode and preset_mode) that the broker kept (retained) runs nothing and logs a warning, on the first subscribe and on every later one; the same message not retained runs | `pkg/lua/ha_retained_command_test.go` |
| Home Assistant after a reconnect | Discovery and states go out once at setup; after a reconnect of the default MQTT client (also a first connect when setup started offline or the link opened during it, or a connect event long after setup) and on a non-retained `online` on `homeassistant/status` the exposed objects go out again once, 1-5 s later (25 every 100 ms) and not sooner than 60 s after the last republish, by the current access (hidden stays out, readonly stays read-only), without clearing other registry objects; several requests while one waits and a setup run again (same state, a reload, the embedded broker's first connect) still give one; `offline` gives none; a module's callback on `homeassistant/status` and its unsubscribe leave HA's listener working | `pkg/lua/ha_rediscovery_test.go` |
| Thermostat in Home Assistant | A `climate` publishes current and target temperature, off/heat and its preset (none, away, schedule, boost for Grenton's set point, holiday, auto, heat-up); takes a target into `setSetpoint` clamped to `min`/`max`, `off`/`heat` into `stop`/`start` and a preset into `setMode` or `heatUp` (`boost = false` or `{ delta, minutes }`, default 2 °C for 60 min), announcing only the commands the object has; read-only announces and takes none; a CLU gets start/stop, mode and heat-up commands of all its thermostats 100 ms apart; `exposeRegistry()` leaves it out, unless `grenton.exposeThermostats` is on (off by default): then a CLU's thermostat is a writable climate, a virtual one still left out | `pkg/lua/ha_exposed_climate_test.go`, `pkg/lua/ha_climate_modes_test.go`, `pkg/lua/ha_climate_readonly_test.go` |
| Blind tilt in Home Assistant | A class 24 roller with slats (om.lua LamelMoveTimeout above 0) announces `tilt_status_topic`, `tilt_command_topic` (not when readonly) and 0..100, other covers no tilt; feature 8 is published as `100 - degrees * 100 / 90`; a tilt from HA reaches `setTilt` in degrees clamped to 0..90, a non-number, a cover without slats, a readonly or hidden one refuse it; `getTilt` and the dashboard slat slider show the reported angle | `pkg/lua/ha_cover_tilt_test.go`, `pkg/omparser/generator_tilt_test.go` |
| Virtual thermostat | `VirtualThermostat` switches its output only on crossing target ± hysteresis (both directions); a source without a change for `staleAfter` or an output on for `maxOn` switches it off; before a reload or a stop every output is switched off (once, only when not already off), and a new one starts with the output off and ignores the source's old value; `persist` keeps set point, mode and state; Home Assistant and `lib/panel` take it as a thermostat; with `lease` (>= 30 s, a `RemoteSwitch` or `RemoteLight` only, else an error at `new()`) heating is `switchOn(lease ms)` renewed every quarter of it with no history entry, event or expected change, every switch-off stays a plain `switchOff()` and ends the renewals; without `lease` the commands are as before | `pkg/lua/virtual_thermostat_test.go`, `pkg/lua/virtual_thermostat_release_test.go`, `pkg/lua/virtual_thermostat_lease_test.go` |
| Thermostat in HomeKit | An exposed `climate` with `getTarget` and `setSetpoint` (`RemoteThermostat`, `VirtualThermostat`) is a Thermostat: current and target temperature, off/heat (or cool) as in Home Assistant; the target's range and step from `min`/`max`/`step` (5-38 °C at most); a target or mode reported alone updates it; a target from the Home app goes to `setSetpoint` (in set point mode shown at once), a mode is put back; read-only drops PairedWrite and refuses writes; other accessories keep their ids | `pkg/homekit/climate_test.go`, `pkg/homekit/lua_command_test.go`, `pkg/lua/homekit_climate_test.go` |
| Colour light in HomeKit | An exposed `RemoteRGBLight` gets Hue and Saturation, other lights do not; a colour report alone updates them; Hue and Saturation from the Home app make one `setColor`, keeping brightness, On and white; readonly refuses them | `pkg/homekit/color_test.go`, `pkg/lua/homekit_color_test.go` |
| Virtual presence | `VirtualPresence` is on while a trigger is active, or a keep source after a start, or a closed door after a trigger went on (0 to 1) while it was closed, or one on at the closing is still on `doorGrace` s later (until it opens, also under an override), then `hold` s; a door closed behind someone leaving (trigger off within `doorGrace`) lets the hold run out; `setOverride(nil)` with no override changes nothing; a keep source or a door closed on an empty room never starts it; a signal in the hold extends it with no second `OnSwitchOn`; `setOverride(1/0/nil)`; `getReason`/`getRemaining`/`getDuration`; a failing handler skips no other handler nor the publish; starts empty, also after a reload (an active value reported again does not arm a trigger); unknown options and unresolved paths fail at `new()`; `expose(p, "occupancy")` is a Home Assistant `binary_sensor` with `device_class: occupancy` and a HomeKit OccupancySensor | `pkg/lua/virtual_presence_test.go`, `pkg/homekit/accessory_factory_test.go`, `pkg/mcp/sandbox_scenario_test.go` |
| Dashboard rooms | `section:area` / `dash:floor` pick widgets by kind in a fixed order, ids `area:` + path stay the same, `dashboard = false/true` | `pkg/lua/dashboard_area_test.go` |
| Dashboard room tiles | `section:room` counts lights, dimmers above 0 and shown switches on, covers open above 0 or moving; temperature and humidity are the average of the area's sensors, or a path or function, left out with none; the room it opens holds what `section:area` gives, with its ids (`#n` when shown twice), and acts through the usual values and actions; a disabled tile disables them; `dash:floor(..., { rooms = true })` gives one section of tiles in the floor's order (ids `area:@` + area); rooms follow expose changes and are not refilled per poll or by auth, PIN or the app manifest; `vclu_dashboards` with an `id` shows the tile, not its room's widgets (without `id` it lists dashboards, no widgets); `link` as a chip's; bad arguments fail at the module's line | `pkg/lua/dashboard_room_test.go`, `TestContract_MCPDashboards_ByID` in `pkg/mcp/tools_answers_contract_test.go` |
| Media | An upload is taken by its content (JPEG, PNG, WebP; never SVG), written again without metadata, at most 2048 px, JPEG or PNG with transparency; 10 MB per upload, 200 MB in all, the same picture one file; `media:<name>` in `:image`, the wallpaper and artwork becomes `/media/<hash>.<ext>`, a missing name logs once and leaves the tile empty; the wallpaper is only `media:`, a `/path` or `https://`; `/media/` answers a panel session or a viewer of a dashboard naming the picture, never anyone else; the MCP tools take base64 only | `pkg/media/media_test.go`, `pkg/lua/dashboard_media_test.go`, `pkg/web/media_test.go`, `pkg/mcp/tool_media_test.go` |
| Bind | `bind(a, b)` copies a change of either side to the other (`oneWay`: a to b only), once; a report of the value it wrote (within `Bind.ECHO_SECONDS`, a whole number for a fraction too) does not come back, another value is a change, for a cover or dimmer after `Bind.SETTLE_MS` without a report (its state then, if not the written one); binding a pair again replaces it; `initial` (default a) is copied at start, a side without a value once it has one; `map`/`unmap` convert, `true`/`false` go as 1/0 to a number, `nil` is never written; covers by position, plugin controls by get/set; `revert = true` (two ways only) sets a back to b's value with a log line (a function given as `revert` is called with the reason and that value instead) when a write to b fails, b settles on another value, or b reports nothing within `Bind.REVERT_SECONDS` (60 s); what cannot be bound fails at the caller's line; it returns an unbind. `CLU:bind(name, obj)` writes the feature at start and on a change (not the same value, never `nil`) without a blocking send, writes it again without the script when the CLU reports another value, runs `script` after a change in the same message; a feature not on the Grenton page is added for the Lua state only and, after the start, subscribed `RESUBSCRIBE_MS` later; a type changed on the page moves the binding; Lua keywords are no feature or script names | `pkg/lua/bind_test.go`, `pkg/lua/remote_clu_bind_test.go`, `pkg/mcp/sandbox_bind_test.go` |
| Lua runtime | Timers, GPIO polling, MQTT subscriptions and Go functions survive a Lua reload; pending state is flushed at shutdown | `pkg/lua/lua_contract_test.go`, `pkg/lua/lua_timers_test.go`, `pkg/lua/shutdown_test.go` |
| Callback time limit | A timer callback, work item (event, dashboard action, a module while it loads), HTTP endpoint handler or metric getter running longer than the limit (`lua.callbackTimeoutSeconds`, default 60 s; an HTTP handler at most 30 s) is stopped, also inside `pcall`, with a log line naming it and the limit (a plugin's timer: the plugin); the loop goes on with the next callback; an interval keeps its schedule; a synchronous HTTP request ends with the callback; `ExecuteWithTimeout` keeps its own timeout; `autoSubscribe` and Object Manager's code (`user.lua`, `om.lua`, `SYSTEM.Init`) are never cut; a presence whose listener was stopped is not left stuck | `pkg/lua/callback_limit_test.go`, `pkg/config/lua_test.go` |
| Persistent state | `persist()` and `persist = true` on virtual objects survive reload and restart | `pkg/lua/persist_test.go`, `pkg/lua/virtual_persist_test.go` |
| History | Changes survive a restart without fake entries; a torn file loses at most its last line; deleting data needs a web session | `pkg/history/`, `pkg/lua/history_test.go`, `pkg/web/handlers_history_test.go` |
| Async HTTP | Every async HTTP request from Lua (plugins, `HTTP:async*`, `HTTPRequest`) gets its own response and the transport error, however many are in flight | `pkg/lua/http_async_contract_test.go` |
| Crypto and bit | `Crypto` hashes, HMAC and AES match the RFC/NIST vectors; a GCM tag that does not match gives `nil, err`; a wrong key, nonce, IV, `alg` or padding fails at the caller's line; `bit` gives LuaJIT BitOp's results; modules, the MCP sandbox and plugins on API 1 and 2 have both without a permission, and a plugin's change stays in the plugin | `pkg/lua/crypto_test.go`, `pkg/mcp/sandbox_crypto_test.go` |
| Plugin links | An `object` field with `bind` links the plugin's control or sensor to the home object the user picked; only links the wizard's save confirmed apply (stored on the installed entry; a field that gets `bind` in an update, or a changed object id, preset, direction or target, waits for the wizard and is shown so on the card and in the update dialog); discover never fills a target; applied after onInit once the house is loaded, a sensor to the home only, a control both ways once per change without echo (the device's value at start; a failed command, one settling on another value or 60 s without a report puts the home object back with one log line), `to-plugin` only from the home; presets `onoff`, `percent`, `fraction` convert both ways, the user may invert a numeric one, an unknown preset refuses the form; a target read-only or hidden by expose or named so on the Access page is refused on save and skipped with a log line when it becomes so later (a default access level does not refuse); at most 30 writes a minute per link, then paused for a minute; a replaced registry entry is written as it is now; gone after stop, turn-off, suspension, uninstall and reload, nothing written after; plugin code has no way to list, add or change a link nor to write the target | `pkg/lua/plugin_links_test.go`, `pkg/plugins/links_test.go`, `pkg/web/plugin_links_test.go` |
| Plugin HTTP errors | A plugin's HTTP callback gets the error as its second argument and as `resp.err`; a poller's `done(data, err)` counts a tick as failed only with `err` | `pkg/lua/plugin_errors_contract_test.go` |
| Plugin MQTT | `plugin:mqttSubscribe` gives every callback on a topic each message as `(topic, payload, qos, retain)`, the same function once; it returns a function that unsubscribes that callback (`true`, then `false`), the last one releases the topic, nothing after the plugin stops; API 1's `MQTT:subscribe` replaces; `plugin:mqttConnected()` is the shared client's state, `plugin:onMqttConnection(fn)` gets `true`/`false` once per change (`true` after the subscriptions are sent again, no call at registration); a topic outside the grant is refused for every callback, another plugin's topic stays refused; both need the `mqtt` permission | `pkg/lua/plugin_mqtt_contract_test.go` |
| MCP device tools | `vclu_devices`, `vclu_device_set`, `vclu_device_execute`, `vclu_scenes`, `vclu_scene_execute` keep their JSON field names and types; dimmer `state` is 0..1, cover 0..100 | `pkg/mcp/tools_contract_test.go` |
| MCP dev tool answers | `vclu_logs` without `level` leaves out DEBUG and gives at most 50 entries, identical lines in a row as one entry with `repeated`; `level: "debug"` brings DEBUG back; `vclu_dashboards` without `id` lists `id`, `name`, `auth`, `widgetCount` and no widgets, with `id` that dashboard with its widgets, an unknown `id` is an error; `vclu_registry` gives `not_exposed` (at most 100, `not_exposed_count` all) with the objects imported from Object Manager that nothing exposes and the bot's profile does not hide, each with `path`, `class`, `type`, `name` and a `hint` that exposes it; every tool refuses an argument its schema does not name and a missing required one, naming the valid ones | `pkg/mcp/tools_answers_contract_test.go`, `pkg/mcp/registry_not_exposed_test.go`, `pkg/mcp/tool_args_test.go` |
| Dashboards | The definition of every widget type stays as it is; a header chip gives its text, icon and colour, `nil` leaves it out, an error shows on the chip only; bad arguments fail at the module's line | `pkg/lua/dashboard_definition_test.go`, `pkg/lua/dashboard_chips_test.go` |
| Dashboard ways to the apps | `:remote()` offers a dashboard through the cloud and on the apps' LAN listener; `{ lan = true }` only on the LAN; any other `lan` or `cloud` (`{ cloud = true }`, `{ lan = false }`, `{ lan = true, cloud = true }`, a non-boolean) an error at the module's line saying only `{ lan = true }` is supported for now, an unknown key too; `pin`, `poll`, `:roles()` and widgets' `remote` apply on every way; a LAN-only dashboard is not in the cloud's `dashboards` message nor the snapshot, a tunnel request for it (definition, values, action, PIN, page, socket, its camera and pictures) gets the unknown dashboard's 404, `Cloud.notify{ open = ... }` goes without `open`, the sees report through the tunnel leaves it out and no tab names it to a remote viewer; `GET /api/local/dashboards` lists a member's LAN dashboards, `lan: true` on the LAN-only ones (also in `/api/v1/dashboards`) | `pkg/lua/dashboard_remote_ways_test.go`, `pkg/web/remote_ways_test.go`, `cmd/vclu/cloud_remote_ways_test.go` |
| Scene widgets | A scene draws the same in every client: `pkg/scene`'s computations (hashing and seeds, random numbers, formats, theme tokens, colours, bindings, tweens, dragging and its value text, behaviours, SVG path data, hit tests by the nonzero rule) keep their results in `testdata/vectors.json`, the fixtures keep their regions, ids, labels, states and value texts in both languages; `Validate` refuses unknown keys (naming the valid ones), regions without a label or on a shape without a fill, regions in a school or an emitter, path data that does not parse, pictures other than the media library's or a PNG/JPEG data URI, and scenes over the limits; `NeededVersion` is the highest version of the elements used; docs/scene-contract.md is what the clients implement; `section:scene` with `Draw` builds each of the nine fixtures from Lua as the fixture has it (scene, `draw`, values, regions), puts the scene in the definition once per definition and only its variables (numbers, true/false, text) in the values, runs an action only with a value a region sends (a drag's range, a tap's `arg`) through the dashboard's access checks, and makes a broken scene its tile's `error` with the node's line while the rest of the dashboard works | `pkg/scene/*_test.go`, `pkg/lua/dashboard_scene_fixtures_test.go`, `pkg/lua/dashboard_scene_test.go` |
| Plugin widgets | `plugin:widget(name, spec)` defines `<plugin id>.<name>` and nothing else (no core type, no other plugin's); `section:widget(type, id, label, options, opts)` places it as an ordinary `scene`; the spec's keys (`options`, `draw`, `values`, `actions`, `strings`) and option types (`number`, `numbers`, `string`, `color`, `bool`, `list`, `value`, `object`) keep their meaning; options are checked at the user's line; the plugin's code gets a `value` option's value and an `object` option read-only, and an action marked `"user"` runs only the user's mapped function; a stopped plugin's tile is an error, never a failed module; the fixture aquarium drawn as a plugin's widget equals the fixture; on its own dashboard a plugin places only its own types (`:widget(name, ...)`, short or full name; another plugin's or a module's type, `object` options, a `value` option that is not a constant or function, `opts.actions` and `"user"` actions refused at its line, `:scene` too), served as an ordinary `scene` with its values and actions, errors in its log masked and as the tile's error, removed and rebuilt with the plugin, remote `readonly`/`confirm` and the user's grant as on any dashboard; `plugin:has("dashboard:widget")` | `pkg/lua/plugin_widget_test.go`, `pkg/lua/plugin_own_widget_test.go` |
| Cameras | `Camera.register` streams in the order main, sub, third, then by name, with `streamUsername`/`streamPassword` else `username`/`password`; a bad name or URL fails at the caller's line; an image widget showing a registered camera (`Camera.snapshotUrl(id)`, also with a query, or `opts.camera`) has `camera` and, with streams, `streams` in its definition, others neither; `?fresh=1` shares one cache, 0.5 s old at most at home, 1 s through the cloud for 2 minutes per viewer, then 3 s until 30 s without a fresh request; `/api/camera/:id/stream` only on the apps' LAN listener, only for a camera on a dashboard the viewer sees (its PIN given), else 404; credentials never logged | `pkg/lua/camera_streams_test.go`, `pkg/camera/manager_test.go`, `pkg/camera/fresh_test.go`, `pkg/web/camera_test.go` |
| Event scheduler | A CLU's EventScheduler (class 43) reads its rule list `{{id, state, "rule"},...}` (empty, `N\A`, quoted) into `{id, enabled, rule, minute, hour, days}` by id; the current rule (feature 1) is read with it, `N\A` none; `addRule` takes only `"minute hour * * days"` (0-59, 0-23, `*` or 0-6 lists, no ranges) and ids 1-16, a refused change returns `nil, reason` and sends nothing; add, delete, enable, disable, start and stop send execute 2, 3, 5, 6, 0, 1 and read the list again from the CLU (what the CLU says wins); `readonly()` refuses every change, also a raw `execute`/`set`; a plugin gets it read-only and reads it without the clu permission. `section:eventScheduler(id, label, scheduler, opts)` takes only a `RemoteEventScheduler` (span, visible, disabled, remote; not in the header nor a plugin's dashboard); type `event_scheduler`, its values `rules` ({id, enabled, hour, minute, days 0-6 or none for every day, rule}), `next` and `current` (ids), `nextIn` (whole days from the house's today to the next run, in the house's zone, given in the definition as `zone`), `running`, `count`, `max` 16, `readonly` for this viewer, `loading` before the first read; actions `add` {hour, minute, days}, `delete`/`enable`/`disable` {id}, `start`, `stop` go through the object, refused input is 400 with the reason and nothing sent, `remote = 'readonly'` (through the cloud and the apps' LAN listener) and a `readonly()` object are 403; the myGrenton import places this widget on it | `pkg/lua/event_scheduler_test.go`, `pkg/lua/dashboard_event_scheduler_test.go`, `pkg/web/dashboard_event_scheduler_test.go`, `pkg/omproject/mygrenton_scheduler_test.go`, `pkg/omparser/event_scheduler_test.go` |
| Week scheduler | A CLU's Scheduler (class 16) reads Data (feature 0) as 7 days from Sunday x 96 quarter-hours of two base-90 digits (0-8099) and the scale `+00:kk`/`+00*kk` (without it, from Max), and writes it back unchanged for an unchanged week (a slot whose text stays keeps its code); anything else is the tile's `error`, never a crash. `week()` is the calendar schedule's week (format 1, days mo..su, `values` the plan's values with Min and Max as text sorted by number, `label(value, name)` names them, `default` Min, `step` 15); `setWeek` takes only 15-minute times and palette values, refuses a stale version, sends `set(0, Data)` in one packet only after reading Data again and finding the plan it was made on, then reads everything back; `start`/`stop` send execute 0/1; only features 0-4 are read, 2 and 1 subscribed; `readonly()` refuses every change. `section:schedule(id, label, scheduler, opts)` (no `step`) answers `/schedule` and `set` as for a calendar's schedule, adds `running` and `start`/`stop`, 403 for a read-only object or remote viewer; the myGrenton import places it on a `SCHEDULER` | `pkg/lua/scheduler_test.go`, `pkg/lua/dashboard_week_scheduler_test.go`, `pkg/omproject/mygrenton_week_scheduler_test.go`, `pkg/omparser/scheduler_test.go` |
| Dashboard cover groups | A cover group's buttons and sliders reach every cover, 50 ms apart without blocking; a new movement or slat command drops the rest of the old series of its kind, stop ends both, disabling stops it; tilt goes only to covers reporting one; counts (no reading = unknown), average and section header follow the covers; a function list is read each time; ids `_group_*`/`_section_*` are refused | `pkg/lua/dashboard_covers_test.go` |
| Unknown is not off | A value never reported, or one whose CLU does not answer (a failed renewal, poll or firmware check, or a renewal still unanswered at the next; any answer brings it back), is never off, 0 or closed (offline takes 3 missed answers in a row and 60 s without one; a single lost answer changes nothing): HomeKit answers "not responding" for every accessory type, Home Assistant gets `None` for a state below 0 and a retained `vclu/clu/<serial>/availability` listed with `vclu/status` (`availability_mode: all`), a dashboard toggle has no value, an area widget of a CLU object `available`, a room tile counts it as `unknown`, a panel shows `--`, MCP device answers `state: null`, `available` and `last_seen`; `ExposedHandle:isAvailable()` and StateBus `availability_changed` `{clu, available}` | `pkg/homekit/accessory_factory_test.go` (`TestNilValueNoResponse`), `TestCluOfflineNotResponding` in `pkg/homekit/stage2_test.go`, `pkg/lua/clu_availability_test.go`, `TestDashboardAreaUnknownNotOff` in `pkg/lua/dashboard_area_test.go`, `TestPanelUnknownNotOff` in `pkg/lua/panel_test.go`, `TestUnknownCoverAsksCLUNothing` in `pkg/homekit/stage2_test.go` |
| Dashboard media player | `section:player` takes a MusicCast device or a table of functions; the values carry only playing, title, artist, album, artwork, volume, muted, power, online (artwork only as an absolute http(s) URL); each action calls its function with its argument, a missing function hides its button and its action is an error; volume 0..100; an error in `getState` is the tile's error; bad arguments fail at the module's line | `pkg/lua/dashboard_player_test.go` |
| Dashboard forecast | `section:forecast` takes the Weather plugin (by `getForecast`) or a function; days before today in the house's zone are dropped, then `days` are kept; `hours` is a count (the current hour and `hours - 1` after it); temperatures and rain to one decimal, chance (0-1, or a percent above 1) as a whole percent 0-100, `icon` as an alias of `iconName`, an icon that is not `^[%w-]+$` is `cloud`; `nil` is "no forecast", an error in `src` is the tile's error; bad arguments fail at the module's line. Plugins get `datetime` in the house's zone without `setTimezone` | `pkg/lua/dashboard_forecast_test.go`, `TestPluginSandboxDatetime` in `pkg/lua/lua_plugin_test.go` |
| Dashboard table | `section:table` needs `opts.columns`; unknown option or column keys, a repeated key, decimals outside 0-6, a `sort` that is not a column fail at the module's line; `rows` is read on every poll; `rows` must give a list 1..n (a map or holes are the tile's error); cells are numbers, text or booleans (NaN is empty, decimal text in a column with `decimals` a number, hex not), anything else, an error in `rows` or a row that fails to read is the tile's error and the other widgets keep their values; text sorts case-insensitively with digit runs as numbers; the first 1000 rows are read; `sort` is ascending (`desc = true`: descending, a boolean that needs `sort`) and stable with empties last both ways, before `limit`; at most 200 rows are sent with the `total`; a colour from `color(row, key)` only when it is a colour name, `#hex`, `rgb()` or `hsl()` | `pkg/lua/dashboard_table_test.go` |
| Dashboard visibility | `opts.visible` on any widget, group and section is read on every poll; a hidden one is described but not read, in the definition, the values or its bars, and its actions are refused before its `disabled()` is called; every widget type takes it; an error shows it | `pkg/lua/dashboard_visible_test.go`, `pkg/lua/dashboard_widgets_visible_test.go` |
| Dashboard text input and list | `section:input` and `section:list` text reaches `onSubmit`/`onAdd`/`onEdit` trimmed (control characters as spaces); empty text, a non-string and text over `maxLength` (default 200, at most 1000 characters) are refused without a call; `false, msg` or `nil, msg` from the function (or its error) answers `{error = msg, field = true}`; an item id from the page is compared as text with the ids `getItems()` gives now and an unknown one is refused before `onToggle`/`onDelete`/`onEdit`, which get the id as `getItems` gave it; the answer to a list change carries the items; `capabilities.edit` only with `onEdit`; disabled, hidden and remote readonly refuse as for a toggle; the action body is capped at 64 KiB; unknown options and bad arguments fail at the module's line | `pkg/lua/dashboard_input_list_test.go`, `pkg/web/dashboard_action_http_test.go` |
| Dashboard gauge | `section:gauge` sends a value outside `min`..`max` as it is; a target from a function is read on every poll (an error hides it); `getValue` failing or giving what is not a finite number (decimal text is one) is the tile's error with a null value; unknown options, `min >= max`, thresholds not ascending fail at the module's line | `pkg/lua/dashboard_gauge_test.go` |
| Dashboard press and hold, gate | `opts.hold` on a button, a toggle and `section:gate` (default on) gives the definition `hold` in ms; their actions run only with `held` (the fifth argument of `executeAction`, `"held": true` in the HTTP body) and nothing runs without it; Stop is a tap; the gate's state is one of its five words or none; `hold` with `confirm` and unknown options fail at the module's line | `pkg/lua/dashboard_hold_test.go`, `pkg/web/dashboard_action_http_test.go` |
| Dashboard bars | `section:bars` buckets start at the house's midnight or on the hour (DST days 23 or 25 h); `delta` is never negative, a single bad reading (a dip, or a spike up) adds nothing, a reset is followed, a rise across bucket edges is split by time and one over a gap longer than 1.5 buckets is left out; an empty bucket is `null`; a page reads only its own widgets' bars, never the raw metric | `pkg/lua/dashboard_bars_test.go`, `pkg/web/dashboard_bars_test.go`, `pkg/metrics/buckets_test.go` |
| Dashboard colour temperature | `section:colorTemp` takes functions or an object with `getColorTemp`/`setColorTemp`; a set outside `min`..`max` is clamped, a reading outside is sent as it is; mireds are converted with `unit = "mired"`; a failing getter is that widget's error only; `lib/cct` mixes two channels keeping brightness and kelvin; `section:area` gives it to a light that has those methods | `pkg/lua/dashboard_color_temp_test.go`, `pkg/lua/cct_test.go` |
| Dashboard thermostat modes | `section:thermostat` switches a `VirtualThermostat`'s manual, holiday and off, and a table of functions' `opts.modes`; the `mode` action is refused for an unlisted value, while read-only, locked or disabled; a `RemoteThermostat` only shows its mode | `pkg/lua/dashboard_thermostat_modes_test.go` |
| Dashboard energy flow | `section:energy` nodes and lines from the powers read now; a node without its function is left out with its lines; a failing source shows on its node only; home from the balance when not measured; no line is negative and a node never gives out more than it has | `pkg/lua/dashboard_energy_test.go` |
| Dashboard WebSocket | `/api/dashboard/<id>/ws` starts with what `/values` answers, then sends only the widgets that changed or are gone, and `definition` after a reload; one `getValues` per dashboard for all its sockets, none with no socket open; the auth of `/values`, another site's `Origin` refused, a changed PIN closes the socket; 8 sockets per address, a flooding client closed with 1008; the page polls while the socket is not open | `pkg/web/dashboard_live_test.go` |
| Dashboard app mode | `:width('full')` is in the definition only when set, a bad value fails at the module's line; `/d/<id>/manifest.webmanifest` is served without the dashboard's auth and holds only its name (a `session` dashboard's id until login), theme colour, icons and scope `/`; unknown dashboard 404; the page and the PIN page link it with the home-screen meta tags | `pkg/lua/dashboard_width_test.go`, `pkg/web/dashboard_app_test.go` |
| Calendar schedule editing | An editable schedule nobody saved behaves as its code and `week()` gives its weekly windows (over midnight split at the day's end); `setWeek` checks the week (in order, no overlap, listed values, not the default, up to 48 a day) and the version, applies the value at once and survives a reload and a restart, the module's fixed windows still win; `resetWeek` brings the code's hours back; `edit` fires once per runtime change of a schedule or an event with `origin` and `actor`; `build()` refuses `workday`, a weekly window after a fixed one, `roles` without `editable`, an editable schedule without `values`. Through a dashboard: the `schedule` widget's `set`/`reset` and `GET .../schedule` agree on who may edit (`roles`, the cloud's owner and admins, the house only on a PIN or session dashboard when `roles` is set, never a device API client, never `remote = 'readonly'`); every refusal has its HTTP status (403, 409 with the current week, 400). A calendar made editable with `Calendar.new(id):editable()` takes `add`, `update`, `remove` (a user event only) and `skip`/`unskip` on its widget under the same rules, the range says `editable` per viewer and shows skipped days only to who may edit | `pkg/mcp/calendar_week_test.go`, `pkg/web/dashboard_schedule_test.go`, `pkg/web/dashboard_calendar_edit_test.go`, `pkg/lua/dashboard_schedule_test.go` |
| Sandbox | `vclu_draft_test` has no real side effects and runs on a virtual clock | `pkg/mcp/sandbox_*_test.go` |
| Disk space | `GET /api/storage` (login) keeps its fields; `low` below 10% or 500 MB free, whichever is larger, `critical` below 3% or 100 MB; "full in N days" only with growth and under 90 days; the banner on every panel page names the largest part; sizes come from a walk at start and every 15 min, never per request; `vclu:disk_free_bytes`, `vclu:history_bytes`, `vclu:log_bytes_per_hour` are listed and never asked from Lua; while critical, history removes day files older than 7 days, never today's, and logs it once | `pkg/storage/storage_test.go`, `pkg/web/storage_api_test.go`, `pkg/history/low_disk_test.go`, `pkg/logstream/rate_test.go` |
| Update check | The request carries only `id`, `version`, `os`, `arch` and `User-Agent: vclu/<version>`; the id is a UUID v4 kept in the data directory; 1-10 min after start, then 6 h ± 30 min, no retries, one at a time; nothing is sent when off in `.vclu.json` or with `VCLU_UPDATE_CHECK=off`; `GET /api/update` needs a login and keeps the last good answer; notes are escaped | `pkg/updatecheck/`, `pkg/config/updatecheck_test.go`, `pkg/web/update_api_test.go` |
| CLU user features | A feature picked on the Grenton page is `CLU<serial>.<name>` with the value typed as the page saved it (number, string, boolean; text that looks like a number stays text), `onChange` and history (origin `grenton`); with Sync on it is subscribed as the entry `"name"` in the CLU's `clientRegister` sessions, next to its objects, each script at most 1100 bytes; a series of changes on the page subscribes again once, in the background; a report's texts are quoted (a comma, brace, quote or escape inside keeps every entry in place), a trailing `\n\r` is ignored; `nil` shows it as missing without a value and the session goes on, a later value brings it back; a value of another type is not applied; `setValue` takes only its type and a text of at most 200 bytes (refused before anything is sent or kept), writes with `setVar` quoted as `CLU:set`; ticked on the Sync list and saved with it (a save without `features` keeps them); a name that is not a Lua identifier is refused by the page, the save, the config (logged) and Lua; the type comes from the CLU's imported om.lua (`name = value -- type` lines) when it declares the name; exposed read-only: a number a Home Assistant sensor, a string text, a boolean a binary sensor | `pkg/lua/remote_features_test.go`, `pkg/server/client_subscription_test.go`, `pkg/web/grenton_features_test.go`, `pkg/config/sync_config_test.go` |
| Grenton protocol | Discovery encryption stays compatible with real CLUs; CLU state subscriptions are kept and renewed; the CLU's answer to a renewal corrects a state whose report was lost | `pkg/cipher/`, `pkg/server/`, `pkg/server/renew_reply_test.go` |
| GATE Alarm objects | On a GATE Alarm (om.lua FwType 00000002, HwType 00000012) `GATE:new(100-103, 150-153, ...)` objects are registered as `RemoteGate*` under `<CLU ID>.<object ID>` with their names, from a diagnostic pack and from om.lua alone alike; the same classes on another CLU are left out with a warning; values follow the GATE and fire the events; disarming (a zone's DisarmZone, a section's Disarm, any `set` on either, by method, `execute`, `set`, Wire or Home Assistant) is refused unless `grenton.gateAlarm.allowDisarm`; only the listed methods are sent and no feature is written (connections read-only, `Nr` refused), an index that is no whole 0-9999 is refused, and replacing the setting's Lua global does not allow disarming; the features with the panel's passwords, codes, key and address are never read or written; the stored `om_<serial>.lua` has no `:set` line of a GATE's objects and no GATE Wi-Fi, also for copies kept before (cleaned at start); zones and sections are exposed only by `expose()`, inputs and devices as binary sensors, outputs as switches | `pkg/omparser/gate_alarm_test.go`, `pkg/lua/gate_alarm_test.go`, `pkg/web/om_gate_alarm_test.go`, `pkg/config/grenton_test.go`, `pkg/server/gate_settings_test.go` |

Rules:

- **Do not weaken or delete a contract test to make your change pass.** If a
  contract really has to change, start the PR description with
  `Contract change:`, explain why and how existing user scripts migrate.
- **New user-visible behaviour gets a contract test**: test what a user script
  or an integration sees (events, values, errors), not internals.
- **Tests run without hardware or network.** Use the existing fakes: Lua
  harnesses in `pkg/lua/*_test.go`, the sandbox in `pkg/mcp/`, temp dirs for
  files. A test that needs a real CLU or panel cannot run in CI.
- **No wall-clock sleeps for logic.** Use the virtual clock (sandbox) or an
  injected `now`; when a test must bound real time, loosen it under `-race`.

## Project Structure

```
cmd/vclu/           # main binary entrypoint
pkg/
  config/           # .vclu.json configuration
  server/           # Grenton UDP protocol
  web/              # web UI handlers and routes
  lua/              # Lua engine and Go-Lua bindings
  lua/runtime/      # Lua runtime (bootstrap, core objects)
  mcp/              # MCP (Model Context Protocol) server
  homekit/          # Apple HomeKit bridge
  metrics/          # time-series metrics collector
  accesscontrol/    # profile-based access control
web/
  templates/        # Go HTML templates
  static/           # JS, CSS, vendor libs
  locales/          # i18n translations (en.json, pl.json)
deploy/             # systemd service, install scripts
```

## Reporting Issues

- Use GitHub Issues
- For bugs: include vCLU version (`vclu --version`), OS, and steps to reproduce
- For features: describe the use case, not just the solution

## License

This project uses the [Business Source License 1.1](LICENSE).

**Why BSL?** vCLU is a solo project built over months of evenings and weekends. BSL protects this work from being repackaged and sold as a competing product, while keeping the source fully open for everyone to use, learn from, and contribute to. After 4 years each release converts to Apache 2.0 — fully permissive, no strings attached.

**What this means for you:** You can use vCLU for anything — personal, commercial installations, integrations — except building a competing controller product.

**Contributions are accepted under the [MIT license](https://opensource.org/license/mit).** By
opening a pull request you agree that your contribution may be used under the MIT license, and so
under the project's license, whichever that is now or later.
