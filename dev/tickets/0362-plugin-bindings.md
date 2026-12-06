# #362: Plugins: the core binds a plugin's device to a home object, chosen in the wizard

- **Type:** feature
- **Area:** plugins
- **Size:** L
- **Epic:** —
- **Blocked by:** —
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** — (a Grenton DOUT for a final check by hand)

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A plugin's device can follow and drive a home object without a module: the user links them in the wizard, the core keeps them in step, and the plugin's card says what it controls.

## Context
Home objects are read-only to a plugin (`PluginSandbox.lua`, `readOnlyProxy`; docs `plugins/permissions.md`). Today a module links them with `bind` (`core/Bind.lua`), copied by hand or saved from `plugin:moduleCode`. The wizard's `object` field (`pkg/plugins/form.go`, `ObjectTypes`) is a text field. The plugin never gets a write handle; the core does the writing, as `bind` already does for modules.

## Design
- form.json, a device row field: `{"type": "object", "bind": "<plugin object id>", "objectTypes": [...], "preset": "percent"}`. `bind` names the plugin's own control or sensor (as `getExposed` lists them); the row's value is the home path the user picks. Optional `"direction": "to-plugin"` for a plugin sensor fed from the home.
- Direction: a plugin sensor → the home object; a plugin control ↔ both ways; `to-plugin` only home → plugin.
- Presets instead of `map`/`unmap`: `onoff`, `percent` (0..100 ↔ 0..1), `fraction`, `percent_inv`. Unknown preset: the form is refused.
- Stored with the plugin's settings; applied after `onInit`, removed on stop, turn-off, suspension, uninstall and reload.
- A target that is read-only or hidden from integrations (`expose`, Access page) is refused when saved and skipped with a log line if it became so later.
- The plugin cannot read, add or change links: no API for it; its settings show the path as plain text at most.
- The card and the install/update screen list the links: "controls: CLU1.DOU0012 (Lampa salon)".
- `bind` gets `revert = true`: when the device's command fails (the plugin control reports an error or its value does not follow within the timeout), the home object is set back to the device's value. Also available to modules.

## Files
- `pkg/plugins/form.go`, `loader.go` (settings), `grants.go`
- `pkg/lua/runtime/core/PluginSandbox.lua`, `PluginAPI.lua`, `Bind.lua`
- `web/static/js/plugins.js`, `web/templates/plugins.html`, `web/locales/*.json` (object picker, links on the card)
- docs: `plugins/wizard.md`, `plugins/permissions.md`, tutorial 29 (bind)

## Acceptance criteria
- [ ] A link from the form is applied after start: a plugin control change reaches the home object and back, with no echo (`TestPluginBindApplied`).
- [ ] Each preset converts both ways; an unknown one refuses the form.
- [ ] Sensor links go one way; `to-plugin` only from the home.
- [ ] Links are gone after stop, turn-off, uninstall and reload; nothing is written after.
- [ ] A read-only or hidden target is refused on save; one that becomes so later is skipped with a log line.
- [ ] From plugin code there is no way to list, add or change a link, nor get a write handle to the target (tests try each path the sandbox offers).
- [ ] `bind(a, b, {revert = true})` restores the home object when the device does not follow.
- [ ] The card and the install/update screen show the links.
- [ ] e2e: the wizard with an object picker in vclu-e2e.
- [ ] Security review by a subagent before merge.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0362-plugin-bindings.md`.

## Contract impact
Plugin API 2 form.json: `bind`, `preset`, `direction` on `object` fields; an older vclu refuses such a form as written for a newer one. `bind` gets an option. Modules and `moduleCode` unchanged. Needs a decision record (`dev/decisions/`): the core writes to the home on a plugin's behalf only through links the user made.
