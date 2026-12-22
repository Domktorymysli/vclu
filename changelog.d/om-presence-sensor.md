### Grenton

- **Presence sensors of a Z-Wave CLU are imported** - Object Manager's `PresenceSensor` objects (`PRE…`) are registered, read only, and shown as occupancy in Home Assistant and Apple Home. Their value is PresenceDetected; the timeout stays set in Object Manager. Import the project again, then add them to Grenton → Sync. Not checked on a real CLU yet.
- **The import names the CLU objects it leaves out** - Timers, calendars, statistics and others vCLU does not support were dropped silently; the import now lists them in a warning.
