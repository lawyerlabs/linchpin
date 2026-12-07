# ADR-005: In-process modules, entitlement and distribution

**Status:** Accepted
**Date:** 2026-12-02
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-006](adr-006-trust-module.md), [ADR-003](adr-003-optional-trust-distribution.md)
**Tracking:** #158

## Context

Some capabilities are paid add-ons. Finance is the first module and entitlement consumer. They must sometimes commit ledger writes atomically with core data. ADR-003's probes showed that runtime plugins (`internal/plugin`) run in a separate HTTP process and cannot commit a journal, audit record, and operation result in one transaction. Customers run the product hosted and self-hosted. The core is Apache 2.0-licensed, and releases before the Apache change, including v0.1.0, are MIT.

## Decision

Two extension mechanisms. Each has one job.

| Mechanism | Use | Runs |
|---|---|---|
| **Module** | Paid or optional capability that touches core data or money (Trust) | In the API process, inside the host's database transaction |
| **Runtime plugin** | Outbound integrations (CanLII, calendar, e-sign, accounting export) | Existing `internal/plugin` runtime |

Core jurisdiction packs (#143) were dropped after #165 removed Estonia; regulator rules inside a module (such as LSO in ADR-006) remain internal to that module.

### Module contract

A module registers at compile time with a single `Register(host)` call. It declares:

- an ID and a version
- routes, permissions, and navigation entries
- a migration directory with its own version marker
- capabilities shown to the frontend

The host exposes narrow services only, such as journal posting inside a caller-owned transaction, audit, and permission checks. A module never imports another module.

### Entitlement

A per-tenant `tenant_modules(module_id, entitled, enabled, enabled_by, enabled_at)` record. Entitlement gates modules only. Core features are never gated. An entitled tenant's owner or admin enables the module. Disabling a module hides its routes and navigation and keeps its data. On hosted, the operator sets entitlement. On self-host, a signed licence file sets it for paid modules. The assistant is not paid: its entitlement is the email unlock in ADR-012's 2026-12-06 amendment, which uses a non-expiring receipt.

### Distribution

- The public repo builds the Apache 2.0 core. All first-party modules live in `ee/` directories under their own licence (`ee/LICENSE`), whether paid or free. They are not open source. The default build excludes `ee/`, and the module build includes it through a build tag.
- The paid build is the core plus a generated imports file that registers the licensed modules.
- Hosted and paid self-host both run the paid build.
- The database stores a capability marker for each enabled module. A build without that module refuses to start against that database. This is ADR-003's downgrade guard.

### Phasing

1. **Hosted only.** The paid build runs only on our hosting. The operator sets entitlement. No licence file exists yet.
2. **Paid self-host, later.** Start this phase when a self-host customer needs a paid module. It adds the signed licence file, its verification in every binary (API and migrator), and expiry behaviour. On expiry, module data stays readable and module writes stop. A lapsed licence never locks a firm out of its own records.

## Public contract and Go `internal/` packages

Go only lets code inside `github.com/lawyerlabs/linchpin` import that module's `internal/` packages. A module in a private repository is a separate Go module, so it cannot import core internals such as `internal/accounting` or `internal/database`. The implementation uses option A in `pkg/moduleapi`. The alternatives considered were:

| Option | How | Cost |
|---|---|---|
| **A. Public host API** (recommended) | Core publishes the narrow host services (transactional journal posting, audit, permission checks, matter lookup) as interfaces in a non-internal package, for example `pkg/moduleapi`. Modules import only that package. | The host API becomes a versioned public contract. That matches the decision above, which already limits modules to narrow host services. |
| B. Copy into the tree | The paid build copies each private module into `internal/modules/<id>` before compiling. | Modules can reach any core internal, so the narrow-services rule is enforced by review only. Private code passes through the core tree during the build. |
| C. Single private module path | Private repos declare packages under the core module path and the build stitches them in with `go.work`. | Fragile tooling, and still exposes every internal. |

## Consequences

- Module code is reviewed and released with the build. Third parties cannot ship modules; they ship runtime plugins.
- Two artifacts per release: core and paid. CI builds both. Until phase 2, the paid artifact is published only to our hosting.
- The frontend loads module routes only when they are present in the build and the tenant has the module enabled.

The signed online check-in and bounded offline receipt implement #241 for hosted and self-hosted managed installations.
