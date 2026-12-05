### Install

- **`update.sh` finds the latest version when GitHub's API says no** - the API allows 60 requests an hour per address, often shared behind a provider's NAT. The scripts now fall back to the release page's redirect, and when both fail they say how to give the version.
