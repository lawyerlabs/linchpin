# Finance Checkpoint B: end-to-end verification

Issue #78. One synthetic set of books, driven through the production router (`setupRouter`), with real bearer tokens, licensing and module receipts:
invoice → payment → bank import → match → reconcile → reports and downloads → restricted user.

- **Tested code:** `dev` at `1439c4a0edf1970dddcf2bd92c1797baea281e00`. The branch adds only the test, its statement fixture, and a `contactsService` in the shared test env.
- **Test:** `cmd/api/module_finance_checkpoint_b_integration_test.go` (`TestFinanceCheckpointB`)
- **Statement fixture:** `cmd/api/testdata/finance-checkpoint-b-statement.csv`

## Reproduce

Needs Docker (testcontainers starts PostgreSQL 15).

```sh
go test -p 1 -race -tags 'ee integration' -run TestFinanceCheckpointB -count=1 ./cmd/api/
```

## Amounts and dates

| Step | Date | Route | Asserted |
|---|---|---|---|
| Customer | – | `POST /contacts` | Checkpoint Client Ltd |
| Invoice | issued 2026-03-02, due 2026-03-31 | `POST /invoices`, `POST /invoices/{id}/send` | subtotal 1,000.00, HST13 130.00, total 1,130.00; posted |
| Before receipt | as of 2026-03-15 | aged receivables, balance sheet, dashboard, cash forecast | AR 1,130.00 current; cash 0; forecast receipts 1,130.00 in week 3 (03-30..04-05) |
| Payment | 2026-03-16 | `POST /payments` with allocation | 1,130.00 to bank 1100; invoice PAID, amount_paid 1,130.00 |
| Bank import | 2026-03-16 | `POST /bank-accounts/{id}/import` (multipart CSV) | 1 imported, re-import skips 1 duplicate; line 1,130.00 UNMATCHED |
| Match | – | `GET …/match-suggestions`, `POST /bank-transactions/{id}/match` | first suggestion is the payment; 204 |
| Reconcile | statement 2026-03-31, 0.00 → 1,130.00 | `POST /bank-reconciliations`, `…/complete` | COMPLETED, `proof_review` CURRENT, ledger 1,130.00, no outstanding lines; line RECONCILED |
| Contact statement | 2026-03-01..03-31 | `GET /contacts/{id}/statement` | opening 0; invoice 03-02 +1,130.00; payment 03-16 −1,130.00; closing 0 |
| Aged receivables | as of 2026-03-31 | `GET /reports/aged-receivables` | no rows, total 0 (was 1,130.00) |
| Cash flow | 2026-03-01..03-31 | `GET /reports/cash-flow` | opening 0, net change 1,130.00, closing 1,130.00 |
| Balance sheet | as of 2026-03-31 | `GET /reports/balance-sheet` | 1100 +1,130.00, 1200 −1,130.00 against 03-15; total assets 1,130.00 and unchanged; HST payable 130.00; earnings 1,000.00; balanced |
| Dashboard | as of 2026-03-31 | `GET /dashboard` | cash 1,130.00, receivables 0, overdue 0, net income MTD 1,000.00; March revenue 1,000.00, net cash 1,130.00; top customer 1,000.00; 2 activity entries; nothing restricted |
| Cash forecast | as of 2026-03-31 | `GET /reports/cash-forecast` | opening 1,130.00, receivables 0, 13 weeks, week 13 closing 1,130.00 |

## Downloads

Aged receivables, cash flow, balance sheet, contact statement and cash forecast were each requested as `table`, `csv`, `xlsx` and `pdf`:

- The CSV column and data rows equal the `table` response, and contain the expected figures.
- The XLSX sheet contains the same figures.
- The PDF starts with `%PDF-`.
- Every download is `attachment` with `Cache-Control: private, no-store`.
- Without a token or with a bad token: 401, with no figures in the body. The owner of another tenant gets 403.
- The invoice PDF returns 200 with a token and 401 without one.

## Restricted user

The owner adds a second customer with a restricted matter (no grants), and a sent invoice on it: issued 2026-03-05, 500.00 + 65.00 HST = 565.00. The owner's aged receivables show it. For an `accountant` without a grant:

- These return 403 in every format (`json`, `table`, `csv`, `pdf`, `xlsx`): aged receivables, balance sheet, income statement, contact balances, cash forecast, and the hidden customer's statement. The hidden invoice is also refused.
- The invoice list does not show it.
- Sources the hidden invoice does not reach stay open with the same figures: cash flow (closing 1,130.00), the visible customer's statement (closing 0), and the reconciliation (`proof_review` CURRENT).
- The dashboard returns 200 and withholds only `income`, `receivables`, `top_customers` and `recent_activity`. Cash (1,130.00), payables and monthly net cash stay visible; March revenue is null.
- No response contains the hidden contact or matter ID, the invoice ID or number, the name "Sealed", or the amounts 565 / 500.00 / 65.00.
- After the owner grants the accountant the matter, aged receivables open and show 565.00.

## Results

Run on 2026-12-08 against `dev` at `1439c4a` plus this branch's test-only commit (go1.26.11, Docker 29.9.3, PostgreSQL 15 via testcontainers):

| Command | Result |
|---|---|
| `go test -p 1 -race -tags 'ee integration' -run TestFinanceCheckpointB -count=1 ./cmd/api/` | pass (16.0s) |
| `go test -p 1 -race -tags 'ee integration' -count=1 ./cmd/api/` (whole package, shared env change) | pass (47.1s) |
| `go build ./... && go build -tags ee ./...`, `go vet ./... && go vet -tags 'ee integration' ./...` | pass |
| `make lint` | 0 issues |
| `go test -tags ee ./cmd/... ./ee/... ./docs/` | pass |
| Mutation: aged receivables ignores `row.Restricted` (`ee/finance/internal/accounting/operating_reports.go`) | test fails: accountant gets 200 instead of 403 on aged receivables; restored afterwards |

No product bug was found.

Behaviour worth knowing: an allocation made later with `POST /payments/{id}/allocate` takes effect on the later of the payment date and the day it is made. A March receipt allocated in December therefore appears on the December statement, not the March one. The checkpoint allocates on receipt (`allocations` on `POST /payments`), as a clerk recording the receipt would.
