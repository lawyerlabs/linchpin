# Assistant module: email unlock and core removal

**Date:** 2026-12-06
**Decision:** [ADR-012 amendment 2026-12-06](../adr-012-ai-assistant-module.md#amendment-2026-12-06-email-unlock-replaces-paid-entitlement), [ADR-005](../adr-005-module-contract.md)
**Supersedes:** PR 5 of [the 2026-12-05 plan](2026-12-05-ai-module.md)
**Module repo:** `lawyerlabs/linchpin-ai-core` (private, Go path `github.com/lawyerlabs/linchpin-ai-core`)

## Scope

- Self-hosted owners unlock the full assistant with a verified email. The receipt never expires.
- The assistant, draft generation included, and the chat tables move out of core into the module.
- Core keeps the free Workspace Guide and the AI off switch.

## Out of scope

Payment and billing, email unlock on hosted, unlock expiry or check-ins, backfill (no users), and new AI features.

## Facts this plan rests on

- No production database exists. The public demo runs `rc.2` and is reset, not migrated.
- Core has one migration pair, `001_core`. It creates `chat_conversations` and `chat_turns`, attachments included. Its
  down migration refuses rollback. `cmd/migrate` tracks full filename stems and rejects unknown applied stems. It does
  not require contiguous numbers.
- `MigrateModules` records module files in `module_migrations`. `GuardModules` reads `module_requirements`.
- `cmd/licensing` signs `modules.Grant` receipts (Ed25519) for an installation, workspace and module scope. `Verify`
  requires `Expires > Issued`. `/v1/check` issues receipts that expire after one hour.
- Module routes receive `moduleapi.Services`. `moduleHost` also implements `AIServices`, which is reachable only by type
  assertion.
- `moduleHostChatModel.ChatStream` calls `hostClaims(ctx, true, false)` and so skips the interactive-session check.
  `hostClaims` has no `demoPublic()` check.

## PRs (after stable `v0.1.0`, stacked on `dev`)

### PR 1: Host contract and security fixes (`feat/assistant-host-contract`)

- `pkg/moduleapi`: add a typed way for module routes to get `AIServices` (`Services.AI() AIServices`); add `ChatHistory.Append` and `Check`; add a signed-in-user `Tasks` read service; export `ErrNotFound`, `ErrAIOff` and `ErrSessionRequired`; add a route permission requirement.
- `cmd/api/module_host_ai.go`: `ChatStream` requires an interactive session, and `hostClaims` refuses private calls on the public demo.
- `ChatHistory.Delete` takes an agent filter.
- **Acceptance:** an API token gets `ErrSessionRequired` from `ChatStream`. Module history on the demo is refused. A module compile fixture uses `Services.AI()` without an assertion. Host tests cover each new method, including AI-off.
- **Sign-off:** contract shape only.

### PR 2: Never-expiring unlock receipts (`feat/licensing-email-unlock`)

- `cmd/licensing`:
  - `POST /v1/unlock/start` takes an installation scope and an email, and sends a 6-digit code.
  - `POST /v1/unlock/confirm` takes the scope and code, records the lead, and returns a receipt.
  - The authority sends email through its own SMTP settings.
- Abuse limits: rate limits per IP and per email, at most 5 code attempts, codes valid for 10 minutes, and only a hash of each code is stored.
- Receipt: the existing `modules.Grant` with a no-expiry marker. `Verify` accepts it only for the `assistant` scope.
- Lead store: email, installation, confirmed time and source, with a retention rule.
- **Acceptance:** a wrong code fails, and 5 attempts lock the request. A receipt verifies offline after the one-hour window. A receipt from one scope fails in another. No plaintext code is stored.
- **Sign-off:** yes. This covers lead retention and privacy wording, and the SMTP provider.

### PR 3: Unlock in the API and UI (`feat/ai-unlock-ui`)

- Core API:
  - `POST /modules/assistant/unlock/start` and `/confirm`, restricted to owners and admins, proxy to the authority.
  - `/confirm` stores the receipt and enables the module through `Licensing`.
  - Only self-hosted installs get these routes.
- Frontend: Settings → AI shows **Unlock AI** (email field, then code field) when the module is installed and not unlocked.
- **Acceptance:** an owner unlocks and the module routes stop returning 404. A member cannot unlock. With AI off, everything stays blocked. The unlock works after the authority goes offline.

### PR 4: The module owns the chat tables (`feat/assistant-history-ownership`)

- Core: remove the chat tables from `001_core`. Core `001_core` is edited in place, which is allowed only because no production database exists. Document this in the PR. Reset the demo database.
- Module: `migrations/001_chat_history.sql` becomes the only definition.
- Core history repository, routes and cleanup loop move behind host services, and a core-only build no longer touches the tables.
- **Acceptance:** (final state, after PR 5) a fresh core-only install has no chat tables. A fresh install with the module creates them once. `GuardModules` refuses to start a core-only build on a database where the module has run. Retention still runs with the module.
- **Sign-off:** yes. This edits the core baseline in place.

### PR 5: Guide-only core and draft generation in the module (`feat/assistant-core-guide`)

- `/ai/chat` in core accepts only `guide`.
- Matter, feedback and task agents, attachments, `/` commands and draft generation (`/agent-work/{taskID}/generate-draft`, `internal/ai/runner_draft.go`, `cmd/oa agent run`) move to the module. The module ports them using PR 1 services.
- **Acceptance:** core build: only the Guide works, and other agents return 403. Module build: matches current behaviour. The off switch blocks all paths.

### PR 6: Frontend, docs and builds (`feat/assistant-editions`)

- Split `ChatBubble.svelte` into a Guide shell and the module surface. Point history at `/modules/assistant/conversations*`.
- Update `docs/swagger.*`, route coverage, CLI parity, and `.github/workflows/{ci,module-editions,release}.yml`.
- CI builds and tests core and core+module. The module repo gets CI against a pinned core version, with the `replace` removed.

## Risks

| Risk | Mitigation |
|---|---|
| Editing `001_core` in place breaks a database that someone did install | Confirm no installs exist before merging, and reset the demo. After `v0.1.0`, use only new migrations. |
| Lead emails are personal data | Retention rule, a privacy notice in the unlock form, and only the email is stored. |
| Code-request abuse (email bombing) | Rate limits per IP and per email, plus attempt caps. |
| Unlock bypassed by patching the binary | Accepted. The unlock exists for lead capture, not enforcement. |
| `Verify` changes weaken paid receipts | Accept no-expiry only for the `assistant` scope, with tests on both paths. |

## Sequencing

Stable `v0.1.0` invites public self-host installs, so it conflicts with editing `001_core` in place. **Decided: A** (2026-12-06), implemented in #10.

- **A (recommended): land PR 4's core half before `v0.1.0`.** Remove the chat tables from `001_core`. Until PR 5,
  core keeps creating them through a temporary core migration `002_chat_history`. Later that migration is replaced by
  the module's, with a capability guard. This means `v0.1.0` ships the final baseline.
- **B: tag `v0.1.0` now.** PR 4 then uses a new core migration that hands the tables to the module and never edits
  `001_core`. Core-only installs keep empty tables.

Then run PR 1 → 2 → 3 → 5 → 6. PR 2 can run in parallel with PR 1.
