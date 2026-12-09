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
