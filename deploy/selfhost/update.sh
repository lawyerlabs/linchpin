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
pins=${2:+$(realpath "$2")}
cd "$DIR"
[ -f .env ] || fail "No installation found in $DIR. Run install.sh first."

if [ -n "${1:-}" ]; then
  release="v${1#v}"
else
  release="$(latest_release)" || fail "Could not find the newest Linchpin release. Check the internet connection, or name a version, for example: $0 0.2.0"
fi
version="${release#v}"

# Optional pins (the release's images.env): each must be the exact manifest published for this release.
if [[ -n $pins ]]; then
  for service in api frontend; do
    key=LINCHPIN_${service^^}_IMAGE
    image=$(sed -n "s/^$key=//p" "$pins")
    repository="ghcr.io/lawyerlabs/linchpin/$service"
    digest=${image##*@}
    [[ $digest =~ ^sha256:[0-9a-f]{64}$ && $image == "$repository@$digest" ]] || fail "Invalid $service image pin."
    docker pull "$repository:$version" >/dev/null
    references=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$repository:$version")
    grep -Fxq "$image" <<<"$references" || fail "$service image pin differs from the published release."
    declare "$key=$image"
  done
fi

# Installs made before a setting existed get it now, before anything reads the settings.
ensure_secrets
show_new_backup_password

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

say "Fetching the Linchpin $release setup files"
fetch_release_files "$release" \
  || fail "Could not download the setup files for $release, or they did not match the release checksums. Nothing was changed."
set_env LINCHPIN_VERSION "$version"
if [[ -n $pins ]]; then
  set_env LINCHPIN_API_IMAGE "$LINCHPIN_API_IMAGE"
  set_env LINCHPIN_FRONTEND_IMAGE "$LINCHPIN_FRONTEND_IMAGE"
fi

say "Downloading the new version"
docker compose pull --quiet

# The new backup service copies the dump above, the uploaded files and .env into the encrypted repositories (local,
# and off-site when set up), creating the local one on the first update that has it. The dump stays either way.
say "Saving an encrypted backup before restarting"
docker compose run --rm --no-deps -T -e BACKUP_SKIP_DUMP=1 backup run pre-update \
  || printf '\n\033[1;33mWARNING:\033[0m %s\n' "The encrypted backup did not finish. The database copy $DIR/$f is saved, so the update continues. Check the backup status after the update."

say "Restarting (Linchpin is unavailable for a minute or two)"
docker compose up -d --wait --wait-timeout 600 \
  || { docker compose ps >&2; fail "Linchpin did not come back up. Your pre-update backup is $DIR/$f. Send a screenshot to your support contact."; }

if [ -n "$rescue" ]; then
  say "Moving uploaded files into permanent storage"
  docker compose exec -T api tar -C /app/data -xf - < "$rescue" \
    || fail "Linchpin is running, but uploaded files were not restored. They are saved in $DIR/$rescue. Send a screenshot to your support contact."
  echo "Uploaded files restored. The copy in $DIR/$rescue can be deleted once you have checked them."
fi

say "Update complete: Linchpin $release"
