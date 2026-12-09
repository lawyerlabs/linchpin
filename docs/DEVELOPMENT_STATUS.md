# Linchpin Development Status

> Last updated: 2026-11-27
> This is the current-state status document for Linchpin, a standalone Canadian/Ontario product. Current gaps live in the canonical docs linked from [Documentation](./README.md) and [Maintaining Linchpin](../MAINTAINING.md).
> For the concise cap/gap summary before full product parity, see [Current Product Limits](./CURRENT_PRODUCT_LIMITS.md).

## Status Definitions

| Status      | Meaning                                                                                           |
| ----------- | ------------------------------------------------------------------------------------------------- |
| `Working`   | Feature exists, is exercised by the current codebase, and is part of the verified local baseline. |
| `Beta`      | Feature exists but still has meaningful product, workflow, or reliability gaps.                   |
| `Demo-only` | Good enough for seeded/demo flows, not yet a trustworthy production capability.                   |
| `Missing`   | Not implemented to a useful degree yet, but not fundamentally blocked by an external dependency.  |
| `Blocked`   | Depends on external partnerships, certification, or major missing infrastructure.                 |

## Verified Engineering Baseline

This page reflects the latest verified fork baseline reviewed on 2026-11-27. Current gate summary across `.github/workflows/ci.yml`, `coverage.yml`, and `e2e.yml`:

- Blocking CI (`.github/workflows/ci.yml`):
  - Contributor attribution check (`scripts/verify-contributor-attribution.sh`, honoring the documented Registry V2 commit exception in [Maintaining Linchpin](../MAINTAINING.md)).
  - Go build, vet, `golangci-lint` (`golangci-lint run`), and race-enabled unit tests (`go build ./...`, `go vet ./...`, `go test -race ./...`), including the documentation gate (`go test -timeout=3m ./docs -count=1`).
  - Four-shard PostgreSQL 16 integration tests (`make test-integration-coverage`).
  - Frontend lint, localization compilation, type check, unit tests in both `TZ=America/Toronto` and `TZ=UTC`, and production build (`bun run lint`, `bun run paraglide`, `bun run check:prepared`, `bun run test:prepared`, `bun run build:prepared`).
  - Docker image builds for API and frontend.
- Manual upstream workflows:
  - `.github/workflows/coverage.yml` runs manually via `workflow_dispatch` and reports backend coverage without gating on 100% statement coverage. Local `make test-backend-coverage` also reports backend coverage and enforces the CLI threshold; CI does not run that target.
  - `.github/workflows/e2e.yml` runs manually via `workflow_dispatch`; its Playwright specs target the seeded demo data and are not a blocking CI merge gate in this fork.

This is a branch verification baseline, not a production-readiness claim. Current product caps are summarized in [Current Product Limits](./CURRENT_PRODUCT_LIMITS.md); workflow-level proof and open work items are tracked in [Use Case Coverage](./USE_CASE_COVERAGE.md). Historical pull-request logs belong in PRs and CI, not in this status page.

## Capability Matrix

| Area | Status | Notes |
| --- | --- | --- |
| Multi-tenant auth, RBAC, tenant isolation | `Working` | Tenant model with `owner`/`admin`/`accountant`/`viewer` roles and `RolePermissions` (manage users, manage settings, create entries, view reports, manage contacts). Production startup rejects missing or short JWT secrets and missing CORS origins. Access and refresh tokens are purpose-separated (`token_kind`); refresh sessions are persisted, rotatable, and revocable; password reset uses one-time expiring tokens; failed logins are throttled; tenant-scoped API tokens are rejected on other tenant paths. |
| CLI and API token automation | `Working` | `cmd/oa` (installed as `oli`) provides health checks, auth register/login/refresh/logout, tenant and user/invitation administration, API token and session management, plugin and plugin-registry administration, matters, tasks, contacts, files, search, email, SMTP settings, and backup/restore-drill wrappers. Webhook endpoints are API-only. Command coverage is enforced by `cli_route_coverage_test.go`. |
| Matters, tasks, and task boards | `Working` | Matters with access grants and events, matter tasks with history, drafts, review decisions, pins, task boards, columns, templates and starter templates, and matter activity/deadlines views. Covered by backend tests and the API route coverage gate. |
| Contacts | `Working` | Contact CRUD, contact import (`/contacts/import`), and contact-to-matter links. |
| Documents and workspace files | `Beta` | Files upload/list/download/delete and sharing per scope; document metadata and summaries. Retention, legal-hold and review-policy workflows are not implemented. |
| Email and SMTP settings | `Beta` | SMTP configuration in tenant settings and an `email_log` record of outbound messages. Production deliverability and bounce handling are not verified here. |
| AI chat and MCP server | `Working` | `POST /api/v1/tenants/{tenantID}/ai/chat` serves the read-only Workspace Guide (`internal/ai`, model assignment, audit logging); other agents and draft generation come from the private assistant module (ADR-012) and the TypeScript/Bun MCP server (`mcp-server/`). |
| Plugin marketplace | `Beta` | Registry V2 persisted releases (`public.registry_releases` in `migrations/001_core.up.sql`), verification/host-version/dependency gates, bounded archive downloader, install/permission/enablement flows, loopback HTTP backend runtime, and supervised package runtime with lifecycle/health/restart and allowlisted environments. Per-runtime bearer authentication, SDK contract versioning/startup gates, and OS-level sandboxing remain open. |
| Webhook notifications | `Beta` | Tenant-scoped outbound endpoints with HMAC-signed JSON POST delivery, manual test delivery (`webhook.test`), delivery history, and API management. Only manual test delivery is wired; no domain change emits a webhook yet. Contact and tenant hook names (`contact.created`, `contact.updated`, `tenant.updated`) are declared in `internal/plugin/hooks.go` but not fired yet. |
| Backup and restore drills | `Beta` | Operator scripts (`scripts/db-backup*.sh`, `db-restore-drill.sh`) create PostgreSQL custom-format backups with checksums, sync offsite, and run restore drills into a separate database. Live provider credentials and verified restore drills on the target host remain open (`app-bookkeeping#6`). |
| Settings and admin workflows | `Beta` | Tenant settings, user administration, passkeys, and security audit events. Production admin depth is still thin. |
| Demo seeded flows | `Demo-only` | Upstream Playwright demo suite in `.github/workflows/e2e.yml` runs manually via `workflow_dispatch` against seeded demo data. |
| Finance (ledger, invoicing, payments, banking, tax, reporting) | `Beta` | Separate module in `ee/finance` ([ADR-013](./adr-013-finance-module.md)). Official release images and binaries include it, locked until the workspace has a paid entitlement. The core edition does not include its tables, routes, or commands. |
| Direct bank feeds, e-invoice exchange, OCR, automatic tax filing | `Blocked` | Requires external partnerships, licensing, certification, or additional infrastructure. |

## What The Project Can Honestly Claim Today

- Linchpin in this repository is a self-hosted, multi-tenant practice-management core: matters, tasks and boards, contacts, files and sharing, document metadata, email/SMTP, plugins (Registry V2), webhooks, AI chat and MCP server, auth/RBAC, and a Go operator CLI (`oli`).
- Finance (ledger, invoicing, payments, banking, tax, and reporting) is a separate module in `ee/finance`, in Beta. Official release images and binaries include it, locked until the workspace has a paid entitlement; the core edition does not include it.
- The latest verified fork baseline is reviewed on 2026-11-27: `.github/workflows/ci.yml` passes contributor attribution checks, Go build/vet/`golangci-lint`/race unit tests (including `go test -timeout=3m ./docs -count=1`), 4-shard PostgreSQL integration tests, frontend lint/paraglide/type-check/unit tests (in `America/Toronto` and `UTC`)/build, and Docker builds.
- `coverage.yml` is a manual report-only workflow rather than a 100% statement-coverage gate, and `e2e.yml` is a manual upstream suite not yet updated for fork screens.
- The codebase is **not** yet production-hardened for live client records: TLS and network restrictions on the evaluation stack, encrypted off-host backups and restore drills (`app-bookkeeping#6`), second-operator review, and runtime bearer auth and SDK contract gates for plugins (`docs/plans/2026-10-18-plugin-sdk-runtime-contract.md`) remain open.

## Current Verification Gates

Run the smallest relevant focused tests first, then the shared `ci.yml` checks before merging:

```sh
scripts/verify-contributor-attribution.sh
go build ./...
go vet ./...
golangci-lint run
go test -race ./...
go test -timeout=3m ./docs -count=1
DATABASE_URL=postgres://linchpin:linchpin@localhost:5432/linchpin?sslmode=disable make test-integration-coverage
cd frontend && bun run lint
cd frontend && bun run paraglide
cd frontend && bun run check:prepared
cd frontend && TZ=America/Toronto bun run test:prepared
cd frontend && TZ=UTC bun run test:prepared
cd frontend && bun run build:prepared
```

Manual upstream checks (not blocking `ci.yml` merge gates on this fork):

```sh
make test-cli-coverage
make test-backend-coverage
cd frontend && bun run test:e2e:smoke
cd frontend && bun run test:e2e
```

## Related Docs

- [Maintaining Linchpin](../MAINTAINING.md)
- [Current Product Limits](./CURRENT_PRODUCT_LIMITS.md)
- [Use Case Coverage Matrix](./USE_CASE_COVERAGE.md)
- [API Reference](./API.md)
- [CLI Guide](./CLI.md)
- [Deployment Guide](./DEPLOYMENT.md)
