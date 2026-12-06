# Plugin SDK and Runtime Contract Plan

## Goal

Finish infrastructure required to publish `github.com/lawyerlabs/linchpin-plugin-sdk` and safely run SDK-based plugins from the host.

Scope is contract correctness, runtime authentication, basic resource limits, compatibility checks, and verification. Registry, upgrades, sandboxing, marketplace, and operator UI are out of scope.

## Current baseline

Already present:

- SDK client sends `Authorization: Bearer <token>` to host API.
- SDK client requires loopback host API URL and bearer token.
- SDK router exposes `GET /__open_accounting/health`.
- SDK router supports hooks and custom routes.
- Host HTTP runtime restricts `backend.base_url` to loopback HTTP.
- Host HTTP client has a 10-second timeout.
- Host limits runtime response reads to 1 MiB.
- Package runtime has startup, probe, shutdown, crash-backoff, and log limits.
- Host forwards plugin, event, tenant, route-path, and route-method metadata.

Missing or incomplete:

- SDK router does not authenticate incoming runtime requests.
- Host runtime does not generate or send a per-runtime bearer secret.
- Route handler errors can write a successful response before returning an error.
- Router registration does not normalize paths and methods consistently.
- No explicit SDK/host contract version exists.
- Manifest compatibility validation is incomplete.
- DTO contract coverage is incomplete.
- Tenant/plugin identity isolation is not tested end to end.

## Design decisions

- Generate one cryptographically random secret per runtime instance.
- Keep secret in host memory only; never expose it through status responses or logs.
- Send secret as `Authorization: Bearer <secret>` on health, hook, and route requests.
- SDK rejects missing, malformed, or mismatched bearer credentials with `401`.
- Compare secrets with constant-time comparison.
- Keep SDK stdlib-only and host-independent.
- Use one shared contract version constant in SDK and host tests; reject unsupported versions before runtime start.
- Treat plugin ID and version as manifest/runtime identity, not user-controlled request identity.
- Tenant identity comes only from host-generated headers/context; plugin request bodies cannot override it.
- Preserve existing loopback-only restriction and existing package lifecycle behavior.

## Work sequence

### 1. SDK contract cleanup

Repository: `open-accounting-plugin-sdk`

Files:

- `types.go`
- `router.go`
- `router_test.go`
- DTO files and corresponding tests
- `README.md`

Tasks:

1. Add exported SDK contract version constant.
2. Add router/runtime auth configuration with required bearer secret.
3. Authenticate health, hook, and route requests before dispatch.
4. Use constant-time bearer comparison.
5. Return `401` for missing or invalid credentials; do not dispatch handlers.
6. Normalize registration input:
   - trim method and uppercase it
   - trim path and prepend `/` when absent
   - reject empty paths, query strings, and reserved health path
7. Normalize request lookup using the same rules.
8. Buffer `RouteHandler` output with `httptest.ResponseRecorder`-equivalent behavior so handler errors produce `500` without leaking partial `2xx` output.
9. Preserve explicit status, headers, and body for successful handlers.
10. Complete DTO alignment for contacts, invoices, invoice lines, payments, and allocations.
11. Add encode/decode tests for every public DTO field that maps to host data.
12. Update README runtime example to configure the bearer secret and contract version.

Acceptance:

- `go test ./...` passes in SDK repo.
- Invalid runtime credentials never invoke hooks/routes.
- Route handler errors return non-2xx even if handler wrote before returning.
- `" get "` and `"reports/summary"` register and dispatch as `GET /reports/summary`.
- DTO round trips preserve all documented fields.

### 2. Host runtime authentication

Repository: `app-accounting`

Files:

- `internal/plugin/runtime_http.go`
- `internal/plugin/runtime_package.go`
- runtime tests
- runtime documentation

Tasks:

1. Add a runtime bearer secret field to `runtimeHTTPClient`.
2. Generate 32 random bytes with `crypto/rand` when creating each runtime client.
3. Attach `Authorization: Bearer <secret>` to health, hook, and route calls.
4. Pass the generated secret to package runtime processes through an environment variable that is not persisted or logged.
5. Ensure package runtime startup health checks include the bearer header.
6. Keep existing timeout and response-size limits.
7. Add explicit request body limit before forwarding route bodies; reject oversized input with `413`.
8. Ensure all response bodies are closed and bounded.
9. Preserve graceful shutdown and enforce shutdown timeout.
10. Ensure runtime status output excludes bearer secrets.
11. Add test seams for random secret generation and request inspection.

Acceptance:

- Host sends a unique secret per runtime instance.
- Health, hook, and route requests carry the expected bearer header.
- Runtime secrets differ across instances.
- Secret never appears in logs, errors, status structs, or API JSON.
- Oversized request bodies are rejected before forwarding.
- Existing startup, restart, and shutdown tests remain green.

### 3. Compatibility metadata and startup gates

Repositories: host and SDK

Files:

- SDK version/type definitions
- host `internal/plugin/manifest.go`
- manifest validation and runtime startup tests
- plugin documentation

Tasks:

1. Define contract version format and supported range. Start with one exact supported version.
2. Add manifest fields for:
   - plugin ID/name
   - plugin version
   - SDK contract version
   - minimum host version
3. Validate required identity and semantic version values.
4. Reject unsupported SDK contract versions before starting runtime.
5. Reject manifests requiring a newer host version.
6. Include plugin ID/version in runtime metadata and diagnostic status, without secrets.
7. Document compatibility failure messages and upgrade path.

Acceptance:

- Valid manifest starts.
- Missing or malformed plugin version fails validation.
- Unsupported contract version fails before subprocess/network startup.
- Minimum host version failure is deterministic and actionable.
- Plugin identity cannot be replaced by request headers or body fields.

### 4. Verification suite

#### SDK unit and contract tests

- missing bearer token → `401`
- wrong bearer token → `401`
- correct bearer token → dispatch
- health endpoint requires auth
- route handler error → `500`
- route handler successful status/header/body preserved
- method/path normalization
- reserved path rejection
- DTO JSON encode/decode round trips

#### Host runtime tests

- generated secret attached to health request
- generated secret attached to hook request
- generated secret attached to route request
- separate runtime instances get separate secrets
- oversized request rejected
- response body limit enforced
- timeout returns error
- shutdown completes within deadline
- shutdown timeout kills/stops runtime as existing lifecycle requires
- secret absent from status/log/error output

#### Cross-repository contract tests

Use fixed test fixtures, not a live external service:

- host-shaped hook request accepted by SDK router
- host-shaped route metadata available in SDK runtime context
- SDK health endpoint accepted by host health probe
- invalid credentials rejected on both health and application endpoints
- tenant ID is preserved exactly from host metadata
- plugin ID/name and route metadata are preserved exactly

#### Isolation tests

- request for tenant A cannot produce tenant B runtime context
- plugin cannot select another plugin ID through payload/header override
- host-generated auth secret cannot be reused by another runtime
- runtime cannot reach non-loopback host API endpoint

### 5. Documentation and release gate

Update:

- SDK README
- host `docs/PLUGINS.md` or runtime-specific plugin docs
- manifest example
- runtime contract section with headers, auth, limits, and compatibility rules

Release gate:

- SDK `go test ./...`
- host targeted plugin tests
- host `go test ./...` or project-approved equivalent
- frontend checks if host changes affect generated/API types
- `git diff --check`
- no secrets in logs, fixtures, docs, or test output
- SDK version and contract version documented

## Dependency order

```text
SDK router/auth contract
        ↓
Host secret generation and request headers
        ↓
Compatibility metadata and startup gates
        ↓
Cross-repository and isolation tests
        ↓
Documentation and SDK publication
```

DTO alignment can run in parallel with router work. Host runtime auth starts after the SDK auth shape is fixed. Compatibility gates start after the contract version is agreed.

## Explicit non-goals

- Registry/catalog implementation
- Immutable release storage
- SHA/signature verification
- Upgrade or rollback state machine
- Bubblewrap, containers, cgroups, or OS sandboxing
- Marketplace or automatic update checks
- Plugin-specific accounting behavior
- Supabase, Logto, identity, or persistence replacement
