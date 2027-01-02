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
| 62 | RGBW controller (Fibaro) | `RemoteZWaveRGBW`, a colour light with white | features 0 red, 1 green, 2 blue, 3 white (0..255), 8 ramp time, all by set; no execute at all |
| 70 | colour of Grenton's LED v2 | `RemoteZWaveRGB`, a colour light | execute 0 value, 1 hue, 2 saturation, 3 RGB, 4 on, 5 off, 6 switch; feature 3 RGB |
| 59 | older roller | `RemoteZWaveRoller`, a cover | execute 0 up, 1 down, 3 stop; feature 2 state (0 on one device, below); position 4 and execute 7 on two devices |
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
- The Fibaro RGBW (010f09001000) has no on, off or brightness: vclu makes them of the four
  channels, sent in one message. Its value is the brightest of red, green and blue, or the
  white when they are out, so white alone is on. `setBrightness` dims the colour and leaves
  the white, or dims the white when it is alone; off puts all four out and on brings them
  back (full white the first time), also when the CLU reported them going out one by one. A time and `dim` are refused; a ramp stays for later changes.
- Grenton's LED v2 (040100020001) has the functions of a TF-Bus LED RGB under other numbers.
  It has no hold (execute 7 clears the overcurrent protection) and no white in the colour
  object: the module's channels are class 71 objects.
- The older roller's state is feature 2 on every device (0 and 1 are its relays) except
  Grenton's own roller (type id 314228000000) on firmware API 0, where it is feature 0. vclu
  reads that API from the comment after the module's line in om.lua; when it is not there,
  that roller reads feature 0, which both of its firmwares have. Only the Fakro ZWMR24
  (008500070006) and the Aeotec Nano Shutter (03710003008d) have a position: feature 4, set
  by execute 7 with the position only. On the others `setPosition` refuses, and `setTilt` on
  all: none has slats. Up, down and stop are the same everywhere.

- Up and Down take a time only on rollers without a position; on those with one (the roller
  v2, the Fakro ZWMR24, the Aeotec Nano Shutter of Aeotec Ltd) `open(time)` and `close(time)`
  refuse, while `open()` and `close()` move to 100 and 0. The TKB Home TZ35D dimmer
  (011800030004) has no ramp: a ramp to its methods is refused.
- A roller or dimmer refuses to read a feature its definition lacks, before anything is sent
  (the roller v2 has no feature 0). The OM import writes a Z-Wave device's firmware after its
  module line, as OM does, so Grenton's roller is told apart also when imported from a project.

Not mapped: battery (55), analog sensor (58), wake-up (54), tamper (56), configuration (64),
unknown device (61) and the rest. They are in om.lua and the agent's notes under their IDs,
without a type, and the import names their classes in one warning (not 64, which nearly every
device has). A TF-Bus class number on
a Z-Wave device (a door sensor's wake-up object is class 24) is not read as the TF-Bus object.

Example path: `CLU212345678.ZWA0001`.
