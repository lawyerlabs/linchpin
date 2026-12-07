# Demo E2E Testing

This guide describes the local and CI Playwright suites that verify the resettable demo environment.

## What The Suite Covers

The demo E2E tests verify:

1. Demo users can authenticate and reuse saved browser state.
2. Seeded demo tenants contain the practice seed: users, tenants and contacts.
3. Core pages render data or the expected empty state without API errors.
4. Critical workflows are reachable from the UI: contacts, matters and tasks, settings, and admin plugin screens.
5. Mobile and tablet viewports remain usable for the covered pages.

## Local Demo Environment

Start a local API with demo reset enabled before running Playwright:

```bash
docker-compose up -d db
export DATABASE_URL="postgres://linchpin:linchpin@localhost:5432/linchpin?sslmode=disable"
go run ./cmd/migrate -db "$DATABASE_URL" -path migrations -direction up
DEMO_MODE=true DEMO_RESET_SECRET=test-demo-secret go run ./cmd/api
```

Seed or reset demo data:

```bash
curl -X POST http://localhost:8080/api/demo/reset \
  -H "Content-Type: application/json" \
  -H "X-Demo-Secret: test-demo-secret"
```

Playwright starts the SvelteKit dev server automatically for localhost targets. Override the frontend or API URL if needed:

```bash
export BASE_URL=http://localhost:5173
export PUBLIC_API_URL=http://localhost:8080
export DEMO_RESET_SECRET=test-demo-secret
```

## Commands

Run commands from `frontend/`.

| Command | Purpose |
|---------|---------|
| `bun run test:e2e:smoke` | Manual workflow smoke suite |
| `bun run test:e2e` | Full Playwright suite from `playwright.demo.config.ts` |
| `bun run test:e2e:ui` | Playwright UI mode |
| `bun run test:e2e:debug` | Playwright debug mode |
| `bun run test:e2e:loop` | Retry the full demo suite against an existing environment |

To run only the main demo project without the smoke project:

```bash
bunx playwright test --config=playwright.demo.config.ts --project=demo-chromium
```

To run reset-idempotency tests locally, keep `CI` unset because `e2e/demo/reset.spec.ts` intentionally skips in CI:

```bash
DEMO_RESET_SECRET=test-demo-secret \
PUBLIC_API_URL=http://localhost:8080 \
bunx playwright test --config=playwright.demo.config.ts e2e/demo/reset.spec.ts
```

## Retry Loop

`scripts/test-loop.sh` assumes the frontend/API/database environment is already available. It retries failed demo tests and calls `/api/demo/reset` between attempts.

```bash
# Run all demo tests with up to 10 attempts
../scripts/test-loop.sh 10

# Run a specific test file with up to 20 attempts
../scripts/test-loop.sh 20 e2e/demo/contacts.spec.ts

# Run tests matching a Playwright file/filter argument
../scripts/test-loop.sh 5 contacts
```

The loop uses these environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `BASE_URL` | `http://localhost:5173` | Frontend URL |
| `PUBLIC_API_URL` | `http://localhost:8080` | Backend API URL |
| `DEMO_RESET_SECRET` | `test-demo-secret` | Secret for the demo reset API |

Specs that send API mutations (create, update, delete) must have `PUBLIC_API_URL` set explicitly to the API you intend to change. Do not rely on the `http://localhost:8080` default. The contacts cleanup guard fails closed when it is unset, and other mutating specs can otherwise write to whatever answers on that port.

## Demo Users

The auth setup project authenticates all four demo users and stores state under `frontend/.auth/`.

| Worker | Email | Tenant ID |
|--------|-------|-----------|
| 0 | `demo1@example.com` | `b0000000-0000-0000-0001-000000000001` |
| 1 | `demo2@example.com` | `b0000000-0000-0000-0002-000000000001` |
| 2 | `demo3@example.com` | `b0000000-0000-0000-0003-000000000001` |
| 3 | `demo4@example.com` | `b0000000-0000-0000-0004-000000000001` |

## Seeded Data

`/api/demo/reset` loads `internal/demo/seed_template.sql`: demo users, tenants and memberships, plus 7 contacts inserted into the `tenant_acme` schema. The template inserts no Finance records.

`scripts/seed-local-practice-demo.mjs` is an optional local helper, separate from the backend reset seed above. It resets demo user 1 through `/api/demo/reset`, then uses the reset seed's contacts to add fictional matters, task boards and tasks through the normal API. It creates no invoices, ledger entries or documents. E2E tests and CI don't use it.

Run it only against a disposable local demo stack, because it wipes demo user 1's data first:

```bash
LINCHPIN_DISPOSABLE_DEMO=true LINCHPIN_DEMO_URL=http://127.0.0.1:18080 \
DEMO_RESET_SECRET=... node scripts/seed-local-practice-demo.mjs
```

`LINCHPIN_DEMO_URL` must be a loopback HTTP origin.

## CI Integration

In this repository, `.github/workflows/e2e.yml` is triggered manually via `workflow_dispatch` and is **not** a blocking merge gate in `.github/workflows/ci.yml` (see [Maintaining Linchpin](../MAINTAINING.md)).

Inside `.github/workflows/e2e.yml` itself, `e2e-smoke` has no job-level `continue-on-error`; it starts PostgreSQL, builds the API and migration binaries, runs migrations, starts the API in demo mode, seeds demo data through `/api/demo/reset`, and runs:

```bash
cd frontend
CI=true \
BASE_URL=http://localhost:5173 \
PUBLIC_API_URL=http://localhost:8080 \
DEMO_RESET_SECRET=test-demo-secret \
bun run test:e2e:smoke
```

Also inside `.github/workflows/e2e.yml`, the broader `e2e` job runs the full `demo-chromium` project across four shards without job-level `continue-on-error`. Each shard starts its own local PostgreSQL-backed demo environment, seeds all four demo users through `/api/demo/reset`, builds the frontend, and runs:

```bash
cd frontend
CI=true \
BASE_URL=http://localhost:5173 \
PUBLIC_API_URL=http://localhost:8080 \
DEMO_RESET_SECRET=test-demo-secret \
bunx playwright test --config=playwright.demo.config.ts --project=demo-chromium --shard=<shard>/4
```

The separate `e2e-demo` job targets an externally hosted demo and remains optional/informational (`continue-on-error: true`) because it only runs when hosted demo URLs and secrets are explicitly configured.

## Troubleshooting

If login fails, verify the API is in demo mode and the reset endpoint succeeded:

```bash
curl http://localhost:8080/health
curl http://localhost:8080/api/demo/status?user=2 -H "X-Demo-Secret: test-demo-secret"
curl -X POST http://localhost:8080/api/demo/reset -H "X-Demo-Secret: test-demo-secret"
```

If Playwright cannot start the frontend because a port is busy, choose another local port and allow that origin in the API CORS configuration:

```bash
ALLOWED_ORIGINS=http://localhost:5185 DEMO_MODE=true DEMO_RESET_SECRET=test-demo-secret go run ./cmd/api
BASE_URL=http://localhost:5185 PUBLIC_API_URL=http://localhost:8080 DEMO_RESET_SECRET=test-demo-secret bun run test:e2e:smoke
```
