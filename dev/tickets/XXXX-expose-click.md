# #XXXX: Expose type for button clicks: single, double and long presses

- **Type:** feature
- **Area:** home-assistant, homekit
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** Apple Home: the maintainer checks the button in the Home app (its automations
  per press); no physical button needed

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A wall button exposed as `click` reports its single, double and long presses to Home Assistant
as an event entity and to Apple Home as a programmable switch, so automations there can use them.

## Context
The expose type `button` is a button to press from Home Assistant, not an input. A button that
reports presses can only be handled in Lua today: the @vclu/boneio object has
`onEvent(fn(kind, duration))`; a Grenton input (DIN) fires `OnClick` / `OnLongPress` on its CLU,
which a script on vCLU forwards with `_:event("CLU….DIN0001.OnClick")` (`Registry.lua`,
`RemoteSensor:onClick`). Neither reaches Home Assistant or HomeKit.

Decisions:
- The type is `click`: stateless and read-only. Its source is any object with
  `onEvent(name, fn)`, as every Remote* and Virtual* object has: its events `OnClick`,
  `OnDoubleClick` and `OnLongPress` are the kinds `single`, `double` and `long`
  (`TypeMap.clickEvents`). Named events as Grenton's own, so an input forwarded with `_:event`
  needs nothing more. `OnHold`, `OnShortPress` and `OnSwitchOn` are no clicks. No press and
  release: HomeKit has none, and a binary sensor already shows a held button.
- `VirtualClick:new(name)` and `:click(kind)` (default `single`; another kind raises at the
  caller's line) make one in a script (an MQTT message, an HTTP call). Its value is the last kind.
- Expose option `kinds` (a list of `single`, `double`, `long`) says which kinds the button has;
  else the object's `CLICK_KINDS` (`RemoteSensor`: single and long, a Grenton input has no double
  click), else all three. A kind not listed goes nowhere.
- Home Assistant: an `event` entity, `homeassistant/event/<unique_id>/config` with `event_types`
  (the kinds) and `device_class: button` (the `device_class` option wins, e.g. `doorbell`), no
  `command_topic`. A click publishes `{"event_type":"single"}` on the state topic, not retained (a
  retained click would fire again when HA restarts); nothing is published at discovery. A command
  to its topic is refused.
- HomeKit: a StatelessProgrammableSwitch, ProgrammableSwitchEvent 0 single, 1 double, 2 long, its
  valid values the kinds; a click is sent as an event. The source's own value (a DIN's 0/1) and
  the periodic refresh never reach it. Clicks go to the bridge in order, not merged per path as
  values are.
- History: a click is no state and leaves no entry; the handle's last change is the last click
  (`lastChanged` in `vclu_devices`). The source's own value changes are recorded as before.
- Dashboards and panels have no widget for it (`section:area` leaves it out; `lib/panel` shows the
  value as text when added by hand). `setValue` on the handle is refused.
- Out of scope: Smart Panel buttons (their events go to `click(name, input)` for `lib/panel`) and
  the boneio plugin, whose `onEvent(fn)` changes to the named events in the plugin.

## Files
- `pkg/lua/runtime/core/ExposedObjects.lua`, `pkg/lua/runtime/utils/TypeMap.lua`
- `pkg/lua/runtime/objects/VirtualClick.lua`, `pkg/lua/runtime/objects/RemoteSensor.lua`,
  `pkg/lua/runtime/objects/init.lua`, `pkg/lua/embed.go`, `pkg/lua/runtime/core/PluginAPI.lua`
- `pkg/lua/runtime/integrations/homeassistant/StatePublisher.lua`, `.../Commands.lua`
- `pkg/lua/runtime/bootstrap_go.lua`, `pkg/homekit/accessory_factory.go`, `pkg/homekit/server.go`
- `pkg/lua/expose_click_test.go`, `pkg/lua/expose_click_plugin_test.go`, `pkg/homekit/click_test.go`
- `docs/ai/examples.md`, `docs/ai/lua-api-reference.md`, `docs/integrating.md`,
  `pkg/lua/AGENTS.md`, `pkg/homekit/AGENTS.md`, `CONTRIBUTING.md`, `web/locales/`,
  `pkg/mcp/tools_dev.go`, `tools/generate-api-reference/main.go`

## Acceptance criteria
- [ ] The discovery is an HA `event` with `event_types`, `device_class` and no `command_topic`;
  a click publishes `{"event_type": ...}` not retained, nothing at discovery
  (`TestHADiscoveryClick`, `TestHAClickPublishesEvent`).
- [ ] A kind not listed and a click of an unexposed or hidden object publish nothing
  (`TestClickKindNotListedGoesNowhere`, `TestClickAfterUnexpose`).
- [ ] A command to its topic and `setValue` are refused (`TestHAClickRefusesCommand`).
- [ ] A source's value change is no click; a Grenton input forwarded with `_:event` is
  (`TestClickFromGrentonInput`).
- [ ] Bad `kinds`, a source without `onEvent`, a bad `VirtualClick:click` kind raise at the
  caller's line (`TestExposeClickRefused`).
- [ ] HomeKit makes a StatelessProgrammableSwitch with the kinds as valid values and sends each
  click, also the same kind twice (`TestClickAccessory`, `TestClickReachesHomeKit`).
- [ ] `button` makes no accessory and its discovery is unchanged (`TestTypesWithoutAccessoryAreLeftOut`,
  `TestHADiscoveryButtonUnchanged`).
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/XXXX-expose-click.md`.

## Contract impact
A new expose type and object, so new behaviour for scripts and integrations; a row "Clicks" in
CONTRIBUTING.md's contracts. `button` and the other types are unchanged. No decision record.
