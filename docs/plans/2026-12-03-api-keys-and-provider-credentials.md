# Plan: API keys and provider credentials in Settings

**Goal:** Give Settings one place for both kinds of key. Members get **Linchpin API tokens**, which let their own scripts and clients call Linchpin. Admins get **provider keys**, which let Linchpin call outside services such as an AI provider or a plugin's API. The two kinds must be impossible to confuse in the UI, the API and the code.

**Status:** Draft for review. Nothing is implemented yet.
**Branch:** `feat/212-personal-api-tokens` (Phase 1). Later phases get their own branches.
**Tracking:** #212 (personal tokens), #160 / [ADR-007](../adr-007-tenant-credentials.md) (provider keys), #210 (Workspace Guide routing), #209 (self-host template).

---

## 1. Two kinds of key

| | Linchpin API token (internal) | Provider key (external) |
|---|---|---|
| Direction | A client calls **into** Linchpin | Linchpin calls **out** to a provider |
| Belongs to | One user in one workspace | The workspace |
| Who manages it | The user. Owners/admins can also inspect and revoke members' tokens (existing Settings → Users) | Owners and admins only |
| What it can do | Everything the user's role allows in that workspace | Only what the provider allows that key to do |
| Value shown | Once, at creation. Afterwards only the prefix | Never. Afterwards `last4` for secret fields; non-secret fields (base URL, model) shown in full |
| How it is stored | SHA-256 hash (exists today) | AES-GCM envelope encryption (new, ADR-007) |
| Revocation | Immediate; the next call returns 401 | Delete or replace. The next outbound call uses the new value or reports "not configured" |

Rule for copy and code: *token* always means a Linchpin API token. *Provider key* or *credential* always means an outside service's secret. The word "API key" by itself does not appear in the UI.

## 2. Starting point (verified 2026-12-03)

**Personal tokens.** The backend is complete:
- Routes are `GET/POST /tenants/{id}/api-tokens` and `DELETE /tenants/{id}/api-tokens/{tokenID}` (`cmd/api/main.go:703-705`). Handlers are in `cmd/api/handlers_api_tokens.go`.
- Tokens are owner-scoped: list and revoke filter on `user_id` (`internal/apitoken/repository.go`).
- Validation rejects tokens that are revoked or expired, tokens of inactive users or tenants, and tokens whose user is no longer a tenant member.
- A token used on another tenant gets 403 (`cmd/api/handlers.go:259`).
- Create and revoke write security audit events.
- Admin list/revoke of members' tokens exists, both in the API and in `frontend/src/lib/api.ts:691-708`.

**Gap (deferred, see decision 2).** An API token can call `POST /api-tokens` and mint a new token with no expiry. Revoking the leaked token then leaves the minted one working. `CreateTenant` already refuses API tokens (`handlers.go:1148`); the token handlers don't.

**Frontend.**
- The `api.ts` client has no personal-token methods.
- The workspace is the `?tenant=` query parameter, so switching workspace does **not** remount the page. State must be keyed on `tenantId`.
- The role comes from `tenantRole` in `lib/stores/role.ts`.
- Strings come from paraglide `m.*` (`frontend/messages/en.json`).

**Provider keys.** None exist yet.
- AI uses one platform client built at boot from `AI_OMNI_URL`, `AI_OMNI_KEY` and `AI_MODEL` (`cmd/api/main.go:315-332`). `AIChat` returns 501 when it isn't set.
- Webhook secrets are stored in plaintext (`internal/webhooks`).
- Plugins declare `permissions` in their manifest (`internal/plugin/manifest.go:40`) but have no credential fields. Runtime plugins are reached over loopback HTTP (`internal/plugin/runtime_http.go`).
- The newest migration is `082_matter_tasks`.

## 3. Decisions

Recommended answers are given. Items marked **Open** need a yes/no before that phase starts.

1. **One Settings destination, two sections.** Add one Settings card, **API access**, that opens `/settings/api-access?tenant=…`. The page has two clearly labelled sections, *Your Linchpin API tokens* and *Provider keys (workspace)*.
   - Every member sees the first section.
   - Owners/admins see the second as editable. Other roles see a one-line explanation and who to ask, with no values or status.
   - Reason: one place to look, and the Workspace Guide (#210) can link to `#tokens` or `#providers`.
2. **Token management stays open to API tokens (deferred).** Blocking API tokens from token management (403) would break `oa tokens list|create|revoke`, which run on the stored API token (`cmd/oa/main.go` `runTokens`). Revisit with a CLI change (mint with a login JWT) in a follow-up issue; #212 ships the UI only.
3. **No token scopes in v1.** A token carries the user's role. Scopes would be a new authorization model with no current consumer.
4. **Non-secret provider fields are readable.** A credential field is declared `secret: true|false`. Secret fields return only `last4`. Non-secret fields (base URL, model) are returned in full, so admins can see what is configured. Both kinds are encrypted at rest, so one storage path handles everything.
5. **Missing master key.** If `CREDENTIALS_MASTER_KEY` is not set, the server still starts. Provider-key endpoints return 503 "credential store not configured", and features that need a provider report "not configured". **Open:** confirm this, or require the key at startup.
6. **AI fallback removal follows ADR-007 (no env fallback).** This breaks deployments that only set `AI_OMNI_*`: the demo deployment and any self-host from #209. Phase 4 ships an upgrade note and a one-time CLI import that copies the env values into a chosen tenant's store.
7. **Webhook signing secrets use the same encryption but are not shown on this page.** They are generated by Linchpin and belong to a webhook endpoint, not to a provider. They stay on the webhook endpoint's own surface.

## 4. Page design

```
Settings › API access                         Workspace: Acme Legal ▾
─────────────────────────────────────────────────────────────────────
Your Linchpin API tokens                                  [New token]
Let a script or app act as you in Acme Legal. Anyone holding a token
can do what you can do here. Treat it like a password.

  Name            Prefix      Created     Last used   Expires   
  Zapier sync     oa_3f9a…    2 Dec       today       never      [Revoke]
  Month-end CLI   oa_77c1…    28 Nov      —           31 Dec     [Revoke]

─────────────────────────────────────────────────────────────────────
Provider keys (workspace)                              Admins only
Keys Linchpin uses to call outside services for this workspace.
Members never see the values.

  AI assistant   Not configured                          [Set up]
  CanLII plugin  Key ••••9c1e · updated 1 Dec by Sam     [Replace] [Remove]
                 Data sharing acknowledged 1 Dec by Sam
```

**Create token dialog.**
- Fields: name (required) and an optional expiry date. The earliest selectable date is tomorrow; it is sent as end of day with an explicit UTC offset.
- On success the dialog switches to a one-time view: the secret in a read-only monospace field, a **Copy** button that announces "Copied" through an `aria-live` region, and the warning "You won't see this again."
- **Done** clears the secret.

**Revoke.** A confirm dialog names the token. Afterwards the row disappears.

**Provider setup.** The form is built from the provider's field declarations.
- Secret fields are `type="password"`, `autocomplete="off"`, and always empty when the form opens. Replacing a secret means typing the whole value again.
- Before the first save for a provider, the admin must tick the data-egress acknowledgement for that provider.

## 5. Phases

Each phase is one PR and ships on its own.

### Phase 1: Personal API tokens (#212)

**Backend**
- Add an `auth.TokenKindAPIToken` → 403 check to `ListAPITokens`, `CreateAPIToken` and `RevokeAPIToken` (decision 2).
- Integration test in `cmd/api` with two synthetic users and two tenants:
  - A cannot list or revoke B's token;
  - a token for tenant 1 gets 403 on tenant 2;
  - a revoked token gets 401;
  - an expired token gets 401;
  - an API token gets 403 on `POST /api-tokens`.
- Run the `cmd/oa` tests to confirm the CLI still works.

**Frontend**
- `api.ts`: add `listAPITokens`, `createAPIToken` and `revokeAPIToken`, reusing the existing `APIToken` type plus a `CreateAPITokenResult`.
- Add the route `settings/api-access/+page.svelte` with the token section. The provider section shows a short "Provider keys arrive with workspace credentials" note for admins only. It has no link.
- Add a Settings card on `settings/+page.svelte`.
- Add strings to `messages/en.json`.

**Secret lifecycle (the core invariant: the raw token exists only in one component variable while the one-time view is open)**
- Keep it in a component-local `$state`. Never put it in a store, `localStorage`, `sessionStorage`, the URL, `console`, analytics or an error message.
- Capture `tenantId` when the request starts. When the response arrives, show the secret only if `tenantId` is unchanged. Otherwise discard it and reload the list.
- Clear it in an `$effect` that runs on a `tenantId` change, in `beforeNavigate`, in `onDestroy`, and on dialog close.

**Tests**
- Component tests (Vitest + Testing Library):
  - validation;
  - the one-time view, with the copy calling `navigator.clipboard.writeText`;
  - Done/navigation/tenant change clear the secret;
  - a held-open create promise resolving after a tenant switch shows no secret;
  - revoke removes the row.
- One demo e2e smoke test for the page and card.

**Accept when** every #212 checkbox passes and `make test`, `npm run check` and `npm test` are green.

### Phase 2: Credential store, backend only (#160 part 1)

- Migration `083_tenant_credentials`:
  - `tenant_data_keys(tenant_id PK, wrapped_key, master_key_version, created_at)`;
  - `tenant_credentials(tenant_id, provider, field, ciphertext, nonce, key_version, last4, updated_by, updated_at, PK(tenant_id, provider, field))`.
  - A down migration drops both tables.
- New package `internal/credentials`:
  - `Seal` and `Open` using AES-256-GCM. The AAD is `tenant_id|provider|field`, so ciphertext can't be moved between rows.
  - Per-tenant data keys are created lazily and wrapped by the master key.
  - `Get(ctx, tenantID, provider, field)` is server-only, and every caller is audited (Phase 3).
- Master key:
  - It comes from `CREDENTIALS_MASTER_KEY` (base64, 32 bytes) or `CREDENTIALS_MASTER_KEY_FILE`.
  - Optional `CREDENTIALS_MASTER_KEY_PREVIOUS` allows reading during rotation.
  - `oa admin credentials rewrap` re-wraps every data key under the current version. Stored values are not changed.
- Provider registry:
  - The core provider `ai` declares `base_url`, `model` and `api_key` (secret), defined in code.
  - Plugin providers come from enabled plugins' manifests (Phase 5).
  - Writes for unknown providers or fields return 400.
- API (owner/admin only, interactive session only):
  - `GET /tenants/{id}/credentials` returns provider, field, secret flag, status, last4 or value-if-non-secret, updated_by and updated_at;
  - `PUT /tenants/{id}/credentials/{provider}` writes or replaces fields;
  - `DELETE /tenants/{id}/credentials/{provider}`.
  - Write and delete create security audit events with no value.
- Redaction:
  - The request decoder for credential routes never echoes bodies.
  - Error messages never contain values.
  - A test asserts that a logged request contains no secret.
- **Accept when:**
  - `pg_dump` of a seeded DB contains no plaintext test secret;
  - a non-admin gets 403 on every route;
  - an API token gets 403;
  - after rewrap, values still decrypt;
  - a ciphertext copied to another tenant's row fails to open.

### Phase 3: Provider keys UI and egress acknowledgement (#160 part 2)

- Migrations:
  - `tenant_provider_acknowledgements(tenant_id, provider, acknowledged_by, acknowledged_at, revoked_at)`;
  - `provider_call_audit(id, tenant_id, user_id, provider, feature, status, created_at)`, which holds no content.
- API: `POST/DELETE /tenants/{id}/credentials/{provider}/acknowledgement`. Credentials can be saved without an acknowledgement, but `credentials.Get` refuses to release a value for a provider without an active acknowledgement.
- UI:
  - fill in the provider section from §4;
  - non-admins see the explainer only;
  - the acknowledgement checkbox is required on first save;
  - the page shows who acknowledged the provider and when.
- **Accept when:**
  - an outbound call without an acknowledgement fails closed with "not acknowledged";
  - each outbound call adds exactly one audit row;
  - component tests cover the admin and non-admin views and confirm secret inputs never come back pre-filled.

### Phase 4: AI on tenant keys (#160 part 3, **breaking**)

- Refactor `ai.Agent` so it gets its `Client` per request from the tenant's `ai` credentials, instead of one client built at boot.
  - Cache clients per tenant, keyed by `updated_at`, so a replaced key takes effect immediately.
  - Remove the `AI_OMNI_*` startup block. `AIChat` returns 501 "AI not configured for this workspace", and the chat panel links to `/settings/api-access#providers`.
- `oa admin credentials import-ai-env --tenant <id>` copies the old env values into one tenant's store. It also records the acknowledgement by the named admin.
- Update `docs/API.md`, `llms.txt`, the #209 self-host guide and template, and the demo deployment seed. Add an upgrade note to the release notes.
- **Accept when:** AI returns 501 without a tenant key and works with one, and replacing the key changes the next call without a restart.

### Phase 5: Plugin credential fields (#160 part 4)

- Manifest: `credentials: [{name, label, secret}]`. Validation requires a matching `credentials:<name>` permission. Install shows the declared fields in the permission summary.
- At invocation, the core passes only the declared, configured, acknowledged fields to the runtime. They go in the loopback request as a dedicated header block that is never logged. They are fetched per call and never cached in the plugin process by core.
- Settings → Plugins shows **Configure keys**, which deep-links to that plugin's row on the API access page.
- **Accept when:**
  - a plugin can't receive undeclared fields;
  - a plugin can't receive another tenant's fields;
  - a disabled plugin receives nothing.

### Phase 6: Webhook secret migration (#160 part 5)

- Migration and backfill: encrypt each existing `secret` into `tenant_credentials` (`provider = webhook:<endpoint_id>`, `field = secret`), then null the plaintext column. A later release drops the column.
- The signing path reads through `credentials.Get`. These rows don't need an acknowledgement, because the tenant chose the destination itself.
- **Accept when:** a dump has no plaintext webhook secrets and signatures verify before and after migration.

### Phase 7: Guidance and docs

- Workspace Guide (#210): answers "how do I connect Zapier / get an API key" with `#tokens`, and "how do I turn on AI / add a CanLII key" with `#providers`, noting when the step needs an admin. It never asks for a secret in chat.
- `docs/API.md`: authenticating with a personal token, plus the 403 on token management by token.
- Operator docs: generating, backing up and rotating the master key. If the key is lost, admins must re-enter their keys.

## 6. Invariants that hold across phases

- A raw secret, Linchpin or provider, never enters a log, an error message, an audit row, a URL, browser storage or chat history.
- A provider value is decrypted only inside the server process, at the moment of an outbound call.
- An API token cannot create, read or manage any provider credential. (Linchpin token management by API tokens is deferred; see decision 2.)
- Every create, replace, revoke, delete and acknowledgement writes a security audit event that names the actor and contains no value.
- A workspace switch in the UI clears any secret on screen and ignores in-flight responses for the old workspace.

## 7. Risks

| Risk | Mitigation |
|---|---|
| Phase 4 turns AI off for existing installs | Upgrade note, import command, and #209 template updated in the same PR |
| Master key lost | Operator docs stress backing it up. Recovery means re-entering keys; this is accepted in ADR-007 |
| Plugin runtime logs the injected header | Runtime contract docs forbid it. The SDK strips the header block from its own logging |
| A non-remounting page leaks a secret across workspaces | `tenantId`-keyed clear plus the in-flight guard, both covered by component tests |
| Rollback | Phases 1, 3 and 5 are additive. Phase 2 has down migrations. Phase 6 keeps the column until a later release, so a rollback can restore the values |

## 8. Not in scope

- Token scopes or read-only tokens.
- Per-user provider keys (ADR-007: none in v1).
- An external KMS or vault.
- Showing provider key values to anyone, including admins.
