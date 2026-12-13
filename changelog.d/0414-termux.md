### Installation

- **vclu on an Android phone in Termux** - the `linux-arm64` archive installs with `./install.sh` in Termux as a `termux-services` service, starts with the phone through Termux:Boot and updates from the panel with the same roll back as on systemd. Where `/etc/resolv.conf` is missing (Android) names are resolved by Termux's servers or 1.1.1.1 and 8.8.8.8, and TLS uses Android's CA certificates; before this vclu on Android could not reach anything by name ([#414](https://github.com/Domktorymysli/vclu/issues/414)).
