# #414: vclu on an Android phone in Termux

- **Type:** feature
- **Area:** build
- **Size:** L
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** an arm64 Android phone (Android 10+) with Termux from F-Droid or GitHub

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
vclu installs and runs on an Android phone in Termux from the release archive, resolves names,
starts with the phone and updates from the panel. Using the phone's own hardware from plugins is
#426.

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
  charger mostly needs a charge limit (#426), not a power mode in vclu.
- **The phone as a device** (battery, SMS, speech for plugins) is #426, on top of this ticket.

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

## Open points for the implementer
- Is a separate `android/arm64` build needed at all (part 1 decides)?
- Does mDNS work? If not, HomeKit on the phone is documented as unsupported, not worked around.

## Files
- `cmd/vclu/main.go` or a small `pkg/netutil` (resolver fallback)
- `deploy/install.sh`, `deploy/update.sh`, `deploy/vclu-updater.sh`
- `.goreleaser.yml` (only if part 1 needs it)
- `README.md`, `README.en.md`

## Acceptance criteria
- [ ] On an arm64 phone in Termux the release archive installs with `install.sh`, the panel opens
      from another device on the LAN, and a plugin installs from the store (DNS works).
- [ ] A unit test for the resolver choice: system file, Termux file, fixed fallback.
- [ ] After a phone reboot vclu runs again without opening Termux (Termux:Boot).
- [ ] An update from the panel works on Termux, and a broken release is rolled back like on
      systemd.
- [ ] Idle CPU and battery drain per hour on battery (no charger) measured with a typical config
      and written in the ticket; a power mode is a separate ticket only if the number is bad.
- [ ] Known limits (no TFTP 69 / no OM upload, mDNS result, wake lock and battery settings)
      written in the README section.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/414-termux.md`.

## Contract impact
Install and update scripts (a new platform path next to systemd). No change to existing Lua or
HTTP contracts. No decision record needed unless the android build target is added to releases.
