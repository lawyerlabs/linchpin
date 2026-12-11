# E-sign spike: Documenso v2 API and signer routes

**For:** [ADR-016](../adr-016-esign.md), [plan](2026-12-11-esign-module.md) phase 0
**Date:** 2026-12-11
**Result:** Pass. No stop condition hit. Four findings change the plan (see end).

## Setup

- Image `documenso/documenso:v2.22.0`, digest
  `sha256:f9976d2142d34ee89506e161b0a5ec859a0c327f3fe0a398b46d3941fc8dd35e`. (v2.23.0 was released the same day; not
  tested.)
- Own `postgres:16-alpine` database, Mailpit for SMTP, self-signed `.p12` (RSA 2048) mounted at
  `/opt/documenso/cert.p12`. `/api/health` reports database and certificate `ok`.
- Ports bound to `127.0.0.1` only. Throwaway; torn down after the spike.

## Account and token (no API for this)

There is no API to create the account, team or token. The steps that worked, all through the web auth endpoints:

1. `GET /api/auth/csrf` → `csrfToken` (cookie domain is the public host; use that host, not `127.0.0.1`).
2. `POST /api/auth/email-password/signup` `{name, email, password, csrfToken}` → 201. Creates the user, a personal
   organisation and a team.
3. `POST /api/auth/email-password/verify-email` `{token, csrfToken}` with the token from the email.
4. `POST /api/auth/email-password/authorize` `{email, password, csrfToken}` → session cookie.
5. `POST /api/trpc/apiToken.create?batch=1` with `x-team-id` and
   `{"0":{"json":{"teamId":N,"tokenName":"linchpin","expirationDate":null}}}` → `api_…` token.

An interrupted signup left a user with no organisation and no team, so it could never get a token. A second clean
signup worked. Setting `emailVerified` in the database does not create the team.

With `NEXT_PUBLIC_DISABLE_SIGNUP=true`, `/signup` redirects and the signup API returns `SIGNUP_DISABLED`. So the
installer must create the account **before** disabling signup, or the admin does steps 1–5 once in a browser.

## API cycle (token in the `Authorization` header, no `Bearer` prefix)

| Step | Call | Result |
|---|---|---|
| Create | `POST /api/v2/envelope/create`, multipart: `payload` (JSON) + `files` (PDF) | `{"id":"envelope_…"}`, status `DRAFT` |
| Send | `POST /api/v2/envelope/distribute` `{envelopeId, meta:{subject, message}}` | Each recipient's `signingUrl` and `token`; email sent. `meta.distributionMethod:"NONE"` skips the email |
| Status | `GET /api/v2/envelope/{id}` | `status`: `DRAFT`, `PENDING`, `COMPLETED`, `REJECTED`, `CANCELLED`; per-recipient `signingStatus` and `rejectionReason`; `completedAt` |
| Signed PDF | `GET /api/v2/envelope/item/{itemId}/download?version=signed` | PDF with a CAdES detached signature (`ETSI.CAdES.detached`, "Signed by Documenso") and the certificate page appended |
| Certificate | `GET /api/v2/envelope/{id}/certificate/download` | 1-page PDF: signer, email, auth level, IP, device, sent/viewed/signed times |
| Audit log | `GET /api/v2/envelope/{id}/audit-log/download` | 4-page PDF of every event |
| Cancel | `POST /api/v2/envelope/cancel` `{envelopeId}` | `CANCELLED`; signer page shows cancelled. A second cancel returns 400 ("Only pending documents can be cancelled") |
| Delete | `POST /api/v2/envelope/delete` `{envelopeId}` | Draft and pending: hard delete. **Completed: soft delete only** (see finding 2) |

- Recipients and fields go in the create payload. One call places the file, the signer and the signature field.
- Field placement: `page` plus `positionX`, `positionY`, `width`, `height` as **percent of the page** (0–100).
  The field rendered where placed.
- `externalId` (max 255) takes our reference, e.g. `linchpin:<tenant>:<matter>:<file>`, and comes back on GET.
- Recipient roles: `SIGNER`, `APPROVER`, `VIEWER`, `CC`, `ASSISTANT`, with `signingOrder`.
- Email arrives from the configured SMTP name and address ("Spike Law LLP"). The subject and message come from
  `meta`.

## Signer routes (the edge allow-list)

Captured from a headless Chrome session at phone size, signing, downloading and rejecting; cross-checked against the
procedures the client bundle calls on the signing pages.

**Pages and static files (GET):**

```
/sign/{token}
/sign/{token}/complete
/sign/{token}/rejected
/assets/*
/fonts/*
/favicon-32x32.png
/__manifest
```

**API (exact):**

```
GET  /api/auth/session-json
GET  /api/files/token/{token}/…            (document PDF for the signer)
GET  /api/trpc/envelope.attachment.find
GET  /api/trpc/envelope.signingStatus
GET  /api/trpc/envelope.item.getManyByToken     (signer's "Download PDF")
POST /api/trpc/envelope.field.sign
POST /api/trpc/field.signFieldWithToken         (v1 signing page; in bundle)
POST /api/trpc/field.removeSignedFieldWithToken (clear a field; in bundle)
POST /api/trpc/recipient.completeDocumentWithToken
POST /api/trpc/recipient.rejectDocumentWithToken
```

`field.signFieldWithToken` and `field.removeSignedFieldWithToken` come from the client bundle, not the capture. The
spike did not trigger them. Keep them in the list until a real install shows they are unused.

**Block (seen reachable without a session):** `/signin` (200), `/signup` (200 until disabled),
`/api/v2/openapi.json` (200), everything under `/api/v1`, `/api/v2`, `/api/auth/*` except `session-json`, and every
other tRPC procedure.

## Findings that change the plan

1. **tRPC batching defeats a path allow-list.** tRPC accepts several procedures in one URL:
   `/api/trpc/envelope.signingStatus,apiToken.getMany?batch=1`. With a dashboard session cookie, the admin procedure
   inside that URL returned data. A prefix rule like `/api/trpc/envelope.signingStatus*` would pass it. The edge
   must split the procedure list on commas and allow the request only if **every** name is in the list. A plain path
   match is not enough. This is the main security item for phase 7, and it needs a test.
2. **Completed envelopes cannot be removed through the API.** Delete on a completed envelope only sets `deletedAt`. The
   envelope still returns on GET and the signed PDF still downloads. No job purges them. ADR-016 §6's "delete after
   90 days" does not remove the data. Options: accept that Documenso keeps completed documents (and back it up as
   client data), or purge with SQL against Documenso's database, which ties us to its schema. Needs a decision before
   phase 4.
3. **Branding.** Signing emails carry "This document was sent using Documenso" with Documenso Inc.'s postal address.
   The signing page shows the Documenso logo. With signup disabled, the "Create your account" prompt on the completion
   page is gone. **Resolved without a paid licence or a fork** (follow-up check below).
4. **Account setup has no API, and signup must be disabled after it** (see above). Phase 6 scripts steps 1–5, then
   restarts Documenso with signup disabled.

## Follow-up: branding check

Run on the same v2.22.0 image, self-host (billing disabled), no licence:

1. `team.settings.update` (tRPC, session cookie, `x-team-id`) with `brandingEnabled: true`, `brandingUrl`,
   `brandingCompanyDetails`: accepted.
2. `team.settings.updateBrandingLogo` (multipart, PNG): accepted. The claim check on logos only runs when billing is on.
3. With branding on, Documenso's emails showed the firm logo and company details and dropped Documenso Inc.'s address,
   but still said "This document was sent using Documenso".
4. Setting `{"hidePoweredBy": true}` in the organisation's `OrganisationClaim.flags` (SQL; the admin Claims page also
   works) removed that line. Emails then had no Documenso mention.
5. The signing page (phone and desktop, Playwright) showed the firm logo from `/api/branding/logo/team/<id>`, no
   Documenso text and no "Powered by".

Phase 6 adds steps 1, 2 and 4 to account setup, before signup is disabled. Linchpin still sends the signing email
itself; this only matters if a firm turns Documenso's emails back on.

## Other notes

- `DOCUMENSO_DISABLE_TELEMETRY=true` turns off the install-ID telemetry it logs at startup. Set it.
- License log at startup: `Derived Status: NOT_FOUND`, no enterprise flags. Community features only.
- Default upload transport is the database: PDFs live in Documenso's Postgres. Its database must be in the backup set.
- Database size after six small envelopes: 13 MB.
- The signer page loads about 214 asset files. Expect a few MB per first visit.

## Follow-up: Documenso email switches (same image, fresh install)

Four envelopes, each with two signers, `distributionMethod: NONE`, Mailpit cleared first:

| Envelope | `meta.emailSettings` | Action | Emails received |
|---|---|---|---|
| control | defaults (all true) | both signers sign | 1: owner "Signing Complete!" with the Documenso footer |
| off | all nine flags false | both signers sign | 0 |
| off | all nine flags false | one signer rejects | 0 |
| off | all nine flags false | owner cancels | 0 |

The settings go in `meta.emailSettings` on both `envelope/create` and `envelope/distribute`, and GET returns them. The
email jobs (`send.recipient.signed.email`, `send.document.completed.emails`, `send.signing.rejected.emails`,
`send.document.cancelled.emails`, `send.document.pending.email`) still run and complete; they send nothing.
`distributionMethod: NONE` alone stops signer emails but not the owner's completion email, so set every flag false.
Two-signer envelopes completed normally.

## Not checked

- A real phone over mobile data (headless Chrome at phone size only).
- Adobe Reader's view of the signature (self-signed, so expected "unverified").
- A timestamp server (`NEXT_PRIVATE_SIGNING_TIMESTAMP_AUTHORITY`).
- DOCX upload (v1 is PDF-only).
- Signing order.
- Recipient expiry (`expire-recipients-sweep` job exists).
