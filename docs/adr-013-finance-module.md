# ADR-013: Finance module

**Status:** Accepted
**Date:** 2026-12-07
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-005](adr-005-module-contract.md), [ADR-006](adr-006-trust-module.md), [ADR-008](adr-008-payroll.md), [ADR-001](adr-001-cli-bank-statement-import.md)

## Context

Linchpin's core is practice-only (ADR-004). Its first commit was cut from the working fork it grew out of (`lawyerlabs/linchpin-legacy`, a private fork of open-accounting). The finance code stayed behind in that fork:

- domain packages for accounting, banking, invoicing, payments, reports, expenses, quotes, tax codes, HST, recurring invoices, fixed assets and ledger checks (about 40,000 lines of Go)
- about 12,000 lines of API handlers
- about 33 tables created inside each workspace schema
- about 7,900 lines of frontend routes
- CLI commands for the ledger, HST and tax codes

The fork also has a `modules/finance` package. It is a stub that registers the module ID, menu entries and one permissions route, and creates no tables.

ADR-005 names Finance as the first module. A scratch compile on 2026-12-07 showed the fork's ledger packages build inside `ee/finance` once the finance model types move with them.

One fork install holds real data: a single workspace with about 3,000 bank transactions from five statement imports, eight journal entries and one reconciliation.

## Decision

Finance becomes the first-party module `finance` in `ee/finance`, under `ee/LICENSE`. It follows ADR-005 and its 2026-12-07 amendment:

- **Imports.** It may import core `internal/` packages on its allowlist. It never imports another module. Finance types (accounts, journal entries, invoices, payments, bank transactions and the rest) live in `ee/finance`, not in core `internal/models`.
- **Tables.** Finance tables live in each workspace schema, created through the module's `TenantMigrations`. They are written fresh from the fork's final schema, not replayed from its migration history.
- **Screens.** Finance screens live in `ee/finance/frontend/` and are linked in only by the ee frontend build.
- **Entitlement.** Finance is a paid module. Hosted installs use operator entitlement. Self-hosted installs use the signed licence file (ADR-005 phase 2).

### Scheduled finance work

The optional module job contract lets the API run module-declared jobs for active firms with current write entitlement. The host locks firm and entitlement state, uses a transaction-scoped PostgreSQL advisory lock per firm and job, and binds work to a firm-scoped, inactive actor with no memberships. The API cancels and joins its workers on shutdown.

Recurring invoice runs persist the firm-local generation date per template in the same transaction as the draft, template link, schedule advance and firm audit. Matter-linked schedules require recorded authorization by a user with matter write access. Generated drafts retain the linked matter's access rules.

### Order

The first plan put banking before invoicing. Invoicing and payments landed first, so banking now follows them. Each step is its own pull request into `dev` and leaves both builds green.

1. **Per-tenant migrations in the host.** No finance code. This goes first and alone because it is the riskiest change (schema and concurrency).
2. **Ledger.** Chart of accounts, journal entries and trial balance.
3. **Invoicing, payments and tax codes.** Tax codes, invoices, bills, credit notes, invoice PDFs, and payments received and made.
4. **Banking.** Bank accounts, statement import, categorisation, matching and reconciliation, including creating and matching a payment from a bank line.
5. **HST.** HST work papers come after banking because they check that every bank line in the period is resolved and that each remittance matches one bank transaction. Without bank data those checks would pass vacuously.
6. **Reports and ledger checks.**
7. **Quotes, recurring invoices, expenses, fixed assets and scheduled jobs.**
8. **CLI commands and statement import.** Moving the fork's data is a separate, later step.

### Existing fork data

There is no in-place upgrade from the fork's database. The data moves by export and re-import:

1. The chart of accounts and contacts are imported. Contacts already in the practice core are reused, not duplicated.
2. Bank history is rebuilt from the original statement files.
3. Matches and the reconciliation are redone, and the resulting journal entries are checked against the fork.
4. The fork is stopped only after the trial balances agree. Its database volume is kept.

The fork's database was backed up and a test restore was verified on 2026-12-07.

### Out of scope

- **Trust accounting** is its own module ([ADR-006](adr-006-trust-module.md)). It may use Finance only through the host, never by importing Finance.
- **Payroll** follows [ADR-008](adr-008-payroll.md). The fork's payroll tables are not carried over.
- Direct bank feeds, e-invoice exchange, OCR and automatic tax filing remain blocked.

## Alternatives considered

| Alternative | Why not |
|---|---|
| Keep the fork as a separate finance app beside Linchpin | Two codebases drift apart, with duplicate logins, contacts and matters, and no shared transaction with core data |
| Rewrite finance against `pkg/moduleapi` only | Months of work, and it creates a large public contract that protects nothing for code in the same repository and CI |
| Add finance tables to core's `create_tenant_schema`, as the fork did | Ships finance schema in the Apache 2.0 core, the reverse of the `ee/` split |
| Shared tables in `public` keyed by workspace | Rewrites every finance query and breaks the per-workspace schema used everywhere else |
| Create finance tables only when a workspace enables Finance | Workspace schemas would differ by enablement history. Can be revisited later |
| Finance screens in the Apache frontend, backend only in `ee/` | Gives away the interface and ships screens that 404 in the core build |
| In-place upgrade of the fork's database | A risky conversion across 100+ migrations of drift, written for one install with a few dozen records that cannot be regenerated |

## Consequences

- The ee build gains Finance. The core build and core frontend image contain no finance code or tables. CI checks both.
- `internal/database` and `internal/tenant` gain per-tenant module migrations, which trust accounting will reuse.
- `DEVELOPMENT_STATUS.md`, `ARCHITECTURE.md` and the README keep saying Finance is "not in this repository" until the ledger step merges. Each step updates them when it lands.
