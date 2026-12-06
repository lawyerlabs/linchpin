#!/bin/sh
# Linchpin backup: copy the database, then put the copies, the uploaded files and the settings into encrypted restic
# repositories. The layout is described in README.md beside this file.
#
#   linchpin-backup daemon      back up every night at BACKUP_TIME (HH:MM, default 03:00) in TZ
#   linchpin-backup run [TAG]   back up now; TAG defaults to "manual" (nightly runs use "nightly")
#   linchpin-backup init        create missing repositories and check that each one can be opened
#
# Settings (environment): RESTIC_PASSWORD (required), RESTIC_S3_REPOSITORY with AWS_ACCESS_KEY_ID and
# AWS_SECRET_ACCESS_KEY (optional off-site copy), PGHOST/PGUSER/PGDATABASE/PGPASSWORD for pg_dump, and
# BACKUP_SKIP_DUMP=1 when the caller has just written a dump itself (update.sh does).
#
# Writes /status/status.json in the version 1 format described in README.md. The status never contains
# restic output, repository addresses or keys: the error text comes from the fixed list in error_text below.
set -u

# The paths are fixed in the image; the *_DIR overrides exist for the tests in docs/selfhost_scripts_test.go.
BACKUPS=${BACKUPS_DIR:-/backups}
DOCUMENTS=${DOCUMENTS_DIR:-/documents}
SETTINGS_FILE=${SETTINGS_DIR:-/settings}/.env
STATUS_DIR=${STATUS_DIR:-/status}
LOCAL_REPO=$BACKUPS/restic
STATE_DIR=$STATUS_DIR/state
SNAPSHOT_HOST=linchpin
KEEP_DUMP_DAYS=30
CHECK_TIMEOUT=${CHECK_TIMEOUT:-120}

export RESTIC_CACHE_DIR="${RESTIC_CACHE_DIR:-/cache}"
# An empty region would stop restic from detecting it; only pass one that was set.
[ -n "${AWS_DEFAULT_REGION:-}" ] || unset AWS_DEFAULT_REGION

now() { date -u +%Y-%m-%dT%H:%M:%SZ; }
log() { printf '%s %s\n' "$(now)" "$*"; }

offsite_configured() { [ -n "${RESTIC_S3_REPOSITORY:-}" ]; }

repos() { if offsite_configured; then echo "local offsite"; else echo "local"; fi; }

repo_url() { if [ "$1" = local ]; then echo "$LOCAL_REPO"; else echo "$RESTIC_S3_REPOSITORY"; fi; }

error_text() {
  case "$1" in
    dump_failed) echo "The database copy failed." ;;
    repo_locked) echo "The backup repository is locked by another task." ;;
    repo_unreachable) echo "The backup repository could not be reached." ;;
    auth_failed) echo "The backup password or access key was refused." ;;
    backup_failed) echo "Copying files into the backup failed." ;;
    prune_failed) echo "Removing old backups failed." ;;
    "") echo "" ;;
    *) echo "The backup failed for an unknown reason." ;;
  esac
}

# classify EXIT_CODE OUTPUT_FILE DEFAULT: prints the error_code for a failed restic command.
classify() {
  case "$1" in
    11) echo repo_locked; return ;;
    12) echo auth_failed; return ;;
  esac
  if grep -qiE 'wrong password|no key found|access ?denied|accesskeyid|access key id|signaturedoesnotmatch|invalidaccesskey|403 forbidden|status code 403|unauthori[sz]ed' "$2"; then
    echo auth_failed
  elif grep -qiE 'already locked|unable to create lock' "$2"; then
    echo repo_locked
  elif grep -qiE 'no such host|connection refused|i/o timeout|timed out|network is unreachable|dial tcp|nosuchbucket|bucket does not exist|repository does not exist|is there a repository' "$2"; then
    echo repo_unreachable
  else
    echo "$3"
  fi
}

# restic_in REPO DEFAULT_CODE ARGS...: runs restic against one repository and logs its output with the repository
# name. On failure, sets code to the classified error_code.
restic_in() {
  _repo=$1 _default=$2
  shift 2
  _out=$(mktemp)
  restic -r "$(repo_url "$_repo")" "$@" >"$_out" 2>&1
  _rc=$?
  sed "s/^/[$_repo] /" "$_out"
  code=""
  [ "$_rc" -eq 0 ] || code=$(classify "$_rc" "$_out" "$_default")
  rm -f "$_out"
  return "$_rc"
}

# ensure_repo REPO: creates the repository if it does not exist yet. Sets code on failure. restic keeps retrying an
# unreachable repository for many minutes; CHECK_TIMEOUT (seconds, default 120) gives up on the check sooner.
ensure_repo() {
  _out=$(mktemp)
  # KILL, because restic turns TERM into an ordinary error. "cat config" holds no lock, so nothing is left behind.
  timeout -s KILL "$CHECK_TIMEOUT" restic -r "$(repo_url "$1")" cat config >/dev/null 2>"$_out"
  _rc=$?
  if [ "$_rc" -eq 137 ] || [ "$_rc" -eq 124 ]; then # busybox or coreutils timeout
    log "[$1] no answer within $CHECK_TIMEOUT seconds"
    rm -f "$_out"
    code=repo_unreachable
    return 1
  fi
  if [ "$_rc" -eq 10 ]; then
    rm -f "$_out"
    log "[$1] creating the repository"
    [ "$1" = local ] && mkdir -p "$LOCAL_REPO"
    restic_in "$1" unknown init
    return
  fi
  code=""
  if [ "$_rc" -ne 0 ]; then
    sed "s/^/[$1] /" "$_out"
    code=$(classify "$_rc" "$_out" unknown)
  fi
  rm -f "$_out"
  return "$_rc"
}

# --- status file -------------------------------------------------------------------------------------------------

state_get() { cat "$STATE_DIR/$1" 2>/dev/null || true; }
state_set() { printf '%s' "$2" >"$STATE_DIR/$1"; }

json_time() { if [ -n "$1" ]; then printf '"%s"' "$1"; else printf 'null'; fi; }

# repo_json NAME: one entry of "repositories", from the variables <name>_result and <name>_code and the state files.
repo_json() {
  if [ "$1" = local ] || offsite_configured; then
    _result="" _code=""
    eval "_result=\${$1_result:-ok} _code=\${$1_code:-}"
    printf '    {\n      "name": "%s",\n      "configured": true,\n' "$1"
    printf '      "last_attempt_at": %s,\n' "$(json_time "$(state_get "$1_attempt")")"
    printf '      "last_success_at": %s,\n' "$(json_time "$(state_get "$1_success")")"
    printf '      "result": "%s",\n      "error_code": "%s",\n      "error": "%s"\n    }' \
      "$_result" "$_code" "$(error_text "$_code")"
  else
    printf '    {\n      "name": "%s",\n      "configured": false,\n' "$1"
    printf '      "last_attempt_at": null,\n      "last_success_at": null,\n'
    printf '      "result": "not_configured",\n      "error_code": "",\n      "error": ""\n    }'
  fi
}

write_status() {
  {
    printf '{\n  "version": 1,\n'
    printf '  "last_attempt_at": %s,\n' "$(json_time "$(state_get last_attempt)")"
    printf '  "last_success_at": %s,\n' "$(json_time "$(state_get last_success)")"
    printf '  "repositories": [\n'
    repo_json local
    printf ',\n'
    repo_json offsite
    printf '\n  ]\n}\n'
  } >"$STATUS_DIR/status.json.tmp" && mv "$STATUS_DIR/status.json.tmp" "$STATUS_DIR/status.json"
}

# --- one backup ----------------------------------------------------------------------------------------------------

dump_database() {
  f="$BACKUPS/linchpin_$(date -u +%Y%m%dT%H%M%SZ).dump"
  if pg_dump -Fc -f "$f.tmp"; then
    mv "$f.tmp" "$f" && log "database copy saved: $f"
  else
    rm -f "$f.tmp"
    log "database copy FAILED"
    return 1
  fi
}

# backup_repo REPO TAG DUMP_OK: back up, then (nightly only) apply the retention rules. Sets <repo>_result/_code.
backup_repo() {
  code=""
  if ensure_repo "$1"; then
    set -- "$@" "$BACKUPS" "$DOCUMENTS"
    [ -f "$SETTINGS_FILE" ] && set -- "$@" "$SETTINGS_FILE"
    _repo=$1 _tag=$2 _dump_ok=$3
    shift 3
    log "[$_repo] backing up $*"
    if restic_in "$_repo" backup_failed backup --host "$SNAPSHOT_HOST" --tag "$_tag" --retry-lock 30m \
      --exclude "$LOCAL_REPO" --exclude "$BACKUPS/*.tmp" "$@"; then
      if [ "$_tag" = nightly ]; then
        log "[$_repo] removing snapshots outside the retention rules"
        restic_in "$_repo" prune_failed forget --host "$SNAPSHOT_HOST" --retry-lock 30m \
          --keep-daily 14 --keep-weekly 8 --keep-monthly 12 --prune || true
      fi
    fi
  else
    _repo=$1 _dump_ok=$3
  fi
  # A run without a fresh database copy is not a success, even if the files were saved.
  [ -z "$code" ] && [ "$_dump_ok" != 1 ] && code=dump_failed
  if [ -z "$code" ]; then
    eval "${_repo}_result=ok ${_repo}_code="
    state_set "${_repo}_success" "$(now)"
    log "[$_repo] backup ok"
  else
    eval "${_repo}_result=failed ${_repo}_code=$code"
    log "[$_repo] backup FAILED ($code)"
  fi
}

run_backup() {
  tag=${1:-manual}
  mkdir -p "$STATE_DIR" "$RESTIC_CACHE_DIR"
  # One run at a time, also across containers (the nightly service and update.sh share the status volume).
  exec 9>"$STATUS_DIR/.lock"
  flock 9

  started=$(now)
  state_set last_attempt "$started"
  for r in $(repos); do
    state_set "${r}_attempt" "$started"
    eval "${r}_result=running ${r}_code="
  done
  write_status
  log "backup ($tag) started"

  if [ -z "${RESTIC_PASSWORD:-}" ]; then
    log "RESTIC_PASSWORD is not set; run install.sh or update.sh to create it"
    for r in $(repos); do eval "${r}_result=failed ${r}_code=unknown"; done
    write_status
    return 1
  fi

  dump_ok=1
  if [ "${BACKUP_SKIP_DUMP:-}" != 1 ]; then
    dump_database || dump_ok=0
  fi
  find "$BACKUPS" -maxdepth 1 -name 'linchpin_*.dump' -mtime +"$KEEP_DUMP_DAYS" -delete

  all_ok=$dump_ok
  for r in $(repos); do
    backup_repo "$r" "$tag" "$dump_ok"
    eval "[ \"\$${r}_result\" = ok ]" || all_ok=0
  done
  [ "$all_ok" = 1 ] && state_set last_success "$(now)"
  write_status
  exec 9>&-
  log "backup ($tag) finished: $( [ "$all_ok" = 1 ] && echo ok || echo FAILED)"
  [ "$all_ok" = 1 ]
}

# init: exit 0 when every configured repository opens, 1 when the local one fails, 2 when only the off-site one fails.
init_repos() {
  [ -n "${RESTIC_PASSWORD:-}" ] || { echo "local: unknown: RESTIC_PASSWORD is not set"; return 1; }
  mkdir -p "$RESTIC_CACHE_DIR"
  status=0
  for r in $(repos); do
    if ensure_repo "$r"; then
      echo "$r: ok"
    else
      echo "$r: $code: $(error_text "$code")"
      if [ "$r" = local ]; then status=1; elif [ "$status" = 0 ]; then status=2; fi
    fi
  done
  return "$status"
}

# seconds_until HH:MM: seconds from now until the next HH:MM in local time (TZ).
seconds_until() {
  _h=${1%%:*} _m=${1#*:}
  # shellcheck disable=SC2046 # word splitting is intended
  set -- $(date '+%H %M %S')
  _now=$(( ${1#0} * 3600 + ${2#0} * 60 + ${3#0} ))
  _wait=$(( ${_h#0} * 3600 + ${_m#0} * 60 - _now ))
  [ "$_wait" -ge 0 ] || _wait=$((_wait + 86400))
  echo "$_wait"
}

daemon() {
  at=${BACKUP_TIME:-03:00}
  echo "$at" | grep -qE '^([01][0-9]|2[0-3]):[0-5][0-9]$' || { log "BACKUP_TIME must look like 03:00, not $at"; exit 1; }
  log "nightly backups at $at (${TZ:-UTC}); off-site copy: $(offsite_configured && echo on || echo off)"
  init_repos || log "a repository could not be opened; the nightly run will try again"
  while true; do
    secs=$(seconds_until "$at")
    # Check the clock again every hour, so a changed clock or a long pause does not skip a night.
    if [ "$secs" -gt 3600 ]; then sleep 3600; continue; fi
    sleep "$secs"
    run_backup nightly || true
    sleep 60
  done
}

case "${1:-daemon}" in
  daemon) daemon ;;
  run) run_backup "${2:-manual}" ;;
  init) init_repos ;;
  *) echo "usage: linchpin-backup [daemon | run [TAG] | init]" >&2; exit 64 ;;
esac
