# UI Upgrade: shadcn-svelte Look and SVAR Components

**Goal:** Move the SvelteKit frontend to the shadcn-svelte look and adopt the MIT SVAR Svelte widgets, without weakening accounting integrity, accessibility, or test coverage.

**Status:** Accepted 2026-12-01. Decision 3 (Gantt/Calendar timing) still open; it does not gate Phases 0–5.

**Branch:** `feat/ui-shadcn-svar`.

## Current state (2026-12-01)

- Svelte 5.57.3, SvelteKit 2.70.4, Vite 7, `adapter-node`. No UI kit, no Tailwind.
- Styling is hand-written CSS: `frontend/src/app.css` (~1,000 lines), `frontend/src/lib/utilities.css` (~800 lines), plus component `<style>` blocks, driven by CSS variables described in `DESIGN.md` (LegalX).
- 36 routes, 71 `.svelte` files. Rough class counts in markup: `btn` 319, `input` 285, `form-group` 239, `card` 74, `modal` 45, `table` 52, `badge` 22.
- Tests: most selectors are role/label based. About 10 test files select by CSS class. 12 visual baseline images will all change.
- `$lib/utils/` already exists as a directory, which collides with the shadcn-svelte default `$lib/utils` alias for `cn()`.

## Core rule: one control vocabulary

shadcn-svelte owns every primitive control (button, input, select, dialog, menu, tabs, badge, card, table, toast, sidebar).

SVAR owns only composite widgets. SVAR Core, Menu, and Toolbar are installed as transitive dependencies of those widgets but are not used directly in app screens. Every SVAR widget is themed from the same tokens as shadcn so the two read as one system.

## Shared assets from `~/sites/shared`

| Asset | Use here | How |
|---|---|---|
| `packages/ui` (`@lawtrepreneur/ui`, `tokens.css`) | Yes. Base theme tokens. | Vendor a copy to `frontend/src/lib/styles/tokens.css` with a header comment naming the source and commit. Import right after `@import "tailwindcss"`. Override brand values in our own `:root` block. Vendoring avoids `file:` links that break Docker builds and avoids needing `GITHUB_TOKEN` for the private registry in CI. |
| `ux-reference/` | Yes, as reference only. | Fold its spacing scale, width roles, focus width/offset, and 320px reflow check into the rewritten `DESIGN.md`. Do not copy its neutral values. |
| `docs/adr/0002-shared-ui-tokens.md` | Yes, as constraint. | Tokens only; the consumer owns brand overrides and update timing; shadcn components are still copied by the CLI. |
| `website-starters/` (static, Next.js) | No. | Marketing-site starters for plain HTML or Next.js/React. Their own guide says not to switch an existing framework to them. Possible later use for a separate public LegalX marketing site, not this app. |
| `packages/forms-ui` | No. | React-only. shadcn-svelte `Field` covers it. |
| `packages/access`, `packages/logto` | Not for this plan. | Relevant later if the matter board or runner needs cross-product login (SSO). |
| `packages/layer-convertdoc` | Not for this plan. | Relevant later for runner text extraction from `.aiallowed` documents. |

Known gap in `tokens.css`: the `.dark` block overrides only six variables. If dark mode ships, this app supplies the rest.

## SVAR component map

All Svelte packages below are MIT per npm metadata. `editor` and `filemanager` report "see license.txt" on npm; both `license.txt` files were read from the published tarballs and are MIT. SVAR's Go backends (`grid-backend-go`, `filter-backend-go`, `filemanager-backend-go`) carry no license and must not be used.

| Package (`@svar-ui/…`) | Version checked | Placement | Notes |
|---|---|---|---|
| `svelte-grid` | 2.7.7 | List pages: invoices, contacts, journal, accounts, payments | Read-only for ledger rows. No in-cell edit of amounts. Money stays `decimal.js`. |
| `svelte-filter` | 2.6.3 | Filters on grid pages | |
| `svelte-export-popup` | 2.7.0 | Replaces `ExportButton` (exceljs) | Peer `svelte ^5.54`. |
| `svelte-excel-import` | 2.7.1 | Migration workbench, bank import | Client-side parse and column mapping only. Server validation unchanged. |
| `svelte-uploader` | 2.6.3 | Document upload | |
| `svelte-filemanager` | 2.6.0 | `/documents`, matter folders | Needs our own API adapter. |
| `svelte-calendar` | 2.7.1 | Deadlines and limitation dates | New feature. Peer `svelte ^5.54`. |
| `svelte-kanban` | 2.7.0 | Matter board | Board track. Peer `svelte ^5.54`. |
| `svelte-editor` | 2.7.2 | Card edit panel | Board track. |
| `svelte-comments` | 2.6.3 | Card and matter comments | Needs new tables. |
| `svelte-tasklist` | 2.6.3 | Matter checklists | |
| `svelte-gantt` | 2.8.4 | Matter timelines | New feature. Weakest case; can defer. |
| `svelte-core`, `svelte-menu`, `svelte-toolbar` | 2.6.3 | Transitive only | Not used directly in screens. |

Pin exact SVAR versions. Re-check `license.txt` on every upgrade.

## Phases

Each phase passes `bun run check`, `bun run test`, and `bun run test:e2e:smoke` before the next starts.

### Phase 0: Design contract

- Rewrite `DESIGN.md` around shadcn token roles (`background`, `foreground`, `primary`, `muted`, `accent`, `destructive`, `border`, `input`, `ring`, `success`, `warning`, `info`, `radius`).
- Keep Geist and Geist Mono (already shadcn's default font family).
- Map LegalX roles: `primary` to navy (`#1a3a5c`); `verification` and `pending-review` either map to `info` or are added as app-level extras.
- Keep from current `DESIGN.md`: WCAG AA, visible focus, reduced motion, 38/44px targets, print-only Newsreader for issued reports.
- Add from `ux-reference`: width roles and 320px reflow check.

**Done when:** `DESIGN.md` names every token the app uses and its value.

### Phase 1: Foundation

- Add `tailwindcss` v4 and `@tailwindcss/vite`.
- Run `shadcn-svelte init`; components go to `$lib/components/ui`.
- Resolve the `cn()` collision: export `cn` from `$lib/utils/cn.ts` (and an index) or point `components.json` `utils` alias elsewhere. Do not break existing `$lib/utils/*` imports.
- Vendor `tokens.css` from `@lawtrepreneur/ui`; add brand overrides.
- Preflight: keep Tailwind preflight off (or scoped) until Phase 4 so existing screens do not shift.

**Done when:** a dev-only route renders shadcn Button, Input, Dialog, Table; all existing screens and visual baselines are unchanged.

### Phase 2: SVAR theming spike

- One stylesheet maps SVAR `--wx-*` variables to the shared tokens.
- Dev-only `/dev/svar` route renders all twelve widgets with mock data.
- Per widget, record: keyboard operation, accessible names, paraglide locale bridge, bundle cost when lazy-loaded.

**Done when:** widgets are visually indistinguishable from shadcn controls, or a widget is listed as dropped/wrapped with reason.

### Phase 3: Shell

- Sidebar via shadcn `Sidebar`, `WorkflowHero`, tenant selector, toasts via `Sonner`.

### Phase 4: Primitive migration, one domain per PR

Order: contacts → invoices/quotes/orders → payments/banking → journal/accounts → reports → settings/admin.

Each PR swaps `btn`/`input`/`form-group`/`modal`/`badge`/`card`/`table` for shadcn components, deletes the now-dead legacy CSS, updates class-based test selectors, and refreshes that domain's visual baselines. Old and new styles coexist, so stopping after any domain is safe.

### Phase 5: SVAR in existing domains

Grid and Filter on list pages, Export Popup, Excel Import, Uploader, File Manager (with API adapter).

### Phase 6: Matter workspace (board track)

Kanban, Editor, Comments, Tasklist, Calendar, Gantt. Needs schema and API work (matter tasks, comments, activity into existing tenant audit events) and the scoped runner token. Planned separately.

### Phase 7: Cleanup

Remove remaining legacy CSS, finalize `DESIGN.md`, record the UI stack decision as `docs/adr-004-ui-stack.md`.

## Risks

1. **Accounting integrity.** No SVAR grid or import wizard writes ledger data directly. All writes go through existing API validation.
2. **Two systems drifting.** SVAR theme overrides may break on upgrade. Pin versions; keep the `/dev/svar` page as a regression check.
3. **Scope.** Phase 4 is most of the work. Domain-by-domain PRs keep it stoppable.
4. **Accessibility.** WCAG AA stays a gate. A SVAR widget that fails it in Phase 2 is dropped or wrapped.
5. **Preflight.** Enabling Tailwind preflight early is the most likely cause of regressions in untouched screens.

## Decisions

1. Primitive ownership: shadcn-svelte for primitive controls; SVAR for composite widgets only. **Decided.**
2. Palette: keep navy brand as `primary`, overriding the shared zinc default. **Decided.**
3. Gantt and Calendar: now, or with the matter workspace. **Open.**
4. Branch: `feat/ui-shadcn-svar`. **Decided.**
