### Plugins

- **Plugin devices linked to home objects in the wizard** - an `object` field in form.json with `bind` names the plugin's own control or sensor; the user picks the home object from a list and the core keeps the two in step, no module needed. A sensor goes to the home object, a control both ways (a command the device does not take puts the home object back, with a log line), `"direction": "to-plugin"` only from the home; `"preset"` converts values (`onoff`, `percent`, `fraction`), and the user may invert a numeric one per link. A home object that is read-only or hidden from integrations cannot be picked; a link writes at most 30 times a minute. Only links the user saved in the wizard apply: one a plugin update adds waits until confirmed there. The plugin's card and the update dialog list the links ("controls: CLU1.DOU0012 (Lampa salon)"). A form using these fields is refused by an older vclu as written for a newer one ([#362](https://github.com/Domktorymysli/vclu/issues/362)).

### Lua runtime

- **`bind(a, b, { revert = true })`** - a write to b that fails, that b settles on another value, or after which b reports nothing within `Bind.REVERT_SECONDS` (60 s), sets a back to b's value with a log line (or calls the function given as `revert`): a DOUT goes back when the Wi-Fi relay it drives did not switch ([#362](https://github.com/Domktorymysli/vclu/issues/362)).
