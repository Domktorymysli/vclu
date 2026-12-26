### Lua runtime

- **A thermostat no longer takes a stable temperature for a lost sensor** - `VirtualThermostat` with a Grenton source switched the output off ("no reading from its source for 900 s") when the temperature did not change for 15 minutes, as a CLU reports a value only when it changes. Every report of the CLU now counts, the same value in its subscription renewals too; a CLU offline or a subscription lost for `staleAfter` still switches the output off ([#490](https://github.com/Domktorymysli/vclu/issues/490)).
