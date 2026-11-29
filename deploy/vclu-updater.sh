#!/bin/bash
# vclu updater: run as root by vclu-update.service when the panel writes
# <data dir>/update/request. The request holds only a version ({"version":"vX.Y.Z"}, optionally
# "downgrade":true); where to download it from and how to check it is known only here: the
# GitHub release of that version, verified against its checksums.txt.
#   install.sh setup: the installed update.sh --version (backup, download, checksum, install)
#   .deb / APT:       the package from the APT pool, checked against checksums.txt, then apt-get
# The new version must write update/started within 120 s, else the backup is restored and the
# old version started. Progress and the result go to update/status.json.
#
# Usage: vclu-updater.sh <data dir>

set -u

export DEBIAN_FRONTEND=noninteractive
REPO="Domktorymysli/vclu"
ROOT="${VCLU_TEST_ROOT:-}" # tests only: a fake file system
START_TIMEOUT="${VCLU_START_TIMEOUT:-120}"
POLL="${VCLU_POLL:-2}"
SERVICE_FILE="$ROOT/etc/systemd/system/vclu.service"
DPKG_LIST="$ROOT/var/lib/dpkg/info/vclu.list"
DEB_DIR="$ROOT/opt/vclu"

DATA_DIR="${1:-}"
UPDATE_DIR="$DATA_DIR/update"

STATE=queued RESULT="" FROM="" TO="" STARTED_AT="" FINISHED_AT="" ERROR="" LOG=""
BACKUP="" RESTART_AT="" DOWNGRADE=0

now() { date -u +%Y-%m-%dT%H:%M:%SZ; }

# JSON string contents; control characters other than tab and newline are dropped by the caller
esc() {
  local s=$1
  s=${s//'\'/'\\'}
  s=${s//'"'/'\"'}
  s=${s//$'\t'/'\t'}
  s=${s//$'\n'/'\n'}
  printf '%s' "$s"
}

clean() { LC_ALL=C tr -d '\000-\010\013-\037'; }

# Written next to the target and renamed over it: a link planted there is replaced, not followed
write_status() {
  local tmp
  tmp=$(mktemp "$UPDATE_DIR/.status.XXXXXX") || return 0
  printf '{"state":"%s","result":"%s","from":"%s","to":"%s","started_at":"%s","finished_at":"%s","error":"%s","log":"%s"}\n' \
    "$STATE" "$RESULT" "$FROM" "$TO" "$STARTED_AT" "$FINISHED_AT" "$(esc "$ERROR")" "$(esc "$LOG")" >"$tmp"
  chmod 644 "$tmp"
  mv -f "$tmp" "$UPDATE_DIR/status.json"
}

state() {
  STATE=$1
  echo "vclu-updater: $1"
  write_status
}

finish() {
  STATE=$1 RESULT=$1 ERROR=${2:-} FINISHED_AT=$(now)
  echo "vclu-updater: $1${ERROR:+: $ERROR}"
  write_status
  exit 0
}

# -1, 0 or 1 for two vX.Y.Z versions
ver_cmp() {
  local IFS=. i
  local -a a b
  read -r -a a <<<"${1#v}"
  read -r -a b <<<"${2#v}"
  for i in 0 1 2; do
    if ((10#${a[i]} > 10#${b[i]})); then echo 1; return; fi
    if ((10#${a[i]} < 10#${b[i]})); then echo -1; return; fi
  done
  echo 0
}

sha256() { sha256sum "$1" | awk '{print $1}'; }

# checksums.txt of the release names the file: the file must match it
verify() {
  local want
  want=$(awk -v f="$(basename "$1")" '$2 == f || $2 == "*" f {print $1; exit}' "$TMP/checksums.txt")
  [ -n "$want" ] && [ "$want" = "$(sha256 "$1")" ]
}

journal_tail() {
  journalctl -u vclu --since "@$1" -n 200 --no-pager 2>&1 | clean
}

# The version written to update/started by a vclu that loaded its modules and answers on the web
wait_started() {
  local want=${1#v} end=$((SECONDS + START_TIMEOUT)) got
  while [ "$SECONDS" -lt "$end" ]; do
    if [ -f "$UPDATE_DIR/started" ]; then
      got=$(head -c 64 "$UPDATE_DIR/started" | tr -d ' \r\n')
      [ "${got#v}" = "$want" ] && return 0
    fi
    sleep "$POLL"
  done
  return 1
}

# The backup update.sh or the package's preinst made during this run (names have no spaces)
newest_backup() {
  local found
  found=$(find "$INSTALL_DIR" -maxdepth 1 -name 'backup-*.tar.gz' -newer "$TMP/stamp" 2>/dev/null)
  [ -n "$found" ] || return 0
  # shellcheck disable=SC2086
  ls -1t $found | head -1
}

# No link along rel under base: what is restored never lands outside the data directory
no_links() {
  local p=$1 part
  local IFS=/
  for part in $2; do
    [ -n "$part" ] || continue
    p="$p/$part"
    [ -L "$p" ] && return 1
  done
  return 0
}

# Data from the backup into a fresh directory, then swapped in. What the backup leaves out
# (history, metrics, vclu's own backups) and update/ come along from the current one.
restore_data() {
  local parent name new old rel p
  parent=$(dirname "$DATA_DIR")
  name=$(basename "$DATA_DIR")
  new=$(mktemp -d "$parent/.vclu-restore.XXXXXX") || return 1
  if ! tar -xzf "$BACKUP" -C "$new" "$name"; then
    rm -rf "$new"
    return 1
  fi
  for p in "$DATA_DIR"/clu/history "$DATA_DIR"/clu/metrics "$DATA_DIR"/clu/backups* \
           "$DATA_DIR"/clu/workspace/backups "$DATA_DIR"/backup "$DATA_DIR"/backup-* "$UPDATE_DIR"; do
    [ -e "$p" ] || [ -L "$p" ] || continue
    rel=${p#"$DATA_DIR"/}
    no_links "$new/$name" "$(dirname "$rel")" || continue
    mkdir -p "$new/$name/$(dirname "$rel")"
    rm -rf "${new:?}/$name/$rel"
    mv "$p" "$new/$name/$rel"
  done
  old="$parent/.$name.failed-$$"
  if ! mv "$DATA_DIR" "$old"; then
    mv "$new/$name/update" "$UPDATE_DIR" 2>/dev/null
    rm -rf "$new"
    return 1
  fi
  if ! mv "$new/$name" "$DATA_DIR"; then
    mv "$old" "$DATA_DIR"
    rm -rf "$new"
    return 1
  fi
  rm -rf "$old" "$new"
}

rollback_installsh() {
  local items=(vclu) d
  systemctl stop vclu
  for d in web runtime; do
    if tar -tzf "$BACKUP" | grep -q "^$d/"; then
      rm -rf "${INSTALL_DIR:?}/$d"
      items+=("$d")
    fi
  done
  tar -xzf "$BACKUP" -C "$INSTALL_DIR" "${items[@]}" || return 1
  tar -xzf "$BACKUP" -C "$(dirname "$SERVICE_FILE")" "$(basename "$SERVICE_FILE")" || return 1
  systemctl daemon-reload
  restore_data || ERROR="the configuration was not restored from $BACKUP"
}

rollback_deb() {
  apt-get install -y --allow-downgrades "vclu=$CURRENT" || return 1
  systemctl stop vclu
  restore_data || ERROR="the configuration was not restored from $BACKUP"
}

# The new version did not start: the old one back, with the journal of the failed start
roll_back() {
  local failed_log
  failed_log=$(journal_tail "$RESTART_AT")
  echo "vclu-updater: $TO did not start, restoring $FROM from $BACKUP"
  rm -f "$UPDATE_DIR/started"
  if ! "rollback_$KIND"; then
    LOG=$failed_log
    finish failed "$TO did not start and $FROM could not be restored; the backup is $BACKUP"
  fi
  systemctl start vclu
  LOG=$failed_log
  if ! wait_started "$FROM"; then
    finish failed "$TO did not start and $FROM did not start again; the backup is $BACKUP"
  fi
  finish rolled_back "$ERROR"
}

update_installsh() {
  local rc
  touch "$TMP/stamp"
  RESTART_AT=$(date +%s)
  bash "$INSTALL_DIR/update.sh" --version "$TO" 2>&1 | clean | while IFS= read -r line; do
    echo "$line"
    echo "$line" >>"$TMP/out"
    case $line in
      Downloading*) state download ;;
      "Checking checksum"*) state verify ;;
      "Backing up"*) state backup ;;
      "Installing Virtual CLU"*) state install ;;
    esac
  done
  rc=${PIPESTATUS[0]}
  BACKUP=$(newest_backup)
  if [ "$rc" -ne 0 ] && [ -z "$BACKUP" ]; then
    LOG=$(tail -n 200 "$TMP/out" 2>/dev/null)
    finish failed "update.sh failed before changing anything"
  fi
  [ "$rc" -eq 0 ] || return 1
}

update_deb() {
  local deb rc flags=()
  state download
  if ! apt-get update -q >"$TMP/out" 2>&1 \
     || ! (cd "$TMP" && apt-get download "vclu=${TO#v}") >>"$TMP/out" 2>&1; then
    LOG=$(tail -n 200 "$TMP/out" | clean)
    finish failed "vclu ${TO#v} is not in the APT repository"
  fi
  deb=$(ls "$TMP"/vclu_*.deb 2>/dev/null | head -1)
  state verify
  if [ -z "$deb" ] || ! verify "$deb"; then
    finish failed "the package does not match checksums.txt of $TO"
  fi
  state install
  touch "$TMP/stamp"
  RESTART_AT=$(date +%s)
  [ "$DOWNGRADE" = 1 ] && flags=(--allow-downgrades)
  apt-get install -y ${flags[@]+"${flags[@]}"} "$deb" >>"$TMP/out" 2>&1
  rc=$?
  BACKUP=$(newest_backup)
  if [ "$rc" -ne 0 ] && [ -z "$BACKUP" ]; then
    LOG=$(tail -n 200 "$TMP/out" | clean)
    finish failed "apt-get install failed"
  fi
  [ "$rc" -eq 0 ] || return 1
}

main() {
  if [ -z "$DATA_DIR" ] || [ ! -d "$DATA_DIR" ]; then
    echo "Usage: $0 <data dir>" >&2
    exit 1
  fi
  if [ -L "$UPDATE_DIR" ] || [ ! -d "$UPDATE_DIR" ]; then
    echo "vclu-updater: $UPDATE_DIR is not a directory" >&2
    exit 1
  fi
  local req_file="$UPDATE_DIR/request" req=""
  [ -e "$req_file" ] || [ -L "$req_file" ] || exit 0
  if [ -f "$req_file" ] && [ ! -L "$req_file" ]; then
    req=$(head -c 256 "$req_file" | tr -d ' \t\r\n')
  fi
  rm -f "$req_file"
  STARTED_AT=$(now)

  if [ -f "$DPKG_LIST" ]; then
    KIND=deb INSTALL_DIR=$DEB_DIR BINARY="$DEB_DIR/vclu"
  elif [ -f "$SERVICE_FILE" ]; then
    KIND=installsh
    BINARY=$(grep -m1 '^ExecStart=' "$SERVICE_FILE" | cut -d= -f2- | awk '{print $1}')
    INSTALL_DIR=$(dirname "$BINARY")
  else
    finish failed "no install.sh or .deb install found"
  fi
  CURRENT=$("$BINARY" -version 2>/dev/null | sed -n 's/.*version \([^ ]*\).*/\1/p')
  CURRENT=${CURRENT#v}
  local vre='^v(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})$'
  [[ "v$CURRENT" =~ $vre ]] && FROM="v$CURRENT"

  local re='^\{"version":"(v(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3}))"(,"downgrade":true)?\}$'
  if ! [[ "$req" =~ $re ]]; then
    finish failed "the request is not a version"
  fi
  TO=${BASH_REMATCH[1]}
  [ -n "${BASH_REMATCH[5]}" ] && DOWNGRADE=1
  state queued

  [ -n "$FROM" ] || finish failed "the installed version is not a release (${CURRENT:-unknown})"
  case $(ver_cmp "$TO" "$FROM") in
    0) finish failed "$TO is already installed" ;;
    -1) [ "$DOWNGRADE" = 1 ] || finish failed "$TO is older than $FROM; a downgrade must be confirmed" ;;
  esac

  TMP=$(mktemp -d)
  trap 'rm -rf "$TMP"' EXIT
  if ! curl -fsSL -o "$TMP/checksums.txt" "https://github.com/${REPO}/releases/download/${TO}/checksums.txt"; then
    finish failed "no release $TO"
  fi

  rm -f "$UPDATE_DIR/started"
  if ! "update_$KIND"; then
    [ -n "$BACKUP" ] || finish failed "the update failed and no backup was found"
    roll_back
  fi
  state restart
  if ! wait_started "$TO"; then
    [ -n "$BACKUP" ] || finish failed "$TO did not start and no backup was found"
    roll_back
  fi
  finish done
}

main "$@"
