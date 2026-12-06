# ADR-007: Tenant credentials (BYOK)

**Status:** Accepted
**Date:** 2026-12-02
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-005](adr-005-module-contract.md)
**Tracking:** #160

## Context

Several features call outside APIs: the AI assistant, CanLII, and future calendar, e-sign, and accounting-export integrations. Today the AI uses one platform key from the environment (`AI_OMNI_URL`, `AI_OMNI_KEY`, `AI_MODEL` in `cmd/api/main.go:295-301`). Webhook signing secrets sit in plaintext columns (`internal/webhooks`). There is no encrypted secret store. Practices are bound by client-confidentiality duties (for lawyers, LSO Rule 3.3) when matter data leaves the system.

## Decision

**Tenants bring their own keys.** There are no platform or operator fallback keys.
- The AI assistant is off for a tenant until that tenant stores its own AI key. The `AI_OMNI_*` environment fallback is removed.
- AI is a core feature that reads its provider, base URL, model, and key from the tenant credential store.

**Integrations are runtime plugins.**
- CanLII and any other provider are runtime plugins (ADR-005).
- A plugin manifest declares the credential fields it needs: name, label, and whether the field is secret.
- Core does not add provider-specific integrations.

**Storage uses envelope encryption.**
- A new `tenant_credentials(tenant_id, provider, field, ciphertext, nonce, key_version, last4, updated_by, updated_at)` table.
- Each value is encrypted with AES-GCM under a per-tenant data key. The data key is wrapped by an operator master key.
- **The operator supplies the master key itself**, from an environment variable or a mounted file. There is no external KMS or vault dependency. The same mechanism runs hosted and self-hosted.
- Keys can be rotated by key version.
- Webhook secrets migrate into this store.

**Access is admin-only.**
- Credentials are per tenant. Only the owner and admin roles can create, replace, rotate, or delete them.
- The API is write-only. It returns provider, field, `last4`, a configured or not-configured status, and the update time, never the value.
- Values are decrypted only in the server process at the moment of the outbound call.
- They never reach the frontend or logs. Logs redact values.

**Plugins get credentials narrowly.**
- A plugin receives only the fields it declared, and only for tenants that enabled it.
- A grant requires the `credentials:<field>` permission in the existing plugin permission model.

**Data-egress acknowledgement.** Before a provider receives tenant data, an admin records an acknowledgement for that provider. Each outbound call is audited with tenant, user, provider, and feature. Prompt and document content are not logged.

## Consequences

- Removing the `AI_OMNI_*` environment variables is a breaking change for existing deployments. Docs and `docs/API.md` must be updated, and the AI endpoint returns "not configured" until a tenant key exists.
- Losing the master key makes stored credentials unrecoverable, so admins would have to re-enter them. Operator docs must cover backing up the master key and rotating it.
- No per-user keys in v1.

## Amendment (2026-12, #342)

- Multiple AI provider entries: `ai` (default) and named entries `ai.<slug>` with a label, base URL, optional model, and API key. Provider `ai` keeps its existing rows.
- Per-agent assignment: table `agent_model_assignments` (migration 101) maps each chat agent to one provider entry and model. Assigning is an admin action and is audited.
- The `AI_OMNI_*` environment variables, `AI_MODEL`, and `AI_ALLOWED_MODELS` are removed from chat. Chat uses only the assigned provider.
- Upgrade: an admin adds the provider under Settings › API access, acknowledges data sharing, and assigns a model per agent under Settings › Team › Chat agents. Until then chat returns a visible error and does not call a model.
- Rollback: redeploy the previous release. It reads `AI_OMNI_*` again and ignores `agent_model_assignments`. The down migration refuses while assignments exist; remove them in Settings first, then it drops the table. `ai.*` credential rows are harmless to the old release and appear as unavailable orphans that admins can delete.
