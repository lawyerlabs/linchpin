# E-sign module through a per-firm Documenso: plan

**Decision:** [ADR-016](../adr-016-esign.md)
**Date:** 2026-12-11

## Scope

- `ee/esign` module, paid entitlement.
- Send a PDF from a matter's Files to signers through the firm's Documenso; poll; file the signed PDF and audit
  certificate back to the matter.
- Optional Documenso service in the self-host stack, and a firm-owned public signing edge.

## Out of scope

- Hosted Linchpin.
- Webhooks, embedded signing, Documenso's editor.
- DOCX upload until Gotenberg exists (ADR-011 is not built; no Gotenberg service or code is in the repo today).
- Changes to the runtime plugin system.
- draftxspace licence.

## Starting point (checked 2026-12-11)

- Modules can declare scheduled jobs (`moduleapi.Job`, run per active firm by `cmd/api/module_jobs.go`). The poll job
  needs no new scheduler.
- `ee/calendar` is the nearest pattern: module descriptor, tenant migrations, entitlement, boundary test.
- `ee/` modules may import allowlisted core `internal/` packages (ADR-005 amendment 2026-12-07). E-sign needs
  `internal/credentials` (firm token) and `internal/documents` (read and store matter files).
- Tenant credentials exist (`internal/credentials`: `Put`, `List`, `Acknowledge`, providers from a source).
- Self-host stack: `deploy/selfhost/docker-compose.yml`, Tailscale userspace with `serve.json` on 443 and 8443, no
  published ports.

## Order and dependencies

```
0 spike ──▶ 1 docs ──▶ 2 module skeleton ──▶ 3 send ──▶ 4 poll + file back ──▶ 5 UI
                    └▶ 6 self-host Documenso ──▶ 7 signing edge ──▶ 8 end-to-end proof
```

Phases 2–5 (Go and UI) and 6–7 (deploy) run in parallel after phase 1. Phase 8 needs both tracks.

## Phases

Each code phase is one PR against `dev` (or the previous PR until it merges) and passes `make test`, the ee build and
the ADR-005 boundary checks.

### 0. Spike: prove Documenso before writing code (throwaway, no PR) — **done**

Result: [spike note](2026-12-11-esign-spike.md). Passed. Changes to later phases: phase 4 deletes nothing in Documenso
(completed envelopes only soft-delete; Documenso keeps them as client data); phase 3 sends the signing email from Linchpin; phase 6 scripts account setup through the web auth endpoints, then disables
signup; phase 7 allow-list must check every procedure in batched tRPC URLs.

Run the pinned Documenso image locally with its own Postgres and a self-signed `.p12`.

- Through the v2 API with one API token: create an envelope from a PDF, add a recipient and a signature field by
  page and coordinates, send, sign from the emailed link, download the signed PDF and the audit certificate, delete
  the envelope.
- Record the API calls and response fields the module needs, and whether signed PDF and certificate are separate
  downloads.
- From the browser's network log, list every path the signing page loads. This is the first draft of the edge
  allow-list.
- Check the signer sees the firm's team name and sender address, not Documenso's.

Accept: a written note in `docs/plans/` with the image digest, the call sequence, the route list and any surprises.
**Stop and revisit ADR-016 if** fields cannot be set through the API, the API token cannot do the whole cycle, or the
signing page needs dashboard or sign-in routes.

### 1. Docs

- ADR-016 updated with spike findings; README ADR row.
- Amend ADR-004 (consequences) and ADR-005 (runtime plugin row) to drop e-sign, as ADR-015 did for calendar.
- This plan.

Accept: reviewed and merged.

### 2. Module skeleton

- `ee/esign`: descriptor, entitlement, boundary test with allowlist (`internal/credentials`, `internal/documents`,
  plus whatever the descriptor needs).
- Credential provider `documenso`: fields `base_url` (non-secret, defaults to the in-stack address) and `api_token`
  (secret). Admin-only, write-only, with the ADR-007 egress acknowledgement.
- "Test connection" route that calls Documenso with the stored token.
- Tenant migration: `esign_envelopes` (id, matter_id, source_file_id, documenso_envelope_id, status, sent_by,
  sent_at, completed_at, signed_file_id, certificate_file_id, last_polled_at, last_error) and
  `esign_recipients` (envelope_id, name, email, order, status).

Accept: an entitled admin stores the token and Test connection succeeds against the spike instance; a non-entitled
firm sees no routes.

### 3. Send

- Route: send a matter file (PDF only) to one or more signers, with signature field positions, as the acting user.
- Checks: user can write to the matter; file belongs to the matter; signer emails valid; file is a PDF under the size
  limit.
- Upload to Documenso and create the envelope; distribute with `distributionMethod: NONE` and all
  `meta.emailSettings` off; email each signer's signing URL through the firm's email settings (new template). Store
  the row, audit `esign.sent` with user, matter and file.
- Before starting: confirm on a Documenso instance that those settings stop every Documenso email.
- Cancel route: cancel in Documenso, mark cancelled, audit.
- Documenso client is a small HTTP client in the module with fixed timeouts and a body limit. Tests use an
  `httptest` fake of the spike's recorded responses.

Accept: tests for access denied on a hidden matter, non-PDF rejected, Documenso error leaves no row and no audit,
cancel is idempotent.

### 4. Poll and file back

- `moduleapi.Job` every 5 minutes: for each pending envelope, read status from Documenso.
- On completion: download the signed PDF and certificate, store both in the matter's Files linked to the source, set
  `signed_file_id` and `certificate_file_id`, audit `esign.completed`. Idempotent: a rerun after a crash between
  download and status update does not store duplicate files.
- Rejected and expired map to their statuses. Errors go to `last_error`; one bad envelope does not stop the rest.
- No deletion in Documenso. Completed envelopes stay there as backed-up client data (ADR-016 §6).

Accept: tests for completion filed once across two runs, partial failure retried, Documenso down marks errors without
changing statuses.

### 5. UI

- Matter Files: "Send for signature" on PDFs. Dialog: signers, field placement on a page preview, Ontario scope
  notice (ADR-016 §7).
- Matter: signature status list (pending, completed, rejected, expired, cancelled) with links to signed files and
  Cancel.
- Settings: Documenso provider card (token, Test connection).

Accept: demo E2E sends, sees pending, and after a faked completion sees the signed file in Files. Keyboard-usable
dialog.

### 6. Self-host Documenso service

- Optional `documenso` service and database in `deploy/selfhost/docker-compose.yml`, pinned by digest in
  `images.env`; database on the existing Postgres server.
- Installer: ask whether to enable e-sign; accept the firm's `.p12` or generate a self-signed one with a warning;
  timestamp server; SMTP reuses the firm's settings; create the Documenso admin and team, and print the API token
  once for the admin to paste into Linchpin.
- Backups include the Documenso database. `update.sh` treats the Documenso image like the others.

Accept: fresh install with e-sign on brings Documenso up on the internal network only; backup and restore drill
covers it.

### 7. Signing edge

- `deploy/sign-edge/`: compose file with Tailscale (tagged `tag:sign-edge`) and Caddy, plus a Caddyfile with the
  allow-list from phase 0 and 404 for everything else.
- SELF_HOSTING.md section: rent the small server, add the DNS record, add the tailnet policy rule (only
  `tag:sign-edge` → firm server's Documenso port), set Documenso's public URL to `https://sign.<firm domain>`.
- A script that checks a deployed edge: signing paths load; dashboard, sign-in, sign-up, team settings and API
  return 404; from the edge, the Linchpin ports are unreachable.

Accept: the check script passes against a test edge; a port scan of the Linchpin server from outside shows nothing.

### 8. End-to-end proof

On a real self-host install with edge and firm domain: send a retainer from a matter, sign it on a phone over mobile
data, confirm the signed PDF and certificate reach the matter's Files within 10 minutes with the lawyer recorded as
sender (ADR-016 success measure). Update ADR-016 status.

## Risks

| Risk | Effect | Handling |
|---|---|---|
| v2 API cannot place fields or needs dashboard steps | Send flow breaks | Phase 0 gate before any code |
| Signing page needs routes that also expose dashboard or sign-in | Edge allow-list leaks admin surface | Phase 0 route list; stop and revisit if they overlap |
| Documenso upgrade changes routes or API | Edge breaks or leaks | Pinned digest; edge check script runs on every Documenso bump |
| Missing tailnet policy rule | Compromised edge reaches the whole tailnet | Check script tests reachability; SELF_HOSTING.md makes the rule a required step |
| Firms without a domain or technical help | Cannot enable e-sign | Accepted for v1; revisit Funnel fallback if it blocks adoption |
| DOCX needed before ADR-011 ships | Lawyers convert by hand | PDF-only in v1; DOCX follows Gotenberg |
| Self-signed certificate warning in Adobe | Clients question validity | Installer explains; firms can supply a CA certificate |

## Open questions

- Who places signature fields when a lawyer skips placement: a default last-page block, or required placement?
- Confirm the *Electronic Commerce Act* exclusions before the scope notice ships.
