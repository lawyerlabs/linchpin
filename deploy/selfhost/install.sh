#!/usr/bin/env bash
# Install Linchpin on a fresh Ubuntu server, reachable only over Tailscale. Run as root
# (the DigitalOcean console already is):
#
#   curl -fsSL https://github.com/lawyerlabs/linchpin/releases/latest/download/install.sh | bash
#
# Safe to run again: existing secrets and data are kept.
# The release workflow stamps this file with its release tag, and the installer fetches that release's files and
# checks them against its SHA256SUMS.
# Optional environment: LINCHPIN_DIR (default /opt/linchpin), LINCHPIN_RELEASE (release tag such as v0.2.0),
# TS_AUTHKEY and TS_HOSTNAME (skip the prompts).
# Off-site backup without prompts: LINCHPIN_OFFSITE=spaces with SPACES_BUCKET (and SPACES_REGION, default tor1),
# or LINCHPIN_OFFSITE=s3 with RESTIC_S3_REPOSITORY; both also need AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY.
# LINCHPIN_OFFSITE=none skips it. Without a terminal and without these, off-site backup is skipped.
# Email without prompts: LINCHPIN_EMAIL=cloudflare with SMTP_PASSWORD (the API token) and SMTP_FROM_EMAIL, or
# LINCHPIN_EMAIL=smtp with SMTP_HOST, SMTP_PORT, SMTP_USERNAME, SMTP_PASSWORD and SMTP_FROM_EMAIL; SMTP_FROM_NAME is
# optional. LINCHPIN_EMAIL=none skips it. Existing SMTP_ settings in .env are kept.
set -euo pipefail

DIR="${LINCHPIN_DIR:-/opt/linchpin}"
STAMPED_RELEASE="__LINCHPIN_RELEASE__"

say()  { printf '\n\033[1;32m==>\033[0m %s\n' "$*"; }
fail() { printf '\n\033[1;31mERROR:\033[0m %s\n' "$*" >&2; exit 1; }
ask()  { local reply; read -r "$@" reply </dev/tty; printf '%s' "$reply"; }
have_tty() { { true </dev/tty; } 2>/dev/null; }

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

# Linchpin's Docker network is a fixed /24 so Tailscale has a known address the API can trust. Pick one that no other
# Docker network or route on this server uses. Installs made before this setting keep the address they were created with.
choose_network() {
  grep -q '^LINCHPIN_NETWORK_PREFIX=.' .env && return 0
  if grep -q '^APP_HOST=.' .env; then set_env LINCHPIN_NETWORK_PREFIX 172.30.209; return 0; fi
  local used prefix
  used="$({ docker network ls -q | xargs -r docker network inspect --format '{{range .IPAM.Config}}{{.Subnet}} {{end}}'
            ip -4 route show 2>/dev/null | awk '{ print $1 }'; } 2>/dev/null || true)"
  prefix="$(USED="$used" python3 -c '
import ipaddress, os
used = []
for word in os.environ["USED"].split():
    try: used.append(ipaddress.ip_network(word, strict=False))
    except ValueError: pass  # "default" and other non-network route words
for prefix in ("172.30.209", "172.31.209", "10.209.209", "10.210.209", "192.168.209"):
    net = ipaddress.ip_network(prefix + ".0/24")
    if not any(net.overlaps(u) for u in used if u.prefixlen):
        print(prefix); break
')" || true
  [ -n "$prefix" ] || fail "Could not find a free private network for Linchpin on this server. Send a screenshot of this screen to your support contact."
  set_env LINCHPIN_NETWORK_PREFIX "$prefix"
}

# Everything runs from main, called on the last line. When this script is piped into bash, bash reads all of it before
# running any of it, so a command that reads standard input (such as docker compose exec) cannot swallow the rest of
# the script, and a partly downloaded script does nothing.
main() {
[ "$(id -u)" -eq 0 ] || fail "Please run as root (the DigitalOcean console already is)."

if ! command -v docker >/dev/null 2>&1 || ! docker compose version >/dev/null 2>&1; then
  say "Installing Docker (this takes a minute)"
  curl -fsSL https://get.docker.com | sh
fi

mkdir -p "$DIR/backups"
cd "$DIR"

if [ ! -f .env ]; then
  say "Creating private settings"
  (umask 077 && printf 'TS_HOSTNAME=\nTS_AUTHKEY=\nAPP_HOST=\n' > .env)
fi
chmod 600 .env
ensure_secrets
show_new_backup_password

# A copy run from a source checkout (deploy/selfhost/install.sh) uses the files beside it and the version already in
# .env. Everyone else gets a published release.
src=""
if [ -f "${BASH_SOURCE[0]:-}" ]; then
  src="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fi
if [ -n "$src" ] && [ "$src" != "$DIR" ] && [ -f "$src/docker-compose.yml" ] && [ -z "${LINCHPIN_RELEASE:-}" ]; then
  say "Using the setup files beside this script"
  for f in "${FILES[@]}"; do cp "$src/$f" "$f"; done
  chmod +x update.sh
  grep -q '^LINCHPIN_VERSION=.' .env || set_env LINCHPIN_VERSION latest
else
  release="${LINCHPIN_RELEASE:-$STAMPED_RELEASE}"
  case "$release" in
    __*) release="$(latest_release)" || fail "Could not find the newest Linchpin release. Check the internet connection and try again." ;;
  esac
  say "Fetching Linchpin $release setup files"
  fetch_release_files "$release" || fail "Could not download the setup files for $release, or they did not match the release checksums."
  set_env LINCHPIN_VERSION "${release#v}"
fi

# Already joined (APP_HOST known)? Tailscale state is in its volume; no key needed.
if ! grep -q '^APP_HOST=.\+' .env; then
  key="${TS_AUTHKEY:-}"
  while [[ "$key" != tskey-auth-* ]]; do
    printf 'Paste your Tailscale auth key (starts with tskey-auth-): '
    key="$(ask -s)"; echo
  done
  host="${TS_HOSTNAME:-}"
  if [ -z "$host" ]; then
    printf 'Server name [linchpin]: '
    host="$(ask)"
  fi
  host="$(printf '%s' "${host:-linchpin}" | tr 'A-Z' 'a-z' | tr -c 'a-z0-9-' '-' | sed 's/^-*//;s/-*$//')"
  set_env TS_HOSTNAME "$host"
  set_env TS_AUTHKEY "$key"
fi

# Off-site backup is optional. Keys go only into .env and are never printed.
OFFSITE_KEYS=(RESTIC_S3_REPOSITORY AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY)
valid_setting() { [[ -n "$1" && "$1" != *[[:space:]\|\&\\]* ]]; }

choose_offsite() {
  grep -q '^RESTIC_S3_REPOSITORY=.' .env && return 0 # already set up; keep it
  local mode="${LINCHPIN_OFFSITE:-}" repo="" bucket="" id="${AWS_ACCESS_KEY_ID:-}" secret="${AWS_SECRET_ACCESS_KEY:-}"
  if [ -z "$mode" ]; then
    if [ -n "${RESTIC_S3_REPOSITORY:-}" ]; then
      mode=s3
    elif have_tty; then
      echo
      echo "Off-site backup keeps an encrypted copy of your data outside this server, in case the server is lost."
      echo "  1) DigitalOcean Spaces in Toronto (recommended; see the guide for creating the bucket and key)"
      echo "  2) Another S3-compatible bucket (Amazon S3, Backblaze B2, ...)"
      echo "  3) Not now (you can run this installer again later)"
      printf 'Choose 1, 2 or 3 [3]: '
      case "$(ask)" in 1) mode=spaces ;; 2) mode=s3 ;; *) mode=none ;; esac
    else
      mode=none
    fi
  fi
  case "$mode" in
    spaces)
      bucket="${SPACES_BUCKET:-}"
      if [ -z "$bucket" ] && have_tty; then printf 'Spaces bucket name: '; bucket="$(ask)"; fi
      [[ "$bucket" =~ ^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$ ]] || fail "\"$bucket\" is not a valid bucket name. Run the installer again."
      repo="s3:${SPACES_REGION:-tor1}.digitaloceanspaces.com/$bucket"
      ;;
    s3)
      repo="${RESTIC_S3_REPOSITORY:-}"
      if [ -z "$repo" ] && have_tty; then printf 'Repository address (starts with s3:): '; repo="$(ask)"; fi
      [[ "$repo" == s3:?* ]] && valid_setting "$repo" || fail "The repository address must start with s3:, for example s3:s3.ca-central-1.amazonaws.com/your-bucket. Run the installer again."
      ;;
    none) return 0 ;;
    *) fail "LINCHPIN_OFFSITE must be spaces, s3 or none." ;;
  esac
  if [ -z "$id" ] && have_tty; then printf 'Access key ID: '; id="$(ask)"; fi
  if [ -z "$secret" ] && have_tty; then printf 'Secret key (not shown): '; secret="$(ask -s)"; echo; fi
  valid_setting "$id" && valid_setting "$secret" || fail "The access key ID and secret key are both needed. Run the installer again."
  set_env RESTIC_S3_REPOSITORY "$repo"
  set_env AWS_ACCESS_KEY_ID "$id"
  set_env AWS_SECRET_ACCESS_KEY "$secret"
}
choose_offsite

# Outgoing email is optional. The firm brings its own provider; the key goes only into .env and is never printed.
choose_email() {
  grep -q '^SMTP_HOST=.' .env && return 0 # already set up; keep it
  local mode="${LINCHPIN_EMAIL:-}" host="${SMTP_HOST:-}" port="${SMTP_PORT:-}" user="${SMTP_USERNAME:-}"
  local pass="${SMTP_PASSWORD:-}" from="${SMTP_FROM_EMAIL:-}" name="${SMTP_FROM_NAME:-}"
  if [ -z "$mode" ]; then
    if [ -n "$host" ]; then
      mode=smtp
    elif have_tty; then
      echo
      echo "Email lets Linchpin send password resets, invitations and reminders from your firm's address."
      echo "  1) Cloudflare Email Sending (recommended; see the guide's \"Email\" section for the token)"
      echo "  2) Another email provider (Microsoft 365, Google Workspace, Brevo, ...)"
      echo "  3) Not now (you can run this installer again later)"
      printf 'Choose 1, 2 or 3 [3]: '
      case "$(ask)" in 1) mode=cloudflare ;; 2) mode=smtp ;; *) mode=none ;; esac
    else
      mode=none
    fi
  fi
  case "$mode" in
    cloudflare) host=smtp.mx.cloudflare.net port=465 user=api_token ;;
    smtp)
      if [ -z "$host" ] && have_tty; then printf 'SMTP server (for example smtp.office365.com): '; host="$(ask)"; fi
      if [ -z "$port" ] && have_tty; then printf 'Port [587]: '; port="$(ask)"; fi
      port="${port:-587}"
      if [ -z "$user" ] && have_tty; then printf 'Username: '; user="$(ask)"; fi
      ;;
    none) return 0 ;;
    *) fail "LINCHPIN_EMAIL must be cloudflare, smtp or none." ;;
  esac
  if [ -z "$pass" ] && have_tty; then
    if [ "$mode" = cloudflare ]; then printf 'Cloudflare API token (not shown): '; else printf 'Password (not shown): '; fi
    pass="$(ask -s)"; echo
  fi
  if [ -z "$from" ] && have_tty; then printf 'Send from address (for example billing@yourfirm.ca): '; from="$(ask)"; fi
  if [ -z "$name" ] && have_tty; then printf 'Sender name [Linchpin]: '; name="$(ask)"; fi
  # Written single-quoted so Docker Compose reads them literally (a $ in a password stays a $).
  valid_setting "$host" && [[ "$port" =~ ^[0-9]+$ ]] && valid_setting "$user" && valid_setting "$pass" \
    && [[ "$host$user$pass" != *\'* ]] \
    || fail "The email server, port, username and password are all needed, without spaces or the characters ' | & \\. Run the installer again."
  [[ "$from" =~ ^[^@[:space:]\']+@[^@[:space:]\']+\.[^@[:space:]\']+$ ]] && valid_setting "$from" \
    || fail "\"$from\" is not an email address. Run the installer again."
  [[ "$name" != *[\'\|\&\\]* && "$name" != *[[:cntrl:]]* ]] \
    || fail "The sender name cannot contain ' | & \\ or line breaks. Run the installer again."
  set_env SMTP_HOST "'$host'"
  set_env SMTP_PORT "$port"
  set_env SMTP_USERNAME "'$user'"
  set_env SMTP_PASSWORD "'$pass'"
  set_env SMTP_FROM_EMAIL "'$from'"
  set_env SMTP_FROM_NAME "'${name:-Linchpin}'"
}
choose_email
choose_network

say "Joining your Tailscale network"
docker compose up -d tailscale

domain=""
for _ in $(seq 1 60); do
  domain="$(docker compose exec -T tailscale tailscale status --json 2>/dev/null \
    | python3 -c 'import json,sys; d=json.load(sys.stdin); print((d.get("CertDomains") or [""])[0])' 2>/dev/null || true)"
  [ -n "$domain" ] && break
  sleep 2
done
if [ -z "$domain" ]; then
  docker compose logs --tail 20 tailscale >&2 || true
  fail "The server did not get a secure Tailscale address. Check that the auth key is valid and unused, and that MagicDNS and HTTPS Certificates are turned on under DNS in the Tailscale admin page. Then run this installer again."
fi

# The key is only needed to join once; Tailscale keeps its own state from here.
set_env TS_AUTHKEY ""
set_env APP_HOST "$domain"

say "Downloading and starting Linchpin (3–5 minutes)"
docker compose pull --quiet
docker compose up -d --wait --wait-timeout 600 \
  || { docker compose ps >&2; fail "Linchpin did not start. Send a screenshot of this screen to your support contact."; }

say "Checking backups"
check=0
docker compose exec -T backup linchpin-backup init || check=$?
if [ "$check" = 2 ]; then
  # The off-site bucket could not be opened. Remove its settings so nightly backups stay local and a new run of
  # the installer asks again, then still take the first local backup.
  for k in "${OFFSITE_KEYS[@]}"; do set_env "$k" ""; done
  docker compose up -d backup
  docker compose exec -T backup linchpin-backup run install || true
  fail "Linchpin is running at https://$domain, but the off-site backup could not be set up: the bucket did not accept this access key, or could not be reached. Backups are kept on this server only. Check the bucket name, region and key (Read/Write/Delete on that bucket), then run this installer again."
fi
[ "$check" = 0 ] || fail "Linchpin is running at https://$domain, but the encrypted backup on this server could not be created. Send a screenshot of this screen to your support contact."
docker compose exec -T backup linchpin-backup run install \
  || fail "Linchpin is running at https://$domain, but the first backup failed. Send a screenshot of this screen to your support contact."

say "Linchpin is ready: https://$domain"
echo "Open it on a device signed in to Tailscale and create the owner account right away."
echo "Encrypted backups run every night into $DIR/backups. Keep $DIR/.env safe too: it holds the keys for your data."
if ! grep -q '^RESTIC_S3_REPOSITORY=.' .env; then
  printf '\n\033[1;33mWARNING:\033[0m %s\n' "No off-site backup is set up. Every backup is on this server, so if the server is lost, your data is lost."
  echo "Set one up with the guide's \"Off-site backup\" section, then run this installer again."
fi
if ! grep -q '^SMTP_HOST=.' .env; then
  printf '\n\033[1;33mNOTE:\033[0m %s\n' "Email is not set up, so Linchpin cannot send password resets, invitations or reminders."
  echo "Set it up with the guide's \"Email\" section, then run this installer again."
fi
echo "To update later, see https://github.com/$REPO/blob/main/docs/SELF_HOSTING.md#updating"
}

main "$@"
