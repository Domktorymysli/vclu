# #414: vclu on an Android phone in Termux

- **Type:** feature
- **Area:** build, lua-runtime
- **Size:** L
- **Epic:** —
- **Blocked by:** #190 (part 3 only)
- **Skill:** —
- **Needs hardware:** an arm64 Android phone (Android 10+) with Termux and Termux:API from F-Droid; a phone with an IR blaster for the IR item

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
vclu installs and runs on an Android phone in Termux from the release archive, starts with the
phone, updates from the panel, and modules can use the phone itself: battery, SMS,
notifications, speech, camera, torch, IR blaster.

## Context
- **It already builds.** vclu is pure Go (`CGO_ENABLED=0` in `.goreleaser.yml`). `GOOS=android
  GOARCH=arm64` builds without changes (31 MB). Termux runs plain `linux/arm64` binaries too, so
  the existing `vclu-linux-arm64` archive probably works as is. Check this first: a separate
  `android` build is only worth adding if the linux one fails in a way the android one does not.
  `android/arm` (32-bit phones) needs cgo and the NDK; try `linux/armv7` there instead.
- **DNS.** Android has no `/etc/resolv.conf`. Go's pure resolver then falls back to
  `127.0.0.1:53` and every name lookup fails: plugin store, cloud, Telegram, HTTP to any name.
  Termux keeps its own at `$PREFIX/etc/resolv.conf`. Confirmed on a phone, see below.
- **No systemd.** `deploy/install.sh`, `update.sh` and `vclu-updater.sh` call `systemctl` (stop,
  start, `NRestarts` to tell a crashed start from a good one). Termux has `termux-services`
  (runit: `sv up/down`, `$PREFIX/var/service/<name>`) and Termux:Boot (`~/.termux/boot/`).
- **Android kills background work.** Termux must hold a wake lock (`termux-wake-lock`) and be
  exempt from battery optimisation; some vendors need more (autostart, locked in recents).
  This is documentation, not code, but the install must take the wake lock itself.
- **Ports below 1024 cannot be bound without root.** TFTP on 69 does not start, so Object Manager
  cannot send a project to a vclu on the phone. The panel and every port vclu uses by default
  are above 1024. Also check UDP 1234 to and from CLUs on Wi-Fi.
- **Unknowns to measure, not to fix blindly:** mDNS (HomeKit pairing, `brutella/dnssd`) may not
  receive multicast without Android's `MulticastLock`, which Termux does not take; GPIO
  (`pkg/gpio`) must stay off and quiet; whether the panel's update flow survives Android killing
  the process mid-update.
- **Power.** A server holds a wake lock, so the CPU never sleeps; what costs battery is how often
  vclu wakes it. Idle vclu still polls: MQTT every 100 ms, async HTTP every 50 ms while a request
  is open (both go away with #190), plus whatever timers modules set. A phone that lives on a
  charger mostly needs the charge limit from part 3, not a power mode in vclu.
- **The phone as a device.** Termux:API gives shell commands for the phone's hardware:
  `termux-battery-status`, `termux-sms-send`, `termux-sms-list`, `termux-notification`,
  `termux-tts-speak`, `termux-camera-photo`, `termux-torch`, `termux-vibrate`, `termux-location`,
  `termux-sensor`, `termux-infrared-transmit`, `termux-wifi-connectioninfo`. They are external
  processes, so a module may only call them through `shell()` from #190, never `os.execute` on
  the run loop (a camera photo takes seconds).

## Checked on a phone (2026-12-13)
Android 13, arm64, the v1.15.0 `vclu-linux-arm64` archive started from `adb shell` (not Termux yet):
- The binary runs, the panel answers from another machine on the LAN (`:8080`), the runtime loads.
- DNS fails as expected, in a `linux/arm64` and an `android/arm64` build alike:
  `lookup github.com on [::1]:53: ... connection refused`. So the android target does not help;
  the release archive stays `linux/arm64` and the fix is the resolver fallback.

## Proposal
**Part 1: it runs.**
- Install the release archive in Termux, start it, write down what fails. Add the `android/arm64`
  target to `.goreleaser.yml` only if part 1 shows the linux build is not enough.
- DNS: when `/etc/resolv.conf` is missing, read `$PREFIX/etc/resolv.conf`; when that is missing
  too, use a fixed fallback (proposal 1.1.1.1 and 8.8.8.8) and log once which one is used. In
  one place at startup (`net.DefaultResolver`), not per call.
- `runtime:platform` (or an existing info endpoint) reports `termux` so the panel and support can
  tell it apart.

**Part 2: install, start with the phone, update.**
- `deploy/install.sh` recognises Termux (`$TERMUX_VERSION` or `$PREFIX` under
  `/data/data/com.termux`): default paths under `$PREFIX/opt/vclu`, no `systemctl`, a runit
  service in `$PREFIX/var/service/vclu` (`run` script with the wake lock, `log/run` to a file), a
  Termux:Boot script that starts `runsvdir` and takes the wake lock.
- `update.sh` and `vclu-updater.sh` stop, start and detect a crash loop through `sv` on Termux,
  with the same outcome as on systemd: a failed start restores the backup.
- A short install section for Termux in `README.md` (packages, F-Droid not Play Store, battery
  settings); the full tutorial goes to docs.vclu.pl separately.

**Part 3: the phone as a device (after #190).**
- A library shipped with the runtime (`lib/phone`, see `dev/decisions/0002-runtime-libraries.md`),
  not the core: it wraps the Termux:API commands on top of `shell()` with callbacks, parses
  their JSON, and fails with a clear error when Termux:API is not installed.
- Minimum set: battery (level, charging, temperature), SMS send and list, notification, speech,
  torch, vibrate, camera photo to a media file (`pkg/media`), IR transmit (pattern in µs).
  Location and sensors only if cheap.
- Battery as a registry object refreshed every minute, so automations and dashboards can use it
  like any other value. A module example: keep a phone on a charger between 40 and 80 % by
  switching a Tasmota or Shelly plug, since Android cannot stop charging without root.
- In the MCP sandbox every call is a blocked `shell()`, as #190 defines; tests deliver canned
  Termux:API output.

## Open points for the implementer
- Is a separate `android/arm64` build needed at all (part 1 decides)?
- Does mDNS work? If not, HomeKit on the phone is documented as unsupported, not worked around.
- Name and shape of the library API: follow the chained style of existing objects, no option
  tables (`pkg/lua/AGENTS.md`).

## Files
- `cmd/vclu/main.go` or a small `pkg/netutil` (resolver fallback)
- `deploy/install.sh`, `deploy/update.sh`, `deploy/vclu-updater.sh`
- `.goreleaser.yml` (only if part 1 needs it)
- `pkg/lua/runtime/lib/phone.lua` and its tests (part 3)
- `README.md`, `README.en.md`

## Acceptance criteria
- [ ] On an arm64 phone in Termux the release archive installs with `install.sh`, the panel opens
      from another device on the LAN, and a plugin installs from the store (DNS works).
- [ ] A unit test for the resolver choice: system file, Termux file, fixed fallback.
- [ ] After a phone reboot vclu runs again without opening Termux (Termux:Boot).
- [ ] An update from the panel works on Termux, and a broken release is rolled back like on
      systemd.
- [ ] Part 3: a module sends an SMS, reads the battery and sends an IR code through `lib/phone`
      without blocking the run loop; tests cover parsing and the missing Termux:API error.
- [ ] Idle CPU and battery drain per hour on battery (no charger) measured with a typical config
      and written in the ticket; a power mode is a separate ticket only if the number is bad.
- [ ] Known limits (no TFTP 69 / no OM upload, mDNS result, wake lock and battery settings)
      written in the README section.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/414-termux.md`.

## Contract impact
Install and update scripts (a new platform path next to systemd); a new runtime library
(`lib/phone`), not core. No change to existing Lua or HTTP contracts. No decision record needed
unless the android build target is added to releases.
