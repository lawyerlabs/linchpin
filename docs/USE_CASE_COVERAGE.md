# Use Case Coverage Matrix

Last reviewed: 2026-11-27

This matrix tracks the active goal of testing every use case and keeping
proper documentation available. It complements
[DEVELOPMENT_STATUS.md](./DEVELOPMENT_STATUS.md), which remains the
authoritative detailed current-state status page, and [Maintaining Linchpin](../MAINTAINING.md). For a concise cap/gap summary before full product parity, see [Current Product Limits](./CURRENT_PRODUCT_LIMITS.md).

Status values:

| Status     | Meaning                                                                 |
| ---------- | ----------------------------------------------------------------------- |
| `Verified` | Workflow exists and is covered by the current local or CI test gates.   |
| `Partial`  | Workflow exists, but meaningful product, workflow, or test gaps remain. |
| `Blocked`  | Workflow depends on external certification, partners, or credentials.   |

## Current Evidence Baseline

- Latest verified baseline reviewed on 2026-11-27: `.github/workflows/ci.yml` gates contributor attribution checks, `golangci-lint`, Go build/vet/race unit tests, four-shard PostgreSQL integration tests, frontend lint/paraglide/type-check/unit tests (in `America/Toronto` and `UTC`)/build, and Docker builds.
- `go test -timeout=3m ./docs -count=1` keeps the documentation status, route coverage, migration-prefix, and link checks active.
- `.github/workflows/coverage.yml` is a manual report-only workflow (upstream `make test-cli-coverage` and `make test-backend-coverage` targets remain in `Makefile`), and `.github/workflows/e2e.yml` runs manually via `workflow_dispatch` against the seeded demo data.
- Broad workflow proof is summarized by matrix area instead of by per-stage pull-request history.

## Matrix

| Use case family | Status | Covered workflows | Evidence | Remaining gap |
| --- | --- | --- | --- | --- |
| Multi-tenant auth, RBAC, and API-token automation | `Verified` | Registration/login, role permissions enforced across tenant write routes, failed-login audit with credential-aware throttling, token bootstrap, refresh-session revocation, tenant user/invitation administration, suspension/restoration, tenant-admin member session/API-token inspection and revocation, and tenant-scoped API-token use. | Backend tests, focused auth limiter and API login failure tests, role-middleware tests, API docs, CLI docs, and current CI gates. | Broader auth hardening remains tracked under `app-bookkeeping#6`. |
| Matters, tasks, and task boards | `Partial` | Matters with access grants and events, matter tasks with history, drafts, review decisions, pins, task boards, columns, templates, and matter activity/deadlines views. | Backend tests, API route coverage gate, and current CI gates. | Deeper end-to-end proof of matter workflows is limited to the upstream demo suite. |
| Contacts | `Verified` | Contact CRUD, contact import, and contact-to-matter links. | Backend tests, API docs, CLI docs, and current CI gates. | None recorded in this matrix. |
| Documents, files, and sharing | `Partial` | File upload, list, download, delete, and per-scope sharing; document metadata and summaries. | Backend tests, API docs, and current CI gates. | Retention, legal-hold, and review-policy workflows are not implemented. |
| Email and SMTP settings | `Partial` | SMTP settings, email templates, and `email_log` records of outbound messages. | Backend tests, API docs, and CLI docs. | Production deliverability and bounce handling are not verified here. |
| Internal AI chat agent and MCP server | `Verified` | `POST /api/v1/tenants/{tenantID}/ai/chat` Workspace Guide (`internal/ai`) with navigation-only tools and audit logging; other agents come from the assistant module, plus TypeScript/Bun MCP server (`mcp-server/`). | `internal/ai` unit, disclosure-boundary, and audit tests, `cmd/api` handler tests, and `docs` API route coverage (with documented CLI exemption for `/ai/chat`). | Additional tool coverage and automated test coverage for `mcp-server/`. |
| Settings, admin, backup, and restore operations | `Partial` | SMTP settings, production startup checks, backup creation, offsite sync wrapper, backup health metrics, restore-drill wrapper, systemd schedule template generation, and provider-specific backup env templates for S3/rclone. | Backend tests, focused backup systemd script/CLI tests, CLI coverage gates, deployment docs, and status docs. | Live provider credential provisioning, live storage/database connectivity proof, and host timer enablement still require deployment execution on each target host. |
| Plugins and webhooks | `Partial` | Registry V2 persisted releases (`public.registry_releases` in `migrations/001_core.up.sql`), verification/host-version/dependency gates, bounded archive downloader, plugin install/permission/enablement/settings flows, loopback HTTP backend runtime and supervised package runtime startup/proxy/shutdown, lifecycle/health/restart status, allowlisted process environments, declarative frontend slot cards/links/actions, and HMAC-signed webhooks with test delivery. Plugin runtime covers loopback HTTP backend runtime and supervised package runtime startup/proxy/shutdown. | Backend manifest/runtime/Registry-V2 tests, focused plugin runtime API tests, frontend plugin manager and slot component tests, API docs, CLI docs, and status docs. | Per-runtime bearer auth, SDK contract versioning/startup gates (`docs/plans/2026-10-18-plugin-sdk-runtime-contract.md`), OS-level sandboxing, and broader production plugin isolation remain incomplete. Only manual test delivery is wired; no domain change emits a webhook yet. |
| Finance (ledger, invoicing, payments, banking, tax, and reporting) | `Partial` | Beta. Separate module in `ee/finance` ([ADR-013](./adr-013-finance-module.md)); in official release builds, locked until a paid entitlement; not in the core edition. | `ee/finance` tests and the module-editions workflow. | Not tracked in this core matrix. |
| Direct bank feeds, direct SEPA initiation, e-invoice operator exchange, OCR, and automatic authority filing | `Blocked` | Not implemented in this repository. | Documented as blocked in status and current product-limit docs. | Requires external partnerships, licensing, certification, or additional infrastructure. |

## Sources Of Truth

Use [Development Status](./DEVELOPMENT_STATUS.md) for the latest gate evidence
and verification commands, and [Maintaining Linchpin](../MAINTAINING.md) for
fork ownership and pre-production hardening tasks. Use [Current Product Limits](./CURRENT_PRODUCT_LIMITS.md)
for the concise open work and product gap list.
