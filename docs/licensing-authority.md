# Licensing authority

`cmd/licensing` signs module receipts. It runs behind the operator's TLS proxy and is not part of a self-hosted install.
Generate a signing key with `licensing keygen`; installations get the printed public key.
Container image, compose file and setup steps: [`deploy/licensing`](../deploy/licensing/README.md).

Installs use the official authority: its URL and public key are built into the API. Official release images (the
`official` build tag) always use it and refuse to start if `LINCHPIN_LICENSING_URL` or `LINCHPIN_LICENSING_PUBLIC_KEY`
is set; only test and developer builds accept the override (both or neither). Release images are built with
`official ee`: they include the assistant, locked until email unlock, and Finance (Beta), locked until a paid grant.
Each install generates and stores its installation ID on first start. `LINCHPIN_INSTALLATION_TOKEN` is optional;
without it the install never calls `/v1/check`, so only the email unlock works and paid modules such as Finance stay
locked. Every installed licensed module needs a verified receipt.

## Endpoints

| Route | Purpose |
|---|---|
| `POST /v1/events` | Signed billing events that set a paid grant. |
| `POST /v1/check` | Installation check-in. Returns a receipt valid for at most one hour. |
| `POST /v1/unlock/start` | `{installation, workspace, email}`. Emails a 6-digit code valid for 10 minutes. Answers 202 with the same body whether or not the email is known. 400 on bad input, 429 when a rate limit trips, 502 when sending fails, 503 when SMTP is not configured. |
| `POST /v1/unlock/confirm` | `{installation, workspace, email, code}`. Records the lead and returns a never-expiring receipt for the `assistant` module. A wrong, expired, used or locked code (5 wrong attempts) returns 403. |

Unlock rate limits are per client IP (IPv6 grouped by /64), per email, and a global cap of 30 codes a minute. They are
held in memory, so run one instance.

## Email codes for other apps

Other apps (any language) can have the authority email a one-time 6-digit code and verify it, for login codes,
sign-ups or feature unlocks. Each registered app has its own sender, subject, display name and optional consent label.
Codes use the same store, hashing, 10-minute expiry and 5-attempt lock as unlock, and are scoped to (app, `ref`,
email): a code issued for one app or ref never verifies for another.

Every request sends `Authorization: Bearer <app key>`. A missing, unknown, rotated or disabled key gets 401 with no
detail.

| Route | Body | Answers |
|---|---|---|
| `POST /v1/codes/start` | `{"email": "...", "ref": "..."}` | 202 `{"status":"code_sent"}` for any well-formed email, known or not. 400 bad input, 429 rate limit, 502 send failed, 503 SMTP not configured. |
| `POST /v1/codes/verify` | `{"email": "...", "ref": "...", "code": "123456"}` | 200 `{"verified":true,"email":"<lower-cased>","ref":"..."}` and the code is used up. 403 `{"verified":false}` for a wrong, expired, used or locked code (one answer for all). 400 bad input, 429 rate limit. |

- `ref` is optional and opaque, at most 128 bytes: the app's own context, for example a user or sign-up id. Verify
  with the same `ref` used at start. The authority never interprets it.
- The email is sent from the app's `from` address with its subject and a short plain-text body naming the code, its
  10-minute expiry and the app's display name. The sender domain must be verified in Brevo, or Brevo rejects the mail
  (502).
- Limits: per app, per email (3, then one every 10 minutes) and per client IP (10, then one every 6 minutes) on start;
  per app and IP on verify (20, then one every 6 seconds). Start also spends from the global cap of 30 codes a
  minute shared with unlock, which protects the Brevo quota.
- A verified code records a lead in `code_leads` (app, email, ref, time, consent) only when the app has a consent
  label. Without one nothing is kept after verification.
- Logs name the app id and error class only, never emails, codes, refs or keys.

### Register an app

The licensing binary manages apps against `LINCHPIN_LICENSING_DATABASE_URL`:

```bash
licensing app add <id> --name "<display name>" --from "Name <codes@example.com>" --subject "<subject>" [--consent <label>]
licensing app rotate <id>    # new key; the old one stops working at once
licensing app disable <id>
licensing app list           # never shows keys
```

`<id>` is 2 to 40 characters of `a-z`, `0-9` and `-`. `add` and `rotate` print one line, `CODE_APP_KEY=<key>`, and only
store its SHA-256; the key cannot be shown again. Bump the consent label when the app's privacy wording changes.
Server commands: [deploy/licensing](../deploy/licensing/README.md#email-code-apps).

## Environment

| Variable | Required | Meaning |
|---|---|---|
| `LINCHPIN_LICENSING_SIGNING_SEED` | yes | Base64 Ed25519 seed from `licensing keygen`. |
| `LINCHPIN_BILLING_EVENT_SECRET` | yes | Random secret, at least 32 bytes, that signs billing events. |
| `LINCHPIN_LICENSING_DATABASE_URL` | yes | PostgreSQL URL for grants, email codes, registered apps and leads. |
| `LINCHPIN_LICENSING_LISTEN` | no | Listen address. Default `127.0.0.1:8091`; the container image sets `0.0.0.0:8091`. |
| `LINCHPIN_LICENSING_TRUSTED_PROXY_CIDRS` | no | Comma-separated CIDRs of proxies allowed to set `X-Forwarded-For` or `X-Real-IP`. Empty trusts none. |
| `LINCHPIN_LICENSING_SMTP_HOST` | for unlock and codes | SMTP server. Unset turns email unlock and app codes off. |
| `LINCHPIN_LICENSING_SMTP_PORT` | no | Default `587`. |
| `LINCHPIN_LICENSING_SMTP_USER` | no | SMTP login. |
| `LINCHPIN_LICENSING_SMTP_PASSWORD` | no | SMTP password. |
| `LINCHPIN_LICENSING_SMTP_FROM` | with host | Sender, `address` or `Name <address>`. |
| `LINCHPIN_LICENSING_SMTP_TLS` | no | `starttls` (default; any port but 465) or `implicit` (port 465). TLS is always required. |
| `LINCHPIN_LICENSING_CODE_PEPPER` | with host | Base64 of at least 32 random bytes, mixed into every stored code hash. The service will not start with SMTP set and no pepper. |

The authority reads only these prefixed names, never an app's `SMTP_*` variables.

### Client IPs behind a proxy

The client IP comes from the TCP peer unless the peer is in `LINCHPIN_LICENSING_TRUSTED_PROXY_CIDRS`. Then the service
walks `X-Forwarded-For` from the right and takes the first untrusted address, or falls back to `X-Real-IP`. It does not
read `CF-Connecting-IP`. Behind a Cloudflare Tunnel, set the CIDR to the address `cloudflared` connects from (for example
its container address or `127.0.0.1/32`). Cloudflare appends the visitor's address to `X-Forwarded-For`, so that address
is used. If the CIDR is unset, every request appears to come from `cloudflared` and shares one per-IP limit.

Trust only `cloudflared`'s own address (a `/32`), never a whole Docker network range: any host inside a trusted CIDR can
forge `X-Forwarded-For`. Keep the listen port reachable only by `cloudflared`.

### Brevo SMTP

Brevo's relay is `smtp-relay.brevo.com` on port 587 with STARTTLS. Map the operator's values like this:

| Brevo value | Licensing variable |
|---|---|
| `SMTP_HOST` (`smtp-relay.brevo.com`) | `LINCHPIN_LICENSING_SMTP_HOST` |
| `SMTP_PORT` (`587`) | `LINCHPIN_LICENSING_SMTP_PORT`, or leave unset |
| `SMTP_USER` | `LINCHPIN_LICENSING_SMTP_USER` |
| `SMTP_PASSWORD` (SMTP key) | `LINCHPIN_LICENSING_SMTP_PASSWORD` |
| `SMTP_FROM` (a verified Brevo sender) | `LINCHPIN_LICENSING_SMTP_FROM` |
| `SMTP_SECURE` | `LINCHPIN_LICENSING_SMTP_TLS`: `starttls` (or unset) for 587, `implicit` only for 465 |

## Leads

A confirmed unlock stores the email, installation, workspace, confirmation time, `source` and a `consent` version
(`unlock-v1`). Bump the version in `cmd/licensing/unlock.go` whenever the unlock form's privacy wording changes. Leads are
not deleted automatically.
