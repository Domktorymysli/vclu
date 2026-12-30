### Installation

- **`update.sh --repo owner/name`** - updates from another GitHub repository's releases, such as a
  fork with its own builds: `curl -sSL https://raw.githubusercontent.com/<owner>/vclu/main/deploy/update.sh | sudo bash -s -- --repo <owner>/vclu --version vX.Y.Z`.
  It takes only `owner/name`; the default stays Domktorymysli/vclu.
