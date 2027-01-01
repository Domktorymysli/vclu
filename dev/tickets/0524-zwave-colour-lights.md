# #524: CLU Z-Wave: colour lights (Fibaro RGBW, Grenton LED v2) are imported as lights

- **Type:** feature
- **Area:** grenton
- **Size:** M
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** to verify: a CLU Z-Wave with a Fibaro RGBW Controller, or with Grenton's Z-Wave LED module v2

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
The colour lights behind a CLU Z-Wave (Fibaro RGBW, Grenton LED v2) are imported as colour lights: on/off, brightness and colour in the panel, Home Assistant, HomeKit and Matter, and white on the Fibaro in the panel and Home Assistant.

## Context
#440 / #448 mapped classes 25, 52, 53, 59, 60, 69 and 71. A user on v1.16.1 reports that Grenton's modules import and the Fibaro RGBW does not. Its class, 62, is not mapped: the object stays in om.lua without a type, and the import says so in a warning ("classes vclu does not map yet"). v1.17.0 is the same.

Going through the definitions turned up a second colour class not mapped: 70, the RGB object of Grenton's own Z-Wave LED module v2. Only that module's four single channels (class 71) work today.

### What the definitions say
Source: Object Manager's `device-interfaces` folder (never copy those files into the repo). The Fibaro RGBW files are identical in OM 1.7.0, 1.8.0, 1.13.1 and 1.14.1. Checked against the definitions only, not on hardware.

**Class 62, Fibaro RGBW** (`module_fibaro_rgbw_0`, `_ff`; type id `010f09001000`, the only device with this class). Both firmware APIs have the same light object; `ff` adds a configuration object (class 64).

| Index | Feature | Range | Write |
|---|---|---|---|
| 0, 1, 2, 3 | red, green, blue, white | 0..255 | `set` with the same index |
| 8 | ramp time | 0..15000 ms | `set` 8 |

- No `execute` methods at all: no on, off, switch, hold, brightness, hue or hex colour. vclu has to make them from the four channels.
- Features 4 to 7 do not exist. Reading a feature that does not exist can reset the CLU.
- Events: 0 change, 1 on, 2 off.

**Class 70, Grenton Z-Wave LED v2** (`module_grenton_v2_led_zwave_ff`; type id `040100020001`). The same functions as the TF-Bus LEDRGB (class 9), **with other numbers**:

| | Class 9 | Class 70 |
|---|---|---|
| value, hue, saturation (features and `execute`) | 0, 1, 2 | 0, 1, 2 |
| RGB as hex (feature and `execute`) | 6 | **3** |
| on / off / switch (`execute`) | 9 / 10 / 11 | **4 / 5 / 6** |
| ramp time (feature and `set`) | 7 | **4** |
| red, green, blue (`execute`) | 3, 4, 5 | **8, 9, 10** |
| red, green, blue (features) | 3, 4, 5 | **11, 12, 13** |
| hold (`execute`) | 7 | **none** (7 clears the overcurrent protection) |
| white | 15 / `execute` 12 on RGBW | none; the module's fourth channel is a class 71 object |

So `RemoteRGBLight` must not be used for it as it is: its `on` would send `execute` 9 (set green) and its `dim` would clear the overcurrent protection.

**Not known from the definitions:** the FGRGBW-442 (the newer Fibaro RGBW). No OM version above has a second Fibaro RGBW type id. If OM shows such a device as unknown (class 61), this ticket does not help it.

### Other unmapped classes (for the record, not in this ticket)
51 thermostat heads (Danfoss, Eurotronic, Infibity), 54 and 24 wake-up, 55 battery, 56 tamper, 57 power meter (Fibaro Dimmer 2 and Wall Plug), 58 analog sensor, 63 1-Wire, 64 configuration, 65 Fakro windows and blinds, 66 and 67 infrared, 68 weather station.

## Change
1. **`omparser`**: classes 62 and 70 among the Z-Wave classes, `MQTTType()` light, and the proxy lines. Class 62 has white (`_hasWhite`), class 70 does not.
2. **`RemoteZWaveRGBW`** (62), with the interface of `RemoteRGBLight`, so the panel, Home Assistant, HomeKit and Matter need no change:
   - subscribes to features 0 to 3; the value is taken once a whole report is in, so a change from red to green is no moment of off;
   - value = the brightest of red, green, blue / 255. With no colour lit the value is white / 255, so a light with only white on is not shown as off;
   - `getColor` keeps the colour with its brightest channel at 255; white is kept aside;
   - `setValue` scales the colour (white when no colour is lit); `switchOff` sets all four to 0 and keeps what was on; `switchOn` restores it, or full white when nothing is known yet; `toggle` is one of the two;
   - `setColor(0, 0, 0)` puts the colour out: Home Assistant sends it with white alone;
   - the channels go in **one** message to the CLU, as `CLU_REMOTE:_flushBound` does: a CLU drops bursts. Channels are sent also when vclu thinks they have that value: a lost report must not make off do nothing;
   - the inherited `set(0, v)` writes red, not the brightness: it must not store `v` as the value;
   - a ramp is written to feature 8 first and stays, as on a dimmer; a time (`switchOn(time)`) and `dim` are refused with a clear error.
3. **`RemoteZWaveRGB`** (70): `RemoteRGBLight` with its own method and feature numbers. The numbers written into `RemoteRGBLight` (RGB is `execute` 6) become per-class; class 9 sends the same as before. `dim` is refused.
4. Both refuse to read a feature their class lacks (`_lacksFeature`).
5. **`omproject`**: class 64, a device's settings, is no longer in the "does not map yet" warning. A user's import showed 20 of them next to one RGBW; they stay in om.lua and the agent's notes.

## Files
- `pkg/omparser/zwave.go`, `types.go`, `generator.go`
- `pkg/lua/runtime/objects/RemoteZWave.lua`, `RemoteRGBLight.lua`
- `pkg/lua/runtime/grenton/protocol/RemoteSubscription.lua`
- `docs/ai/zwave.md`

## Acceptance criteria
- [ ] A made-up CLU Z-Wave with both devices imports with a colour light for each and no warning about 62 or 70. A TF-Bus object is never read as 62 or 70.
- [ ] Contract tests of the exact message sent for on, off, toggle, brightness, colour and white, per class; class 9 unchanged.
- [ ] Class 62: reports of the four channels in any order give the same value and colour; white alone reads as on; off then on restores colour and white.
- [ ] Reading features 4 to 7 of class 62 is refused before anything is sent.
- [ ] Home Assistant discovery: `rgbw` for 62, `rgb` for 70.
- [ ] `docs/ai/zwave.md` lists both and says they were not checked on hardware.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/<ticket>-<slug>.md`: import the OM project again and add the lights in Grenton → Sync.

## To check on hardware
- Does the device report its channels after a change from vclu and from a wall switch?
- Does the colour change at once, or visibly channel by channel?
- Does the ramp work, and does white mix with the colour?

## Contract impact
None: new object classes with the existing light interface.
