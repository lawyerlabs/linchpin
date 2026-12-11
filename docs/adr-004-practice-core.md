# ADR-004: Practice core

**Status:** Accepted
**Date:** 2026-12-02
**Related:** [ADR-005](adr-005-module-contract.md), [ADR-006](adr-006-trust-module.md), [ADR-007](adr-007-tenant-credentials.md), #143, #100
**Tracking:** #155, #156, #157, #143

## Context

The fork began as an Estonian accounting product. About 60k of 82k non-test Go lines in `internal/` are financial, much of it Estonia-specific (KMD, TSD, EMTA, SmartAccounts cutover). The intended users are small law and consulting practices, whose daily work is clients, matters, documents, time, and billing. The practice packages (`contacts`, `documents`, `tenant`, `auth`, `workspace`) already import no accounting code. Matters exist (migration 077); time entries, tasks, conflicts, and intake do not.

## Decision

The product is practice-first. The core includes both practice management and general books.

**Practice core (v1):**
- clients, matters, documents
- time and expense entries
- bills from billable WIP
- tasks and deadlines
- conflict checks
- client intake

**Books core:** ledger, invoicing and posting, payments, banking, reports, tax codes, assets. Bills post to the ledger through the existing posting service. Books ship with practice features, not after them.

**Quotes** become matter fee estimates and proposals.

**Deleted:** inventory, orders, Estonian payroll and TSD, the SmartAccounts/Merit cutover. Git history keeps them. A future need returns as an [ADR-005](adr-005-module-contract.md) module.

**Tenant profiles** (`legal`, `consulting`) seed defaults: the label for "Matter", which modules are offered, conflict checks on or off, and the chart-of-accounts template. Every default can be edited in tenant settings. The code always calls the entity `Matter`; the UI label is a setting.

**Jurisdiction:** #165 removed the Estonian pack, so core targets Ontario (CA-ON) directly without a jurisdiction-pack registry (#143). Any future second jurisdiction will get its own ADR.

## Boundary rule

Practice packages must not import books packages. Books reads practice data, such as a matter on an invoice line, through narrow interfaces. `internal/legalaccounting.ClientMatterLookup` is the precedent. A CI import test enforces the rule.

## Consequences

- The tenant chart of accounts stays in core. It is seeded per profile rather than hardcoded (`tenant/repository_gorm.go:71`).
- Navigation and dashboard render from the profile and enabled capabilities. [ADR-009](adr-009-practice-navigation.md) sets the layout.
- Integrations such as accounting export and CanLII are runtime plugins, not core features. Calendar sync
  ([ADR-015](adr-015-calendar-module.md)) and e-sign ([ADR-016](adr-016-esign.md)) are modules instead.
- Payroll is out of scope for practice v1. [ADR-008](adr-008-payroll.md) places it on the books side.
- #143 continues inside the books core, and its Phase 6 and Phase 7 deletions move into this decision.

## Success measure

The first tenant runs its matters day to day: intake through bill.
