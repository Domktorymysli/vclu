#!/bin/bash
# vclu updater: run as root by vclu-update.service when the panel writes
# <data dir>/update/request (on Termux by the vclu-update service, as the Termux user). The request holds only a version ({"version":"vX.Y.Z"}, optionally
# "downgrade":true); where to download it from and how to check it is known only here: the
# GitHub release of that version, verified against its checksums.txt.
#   install.sh setup: the installed update.sh --version (backup, download, checksum, install)
#   .deb / APT:       the package from the APT pool, checked against checksums.txt, then apt-get
# The new version must write update/started within 120 s (up to 300 s while it runs without
# restarting), else the backup is restored and the old version started. Progress and the result
# go to update/status.json. The updater works in update/ by relative paths, moves and unpacks only
# paths without links, and removes the request before every exit.
#
# Usage: vclu-updater.sh <data dir>

set -u

export DEBIAN_FRONTEND=noninteractive
REPO="Domktorymysli/vclu"
ROOT="${VCLU_TEST_ROOT:-}" # tests only: a fake file system
START_TIMEOUT="${VCLU_START_TIMEOUT:-120}"
START_MAX="${VCLU_START_MAX:-300}"
POLL="${VCLU_POLL:-2}"
SERVICE_FILE="$ROOT/etc/systemd/system/vclu.service"
DPKG_LIST="$ROOT/var/lib/dpkg/info/vclu.list"
DEB_DIR="$ROOT/opt/vclu"
SVC_TOOL=systemctl
# Termux on Android (#414): termux-services (runit) instead of systemd
if [ -n "${TERMUX_VERSION:-}" ]; then
  SERVICE_FILE="$PREFIX/var/service/vclu/run"
  DPKG_LIST="$ROOT/nonexistent"
  SVC_TOOL=sv
fi

DATA_DIR="${1:-}"
UPDATE_DIR="$DATA_DIR/update"

STATE=queued RESULT="" FROM="" TO="" STARTED_AT="" FINISHED_AT="" ERROR="" LOG=""
BACKUP="" RESTART_AT="" DOWNGRADE=0 DATA_KEPT="" RESTORE_FAILED=0 TMP=""
CURL=(curl -fsSL --proto '=https' --proto-redir '=https')
TAR_X=(tar -xzf)
TAR_SAFE=(--no-same-owner)
tar --version 2>/dev/null | grep -q GNU && TAR_SAFE+=(--no-overwrite-dir)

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

# In update/ (the working directory), written beside and renamed over the target
write_status() {
  local tmp
  tmp=$(mktemp ./.status.XXXXXX) || return 0
  printf '{"state":"%s","result":"%s","from":"%s","to":"%s","started_at":"%s","finished_at":"%s","error":"%s","log":"%s","data_kept":"%s"}\n' \
    "$STATE" "$RESULT" "$FROM" "$TO" "$STARTED_AT" "$FINISHED_AT" "$(esc "$ERROR")" "$(esc "$LOG")" "$(esc "$DATA_KEPT")" >"$tmp"
  chmod 644 "$tmp"
  mv -f "$tmp" ./status.json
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
  if [ "$SVC_TOOL" = sv ]; then
    tail -n 200 "$PREFIX/var/log/sv/vclu/current" 2>&1 | clean
  else
    journalctl -u vclu --since "@$1" -n 200 --no-pager 2>&1 | clean
  fi
}

svc() {
  if [ "$SVC_TOOL" = sv ]; then
    case $1 in
      stop) sv -w 60 force-stop "$(dirname "$SERVICE_FILE")" ;;
      start) sv up "$(dirname "$SERVICE_FILE")" ;;
      active) sv status "$(dirname "$SERVICE_FILE")" 2>/dev/null | grep -q '^run:' ;;
      reload) : ;;
    esac
  else
    case $1 in
      stop|start) systemctl "$1" vclu ;;
      active) systemctl is-active --quiet vclu ;;
      reload) systemctl daemon-reload ;;
    esac
  fi
}

# Changes when vclu restarts: systemd counts restarts, runit gives the process a new pid
nrestarts() {
  if [ "$SVC_TOOL" = sv ]; then
    sv status "$(dirname "$SERVICE_FILE")" 2>/dev/null | sed -n 's/^run: [^(]*(pid \([0-9]*\)).*/\1/p'
  else
    systemctl show -p NRestarts --value vclu 2>/dev/null
  fi
}

# The version written to update/started by a vclu that loaded its modules and answers on the
# web. Past START_TIMEOUT only a vclu that runs and has not restarted gets more time: a slow
# start does not trigger a roll back.
wait_started() {
  local want=${1#v} start=$SECONDS got restarts elapsed
  restarts=$(nrestarts)
  while :; do
    if [ -f ./started ] && [ ! -L ./started ]; then
      got=$(head -c 64 ./started | tr -d ' \r\n')
      [ "${got#v}" = "$want" ] && return 0
    fi
    elapsed=$((SECONDS - start))
    [ "$elapsed" -lt "$START_MAX" ] || return 1
    if [ "$elapsed" -ge "$START_TIMEOUT" ]; then
      svc active || return 1
      [ "$(nrestarts)" = "$restarts" ] || return 1
    fi
    sleep "$POLL"
  done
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

# The members of the archive named by the arguments after it unpack only inside their target:
# no absolute names, no "..", and links only to relative targets without ".."
archive_safe() {
  local archive=$1 line target name m ok
  shift
  tar -tzf "$archive" >"$TMP/names" || return 1
  tar -tvzf "$archive" >"$TMP/list" || return 1
  # one line per member in both listings, in the same order
  while IFS= read -r name && IFS= read -r line <&3; do
    ok=0
    for m in "$@"; do
      case $name in "$m" | "$m"/*) ok=1 ;; esac
    done
    [ "$ok" = 1 ] || continue
    case $name in /* | .. | ../* | */.. | */../*) return 1 ;; esac
    case $line in
      l* | h*)
        case $line in
          *" $name -> "*) target=${line#*" $name -> "} ;;
          *" $name link to "*) target=${line#*" $name link to "} ;;
          *) return 1 ;;
        esac
        case $target in /* | .. | ../* | */.. | */../*) return 1 ;; esac ;;
    esac
  done <"$TMP/names" 3<"$TMP/list"
  return 0
}

# Data from the backup into a fresh directory, then swapped in; the data directory of the
# failed start is kept beside it until the next good update. What the backup leaves out
# (history, metrics, vclu's own backups) and update/ come along when their path has no link.
restore_data() {
  local parent name new old rel p
  parent=$(dirname "$DATA_DIR")
  name=$(basename "$DATA_DIR")
  archive_safe "$BACKUP" "$name" || return 1
  new=$(mktemp -d "$parent/.vclu-restore.XXXXXX") || return 1
  if ! "${TAR_X[@]}" "$BACKUP" "${TAR_SAFE[@]}" -C "$new" "$name" || [ -L "$new/$name" ] || [ ! -d "$new/$name" ]; then
    rm -rf "$new"
    return 1
  fi
  for p in "$DATA_DIR"/clu/history "$DATA_DIR"/clu/metrics "$DATA_DIR"/clu/backups* \
           "$DATA_DIR"/clu/workspace/backups "$DATA_DIR"/backup "$DATA_DIR"/backup-* "$DATA_DIR/update"; do
    [ -e "$p" ] || [ -L "$p" ] || continue
    rel=${p#"$DATA_DIR"/}
    no_links "$DATA_DIR" "$rel" || continue
    no_links "$new/$name" "$rel" || continue
    mkdir -p "$new/$name/$(dirname "$rel")"
    rm -rf "${new:?}/$name/$rel"
    mv "$p" "$new/$name/$rel"
  done
  old="$parent/.$name.failed-$(date +%Y%m%d-%H%M%S)"
  if ! mv "$DATA_DIR" "$old"; then
    [ -d "$new/$name/update" ] && mv "$new/$name/update" "$DATA_DIR/update" 2>/dev/null
    rm -rf "$new"
    return 1
  fi
  if ! mv "$new/$name" "$DATA_DIR"; then
    mv "$old" "$DATA_DIR"
    rm -rf "$new"
    return 1
  fi
  rm -rf "$new"
  DATA_KEPT=$old
}

# After a good update the data directories kept by earlier roll backs go
prune_kept() {
  local parent name d
  parent=$(dirname "$DATA_DIR")
  name=$(basename "$DATA_DIR")
  for d in "$parent/.$name".failed-*; do
    [ -d "$d" ] && [ ! -L "$d" ] && rm -rf "$d"
  done
}

rollback_installsh() {
  local items=(vclu) d
  for d in web runtime; do
    tar -tzf "$BACKUP" | grep -q "^$d/" && items+=("$d")
  done
  archive_safe "$BACKUP" "${items[@]}" "$(basename "$SERVICE_FILE")" || return 1
  svc stop
  for d in "${items[@]:1}"; do
    rm -rf "${INSTALL_DIR:?}/$d"
  done
  "${TAR_X[@]}" "$BACKUP" "${TAR_SAFE[@]}" -C "$INSTALL_DIR" "${items[@]}" || return 1
  "${TAR_X[@]}" "$BACKUP" "${TAR_SAFE[@]}" -C "$(dirname "$SERVICE_FILE")" "$(basename "$SERVICE_FILE")" || return 1
  svc reload
  restore_data || RESTORE_FAILED=1
}

rollback_deb() {
  apt-get install -y --allow-downgrades "vclu=$CURRENT" || return 1
  svc stop
  restore_data || RESTORE_FAILED=1
}

# The new version did not start: the old one back, with the journal of the failed start
roll_back() {
  local failed_log
  failed_log=$(journal_tail "$RESTART_AT")
  echo "vclu-updater: $TO did not start, restoring $FROM from $BACKUP"
  rm -f ./started
  if ! "rollback_$KIND"; then
    LOG=$failed_log
    finish failed "$TO did not start and $FROM could not be restored; the backup is $BACKUP"
  fi
  svc start
  LOG=$failed_log
  if ! wait_started "$FROM"; then
    finish failed "$TO did not start and $FROM did not start again; the backup is $BACKUP"
  fi
  if [ "$RESTORE_FAILED" = 1 ]; then
    finish restore_failed "$FROM runs again, but its configuration was not restored from $BACKUP"
  fi
  finish rolled_back "changes made during the update were discarded; the data directory of the failed start is kept in $DATA_KEPT"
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
  # The request goes before every exit, also before update/ is entered: else the path unit loops
  trap 'if [ -d "$UPDATE_DIR" ] && [ ! -L "$UPDATE_DIR" ]; then rm -rf -- "$UPDATE_DIR/request"; fi' EXIT
  # update/ must be a directory: a link there is removed (so the path unit stops), not followed
  if [ -L "$UPDATE_DIR" ]; then
    rm -f "$UPDATE_DIR"
    echo "vclu-updater: $UPDATE_DIR was a link; removed" >&2
    exit 1
  fi
  if [ ! -d "$UPDATE_DIR" ] || ! cd "$UPDATE_DIR" \
     || [ "$(pwd -P)" != "$(cd "$DATA_DIR" && pwd -P)/update" ]; then
    echo "vclu-updater: $UPDATE_DIR is not a directory" >&2
    exit 1
  fi
  trap 'rm -rf -- ./request ${TMP:+"$TMP"}' EXIT
  local req=""
  [ -e ./request ] || [ -L ./request ] || exit 0
  if [ -f ./request ] && [ ! -L ./request ]; then
    req=$(head -c 256 ./request | tr -d ' \t\r\n')
  fi
  rm -rf -- ./request
  STARTED_AT=$(now)

  if [ -f "$DPKG_LIST" ]; then
    KIND=deb INSTALL_DIR=$DEB_DIR BINARY="$DEB_DIR/vclu"
  elif [ -f "$SERVICE_FILE" ]; then
    KIND=installsh
    if [ "$SVC_TOOL" = sv ]; then
      BINARY=$(grep -m1 '^exec .*/vclu ' "$SERVICE_FILE" | awk '{print $2}')
    else
      BINARY=$(grep -m1 '^ExecStart=' "$SERVICE_FILE" | cut -d= -f2- | awk '{print $1}')
    fi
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
  if ! "${CURL[@]}" -o "$TMP/checksums.txt" "https://github.com/${REPO}/releases/download/${TO}/checksums.txt"; then
    finish failed "no release $TO"
  fi

  rm -f ./started
  if ! "update_$KIND"; then
    [ -n "$BACKUP" ] || finish failed "the update failed and no backup was found"
    roll_back
  fi
  state restart
  if ! wait_started "$TO"; then
    [ -n "$BACKUP" ] || finish failed "$TO did not start and no backup was found"
    roll_back
  fi
  prune_kept
  finish done
}

main "$@"
