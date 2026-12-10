# ADR-015: Calendar module with two-way Outlook sync

**Status:** Proposed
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

- the `/calendar` page (month, week and agenda views of the user's deadlines, SVAR Calendar wrapped per the UI
  transition plan);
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
secrets expire (Entra offers at most 24 months). Linchpin stores the expiry the admin enters and warns owners and
admins 30 days ahead and when sign-in fails with an expired secret.

### 3. Each user connects their own calendar

Each user signs in with Microsoft (authorization code flow with PKCE and a confidential client) and syncs only their
own work. The refresh token is sealed with `credentials.Seal` under a per-user purpose. A user can disconnect at any
time; disconnecting deletes the token and the events Linchpin created. Removing a user, revoking their membership or
deleting the firm's app credential does the same.

### 4. What syncs

Linchpin to Outlook. An incomplete task assigned to the user with a due date becomes an all-day event in the user's
default calendar. Linchpin creates, updates and deletes only events it created, tracked by event ID. The event is
deleted when the task completes, loses its due date, is reassigned, or the user loses access to its matter.

Outlook to Linchpin. Only date moves come back. Moving the event to another day sets the task's due date to the
event's start date. Title, body and other edits are ignored and overwritten on the next push. Deleting the event in
Outlook unlinks it and never deletes or changes the task. Events not created by Linchpin are never read into
Linchpin.

Conflicts. If both sides changed the date since the last sync, Linchpin wins and the Outlook event is reset. The user
sees the overwrite in the task's history.

### 5. Event detail is a firm setting

Owners and admins choose the event content:

- **Minimal (default):** "Deadline: <matter number>" and a link to the task.
- **Full:** task title, matter name and a link to the task.

No description, client contact details or files are sent in either mode. The setting applies to the next sync of every
event. Connecting Outlook copies work data into Microsoft 365, so turning on sync shows the same data-leaves-Linchpin
acknowledgement as other providers (ADR-007).

### 6. Polling, not webhooks

A module job (`moduleapi.Job`) runs every 5 minutes per firm. For each connected user it pushes pending Linchpin
changes, then reads Graph's calendar view delta for a fixed window (30 days back to 18 months ahead) and applies date
moves for linked events. The delta link is stored per user. Graph errors back off per user; three consecutive auth
failures mark the connection broken and show the user a reconnect prompt. Polling also keeps refresh tokens in use.

### 7. Navigation

Calendar is a rail item after Workflows when the module is enabled for the firm (ADR-009 amendment 2026-12-10). It
is the home of personal deadlines: `/boards/deadlines` stays as the list view and both link to each other. Without
the module the rail is unchanged.

## Consequences

- `pkg/moduleapi` (or the module's core import allowlist) needs task due-date writes that run as the signed-in or job
  actor with core access checks and audit. Today `moduleapi.Tasks` is read-only.
- The job runs as the module actor but must act per user: it needs each user's visible tasks, not the actor's.
- New tenant tables: Microsoft connection per user (sealed token, delta link, status) and event links (task, user,
  event ID, last synced date).
- Self-hosting docs gain an Entra app registration guide and secret-rotation steps.
- Calendar shows task deadlines only. Hearings, appointments and limitation dates need their own records first.

## Alternatives considered

- **One-way iCal feed.** Smallest build, but Outlook refreshes subscribed feeds slowly and the user asked for moves in
  Outlook to update Linchpin.
- **One LawyerLabs multi-tenant app.** Rejected for self-hosting; see section 2.
- **Admin consent with application permissions to write every staff calendar.** Gives Linchpin access to the whole
  Microsoft tenant. Rejected for least privilege.
- **Runtime plugin.** Cannot change tasks and audit in one transaction. Rejected.
- **Accept title edits or new Outlook events.** Title edits would drift from matter naming. Creating tasks from Outlook
  needs a matter picker. Both deferred.
