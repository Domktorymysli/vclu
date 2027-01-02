### Home Assistant

- **Contract change: a Grenton thermostat's mode is set from Home Assistant** - an exposed
  climate takes `hvac_mode` off/heat (`stop()`/`start()`) and presets: none (set point), away
  (holiday), schedule (the CLU's AutoMode) and boost (HeatUp; expose option
  `boost = { delta = 2, minutes = 60 }`, `boost = false` drops it). Discovery announces
  `mode_command_topic` and the preset topics only for a writable thermostat that has the methods;
  a read-only one refuses them. A mode or preset command the broker kept (retained) runs nothing,
  as every other command. The Matter bridge switches such a thermostat off and on too; vclu's own
  Apple Home bridge still only shows the mode.

### Lua runtime

- **Contract change: `RemoteThermostat` has `start()`, `stop()`, `setMode(0|1|2)` and
  `heatUp(°C, minutes)`** - they send the Thermostat's Start/Stop, HolidayModeStart/Stop,
  AutoModeStart/Stop and HeatUp (alike in v1 and v2; checked on a CLU with firmware 05.17.06). The commands of
  one CLU's thermostats go 100 ms apart (`RemoteThermostat.SEND_SPACING_MS`), also when a scene switches all of them, and leaving a heat-up sends HeatUp(0 °C, 1 min)
  first, as the CLU has no stop for it. A thermostat
  declares the modes `setMode` takes in `MODES` (`VirtualThermostat.MODES = {0, 1}`).

### Dashboards

- **Contract change: a Grenton thermostat's tile switches its mode** - manual, holiday, schedule and
  off, where it only showed the mode; a dashboard that should keep it shown only passes
  `modes = false`.
