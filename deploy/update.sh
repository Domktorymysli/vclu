#!/bin/bash
set -e

# Virtual CLU - Updater
# Updates an installation made by install.sh (systemd) to the latest release, keeping its
# directories and web port. Data (config, Lua, history) is not touched; the bundled AI docs
# in <data>/clu/docs/ai are replaced, as by install.sh.
#
# Usage: curl -sSL https://raw.githubusercontent.com/Domktorymysli/vclu/main/deploy/update.sh | sudo bash
#    or: ... | sudo bash -s -- --version v1.3.0
#    or: ... | sudo bash -s -- --repo owner/vclu --version v1.3.0-fix.1   (a fork's GitHub releases)

main() {
REPO="Domktorymysli/vclu"
SERVICE_FILE="${VCLU_TEST_ROOT:-}/etc/systemd/system/vclu.service" # the root: tests only
VERSION=""
FORCE=0
YES=0
TTY="${VCLU_TEST_ROOT:-/dev}/tty"

while [[ $# -gt 0 ]]; do
  case $1 in
    --version)
      if [ -z "${2:-}" ]; then echo "Error: --version needs a value, e.g. --version v1.3.0"; exit 1; fi
      VERSION="v${2#v}"
      # it goes into the download URLs: a path here would lead to another repository
      if ! [[ "$VERSION" =~ ^v[0-9][0-9A-Za-z.-]*$ ]]; then
        echo "Error: --version needs a version, e.g. --version v1.3.0"; exit 1
      fi
      shift 2 ;;
    --repo)
      # GitHub owner/name only: it goes into the download URLs
      if ! [[ "${2:-}" =~ ^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$ ]] || [[ "${2:-}" == */.* ]]; then
        echo "Error: --repo needs a GitHub repository as owner/name, e.g. --repo Domktorymysli/vclu"; exit 1
      fi
      REPO="$2"; shift 2 ;;
    --force) FORCE=1; shift ;;
    --yes) YES=1; shift ;;
    --help)
      echo "Usage: curl -sSL https://raw.githubusercontent.com/${REPO}/main/deploy/update.sh | sudo bash -s -- [OPTIONS]"
      echo ""
      echo "Options:"
      echo "  --version VERSION    Update to a specific version (default: latest)"
      echo "  --repo OWNER/NAME    Take the release from this GitHub repository, such as a fork"
      echo "                       with its own builds (default: ${REPO}); asks first"
      echo "  --yes                Do not ask about another repository (scripts without a terminal)"
      echo "  --force              Reinstall even if this version is installed, and even if"
      echo "                       the service file was edited (install.sh rewrites it)"
      exit 0
      ;;
    *) echo "Unknown option: $1"; exit 1 ;;
  esac
done

if [ "$(id -u)" -ne 0 ]; then
  echo "Error: This script must be run as root (use sudo)"
  exit 1
fi

# Another repository's program runs in the house with every key vclu has, and its checksums.txt
# is its own: the person at the terminal confirms it, stdin being this script (curl | bash)
if [ "$(echo "$REPO" | tr '[:upper:]' '[:lower:]')" != "domktorymysli/vclu" ]; then
  echo "WARNING: github.com/$REPO is not the official vCLU repository."
  echo "Its program will control this house and read its passwords and keys. The checksum only"
  echo "shows that the download is complete, not who built it. Go on only if you trust ${REPO%%/*}."
  if [ "$YES" -eq 0 ]; then
    ANSWER=""
    if { printf 'Install from %s? Type yes: ' "$REPO" >"$TTY" && read -r ANSWER <"$TTY"; } 2>/dev/null; then :; fi
    if [ "$ANSWER" != "yes" ]; then
      echo "Nothing was changed. Without a terminal add --yes."
      exit 1
    fi
  fi
fi

# tar and gzip unpack the release and pack the backup: check before anything changes
for cmd in curl tar gzip sha256sum systemctl; do
  if ! command -v "$cmd" &>/dev/null; then
    echo "Error: $cmd is required but not installed. Nothing was changed."
    if command -v apt-get &>/dev/null; then
      echo "Install it with: sudo apt-get install -y $cmd"
    fi
    exit 1
  fi
done

# The installation as install.sh left it: directories and port from the service file
if [ ! -f "$SERVICE_FILE" ]; then
  echo "Error: $SERVICE_FILE not found. Install first:"
  echo "  curl -sSL https://vclu.pl/install.sh | sudo bash"
  exit 1
fi

EXEC_START=$(grep -m1 '^ExecStart=' "$SERVICE_FILE" | cut -d= -f2-)
BINARY=$(echo "$EXEC_START" | awk '{print $1}')
INSTALL_DIR=$(dirname "$BINARY")
DATA_DIR=$(grep -m1 '^WorkingDirectory=' "$SERVICE_FILE" | cut -d= -f2-)
WEB_PORT=$(echo "$EXEC_START" | sed -n 's/.*--web-port[ =]\([0-9]*\).*/\1/p')

if [ ! -x "$BINARY" ] || [ -z "$DATA_DIR" ] || [ -z "$WEB_PORT" ]; then
  echo "Error: could not read the installation from $SERVICE_FILE"
  echo "  ExecStart: $EXEC_START"
  echo "  WorkingDirectory: $DATA_DIR"
  exit 1
fi

CURRENT=$("$BINARY" -version 2>/dev/null | sed -n 's/.*version \([^ ]*\).*/\1/p')

ARCH=$(uname -m)
case "$ARCH" in
  x86_64|amd64)   SUFFIX="linux-amd64" ;;
  aarch64|arm64)  SUFFIX="linux-arm64" ;;
  armv7l)         SUFFIX="linux-armv7" ;;
  armv6l)         SUFFIX="linux-armv6" ;;
  *)
    echo "Error: Unsupported architecture: $ARCH"
    exit 1
    ;;
esac

if [ -z "$VERSION" ]; then
  echo "Fetching latest version..."
  VERSION=$(curl -sSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | cut -d'"' -f4)
  # the API allows 60 requests an hour per address; the release page redirect has no such limit
  if [ -z "$VERSION" ]; then
    VERSION=$(curl -sSI "https://github.com/${REPO}/releases/latest" | tr -d '\r' | sed -n 's#^[Ll]ocation: .*/releases/tag/\(v[0-9][0-9A-Za-z.-]*\)$#\1#p')
  fi
  if [ -z "$VERSION" ]; then
    echo "Error: Could not determine latest version (GitHub did not answer)."
    echo "Give the version instead: ... | sudo bash -s -- --version vX.Y.Z"
    exit 1
  fi
fi

echo ""
echo "Virtual CLU Updater"
echo "==================="
echo "  Installed: ${CURRENT:-unknown}"
echo "  New:       $VERSION"
[ "$REPO" = "Domktorymysli/vclu" ] || echo "  From:      github.com/$REPO"
echo "  Install:   $INSTALL_DIR"
echo "  Data:      $DATA_DIR"
echo "  Web port:  $WEB_PORT"
echo ""

# A stopped service after the same version means an earlier update failed: install again
if [ "$FORCE" -eq 0 ] && [ -n "$CURRENT" ] && [ "${VERSION#v}" = "${CURRENT#v}" ] \
   && systemctl is-active --quiet vclu; then
  echo "Already up to date."
  exit 0
fi

TARBALL="vclu-${SUFFIX}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${VERSION}/${TARBALL}"
TMP_DIR=$(mktemp -d)
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading $URL ..."
if ! curl -fsSL --proto '=https' --proto-redir '=https' -o "$TMP_DIR/$TARBALL" "$URL"; then
  echo "Error: Download failed. Check version and network."
  exit 1
fi

# The archive must be the one the release lists in checksums.txt
echo "Checking checksum..."
if ! curl -fsSL --proto '=https' --proto-redir '=https' -o "$TMP_DIR/checksums.txt" \
     "https://github.com/${REPO}/releases/download/${VERSION}/checksums.txt"; then
  echo "Error: checksums.txt of $VERSION could not be downloaded. Nothing was changed."
  exit 1
fi
WANT=$(awk -v f="$TARBALL" '$2 == f || $2 == "*" f {print $1; exit}' "$TMP_DIR/checksums.txt")
GOT=$(sha256sum "$TMP_DIR/$TARBALL" | awk '{print $1}')
if [ -z "$WANT" ] || [ "$WANT" != "$GOT" ]; then
  echo "Error: $TARBALL does not match checksums.txt of $VERSION. Nothing was changed."
  exit 1
fi

tar -xzf "$TMP_DIR/$TARBALL" -C "$TMP_DIR"
EXTRACTED=$(find "$TMP_DIR" -maxdepth 1 -type d -name "vclu-*" | head -1)
[ -n "$EXTRACTED" ] || EXTRACTED="$TMP_DIR"
if [ ! -f "$EXTRACTED/install.sh" ] || [ ! -f "$EXTRACTED/vclu" ]; then
  echo "Error: the archive has no install.sh or vclu"
  exit 1
fi

# install.sh writes the service file from its template: an edited one would be lost
TEMPLATE_EXEC="$INSTALL_DIR/vclu --auto --data-dir . --web-port $WEB_PORT"
if [ "$EXEC_START" != "$TEMPLATE_EXEC" ] || [ -d "${SERVICE_FILE}.d" ]; then
  echo "The service was changed after installation:"
  [ "$EXEC_START" != "$TEMPLATE_EXEC" ] && echo "  ExecStart: $EXEC_START"
  [ -d "${SERVICE_FILE}.d" ] && echo "  drop-ins in ${SERVICE_FILE}.d (their settings are not read here)"
  if [ "$FORCE" -eq 0 ]; then
    echo "install.sh writes ExecStart back to: $TEMPLATE_EXEC"
    echo "Put your changes in a drop-in (sudo systemctl edit vclu), which install.sh leaves alone,"
    echo "or run again with --force to update anyway (a copy of the service file is kept)."
    exit 1
  fi
fi

# One archive, readable by root only (configuration holds passwords and keys):
#   vclu, web/, runtime/, vclu.service  what install.sh replaces
#   <data dir name>/                    configuration, Lua, plugins, KV, HomeKit pairing;
#                                       without history, metrics and vCLU's own backups (large)
#                                       and update/, which the panel's updater writes meanwhile
BACKUP="$INSTALL_DIR/backup-${CURRENT:-unknown}-$(date +%Y%m%d-%H%M%S).tar.gz"
DATA_PARENT=$(dirname "$DATA_DIR")
DATA_NAME=$(basename "$DATA_DIR")
EXCLUDES=("--exclude=$DATA_NAME/backup-*")
for d in "$DATA_DIR"/clu/history "$DATA_DIR"/clu/metrics "$DATA_DIR"/clu/backups* \
         "$DATA_DIR"/clu/workspace/backups "$DATA_DIR"/backup "$DATA_DIR"/update; do
  if [ -e "$d" ]; then EXCLUDES+=("--exclude=$DATA_NAME/${d#"$DATA_DIR"/}"); fi
done
INSTALL_ITEMS=(vclu)
for d in web runtime; do
  if [ -d "$INSTALL_DIR/$d" ]; then INSTALL_ITEMS+=("$d"); fi
done

# Stopped, so tar reads files that do not change under it (install.sh stops it anyway)
systemctl stop vclu
echo "Backing up to $BACKUP ..."
if ! (umask 077 && tar -czf "$BACKUP" "${EXCLUDES[@]}" \
      -C "$INSTALL_DIR" "${INSTALL_ITEMS[@]}" \
      -C "$(dirname "$SERVICE_FILE")" "$(basename "$SERVICE_FILE")" \
      -C "$DATA_PARENT" "$DATA_NAME"); then
  rm -f "$BACKUP"
  systemctl start vclu
  echo "Error: backup failed (disk full?). Nothing was changed; vCLU was started again."
  exit 1
fi
echo "Backup: $(du -h "$BACKUP" | cut -f1)"

if ! bash "$EXTRACTED/install.sh" "$INSTALL_DIR" "$DATA_DIR" "$WEB_PORT"; then
  echo ""
  echo "Update failed. The previous version is in $BACKUP; to restore it:"
  echo "  sudo systemctl stop vclu"
  echo "  cd '$INSTALL_DIR' && sudo rm -rf web runtime"
  echo "  sudo tar -xzf '$BACKUP' -C '$INSTALL_DIR' ${INSTALL_ITEMS[*]}"
  echo "  sudo tar -xzf '$BACKUP' -C '$(dirname "$SERVICE_FILE")' $(basename "$SERVICE_FILE") && sudo systemctl daemon-reload"
  echo "  sudo systemctl start vclu"
  echo "Configuration is in the same archive under $DATA_NAME/ (install.sh does not change it)."
  exit 1
fi

# Keep the three newest backups; only after a good update, so retries never prune the last good one
ls -1t "$INSTALL_DIR"/backup-*.tar.gz 2>/dev/null | tail -n +4 | while read -r old; do
  rm -f "$old"
done

echo ""
echo "Updated ${CURRENT:-unknown} -> $VERSION. What changed:"
echo "  https://github.com/${REPO}/releases/tag/${VERSION}"
}

# Wrapped in main so a script cut off while downloading does not run half
main "$@"
