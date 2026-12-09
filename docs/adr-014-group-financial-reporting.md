# ADR-014: Group financial reporting across firms

**Status:** Proposed
**Date:** 2026-12-08
**Related:** [ADR-005](adr-005-module-contract.md), [ADR-013](adr-013-finance-module.md), issues #76 and #77

## Context

Finance runs inside one firm per request. `financeHost.ReadLedger` opens a read-only, repeatable-read transaction, checks the caller's live tenant, membership, role and module receipt, and hands the module that firm's schema. A module cannot name another firm's schema, and that is deliberate.

The fork's `reports/consolidated.go` summed the trial balance, balance sheet and income statement across every firm the user belonged to. It had no intercompany eliminations, no currency translation and no separate authority to combine firms. It was not ported.

Firms that share an owner want one set of statements for the group. Combining firms' books discloses each firm's confidential records to the group report's readers, so belonging to each firm is not, by itself, enough authority.

## Decision

### Authority

- A **reporting group** is a named set of two or more firms. Only a user who is an **owner of every firm** in the group can create it, change its members, view its reports or manage its mappings and rates.
- Eligibility is checked live on every request, in every member firm: the firm is active, the user's membership is active with the owner role, and the firm's Finance receipt allows reads. If any member firm fails, the whole group request is refused (403). The response names no firm the user can no longer see.
- Removing the user's owner role, deactivating them, or deactivating a firm takes effect on the next request. Nothing is cached.

### Host operation

- The host adds `financeHost.ReadGroup(ctx, groupID, fn)`. It opens **one** read-only, repeatable-read transaction, loads the group, runs the existing `financeAccess` checks for each member firm with the owner-role rule, and calls `fn` with the transaction and the member firms' IDs, schemas and base currencies. Schemas come from the tenant rows, never from the request.
- All firm schemas live in one PostgreSQL database, so a single snapshot covers every firm. Every per-firm report in the group sees the same moment.
- The module runs its existing per-firm report code against each schema with the caller as actor, so matter restrictions apply per firm exactly as they do today. An owner normally sees every matter. If a future role change means a source would be hidden, the per-firm report refuses and the group refuses with it.
- Alternative considered: give the module a list of firms and let it open its own transaction per firm. It was rejected because the module would then hold schema selection, and separate transactions give inconsistent cutoffs.

### Storage

- Groups and their members live in the public schema: `finance_reporting_groups` and `finance_reporting_group_firms`. The host reads and writes them and holds group authority, but Finance ships the SQL as its public module migrations (`ee/finance/public`). The core edition therefore has no Finance tables, and only builds that install Finance create them.
- Group-level consolidation data (intercompany mappings, account mapping overrides, translation rates and manual adjustments) also lives in public tables keyed by group. It never writes to a member firm's books.

### Audit

- Each group report or download writes one audit entry in every member firm: user, group, report, cutoff and format. It records no amounts.

### Accounting policy (first version)

- **Perimeter:** wholly owned or commonly controlled firms only. Partial ownership, non-controlling interests and changes to the perimeter during the period are out of scope. A group marked with any of these is refused, not labelled consolidated.
- **Cutoff:** one `as_of_date` for the balance sheet and trial balance, and one period for the income statement, applied to every firm. Firms with a different fiscal year-end are reported on the group's dates.
- **Chart mapping:** accounts combine by account code and type. An override maps a firm's account to a different group code. A code whose type differs between firms is an unresolved difference.
- **Currency:** the group has one reporting currency. Balance-sheet amounts translate at the closing rate on the cutoff, income-statement amounts at the period's average rate, and equity at historical rates. The difference is shown as a cumulative translation adjustment in equity. Rates are entered on the group with a source and date. A missing required rate blocks the final report.
- **Eliminations:** in each firm, the owner marks which contact represents another group firm and which accounts are intercompany. Reciprocal receivables and payables, and revenue and expenses, between mapped contacts are eliminated. The parent's investment is eliminated against the subsidiary's equity when both are mapped. Anything that does not reconcile is listed as an unresolved difference. Nothing is matched by name or equal amount.
- **Final or draft:** a report with unresolved differences or missing rates is a draft and says so. Only a report with neither is labelled consolidated.

### Output

- Each statement shows, per line: each firm's source amount, its translated amount, elimination and adjustment columns, and the consolidated total. Each amount links to the per-firm report, rate or adjustment behind it.
- The response records its inputs: group, member firms, cutoff, reporting currency, the rates used and the adjustment IDs.

## Consequences

- One new host method and two public tables shipped by Finance. Group authority stays in the host, as firm authority does today.
- The owner-of-every-firm rule excludes accountants and finance staff who aren't owners. A delegated group permission can be added later without changing the host operation.
- A two-firm synthetic integration test must prove allowed aggregation, revocation in one firm, and refusal for a user who is not an owner of every firm before #76 closes.
- #77 builds the statements on `ReadGroup` with this policy.

## Implementation (#77, first version)

These rules make the accounting policy above exact. They are implemented in `ee/finance/internal/consolidation` (pure arithmetic) and the group report handlers. Amounts inside the engine are signed debit-positive (debit minus credit); statements flip credit-normal sections for display.

### Period and inputs

- Every statement is built from one consolidation of a period `start_date`..`end_date`. The balance sheet and trial balance take `as_of_date` as the end and an optional `start_date`, which defaults to 1 January of the `as_of_date` year. The income statement takes `start_date` and `end_date`. There is no per-group fiscal-year setting yet.
- Each firm's source comes from its own per-firm reports, run with the caller as actor in the `ReadGroup` snapshot: the trial balance at the end date for asset, liability and equity accounts, and the income statement for the period for revenue and expense accounts. The ledger has no closing entries, so revenue and expense before `start_date` are collapsed into one **opening retained earnings** equity line per firm (cumulative net income at the end date minus the period's net income).
- Accounts combine by group code and account type. The group code is the firm's account code unless an account map overrides it. If one group code carries different account types, the report lists an `account_type_conflict` issue and the lines stay separate.

### Translation

- Rates are matched on exact date only. Nothing falls back to a nearby date or another rate type.
  - **closing** rate dated the end date: asset and liability accounts.
  - **average** rate dated the end date: revenue and expense activity for the period.
  - **historical** rate dated the day before `start_date`: every equity account and opening retained earnings.
- A firm whose base currency equals the group's reporting currency uses rate 1 with source `identity`, and its amounts are copied unrounded. Other translated amounts are rounded per line to 2 decimal places, half away from zero.
- Each rate a firm needs is listed in the response with its type, date, value, source and rate ID, or with status `missing_rate`. A missing rate leaves that firm's translated cells for the affected accounts empty (`null`), never filled with another rate, and the report is a draft.
- **Translation difference:** each firm gets one cumulative translation adjustment (CTA) equity line equal to the negative of the sum of its translated lines, so each firm's translated column balances. It also absorbs translation rounding. For a firm in the reporting currency it is exactly zero. If any of the firm's rates is missing, the firm has no CTA amount.

### Eliminations

- A firm's counterparty is the group firm its contact maps name. A firm whose contact maps name more than one counterparty cannot attribute its intercompany accounts, so they are unmatched.
- Reciprocal pairs, each firm's intercompany account per kind: receivable (A) with payable (B), revenue (A) with expense (B), investment (A) with equity (B). A pair forms only when A's counterparty is B, B's counterparty is A and both accounts are marked.
- Amounts are compared after translation. A pair is:
  - `matched` when A's and B's translated amounts net to exactly zero. Each side then gets its own elimination line that reverses it in full: source firm, account, group code, counterparty firm, amount and mapping (`receivable/payable`, `revenue/expense` or `investment/equity`).
  - `unbalanced` when they do not net to zero. Nothing is eliminated.
  - `unmatched` when the reciprocal mapping, the counterparty's account or a unique counterparty is missing. Nothing is eliminated.
  - `missing_rate` when either side has no translated amount. Nothing is eliminated.
- Unbalanced, unmatched and missing-rate pairs are listed with their amounts and make the report a draft; they are never dropped.
- Intercompany revenue and expense before `start_date` stay inside opening retained earnings and are not eliminated.

### Adjustments

- Group adjustments (`finance_group_adjustments`) are in the reporting currency and appear in their own column. An adjustment applies when its effective date is on or before the end date. A revenue or expense line dated before `start_date` applies to opening retained earnings instead, so the income statement only shows adjustments within the period.
- An adjustment whose debits and credits differ is listed as `unbalanced`, not applied, and the report is a draft. Phase A reads adjustments; it adds no endpoint to create them.

### Status

- A report is `consolidated` only when every rate is present, every intercompany pair is matched, no adjustment is unbalanced and no account type conflicts. Otherwise it is `draft` and lists each issue. The three statements come from the same consolidation, so an issue in any of them makes all three draft.
- A group with an unsupported structure (partial ownership, non-controlling interest or perimeter change) is refused with 400 and produces no statement.

### Known limitations of v1

These reports are management reports. They are not financial statements prepared under IFRS or ASPE until the limits below are lifted.

1. **Equity rate.** Equity and opening retained earnings use the rate dated the day before `start_date` (the prior period's closing rate) as an approximation. This is not the true historical rate: IAS 21 practice translates share capital and pre-acquisition reserves at the contribution or acquisition date rates. Translation differences from earlier periods fold into opening equity; they are not kept as a separate cumulative translation reserve (which IFRS reclassifies to profit or loss on disposal).
2. **Unrealised intragroup profit.** Profit on intragroup assets still held, such as inventory or fixed assets, is not eliminated, although IFRS 10 requires it. Only matched balances and matched income/expense pairs are eliminated.
3. **No goodwill or non-controlling interest.** The perimeter is wholly owned. An acquired subsidiary whose investment differs from its equity stays `unbalanced`, and the report stays draft; nothing is plugged.
4. **Current-rate method only.** Every firm is translated as an IAS 21 foreign operation (a self-sustaining operation under ASPE 1651). The temporal method for ASPE integrated operations is not supported.
5. **One counterparty per firm.** A firm can map its intercompany contacts to only one counterparty firm. In a group of three or more where a firm trades with two others, its pairs stay `unmatched` and the report stays draft.

### Invariants (tested)

- Consolidated debits equal credits.
- Consolidated assets equal liabilities plus equity, where equity includes opening retained earnings, current period earnings and CTA.
- Income statement net income equals the period movement in retained earnings: total equity less opening equity (all equity lines at the start) less CTA.
