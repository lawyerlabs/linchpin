# Calendar module with two-way Outlook sync: stacked PRs

**Decision:** [ADR-015](../adr-015-calendar-module.md)
**Date:** 2026-12-10
**Reconciled:** 2026-12-10 with [confirmed design interview](../calendar-outlook-grill-design.md)

## Scope

- `ee/calendar` module, paid entitlement, `/calendar` page and rail item.
- Firm-registered Microsoft app, per-user Outlook connection.
- Push deadlines to Outlook; pull date moves back.

## Out of scope

- Google Calendar, CalDAV, iCal feeds.
- Hearings, appointments and limitation dates as records.
- Title edits or new events from Outlook.
- Graph change notifications (webhooks).
- A shared LawyerLabs Entra app.

## PRs

Each PR targets `dev` (or the previous PR until it merges) and passes `make test`, the ee build and the boundary
checks in ADR-005.

### PR 0: ADR-015, ADR-009 amendment and this plan (docs) — **merged**

Branch `docs/calendar-module` (PR #134).

### PR 1: host task access for modules — **merged**

Branch `feat/calendar-host-tasks` (PR #135).

- Add due-date writes to the host task services: set or clear a task's due date as an acting user, with the core's
  matter-access check, task event (`due_date`) and audit in one transaction.
- Let a module job read one user's deadlines with that user's visibility (`MyDeadlines` scoped to a given user).
- Tests: access denied for a hidden matter, task event and audit written, rollback on error.

Accept: an ee test module can move a due date only for tasks the acting user can see.

### PR 2: calendar-only UI — merged as PR #137 (`9045bedc`)

The change adds the paid `ee/calendar` module and read-only task deadline calendar. PR #137 merged into `dev` with
passing CI; entitled browser verification remains open. Required UI scope: month, week and accessible agenda views; date-only task deadlines; no appointment
import or scheduling UI; rail visibility gated by entitlement and links to `/boards/deadlines`. No Outlook connection
in this PR.

Acceptance: with paid entitlement and authenticated Linchpin user, Month/Week render correctly, deadline content is
read-only, and direct `/calendar` access works; non-entitled users see no change. This UI gate does not establish
Microsoft Graph behavior. The linked commit title describes a read-only calendar; do not infer Outlook sync or
feature-complete acceptance from it.

### PR 3: connection and settings (separate PR)

- Tenant credential provider `microsoft-calendar` with fields: directory ID, client ID, client secret (secret). No
  manual expiry date field. Auth-failure detection: on a failed token request, show the failure to owners and admins
  with repair steps (rotate secret in Entra, re-enter in Linchpin); distinguish firm app failures from user consent
  failures.
- Settings page for owners and admins: setup steps, the exact redirect URI to copy, data-leaves-Linchpin
  acknowledgement, Test connection (client-credentials token request against the directory, no user data).
- Docs: SELF_HOSTING.md and INSTALL_WITH_AN_AGENT.md app-registration guide.
- Defer connection persistence schema until Graph feasibility gates are resolved. Do not assume approved columns or a
  stored delta link; document and review the required state before proposing a migration.
- `GET /calendar/microsoft/connect` starts authorization code + PKCE with a state cookie (pattern from the OpenRouter
  connect flow); during connect the user selects an existing Outlook calendar as destination. Callback exchanges the
  code, seals the refresh token with `credentials.Seal` under purpose `calendar:microsoft:<user_id>`.
- Disconnect removes authorization and stops sync; retain existing Outlook events with stale notice. Defer cleanup
  implementation to its own later PR; cleanup may delete only recorded sync-created IDs, after separate confirmation,
  while authorization remains valid.
- Membership removal and app credential deletion disconnect affected users; remote cleanup is unavailable afterward.
- Tests: state mismatch, expired state, refused code, token never logged or returned; disconnect leaves events;
  calendar-unavailable pauses and prompts reselection.

Accept: an admin can save, test and replace the app. A user connects, selects a calendar, and disconnects with events
retained. Secrets are never returned by the API.

### PR 4: export to Outlook — blocked on Graph feasibility gates

Before implementation, require the Microsoft Graph test-tenant probes and creation recovery strategy in ADR-015 §6.
The separate Linchpin UI gate verifies paid entitled authenticated Month/Week rendering, read-only presentation and
direct `/calendar` access; it does not establish Graph semantics. Do not create sync tables or assume `transactionId`
provides idempotency. An ambiguous POST outcome must not trigger a blind duplicate-producing retry. If reliable
reconciliation cannot be proven, this stage remains blocked pending a design decision.

Once unblocked: poll every five minutes; export eligible incomplete tasks assigned to the connected user and inside
the 30-day-back/18-month-ahead window as generic all-day "Linchpin deadline" markers, without client or matter detail.
Retain out-of-window links and show status; reconcile on re-entry. Pause and surface status/failures for completion,
permission loss, selected-calendar unavailability, and auth failures. Establish date-only encoding and recovery behavior
from verified evidence before fixing schema or API contracts.

Acceptance: one correct marker per eligible task, with recoverable create/update/delete behavior and visible sync
status. Fake-server tests must cover retries, ambiguous outcomes, authorization changes, window boundaries, and date
round-trips. An appearance within one interval is not a freshness guarantee during failures or throttling.

### PR 5: inbound date moves and conflict resolution — subject to Graph feasibility gates

Proceed subject to ADR-015 §6 Graph gates. A bounded full window read is a documented candidate, not proof of reliable
selected-calendar polling or deletion/recovery semantics. Primary-calendar delta documentation does not prove
selected-calendar delta. A missing event in a window or ambiguous `@removed` is not proof of deletion. Do not unlink
based on absence or ambiguous status; keep state and report uncertainty until authorized Microsoft test-tenant probes
establish reliable evidence.

For verified linked-event date moves, enforce connected user's current write permission and incomplete-task rule. If
both sides changed since agreed sync state, pause that link and present both dates for connected-user resolution; no
automatic Linchpin win. Ignore title edits. Deleted Outlook event unlinks only, never deletes task. Timed or multi-day
edit pauses for correction. Keep date values date-only; validate actual Graph encoding rather than assuming UTC solves
all-day semantics.

Tests: selected-calendar polling, moved-out-of-window versus deletion, ambiguous errors, date moves, simultaneous
changes, connected-user-only resolution, completion/permission loss, title edits, timed/multi-day edits, and no task
delete on Outlook unlink.

Acceptance: an authorized inbound date move updates only eligible task, with conflict pause and no guessed deletion.
Until deletion evidence is reliable, do not ship destructive unlink behavior.

## Risks and open gates

- Five-minute cadence is not a freshness guarantee; Graph throttling, outages, revoked consent and expired app secrets
  can extend lag. Surface last successful sync, failures, pauses and exclusions.
- Microsoft documentation proves v1.0 delta for primary calendar, not selected non-primary calendar. Authorized
  Microsoft test-tenant probes are required before choosing selected-calendar polling behavior. Separately, verify the
  paid entitled authenticated Linchpin UI (Month/Week, read-only, direct `/calendar`) without treating it as Graph proof.
- Window absence and ambiguous `@removed` cannot establish deletion. Safe event-level deletion evidence is unresolved.
- `transactionId` is accepted on event creation, but documented retry/idempotency guarantees are absent. An ambiguous
  create result must not be blindly retried; safe recovery strategy remains open.
- No manual secret-expiry field means no predictive warning. Classify app configuration failures separately from user
  consent failures; show repair guidance.
- Minimal markers still disclose due dates to Microsoft 365. No client/matter details, appointments or Outlook-to-task
  creation in v1.
- Out-of-window, completed-task, permission-loss and unavailable-calendar links need visible states and safe recovery.
  Changing selected calendar requires explicit reselection and confirmed re-export; never fallback to default.
- Do not settle sync schema or create sync tables until Graph feasibility and recovery gates are resolved.

## Follow-up issues

- [#138: Verify paid Calendar browser flow](https://github.com/lawyerlabs/linchpin/issues/138).
- [#139: Prove selected-calendar Microsoft Graph sync feasibility](https://github.com/lawyerlabs/linchpin/issues/139) — blocks sync schema and dependent implementation.
- [#140: Deliver Outlook deadline sync](https://github.com/lawyerlabs/linchpin/issues/140) — tracks the four stages below.

## Stage sequence

1. Connection/settings.
2. Export, only after creation and selected-calendar feasibility gates pass.
3. Inbound moves/conflicts, only after polling and deletion evidence pass.
4. **PR 6: recovery and cleanup.** Implement recovery for paused/failed links and separately confirmed cleanup of
   recorded sync-created event IDs, available only while authorization remains valid. Never delete unrelated events.
   Tests cover partial cleanup failure/retry, revoked authorization, stale events after disconnect, and proof that only
   recorded sync-created IDs are deleted. Acceptance: user sees cleanup count and confirms before deletion; failures
   remain visible and retry cannot broaden deletion scope.

Each stage is a separate PR with its own tests and acceptance proof, subject to its applicable feasibility gates.
