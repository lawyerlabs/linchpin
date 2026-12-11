#!/usr/bin/env bash
# Update Linchpin: back up the database, fetch a published release, take an encrypted backup, migrate, restart.
#
#   /opt/linchpin/update.sh            # newest release
#   /opt/linchpin/update.sh 0.2.0      # a specific release
#   /opt/linchpin/update.sh 0.2.0 /path/to/images.env   # also pin both tested image manifests
#
# The release's setup files are checked against its SHA256SUMS before anything changes.
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

say()  { printf '\n\033[1;32m==>\033[0m %s\n' "$*"; }
fail() { printf '\n\033[1;31mERROR:\033[0m %s\n' "$*" >&2; exit 1; }

# --- shared by install.sh and update.sh; docs/selfhost_scripts_test.go checks the copies match ---
REPO="lawyerlabs/linchpin"
FILES=(docker-compose.yml serve.json update.sh)

set_env() { # set_env KEY VALUE: replace or append in .env
  if grep -q "^$1=" .env; then sed -i "s|^$1=.*|$1=$2|" .env; else printf '%s=%s\n' "$1" "$2" >> .env; fi
}

created_secrets=""

ensure_secret() { # ensure_secret KEY COMMAND...: set KEY only if it is missing or empty. Never replace a value.
  grep -q "^$1=." .env && return 0
  set_env "$1" "$("${@:2}")"
  created_secrets="$created_secrets $1"
  echo "Created $1"
}

ensure_secrets() {
  ensure_secret DB_PASSWORD openssl rand -hex 24
  ensure_secret JWT_SECRET openssl rand -hex 32
  # Encrypts saved provider keys. Losing it makes them unreadable, so keep .env with your backups.
  ensure_secret CREDENTIALS_MASTER_KEY openssl rand -base64 32
  # Encrypts every backup. The firm keeps a copy; nobody else can recover it.
  ensure_secret RESTIC_PASSWORD openssl rand -base64 33
}

show_new_backup_password() { # shows RESTIC_PASSWORD once, in the run that created it, and never again
  case "$created_secrets " in *" RESTIC_PASSWORD "*) ;; *) return 0 ;; esac
  printf '\n\033[1;33m%s\033[0m\n' "STORE THIS NOW: your backup password"
  printf '\n    %s\n\n' "$(sed -n 's/^RESTIC_PASSWORD=//p' .env)"
  echo "Every backup is encrypted with this password. Save it in your firm's password manager now."
  echo "If this server is lost, you need it to restore your backups. Nobody else, including Linchpin, can recover it."
  echo "A copy stays in .env on this server, but that copy is lost with the server. It is not shown again."
  if { true </dev/tty; } 2>/dev/null; then
    printf 'Press Enter once it is saved. '
    read -r _ </dev/tty || true
  fi
}

latest_release() { # prints the newest published release tag, such as v0.2.0
  local url
  url="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")" || return 1
  case "$url" in */releases/tag/v*) printf '%s' "${url##*/}" ;; *) return 1 ;; esac
}

fetch_release_files() { # fetch_release_files TAG: download, check against SHA256SUMS, then move into place
  local base="${LINCHPIN_RELEASE_URL:-https://github.com/$REPO/releases/download/$1}" f want
  rm -f SHA256SUMS.new "${FILES[@]/%/.new}"
  if ! curl -fsSL "$base/SHA256SUMS" -o SHA256SUMS.new; then
    rm -f SHA256SUMS.new
    return 1
  fi
  for f in "${FILES[@]}"; do
    want="$(awk -v name="$f" '$2 == name { print $1 }' SHA256SUMS.new)"
    if ! curl -fsSL "$base/$f" -o "$f.new" || [ -z "$want" ] \
      || [ "$want" != "$(sha256sum "$f.new" | cut -d' ' -f1)" ]; then
      echo "$f could not be downloaded or does not match the release checksum." >&2
      rm -f SHA256SUMS.new "${FILES[@]/%/.new}"
      return 1
    fi
  done
  for f in "${FILES[@]}"; do mv "$f.new" "$f"; done
  mv SHA256SUMS.new SHA256SUMS
  chmod +x update.sh
}
# --- end shared ---

[ "$(id -u)" -eq 0 ] || fail "Please run as root."
# Resolve the caller's relative pin path before changing into the installation.
pins=${2:+$(realpath "$2")}
cd "$DIR"
umask 077
# Keep this descriptor open through the EXIT receipt, including failed deployments.
exec 9>"$DIR/.deploy.lock"
flock -n 9 || fail "Another deployment is already running for $DIR."

step=preflight
preflight=failed
migration=not-run
backup=not-run
previous=unknown
version=unknown
installation=unknown
api_digest=unpinned
frontend_digest=unpinned
stage=""
mkdir -p receipts
chmod 700 receipts
receipt=$(mktemp "$DIR/receipts/$(date -u +%Y%m%dT%H%M%SZ).XXXXXX")
finish() {
  local status=$? outcome=failed
  trap - EXIT
  [ "$status" -ne 0 ] || outcome=success
  {
    printf 'timestamp=%s\ninstallation_id=%s\nprevious_version=%s\nnew_version=%s\n' \
      "$(date -u +%FT%TZ)" "$installation" "$previous" "$version"
    printf 'api_digest=%s\nfrontend_digest=%s\npreflight=%s\nmigration_exit=%s\nbackup=%s\n' \
      "$api_digest" "$frontend_digest" "$preflight" "$migration" "$backup"
    printf 'backup_freshness=TODO: threshold requires firm approval\n'
    printf 'outcome=%s\nfailed_step=%s\n' "$outcome" "$([ "$status" -eq 0 ] && echo none || echo "$step")"
  } > "$receipt"
  [ -z "$stage" ] || rm -rf "$stage"
  exit "$status"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

[ -f .env ] || fail "No installation found in $DIR. Run install.sh first."
# Never source installation settings as shell code, or copy arbitrary values into receipts.
previous=$(sed -n 's/^LINCHPIN_VERSION=//p' .env)
[[ $previous =~ ^[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?$ ]] || previous=unknown
installation=$(sed -n 's/^LINCHPIN_INSTALLATION_ID=//p' .env)
[[ $installation =~ ^[a-zA-Z0-9_-]{1,128}$ ]] || installation=unknown
step=preflight-docker
docker info >/dev/null 2>&1 || fail "Docker is not usable."
step=preflight-compose
docker compose version >/dev/null 2>&1 || fail "Docker Compose is not usable."
# Only install.sh creates secrets. This updater refuses to run without them, and never
# generates a replacement: a new key cannot decrypt old provider keys or backups.
for key in DB_PASSWORD JWT_SECRET CREDENTIALS_MASTER_KEY RESTIC_PASSWORD; do
  step=preflight-secret
  value=$(sed -n "s/^$key=//p" .env)
  [[ -n ${value//[[:space:]]/} && $value != '""' && $value != "''" ]] || fail "Required secret $key is missing or empty. Restore it before updating."
done
step=preflight-disk
# One GiB is a minimum guard, not a guarantee of room for this firm's dump and images.
MIN_FREE_KB=1048576
free_kb=$(df -Pk "$DIR" | awk 'END {print $4}')
[[ $free_kb =~ ^[0-9]+$ && $free_kb -ge $MIN_FREE_KB ]] || fail "At least $MIN_FREE_KB KiB of free disk space is required."
step=preflight-database
docker compose exec -T db pg_isready -U linchpin -d linchpin >/dev/null 2>&1 || fail "Database is not reachable."

step=preflight-release
if [ -n "${1:-}" ]; then
  release="v${1#v}"
else
  release="$(latest_release)" || fail "Could not find the newest Linchpin release. Check the internet connection, or name a version, for example: $0 0.2.0"
fi
[[ ${release#v} =~ ^[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?$ ]] || fail "Invalid release version."
version="${release#v}"

# Validate the complete approval pair before pulling either image.
LINCHPIN_API_IMAGE="ghcr.io/lawyerlabs/linchpin/api:$version"
LINCHPIN_FRONTEND_IMAGE="ghcr.io/lawyerlabs/linchpin/frontend:$version"
if [[ -n $pins ]]; then
  for service in api frontend; do
    key=LINCHPIN_${service^^}_IMAGE
    image=$(sed -n "s/^$key=//p" "$pins")
    repository="ghcr.io/lawyerlabs/linchpin/$service"
    digest=${image##*@}
    [[ $digest =~ ^sha256:[0-9a-f]{64}$ && $image == "$repository@$digest" ]] || fail "Invalid $service image pin."
    declare "$key=$image"
    declare "${service}_digest=$digest"
  done
fi
preflight=passed

# Download and pull against a private candidate, not the running installation's files.
step=release-download
stage=$(mktemp -d "$DIR/.update.XXXXXX")
cp .env "$stage/.env"
say "Fetching the Linchpin $release setup files"
(
  cd "$stage"
  fetch_release_files "$release" || exit 1
  set_env LINCHPIN_VERSION "$version"
  set_env LINCHPIN_API_IMAGE "$LINCHPIN_API_IMAGE"
  set_env LINCHPIN_FRONTEND_IMAGE "$LINCHPIN_FRONTEND_IMAGE"
) || fail "Could not download the setup files for $release, or they did not match the release checksums. Nothing was changed."
candidate() {
  docker compose --project-directory "$DIR" --env-file "$stage/.env" -f "$stage/docker-compose.yml" "$@"
}
step=image-pull
say "Downloading the new version"
candidate pull --quiet || fail "Could not pull the new version. Nothing was changed."
if [[ -n $pins ]]; then
  step=image-verification
  for service in api frontend; do
    key=LINCHPIN_${service^^}_IMAGE
    image=${!key}
    repository="ghcr.io/lawyerlabs/linchpin/$service"
    docker pull "$repository:$version" >/dev/null
    references=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$repository:$version")
    grep -Fxq "$image" <<<"$references" || fail "$service image pin differs from the published release."
    references=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$image")
    grep -Fxq "$image" <<<"$references" || fail "$service pulled image does not match its approved digest."
  done
fi

step=database-backup
backup=database-failed
say "Backing up the database first"
mkdir -p backups
f="backups/linchpin_pre-update_$(date -u +%Y%m%dT%H%M%SZ).dump"
docker compose exec -T db pg_dump -U linchpin -d linchpin -Fc > "$f.tmp" \
  || { rm -f "$f.tmp"; fail "Backup failed, so nothing was changed."; }
mv "$f.tmp" "$f"
echo "Saved $DIR/$f"

# Installs made before the documents volume kept uploaded files inside the API
# container, and restarting with a new version deletes that container. Copy the
# files out now and put them into the volume once the new version is running.
rescue=""
if ! docker volume inspect linchpin_documents >/dev/null 2>&1 \
  && [ -n "$(docker compose ps -q api 2>/dev/null)" ] \
  && docker compose exec -T api test -d /app/data/documents; then
  say "Saving uploaded files before moving them to permanent storage"
  rescue="backups/documents_pre-volume_$(date -u +%Y%m%dT%H%M%SZ).tar"
  docker compose exec -T api tar -C /app/data -cf - documents > "$rescue.tmp" \
    || { rm -f "$rescue.tmp"; fail "Could not save uploaded files, so nothing was changed."; }
  mv "$rescue.tmp" "$rescue"
  echo "Saved $DIR/$rescue"
fi

# Back up the current installation (including its .env and documents), not the staged candidate.
step=encrypted-backup
backup=encrypted-failed-warning
say "Saving an encrypted backup before restarting"
if docker compose run --rm --no-deps -T -e BACKUP_SKIP_DUMP=1 backup run pre-update; then
  backup=success
else
  printf '\n\033[1;33mWARNING:\033[0m %s\n' "The encrypted backup did not finish. The database copy $DIR/$f is saved, so the update continues. Check the backup status after the update."
fi

step=api-stop
say "Restarting (Linchpin is unavailable for a minute or two)"
docker compose stop api || fail "Could not stop the old API. Migration was not run."
running=$(docker compose ps --status running -q api) || fail "Could not check the old API state. Migration was not run."
[ -z "$running" ] || fail "Old API is still running. Migration was not run."
step=migration
migration=0
candidate run --rm --no-deps -T migrate > "$receipt.migration.log" 2>&1 || migration=$?
[ "$migration" -eq 0 ] || fail "Migration failed (exit $migration). API remains stopped. Logs: $receipt.migration.log. Do not downgrade automatically."

step=release-activation
# shortcut: activation is atomic per file, not across files; add crash recovery before unattended updates.
for file in "${FILES[@]}" SHA256SUMS .env; do mv "$stage/$file" "$DIR/$file"; done
step=startup
# --no-deps prevents Compose from re-running migrate or restarting infrastructure.
docker compose up -d --no-deps --wait --wait-timeout 600 api frontend backup \
  || { docker compose ps >&2; fail "Linchpin did not come back up. Your pre-update backup is $DIR/$f. Send a screenshot to your support contact."; }
step=scheduler-verification
running=$(docker compose ps --status running -q api) || fail "Could not count running API containers."
[ "$(printf '%s\n' "$running" | awk 'NF {n++} END {print n+0}')" -eq 1 ] || fail "Expected exactly one running API container after deployment."

step=document-restore
if [ -n "$rescue" ]; then
  say "Moving uploaded files into permanent storage"
  docker compose exec -T api tar -C /app/data -xf - < "$rescue" \
    || fail "Linchpin is running, but uploaded files were not restored. They are saved in $DIR/$rescue. Send a screenshot to your support contact."
  echo "Uploaded files restored. The copy in $DIR/$rescue can be deleted once you have checked them."
fi

say "Update complete: Linchpin $release"
