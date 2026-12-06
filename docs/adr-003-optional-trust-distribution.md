# ADR-003 · Optional trust distribution

**Superseded by [ADR-006](adr-006-trust-module.md), 2026-12-02.** Originally proposed for owner review, 2026-11-28. Engineering recommends an explicit trust-enabled build. The standard release owns clients, matters and ordinary invoices. Both distributions use the same matter IDs. Release acceptance remains open under #99.

## Distribution boundary

Build the trust-enabled API with in-process trust route and permission registration. Stage the trust frontend routes and components and the trust migration directory only in the enabled build. Keep the core migration sequence common to both distributions. Produce identifiable, version-matched API, migrator and frontend artifacts. Installing the enabled distribution still requires explicit tenant enablement and user authorization.

Implement posting as a single host operation. It must check matter ownership, approval and available funds, protect ordinary posting paths into trust accounts, and commit the allocation, validated balanced journal, audit evidence and payload-bound operation result on the same database transaction. A retry after lost acknowledgement must return the original committed result.

## Why this fits the current fork

OA's journal repository accepts a caller-owned transaction in `CreateJournalEntryTx`. The application service must still perform journal validation and the posting checks. Plugin routes run in a separate HTTP runtime. The SDK exposes journal reads and a loopback HTTP client, but the host has no command that performs the entire trust posting. Adding that command to the trust-enabled backend would still require a separate host build. The plugin UI registry also expects components registered by the operator at build time. Reconsider the external plugin if a supported host command and independently deliverable UI satisfy the same release and transaction criteria.

## Feasibility evidence

Disposable builds used OA `97dc44aa` and SDK `c62b1e1`. All records and build markers were synthetic.

| Probe | Observed result |
|---|---|
| API artifacts | Built `./cmd/api` twice. A probe file guarded by `//go:build oa_trust_probe` registered a marker flag referencing `internal/legalaccounting`. The untagged binary contained neither the marker nor that package path. The tagged binary contained both. |
| Frontend artifacts | Built the existing SvelteKit frontend with `bun run build:prepared` before and after staging a marker route in the disposable build inputs. Core output contained no marker. Enabled client chunks and the server route manifest contained it. |
| Host transaction | On a migrated disposable PostgreSQL 16 database, validated a CAD journal and used the existing journal writer alongside allocation, audit and operation-result fixtures. An error after the final write left zero journals, lines and fixtures. Success produced one journal, two lines and three fixtures. A sequential replay returned without duplicating any row. This probe covers transaction scope. Authorization, concurrent reservations and conflicting payloads require the production workflow tests. |
| External runtime | The host runtime auth/isolation and compatibility tests and the SDK test suite passed. Inspection of the host routes and SDK confirmed the missing atomic command. A plugin manifest can declare a migration path; the declaration alone supplies no evidence of executing, upgrading or recovering a trust schema. |

## Release and recovery evidence still required

- Keep trust UI sources out of the core route tree during the build and trust migrations out of the core image's copied migration directory. Verify the contents of final images and the installed API, frontend and database.
- Write a durable database capability/version marker when enabling the trust schema. Both the installer/migrator and the API must discover it read-only before any writes, plugin startup or scheduler activity. A core artifact encountering trust records must stop and identify the compatible enabled version. Test restoration of access using that version. A binary released before the capability check cannot enforce it. Mark those downgrade targets unsupported and have the deployment tooling reject them before switching artifacts.
- Publish operator build and install commands once the targets exist. Exercise fresh installs, core and enabled upgrades, transition from core, interrupted operations and recovery using disposable data. Demonstrate ordinary billing in both distributions and the full authorized posting and retry in the enabled one.

The probes did not install a trust distribution or operate on Signal's records. This assessment can proceed independently of the ordinary matter-billing implementation in #100.
