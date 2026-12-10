# ADR-009: Practice-first navigation, with the matter as the hub

**Status:** Accepted, amended 2026-12-10 (see [Amendment: Calendar rail item](#amendment-2026-12-10-calendar-rail-item))
**Date:** 2026-12-02
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-005](adr-005-module-contract.md)
**Tracking:** #127, #128, #129, #130

## Context

ADR-004 makes Linchpin practice-first and says navigation renders from the tenant profile and enabled capabilities. The navigation on main still comes from the accounting product: Dashboard, then Financial, Sales, Payments, Reports and More (`frontend/src/lib/components/shell/nav.ts`). Documents sit under More, and clients are "Contacts" under Sales.

The people using Linchpin are lawyers and consultants in firms of 1 to 20. In rough order of frequency they:

1. check what is due and what is waiting on them;
2. find a matter or client;
3. record what they just did: a task, a note, a document, and later their time;
4. bill, less often, and often through someone else.

Accounting matters to the owner or bookkeeper and to few others. On a phone, people triage, look things up and capture work. They do not keep the books.

Three pending pieces of work need a place in the navigation:

- **#127** stores tasks on workflow boards. A board represents a type of work and holds tasks from many matters. Each task belongs to one board, one column and one matter.
- **#128** lists matters firm-wide and shows a workflow stage for each one, separate from open or closed.
- **#129** draws the board across matters and within one matter. Moving a task must not change the matter stage.

These conflict. If a firm models a matter as one card on a board, the card's column is where the matter stands, but #128 shows a separate stage field that nothing updates when the card moves. Within a week the two disagree.

A shared set of matter-stage columns also does not fit: a firm doing incorporations and leases needs different stages for each. The prototype in #198 (`matter-workspace-board.html`) groups Matters and Task board under a "Matter workspace" folder; this decision replaces that grouping.

## Decision

### 1. The matter is the hub

Everything about a matter is reachable from the matter page, `/matters/<id>`:

- **Header:** reference, client, responsible person, open or closed, next key date, and workflow stage.
- **Tabs:** Overview, Tasks, Documents, Billing, Notes, and Time once time entries exist.
  - **Tasks** is the #129 board scoped to the matter (`/boards?matter=<id>`), with a list or board switch.
  - **Billing** shows the matter's invoices, fee estimate, unbilled work and payments.

People reach work through the matter, not by opening a cross-matter view and filtering.

### 2. Matter stage is derived, not stored

There is no separate matter-stage board and no stored stage field.

A matter's stage is the board and column of its **whole-matter task**: the one task, per matter and workflow, that a firm uses to represent the whole matter rather than one step. The matter page header and the #128 Stage column both show this, for example "Incorporation › Drafting". A matter without a whole-matter task shows no stage; missing values are shown explicitly, as #128 requires.

This keeps one source of truth, gives each type of work its own stages, and stays consistent with #129: moving a step does not change the stage, and moving the whole-matter task is the stage change. Open or closed remains a separate lifecycle field.

#127 must provide a way to mark a task as the whole-matter task and to find it per matter. At most one is allowed per matter per board.

### 3. Desktop rail

```text
Firm switcher
Search                    Ctrl K (matters, clients, invoices, documents)
+ New ▾                   Matter · Task · Contact · Invoice · (Time, later)
──────────
Today                     /dashboard
Matters*                  /matters   (*tenant label: Matters, Engagements, Projects…)
Workflows                 /boards
Clients                   /contacts
Documents                 /documents
── Finance ──
Billing ▸                 Invoices · Fee estimates · Recurring · Payments
Accounting ▸              Journal · Accounts · Banking · Cash payments · Fixed assets
Reports ▸                 Financial reports · HST workpapers · Cash flow · Balance confirmations
──────────
Settings                  pinned to the bottom, with profile, plugins, migration and sign-out
```

- Practice items are flat, one-click links. Finance items are collapsible groups below them.
- **Today replaces both Dashboard and a separate My tasks item.** For a fee earner, the home page is their deadlines. It has three panels:
  - **Due & overdue:** my tasks by due date.
  - **Waiting on me:** reviews and approvals.
  - **Recent matters:** the ones I opened last.

  Firm-wide money figures (receivables, cash) appear in a panel only for roles that can see finance. The full personal task list is one click from Today, not a rail item.
- **Clients** is the label for `/contacts`. The page still holds suppliers and other contacts behind a filter.
- **Workflows**, not Boards: the label names the work, not the widget. The route stays `/boards`.
- **Fee estimates** is the label for quotes, as ADR-004 says.
- Plugin pages keep their own group, between Finance and Settings.

### 4. Mobile

```text
┌─────────────────────────────┐
│ Today              🔍   👤  │
│  Due & overdue              │
│  Waiting on me              │
│  Recent matters             │
├─────────────────────────────┤
│ Today  Matters  ⊕  Search  Menu │
└─────────────────────────────┘
```

- A bottom bar holds the five most-used actions within thumb reach: **Today, Matters, ⊕, Search, Menu**.
- **⊕ is quick add:** task, note, photo or document, and time once it exists. Each is attached to a matter, with the most recent matter suggested first. Capturing work right after a call or a hearing is the main reason to use Linchpin on a phone.
- **Menu** opens the full rail as a sheet: Workflows, Clients, Documents, Finance, Settings.
- **Workflows on a phone is a list, not a kanban board.** A column picker sits at the top and the chosen column's cards are listed below. Moving a card is a "Move to" action, not a drag. This meets #129's 320px requirement without horizontal scrolling.
- **The matter page** becomes its header plus the tabs as a segmented control. Tasks shows as a list by default.

The bottom bar replaces the hamburger menu as the main way around on a phone. The existing sheet is reused for Menu.

### 5. Visibility

- An item appears only when its feature exists and is enabled for the tenant. Matters and Workflows appear when #127 and #128 ship; no placeholder or "coming soon" links.
- Roles show or hide sections, but never reorder them. A role without finance access does not see the Finance section or Today's finance panel. Order stays the same for everyone, so instructions, screenshots and habits carry across roles.
- Counts and badges, such as tasks due, follow #127's non-disclosure rule: they never count records the viewer cannot see.

## Consequences

- `nav.ts` regroups from Financial, Sales, Payments, Reports and More into the practice links, Finance (Billing, Accounting, Reports) and Settings. The regroup can land before #127, because Today, Clients and Documents exist now. Matters and Workflows are added with #128 and #129.
- `/dashboard` becomes the Today page. Its current finance widgets move to the finance panel or to Reports. The task panels need #127's deadline and review queries.
- #127 gains the whole-matter task (section 2). #128 shows the derived stage instead of storing one.
- #129 builds the mobile list view as well as the desktop board.
- The "Matter workspace" grouping in the #198 prototype is superseded. Prototypes made before this decision are reference only.
- Calendar and Gantt views (UI Phase 6) are views inside Today and Workflows, not rail items. Calendar is superseded by the 2026-12-10 amendment.
- E2E and visual tests that open groups by their current names need updating when the navigation changes.

## Alternatives considered

- **A matter-stage board with one column set for all matters.** Rejected: one set of stages does not fit different kinds of work, and it would be a second board engine beside #127's.
- **A stored stage field on the matter, edited by hand.** Rejected: it drifts from the board as soon as people move cards.
- **Dashboard and My tasks as separate rail items.** Rejected: two triage screens for the same data.
- **Reordering the navigation per role,** for example finance first for a bookkeeper. Rejected: different layouts per role break shared instructions and habits. Hiding sections gives most of the benefit.
- **The hamburger sheet as the only mobile navigation.** Rejected: the most frequent actions should be one tap away.

## Amendment 2026-12-10: Calendar rail item

[ADR-015](adr-015-calendar-module.md) adds a paid calendar module with two-way Outlook sync. When it is enabled for the
firm, **Calendar** (`/calendar`) is a practice rail item after Workflows. It is the home of personal deadlines, and
`/boards/deadlines` remains its list view. Without the module the rail is unchanged. Gantt stays a view inside
Workflows. The visibility rules in section 5 apply: the item appears only when the module is enabled, never as a
placeholder.
