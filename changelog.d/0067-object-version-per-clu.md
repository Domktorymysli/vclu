### Grenton

- **A read never asks a CLU for a feature its firmware does not have** - such a read can reset
  the CLU (feature 27 on a 4.08 CLU did, on every read). A dashboard's `Wire.feature("CLU…", n)`
  checks `n` against the CLU's firmware (from om.lua, or `get(17)` asked first) and is refused
  past the last feature of that firmware (one `get(17)` per CLU at a time, a silent CLU asked
  again after 60 s); `get(14)` on a v1 thermostat (no CurrentTemp) is
  refused too, from code and from a dashboard ([#67](https://github.com/Domktorymysli/vclu/issues/67)).
