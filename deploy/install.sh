#!/bin/bash
set -e

# Virtual CLU - Installation Script
# Run from extracted release archive or repo deploy-tmp/ directory.
# All paths resolved relative to this script's location.

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"

# Termux on Android (#414): termux-services (runit) instead of systemd, no root, under $PREFIX
TERMUX=0
[ -n "${TERMUX_VERSION:-}" ] && TERMUX=1
if [ "$TERMUX" = 1 ]; then
  INSTALL_DIR="${1:-$PREFIX/opt/vclu}"
  DATA_DIR="${2:-$PREFIX/opt/vclu/data}"
else
  INSTALL_DIR="${1:-/opt/vclu}"
  DATA_DIR="${2:-/opt/vclu/data}"
fi
WEB_PORT="${3:-8080}"
SV="${PREFIX:-}/var/service"

echo "Installing Virtual CLU"
echo "======================"
echo ""
echo "Install directory: $INSTALL_DIR"
echo "Data directory:    $DATA_DIR"
echo "Web port:          $WEB_PORT"
echo ""

# Stop existing service if running
if [ "$TERMUX" = 1 ]; then
  if [ -d "$SV/vclu" ] && command -v sv >/dev/null 2>&1; then
    echo "Stopping existing vclu service..."
    sv -w 60 force-stop "$SV/vclu" || true
  fi
elif systemctl is-active --quiet vclu 2>/dev/null; then
  echo "Stopping existing vclu service..."
  systemctl stop vclu
fi

# Create directories
mkdir -p "$INSTALL_DIR"
mkdir -p "$DATA_DIR"

# Binary
echo "Installing binary..."
cp "$SCRIPT_DIR/vclu" "$INSTALL_DIR/vclu"
chmod +x "$INSTALL_DIR/vclu"

# Web files
if [ -d "$SCRIPT_DIR/web" ]; then
  echo "Installing web files..."
  rm -rf "$INSTALL_DIR/web"
  cp -r "$SCRIPT_DIR/web" "$INSTALL_DIR/"
fi

# Lua runtime
if [ -d "$SCRIPT_DIR/runtime" ]; then
  echo "Installing Lua runtime..."
  rm -rf "$INSTALL_DIR/runtime"
  cp -r "$SCRIPT_DIR/runtime" "$INSTALL_DIR/"
fi

# update.sh and the panel's updater, run from here (not fetched from main). Renamed into place:
# an update from the panel runs both while this replaces them.
for f in update.sh vclu-updater.sh; do
  if [ -f "$SCRIPT_DIR/$f" ]; then
    cp "$SCRIPT_DIR/$f" "$INSTALL_DIR/.$f.new"
    chmod 755 "$INSTALL_DIR/.$f.new"
    mv -f "$INSTALL_DIR/.$f.new" "$INSTALL_DIR/$f"
  fi
done

# AI docs (always overwrite — not user data)
if [ -d "$SCRIPT_DIR/docs/ai" ]; then
  echo "Installing AI documentation..."
  mkdir -p "$DATA_DIR/clu/docs/ai"
  cp "$SCRIPT_DIR/docs/ai/"*.md "$DATA_DIR/clu/docs/ai/"
fi

if [ "$TERMUX" = 1 ]; then
  echo "Installing termux-services services..."
  render() {
    sed "s|@PREFIX@|$PREFIX|g; s|@INSTALL_DIR@|$INSTALL_DIR|g; s|@DATA_DIR@|$DATA_DIR|g; s|@WEB_PORT@|$WEB_PORT|g" \
      "$SCRIPT_DIR/termux/$1" > "$2"
    chmod 755 "$2"
  }
  mkdir -p "$SV/vclu/log" "$SV/vclu-update" "$HOME/.termux/boot"
  render vclu.run "$SV/vclu/run"
  render log.run "$SV/vclu/log/run"
  render vclu-update.run "$SV/vclu-update/run"
  render boot.sh "$HOME/.termux/boot/vclu"
  rm -f "$SV/vclu/down" "$SV/vclu-update/down"
  if [ -x "$INSTALL_DIR/vclu-updater.sh" ] && [ ! -L "$DATA_DIR/update" ]; then
    mkdir -p "$DATA_DIR/update" && chmod 700 "$DATA_DIR/update"
    tmp=$(mktemp "$DATA_DIR/update/.available.XXXXXX") && echo install.sh > "$tmp" && mv -f "$tmp" "$DATA_DIR/update/available"
  fi
  echo ""
  if ! command -v sv >/dev/null 2>&1 || ! sv up "$SV/vclu" "$SV/vclu-update" 2>/dev/null; then
    echo "Virtual CLU installed. Start the services: pkg install termux-services, then close and"
    echo "open Termux (or run: . $PREFIX/etc/profile.d/start-services.sh)."
    exit 0
  fi
  sleep 2
  LOCAL_IP=$(ip -4 route get 1 2>/dev/null | awk '{print $7; exit}')
  echo "Virtual CLU installed and running!"
  echo ""
  echo "  Web UI:   http://${LOCAL_IP:-<phone address>}:${WEB_PORT}"
  echo ""
  echo "  Status:   sv status vclu"
  echo "  Logs:     tail -f $PREFIX/var/log/sv/vclu/current"
  echo "  Restart:  sv restart vclu"
  echo "  Stop:     sv down vclu"
  echo ""
  echo "  It starts with the phone through Termux:Boot (open the app once). In the battery"
  echo "  settings let Termux run without restrictions."
  exit 0
fi

# Without systemd (container, WSL): installed, start by hand
if ! command -v systemctl >/dev/null 2>&1 || [ ! -d /run/systemd/system ]; then
  echo ""
  echo "Virtual CLU installed. systemd not found, start it by hand:"
  echo ""
  echo "  cd $DATA_DIR && $INSTALL_DIR/vclu --auto --data-dir . --web-port $WEB_PORT"
  exit 0
fi

# Systemd service
echo "Installing systemd service..."
sed "s|@INSTALL_DIR@|$INSTALL_DIR|g; s|@DATA_DIR@|$DATA_DIR|g; s|@WEB_PORT@|$WEB_PORT|g" \
  "$SCRIPT_DIR/vclu.service" > /etc/systemd/system/vclu.service
chmod 644 /etc/systemd/system/vclu.service

# Updating from the panel (#199): vclu only writes a request, these units do the update
UPDATER=0
if [ -f "$SCRIPT_DIR/vclu-update.path" ] && [ -f "$SCRIPT_DIR/vclu-update.service" ] && [ -x "$INSTALL_DIR/vclu-updater.sh" ]; then
  for u in vclu-update.path vclu-update.service; do
    sed "s|@INSTALL_DIR@|$INSTALL_DIR|g; s|@DATA_DIR@|$DATA_DIR|g" "$SCRIPT_DIR/$u" > "/etc/systemd/system/$u"
    chmod 644 "/etc/systemd/system/$u"
  done
  UPDATER=1
fi

systemctl daemon-reload
systemctl enable vclu
if [ "$UPDATER" = 1 ] && systemctl enable --now vclu-update.path; then
  # Tells the panel the updater is there; written beside and renamed, so a link there is replaced
  if [ ! -L "$DATA_DIR/update" ]; then
    mkdir -p "$DATA_DIR/update" && chmod 700 "$DATA_DIR/update"
    tmp=$(mktemp "$DATA_DIR/update/.available.XXXXXX") && echo install.sh > "$tmp" && mv -f "$tmp" "$DATA_DIR/update/available"
  fi
fi
systemctl start vclu

sleep 2

if systemctl is-active --quiet vclu; then
  LOCAL_IP=$(ip -4 route get 1 2>/dev/null | awk '{print $7; exit}')
  [ -n "$LOCAL_IP" ] || LOCAL_IP=$(hostname -I 2>/dev/null | awk '{print $1}')
  [ -n "$LOCAL_IP" ] || LOCAL_IP=localhost
  echo ""
  echo "Virtual CLU installed and running!"
  echo ""
  echo "  Web UI:   http://${LOCAL_IP}:${WEB_PORT}"
  echo ""
  echo "  Status:   sudo systemctl status vclu"
  echo "  Logs:     sudo journalctl -u vclu -f"
  echo "  Restart:  sudo systemctl restart vclu"
  echo "  Stop:     sudo systemctl stop vclu"
else
  echo ""
  echo "Service installed but not running. Check logs:"
  echo "  sudo journalctl -u vclu -n 50"
  exit 1
fi
