# Self-host service ownership and runtime invariants

This records the current self-host stack and a proposed ownership boundary for a Kamal pilot. It does not record an approved migration plan. Citations are `file:line`. `compose` means `deploy/selfhost/docker-compose.yml`, `serve` means `deploy/selfhost/serve.json`, `install` means `deploy/selfhost/install.sh`, and `update` means `deploy/selfhost/update.sh`. The Compose project name is `linchpin` (compose:9).

## 1. Services

| Service | Image | Pilot owner | Networks | Published ports | Volumes / mounts | depends_on | Healthcheck | Restart |
|---|---|---|---|---|---|---|---|---|
| tailscale | `tailscale/tailscale:stable` (compose:13) | Compose | `default`, fixed IP `<prefix>.10` (compose:24-26) | none | `tailscale_state:/var/lib/tailscale`, `./serve.json:/config/serve.json:ro` (compose:21-23) | none | none | `unless-stopped` (compose:27) |
| db | `postgres:16-alpine` (compose:30) | Compose | `default` (implicit) | none | `postgres_data:/var/lib/postgresql/data` (compose:35-36) | none | `pg_isready -U linchpin -d linchpin` every 5s, 10 retries (compose:37-41) | `unless-stopped` (compose:42) |
| migrate | `LINCHPIN_API_IMAGE`, or the api image at `LINCHPIN_VERSION` (compose:45) | Compose today. Kamal candidate as a pre-deploy step, see Q3 | `default` (implicit) | none | none | `db` healthy (compose:47-48) | none (one-shot `/app/migrate ... up`, compose:46) | `"no"` (compose:49) |
| api | same image expression as migrate (compose:52) | **Kamal candidate** | `default` (implicit) | none | `documents:/app/data/documents`, `backup_status:/backup-status:ro` (compose:86-88) | `migrate` completed successfully (compose:89-90) | `wget --spider http://localhost:8080/health`, 10s, 5 retries (compose:91-95) | `unless-stopped` (compose:96) |
| frontend | `LINCHPIN_FRONTEND_IMAGE`, or the frontend image at `LINCHPIN_VERSION` (compose:99) | **Kamal candidate** | `default` (implicit) | none | none | `api` healthy (compose:105-106) | `wget --spider http://127.0.0.1:3000/`, 10s, 5 retries (compose:107-111) | `unless-stopped` (compose:112) |
| backup | `LINCHPIN_BACKUP_IMAGE`, or the backup image at `LINCHPIN_VERSION` (compose:118) | Compose | `default` (implicit) | none | `./backups:/backups`, `documents:/documents:ro`, `.:/settings:ro`, `backup_status:/status`, `backup_cache:/cache` (compose:133-138) | `db` healthy (compose:139-140) | none | `unless-stopped` (compose:141) |

No service declares `ports:`. The stack header says so explicitly (compose:7-8).

## 2. Volumes and bind mounts

Named volumes are declared at compose:149-154. Bind mounts are relative to the install directory (`/opt/linchpin`, compose:2).

| Name | Kind | Purpose | Owner | Survives app update | Consumers |
|---|---|---|---|---|---|
| `postgres_data` | named | Postgres data directory | Compose | **Yes** | db rw (compose:36) |
| `tailscale_state` | named | Tailnet identity. Rejoining needs no key after the first join (install:161-162, install:294) | Compose | **Yes** | tailscale rw (compose:22) |
| `documents` | named | Uploaded files. "Must outlive the container" (compose:85) | Compose | **Yes** | api rw at `/app/data/documents` (compose:87, `DOCUMENTS_DIR` compose:65); backup ro (compose:134) |
| `backup_status` | named | Backup health JSON | Compose | **Yes** | backup rw at `/status` (compose:137); api ro at `/backup-status` (compose:88, compose:72) |
| `backup_cache` | named | Restic cache | Compose | Should, but it is rebuildable (see Q6) | backup (compose:138) |
| `./serve.json` | bind, ro | Tailscale Serve routing | Compose / installer | **Yes** | tailscale (compose:23) |
| `./backups` | bind | Database dumps and the local restic repository (compose:114-116) | Compose | **Yes** | backup (compose:133) |
| `.` (install dir) | bind, ro | Gives backup access to `.env`, which holds `CREDENTIALS_MASTER_KEY` (compose:135-136) | Compose / installer | **Yes** | backup (compose:136) |

## 3. Network

- There is one network, Compose `default`, with IPAM subnet `${LINCHPIN_NETWORK_PREFIX:-172.30.209}.0/24` (compose:143-147).
- `LINCHPIN_NETWORK_PREFIX` is written to `.env` once by `choose_network`, which picks a /24 free of existing Docker networks and routes (install:95-116). Older installs that already have `APP_HOST` are pinned to `172.30.209` (install:99).
- Tailscale has the fixed address `<prefix>.10` (compose:26).
- The api trusts `X-Forwarded-For` only from `TRUSTED_PROXY_CIDRS=<prefix>.10/32` (compose:63-64). If the Tailscale IP changes, rate limiting and client IP attribution break.
- Service discovery is by Compose service name: `db` (compose:46, compose:54, compose:121), and `frontend` and `api` (serve:8, serve:11).

## 4. Tailscale routing

- Tailscale runs in userspace mode and loads `TS_SERVE_CONFIG=/config/serve.json` (compose:18-20).
- TCP 443 and 8443 terminate HTTPS (serve:2-5).
- `${TS_CERT_DOMAIN}:443` proxies `/` to `http://frontend:3000` (serve:7-9).
- `${TS_CERT_DOMAIN}:8443` proxies `/` to `http://api:8080` (serve:10-12).
- The public mapping is `https://APP_HOST` to frontend and `https://APP_HOST:8443` to api (compose:4-5).
- The following must not change: external ports 443 and 8443, the upstream DNS names `frontend` and `api` as resolved on this network, and the upstream ports 3000 and 8080. These ports must also match the api and frontend healthchecks (compose:92, compose:108) and `PUBLIC_API_URL` (compose:101).

## 5. Security- and routing-sensitive environment

Only names and sources are listed here. Values live in `/opt/linchpin/.env`.

| Variable | Consumer | Derived from | Line |
|---|---|---|---|
| `APP_HOST` | (source) | Tailscale cert domain, set by the installer | install:282-296 |
| `WEBAUTHN_RP_ID` | api | `APP_HOST`. Changing it invalidates passkeys | compose:69 |
| `WEBAUTHN_RP_ORIGINS` | api | `https://APP_HOST` | compose:70 |
| `ALLOWED_ORIGINS` | api | `https://APP_HOST` | compose:61 |
| `PUBLIC_API_URL` | frontend | `https://APP_HOST:8443` | compose:101 |
| `ORIGIN` | frontend | `https://APP_HOST` | compose:102 |
| `CREDENTIALS_MASTER_KEY` | api | `.env`. Generated by the installer when missing or empty (install:49). Existing values are not overwritten. See section 7 | compose:66-67 |
| `JWT_SECRET` | api | `.env`, required. Generated by the installer when missing or empty (install:47) | compose:60 |
| `BACKUP_STATUS_FILE` | api | fixed `/backup-status/status.json` | compose:71-72 |
| `TRUSTED_PROXY_CIDRS` | api | `<prefix>.10/32` | compose:64 |

`DB_PASSWORD` is related but outside the requested list. It is required by db (compose:33) and is embedded in the migrate, api, and backup connection settings (compose:46, compose:54, compose:124).

## 6. Invariants

Each invariant can be checked against the rendered config (`docker compose config`) or the running containers.

1. No service publishes a host port (compose:7-8; services span compose:11-141).
2. Network subnet = `${LINCHPIN_NETWORK_PREFIX}.0/24` (compose:147).
3. The Tailscale container IP = `${LINCHPIN_NETWORK_PREFIX}.10` (compose:26).
4. The api `TRUSTED_PROXY_CIDRS` = `${LINCHPIN_NETWORK_PREFIX}.10/32`, the same address as invariant 3 (compose:64).
5. `LINCHPIN_NETWORK_PREFIX` never changes after the first write (install:98).
6. Serve 443 goes to `frontend:3000` and 8443 goes to `api:8080` (serve:7-12).
7. The api serves `/health` on 8080 and the frontend serves on 3000 (compose:92, compose:108).
8. Migrate and api run the same image reference (compose:45, compose:52).
9. The api starts only after migrate exits 0 (compose:90). The frontend starts only after the api is healthy (compose:106).
10. The api mounts `documents` at `/app/data/documents` and `DOCUMENTS_DIR` points there (compose:65, compose:87).
11. The api mounts `backup_status` read-only at `/backup-status`, and `BACKUP_STATUS_FILE` is under it (compose:72, compose:88).
12. `WEBAUTHN_RP_ID` = `APP_HOST`, and `WEBAUTHN_RP_ORIGINS`, `ALLOWED_ORIGINS`, and `ORIGIN` = `https://APP_HOST` (compose:61, compose:69-70, compose:102).
13. `PUBLIC_API_URL` = `https://APP_HOST:8443` (compose:101).
14. `postgres_data`, `tailscale_state`, `documents`, and `backup_status` persist across application updates (compose:149-154, compose:85).
15. Backup reads `.env` through the `.:/settings:ro` bind (compose:136).
16. `JWT_SECRET` and `DB_PASSWORD` must be set, or Compose refuses to render (compose:33, compose:60).
17. `APP_ENV=production` and `SIGNUP_FIRST_USER_ONLY=true` are set on the api (compose:55 and compose:62 respectively).

## 7. Ownership boundary for the Kamal pilot (proposed)

The boundary below is a proposal for the Kamal pilot. Kamal ownership is not decided. The open decisions are in section 8.

**Proposed: Kamal may own**
- The api container: image, env from section 5, and the mounts in invariants 10-11.
- The frontend container: image and env from section 5.
- Running migrate with the same api image before the api swap (invariant 8). See Q3.

**Proposed: Kamal must not own or recreate**
- The `tailscale`, `db`, and `backup` services.
- The Compose `default` network, its subnet, and the `.10` reservation (invariants 2-5).
- The named volumes `postgres_data`, `tailscale_state`, `documents`, `backup_status`, and `backup_cache`.
- `serve.json`, `.env`, `./backups`, and the install directory.
- Any published host port, including Kamal's default proxy on 80/443 (invariant 1). See Q1.
- Secret generation, rotation, or regeneration.

**Secret ownership**
- Installer (`install.sh`, `ensure_secret` install:38-43, called from `ensure_secrets` install:137): sets `DB_PASSWORD`, `JWT_SECRET`, `CREDENTIALS_MASTER_KEY`, and `RESTIC_PASSWORD` only when missing or empty. It runs on every install and re-run, and never overwrites an existing value.
- Updater (`update.sh`): defined by PR #145 (open against `dev`, branch `feat/selfhost-phase1-hardening`). It is not on `origin/dev` or this branch, so this part depends on #145 landing. #145's updater does not generate secrets. Its preflight requires all four to be present and non-empty in `.env`, and fails otherwise. That check runs after the deploy lock and receipt are created, and before the setup-file download, the pre-update backup, and the restart. A failure there changes no release files, backups, or running services. The receipt records the failed step.
- Kamal must consume these values from `.env` and must not generate them.

## 8. Open questions (need a human decision)

- **Q1.** By default, Kamal fronts apps with kamal-proxy on host ports 80/443. That conflicts with invariant 1, and with Tailscale Serve already terminating TLS. Should the proxy be disabled, or kept internal-only on the `linchpin` network? Neither option is established in the repo.
- **Q2.** Serve resolves the upstreams by the DNS names `frontend` and `api` (serve:8, serve:11). Kamal names containers by app, role, and version. Must Kamal attach network aliases `frontend` and `api` on `linchpin_default`, or should `serve.json` change? This proposal keeps `serve.json` unchanged.
- **Q3.** Who owns migrate under Kamal: a Kamal hook/accessory, or Compose `run migrate` invoked by the runner? Right now Compose enforces it through `depends_on` (compose:90).
- **Q4.** The backup image tracks `LINCHPIN_VERSION` (compose:118). Should it be frozen or included in the release manifest? This is not resolved here.
- **Q5.** How does `${TS_CERT_DOMAIN}` get substituted in `serve.json`? It appears to be expanded by the tailscale image at runtime. This is not verifiable from the repo.
- **Q6.** Is `backup_cache` disposable? Nothing in the compose comments says so.
- **Q7.** Should the Compose project name `linchpin` (compose:9), and so the network name `linchpin_default`, be frozen as an invariant for Kamal to join?
