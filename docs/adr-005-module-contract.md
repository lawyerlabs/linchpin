# ADR-005: In-process modules, entitlement and distribution

**Status:** Accepted, amended 2026-12-07 (see [Amendment: first-party modules in `ee/`](#amendment-2026-12-07-first-party-modules-in-ee))
**Date:** 2026-12-02
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-006](adr-006-trust-module.md), [ADR-003](adr-003-optional-trust-distribution.md), [ADR-013](adr-013-finance-module.md)
**Tracking:** #158

## Context

Some capabilities are paid add-ons. Finance is the first module and entitlement consumer. They must sometimes commit ledger writes atomically with core data. ADR-003's probes showed that runtime plugins (`internal/plugin`) run in a separate HTTP process and cannot commit a journal, audit record, and operation result in one transaction. Customers run the product hosted and self-hosted. The core is Apache 2.0-licensed, and releases before the Apache change, including v0.1.0, are MIT.

## Decision

Two extension mechanisms. Each has one job.

| Mechanism | Use | Runs |
|---|---|---|
| **Module** | Paid or optional capability that touches core data or money (Trust) | In the API process, inside the host's database transaction |
| **Runtime plugin** | Outbound integrations (CanLII, accounting export). Calendar sync ([ADR-015](adr-015-calendar-module.md)) and e-sign ([ADR-016](adr-016-esign.md)) are modules | Existing `internal/plugin` runtime |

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

## Amendment 2026-12-07: first-party modules in `ee/`

The import options above assumed modules live in private repositories as separate Go modules. First-party modules now live in `ee/` inside the core Go module, and CI rejects any `go.mod` or `replace` under `ee/`. Go therefore lets them import core `internal/` packages. This amendment sets the rule for that case.

### Imports

- A first-party module in `ee/<id>` may import core `internal/` packages that its own allowlist names. A test in the module fails on any core import outside that list. Adding a package to the list is a reviewed change.
- A module never imports another module. Module-to-module work goes through the host.
- The plain core build never depends on `ee/`. A CI check fails if `go list -deps` on the core binaries, built without the `ee` tag, includes any `ee/` package.
- Module-specific types live in the module, not in core packages such as `internal/models`. Otherwise module code would ship in the Apache 2.0 core.
- `ee/assistant` keeps its stricter rule (only `pkg/moduleapi`) by choice. Its existing test enforces that.
- `pkg/moduleapi` remains the contract for anything outside this repository. Third parties still ship runtime plugins.

This is option B's review-only weakness, closed by the allowlist test. It is chosen over option A for first-party modules because publishing a host interface for every core package a large module uses (Finance uses about ten) would create a large versioned contract that protects nothing: core and module build and test together in one CI run.

### Per-tenant migrations

Core keeps one PostgreSQL schema per workspace (`create_tenant_schema`). A module's migrations run once in `public`, which cannot hold per-workspace tables. Modules therefore get a second migration set:

- `moduleapi.Module.TenantMigrations` holds SQL applied inside each workspace schema.
- The host applies it when it creates a workspace schema, inside the same transaction, and to every existing workspace when the module's migrations run.
- Each workspace schema holds its own `module_migrations(module_id, migration, applied_at)` table. Each applied file is recorded there per module and file, so a rerun is a no-op and later migrations reach every workspace. No public tracking table is needed.
- Every workspace gets a module's tables when the module is installed in the build, whether or not that workspace has enabled it. Entitlement still gates routes and writes. Workspace schemas therefore never differ by enablement history.
- Disabling a module keeps its tables and data, as above.
- Startup checks that every shipped tenant migration has an applied record; it does not inspect schema contents or detect edits to applied files. Shipped migration files are immutable: subsequent changes use a new migration file.
- Tenant migrations are forward-only: there is no down step, so reversing a change takes a new forward migration.
- Tenant migrations resolve unqualified application tables only in the workspace schema. Shared references require explicit `public.` qualification. Migration SQL is trusted build code; the search path prevents accidental fallback, not explicitly qualified access.

Finance ([ADR-013](adr-013-finance-module.md)) is the first user. Trust accounting ([ADR-006](adr-006-trust-module.md)) is a separate module and uses the same mechanism.

### Frontend

Module screens live under `ee/<id>/frontend/`. Only the ee frontend build links them into the app's routes. The core frontend image ships none of them, and the path-based licence boundary in `LICENSE` section 4 applies without change.
