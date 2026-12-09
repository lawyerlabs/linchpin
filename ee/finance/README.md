# Finance module (ee)

Operator notes for the Phase 2 finance ledger. The implementation is still under
validation; treat this as a description of the code, not a release statement.

## Licence and edition

- This directory is not open source. Every file under `ee/` is covered by
  `ee/LICENSE` (Copyright (c) 2026 LawyerLabs Inc. All rights reserved).
- The core edition excludes this module. Core builds never contain `ee/` files.
- The ee edition builds with `-tags ee` and includes the module.

## Scope (Phase 2)

- Chart of accounts, including hierarchy and deactivation
- Journal entries: draft, post, void
- Journal entry templates: apply, generate, generate due
- Default currency setting
- Period close and reopen
- Reports: trial balance and account balance

Out of scope for Phase 2: banking, invoicing, payments, tax, payroll and trust
accounting. Any future migration of legacy finance data will be an export and
re-import, not an in-place upgrade. There are no finance `oli` commands yet.

## API

Base path: `/api/v1/tenants/{tenant}/modules/finance`

| Permission | Routes |
|---|---|
| `PermViewReports` | `GET` accounts, account hierarchy, journal entries, templates, default currency, periods, reports |
| `PermCreateEntries` | create, update and deactivate accounts; create, post and void journal entries; create, apply and generate templates |
| `PermManageSettings` | `PUT /settings/default-currency`, `POST /periods/close`, `POST /periods/reopen` |

`module.go` lists every route.

## Runtime behaviour

- Each handler runs in the host ledger transaction. `GET` requests are read-only;
  all other requests are read-write.
- Expired licence: reads still accept an expired module receipt, but writes are
  refused, so the ledger becomes read-only (`cmd/api/module_host_finance.go`).
- Posting into a closed period returns `409 Accounting period is closed`.
- Posting fails with `409 Journal evidence is not an approved supporting document`
  when either of these is true:
  - Any linked document is not active and approved, or its type is not one of
    `supporting_document`, `payroll_register`, `receipt` or `tax_support`.
  - The entry requires evidence and has no approved link.
- A template entry that requires evidence cannot be auto-posted (`409`).
- Tenant SQL lives in `migrations/`. The module adds no shared (public) schema SQL.

## Build and check

Frontend, run from `frontend/`:

```sh
bun run check:ee      # type-check the ee edition
bun run build:ee      # build the ee edition
bun run check         # core edition (finance excluded)
bun run build
```

Backend:

```sh
make build-ee
sh scripts/build-edition.sh OUTPUT VERSION ee   # release artifacts; OUTPUT must not exist
```

## Tests

Integration tests use real PostgreSQL. With `DATABASE_URL` unset, the test
helper starts a disposable container; Docker must be available. Never point these
tests at a production database.

```sh
env -u DATABASE_URL go test -race -tags 'ee integration' ./ee/finance/...
env -u DATABASE_URL go test -race -tags 'ee integration' ./cmd/api -run '^TestFinance'
go test -tags ee ./ee/finance/... ./internal/modules/...
```

### Recurring invoice automation

The API checks due schedules at startup and every five minutes for firms with
active Finance write access. On each firm calendar date, including weekends,
each eligible template can advance one overdue period. The date comes from the
firm's company time zone, with UTC used for an empty setting. Invalid time zones stop that firm’s run until corrected. Each generated
invoice is a draft linked to its template and matter. The firm audit identifies
the firm’s non-login Finance automation actor without listing invoice or matter details.

An active template is a firm-owned schedule. For a matter-linked template,
creation, source verification against a matter-linked invoice, or an authorized
resume checks that the person can write to the matter and records their user ID with the schedule. Older matter-linked
templates without that approval need an authorized resume. Changes to an
approved template record the person who made them. Held templates,
paused templates and templates with a removed matter are skipped. Access to a
generated draft is governed by the linked matter's current restrictions.

If an older copied template has ambiguous tax treatment or an invalid or
mismatched source exchange rate, migration pauses it for pricing review.
Update the exchange rate and all lines with their explicit tax treatments
before resuming the schedule.

### Banking

Banking lets an authorized operator add a bank account, preview and import a
statement, categorize rows, and match an existing payment or posted journal.
The transfer-matching API remains separate from this workflow.

A draft statement can be edited and its live proof reviewed before completion.
Completed statement details require current access to their frozen sources.
Older statements without verifiable source information remain in the summary list.

### CSV imports

`POST /assets/import`, `POST /expenses/import`, and `POST /recurring-invoices/import`
accept one multipart `file` CSV part (10 MiB and 1,000 data rows maximum). Add
`?preview=true` to validate without writing. Commits validate references and current
matter access again, then write all rows or none.

Every row needs an `import_key`. Repeating identical key and content is idempotent;
reusing key with different content returns `409`. Recurring rows sharing an
`import_key` form one template. Dates use `YYYY-MM-DD`; amounts use exact decimals.

```sh
oli assets import --file assets.csv --preview
oli expenses import --file expenses.csv
oli recurring-invoices import --file recurring.csv
```
