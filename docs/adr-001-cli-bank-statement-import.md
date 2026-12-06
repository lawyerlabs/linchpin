# ADR-001: CLI Agent Bank Statement Import

**Status:** Accepted (revised 2026-10-18 to match the shipped code)  
**Date:** 2026-10-18  
**Context:** `app-accounting` — `cmd/oa` CLI, `internal/banking`

---

## Context

The application exposes bank statement import through its REST API
(`POST /api/v1/tenants/{tenantID}/bank-accounts/{accountID}/import`).
An agent — any automated CLI process acting on behalf of a tenant — must import
bank statement files without human interaction: scheduled jobs, ETL pipelines,
webhook-triggered automations, and test harnesses.

This ADR records how a CLI agent should drive that import correctly, what pitfalls
exist, and what the service contract guarantees.

---

## Scope

This ADR covers **bank transaction statement import** only:

- Supported formats: generic CSV, LHV CSV, LHV camt.053 XML, ISO 20022 camt.053 XML, OFX/QFX statement downloads (revised 2026-10-18 for Canadian banks — see ADR-002)
- Target: an existing `BankAccount` record in the tenant schema
- Transport: `cmd/oa` CLI (`banking transactions import`) backed by the REST API

It does **not** cover bank account creation, payment reconciliation, match-rule
management, or the migration cutover pipeline (`cmd/oa migration`).

---

## Decision

### 1. Always resolve the bank account ID before importing

The import endpoint takes the bank account UUID in the URL. The agent must
resolve it before calling import.

```bash
oa banking accounts list --json \
  | jq -r '.[] | select(.name == "Main EUR") | .id'
```

Account numbers can repeat across tenants and are not accepted as identifiers.
Scope every call by tenant through the configured API token.

**Account number and currency are enforced per row.** If a row carries a
`source_account` or `currency`, it must match the bank account's `account_number`
(ignoring case and spaces) and `currency`, or the row is rejected. Rows with
neither column are not checked. Do not leave placeholder account numbers on an
account you import real bank files into.

---

### 2. Pin the format; auto-detect is a fallback

`--format` accepts `auto` (default), `generic`, `lhv`, `camt053`, `lhv-camt`,
`ofx`, `qfx`. `auto` tries, in order:

1. LHV CSV detector (header match)
2. camt.053 XML detector
3. OFX/QFX detector (OFX header or `<OFX>` element)
4. Generic CSV fallback

`auto` never selects `lhv-camt`; request it explicitly. For scheduled imports
where the source is known, pin the format. A misrouted file then fails with a
format-specific error instead of falling through to the generic parser.

**Generic CSV columns** (header aliases are case-insensitive; spaces, `-`, `/`
become `_`):

| Field | Accepted headers |
|-------|------------------|
| date (required) | `date`, `transaction_date` — must be `YYYY-MM-DD` |
| amount (required) | `amount`, `sum` — one signed column |
| description (required) | `description`, `details`, `selgitus` |
| value date | `value_date` |
| currency | `currency` |
| source account | `source_account`, `client_account`, `account_number`, `bank_account` |
| reference | `reference`, `payment_reference` |
| counterparty | `counterparty_name`/`counterparty`/`name`, `counterparty_account`/`counterparty_iban`/`iban` |
| external id | `external_id`, `id` |

Gotchas:

- There is **no debit/credit split**. Sources that export separate debit and
  credit columns must be converted to one signed `amount` first.
- **A UTF-8 BOM is not stripped** by the banking CSV parser (other importers in
  the repo do strip it), so a BOM will glue onto the first header and that
  column will not be recognised. Strip the BOM when preparing files. (From
  reading `mappers/csv.go`; not covered by a test.)
- The generic parser rejects the **whole file** if any row lacks date, amount, or
  description. That is a parse failure, not a row error.

---

### 3. Dry-run first in unattended pipelines

`--dry-run` runs every row through the same checks as a real import and reports
the outcome without writing anything. It still takes the per-account import lock.

```bash
RESULT=$(oa banking transactions import \
  --account-id "$ACCOUNT_ID" --file ./statement.csv \
  --format generic --dry-run --json)

# Halt on any rejected row, or if nothing would be imported.
echo "$RESULT" | jq -e '(.row_errors // []) | length == 0' >/dev/null || {
  echo "$RESULT" | jq '.row_errors'; exit 1; }

oa banking transactions import \
  --account-id "$ACCOUNT_ID" --file ./statement.csv \
  --format generic --skip-duplicates --json
```

A dry run reports `dry_run: true`, `committed: false`, the would-be count in
`transactions_imported`, `duplicates_skipped`, and a per-row `preview` of
`NEW` / `DUPLICATE` / `ERROR`. The preview is capped at 500 rows
(`preview_truncated: true`); totals and `row_errors` still cover every row.

---

### 4. Conflict modes

| Flags | Behaviour |
|-------|-----------|
| `--skip-duplicates` (**default: true**) | Rows already stored are skipped and counted in `duplicates_skipped`. Rejected rows are skipped; the rest are saved. |
| `--skip-duplicates=false` | **No duplicate check at all.** Duplicates are inserted. |
| `--all-or-nothing` | If any row is rejected, nothing is saved. Otherwise all rows are saved in one database transaction. |

`--all-or-nothing` only reacts to **rejected rows** (`row_errors`: bad date or
amount, account or currency mismatch, failed duplicate check). Duplicates are
not rejections: with the default `--skip-duplicates` they are skipped and the
import still commits.

When `--all-or-nothing` refuses an import the CLI prints the result and exits
**non-zero** (`import refused: some rows were rejected, nothing was saved`), so
scripts can rely on the exit code. A refused import has `committed: false`.

Use `--skip-duplicates` for recurring feeds (daily statements overlap). Use
`--all-or-nothing` for one-time historical loads, where a partial load is harder
to clean up than a refusal.

**Duplicate detection** (only when `skip-duplicates` is on):

- A row with an `external_id` is a duplicate if that ID is already stored for the
  account, or repeats earlier in the same file.
- Otherwise rows are compared on date, amount, description, reference,
  counterparty name and counterparty account (text compared case- and
  whitespace-insensitively).
- Identical rows are legitimate (two identical purchases). The n-th identical row
  in a file is a duplicate only if the database already held at least n such rows
  before this import began. So a first import keeps all of them, and re-importing
  the same file skips all of them.

---

### 5. The import lock

When the repository supports it (the production GORM repository does), the
service takes a per-bank-account lock before checking rows
(`LockBankAccountImport`) and releases it when the call returns, success or not.
Two concurrent imports into the same account take turns, so the second one sees
what the first saved. Different accounts do not block each other.

Do not add your own file-level mutex around the CLI call. Safe retry still
requires `--skip-duplicates`; with it off, a retry inserts the rows again.

---

### 6. Parse the output with `--json`

```json
{
  "import_id": "uuid",
  "transactions_imported": 40,
  "transactions_matched": 0,
  "duplicates_skipped": 2,
  "duplicate_rows": [3, 9],
  "errors": ["Row 7: invalid amount 'x'"],
  "row_errors": [{ "row": 7, "message": "invalid amount 'x'" }],
  "dry_run": false,
  "committed": true
}
```

- `committed` is the field that says whether rows were saved. It is `false` for a
  dry run and for a refused `--all-or-nothing` import.
- `transactions_imported` is the number saved (for a dry run, the number that
  would be saved).
- `row_errors` is the per-row detail with the 1-based row number. `errors` holds
  **the same rejections as strings** (`"Row N: ..."`), not a separate class of
  structural failure.
- `errors`, `row_errors`, `duplicate_rows`, `preview` are `omitempty`: they are
  **absent** on success, not empty arrays. Use `(.row_errors // []) | length` in `jq`.
- `transactions_matched` is always `0` from import; it does not run matching.
- Human output is not a stable interface. Parse `--json`.

---

### 7. Deciding whether an import failed

Structural failures (unknown bank account, lock failure, database error, a
refused all-or-nothing import) make the CLI exit **non-zero** with a message on
stderr. They do not appear in `errors`. Row rejections do **not** change the
exit code in the default mode.

The agent should:

1. Treat a non-zero exit as failure and halt.
2. In the default mode, check `committed` and `(.row_errors // []) | length`. Rows
   in `row_errors` were skipped; the others were saved. Log them and alert above
   a threshold (for example 5% of rows).
3. Do not use `errors | length` as the failure test. Any rejected row fills it.

Rows that were rejected at the insert step (not at validation) are also reported
in `row_errors` with `insert failed: ...`; the rest of the file is still saved in
the default mode.

---

### 8. Authenticate with a tenant-scoped API token

```bash
# One-time bootstrap. Prefer stdin over --password so the password stays out of
# the process list.
oa auth init \
  --base-url https://books.example.com \
  --email agent@example.com \
  --password-stdin \
  --tenant my-tenant-slug \
  --token-name "import agent" < ./password-file

# Later calls use the stored token.
oa banking transactions import --account-id "$ACCOUNT_ID" --file ./stmt.csv
```

`auth init` logs in once, creates an API token for one tenant (default lifetime
365 days, `--expires-in-days`), and stores it in
`$XDG_CONFIG_HOME/open-accounting/config.json` (mode 600). Tokens can be revoked
with `oa users revoke-api-token`.

An agent serving several tenants either keeps one config directory per tenant
(set `XDG_CONFIG_HOME` per call) or passes `OA_API_TOKEN`, `OA_TENANT_ID` and
`OA_BASE_URL`, which override the stored config.

Give the agent user the narrowest role that can import: `accountant` has banking
permission without user or settings management.

---

## Consequences

### What this enables

- Scheduled daily/weekly bank feed imports that survive overlapping statement windows
- CI test harnesses that import fixtures and assert on the JSON result
- Previewing any import with `--dry-run` before anything is written
- One-time historical loads that commit fully or not at all (`--all-or-nothing`)

### What this does not cover

- Reconciliation and matching: import does not run match rules or reconcile
  (`banking auto-match`, `banking reconciliations` are separate commands)
- Real-time streaming: the endpoint is batch, with no callback on completion
- Converting source files: debit/credit splits, BOMs and non-ISO dates must be
  fixed before import

### Known limitations

- **Timeouts:** the CLI HTTP client times out at 30 s (`cmd/oa/client.go`); the
  API server sets a 15 s write timeout (`cmd/api/main.go`). There is no
  documented row limit. A 638-row file dry-ran fine; split very large loads
  (for example by month) and measure first.
- **Dry-run preview** is capped at 500 rows.
- **Format auto-detection on malformed files:** a file that passes a detector but
  fails row parsing reports row errors, not a format error. Pin the format.
- **`--all-or-nothing` needs a repository that supports batch saves.** The GORM
  repository does; others return an error.

---

## Reference

| Resource | Location |
|----------|----------|
| Import service | `internal/banking/transaction_import.go` (`ImportTransactions`, `duplicateTracker`) |
| Import lock | `internal/banking/transaction_import.go` (`ImportLocker`); `repository_gorm.go` (`LockBankAccountImport`) |
| Batch save | `internal/banking/repository_gorm.go` (`CreateTransactionsWithImport`) |
| Format registry | `internal/banking/mappers/registry/transactions.go` |
| Format constants, CSV helpers | `internal/banking/mappers/csv.go` |
| camt.053 / LHV / generic parsers | `internal/banking/mappers/{camt053,lhv,generic}/transactions.go` |
| Request / result types | `internal/banking/types.go` — `ImportCSVRequest`, `ImportResult` |
| HTTP route and handler | `cmd/api/main.go` (`/bank-accounts/{accountID}/import`); `cmd/api/handlers_business.go` (`ImportBankTransactions`) |
| CLI command | `cmd/oa/main.go` (`banking transactions import`) |
| CLI guide | `docs/CLI.md` |
