# Settings UX contract and DESIGN.md split

Linchpin's Settings will be rebuilt to one standard so that #234 (Settings review), #160 (credential store), #220 (agent members), #221 (runner credentials), #172 (tax registrations), #156 (tenant profiles) and the passkey work (#204, #207, #208) all land in a predictable place and behave the same way. First, `DESIGN.md` is split into a testable **Contract** and a separate **Status doc**. The Contract gains a Settings pattern built from the decisions below. Settings is one filterable list: the workspace groups (Practice, Finance, Team & access, Integrations) under "Workspace: *Firm*", then *My account* under "Just you". The landing page shows that list with descriptions; on desktop every settings page keeps it as a left sub-nav, and on phones a page opens full screen with a link back to the list. There is no Personal/Workspace switcher. Forms use an explicit Save. Restricted roles see only a named read-only list. Period close moves out of Settings. The `input` border token is darkened to meet WCAG 3:1. There is no visual for this grill.

## Terms

- **Scope**: whose data a setting changes: Personal (follows the signed-in user) or Workspace (follows the selected tenant). *Avoid:* context, level, account settings.
- **Hub**: the Settings landing page that lists every destination, grouped. *Avoid:* dashboard, index, home.
- **Contract**: `DESIGN.md`: testable rules with short IDs (for example `SET-4`) that PRs cite. *Avoid:* style guide, guidelines.
- **Status doc**: `docs/design/status.md`: what the app does today, migration counts, legacy aliases and known exceptions. *Avoid:* changelog, roadmap.
- **My account**: the group of the person's own settings, listed last under "Just you": Security, API access, later Profile and Preferences. *Avoid:* profile settings, user settings, Personal tab.

## Why

The user's goal: "I want to ensure that whatever setting we rely on is very UX friendly." The Settings landing page today is a flat grid of nine cards. It has no personal destinations. It omits two existing pages (`/settings/reminders`, `/settings/cost-centers`) and links to Documents, which isn't a setting. Several open issues will each add a settings page in their own place. Separately, an adversarial review of `DESIGN.md` found that it mixes rules with migration state, contradicts the code in four places and leaves gaps. So the design language has to be made trustworthy before Settings is built on it.

## Locked decisions

### 1. Layout: one filterable list, no scope switcher (Q1, revised to M after prototyping)

**Decision:** One list holds every destination. A **Filter settings** box sits at its top left. Workspace groups come first under "Workspace: *Firm name*" (Practice, Finance, Team & access, Integrations), then, after a divider, **My account** under "Just you". The Settings landing page (`/settings`) is this list with a one-line description per row. On desktop every settings page shows the list as a compact left sub-nav with the current page marked (`aria-current`), and the page on the right. On phones a settings page fills the screen with a "Settings" link back to the list. The filter searches labels, descriptions and group names across both scopes; Esc clears it.

| Option | User experience | Technical correctness | Risk | Cost |
|---|---|---|---|---|
| A: scope toggle on top, that scope's groups in the left sub-nav | good | good | good | good |
| AF: A plus a filter box that searches both scopes | good | good | good | good |
| H: one tab row, My account as its own group (the grill's original pick) | good | good | mixed | good |
| S: search first, pages open in a side sheet | mixed | mixed | mixed | good |
| **M: one filterable list, workspace groups then My account, no switcher** | **good** | **good** | **mixed** | **good** |

How it was decided: the grill first chose H. A throwaway prototype on the real `/settings` route (variants H, A, AF, S, M and today's grid, switchable with `?variant=`) showed three things. H is cramped at 1366px with the app sidebar open, because three columns compete. On a 360px phone H's tab row hides Integrations off-screen. And a filter removes A's one weakness, not knowing which scope holds a setting. With the filter in place the scope toggle added a click without adding findability, so the user merged Personal into the same list (M).

Rejected options:
- **H** hides all but one group behind a tab and is cramped on laptops and phones (seen in the prototype).
- **A** and **AF** make people pick a scope before they can see its pages. AF's filter already works across scopes, which made the toggle redundant.
- **S** puts every page in a sheet over the list, which suits quick edits but not long pages like Company profile or Team.
- M's weakest axis is risk: with no switcher, scope is signalled only by the two section labels ("Workspace: *Firm*", "Just you") and the divider, so `SET-1` makes them mandatory.

### 2. One save model for every settings page (Q2, chose C)

**Decision:** Forms use an explicit **Save**. A Save/Cancel bar sticks above the mobile dock, and leaving with unsaved changes prompts first. A toggle may apply immediately only if it's reversible and doesn't affect the books; it then confirms with a toast that has **Undo**. Which toggles qualify is settled by a named list (Routine choice, Q10).

| Option | User experience | Technical correctness | Risk | Cost |
|---|---|---|---|---|
| A: explicit Save everywhere | mixed | good | good | good |
| B: autosave every field, toast | mixed | poor | poor | mixed |
| **C: explicit Save for forms; instant reversible toggles with Undo** | **good** | **good** | **mixed** | **good** |

Rejected options:
- **A** makes simple reversible switches (a plugin on or off, a notification preference) feel heavy.
- **B** makes half-typed tax rates live, fights the API's validation and sends a request on every keystroke.
- C's weakest axis is risk: someone has to judge which toggles count as "doesn't affect the books". Q10 settles that with a named list.

### 3. Split DESIGN.md into a Contract, a Status doc and a test (Q3, chose A)

**Decision:**
- **`DESIGN.md`** is the Contract. It holds testable rules with short IDs, in five sections:
  1. Principles: three to five testable statements that replace the slogan "Sovereignty Through Structure".
  2. Foundations: colour, type, spacing, shape, motion and focus. Values live only in the front matter.
  3. Components: library ownership, plus a rule for choosing a shadcn table or a SVAR grid.
  4. Patterns: page header; forms and saving; index and hub pages; Settings; secrets; destructive actions; empty, loading, error and no-permission states; money, dates and numbers; and navigation, which points to ADR-009.
  5. Acceptance checklist: 320px width, 200% zoom, keyboard only, a restricted role and an empty dataset.
- **`docs/design/status.md`** is the Status doc. It holds:
  - the 14px root and which areas are rescaled;
  - the legacy aliases and the Phase 7 removal list;
  - migration counts;
  - known exceptions, each with an issue link.
- **A test** parses the `DESIGN.md` front matter and checks it against `frontend/src/tailwind.css`.

| Option | User experience | Technical correctness | Risk | Cost |
|---|---|---|---|---|
| **A: two files plus a test** | **good** | **good** | **good** | **good** |
| B: one file with a "Current state" appendix | mixed | mixed | mixed | good |
| C: many files with DESIGN.md as an index | mixed | mixed | mixed | mixed |

Rejected options:
- **B** keeps the blur that the review found, where goals are described as facts.
- **C** scatters rules across files that nobody reads in full, and it breaks the convention that tools and agents read `DESIGN.md`.
- A is best on every axis; its only cost is one more file to keep current.

### 4. API tokens: My account for your own, plus an owner/admin oversight view (Q5, chose C)

**Decision:**
- **My account → API tokens** lists the signed-in user's tokens across all their workspaces, with a Workspace column. Creating a token asks which workspace it's for.
- **Team & access** adds an owner/admin view of every member's tokens for the current workspace, with Revoke.
- General rule: a credential owned by a person goes in My account; a credential owned by the firm goes in a workspace tab. Firm-owned examples are #160 provider keys (Integrations) and #221 runner credentials (Team & access → Agents).

| Option | User experience | Technical correctness | Risk | Cost |
|---|---|---|---|---|
| A: My account only | good | good | mixed | good |
| B: Team & access only, own tokens for the current workspace (as today) | mixed | mixed | mixed | good |
| **C: both: My account for your own, oversight view for owners and admins** | **good** | **good** | **good** | **mixed** |

Rejected options:
- **A** was the recommendation, but owners couldn't see or revoke the tokens a current member holds.
- **B** hides a personal credential inside a workspace tab and gives no view across workspaces, so forgotten tokens stay invisible.
- C's weakest axis is cost: it adds a second, admin-only token surface, with its own API listing and permission checks.

### 5. Period close moves out of Settings (Q8, chose A)

**Decision:** Period close moves from `/settings/company` into the Finance → Accounting area of the sidebar, alongside the Journal. It runs behind an `AlertDialog` with a consequence statement. If there is a lock-date preference, only that stays in Settings. The old location redirects or links to the new one.

| Option | User experience | Technical correctness | Risk | Cost |
|---|---|---|---|---|
| **A: move it to Finance → Accounting with an AlertDialog** | **good** | **good** | **good** | **good** |
| B: its own "Periods" page in the Finance settings tab, in a danger section | mixed | mixed | mixed | good |
| C: leave it on Company profile and add an AlertDialog | poor | poor | poor | good |

Rejected options:
- **B** mixes an irreversible action into a tab of preferences.
- **C** leaves a firm editing its address one section away from closing the books.
- A also keeps Settings free of actions that change the books, which is what makes the explicit-save rule (decision 2) safe. It's best on every axis; the cost is moving one existing screen and adding a redirect.

### 6. Restricted roles: hide by default, read-only only for a named list (Q9, chose D)

**Decision:**
- Owners and admins can change settings. Accountants and viewers cannot: `CanManageSettings` is false for both in `internal/tenant/types.go`.
- For accountants and viewers, everything in Settings is **hidden** unless it's on a read-only list kept in `DESIGN.md`. The list is:
  - Company profile (legal name, address, fiscal year end)
  - Tax registrations (BN, HST program account)
  - Tax codes
  - Cost centres
  - Interest
  - Reminders
  - Team → People (names and roles only)
- Each read-only page shows its values and names who can change them, for example: "Only owners and admins can change this: Priya, Sam."
- Hidden from those roles:
  - other people's My account pages
  - Agents and runner credentials
  - the members' token oversight view
  - the Audit log
  - the whole Integrations tab (SMTP, plugins, AI keys)
- A tab with no visible pages disappears.

| Option | User experience | Technical correctness | Risk | Cost |
|---|---|---|---|---|
| A: every readable page shown read-only; unreadable pages hidden | good | mixed | mixed | good |
| B: hide everything the role can't edit | poor | good | good | good |
| C: show everything, disabled, with lock icons | poor | mixed | mixed | good |
| **D: hide by default; read-only only for a named list** | **good** | **good** | **good** | **good** |

Rejected options:
- **A** relies on each page's read permission being right and shows anything readable, including detail nobody chose to expose.
- **B** (which the user asked about) hides tax codes and the fiscal year end from accountants who use them daily, so they'd have to ask an admin.
- **C** fills the tabs with dead ends and reveals areas such as Agents and the audit log.
- D is best on every axis; its cost is keeping the list current as pages are added.

### 7. Input border contrast: darken only the `input` token (Q11, chose A)

**Decision:** Change the `input` token from `#d1d5db` to **`#7c8591`**. That gives 3.74:1 on white and 3.36:1 on the `muted` grey `#f1f3f5`, both above WCAG 1.4.11's 3:1. `border` stays `#d1d5db` for cards and dividers. The first candidate, `#868e99`, was rejected because it measures 2.98:1 on `muted`.

| Option | User experience | Technical correctness | Risk | Cost |
|---|---|---|---|---|
| **A: darken only `input` to `#7c8591`** | **good** | **good** | **good** | **good** |
| B: darken `border` and `input` together | mixed | good | mixed | good |
| C: keep it and record an exception | poor | poor | mixed | good |

Rejected options:
- **B** makes every surface heavier for no accessibility gain, since cards and dividers don't identify controls.
- **C** keeps a known failure on screens that are almost entirely form fields.
- A is best on every axis; its cost is one visual check across forms after the change.

## Routine choices

- **Mobile layout (Q4, superseded by decision 1):** On a phone the landing page is the same list (filter, workspace groups, then My account), and a settings page opens full screen with a "Settings" link back. The grill had chosen a horizontally scrolling tab row; the prototype showed it hiding tabs at 360px, and M has no tabs.
- **Group names (Q6, chose A):** Practice · Finance · Team & access · Integrations · My account. Practice and Finance match ADR-009's sidebar.
- **Page placement (Q7, chose A):**
  - **My account:** Profile, Security (password, passkeys, sessions), API tokens.
  - **Practice:** Company profile, Tax registrations (#172), Practice type and labels (#156).
  - **Finance:** Tax codes, Interest, Cost centres, Reminders.
  - **Team & access:** Team (People and Agents tabs, #220), members' token oversight (decision 4), Audit log.
  - **Integrations:** Email (sending server and templates; row description "Sending server and email templates"), Plugins, AI and provider keys (#160).
  - Documents leaves Settings.
- **Instant toggles (Q10, chose A):** `DESIGN.md` keeps a named list of toggles allowed to apply immediately. Today that's plugin on/off and personal notification or display preferences. Anything else uses Save until the list is amended in review.

## Settings rules for the Contract

These carry the decisions into `DESIGN.md`. IDs are provisional.

- `SET-1` **Scope is always visible.** The list labels the workspace groups "Workspace: *Firm name*" and the person's own settings "Just you", separated by a divider; neither label may be dropped. Switching workspace while on a settings page reloads that page for the new workspace, or returns to the Settings list if the page isn't available there. A page never shows the previous workspace's data.
- `SET-2` **Navigation** (decision 1). The landing page is the filterable list with descriptions. Desktop settings pages keep the list as a left sub-nav; phone settings pages fill the screen with a link back. All entries are links with `aria-current` on the current page. Each row has a Lucide icon, a name and, on the landing page, a one-line description of what changes there. New settings pages are added to `frontend/src/lib/components/settings/nav.ts`, not linked ad hoc.
- `SET-3` **One job per page.** Use the compact width (32.5rem), labels above fields, and helper text that states the consequence ("Changes the label on every matter screen").
- `SET-4` **Save model** (decision 2, Q10 list).
- `SET-5` **Defaults are visible and recoverable.** Show which values are defaults, and offer "Reset to default" where it's safe.
- `SET-6` **Restricted roles** (decision 6, with its read-only list).
- `SET-7` **Danger sits last and apart.** Revoking, deleting and rotating go in a final section and use an `AlertDialog` with a consequence statement. No action that changes the books lives in Settings (decision 5).
- `SET-8` **Secrets are write-only.** Show the status, the last 4 characters and the last-updated time, with Replace, Rotate and Remove. A value is shown once, at creation, with a copy button.
- `SET-9` **Every page has a link.** Deep links keep the `tenant` parameter. Pages don't add their own "Back to Settings" links; the shell provides navigation.
- `SET-10` **Credential ownership** (decision 4): a person's credentials go in My account; the firm's go in a workspace tab.

## Verified facts

- **Today's Settings landing page** (`frontend/src/routes/settings/+page.svelte`) has nine cards: Company, Email, Plugins, Tax codes, Interest, Audit, Documents, API access, Users. `/settings/cost-centers` and `/settings/reminders` exist but have no card.
- **Personal settings today:** `/settings/api-access` renders `PersonalAPITokens` for the selected tenant. Those tokens belong to one user in one workspace. There's no profile page and no change-password screen.
- **Token revocation:** API token validation (`internal/apitoken/repository.go:107-109`) joins the live `tenant_users` membership and requires an active user and tenant. Removing a member stops their tokens working immediately, and the role is read live, so a demotion applies at once. Removing a member deletes the `tenant_users` row (`internal/tenant/repository_gorm.go`, `deleteTenantMembership`).
- **Roles** (`internal/tenant/types.go`): owner, admin, accountant, viewer. Owner and admin have `CanManageSettings: true`; accountant and viewer have `false`. Accountants have `CanManageClose: true`.
- **Period close** is currently triggered from `/settings/company` (`settings_periodCloseSuccess`).
- **Email settings** cover the SMTP server and email templates (`settings_emailSettingsDesc`).
- **Contrast** (WCAG relative luminance):

  | Colour | On white | On `muted` `#f1f3f5` |
  |---|---|---|
  | `#d1d5db` (current `input` and `border`) | 1.47:1 | 1.32:1 |
  | `#868e99` (rejected candidate) | 3.31:1 | 2.98:1 |
  | `#7c8591` (chosen) | 3.74:1 | 3.36:1 |

- **Other `DESIGN.md` findings to fix while splitting it:**
  - the product is still called "LegalX";
  - the front-matter radius `0.5rem` disagrees with the shadcn scope's `calc(0.625rem * 16/14)`;
  - the 14px root means widths and text render 12.5% small on pages;
  - `WorkflowHero` is used on 4 of 41 pages;
  - the only compliant focus style is the legacy rule at `app.css:238`, which uses `--color-focus`, an alias scheduled for Phase 7 removal;
  - no rule for choosing a shadcn table or a SVAR grid;
  - no rules for money, dates, empty and error states, icons, index pages or charts.

## Risks

- **Weak scope signal in the chosen layout (M).** With no switcher, scope is shown only by the "Workspace: *Firm*" and "Just you" labels and the divider. If any is dropped, people may edit workspace settings thinking they're personal. `SET-1` makes them mandatory, and the acceptance checklist should verify them.
- **Lists going stale.** The read-only list (decision 6) and the instant-toggle list (Q10) depend on reviewers keeping them current. A page added without updating the list is hidden from accountants by default. That's safe, but they may report it as missing.
- **Token oversight view.** The members' token oversight view (decision 4) needs an admin-only API listing that doesn't exist yet. It must never return token values.
- **Moving period close.** The move (decision 5) affects anyone used to the current location. Keep a redirect or link from the old Company profile section for one release.
- **Rebasing the focus rule.** Darkening `input` changes how every form looks. The focus rule at `app.css:238` must be rebased onto `--ring` before the legacy aliases are removed in Phase 7, or the app loses its only compliant focus indicator.

## Deferred

None.

## Open threads

- **Should accountants edit tax codes and cost centres?** They use both daily but have `CanManageSettings: false`. This is a permissions decision, separate from the layout. Reopen if accountants report asking admins for routine changes.
- **Passkey policy (#208).** If firms may require passkeys for privileged roles, the policy switch belongs in Team & access, separate from My account → Security. That's undecided until #208.
- **Settings search.** Not planned. The earlier guidance was to add search when there are more than 20 destinations.
