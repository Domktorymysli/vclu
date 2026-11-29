### Integrations

- **Expose types for meters** - `expose(obj, "power" | "energy" | "voltage" | "current", {...})` announces a read-only sensor with `device_class`, `unit_of_measurement` (W, kWh, V, A by default; kW, Wh, MWh, mV, kV, mA from `unit` or the object) and `state_class` (`total_increasing` for energy), so meters reach the Energy dashboard and long-term statistics without classes written by hand. The value is not converted; HomeKit leaves them out, as it does `number`, which is unchanged ([#312](https://github.com/Domktorymysli/vclu/issues/312)).
