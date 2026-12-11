# Calendar and Outlook sync — confirmed design

Date: 2026-12-10. This records the thirteen answers explicitly submitted and finished in the browser interview. It is a design decision record, not evidence that sync is implemented. The paid `ee/calendar` module will show task deadlines in main navigation and synchronize date-only markers with each user’s selected Outlook calendar through a firm-owned Microsoft app. Conflicts pause individual links; disconnect preserves remote events. [Final diagram](calendar-outlook-grill-design-visual.html).

## Terms

- **Deadline marker:** One all-day Outlook event representing an eligible assigned task’s due date. Avoid: meeting, appointment.
- **Link:** Recorded association between a Linchpin task and a sync-created Outlook event. Avoid: calendar ownership.
- **Connection:** A user’s OAuth authorization and selected Outlook calendar. Avoid: shared firm mailbox.
- **Conflict:** Competing date changes on both sides since their agreed sync state. Avoid: latest edit is correct.
- **Disconnect:** Stop synchronization and access without deleting existing exported events. Avoid: cleanup.
- **Cleanup:** Separately confirmed deletion of recorded sync-created event IDs while authorization still works. Avoid: delete calendar.

## Why

The user’s established goal is to add a paid Linchpin calendar module with two-way Outlook sync: each user connects their own Outlook, and Outlook date moves update task due dates. The user requested `/grill-with-ui` before the next implementation phase. The interview tested unconfirmed assumptions, especially silent deadline overwrites and destructive disconnect behavior. No separate new business objective was supplied.

## Locked decisions

Ratings below are the qualitative ratings presented during the interview, not benchmarks or verified Microsoft API guarantees. Cost denotes recurring runtime or human attention cost, not build effort.

### Q1: What happens when both sides move the same deadline before sync?

**Decision: Pause that link and ask the user which date to keep; show both dates.**

Example: Linchpin changes a task to Friday while Outlook changes its linked event to Monday. The draft assumes Linchpin wins. For legal deadlines, silently discarding either edit may hide an important change.

| Option | User experience | Correctness | Risk | Recurring cost |
|---|---|---|---|---|
| **A: Pause that link and ask the user which date to keep; show both dates.** | mixed | good | good | mixed |
| B: Linchpin wins automatically; record the discarded Outlook change visibly. | good | good | mixed | good |
| C: Most recent edit wins automatically, with history of both edits. | good | mixed | poor | good |

Trade-off: Do not silently choose between competing legal deadlines. Pause only the conflicted link, not the whole sync. Weakest axes are user experience and recurring attention cost: someone must resolve the conflict. The reward is avoiding an automatic overwrite whose significance software cannot judge.

Rejected options:
- B: An automatic Linchpin overwrite can discard an intentional Outlook deadline change.
- C: Edit recency does not establish which legal deadline is correct.

### Q2: Should disconnecting Outlook delete exported events?

**Decision: Stop sync and keep existing events; offer separately confirmed cleanup while authorization still works.**

The draft assumes disconnect deletes Linchpin-created Outlook events. Disconnect may instead mean stop sharing or recover from a broken connection; deletion is a separate, potentially destructive action.

| Option | User experience | Correctness | Risk | Recurring cost |
|---|---|---|---|---|
| **A: Stop sync and keep existing events; offer separately confirmed cleanup while authorization still works.** | good | good | good | good |
| B: Delete Linchpin-created events as part of disconnect, after explicit warning. | mixed | mixed | mixed | mixed |

Trade-off: Disconnect should stop access, not erase calendar entries unexpectedly. This is best or tied on every axis here. Retained events can become stale, so the confirmation must say they will no longer update. Cleanup remains explicit and may be unavailable after Microsoft authorization is revoked.

Rejected options:
- B: Disconnect is withdrawal of access, not consent to delete calendar data.

### Q3: Must hosted firms also register their own Microsoft app?

**Decision: Yes: firm-owned Microsoft app for both hosted and self-hosted installations.**

One app per self-hosted firm is already settled. Extending that requirement to hosted customers remains an assumption; it changes onboarding and who owns credentials and consent.

| Option | User experience | Correctness | Risk | Recurring cost |
|---|---|---|---|---|
| **A: Yes: firm-owned Microsoft app for both hosted and self-hosted installations.** | poor | good | good | mixed |
| B: Hosted uses a LawyerLabs-managed app; self-hosted keeps firm-owned apps. | good | good | mixed | mixed |
| C: Launch Outlook sync for self-hosted only; defer the hosted model. | mixed | good | good | good |

Trade-off: Keep the firm-owned setup for the first release unless hosted customers need low-friction onboarding now. Weakest axis is user experience: Microsoft app registration and secret rotation need an administrator. It avoids immediately taking on a shared Microsoft app's broader operational and security responsibilities, but repeated setup support still has recurring cost.

Rejected options:
- B: A shared app adds centralized operational and security responsibility for the first release.
- C: The selected firm-owned approach supports hosted firms rather than excluding them.

### Q4: What detail may an Outlook event reveal?

**Decision: Only minimal events for first release; defer descriptive detail.**

Minimal detail is the default, and firms choose the detail level. The unresolved boundary is whether a firm admin may export client or matter names to personal Outlook calendars, potentially visible on shared screens and devices.

| Option | User experience | Correctness | Risk | Recurring cost |
|---|---|---|---|---|
| A: Firm admin chooses minimal or descriptive; each user opts into descriptive on their own connection. | mixed | good | good | good |
| B: Firm admin alone chooses the level for everyone. | good | good | mixed | good |
| **C: Only minimal events for first release; defer descriptive detail.** | mixed | good | good | good |

Trade-off: Minimal-only first release makes the privacy boundary unambiguous and still supports date sync. Weakest axis is user experience: Outlook event titles are less informative. If descriptive events are essential at launch, A provides both firm and individual consent rather than imposing disclosure on every connected calendar.

Rejected options:
- A: Descriptive export and dual consent are deferred beyond the minimal first release.
- B: An administrative setting alone could disclose matter information on personal devices.

### Q5: How much sync delay and date coverage are acceptable?

**Decision: Five-minute poll and stated window; show last-sync status and warn for deadlines outside range.**

Draft assumes a five-minute poll and a window from 30 days back through 18 months ahead. A move outside that window, or a change made while disconnected, needs explicit behavior.

| Option | User experience | Correctness | Risk | Recurring cost |
|---|---|---|---|---|
| **A: Five-minute poll and stated window; show last-sync status and warn for deadlines outside range.** | mixed | good | mixed | mixed |
| B: Sync all future due dates; five-minute poll, with last-sync and failure status. | good | mixed | mixed | mixed |
| C: Require near-real-time sync via Microsoft notifications, with polling fallback. | good | mixed | mixed | poor |

Trade-off: A bounded poll fits private self-hosted installs and makes coverage explicit. Weakest axis is risk: users may assume dates outside the window or stale connections are current, so the UI must make lag and excluded dates conspicuous. Five-minute cadence incurs routine Microsoft API calls, but avoids operating public notification endpoints.

Rejected options:
- B: Unbounded future coverage is outside the selected first-release window; its API cost remains unmeasured.
- C: Near-real-time notifications add public endpoint operation inconsistent with the chosen private-install polling approach.

### Q7: When may an Outlook date move change a Linchpin task?

**Decision: Only incomplete tasks: enforce current write permission; pause link and alert on completion or permission loss.**

Current host write path enforces matter visibility and refuses viewer edits. A five-minute poll can encounter a date move after the user loses permission, the task completes, or the link is already conflicted. Decide whether changes to completed tasks are ever imported.

| Option | User experience | Correctness | Risk | Recurring cost |
|---|---|---|---|---|
| **A: Only incomplete tasks: enforce current write permission; pause link and alert on completion or permission loss.** | mixed | good | good | good |
| B: Any linked task if the Outlook user retains write permission, including completed tasks. | good | mixed | mixed | good |
| C: Always import date moves for linked events, regardless of current task permissions. | good | poor | poor | good |

Trade-off: A completed task or lost access should not be silently rewritten from a personal calendar. Weakest axis is user experience: some edits stop syncing and need a visible alert. Current permissions remain authoritative at import time; a conflict pauses only that link.

Rejected options:
- B: Completion is a boundary against remote changes to finished work.
- C: Connection ownership cannot override current task authorization.

### Q10: Who resolves conflicting dates?

**Decision: Only the connected Outlook user resolves, if they still have task write permission.**

Conflict pauses one link and preserves both proposed dates. Should only the connected user resolve it, or can authorized colleagues do so in Linchpin? Resolving a deadline can affect other assignees.

| Option | User experience | Correctness | Risk | Recurring cost |
|---|---|---|---|---|
| **A: Only the connected Outlook user resolves, if they still have task write permission.** | mixed | good | good | good |
| B: Any current Linchpin task editor can resolve, with audit trail and notice to connected user. | good | good | mixed | mixed |
| C: Firm owner/admin resolves every conflict. | poor | good | mixed | mixed |

Trade-off: The connected user owns the Outlook link and can inspect both sides; current task write permission prevents stale authority. Weakest axis is user experience: absence or changed roles can leave a link paused, requiring disconnect or reassignment. If team triage is essential, B needs clear notice and audit.

Rejected options:
- B: The chosen first release reserves resolution to the connected user rather than introducing team resolution and notifications.
- C: Administrative escalation for every conflict would create an avoidable bottleneck.

### Q13: Are these date-only deadline markers, not appointments?

**Decision: Yes: all-day deadline markers only; no appointment import or scheduling in v1.**

The host interface carries YYYY-MM-DD task due dates, not start times or meeting durations. Proposed launch: one all-day event per eligible assigned task, generic title 'Linchpin deadline', no client name, task description, attendees, or meeting details. Linchpin Calendar shows task deadlines; importing unrelated Outlook appointments is out of scope. Converting a linked event to timed or multi-day would pause that link for correction rather than guess a deadline.

| Option | User experience | Correctness | Risk | Recurring cost |
|---|---|---|---|---|
| **A: Yes: all-day deadline markers only; no appointment import or scheduling in v1.** | mixed | good | good | good |
| B: No: launch must also support timed appointments or Outlook appointment import; revisit scope before PR 2. | good | mixed | mixed | mixed |

Trade-off: Date-only markers fit the existing task contract without inventing appointment semantics. Weakest axis is user experience: this is not a complete Outlook replacement, and generic titles require opening Linchpin for context. Keeping date-only values avoids an accidental timezone conversion shifting a legal deadline.

Rejected options:
- B: Appointments require time, duration and scheduling semantics absent from the date-only task scope.

## Routine choices

- **Q6 — Who owns Microsoft app-secret expiry?** No manual expiry field; detect authorization failures and prompt admin to rotate credentials. An optional manual date is unreliable as a source of truth and not required to detect a broken connection. B is best or tied on every axis: surface failed token refresh and tell the admin how to repair it. It does not predict impending expiry, which is acceptable for an initial release if the failure is visible promptly.
- **Q8 — Where should synced events go?** User selects an existing Outlook calendar when connecting. The user selected B rather than the recommended dedicated calendar: destination choice takes precedence over automatic isolation. No default-calendar fallback is authorized.
- **Q9 — What can explicit cleanup remove?** Delete only events whose IDs Linchpin recorded as created by its sync; confirm count first. Recorded IDs limit deletion to objects the app created, even if the selected calendar contains unrelated events. Best on every axis or tied here: more precise cleanup without a recurring service cost. If authorization was revoked, explain that remote cleanup is no longer possible.
- **Q11 — What happens to deadlines outside sync coverage?** Keep task and link, pause updates outside window, show explicit unsynced status; resume on re-entry. Avoid deleting or silently freezing a deadline in Outlook. Weakest axis is user experience: an unsynced warning needs to be visible and understood. The link stays recoverable and the task remains authoritative without extra remote writes.
- **Q12 — What if chosen Outlook calendar is changed or deleted?** Pause sync; show connection error; require user to select a new calendar and confirm re-export. Do not change the destination of possibly sensitive work events without consent. Weakest axis is user experience: reconnect and re-export take effort. A clear error makes the pause visible and prevents an unexpected disclosure to the default calendar.

## Verified facts

- Codebase-memory architecture returned a Go API, Svelte/TypeScript frontend, enterprise modules, task repository and module API boundaries.
- All thirteen interview questions were answered; Q8 selected B, Q4 selected C, Q6 selected B, and all remaining questions selected A.
- Historical handoff reports PR #134 for ADR-015 and the calendar plan, and PR #135 for the DeadlineTasks host contract. PR status and their current contents were not re-verified during this interview. The handoff reports focused tests and reviews, not a full local integration-suite run.

## Risks

- Polling every five minutes is a cadence, not a freshness guarantee. Outages, throttling, revoked consent and expired app secrets can extend lag. Show last successful sync, failure and paused-link states.
- No manual expiry field means no predictive expiry reminder in v1. Distinguish app-secret problems for the firm admin from user consent or authorization failures; not every authorization failure is repaired by rotating an app secret.
- Window membership is not deletion evidence. Fetching only in-window events cannot distinguish deletion from movement outside the window. The sync implementation must verify linked-event state without guessing or silently treating absence as deletion.
- Out-of-window links retain their state and resume on re-entry, but must reconcile competing changes rather than blindly replaying an old date. No out-of-window task write is authorized by the pause policy.
- Completed tasks and permission loss pause links. Existing minimal Outlook events may remain; warnings must not reveal matter data to a user who has lost access.
- Selected calendars may contain unrelated events. Cleanup is limited to recorded sync-created IDs, never the whole calendar. Track successful and failed cleanup separately; revoked authorization may make remote cleanup impossible.
- Date-only values must stay date-only through all-day Microsoft event encoding. Verify timezone and exclusive-end-date semantics with Microsoft documentation and tests before implementation. Timed or multi-day edits pause the affected link rather than guessing a due date.
- Disconnected events become stale. Explain that clearly before disconnect. Reconnection and re-export must avoid duplicate events; event identity and retry behavior still require implementation design.
- User-only conflict resolution may leave links paused during absence or permission loss. This is an accepted trade-off, not permission for an admin override.
- Paid entitlement remains a required gate. Expiry/read-only lifecycle behavior must follow the existing module contract and be tested before shipping.
- These answers change draft assumptions: minimal-only v1 replaces configurable detail at launch; conflicts require resolution instead of Linchpin always winning; disconnect retains events; manual secret expiry is removed. Existing ADR and plan need reconciliation before further implementation.

## Deferred

- Descriptive event titles, client or matter details: reopen only when minimal markers prove insufficient and a consent/privacy policy is specified.
- Timed appointments, meeting scheduling, attendees, and importing unrelated Outlook events: a separate product scope and data model.
- Shared LawyerLabs-managed Microsoft app for hosted users: revisit if firm-admin onboarding is unacceptable and centralized security/operations ownership is approved.
- Near-real-time webhooks and wider date coverage: revisit with measured latency or coverage requirements, supported hosting topology and API limits.
- Team/admin conflict resolution and predictive credential-expiry reminders: revisit on demonstrated operational need.

## Open threads

No user discussion threads remain unresolved. Product decisions are settled for this interview. Microsoft API feasibility, concrete concurrency/retry design, current PR state, ADR reconciliation and runtime validation remain implementation work—not verified by this document. Historical decisions retained: Outlook title changes are ignored; deleting an Outlook event unlinks it without deleting the task; self-hosted firms register one Microsoft app per firm.
