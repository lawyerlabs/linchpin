# ADR-006: Trust accounting module

**Status:** Accepted. Supersedes [ADR-003](adr-003-optional-trust-distribution.md)
**Date:** 2026-12-02
**Related:** [ADR-005](adr-005-module-contract.md), #99, `internal/legalaccounting`
**Tracking:** #159

## Context

Law-firm tenants hold client money in trust. In Ontario, LSO By-Law 9 requires client trust ledgers, trust journals, monthly three-way reconciliation, and approval and audit evidence. ADR-003 proposed a separate trust-enabled build. Its probes confirmed that atomic trust posting needs an in-process host transaction. ADR-005 now provides that as a general module mechanism.

## Decision

Trust is the first [ADR-005](adr-005-module-contract.md) module. It is paid, in a private repo, and enabled per tenant.

- **Posting:** one host operation in one database transaction. It checks matter ownership, approval, and available client funds, then writes the allocation, a balanced journal, the audit evidence, and the operation result together. A retry after a lost acknowledgement returns the original committed result. These are ADR-003's criteria, unchanged.
- **Ledger:** trust uses the core journal engine and dedicated trust accounts. Ordinary posting paths reject trust accounts.
- **Contracts:** the module implements the interfaces in `internal/legalaccounting`: `RestrictedJournalPoster`, `TrustLedgerReader`, `TrustReconciler`, `AuditRecorder`, `PermissionChecker`. The interfaces stay in core. The implementations move to the module.
- **Jurisdiction:** regulator rules are packs inside the module. The LSO pack ships first. Other law societies are not in v1.
- **Billing link:** core bills can request a trust-to-operating transfer only through the module. Without the module, bills never touch trust.

## What ADR-003 still governs

Its downgrade guard (capability marker plus refusing to start), its release and recovery evidence list, and its rule that core images must not contain trust code. ADR-005's private-repo distribution meets the image rule.

## Consequences

- #99's acceptance criteria move to this module's release.
- Legal and compliance sign-off on the LSO pack is a release gate. This ADR does not certify compliance.

## Success measure

An LSO-compliant trust release: client ledgers, trust journal, monthly three-way reconciliation, and an approval-gated, idempotent transfer.
