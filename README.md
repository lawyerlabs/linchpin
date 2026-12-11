# Linchpin

Self-hosted practice management for Ontario law firms and other small professional firms. Linchpin started as a standalone Canadian fork of [HMB-research/open-accounting](https://github.com/HMB-research/open-accounting) at commit `8f0d27ef`.

[![CI](https://github.com/lawyerlabs/linchpin/actions/workflows/ci.yml/badge.svg)](https://github.com/lawyerlabs/linchpin/actions/workflows/ci.yml)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](https://www.apache.org/licenses/LICENSE-2.0)
[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go)](https://go.dev/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16+-4169E1?logo=postgresql&logoColor=white)](https://postgresql.org/)
[![SvelteKit](https://img.shields.io/badge/SvelteKit-3-FF3E00?logo=svelte&logoColor=white)](https://kit.svelte.dev/)

> **Installing Linchpin for your firm?** You don't need to read the code. Follow [Run Linchpin for Your Firm](SELF_HOSTING.md), a plain-language guide for firms without technical staff. Practice management is free.
>
> **Using an AI agent?** Copy and paste this link to your agent (such as Claude Code or Codex) and ask it to install Linchpin for your firm: `https://github.com/lawyerlabs/linchpin/blob/main/INSTALL_WITH_AN_AGENT.md`. It installs on a server, not your own computer: a new one rented for Linchpin (safest if you're unsure) or one you already have.

> **⚠️ Development Status**
> This project is under active development and not yet production-ready. APIs may change, and features may be incomplete.
> No accountant or practitioner has signed it off for live client or trust records.
>
> Start with [Maintaining Linchpin](MAINTAINING.md) and the [documentation index](docs/README.md). Current caps and gaps live in [Current Product Limits](docs/CURRENT_PRODUCT_LIMITS.md), gate evidence lives in [Development Status](docs/DEVELOPMENT_STATUS.md), and workflow-level proof lives in [Use Case Coverage](docs/USE_CASE_COVERAGE.md).

---

## What is Linchpin?

Linchpin is **practice-first** ([ADR-004](docs/adr-004-practice-core.md)). The matter is the hub. Work, files and people hang off it.

- **Practice core** is always present: clients and matters, matter access, task boards, reviews and workspace files.
- **The core is practice-only.** It has no ledger, invoicing, payments, banking, GST/HST or financial reports. Workspace SMTP settings, the email log and tenant plugins stay in the core. Outbound webhook code exists but no API route is wired to it yet.
- **Trust accounting** for the Law Society of Ontario is a planned module ([ADR-006](docs/adr-006-trust-module.md)). It is not built yet.

Every firm is a tenant in its own PostgreSQL schema. A firm can run Linchpin on its own private server, as described in [Run it for your firm](#run-it-for-your-firm).

## What's in it

> Everything listed here exists in the repository. That does not make each feature production-hardened, accountant-grade or at parity with proprietary products.

### Practice

- **Clients and matters**: tenant-scoped matters, with matter-level access for staff.
- **Tasks and boards**: matter tasks on boards. Columns can hand work to a member or an AI agent.
- **Reviews**: drafts wait for a person to approve them before they take effect.
- **Files**: workspace and matter files that can be shared with a matter or task.
- **AI agents**: a free Workspace Guide in the app; the matter assistant, saved history and agent drafts come from the separate assistant module ([ADR-012](docs/adr-012-ai-assistant-module.md)). Agent members run tasks with scoped, revocable credentials ([ADR-010](docs/adr-010-agent-runner-access.md)). An MCP server (`mcp-server/`) serves outside AI clients.

### Platform

- **Access**: Owner, Admin, Accountant and Viewer roles. JWT sessions with revocable refresh tokens, optional passkeys, and tenant-scoped API tokens for automation.
- **Tenant credentials**: provider keys, such as AI keys, are encrypted per tenant ([ADR-007](docs/adr-007-tenant-credentials.md)).
- **Email**: per-workspace SMTP settings and an email log, plus installation SMTP for password reset.
- **Integrations**: a plugin runtime with UI slots ([Plugins](docs/PLUGINS.md), [Plugin Builder Guide](docs/PLUGIN_BUILDER_GUIDE.md)).
- **Backups (self-host)**: nightly encrypted restic backups of the database, uploaded files and settings, with an optional off-site copy.

### Editions

| Edition | Build | Contains |
| --- | --- | --- |
| Core | default (`go build ./cmd/api`) | Practice core only. No `ee/` code. |
| Official release | `-tags "official ee"` (release images and binaries) | Core plus the AI assistant and Finance (Beta) from `ee/`, each locked until licensed: the assistant by email unlock, Finance by a paid entitlement. |
| ee | `-tags ee` (`make build-ee`) | Core plus `ee/assistant` and Finance from `ee/finance`, for development and tests. |

Code under `ee/` is covered by [ee/LICENSE](ee/LICENSE), not Apache 2.0. See [License](#license).

### Not built yet

Trust accounting, firm document templates ([ADR-011](docs/adr-011-document-templates.md)), scripted restore for self-hosted installs, and API routes for the existing outbound webhook code. [Current Product Limits](docs/CURRENT_PRODUCT_LIMITS.md) lists the rest.

---

## Run it for your firm

[Self-Hosting](SELF_HOSTING.md) is a plain-language guide for a firm without technical staff. It covers a private network with Tailscale, a DigitalOcean server, the install script, staff accounts, backups and updates. The files are in [`deploy/selfhost/`](deploy/selfhost/).

[Deployment](docs/DEPLOYMENT.md) covers other ways to run it.

## Try the demo locally

The core schema starts from one migration, `migrations/001_core.up.sql`. Use a fresh, empty database. Databases migrated by earlier releases are not upgraded in place.

```bash
export DB_PASSWORD=linchpin
docker volume create linchpin-local_postgres_data   # docker-compose.yml expects this volume
docker-compose up -d db
export DATABASE_URL="postgres://linchpin:linchpin@localhost:5432/linchpin?sslmode=disable"
go run ./cmd/migrate -db "$DATABASE_URL" -path migrations -direction up
DEMO_MODE=true DEMO_RESET_SECRET=test-demo-secret go run ./cmd/api
curl -X POST http://localhost:8080/api/demo/reset -H 'X-Demo-Secret: test-demo-secret'
```

Sign in as `demo1@example.com` with password `demo12345`.

## Local development

```bash
# Prerequisites: Go 1.26+, Bun 1.3.5+ (or Node.js 22+), PostgreSQL 16+
export DB_PASSWORD=linchpin
docker volume create linchpin-local_postgres_data   # once; docker-compose.yml expects this volume
docker-compose up -d db
export DATABASE_URL="postgres://linchpin:linchpin@localhost:5432/linchpin?sslmode=disable"
go run ./cmd/migrate -db "$DATABASE_URL" -path migrations -direction up

go run ./cmd/api                                  # terminal 1: API on :8080, Swagger at /swagger/
cd frontend && bun install && bun run dev         # terminal 2: web app on :5173
```

To build the binaries and migrations into a new directory, run `scripts/build-edition.sh OUTPUT VERSION`.

### CLI

`oa` (also built as `oli`) bootstraps a tenant-scoped API token once and uses it for later reads and imports:

```bash
go run ./cmd/oa auth init --base-url http://localhost:8080 --email you@example.com --password 'your-password'
go run ./cmd/oa matters workspace
go run ./cmd/oa contacts import --file ./contacts.csv
```

More commands, including tasks, files, email and plugins, are in [docs/CLI.md](docs/CLI.md).

---

## Technology

| Layer | Technology |
| --- | --- |
| Backend | Go 1.26+, Chi router, pgx/v5, GORM-backed repositories |
| Frontend | SvelteKit 3, Svelte 5, Vite 8, TypeScript 6, shadcn-svelte, SVAR, Paraglide-JS |
| Database | PostgreSQL 16+, one schema per tenant |
| Testing | Go unit and integration tests, Vitest, Playwright |
| Delivery | GitHub Actions, Docker images, Docker Compose |

## Project structure

```
linchpin/
├── cmd/
│   ├── api/            # HTTP API server
│   ├── migrate/        # database migrations
│   ├── oa/             # operator CLI (also built as oli)
│   └── licensing/      # module licensing authority
├── internal/
│   ├── tasks/          # matter tasks, boards, reviews, handoffs, agent runs
│   ├── workspace/      # matter assignments
│   ├── documents/      # workspace files and sharing
│   ├── modules/        # module registry, editions, licences
│   ├── ai/             # chat agent and LLM-safe DTOs
│   ├── credentials/    # encrypted tenant credentials
│   ├── auth/ passkey/ apitoken/   # sign-in, sessions, RBAC, tokens
│   ├── webhooks/       # outbound webhooks (no routes wired yet)
│   └── contacts/ email/ tenant/ plugin/ ...
├── pkg/moduleapi/      # contract between the core and in-process modules
├── ee/                 # not open source; see ee/LICENSE
│   ├── assistant/      # AI assistant module
│   └── finance/        # Finance module (ee builds only)
├── migrations/         # core schema (001_core)
├── frontend/           # SvelteKit web app
├── mcp-server/         # TypeScript/Bun MCP server
├── deploy/
│   ├── selfhost/       # private-server install, update and backup
│   ├── demo/           # demo server deployment
│   ├── licensing/      # licensing authority deployment
│   └── fleet/          # updates the owner's own servers on each stable release
├── scripts/            # build, test, backup and release scripts
└── docs/               # documentation and ADRs
```

## Documentation

| Document | Description |
| --- | --- |
| [Documentation index](docs/README.md) | Where everything lives |
| [Self-Hosting](SELF_HOSTING.md) | Plain-language guide for running Linchpin for one firm |
| [Deployment](docs/DEPLOYMENT.md) | Local, Docker and production operation |
| [Architecture](docs/ARCHITECTURE.md) | System boundaries, tenant flow and test gates |
| [API Reference](docs/API.md) | REST API (Swagger UI at `/swagger/` on a running server) |
| [CLI Guide](docs/CLI.md) | API-token bootstrap and `oa` commands |
| [Plugins](docs/PLUGINS.md) | Plugin manifests and runtime |
| [Current Product Limits](docs/CURRENT_PRODUCT_LIMITS.md) | Current caps and gaps |
| [Use Case Coverage](docs/USE_CASE_COVERAGE.md) | Use cases and their test evidence |
| [E2E Testing](docs/demo-e2e-testing.md) | Resettable demo test coverage |

### Architecture decisions

In this table, "Not built" means the decision stands but no code for it is in this repository.

| ADR | Decision | Status |
| --- | --- | --- |
| [001](docs/adr-001-cli-bank-statement-import.md) | CLI agent bank statement import | Accepted. Banking code is not in this repository (Finance, [ADR-013](docs/adr-013-finance-module.md)) |
| [003](docs/adr-003-optional-trust-distribution.md) | Optional trust distribution | Superseded by 006 |
| [004](docs/adr-004-practice-core.md) | Practice core | Accepted |
| [005](docs/adr-005-module-contract.md) | In-process modules, entitlement and distribution | Accepted, amended 2026-12-07 |
| [006](docs/adr-006-trust-module.md) | Trust accounting module | Accepted. Not built |
| [007](docs/adr-007-tenant-credentials.md) | Tenant credentials (BYOK) | Accepted |
| [008](docs/adr-008-payroll.md) | Payroll through journal import and an Ontario calculator | Accepted. Not built |
| [009](docs/adr-009-practice-navigation.md) | Practice-first navigation, with the matter as the hub | Accepted, amended 2026-12-10 |
| [010](docs/adr-010-agent-runner-access.md) | How an AI agent runner gets access to matter work | Accepted |
| [011](docs/adr-011-document-templates.md) | Firm document templates | Proposed. Not built |
| [012](docs/adr-012-ai-assistant-module.md) | AI assistant module, free Workspace Guide and AI off switch | Accepted, amended 2026-12-06 |
| [013](docs/adr-013-finance-module.md) | Finance module | Accepted. In progress under `ee/finance` |
| [014](docs/adr-014-group-financial-reporting.md) | Group financial reporting across firms | Proposed. Owners of every firm; one snapshot across firms |
| [015](docs/adr-015-calendar-module.md) | Calendar module with two-way Outlook sync | Proposed. Not built |
| [016](docs/adr-016-esign.md) | E-signature through a per-firm Documenso | Proposed. Not built |

---

## Configuration

These are the main API settings. [Deployment](docs/DEPLOYMENT.md) and [Self-Hosting](SELF_HOSTING.md) cover the rest.

| Variable | Description | Default |
| --- | --- | --- |
| `DATABASE_URL` | PostgreSQL connection string | _Required_ |
| `PORT` | API server port | `8080` |
| `APP_ENV` | Set to `production` to enable production config validation | unset |
| `JWT_SECRET` | JWT signing key, at least 32 characters when `APP_ENV=production` | development-only fallback outside production |
| `ALLOWED_ORIGINS` | CORS allowed origins; required in production | local dev origins outside production |
| `CREDENTIALS_MASTER_KEY` | Key that encrypts tenant credentials | unset |
| `WEBAUTHN_RP_ID`, `WEBAUTHN_RP_ORIGINS` | Turn on passkeys for this host and its origins | unset (passkeys off) |
| `PASSWORD_RESET_BASE_URL` | Frontend reset URL used in password reset emails | unset |
| `PASSWORD_RESET_SMTP_*` | Installation SMTP settings for password reset email | unset |
| `PASSWORD_RESET_EXPOSE_TOKEN` | Return reset tokens in API responses for local/dev only | `false` |
| `LINCHPIN_LICENSING_URL`, `LINCHPIN_LICENSING_PUBLIC_KEY` | Another licensing authority, for test and developer builds only. Release images refuse to start if either is set | unset (official authority) |
| `LINCHPIN_INSTALLATION_TOKEN` | Installation token sent to the licensing authority, at least 32 characters. Generated and stored on first start when unset; set it only to keep an existing token | unset (generated) |

---

## Contributing

See [Maintaining Linchpin](MAINTAINING.md) and [CONTRIBUTING.md](CONTRIBUTING.md) for the branch workflow and verification checks. Feature branches merge into `dev`, and tested commits are promoted to `main`.

```bash
git checkout -b feature/your-feature origin/dev
go test -race ./...            # Go unit and docs tests
cd frontend && bun run test    # frontend unit tests
make verify-contributors       # contributor attribution rules
```

`make verify-contributors` rejects generated identities and attribution trailers in the commit history. `MAINTAINING.md` documents the one Registry V2 commit exception.

## License

Apache License 2.0 with Linchpin terms. See [LICENSE](LICENSE) and [NOTICE](NOTICE). Releases before this license, including `v0.1.0`, are under the MIT License.

Files under `ee/` are not open source. They are not licensed under Apache 2.0 or any OSI-approved license, and are governed by [ee/LICENSE](ee/LICENSE).
