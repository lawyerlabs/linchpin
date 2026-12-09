# Current Product Limits

Last reviewed: 2026-11-27

This is the short current-state gap document for Linchpin (see [Maintaining Linchpin](../MAINTAINING.md)). It is the place to check what still prevents the repository from being described as fully featured, production-ready accounting software.

## Current Verified Cap

Linchpin in this repository supports a self-hosted practice-management core: matters and tasks with task boards, contacts, file sharing and document metadata, email/SMTP settings, Registry V2 plugins, an internal AI chat agent with MCP server, auth and RBAC, a Go operator CLI (`oli`), and a Svelte dashboard. Finance (ledger, invoicing, payments, banking, tax, reporting) is a separate module in `ee/finance`, in Beta. Official release images and binaries include it, locked until the workspace has a paid entitlement; the core edition (default build) does not include it.

Current gate evidence is maintained in
[Development Status](./DEVELOPMENT_STATUS.md). That evidence is not a
production-readiness claim; it proves the checked CI gates
for the current branch.

## Gaps From A Full-Featured Product

| Area | Current cap | What is still missing |
| --- | --- | --- |
| Finance module | In progress in `ee/finance` under `ee/LICENSE` ([ADR-013](./adr-013-finance-module.md)). Beta. Included in official release images and binaries, locked until the workspace has a paid entitlement; not in the core edition. | Paid entitlements cannot be issued yet, so no release install can enable it. Legacy data import, module email, expense receipts and consolidated reports are not implemented. |
| Documents and retention | Document metadata, file upload/download, and per-scope sharing exist. | Retention, legal-hold, review-approval, and evidence-policy workflows are not implemented. |
| Email | SMTP settings and an `email_log` of outbound messages exist. | Production deliverability, bounce handling, and retry policy are not verified. |
| Plugins | Registry V2 persisted releases, verification/host-version/dependency gates, bounded archive downloader, webhooks, loopback HTTP runtime, supervised package runtime, and allowlisted environments exist. | Per-runtime bearer auth, SDK contract versioning/startup gates (`docs/plans/2026-10-18-plugin-sdk-runtime-contract.md`), OS-level sandboxing, and broader production isolation remain open. |
| Webhooks | Code for HMAC-signed endpoints, delivery history and test delivery exists in `internal/webhooks`. | No API route is wired to it, so webhooks cannot be configured or sent. Contact and tenant events are declared but no domain change emits them. |
| Operations, backup, and restore | Backup/offsite/restore-drill scripts, metrics, and host helper templates exist. | Live provider credential provisioning, storage/database connectivity proof, and host timer enablement/restore verification on the target host remain open (`app-bookkeeping#6`). |
| CI coverage and Playwright E2E | `ci.yml` blocks on `golangci-lint`, Go build/vet/race tests, docs gate, 4-shard Postgres integration, frontend lint/typecheck/unit/build, and Docker builds. | `coverage.yml` is manual report-only, and Playwright specs (`e2e.yml`) run manually against seeded demo data. |
| Production hardening | Startup checks reject missing or short JWT secrets and missing CORS origins. | TLS and restricted network access on the evaluation stack, encrypted off-host backups and restore drill, second operator, release pins, monitoring, and pilot proof remain open (`../MAINTAINING.md`, `app-bookkeeping#6`). |

## Documentation Source Of Truth

- Use [DEVELOPMENT_STATUS.md](./DEVELOPMENT_STATUS.md) for detailed current
  feature status and verification evidence.
- Use [USE_CASE_COVERAGE.md](./USE_CASE_COVERAGE.md) for use-case-level test
  evidence.
- Use this file for the concise product cap/gap summary and open work.
- Keep new implementation plans outside the active documentation tree unless
  they are promoted into current status, coverage, architecture, or API docs.

## Update Rule

When a stage changes what the product can honestly claim, update this file in
the same commit as `DEVELOPMENT_STATUS.md` and `USE_CASE_COVERAGE.md`. Do not move an item out of the gaps table until there is authoritative code, test, and documentation evidence for the full workflow being claimed.
