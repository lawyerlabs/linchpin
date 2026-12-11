# ADR-015: Calendar module with two-way Outlook sync

**Status:** Proposed; calendar-only PR #137 (`9045bedc`) merged into `dev` with passing CI, while entitled browser verification remains open (#138). Reconciled with the [confirmed design interview](calendar-outlook-grill-design.md).
**Date:** 2026-12-10
**Related:** [ADR-005](adr-005-module-contract.md), [ADR-007](adr-007-tenant-credentials.md), [ADR-009](adr-009-practice-navigation.md)
**Plan:** [Calendar module stacked PRs](plans/2026-12-10-calendar-module.md)

## Context

Fee earners live in Outlook. Linchpin deadlines are task due dates (`matter_tasks.due_date`, a `date`), listed today at
`/boards/deadlines`. Nobody sees them in Outlook, and a date moved in Outlook never reaches Linchpin.

Two earlier decisions point elsewhere:

- ADR-005 lists calendar as a runtime plugin. Runtime plugins run out of process and cannot change a task and write
  its audit in one transaction. Two-way sync changes task due dates.
- ADR-009 says Calendar is a view inside Today and Workflows, not a rail item.

Self-hosted firms run Linchpin on a private Tailscale address. Microsoft cannot reach it, so Graph change
notifications (webhooks) are not available. Microsoft only sends users back to redirect URIs registered on the app,
with no wildcards for apps that sign in work accounts across organisations
([Microsoft: redirect URI restrictions](https://learn.microsoft.com/en-us/entra/identity-platform/reply-url)).

## Decision

### 1. A paid `ee/calendar` module

Calendar is a first-party module under `ee/calendar` (ADR-005, amendment 2026-12-07), gated by paid entitlement like
Finance. The core build has no calendar page and no Microsoft code. This replaces the "calendar" example in ADR-005's
runtime plugin row.

The module owns:

- the `/calendar` page (month, week and accessible agenda views of the user's deadlines, SVAR Calendar wrapped per
  the UI transition plan);
- the Microsoft connection, sync job and its tables (tenant migrations).

It reads and changes tasks only through the host, so due-date changes keep the core's matter-access checks, task
events and audit.

### 2. Each firm registers its own Microsoft app

There is no LawyerLabs Entra app. The firm's Microsoft 365 admin registers a single-tenant app in the firm's own
directory, with redirect URI `https://<firm's Linchpin address>/calendar/microsoft/callback` and delegated
`Calendars.ReadWrite` and `offline_access`. The admin enters the directory (tenant) ID, client ID and client secret in
Linchpin. They are stored as a tenant credential (ADR-007, encrypted per tenant).

Why not one shared app:

- One app cannot list every firm's private address as a redirect URI. A relay would put LawyerLabs in every sign-in.
- Its secret would sit on every self-hosted server. Anyone with one server could act as the app for every firm.
- Each firm's admin would consent to a third-party publisher, and sync would depend on LawyerLabs staying up.

Hosted Linchpin uses the same path: each firm brings its own app. A shared hosted app can be added later without
changing the sync model.

Costs: about ten steps in the Entra portal, documented in SELF_HOSTING.md with a "Test connection" button. Client
secrets expire (Entra offers at most 24 months). Linchpin stores no manual expiry date, so there is no predictive
reminder in v1. It detects failed token requests, shows the failure to the admin with repair steps, and tells a user
whose own consent failed to reconnect. Not every authorization failure is fixed by rotating the app secret.

### 3. Each user connects their own calendar

Each user signs in with Microsoft (authorization code flow with PKCE and a confidential client) and syncs only their
own work. The refresh token is sealed with `credentials.Seal` under a per-user purpose. A user can disconnect at any
time; disconnecting removes the token and stops sync but leaves existing Outlook events in place. Those events will
no longer update and are marked stale in the confirmation. A separately confirmed cleanup step — available only while
authorization still works — deletes events whose IDs Linchpin recorded as sync-created; the count is confirmed before
any deletion. Removing a user, revoking their membership, or deleting the firm's app credential disconnects the user
the same way; remote cleanup is unavailable once authorization is gone. No calendar-destination fallback is used;
the user selects an existing Outlook calendar when connecting, and if that calendar is later unavailable sync pauses
until the user reselects and confirms re-export.

### 4. What syncs

Linchpin to Outlook. An eligible task is incomplete, assigned to the connected user, and has a due date. It becomes
one all-day event in the user's selected Outlook calendar. The event title is the generic marker "Linchpin deadline";
no client name, matter name, task description, attendees, or meeting details are included. Linchpin creates, updates
and deletes only events it created, tracked by event ID. The link is paused with an alert when the task completes or
the connected user loses write permission; the existing minimal event may remain, and the alert shows no matter data
to a user who lost access. The event is deleted when the due date is cleared or the task is reassigned.

Sync window. The polling job operates over a fixed window: 30 days back through 18 months ahead. Tasks with due dates
outside this window retain their link, have their updates paused, and show an explicit out-of-window status; updates
resume automatically when the date re-enters the window. No date changes are written for out-of-window tasks.

Outlook to Linchpin. Only date moves come back. Moving the event to another day sets the task's due date to the
event's start date, enforced with the connected user's current write permission. Title, body and other edits are
ignored and do not change the Linchpin task deadline. Deleting the event in Outlook unlinks it and never deletes or changes the
task. Events not created by Linchpin are never read into Linchpin. Converting a linked event to timed or multi-day
pauses the link for correction rather than guessing a deadline.

Conflicts. If both sides changed the date since the last sync, the link is paused and the user is shown both proposed
dates and asked which to keep. Only the connected Outlook user may resolve the conflict, provided they still have
task write permission. No automatic overwrite occurs.

### 5. Event detail is minimal only

Every event is an all-day "Linchpin deadline" marker, whatever the matter number, link or task details. There is no
firm or user setting for descriptive events in v1. Descriptive titles, client or matter names are deferred until a
consent and privacy policy is specified ([design record](calendar-outlook-grill-design.md)). Connecting Outlook still
copies a deadline date into Microsoft 365, so turning on sync shows the same data-leaves-Linchpin acknowledgement as
other providers (ADR-007).

### 6. Polling, not webhooks

A module job (`moduleapi.Job`) runs every 5 minutes per firm. For each connected user it pushes pending Linchpin
changes, then reads the user's selected calendar for changes in the fixed window (30 days back through 18 months
ahead) and applies date moves for linked events. Graph errors back off per user; three consecutive auth failures mark
the connection broken and show the user a reconnect prompt. Polling also keeps refresh tokens in use.

The UI shows the last successful sync, failures, paused links and deadlines outside the window. If the selected
calendar is deleted or unavailable, sync pauses with a connection error until the user selects a new calendar and
confirms re-export, avoiding duplicates.

#### Graph API — verified facts and open gaps (sources 2026-12-10)

Sources: [event-delta v1.0](https://learn.microsoft.com/en-us/graph/api/event-delta?view=graph-rest-1.0),
[calendar-post-events v1.0](https://learn.microsoft.com/en-us/graph/api/calendar-post-events?view=graph-rest-1.0),
[event-get v1.0](https://learn.microsoft.com/en-us/graph/api/event-get?view=graph-rest-1.0).

**Verified (documentation):**

- `GET /me/calendarView/delta` is documented at v1.0 for the primary calendar only. The selected-calendar variant
  `GET /me/calendars/{id}/calendarView/delta` appears only in the beta endpoint. The sync implementation must not
  assume v1.0 delta is available for a non-primary selected calendar.
- `GET /me/calendars/{id}/calendarView` (bounded windowed read without delta) is documented at v1.0 for any calendar
  the user owns. It is a documented candidate for inbound change detection on a selected non-primary calendar, not a verified sync strategy.
- `POST /me/calendars/{id}/events` with `Calendars.ReadWrite` is documented at v1.0. The `transactionId` field is
  accepted but its deduplication window and retry-safety guarantee are not specified in the documentation; retries
  cannot rely on it for safe idempotency.
- Event GET (`GET /me/events/{id}`) supports a `Prefer: outlook.timezone` request header. The documentation reviewed
  does not establish a safe date-only encoding/timezone strategy for this product's selected-calendar workflow.
  Determine it with live Graph create/read round-trip probes before implementation; do not assume UTC or another
  default.

**Design direction (subject to verification):**

A bounded windowed read (`/me/calendars/{id}/calendarView`) is a documented candidate for reading a selected calendar.
Its reliability for this sync workflow, particularly deletion and recovery semantics, is not established. The v1.0
documentation establishes primary-calendar delta only; it does not prove selected-calendar delta. Do not assume the
beta route is available at v1.0. Window absence and ambiguous `@removed` results are not deletion evidence. Preserve
links unless authorized Microsoft Graph probes establish reliable event-level deletion semantics; report ambiguity
without unlinking. Date-only encoding and timezone behavior also require successful live Graph create/read round trips;
no UTC or other default is approved.

**Open gates before dependent stages:**

- **Linchpin UI gate:** With paid entitlement and an authenticated Linchpin user, verify Month/Week rendering, read-only
deadline presentation, and direct `/calendar` access. This gate concerns the app UI, not Microsoft Graph semantics.
- **Microsoft Graph gate:** Using an authorized Microsoft test tenant, probe selected-calendar window reads/delta
availability, event movement/deletion and out-of-window behavior, creation retry/reconciliation, and date-only
create/read round trips. Documentation proves primary-calendar delta only; selected-calendar delta is unproven.
- Reliable deletion versus moved-out-of-window detection remains unestablished. A 404's meaning under owner/delegate
permissions and error conditions requires evidence.
- `transactionId` is accepted, but its deduplication and retry guarantees are undocumented. Do not blindly retry an
ambiguous POST; prove safe reconciliation or keep export blocked.

Do not finalize sync tables or contracts until relevant Graph gates settle. Block only dependent stages and record
evidence before proceeding.

### 7. Navigation

Calendar is a rail item after Workflows when the module is enabled for the firm (ADR-009 amendment 2026-12-10). It
is the home of personal deadlines: `/boards/deadlines` stays as the list view and both link to each other. Without
the module the rail is unchanged.

## Consequences

- `pkg/moduleapi` (or the module's core import allowlist) needs task due-date writes that run as the signed-in or job
  actor with core access checks and audit. Today `moduleapi.Tasks` is read-only.
- The job runs as the module actor but must act per user: it needs each user's visible tasks, not the actor's.
- Connection and event-link persistence are required, but schema and sync-state fields remain undecided until the
  Graph feasibility and retry/deletion gates in §6 are settled. Do not treat proposed table sketches as approved schema.
- Self-hosting docs gain an Entra app registration guide and secret-rotation steps.
- The `/calendar` page shows date-only task deadlines. It does not import Outlook appointments. Hearings, appointments
  and limitation dates need their own records first.
- Retained events become stale after disconnect, and the confirmation must say so. Cleanup deletes only recorded IDs.
- Paid entitlement expiry and read-only lifecycle follow the module contract (ADR-005) and need tests before shipping.

## Alternatives considered

- **One-way iCal feed.** Smallest build, but Outlook refreshes subscribed feeds slowly and the user asked for moves in
  Outlook to update Linchpin.
- **One LawyerLabs multi-tenant app.** Rejected for self-hosting; see section 2.
- **Admin consent with application permissions to write every staff calendar.** Gives Linchpin access to the whole
  Microsoft tenant. Rejected for least privilege.
- **Runtime plugin.** Cannot change tasks and audit in one transaction. Rejected.
- **Accept title edits or new Outlook events.** Title edits would drift from matter naming. Creating tasks from Outlook
  needs a matter picker. Both deferred.
