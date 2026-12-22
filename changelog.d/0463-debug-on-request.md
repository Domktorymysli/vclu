### Web panel

- Contract change: **the log page keeps hours, debug only when you ask** - vclu no longer keeps debug lines (each CLU report, MQTT and Home Assistant publish, plugin HTTP request) in the panel's log: they were 98% of it and pushed a warning from five minutes ago out. On the Debug page "Show debug" keeps them for 15 minutes (the time left is next to the button, "Hide debug" stops it), then it stops by itself; nothing is saved, a restart starts without it. `"log": { "level": "debug" }` in `.vclu.json` keeps them all the time, as before. The level filter now shows the chosen level and above and starts at Info; Debug+ shows everything ([#463](https://github.com/Domktorymysli/vclu/issues/463)).

### MCP

- Contract change: **`vclu_logs` with `level: "debug"` starts collecting debug** - debug lines are kept for 15 minutes from that call. When there were none yet, the answer says so in `note` (with `debug_until`): reproduce the problem and call again ([#463](https://github.com/Domktorymysli/vclu/issues/463)).

### Lua runtime

- Contract change: **analog inputs and a module's supply voltage are sensors with a value** - Object Manager's `AnalogIN` (`CLU212345678.ANA0001`) and `PowerSupplyVoltage` (`CLU212345678.POW0001`) were on/off inputs. Now they are a voltage in V: in Home Assistant a sensor (`device_class: voltage`) instead of a binary sensor, so `binary_sensor.…` becomes `sensor.…` - update automations that use the old entity; Home Assistant does not carry its history over, vclu's history stays. In Apple Home and Matter the fake motion and occupancy sensors are gone. They get the default filter `{ delta = 0.5, heartbeat = 600 }`, so a supply that moves by 0.1 V no longer fills the history and MQTT; a filter in a module wins: `ExposedObjects:defaults("CLU212345678.ANA0001", { filter = false })` brings every reading back. No re-import needed ([#463](https://github.com/Domktorymysli/vclu/issues/463)).
