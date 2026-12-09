# ADR-012: AI assistant module, free Workspace Guide and AI off switch

**Status:** Accepted, amended 2026-12-06 (see [Amendment: email unlock](#amendment-2026-12-06-email-unlock-replaces-paid-entitlement))
**Date:** 2026-12-05
**Related:** [ADR-005](adr-005-module-contract.md), [ADR-004](adr-004-practice-core.md), [ADR-010](adr-010-agent-runner-access.md)
**Plan:** [AI module stacked PRs](plans/2026-12-05-ai-module.md)

## Context

The assistant shipped in #337, #341, #346, #347 and #348 (strip, panel, page context, formatted answers, record
attachments, `/` commands, saved history in migration 100) is part of the core. Every workspace with an enabled chat
agent gets all of it. We want to:

1. Sell the full assistant as a paid add-on.
2. Let a firm show that it uses no AI at all, whether or not it bought the add-on.
3. Keep one free AI feature that helps a new workspace get set up and change its settings.

Today the only AI control is the per-workspace `settings.chat_agents` map. Turning every agent off hides the panel, but
`/ai/chat` and agent draft generation remain reachable, and nothing records a firm-level choice of "no AI".

The [Workspace Guide](../internal/ai/profiles.go) exists but is read-only. It may only navigate to `/dashboard`,
`/settings`, `/settings/company` and `/settings/users`.

### Why not a runtime plugin

`internal/plugin` and the SDK at `github.com/lawyerlabs/sdk-linchpin` cannot carry the assistant:

- Plugin UI is limited to declarative cards, links and actions in fixed slots. The panel mounts in the root layout and
  needs operator-bundled Svelte code.
- The host does not run plugin SQL, so migration 100 would have no supported home.
- Plugins reach the host only over loopback HTTP. The SDK client covers contacts, invoices and payments, not matters,
  tasks or chat history.
- Practice-only mode does not load plugins, and tenant plugin discovery requires writable Finance access. The
  assistant's main users are practice workspaces.

ADR-005 already assigns "paid or optional capability that touches core data" to in-process modules.

## Decision

Three layers, each with one job.

| Layer | Where | Who controls it | What it covers |
|---|---|---|---|
| **AI off switch** | Core, `settings.ai_enabled` | Workspace owner or admin | Every AI call and every AI surface in the workspace |
| **Workspace Guide** | Core, `internal/ai` | Free; on unless AI is off | Onboarding help and settings changes the user confirms |
| **Assistant module** | `ee/assistant`, registered through `pkg/moduleapi` | Entitlement in `tenant_modules`, then owner or admin | The strip and panel, the matter, task, finance and feedback agents, page context, attachments, `/` commands, saved history |

### AI off switch

- A boolean workspace setting, `ai_enabled`, default `true`. Only roles with `CanManageSettings` may change it. Each
  change is a standalone update and writes a tenant audit event, like `chat_agent` changes today.
- When it is `false`, the host rejects every AI route for that workspace with `403`, before any provider call. This
  covers `/ai/chat`, `/ai/conversations*`, agent draft generation and any route the assistant module registers. The UI
  hides the strip, the mobile tab, the Ctrl/⌘ J shortcut and the Guide.
- One server-side check owns this rule. The UI hiding is convenience, not enforcement.
- Turning AI off keeps stored chat history. Retention rules still apply.

### Workspace Guide (free)

The Guide stays in the core and becomes able to change settings.

- **Propose, then confirm.** A settings tool never writes. It returns a proposed change. The panel shows the change as a
  card with **Apply** and **Cancel**. **Apply** calls the existing settings endpoint as the signed-in user. The model
  never holds a credential and never applies its own proposal.
- **Same rules as the UI.** The apply call goes through the same handler, role check and audit event as the Settings
  page. The Guide can propose nothing the user could not do by hand.
- **Allowed changes (v1):** company profile and branding fields already accepted by `UpdateTenant`, turning individual
  chat agents on or off, and inviting a teammate with a non-owner role.
- **Not allowed:** roles and permissions of existing users, removing users, API keys and provider credentials, the AI
  off switch itself, module entitlement, period locks, currency and invoice numbering.
- **Onboarding.** The Guide reads the Setup Center's progress and suggests the next unfinished step. The Setup Center
  offers "Set up with the Guide" as an entry point.

### Assistant module

- Module ID `assistant`, registered like Finance. Its migrations take over the chat-history tables, including
  migration 100's `chat_turns.attachments`, with a capability marker per ADR-005.
- `pkg/moduleapi` gains narrow host services the assistant needs: matter and task lookup for the signed-in user, chat
  history storage, and the workspace's AI provider. The module imports nothing from `internal/`.
- When the module is absent or disabled for a workspace, its routes return `404`, and the workspace sees only the
  Guide.
- The panel UI ships in the `ee` build. The core build keeps a minimal panel that hosts only the Guide.

### Free tier later

A future free tier may move individual assistant features into the core. Each feature lives behind its own component and
host service, so moving one is a relocation, not a rewrite. This ADR ships no free tier beyond the Guide.

## Consequences

- A workspace with `ai_enabled = false` makes no AI provider calls. This can be tested and shown to a client or a
  regulator.
- Not buying the module no longer means "no AI", because the Guide is free. The off switch is the answer to "no AI".
- The core and `ee` builds differ in AI surface. CI must build and test both.
- `pkg/moduleapi` grows. Each new host service becomes part of the versioned public contract.
- Moving the chat-history migrations into the module changes which build owns those tables. Existing databases already
  have them, so the module's first migration must be idempotent and record the marker without recreating data.
- The Guide becomes the first AI feature that can change data. Its tool output must be treated as untrusted input to
  the confirm card, and applying a change must re-validate everything server-side.

## Rollout

1. Ship the off switch first. Existing workspaces default to `ai_enabled = true`, so nothing changes until an owner or
   admin turns it off.
2. ~~Grant `assistant` entitlement to existing workspaces.~~ Superseded by the 2026-12-06 amendment: no workspace uses
   the assistant, so there is nothing to grant. Workspaces get the Guide only until an owner or admin unlocks the
   assistant.

## Open questions

- **Agent draft generation (ADR-010).** Settled by the 2026-12-06 amendment: it moves into the module.
- **Pricing and the entitlement source.** Superseded by the 2026-12-06 amendment: the assistant is unlocked by email,
  not sold. Paid modules, if any, follow ADR-005.

## Amendment 2026-12-06: email unlock replaces paid entitlement

No workspace uses the assistant yet. The assistant is no longer sold. It is a free lead-generation unlock for
self-hosted installs. This amendment supersedes the paid-entitlement parts of the decision above.

### Changed

- **Unlock, not purchase.** On a self-hosted install, an owner or admin chooses **Unlock AI** and enters an email
  address. The licensing authority sends a 6-digit code. When the code is confirmed, the authority records the email as
  a lead and returns a signed receipt for the `assistant` module scope.
- **Receipt never expires.** The unlock receipt does not need check-ins and works offline. It is separate from ADR-005's
  short-lived paid receipts, so lapsed-licence rules do not apply to it.
- **Draft generation moves into the module.** ADR-010 agent draft generation is unlocked with the rest of the
  assistant. This settles the open question above.
- **The module owns the chat tables.** `chat_conversations` and `chat_turns` move out of core `001_core` into the
  module's first migration. No production database exists, so the public demo is reset instead of migrated.
- **No backfill.** There are no existing workspaces to grant.
- **Implied consent.** Unlocking is the consent: the form says the email is used for product updates and marketing,
  with no separate checkbox. Leads record consent version `unlock-v1`. Under CASL, implied consent from this kind of
  relationship is time-limited, so a legal check is advised before marketing to older leads.
- **Irrevocable receipts.** Unlock receipts are irrevocable; anyone with a mailbox can obtain one for any installation
  ID. Acceptable because the unlock captures leads and does not enforce payment. If the assistant becomes paid,
  revoking them requires rotating the signing key.
- **Core keeps only the Guide (implemented 2026-12-06).** Core no longer creates `chat_conversations`, `chat_turns` or
  `product_feedback_receipts`; those tables now come only from the module's migrations. Core `/ai/chat` serves only the
  Guide and returns 403 for other agents. `/agent-work/{taskID}/generate-draft` keeps its access checks, limits,
  reservation and revalidation in core, then delegates the prompt to the module's `moduleapi.Module.DraftGenerator`,
  which calls the host's `AIServices.DraftModel()`. Without the module the route returns 404.

### Unchanged

- The AI off switch (`ai_enabled`) blocks every AI call, including module routes, in every build.
- Per-agent switches (`settings.chat_agents`) still apply after unlock. The unlock does not replace them.
- The Workspace Guide stays free in core, and no email is needed for it.
- Module code imports only `pkg/moduleapi`.

### Security rules for the module host

- Module chat requires an interactive signed-in session. API tokens are rejected, as they are on core `/ai/chat`.
- On the public demo, module chat-history routes are refused, as they are in core.
- Host data reads (matters, tasks) follow core route rules and are not gated by the AI switch. Every model call and
  chat-history access is.
- Only the `assistant` module receives AI services: `Services.AI()` returns nil for every other module. Widening
  access is a deliberate core change.
- The module enforces per-agent switches through `AIServices.AgentEnabled`. It reads `settings.chat_agents` with
  the roster's rule: an unset agent counts as enabled. It does not include the AI off switch, which model calls
  check separately. Unknown agent IDs return `ErrInvalid`.

### Finance mode amendment

- Finance provider sharing defaults to off. An owner or admin can enable or revoke it for the firm from Team → Agents. Finance mode sends the current request and any authorized invoice summary to the provider assigned to Matter Assistant.
- Finance declares `get_invoice` as a read-only tool. The host lists and invokes it through the assistant's existing AI services. Finance itself has no AI services. The tool requires a UUID from the current user request and checks interactive session, workspace membership, reporting permission, both module entitlements, and matter visibility at invocation. Missing and hidden invoices receive the same response. The allowlist is invoice number, status, due date, currency and total.
- Finance mode is stateless between requests. Linchpin neither saves nor replays Finance mode messages, results or proposals. The host checks consent and previously read records again before sending a follow-up to the provider.
- A journal proposal fills the existing editor for the user to review and edit. The user's explicit save creates a draft through the normal finance API. Posting remains a separate user action through the standard post endpoint.

### Receipt contract and future billing

Paid plans are on the roadmap, so the boundary is fixed now:

- **The signed receipt is the stable contract** between installs and the licensing authority: the ADR-005 format, scoped
  to installation, workspace and module, checked offline by core. Unlock receipts are irrevocable, so this format is
  public from `v0.1.0` and changes only in a backward-compatible way.
- **Billing is built on Stripe, in our licensing authority.** Stripe hosts checkout (including trials, coupons and $0
  orders), the customer portal, payment retries and the dashboard. A Stripe webhook in the authority maps prices to
  modules and feeds the existing entitlement path (`/v1/events`), which signs ordinary short-lived receipts. Core never
  talks to Stripe.
- **Why not a third-party licence server:** we compared Keygate, Keygen CE, Keypost, openlicensd, Distr and others.
  Stripe already covers most of the paid-plan work, so each would add a system to run (and, for most, a bridge to our
  receipts) for little saved. Distr remains an option for sales-led on-prem deals.
- **Open for the billing work:** `SaveModuleReceipt` keeps only the receipt with the highest (revision, issued) pair. A
  paid assistant receipt would replace a workspace's unlock receipt, so when the paid plan lapses the workspace must
  fall back to its unlock rather than lose read/write access. Settle this before selling the assistant.

### Out of scope

Payment and billing, email unlock on hosted, expiry or check-ins for the unlock, and new AI features.

### Consequences of the amendment

- The licensing authority stores personal data (lead emails) and sends email. It needs a retention rule and abuse limits
  on code requests.
- A forwarded or shared receipt is bound to one installation and workspace scope, so copying it to another install does
  not work.
- Anyone who edits a self-hosted binary can bypass the unlock. This is accepted: the unlock is for lead capture, not
  enforcement.

### Self-hoster licensing defaults (2026-12-07)

Licensing is always on. The API has the official authority's URL and public key built in, overridden only by setting
both. The installation ID is generated and bound in the database on first start, then reused. The installation token
is optional: without it the email unlock still works and the install never calls `/v1/check`. Every installed
licensed module (assistant and finance) needs a verified receipt; there is no bypass, so finance needs a token.

### Official release builds (2026-12-07)

Release images and binaries build with `-tags "official ee"`. `official` pins the licensing authority:
setting `LINCHPIN_LICENSING_URL` or `LINCHPIN_LICENSING_PUBLIC_KEY` stops startup, so the override exists only for
test and developer builds. `ee` registers `ee/assistant` and `ee/finance`, so
release images ship the assistant locked until email unlock and Finance (Beta) locked until a paid entitlement. The
`assistant` tag alone still registers only the assistant (`internal/modules/imports_assistant.go`). The migrator
carries the same tags so the modules' migrations run. Use of a shipped module is licensed by the ee/LICENSE section 6
module grant once that module is enabled; bypassing the licence check voids that grant (section 7).

### Unlock ownership (2026-12-06)

- The email unlock handlers (`cmd/api/handlers_unlock.go`) and the licensing authority (`cmd/licensing`) stay in core. (The authority later moved to the private `lawyerlabs/shared` repository, `layer-licence/`; installs share only the receipt format in `pkg/license`.)
  They are licensing plumbing, not AI logic. Any module can reuse them, and only `modules.PerpetualModule` ties them to
  the assistant.
- The module does not implement the unlock. Core checks the receipt and gates module routes.

### Shared email codes (2026-12-07)

The licensing authority also serves `/v1/codes/start` and `/v1/codes/verify` for other apps that need an emailed
one-time code (login, sign-up or feature unlock). It runs in the same binary, database and container and reuses the
unlock code generation, hashing, attempt lock, rate limits and SMTP account. Each app is registered with its own key,
sender, subject and optional consent label; leads are kept only for apps with a label. Codes of both kinds share one
`email_codes` table keyed by scope. The `/v1/unlock/*` contract and receipts are unchanged.
