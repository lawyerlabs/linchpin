# Licensing authority

The licensing authority signs module receipts. It is a hosted service, not part of a self-hosted install. Its source,
deploy files and operator guide are in the private `lawyerlabs/shared` repository (`layer-licence/`). This page is the
part installs depend on. The receipt format both sides share is [`pkg/license`](../pkg/license).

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
held in memory, so the authority runs as a single instance.

## What an email unlock stores

A confirmed unlock stores the email, installation, workspace, confirmation time, where the unlock came from, and the
version of the privacy wording shown on the unlock form. These records are not deleted automatically.
