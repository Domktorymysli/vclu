# Z-Wave devices of a CLU Z-Wave

A CLU Z-Wave has its own inputs and outputs (TF-Bus classes, as on any CLU) and the Z-Wave
devices paired with it. Each device is a module whose type id has 12 hex digits (manufacturer
and product); its objects have Z-Wave classes. The numbers below come from Object Manager's
object definitions (the `module_*` files of its `device-interfaces` folder) and were checked
against them only, not on hardware.

| Class | Device | vclu object | Numbers that matter |
|---|---|---|---|
| 52 | relay | `RemoteSwitch`, a switch | as a DOUT: set 0 value, execute 0 switch, 1 on, 2 off |
| 53 | input | `RemoteSensor`, a binary sensor | as a DIN: feature 0, the same events |
| 25 | binary sensor | `RemoteSensor`, a binary sensor | feature 0 (0/1), read only |
| 60 | dimmer | `RemoteZWaveDimmer`, a light | execute 0 switch, 1 on, 2 off, 3 hold; feature 0 value, 2 MaxValue |
| 71 | LED | `RemoteLedChannel`, a light | as an LED RGBW channel: execute 0 set value (0..255), 1 on, 2 off, 3 switch, 4 hold |
| 59 | older roller | `RemoteCover` without a position | execute 0 up, 1 down, 3 stop; feature 0 |
| 69 | roller v2 | `RemoteZWaveCover`, a cover | feature 2 state, 4 position, 6 slats; execute 7 set position, 9 set slats |

Where they differ from TF-Bus:

- The roller v2 reads its position at feature 4, not 7, and moves to one by execute 7 with
  the position only (TF-Bus: execute 10 with the position and the slats).
- The dimmer numbers its methods from 0 (switch) where a TF-Bus dimmer has hold at 0. Its
  value is 0..1 on some devices and 0..100 on others, by device and firmware, which the
  project does not say: vclu reads MaxValue (1 or 100 by default) first and keeps the value on
  0..1 like every light. Until MaxValue has come, `setValue` refuses; on, off and toggle work.
  `setValue` takes no ramp, as not every dimmer has a ramp feature.
- The LED's value is 0..255 and read only; it switches by execute 3, not 0.
- The older roller's features differ between devices (its state is feature 0 on some, 2 on
  others), so vclu reads feature 0, which all have, as it does for a TF-Bus roller without a
  position. Up, down and stop are the same everywhere.

Not mapped: battery (55), analog sensor (58), wake-up (54), tamper (56), configuration (64),
unknown device (61) and the rest. They are in om.lua and the agent's notes under their IDs,
without a type, and the import names their classes in one warning. A TF-Bus class number on
a Z-Wave device (a door sensor's wake-up object is class 24) is not read as the TF-Bus object.

Example path: `CLU212345678.ZWA0001`.
