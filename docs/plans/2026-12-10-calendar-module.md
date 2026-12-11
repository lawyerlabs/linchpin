# Calendar module with two-way Outlook sync: stacked PRs

**Decision:** [ADR-015](../adr-015-calendar-module.md)
**Date:** 2026-12-10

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

### PR 0: ADR-015, ADR-009 amendment and this plan (docs)

Branch `docs/calendar-module`.

### PR 1: host task access for modules

- Add due-date writes to the host task services: set or clear a task's due date as an acting user, with the core's
  matter-access check, task event (`due_date`) and audit in one transaction.
- Let a module job read one user's deadlines with that user's visibility (`MyDeadlines` scoped to a given user).
- Tests: access denied for a hidden matter, task event and audit written, rollback on error.

Accept: an ee test module can move a due date only for tasks the acting user can see.

### PR 2: module skeleton, page and navigation

- `ee/calendar` with `Register`, ID `calendar`, paid entitlement, navigation entry `/calendar`, boundary test.
- Frontend under `ee/calendar/frontend`: SVAR Calendar wrapped for named buttons, 24-hour or firm time format and the
  firm's week start; month, week and agenda views of `MyDeadlines`; links to `/boards/deadlines`.
- Rail item appears only when the module is enabled.
- Tests: route hidden without entitlement, nav item visibility, component tests for the wrapper's accessible names.

Accept: an entitled firm sees Calendar in the rail and its deadlines on the page; others see no change.

### PR 3: firm Microsoft app settings

- Tenant credential provider `microsoft-calendar` with fields directory ID, client ID, client secret (secret) and
  secret expiry date.
- Settings page for owners and admins: setup steps, the exact redirect URI to copy, event detail (minimal or full,
  default minimal), data-leaves-Linchpin acknowledgement, Test connection (client-credentials token request against
  the directory, no user data).
- Expiry warning 30 days ahead on Today for owners and admins.
- Docs: SELF_HOSTING.md and INSTALL_WITH_AN_AGENT.md app-registration guide.

Accept: an admin can save, test and replace the app; secrets are never returned by the API.

### PR 4: per-user connect

- Tenant migration: `calendar_connections(user_id, ciphertext, nonce, status, delta_link, last_synced_at,
  failure_count, updated_at)`.
- `GET /calendar/microsoft/connect` starts authorization code + PKCE with a state cookie (pattern from the OpenRouter
  connect flow); callback exchanges the code, seals the refresh token with `credentials.Seal` under purpose
  `calendar:microsoft:<user_id>`.
- Disconnect deletes the token. Membership removal and app credential deletion disconnect every affected user.
- Tests: state mismatch, expired state, refused code, token never logged or returned.

Accept: a user connects and disconnects; nothing about their Microsoft account beyond status is shown to others.

### PR 5: push to Outlook

- Tenant migration: `calendar_event_links(task_id, user_id, event_id, synced_due_date, updated_at)`.
- Module job every 5 minutes: for each connected user, create, update or delete all-day events to match their
  incomplete assigned tasks with due dates. Event content follows the firm's detail setting.
- Per-user backoff; three consecutive auth failures mark the connection broken and prompt reconnect.
- Tests against a fake Graph server: create, update, delete on completion, reassignment and lost access; detail
  setting change rewrites events.

Accept: a deadline appears in Outlook within one job interval and disappears when it no longer applies.

### PR 6: pull date moves

- Read calendar view delta for the sync window, store the delta link, handle `@removed` and expired delta tokens
  (full resync).
- Linked event with a new start date: set the task due date through PR 1's host write as the connected user. If the
  task changed in Linchpin since last sync, Linchpin wins and the event is reset.
- Deleted event: drop the link only.
- Tests: move, conflict, delete, unlinked events ignored, user lost matter access between syncs.

Accept: moving an event in Outlook changes the task's due date and records who moved it.

## Risks

- Polling every 5 minutes for every connected user hits Graph throttling in large firms. Mitigated by delta queries
  and per-user backoff; revisit only if a firm reports lag.
- Graph's unbounded event delta is beta-only, so sync uses a fixed calendar view window.
- Secret expiry silently stops sync without the warning in PR 3.
- Event titles in Full mode put matter names in Microsoft 365. Default stays Minimal.
