# ADR-016: E-signature through a per-firm Documenso

**Status:** Proposed. Not built.
**Date:** 2026-12-11
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-005](adr-005-module-contract.md), [ADR-007](adr-007-tenant-credentials.md), [ADR-011](adr-011-document-templates.md), [ADR-015](adr-015-calendar-module.md)
**Plan:** [E-sign module](plans/2026-12-11-esign-module.md)

## Context

Firms need clients to sign retainers, engagement letters, authorizations and releases. The documents already exist in
Linchpin: ADR-011 templates and draftxspace drafts end up in a matter's Files. Today the lawyer downloads the file,
signs it elsewhere and uploads the result.

ADR-004 and ADR-005 list e-sign as a runtime plugin. The plugin runtime cannot do this job yet:

- Plugins get no tenant credentials. ADR-007 describes the grant, but `internal/plugin` does not implement it.
- Plugins cannot write back to the host. The runtime environment (`internal/plugin/runtime_package.go`) carries no
  host-API token, and plugin permissions such as `storage:write` are not enforced anywhere.
- Plugin route bodies are capped at 1 MiB (`MaxRuntimeBodySize`). Signed PDFs are larger.
- Plugins have hooks but no scheduled jobs.

Self-hosted Linchpin runs only on the firm's tailnet and publishes no ports (`deploy/selfhost/docker-compose.yml`,
SELF_HOSTING.md). Clients who sign are outside the tailnet.

Open-source signing services considered: Documenso Community (AGPL-3), DocuSeal, OpenSign, docassemble.

## Decision

### 1. Documenso, unmodified, one per firm

Each self-hosted firm runs Documenso Community as an optional service in its own compose stack, with its own database
on the firm's Postgres server.

- Linchpin calls it over HTTP on the private Docker network. No Documenso package is imported into core or `ee/`, so
  AGPL obligations stay with the unmodified Documenso image.
- The Documenso image is pinned by version and digest with the rest of the release. The v2 envelopes API is new, so
  an upgrade is a tested change, not a floating tag.
- Documenso signs with the firm's own `.p12` certificate and a timestamp server. The installer accepts the firm's
  certificate or generates a self-signed one, and says plainly that a self-signed certificate shows as unverified in
  Adobe Reader.
- Hosted is out of scope. A hosted design must keep one Documenso per firm.

### 2. A paid `ee/esign` module, not a runtime plugin

E-sign is a first-party module under `ee/esign` (ADR-005, amendment 2026-12-07), gated by entitlement. It amends
ADR-004 and ADR-005: e-sign leaves the runtime plugin list, as calendar did in ADR-015.

The module owns the Documenso client, the envelope table (tenant migration) and the poll job. It reads matter files and
writes signed files only through the host's document services, so matter access checks, file events and audit stay in
core.

### 3. Credentials and identity

- One Documenso API token per firm, stored as a tenant credential (ADR-007). Only owners and admins set it.
- Lawyers never sign in to Documenso. There is no SSO.
- Documenso records the service account as sender. Linchpin records which user sent each envelope, for which matter
  and file, and audits send, cancel and completion.
- Linchpin sends the signing email itself, through the firm's email settings, so clients see the firm, not
  Documenso or Linchpin.

### 4. Flow

1. A user with write access to the matter picks a file in the matter's Files and chooses signers (name, email).
2. Linchpin uploads the PDF (`.docx` is converted with Gotenberg once ADR-011 ships; v1 is PDF-only) to Documenso as an envelope. Field
   placement happens in Linchpin's send dialog or uses Documenso's defaults; there is no Documenso editor.
3. Linchpin distributes the envelope with `distributionMethod: NONE`, takes each signer's signing URL from the
   response, and emails it through the firm's email settings. Documenso's own emails are switched off per envelope
   (all nine `meta.emailSettings` flags false; verified, see the spike note), so clients get no "sent using
   Documenso" footer. The signing page shows the firm's logo, not Documenso's: the installer sets team branding
   (logo, company details) and the `hidePoweredBy` claim flag on the unmodified image (verified, see the spike note).
   Signing is by link only. Embedded signing is out: clients do not use Linchpin, and
   Documenso places embedding on paid plans.
4. Every 5 minutes, the poll job checks envelopes that are not finished. On completion it saves the signed PDF and the
   audit certificate to the same matter's Files as new files, linked to the original.
5. A user can cancel a pending envelope. Rejected, expired and cancelled envelopes show their status on the matter.

No webhooks. Polling loses nothing when Linchpin or Documenso restarts, and it needs no unauthenticated route in core.
Webhooks can be added later as a speed-up, with polling kept as the safety net.

### 5. Public signing through a firm-owned edge

Signers reach Documenso through a small public server that the firm owns. The Linchpin server stays private.

```
Signer's browser ──HTTPS──▶ sign.<firm domain>  (edge: Caddy + Tailscale, tag:sign-edge)
                                  │  allow-listed signing routes only
                                  ▼  over the tailnet
                           Firm server: Documenso  (no public ports)
```

- The edge joins the firm's tailnet as `tag:sign-edge`. The tailnet policy lets that tag reach only the Documenso
  port on the firm server, and nothing reaches the edge from the tailnet except administration. This rule is the main
  control: without it a compromised edge reaches the whole tailnet.
- Caddy on the edge terminates HTTPS for the firm's domain with Let's Encrypt and forwards only the routes a signer
  needs (signing pages, their assets, the calls those pages make). Dashboard, sign-in, sign-up, team settings and the
  public API return 404. The list is in the [spike note](plans/2026-12-11-esign-spike.md), and a test asserts the
  blocked routes.
- Documenso's tRPC endpoint accepts several procedures in one URL (`/api/trpc/a,b?batch=1`). The edge allows a tRPC
  request only if every procedure named in the path is on the list.
- The edge stores no data or secrets beyond its Tailscale key. If it is compromised, it is rebuilt.
- Documenso's public URL is set to `https://sign.<firm domain>`, so email links use it.
- LawyerLabs runs no shared edge. A shared edge would see every firm's documents in clear text and hold a path into
  every tailnet, which contradicts the rule that nobody else holds access to a firm's server
  (`deploy/fleet/README.md`).

Cost to the firm: one small server (about $4–6 a month), one DNS record, one more Tailscale node. The installer sets
the edge up; SELF_HOSTING.md documents the DNS record and the tailnet policy.

### 6. Retention

Linchpin's matter Files are the record. Documenso keeps its copy of completed envelopes: its API only soft-deletes
them (spike finding 2), and purging with SQL would tie Linchpin to Documenso's internal schema. Documenso's database is
therefore client data. It stays on the firm's server and is in the firm's backups. A client's deletion request is
handled by hand in Documenso for now.

### 7. Scope

In: retainers, engagement letters, authorizations, releases and similar documents that Ontario law lets parties sign
electronically.

Out: documents excluded from the *Electronic Commerce Act, 2000* (S.O. 2000, c. 17, s. 31), including wills and
codicils, powers of attorney, and negotiable instruments; documents that need a commissioner or notary, such as
affidavits and statutory declarations; and land transfers, which go through Teraview. The send dialog says this
before a user sends.

## Consequences

- Firms that want e-sign run two more services (Documenso and the edge) and own a domain.
- The Linchpin server stays private. The only public surface is the edge's allow-list, which must be retested on every
  Documenso upgrade.
- Signing status is up to 5 minutes behind.
- The plugin runtime is unchanged. Host-API access, credential grants and large file transfer for plugins remain open
  and are not needed for this feature.
- The draftxspace licence is unrelated to this decision and is tracked separately.

## Alternatives considered

| Alternative | Why not |
|---|---|
| Runtime plugin | Needs credential grants, a host-API token with enforced permissions, large file upload and scheduling first. Too much platform work for one integration. |
| One shared Documenso for all firms | Mixes firms' client data, one shared token, one certificate for every firm. |
| DocuSeal | Upload-to-sign through the API and embedding are paid features. |
| OpenSign | Needs MongoDB, a second database engine to run and back up. |
| docassemble | A second document engine beside ADR-011. Possibly later for intake. |
| Webhooks | Needs an unauthenticated core route, tenant mapping and duplicate handling, and still needs polling as a backup. |
| Tailscale Funnel | `ts.net` address instead of the firm's domain, beta, fixed bandwidth limits, and only ports 443, 8443 and 10000, two of which the stack already uses. |
| Open port 443 on the firm server | The public entry point would sit on the machine that holds Linchpin and its database. |

## Open items

The [spike](plans/2026-12-11-esign-spike.md) proved create, send, sign, status, download, cancel and reject through the
v2 API on Documenso v2.22.0, with fields placed by page and percent, and produced the edge route list.

- Prove it on a real install with edge, firm domain and a phone over mobile data.
- Confirm the *Electronic Commerce Act* exclusions against the current statute before the send dialog copy ships.

## Success measure

A lawyer sends a retainer from a matter, the client signs from the email link on a phone, and within 10 minutes the
signed PDF and the audit certificate are in the matter's Files with the lawyer recorded as sender. The firm's
Linchpin server publishes no ports throughout.
