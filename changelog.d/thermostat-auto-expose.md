### Home Assistant

- **Grenton thermostats without `expose()`** - a switch on the Grenton page, "Expose CLU thermostats"
  (`grenton.exposeThermostats` in `.vclu.json`, off by default), makes every thermostat of the imported
  CLUs a climate in Home Assistant, Apple Home and Matter with its Object Manager name, controllable.
  To keep one shown only, set it read-only in the panel's access; to keep it out, hide it there. A module's
  own `expose()` keeps its options, and is the place for another name or area.
