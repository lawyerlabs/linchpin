# ADR-008: Payroll through journal import and an Ontario calculator

**Status:** Accepted
**Date:** 2026-12-02
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-005](adr-005-module-contract.md), [ADR-007](adr-007-tenant-credentials.md)
**Tracking:** #161

## Context

The inherited Estonian payroll was deleted before v0.1.0. Linchpin now has no payroll, and the Canadian law firms it targets (1 to 20 people, Ontario first) still have to book payroll in their ledger.

Running payroll end to end in Ontario means:
- federal and Ontario income tax withholding, from the CRA's T4127 formulas, which are published in a new edition each January and July;
- CPP, CPP2 and EI;
- the Ontario Employer Health Tax;
- vacation, statutory holiday and termination pay under the Employment Standards Act;
- PD7A remittances, Records of Employment, T4 and T4 Summary filing, and paying staff by direct deposit.

Errors carry CRA penalties. Under ITA s.227.1, corporate directors are personally liable for unremitted source deductions, and many law firms are professional corporations whose lawyer-owners are the directors.

A full build is estimated at 4 to 6 engineer-months, plus 4 to 8 engineer-weeks a year to keep correct. Canadian payroll providers charge roughly CA$20 to $40 a month plus $4 to $6 per employee. Most of their work is filing, money movement and support, not the deduction maths. The CRA tables themselves are free.

The research behind this decision is summarised in #161.

## Decision

Linchpin does not run payroll end to end. It ships two pieces. The calculator is the priority; the journal import follows and reuses the calculator's posting path.

### 1. Payroll journal import (books core)

A firm that runs payroll with any provider (for example Wagepoint, Rise, Payworks or Knit) imports each pay run as one balanced, posted journal entry.

- **Formats.** The first parsers are Wagepoint's "Posting journal" CSV and a generic CSV with the columns `pay_run_id, pay_date, code, name, kind, amount[, department]`. Each parser produces a normalized pay run made of earnings, benefits, deductions, employer contributions and net pay lines.
- **Mapping.** Each tenant saves a mapping from provider code (and optionally department) to an account and cost centre. An unmapped code blocks posting and appears in the dry-run preview.
- **Posting.** Each pay run becomes one entry, posted in one transaction, all or nothing. It carries a unique `provider:pay_run_id` source reference. Importing the same pay run again is rejected, and the error names the existing entry.
- **Reconciliation.** The imported gross, deductions, employer contributions and net pay must equal the provider's totals for each pay run. The source file is attached to the entry.
- **Shared posting path.** The calculator builds the atomic, source-referenced pay-run posting; the import reuses it.
- **Base.** The import extends `ImportJournalEntriesCSV` (`internal/accounting/journal_import.go`). That function needs four additions: a text source reference (today `source_id` must be a UUID), duplicate detection, all-or-nothing posting, and saved mappings.
- **Accounts.** #161 adds Receiver General payable, EHT payable, vacation pay payable and net pay clearing to the Ontario chart-of-accounts template. The existing bank reconciliation clears them when the net pay, PD7A and EHT payments arrive.
- **Gating.** It is core: jurisdiction-neutral and never gated by entitlement (ADR-005).

### 2. Payroll calculator (Ontario, books core)

This piece is for firms with a few staff and no payroll provider.

- **Calculates:** gross pay, CPP, CPP2, EI, and federal and Ontario income tax from T4127, plus vacation pay.
- **Produces:** a pay stub, the pay-run journal, posted through the same path as the import, and the monthly PD7A remittance amount.
- **Exports:** Record of Employment and T4 data, which the firm files itself through ROE Web and the CRA.
- **Labelling:** the product describes it as a calculation aid. The firm verifies the amounts before paying staff or remitting.
- **Lives in:** books core, since #143 dropped the jurisdiction-pack seam after #165 removed Estonia. The calculation engine (T4127 maths and PDOC test vectors) has no dependency and starts first. Rates and formulas are dated data, so a T4127 edition is a data and test update.

### Not in scope

- Direct deposit, or any movement of the firm's money.
- Remitting to the CRA on the firm's behalf.
- Electronic filing of ROEs, T4s or T4 Summaries.
- Payroll as an ADR-005 paid module. Both pieces post through core; neither needs a module.

### Provider connectors

API connectors are runtime plugins that use ADR-007 credentials. A connector fetches a provider's pay-run data and returns a normalized pay run; core maps and posts it through piece 1. Rise comes first, and only if customers ask, because it is the only provider found that publishes a pay-run register API every customer can use. Wagepoint's public API has no pay-run results, and ADP's and QuickBooks Payroll's payroll APIs are for approved partners only.

## Consequences

- ADR-004's "Payroll is out of scope" still holds for practice v1. This ADR places payroll on the books side.
- **Calculator acceptance.** For every T4127 edition, the calculator matches the CRA's Payroll Deductions Online Calculator (PDOC) on a fixed set of test vectors. Releases that span an edition date must ship the new edition. That is about 1 to 2 weeks of work each January and July.
- **Import acceptance.**
  - Imported pay runs reconcile to the provider's totals.
  - Duplicate imports are rejected.
  - In the demo data, Receiver General payable returns to zero after a recorded remittance.
  - The mapping table has tenant-isolation tests.
- Payroll files contain employee personal information. The source file attached to an entry follows the existing document access rules. A connector's data-egress acknowledgement (ADR-007) must say that payroll data is involved.
- Estimated size: 6 to 10 weeks for the calculator (priority). Its engine has no blockers and can start now (#143 dropped the Phase 2 pack seam). The journal import adds about 2 to 3 weeks on top of the shared posting path and is not blocked by #160.
- **Revisit** full payroll (deposit, remitting and filing) only with sustained customer demand. It would then use a licensed calculation engine and need a new ADR, with legal and insurance review.

## Open questions

- Get a real Wagepoint posting-journal export before writing its parser.
- Confirm the 2026 CPP, CPP2 and EI figures on canada.ca before any test fixture uses them.
- Ask an accountant how partner draws in professional corporations and salaried associates should map, including for EHT.
- Decide whether to keep `plugin.SlotPayroll` (`internal/plugin/service.go`) for the calculator's UI or remove it.
