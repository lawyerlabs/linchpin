# Architecture Overview

This document describes the high-level architecture of Linchpin.

## System Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                         Clients                                  │
│  ┌──────────────┐                    ┌──────────────┐          │
│  │   Web App    │                    │  API Client  │          │
│  │  (SvelteKit) │                    │  (REST/JSON) │          │
│  └──────┬───────┘                    └──────┬───────┘          │
└─────────┼────────────────────────────────────┼───────────────────┘
          │                                    │
          └────────────────┬───────────────────┘
                           │
                    ┌──────▼──────┐
                    │   Nginx /   │
                    │ Load Balancer│
                    └──────┬──────┘
                           │
┌──────────────────────────┼──────────────────────────────────────┐
│                    API Server                                    │
│  ┌───────────────────────▼───────────────────────────────────┐  │
│  │                    Chi Router                              │  │
│  │  ┌─────────────────────────────────────────────────────┐  │  │
│  │  │              Middleware Chain                        │  │  │
│  │  │  CORS → Logger → Auth → Tenant Context → Handler    │  │  │
│  │  └─────────────────────────────────────────────────────┘  │  │
│  └───────────────────────────────────────────────────────────┘  │
│                                                                  │
│  ┌─────────────────────────────────────────────────────────────┐│
│  │                    Service Layer                             ││
│  │  ┌─────────┐ ┌─────────┐ ┌──────────┐ ┌─────────┐           ││
│  │  │ Matters │ │Contacts │ │Workspace │ │Documents│           ││
│  │  │ & Tasks │ │         │ │  Files   │ │         │           ││
│  │  └────┬────┘ └────┬────┘ └────┬─────┘ └────┬────┘           ││
│  │       └───────────┴──────────┬┴───────────┘                 ││
│  │                              │                               ││
│  │  ┌─────────┐ ┌─────────┐ ┌──────────┐ ┌─────────┐          ││
│  │  │ Tenant  │ │  Auth   │ │ API Token│ │  Email  │          ││
│  │  └─────────┘ └─────────┘ └──────────┘ └─────────┘          ││
│  └─────────────────────────────────────────────────────────────┘│
└──────────────────────────────┬──────────────────────────────────┘
                               │
┌──────────────────────────────▼──────────────────────────────────┐
│                      PostgreSQL Database                         │
│  ┌────────────────┐  ┌────────────────┐  ┌────────────────┐    │
│  │  public schema │  │ tenant_acme    │  │ tenant_beta    │    │
│  │  ─────────────  │  │  ───────────   │  │  ───────────   │    │
│  │  • users        │  │  • matters     │  │  • matters     │    │
│  │  • tenants      │  │  • matter_tasks│  │  • matter_tasks│    │
│  │  • tenant_users │  │  • contacts    │  │  • contacts    │    │
│  │  • invitations  │  │  • documents   │  │  • documents   │    │
│  │  • api_tokens   │  │  • email_log   │  │  • email_log   │    │
│  └────────────────┘  └────────────────┘  └────────────────┘    │
└─────────────────────────────────────────────────────────────────┘
```

## Multi-Tenant Architecture

Linchpin uses a **schema-per-tenant** isolation model:

### Public Schema
Contains shared tables:
- `users` - All system users
- `tenants` - Organization registry
- `tenant_users` - User-tenant memberships with roles
- `user_invitations` - Pending invitations
- `api_tokens` - Hashed tenant-scoped API tokens for CLI/automation usage

### Tenant Schemas
Each tenant gets a dedicated PostgreSQL schema (e.g., `tenant_acme`) containing:
- `matters` / `matter_access` / `matter_access_events` - Practice matters and their access grants
- `matter_tasks` / `matter_task_events` - Matter tasks and their history
- `task_boards`, `task_columns`, `task_templates`, `task_drafts`, `task_pins`, `task_review_decisions` - Task workspace boards and templates
- `contacts` - Clients and other contacts
- `documents` - Document metadata
- `email_log` - Outbound email records
- `workspace_file_shares` - Workspace file sharing grants

Finance (ledger, invoicing, payments, banking) is not part of this schema. It is a separate module in `ee/finance` ([ADR-013](./adr-013-finance-module.md)) that adds its own tables to each workspace schema through module migrations, in the ee edition only.

### Benefits
1. **Complete Data Isolation** - No risk of data leaks between tenants
2. **Easy Backup/Restore** - Per-tenant database operations
3. **Performance** - Smaller table sizes, better query performance
4. **Compliance** - Simplified data residency requirements

## Authentication Flow

```
┌──────────────┐     ┌──────────┐     ┌──────────┐
│ Web / CLI    │────▶│   API    │────▶│ Database │
└──────────────┘     └──────────┘     └──────────┘
      │                   │
      │  1. Login         │
      │  (email/pass)     │
      │──────────────────▶│
      │                   │  2. Validate credentials
      │                   │  3. Generate JWT tokens
      │                   │  4. Persist hashed refresh session
      │◀──────────────────│
      │ access_token      │
      │ refresh_token     │
      │                   │
      │  5. Optional: create tenant-scoped API token
      │──────────────────▶│
      │                   │  6. Persist token hash + metadata
      │◀──────────────────│
      │ raw api token     │
      │                   │
      │  7. API call + Bearer token
      │──────────────────▶│
      │                   │  8. Validate JWT or API token
      │                   │  9. Extract claims
      │                   │ 10. Check tenant access
      │◀──────────────────│
      │ Response          │
```

### Auth Claims
```json
{
  "user_id": "uuid",
  "email": "user@example.com",
  "tenant_id": "uuid",    // Current tenant context
  "role": "accountant",   // Role in current tenant
  "token_kind": "access_token",
  "exp": 1234567890
}
```

`token_kind` is enforced during validation: JWT access tokens must use `access_token`, JWT refresh tokens must use `refresh_token`, and tenant-scoped API tokens use `api_token` after lookup by the API token service. Refresh tokens are accepted only by `/auth/refresh` and `/auth/logout`, access tokens are rejected as refresh tokens, and refresh tokens are stored server-side as hashed sessions so they can be rotated and revoked.

### API Token Notes

- API tokens are stored hashed in `public.api_tokens`; the raw token is shown only once at creation time.
- API tokens are tenant-scoped and rejected if used on a different tenant path.
- The `cmd/oa` CLI uses email/password only during bootstrap; normal reads and writes use the stored API token.

## Role-Based Access Control

| Role | Description | Permissions |
|------|-------------|-------------|
| **Owner** | Organization creator | Full access, cannot be removed or assigned by invitation/role update |
| **Admin** | Administrator | Manage users, settings, matters and contacts |
| **Accountant** | Accounting staff | Manage matters and contacts, create entries, no user management |
| **Viewer** | Read-only access | View reports only |

### Permission Matrix

| Permission | Owner | Admin | Accountant | Viewer |
|------------|-------|-------|------------|--------|
| Manage Users | ✅ | ✅ | ❌ | ❌ |
| Manage Settings | ✅ | ✅ | ❌ | ❌ |
| Manage Contacts | ✅ | ✅ | ✅ | ❌ |
| Create Entries | ✅ | ✅ | ✅ | ❌ |
| Approve Entries (post, void, approve, complete, close) | ✅ | ✅ | ❌ | ❌ |
| View Reports | ✅ | ✅ | ✅ | ✅ |

## Service Dependencies

```
                    ┌──────────────┐
                    │   Handlers   │
                    └──────┬───────┘
                           │
        ┌──────────────────┼──────────────────┐
        │                  │                  │
        ▼                  ▼                  ▼
┌───────────────┐  ┌───────────────┐  ┌───────────────┐
│   Matters     │  │   Contacts    │  │   Documents   │
└───────┬───────┘  └───────┬───────┘  └───────┬───────┘
        │                  │                  │
        └────────┬─────────┴──────────────────┘
                 │
                 ▼
        ┌───────────────┐
        │  Tenant/Auth  │
        │  (Core)       │
        └───────┬───────┘
                │
                ▼
        ┌───────────────┐
        │  PostgreSQL   │
        └───────────────┘
```

## Database Migrations

Migrations are managed using golang-migrate:

```bash
# Run all pending migrations
go run ./cmd/migrate -db "$DATABASE_URL" -path migrations -direction up

# Rollback last migration
go run ./cmd/migrate -db "$DATABASE_URL" -path migrations -direction down -steps 1
```

### Migration Naming Convention
```
migrations/
├── 001_core.up.sql
├── 001_core.down.sql
├── 002_<change>.up.sql
├── 002_<change>.down.sql
└── ...
```

## Error Handling

The API uses standard HTTP status codes:

| Code | Meaning |
|------|---------|
| 200 | Success |
| 201 | Created |
| 400 | Bad Request (validation error) |
| 401 | Unauthorized (invalid/missing token) |
| 403 | Forbidden (insufficient permissions) |
| 404 | Not Found |
| 500 | Internal Server Error |

Error response format:
```json
{
  "error": "Human-readable error message"
}
```

## Frontend Architecture

The frontend is built with **SvelteKit** and **Svelte 5** using the new runes reactivity system.

### Technology Stack
- **Framework**: SvelteKit 2.x with Svelte 5
- **Styling**: CSS custom properties plus component-scoped styles
- **Build Tool**: Vite
- **Type Safety**: TypeScript

### Internationalization (i18n)

UI text goes through **Paraglide-JS**, a compile-time i18n solution. English (`en`) is the only language today. Keeping every string in the message catalogue means a second language, such as French for Canada, can be added later without touching components.

#### Project Structure
```
frontend/
├── messages/
│   └── en.json          # English messages
├── project.inlang/
│   └── settings.json    # Inlang configuration
├── src/
│   └── lib/
│       └── paraglide/   # Generated translation functions
│           └── messages.js
```

#### Translation Key Naming Convention
```
{page}_{element}

Examples:
- nav_dashboard         → Navigation: Dashboard
- common_save           → Common: Save button
- matters_open          → Matters page: Open matters
- workspace_tasks       → Workspace: Tasks heading
```

#### Usage in Components
```svelte
<script lang="ts">
  import * as m from '#lib/paraglide/messages.js';
</script>

<!-- Simple translation -->
<h1>{m.dashboard_title()}</h1>

<!-- Parameterized translation -->
<p>{m.dashboard_welcome()}</p>

<!-- Dynamic translations (use functions, not objects) -->
function getPriorityLabel(priority: string): string {
  switch (priority) {
    case 'high': return m.taskCard_high();
    default: return priority;
  }
}
```

#### Build Commands
```bash
# Compile translations
bun run paraglide

# Full build (includes paraglide)
bun run build

# Type check
bun run check
```

#### Adding New Translations
1. Add keys to `messages/en.json`
2. Run `bun run paraglide` to generate TypeScript functions
3. Import and use in components: `m.your_new_key()`

## Testing

### Backend Tests
Go standard library testing with race detection:

```bash
go test -race -cover ./...
```

### Frontend Tests
Vitest with jsdom environment for unit and integration tests:

```bash
cd frontend

# Run prepared unit tests
bun run test:prepared

# Watch mode
bun run test:watch

# Coverage report
bun run test:coverage
```

#### Test Structure
```
frontend/src/tests/
├── setup.ts                   # Test environment setup
├── mocks/
│   └── app/                   # SvelteKit mocks
│       ├── navigation.ts      # $app/navigation mock
│       └── state.svelte.ts    # $app/state mock
├── i18n/
│   └── messages.test.ts       # Message value tests
└── components/               # Component tests
```

#### i18n Test Coverage
- **Messages Tests**: Verify messages return the expected values, including parameterized messages

## Repository Pattern

The codebase uses the **Repository Pattern** for data access, providing abstraction between business logic and database operations.

### Repository Interface Structure

Each domain package defines a `Repository` interface and provides an ORM-backed implementation:

```go
// Repository interface (domain contract)
type Repository interface {
    Create(ctx context.Context, schemaName string, entity *Entity) error
    GetByID(ctx context.Context, schemaName, id string) (*Entity, error)
    List(ctx context.Context, schemaName string) ([]Entity, error)
    // ...
}

// GORMRepository implementation
type GORMRepository struct {
    db *gorm.DB
}
```

### Data Access Direction

- ORM-backed repositories are the preferred runtime path for tenant-domain persistence.
- Direct `pgx`/SQL paths should stay isolated to migrations or repository methods where the ORM cannot express the query clearly.
- Shared/public schema persistence uses the same ORM-backed repository direction as tenant-domain persistence.
- Tenant-scoped adapters use explicit schema-qualified tables instead of relying on connection-level `search_path`.

### Multi-Tenant Schema Qualification

Tenant repositories qualify tables explicitly instead of mutating connection-level `search_path` state:

```go
contactsTable, _ := database.QualifiedTable(schemaName, "contacts")

query := fmt.Sprintf(`
    SELECT id, name FROM %s WHERE id = $1
`, contactsTable)
```

### Benefits

1. **Testability** - Interfaces enable mocking for unit tests
2. **Safer Tenant Isolation** - Explicit table qualification avoids pooled-connection schema drift
3. **Separation of Concerns** - Business logic doesn't depend on database details
4. **Multi-Tenancy** - Schema name passed explicitly to every operation

## Performance Considerations

1. **Connection Pooling** - pgxpool for efficient database connections
2. **Prepared Statements** - Reduces SQL parsing overhead
3. **Schema Isolation** - Smaller tables, faster queries per tenant
4. **Index Strategy** - Composite indexes on (tenant_id, foreign_key)
5. **Pagination** - All list endpoints support limit/offset
6. **Compile-time i18n** - Paraglide generates optimized code with zero runtime overhead

## Testing Strategy

### Current Verification Gates

Coverage is tracked by GitHub Actions coverage gates. The backend gate enforces exact statement coverage from the generated Go profile, and frontend coverage runs through Vitest's V8 coverage provider.

| Layer | Current Gate |
|-------|--------------|
| Backend | `go test -race ./...` must pass without PostgreSQL using Go's default package parallelism |
| Backend integration | `DATABASE_URL=... make test-integration-coverage` must pass |
| Frontend | `bun run check` and `bun run test` must pass |
| E2E | Blocking smoke E2E plus blocking local seeded demo shards; optional remote hosted-demo E2E remains informational |

### Backend Testing

```bash
# Unit tests (no database required)
go test -race -coverprofile=/tmp/linchpin-unit-coverage.out ./...

# Integration tests (requires PostgreSQL)
DATABASE_URL="postgres://..." make test-integration-coverage
```

In CI, the integration gate runs the same Make target across four shards by
setting `INTEGRATION_SHARD` and `INTEGRATION_SHARDS`. Package selection is weight-aware through
`scripts/select-integration-packages.sh` and `scripts/integration-package-weights.tsv`, so slower
ORM/Postgres packages are spread across shards instead of assigned by package-list position. Local
runs omit shard variables to execute the full tagged package set in one process.

### Integration Test Structure

Integration tests use the `//go:build integration` build tag and test real database operations. The Makefile discovers only tracked packages with tagged integration tests so local and CI runs avoid re-running unit-only packages under the integration gate:

```go
//go:build integration

package contacts

func TestPostgresRepository_CreateContact(t *testing.T) {
    pool := testutil.SetupTestDB(t)
    tenant := testutil.CreateTestTenant(t, pool)
    repo := NewPostgresRepository(pool)

    // Test actual database operations
}
```

### Test Utilities

The `internal/testutil` package provides shared test infrastructure:

- `SetupTestDB(t)` - Creates isolated test database connection
- `CreateTestTenant(t, pool)` - Creates tenant with schema for testing
- `CreateTestUser(t, pool, tenantID)` - Creates test user

### Mocking Strategy

For unit tests, domain packages provide mock implementations:

```go
type MockRepository struct {
    entities map[string]*Entity
    err      error
}

func (m *MockRepository) GetByID(ctx context.Context, schemaName, id string) (*Entity, error) {
    if m.err != nil {
        return nil, m.err
    }
    return m.entities[id], nil
}
```
