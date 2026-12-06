### Plugins

- **Plugin devices linked to home objects in the wizard** - an `object` field in form.json with `bind` names the plugin's own control or sensor; the user picks the home object from a list and the core keeps the two in step, no module needed. A sensor goes to the home object, a control both ways (a command the device does not take puts the home object back), `"direction": "to-plugin"` only from the home; `"preset"` converts values (`onoff`, `percent`, `fraction`, `percent_inv`). A home object that is read-only or hidden from integrations cannot be picked. The plugin's card and the update dialog list the links ("controls: CLU1.DOU0012 (Lampa salon)"). A form using these fields is refused by an older vclu as written for a newer one ([#362](https://github.com/Domktorymysli/vclu/issues/362)).

### Lua runtime

- **`bind(a, b, { revert = true })`** - a write to b that fails, or that b neither confirms nor starts moving towards within `Bind.REVERT_SECONDS` (10 s), sets a back to b's value: a DOUT goes back when the Wi-Fi relay it drives did not switch ([#362](https://github.com/Domktorymysli/vclu/issues/362)).
