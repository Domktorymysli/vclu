### Web panel

- Contract change: **the log page keeps hours, debug only when you ask** - vclu no longer keeps debug lines (each CLU report, MQTT and Home Assistant publish, plugin HTTP request) in the panel's log: they were 98% of it and pushed a warning from five minutes ago out. On the Debug page "Show debug" keeps them for 15 minutes (the time left is next to the button, "Hide debug" stops it), then it stops by itself; nothing is saved, a restart starts without it. `"log": { "level": "debug" }` in `.vclu.json` keeps them all the time, as before. The level filter now shows the chosen level and above and starts at Info; Debug+ shows everything ([#463](https://github.com/Domktorymysli/vclu/issues/463)).

### MCP

- Contract change: **`vclu_logs` with `level: "debug"` starts collecting debug** - debug lines are kept for 15 minutes from that call. When there were none yet, the answer says so in `note` (with `debug_until`): reproduce the problem and call again ([#463](https://github.com/Domktorymysli/vclu/issues/463)).

### Lua runtime

- Contract change: **a module's supply voltage is a voltage and reports only real changes** - `PowerSupplyVoltage` from the Object Manager import (`CLU221000290.POW1626`) is exposed as a voltage in V (in Home Assistant a sensor instead of a binary sensor, not in HomeKit) with the default filter `{ delta = 0.5, heartbeat = 600 }`, so a supply that moves by 0.1 V no longer fills the history and MQTT. In Home Assistant the auto-exposed supply voltage becomes a voltage sensor (`device_class: voltage`, V); its history stays, kept by its path. A filter in a module wins: `ExposedObjects:defaults("CLU221000290.POW1626", { filter = false })` brings every reading back ([#463](https://github.com/Domktorymysli/vclu/issues/463)).
