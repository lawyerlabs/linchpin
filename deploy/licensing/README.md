# Licensing authority deploy

Runs `cmd/licensing` with its own PostgreSQL behind the host's Cloudflare Tunnel. Separate compose project
(`linchpin-licensing`) with its own network (`172.31.252.0/24`), database and volume. Settings and endpoints:
[Licensing authority](../../docs/licensing-authority.md).

Run one replica only: rate limits are held in memory.

## One-time setup

Run these from the repository root. None of them print a secret.

1. Create the env file:

   ```bash
   (umask 077 && cp deploy/licensing/.env.example deploy/licensing/.env)
   ```

2. Build the image and write a signing key. `keygen` output goes straight into `.env`:

   ```bash
   f=deploy/licensing/.env
   set_env() { sed -i "/^$1=/d" "$f"; [ -z "$(tail -c1 "$f")" ] || echo >> "$f"; printf '%s=%s\n' "$1" "$2" >> "$f"; }
   docker build -f deploy/licensing/Dockerfile -t linchpin-licensing/authority .
   docker run --rm linchpin-licensing/authority keygen | while read -r line; do set_env "${line%%=*}" "${line#*=}"; done
   ```

   Copy `deploy/licensing/.env` to a password manager or another machine now. Losing the seed means every issued
   receipt must be reissued. Unlock receipts can be revoked only by rotating it.

3. Generate the other secrets (same shell, so `f` and `set_env` are still set):

   ```bash
   set_env LICENSING_DB_PASSWORD "$(openssl rand -hex 24)"
   set_env LINCHPIN_BILLING_EVENT_SECRET "$(openssl rand -base64 48 | tr -d '\n')"
   set_env LINCHPIN_LICENSING_CODE_PEPPER "$(openssl rand -base64 48 | tr -d '\n')"
   ```

4. Copy the Brevo SMTP values from the operator's env file (`$HOME/.env`, keys `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`,
   `SMTP_PASSWORD`, `SMTP_FROM`) without showing them. One pair of surrounding quotes is removed from each value:

   ```bash
   for k in HOST PORT USER PASSWORD FROM; do
     v=$(sed -n "s/^SMTP_$k=//p" "$HOME/.env" | tail -n 1 | sed 's/^["'\'']//;s/["'\'']$//')
     set_env "LINCHPIN_LICENSING_SMTP_$k" "$v"
   done
   ```

   Port 587 uses `LINCHPIN_LICENSING_SMTP_TLS=starttls`. Use `implicit` only on port 465.

5. Add a public hostname to the tunnel (Cloudflare Zero Trust, **Networks > Tunnels**):

   | Hostname | Path | Service |
   |----------|------|---------|
   | *licensing hostname* | *(empty)* | `http://172.31.252.10:8091` |

   This assumes `cloudflared` runs on the host network, so it connects from the bridge gateway `172.31.252.1`, the only
   address trusted to set `X-Forwarded-For`. If `cloudflared` runs elsewhere, set
   `LINCHPIN_LICENSING_TRUSTED_PROXY_CIDRS` to its own address as a `/32`.

## Run

```bash
docker compose -f deploy/licensing/docker-compose.yml --env-file deploy/licensing/.env up -d --build
docker compose -p linchpin-licensing logs -f licensing
```

The service creates its schema on start. The `backup` service dumps the database daily to `deploy/licensing/backups`
(kept 30 days; `BACKUP_RETENTION_DAYS` changes it). The dumps hold grants and leads (personal data), so copy them to
encrypted off-machine storage and keep them out of git. They are written as root with owner-only permissions, so
the copy job must run as root (for example `sudo`). `docker compose -p linchpin-licensing ps` shows `healthy` when
the service answers and its database is up.

## Installs

Official release images (built with `-tags "official ee"`) always use the official authority
(`https://licensing.lawyerxlabs.com`) and its public key built into the API, and refuse to start if either value below
is set. They include the assistant, locked until email unlock, and Finance (Beta), locked until a paid grant. Only test
and developer builds (without the `official` tag) may point at another authority, by setting both values; setting just
one stops startup:

```text
LINCHPIN_LICENSING_URL=https://<licensing hostname>
LINCHPIN_LICENSING_PUBLIC_KEY=<LINCHPIN_LICENSING_PUBLIC_KEY from deploy/licensing/.env>
```

Rotating the official signing key needs a release that updates `modules.DefaultLicensingPublicKey`; installs on older
releases reject receipts signed with the new key.

## Email code apps

Register each app that uses `/v1/codes/*` ([contract](../../docs/licensing-authority.md#email-codes-for-other-apps)).
Verify the `--from` domain in Brevo first. The key is printed once, so write it straight into the app's secret store
rather than the terminal, for example:

```bash
docker compose -p linchpin-licensing exec -T licensing /app/licensing app add my-app \
  --name "My App" --from "My App <codes@my-app.example>" --subject "Your My App code" --consent signup-v1 \
  > my-app.key && chmod 600 my-app.key
```

`my-app.key` holds `CODE_APP_KEY=<key>`. Move it into the app's secret store (for example as `CODE_APP_KEY`) and
delete the file. Omit `--consent` if the app should not record leads.

- `app rotate my-app` prints a new key and the old one stops working at once; deploy the new key right after.
- `app disable my-app` cuts the app off; `app list` shows apps without keys.

## Verify

Use a test mailbox you control. Each request body needs real UUIDs for `installation` and `workspace`.

- `POST /v1/unlock/start` returns 202 for any well-formed email, known or not; 400 for bad input.
- The code email arrives; `POST /v1/unlock/confirm` with it returns a receipt.
- Send more than 10 starts from one client: it gets 429 while a second client (another network) still gets 202.
  If both get 429, the trusted proxy CIDR is wrong and every visitor shares `cloudflared`'s limit.
- `docker compose -p linchpin-licensing logs licensing` contains no email addresses.
