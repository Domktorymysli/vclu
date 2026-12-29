### Home Assistant

- **Contract change: Grenton thermostats are exposed without `expose()`** - `exposeRegistry()`
  (run after the modules at every start) makes each registry thermostat a writable climate with its
  Object Manager name, in Home Assistant and Apple Home, as it does switches and covers; it no longer
  needs `expose(th, "climate", ...)`. To keep one shown only, set it read-only in the panel's access
  (or `expose(th, "climate", { readonly = true })`); to keep it out, hide it there. Name and area:
  `ExposedObjects:defaults(path, { name, area })` or the module's own `expose()`.
