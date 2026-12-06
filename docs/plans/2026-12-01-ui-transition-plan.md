# UI Transition Plan: Legacy CSS to shadcn-svelte and SVAR

**Goal:** Move the LegalX SvelteKit frontend from hand-written CSS to the shadcn-svelte look, and adopt the MIT SVAR Svelte widgets. Accounting integrity, accessibility and test coverage must stay at least as strong as they are today.

**Status:** Phases 0–3 are complete. Phases 4 and 5 are implemented on the local integration branch.
**Branch:** `feat/ui-shadcn-svar`.
**Related:** `docs/plans/2026-12-01-ui-shadcn-svar.md` (accepted decisions, SVAR package table), `DESIGN.md` (token values).

This document is the full step-by-step plan. It builds on the accepted plan and adds what Phase 1 taught us.

---

## 1. Starting point

- Svelte 5.57, SvelteKit 2.70, Vite 7, `adapter-node`.
- Styling:
  - `frontend/src/app.css` (~1,000 lines of global CSS);
  - component `<style>` blocks;
  - a static Tailwind 4.1.18 output file, `lib/utilities.css`, used by 4 pages (deleted in Phase 1).
- 36 routes and 71 `.svelte` files.
- Approximate legacy class uses in markup:

  | Class | Uses |
  |---|---|
  | `btn` | 319 |
  | `input` | 285 |
  | `form-group` | 239 |
  | `card` | 74 |
  | `table` | 52 |
  | `modal` | 45 |
  | `badge` | 22 |

- Tests:
  - 48 unit test files (792 tests);
  - a smoke E2E suite;
  - 12 visual baseline images in `e2e/demo/visual-accessibility.spec.ts-snapshots`;
  - about 10 test files select elements by CSS class.

## 2. End state

- **Basic controls:** shadcn-svelte owns every one: button, input, select, dialog, alert dialog, menu, tabs, badge, card, table, toast and sidebar.
- **Composite widgets:** SVAR is used only for these: grid, filter, export, Excel import, uploader, file manager, kanban, editor, comments, task list, calendar and Gantt. SVAR Core, Menu and Toolbar are dependencies only, never used directly on screens.
- **Theme:**
  - one token set: the shared `@lawtrepreneur/ui` tokens, vendored into the app, plus LegalX overrides;
  - navy `#1a3a5c` is `primary`;
  - SVAR's `--wx-*` variables are mapped onto the same tokens.
- **CSS:**
  - Tailwind v4 with preflight on;
  - root font size 16px;
  - `app.css` reduced to fonts, print styles and anything that has no component equivalent.
- **Unchanged:**
  - all ledger writes go through the existing API validation;
  - money stays `decimal.js`;
  - WCAG AA stays a release gate.
- **Out of scope:**
  - dark mode;
  - SVAR's Go backends (no licence);
  - `website-starters` and `forms-ui` (React only).

## 3. Rules for every phase

1. **Gates before merge:**
   - `bun run check`;
   - `bun run test`;
   - `bun run test:e2e:smoke`;
   - the visual baselines, against baselines generated in the reference environment (see §6).
2. **Old and new styles coexist.** Stopping after any phase, or after any domain in Phase 4, leaves a working app.
3. **One domain per PR in Phase 4.** Each PR:
   - deletes the legacy CSS it no longer needs;
   - updates class-based test selectors;
   - refreshes that domain's baselines.
4. **Pin exact versions** of Tailwind, shadcn-svelte components and SVAR. Re-read each SVAR `license.txt` on upgrade.
5. **No SVAR widget writes ledger data directly.** The grid is read-only for ledger rows, and import wizards only parse and map. The server validates.
6. **Accessibility:** a widget that fails keyboard use, accessible names or AA contrast is dropped or wrapped, not shipped.

## 4. CSS architecture during the transition

Phase 1 showed how the cascade has to work. Keep this until Phase 7:

```
src/tailwind.css  (imported by routes/+layout.svelte)
  @layer theme, base, components;            layered: theme vars, scoped reset
  tailwindcss/theme.css      layer(theme)
  tw-animate-css
  shadcn-svelte/tailwind.css                  state variants (data-open, data-active, ...)
  lib/styles/tokens.css                       vendored shared tokens
  app.css                                     UNLAYERED legacy globals
  tailwindcss/utilities.css  source(none)     UNLAYERED, loaded last
  @source <allow-list>                        only Tailwind-native files are scanned
  :root { LegalX overrides }
```

- **Why legacy CSS and utilities stay unlayered.** Rules in a cascade layer lose to unlayered rules, including every Svelte component `<style>` block. Putting either in a layer shifted existing pages. Unlayered utilities loaded last reproduce the cascade of the old static `utilities.css` exactly.
- **Why there is a `@source` allow-list.** Scanning all files would turn legacy class names (`hidden`, `grid`, `border`, `container`) into Tailwind utilities. Add a file or folder to the list when its domain migrates. Utilities generated from an allow-listed file apply on every page, so a legacy class name used there must be excluded: `container` is, with `@source not inline('container')`, because the utility overrode the legacy mobile padding app-wide.
- **State variants.** The shadcn-svelte templates style state with `data-open:`, `data-active:`, `data-horizontal:` and similar. bits-ui sets `data-state` / `data-orientation`, so `shadcn-svelte/tailwind.css` (pinned dev dependency) maps them. Without it, tabs, separators, dialog animations and checked states are unstyled.
- **Legacy variable rename.** Legacy `--text-*` and `--radius-*` variables are now `--legacy-text-*` and `--legacy-radius-*` (57 files). This avoids clashing with Tailwind theme names. Delete each one when its last use goes.
- **Colour aliases.** Legacy colour variables with the same value now point at tokens (`--color-primary: var(--primary)` and so on). Change values only in the token block.
- **Font-size shortcut.** The 14px root makes Tailwind's rem-based sizes 12.5% too small. Shadcn components (`[data-slot]`) and `.ui-root` rescale spacing and text to 16px equivalents. This shortcut is removed in Phase 7.
- **Scoped reset.** Preflight stays off. A zero-specificity reset in `@layer base` covers shadcn components only.
- **Focus.** Every shadcn component gets a solid 2px `--ring` outline with 2px offset, which passes AA. It replaces shadcn's translucent ring.

## 5. Phases

### Phase 0: Design contract (done, `06a834a0`)

`DESIGN.md` now uses shadcn colour names with the LegalX values and includes a legacy-to-token table.

`DESIGN.md` was aligned with shadcn's component defaults in Phase 1.

### Phase 1: Foundation (done)

**Built:**
- Tailwind 4.3.5 with the Vite plugin; `shadcn-svelte` 1.8.2 as a pinned dev dependency for its variant stylesheet.
- `components.json`; `cn()` at `$lib/utils/cn.ts`.
- 13 shadcn components, with added status badge variants.
- Sonner fixed to the light theme.
- Vendored tokens.
- The CSS structure in §4.
- `utilities.css` deleted.
- Dev-only `/dev/ui` sample page (buttons, badges, tabs, table, form with validation, dialog, toast).
- `DESIGN.md` aligned with the shadcn component defaults: 32px controls, `rounded-lg` controls, `rounded-xl` cards with a ring outline, pill badges. Focus stays the solid outline.

**Accepted differences from `HEAD`:**
- **Banking, banking/import, reports and settings/cost-centers.** At `HEAD`, the static `utilities.css` set Tailwind's `--text-sm` (0.875rem) and `--text-xl` (1.25rem) on `:root`, replacing the legacy values (0.8125rem, 1.375rem) for the whole page on those four routes. The legacy rename ends that, so legacy elements there now use their intended sizes. Confirmed by reading the root variables on `HEAD`: those four routes report the Tailwind values; `/accounts` reports the legacy ones.

**Fixed during verification:**
- Tailwind's `container` utility (generated from `reports/+page.svelte`) overrode the legacy mobile `.container` padding on every page (10px → 13px). It is no longer generated.
- Tabs, separators and other state styling were unstyled because the state variants were missing (see §4).

**Gates (2026-12-01):**
- `bun run check`: 0 errors, 0 warnings.
- `bun run test`: 48 files, 792 tests.
- `bun run test:e2e:smoke`: 9 passed.
- Committed visual baselines: all 12 pass, except two tests that fail intermittently on unmodified `HEAD` too (see §6).

### Phase 2: SVAR theming spike (done)

- **Install** the twelve MIT SVAR packages at the pinned versions from the accepted plan.
- **Theme:** add `lib/styles/svar-theme.css`, which maps `--wx-*` variables to the tokens: colours, radius, font, focus, row height and border.
- **Sample page:** add a dev-only `/dev/svar` route showing every widget with mock data, next to shadcn controls.
- **Record per widget:**
  - keyboard operation;
  - accessible names and roles;
  - AA contrast;
  - locale: English only (decided 2026-12-01), with the app's `YYYY-MM-DD` dates;
  - lazy-loaded bundle cost;
  - whether it works with the 14px root.

**Dependency consolidation (#122).** The isolated Bun install shares one physical copy of each pinned version. The widget stack now has one copy each of lib-svelte, lib-state, lib-dom and lib-data-provider (previously 7, 22, 11 and 4). Eight physical svelte-core copies became four, one per release from 2.6.0 through 2.6.3. Forcing 2.6.3 breaks the Filemanager build because it imports the removed Material theme. Forcing 2.6.1 builds but discards upstream keyboard, calendar and tooltip fixes used by newer widgets. Revisit the remaining split when the widgets support a common release.

Across all client JavaScript files, the #117 production build measured 3,772,685 bytes raw and 1,190,090 bytes individually gzipped. The final build measured 3,694,595 and 1,162,173 bytes respectively. These totals include lazy routes. The container uses the same frozen lockfile, patches and linker as the local build.

**Local verification (2026-12-02).** The final tree passed lint, Svelte diagnostics, 802 unit tests, a production build and a container startup check. Against the production build, 19 authenticated checks covered the search, document queues, keyboard controls and populated mobile grids. The nine smoke checks and all 17 visual-suite checks passed with the existing baselines. Separate freshly seeded runs passed for contacts, accounts, invoices, journal, payments, banking and the login/logout health check. The dependency candidate also passed 22 browser checks covering widget samples and domain integrations. Manual screen-reader testing remains open.

**Done when:** each widget is marked "adopt", "wrap" (with the wrapper's job) or "drop" (with the reason), and `/dev/svar` looks consistent with `/dev/ui`.

**Result (2026-12-02):**

- **Wrapper:** `$lib/components/svar/SvarRoot.svelte` wraps every widget: Willow with `fonts={false}`, SVAR's English labels, and the app's date format (`%Y-%m-%d`, 24-hour time).
- **Theme:** `$lib/styles/svar-theme.css` maps every `--wx-*` colour that a pinned widget sets to a token. `svar-icons.css` draws SVAR's `wxi-*` icons with Lucide. `src/tests/lib/design-tokens.test.ts` fails if a SVAR upgrade adds a colour variable that is not mapped, or if either file gains a raw colour or length.
- **Popups:** SVAR mounts popups, menus and dropdowns at `<body>` inside a new `.wx-willow-theme` wrapper, outside `SvarRoot`. The theme, the icons and the 14px-root rescale therefore also match `body > .wx-willow-theme`. Without that, popups fell back to Open Sans and SVAR's greys (2.6:1 text).
- **No third-party requests:** `/dev/svar` loads nothing from outside the app, and the console shows no errors. Two SVAR defaults would load from a CDN, so do not use them:
  - the File Manager's default icon set (use `icons="simple"`);
  - the Editor's code and rich-text field types (CodeMirror and TinyMCE).
- **14px root:** every widget renders at shadcn size inside the rescale. No layout problems.
- **Global CSS cost:** the theme and icons add about 43 kB (about 5 kB gzipped) to the stylesheet that every page loads.
- **Per-widget cost:** lazy chunk size, gzipped, measured with `vite build`. Each figure includes that widget's own copy of `svelte-core`; issue #122 consolidates identical versions and documents the remaining version split.

How the checks were run:

- **Keyboard:** a scripted walk with Tab from the widget's first control.
- **Names:** every focusable element must have an accessible name.
- **Contrast:** computed text colour against the effective background, AA thresholds.

| Widget | Phase | gzip | Keyboard and names | Contrast | Verdict |
|---|---|---|---|---|---|
| Grid | 5 | 50 kB | `grid` / `row` / `columnheader` / `gridcell` roles. One Tab stop, then arrow keys. All cells named | Pass | **Adopt.** Read-only for ledger rows; cell templates use `formatCurrency` / `formatDate` |
| Filter | 5 | 31 kB | The rule menu (`wxi-dots-v`, `role=button`) has no name and Tab skips it | Pass | **Wrap:** label the rule menu and make it reachable with Tab |
| Export Popup | 5 | 21 kB | Esc closes it. Focus stays on the trigger when it opens; no `dialog` role | Pass (after the popup fix). Disabled labels are dimmed, not hidden | **Wrap:** open from a shadcn `Button`, move focus into the popup and back to the trigger on close, name it |
| Excel Import | 5 | 34 kB | Same popup pattern as Export | Pass | **Wrap:** same focus handling as Export; parsing and column mapping only, the API validates and saves |
| Uploader | 5 | 4 kB | Tab cannot reach the drop zone; the file input has no name | Pass | **Wrap:** a labelled shadcn `Button` opens the file picker; drag and drop is an extra |
| File Manager | 5 | 77 kB | Five icon-only toolbar buttons have no name. Seven icon controls (tree arrows, item menus) cannot be focused | Pass | **Wrap:** API adapter, names for icon buttons, keyboard access to item menus. If that needs patching SVAR internals, build `/documents` on Grid + Uploader instead (decide in #120) |
| Kanban | 6 | 41 kB | `region` per column; cards are buttons | Priority badges pass | Adopt in Phase 6 |
| Editor | 6 | 24 kB | Labelled fields, logical Tab order | Pass | Adopt in Phase 6 (no CodeMirror or TinyMCE fields) |
| Comments | 6 | 16 kB | Textarea and button named | Pass | Wrap in Phase 6: its own date format (`Dec 01 2026`) ignores `SvarRoot` |
| Task List | 6 | 9 kB | Checkboxes have no names | Pass | Wrap in Phase 6: name each checkbox after its task |
| Calendar | 6 | 54 kB | Previous, next and add buttons are icon-only without names | Pass | Wrap in Phase 6: 12-hour times and a Sunday week start ignore `SvarRoot`'s formats |
| Gantt | 6 | 124 kB | The add (`+`) cells have no names | Summary bar label 3.7:1 | Wrap in Phase 6: date column shows `01-12-2026`; fix the summary label colour |

None is dropped. Each "wrap" job above belongs to the issue that adopts the widget (#116 to #121, Phase 6 plan).

### Phase 3: App shell (done)

- **Sidebar:** replace the layout navigation with the shadcn `Sidebar`. Keep:
  - the collapsed state;
  - mobile menu behaviour;
  - plugin navigation items;
  - the tenant query parameter on every link.
- **Rebuild on shadcn primitives:** `TenantSelector`, `LanguageSelector`, `WorkflowHero` and the chat bubble trigger.
- **Toasts:** switch to Sonner and remove the old toast code.
- **Tests:** update layout E2E selectors and refresh the shell parts of all baselines.

**Done when:** every route renders inside the new shell; keyboard navigation and the skip link work; the sidebar reflows correctly at 320px width.

**Result (2026-12-02):**

- **Navigation:** `lib/components/shell/nav.ts` defines the navigation once, and `AppSidebar` renders it in two forms:
  - Desktop: a shadcn `Sidebar` that collapses to icons (Ctrl+B, state kept in the existing `sidebar-collapsed` localStorage key), with dropdown flyouts while collapsed.
  - 1024px and below (the legacy breakpoint): the same content in a drawer.
- **Unchanged behaviour:**
  - the tenant query parameter on every link;
  - plugin navigation items;
  - logout under "More";
  - after each navigation, only the group holding the current page is open.
- **Landmarks:** one navigation landmark is visible at a time:
  - desktop: the sidebar's `nav "Primary navigation"`;
  - mobile: the top bar `nav`, with the drawer as a dialog.
- **Changed on purpose:** the mobile drawer now has the desktop groups. "Reports" is a group (it was a link) and "More" replaces "Admin". `e2e/demo/mobile-navigation.spec.ts` was updated to match.
- **Rebuilt on shadcn:**
  - `TenantSelector` (DropdownMenu);
  - `LanguageSelector` (Select);
  - `WorkflowHero` (Card, Badge, Button);
  - the assistant button (`shell/ChatFab.svelte`).
- **Toasts:** Sonner's `Toaster` is mounted in the layout. There was no old toast code to remove. Screens still show inline success messages; they switch to toasts as each domain migrates in Phase 4.
- **Copied shadcn files changed:**
  - mobile breakpoint 1025px (`hooks/is-mobile.svelte.ts`);
  - no sidebar cookie (`sidebar-provider.svelte`);
  - widths in rem at the 14px root (`sidebar/constants.ts`).
- **Rescale:** `sidebar-wrapper` and `sidebar-inset` are excluded from the 16px rescale (`tailwind.css`), because they contain every legacy page.
- **Not caused by this phase:** `e2e/demo/env-health-auth.spec.ts` fails at its wrong-password alert step with the old layout too. The same step works when done by hand.
- **Gates:**
  - check: 0 / 0;
  - unit: 796 tests;
  - smoke: 9;
  - visual: 12, baselines regenerated on the development machine;
  - AA contrast: passes on all three viewports;
  - 320px: no horizontal overflow.

### Phase 4: Basic controls, one domain per PR

**Workspace search (#125, 2026-12-02).** The authenticated shell searches page labels from the sidebar navigation, including the active tenant’s enabled plugin destinations. The sidebar and mobile header open the same dialog. Ctrl/Cmd K opens it, arrows select a result, Enter navigates and Escape restores focus. Verified against an isolated demo at 320px and 200% Chrome zoom, including a tenant switch and Estonian labels.

Order (lowest risk first, then highest traffic):

1. contacts — #110 migrated the contact list and forms.
2. invoices, quotes, orders — #111 migrated the sales screens and their shared document, alert and status controls.
3. payments, banking — #112 migrated payment entry, allocations, reversals, cash payments, bank accounts, reconciliation and statement import. Authenticated browser checks covered import preview, saving, duplicate detection and matching.
4. journal, accounts — #113 migrated both routes, including CSV imports and journal posting and voiding.
5. reports — #114 migrated the financial statements, cash-flow report, balance confirmations and HST workpapers.
6. settings, admin, migration, documents, inventory, recurring, assets — #115 migrated settings, plugin administration, inventory, recurring invoices, assets, the dashboard and its panels. The migration workbench also uses shadcn controls. The existing import still requires explicit confirmation after preview. Excel column mapping is tracked in #119 and the document browser in #121.

The public landing page, sign-in and registration form, and error screen use the shared controls. Landing-page illustration and marketing layout styles remain scoped to that route. Browser coverage exercises the waitlist signup and keyboard operation at a 320px viewport across the accounting, report, dashboard and administration screens.

The documents review and retention queues now use shared tabs, filters and action buttons. The demo tests cover approval and retention updates in Toronto and UTC.

**Per domain:**

| Step | Detail |
|---|---|
| Swap | `btn` → `Button`; `input`/`form-group`/`label` → `Field` with `Input`/`Select`; `modal` → `Dialog`/`AlertDialog`; `badge` → `Badge` (status variants); `card` → `Card`; `table` → `Table` |
| Shared components first | `StatusBadge`, `LineItemsEditor`, `InvoiceDraftForm`, `DateRangeFilter`, `PeriodSelector`, `ActivityFeed`. Migrate a shared component before the first domain that depends on it. |
| Tailwind scan | Add the domain's files to the `@source` allow-list |
| Delete | Legacy CSS rules and `--legacy-*` variables that are no longer used (check with grep) |
| Tests | Swap class selectors for role or label selectors; refresh that domain's baselines |
| Accounting check | Forms still send identical payloads (compare in unit tests or E2E request assertions); amounts still go through `decimal.js` |

**Done when:** no legacy control classes remain in the domain, all gates pass, and the PR is reviewed.

### Phase 5: SVAR in existing domains

| Widget | Where | Rule |
|---|---|---|
| Grid + Filter (#117) | invoices, contacts, journal, accounts and payments lists | Each grid filters loaded rows and preserves the route’s existing server queries. Monetary sorts compare Decimal values. Journal entry numbers open the full lines and posting controls. Pinned Bun patches correct virtual row counts and indexes and give filter rules keyboard-operable menu buttons. |
| Export Popup | reports (#118) | The SVAR popup selects XLSX, CSV or browser print. The existing local ExcelJS writer preserves worksheet names, cell types and report columns |
| Excel Import (#119) | migration workbench, bank import | XLSX files are parsed and mapped in the browser. The migration workbench gets target columns from the provider catalog and stages a CSV bundle file. Bank import previews the mapped rows and requires a server dry run before saving. |
| Uploader | document upload (#120) | File picker and drop target stage files locally. Confirming sends them through the existing evidence API with document type, retention date and notes. A retry skips files already saved. |
| Matter invoice evidence (#121) | `/documents` | Uses the Phase 2 read-only Grid fallback. Filemanager has no public toolbar control for accessible button names. The adapter loads client matters, filtered invoices and their attachments on demand. Downloads use the authenticated evidence API. |

**Dependency consolidation (#122).** The isolated Bun install shares one physical copy of each pinned version. The widget stack now has one copy each of lib-svelte, lib-state, lib-dom and lib-data-provider (previously 7, 22, 11 and 4). Eight physical svelte-core copies became four, one per release from 2.6.0 through 2.6.3. Forcing 2.6.3 breaks the Filemanager build because it imports the removed Material theme. Forcing 2.6.1 builds but discards upstream keyboard, calendar and tooltip fixes used by newer widgets. Revisit the remaining split when the widgets support a common release.

Across all client JavaScript files, the #117 production build measured 3,772,685 bytes raw and 1,190,090 bytes individually gzipped. The final build measured 3,694,595 and 1,162,173 bytes respectively. These totals include lazy routes. The container uses the same frozen lockfile, patches and linker as the local build.

**Local verification (2026-12-02).** The final tree passed lint, Svelte diagnostics, 802 unit tests, a production build and a container startup check. Against the production build, 19 authenticated checks covered the search, document queues, keyboard controls and populated mobile grids. The nine smoke checks and all 17 visual-suite checks passed with the existing baselines. Separate freshly seeded runs passed for contacts, accounts, invoices, journal, payments, banking and the login/logout health check. The dependency candidate also passed 22 browser checks covering widget samples and domain integrations. Manual screen-reader testing remains open.

**Done when:** each widget is live behind its domain's tests, and nothing writes ledger data without going through the API.

### Phase 6: Matter workspace (separate plan)

- **Widgets:** Kanban, Editor, Comments, Tasklist, Calendar, Gantt.
- **Builds on:** the existing `matters` table (migration `077_client_matters`), tenants and logins.
- **Needs new schema and API work:**
  - matter tasks and comments;
  - activity recorded in the tenant audit events;
  - a narrowly scoped API token for the runner. Today's `internal/apitoken` tokens grant access to the whole tenant.
- **Needs your approval** (security/auth change) and its own plan before work starts.

### Phase 7: Cleanup

1. Turn on Tailwind preflight. Move the root font size from 14px to 16px, and remove the rescaling shortcut from §4.
2. Scan all source with Tailwind; drop the `@source` allow-list.
3. Shrink `app.css` to fonts, print styles (Newsreader for issued reports) and anything that still has no component equivalent. Remove the `--legacy-*` variables.
4. Finalise `DESIGN.md`. Record the UI stack decision in `docs/adr-004-ui-stack.md`.
5. Refresh all visual baselines once.

**Done when:** no legacy control CSS remains and every gate passes with preflight on.

## 6. Testing strategy

- **Unit and type checks:** run on every PR.
- **Smoke E2E:** run on every PR, against the demo database.
- **Visual baselines:**
  - The committed baselines pass on unmodified `HEAD` on the development machine (12/12). An earlier report that they failed came from a temporary `HEAD` worktree whose `node_modules` was a symlink: Vite would not serve the Geist font from outside the worktree, so pages rendered in a fallback font. A `HEAD` comparison worktree needs its own `node_modules`.
  - **Flaky on `HEAD` as well:** the dashboard snapshot fails intermittently on desktop (heading text, 728 px, 2 of 6 runs) and on mobile (page 7px taller, 4 of 8 runs). Not caused by this work; fix the readiness wait in `visual-accessibility.spec.ts` separately.
  - Locally, the config's `video: 'retain-on-failure'` needs Playwright's ffmpeg (`bunx playwright install ffmpeg`), or run with a config override that sets `video: 'off'`.
  - **Reference environment (decision 8):** baselines are regenerated on the development machine when a phase changes screens on purpose.
- **Before/after page screenshots:**
  - for any PR that touches shared CSS;
  - 12 representative pages;
  - pixel-diff, with a same-code rerun to rule out noise. Dashboard, invoices, payments and reports already vary between runs of identical code.
- **Accessibility:**
  - the existing contrast test;
  - keyboard walk-through of each migrated domain;
  - 320px reflow check.

## 7. Risks

| Risk | Mitigation |
|---|---|
| Writing to the ledger through widgets | SVAR is read-only for ledger rows; all writes go through API validation; payload checks in each Phase 4 domain PR |
| Unrelated pages shift when shared CSS changes | Cascade rules in §4; preflight off until Phase 7; before/after screenshot diffs |
| SVAR theme breaks on upgrade | Exact version pins; `/dev/svar` as a regression page |
| Scope (Phase 4 is most of the work) | One domain per PR; safe to stop between domains |
| Accessibility regressions | Rule 6 in §3; AA contrast test; keyboard checks per domain |
| Unreliable visual tests | One reference environment (§6) |
| Tailwind version drift | Pinned 4.3.5; upgrade only as its own PR |

## 8. Decisions

| # | Decision | Status |
|---|---|---|
| 1 | shadcn-svelte owns basic controls; SVAR is used only for composite widgets | Decided |
| 2 | Navy `#1a3a5c` is `primary`, overriding the shared zinc | Decided |
| 3 | Gantt and Calendar wait for the matter workspace (Phase 6) | Decided 2026-12-01 |
| 4 | Work on branch `feat/ui-shadcn-svar` | Decided |
| 5 | Copy the shared tokens into the app instead of a `file:` link or the private registry | Decided |
| 6 | Keep shadcn's component defaults, except focus, which uses a solid AA outline | Decided |
| 7 | Preflight off and 14px root until Phase 7 | Decided |
| 8 | Visual baselines are regenerated on the development machine (system Chrome, `video: 'off'`) | Decided 2026-12-01 |
| 9 | Scoped runner token for the matter board (security change) | **Decided** in [ADR-010](../adr-010-agent-runner-access.md): agent members with per-run tokens; delivery in #224 |
| 10 | Dark mode | Out of scope |
