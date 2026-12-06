# Handoff: shadcn/SVAR UI migration — Phase 4 (#113–#115) and Phase 5 (#120, #121)

**Generated:** 2026-12-02
**Status:** Ready for a second agent. Branch from `8bc9184c` ("Refs #111") on `feat/ui-shadcn-svar`.
**Matter type:** Technical (SvelteKit frontend, open-accounting / LegalX Accounting)
**Repo:** `lawyerlabs/open-accounting` (GitHub), frontend in `frontend/`

---

## Goal

Move the journal & accounts, reports, and settings/admin screens from legacy CSS (`app.css`, per-component `<style>` blocks) to shadcn-svelte components and Tailwind tokens (#113, #114, #115), then add the SVAR uploader (#120) and SVAR file manager with our own API adapter (#121). Commit once per issue. This runs in parallel with the first agent, who owns #111, #112, #117, #118, #119 and #122.

---

## Work split (do not cross it)

| Owner | Issues |
|---|---|
| **You (second agent)** | #113 journal & accounts · #114 reports · #115 settings, admin, inventory, recurring, assets, dashboard · #120 SVAR uploader · #121 SVAR file manager |
| First agent | #111 invoices/quotes/orders · #112 payments & banking (incl. `routes/banking/*`, `routes/payments/*`) · #117 read-only SVAR grid on lists (after both branches merge) · #118 export popup · #119 Excel import (bank import is in #112's area) · #122 SVAR dedup (last) |
| Out of scope | Phase 6 (Gantt, Calendar). Stop after #121. |

Do not edit files under `routes/invoices`, `routes/quotes`, `routes/orders`, `routes/payments`, `routes/banking`, `routes/contacts`, or the shell (`lib/components/shell/*`, `routes/+layout.svelte`). If you need a change in a shared file (`lib/components/ui/*`, `ErrorAlert`, `DateRangeFilter`, `DocumentManager`, `StatusBadge`, `WorkflowHero`), keep it small and say so in the commit message — the first agent merges your branch.

---

## Completed (before this handoff)

- [x] Phase 1: Tailwind v4 + shadcn-svelte foundation (`42a82a7c`)
- [x] Phase 2: SVAR theme from tokens, `/dev/svar` page (`f21b31ff`, `4744a208`, `d8ca6262`), merged to `main` as PR #124
- [x] Phase 3: app shell on shadcn Sidebar (`9505a03f`)
- [x] Phase 4 #110 contacts (`a997b8ec`) — use `src/routes/contacts/+page.svelte` as the reference page pattern
- [x] Shared components rebuilt on shadcn (in the #111 commit): `ErrorAlert`, `DateRangeFilter` (`compact` prop removed), `InvoiceDraftForm`, `CreditApplicationModal`, `DocumentManager`, `StatusBadge`
- [x] Alert gained `success` / `warning` / `info` variants and a `data-variant` attribute (E2E hook)
- [x] Buttons and inputs keep 44px touch targets below 768px (`max-md:min-h-11`)
- [x] Global default `border-color: var(--border)` in `tailwind.css` base layer, so bare `border` utilities have a colour

## Not yet done (yours)

- [ ] #113 journal & accounts (`routes/journal`, `routes/accounts`, related components)
- [ ] #114 reports (`routes/reports/**` — note `routes/reports/+page.svelte` is already in the `@source` list from Phase 1; check what is already migrated before rewriting)
- [ ] #115 settings & admin (`routes/settings/**` incl. users, tax-codes, audit, plugins, cost-centers, email; plus `routes/inventory`, `routes/recurring`, `routes/assets`, `routes/dashboard`)
- [ ] #120 SVAR uploader inside `DocumentManager` (replace the file `<Input type="file">` + upload button)
- [ ] #121 SVAR file manager for documents/matter folders via our own API adapter
- [ ] Update `docs/plans/2026-12-01-ui-transition-plan.md` with a result line per finished issue

---

## How to migrate a page (the established pattern)

1. Replace legacy markup with shadcn: `Card`, `Table` (+ keep `table-mobile-cards` class on `Table.Root`), `Dialog`, `Field`, `Input`, `NativeSelect`, `Textarea`, `Checkbox`, `Alert`, `Empty`, `Badge`, `Button` (`size="sm"`, `variant="outline" | "destructive"`, `href` for links). Delete the component's `<style>` block.
2. `.hide-mobile` → `max-md:hidden`. Legacy `.btn` → `Button`. `alert alert-error` div → `Alert.Root variant="destructive"` or `ErrorAlert`.
3. Keep **native `<select>`** via `NativeSelect` (E2E uses `selectOption`). Do not use the bits `Select` for form fields.
4. Keep E2E **hook classes and ids** as unstyled classes when specs rely on them: `.filters`, `.search-input`, `.empty-state`, `.workflow-hero`, `.summary-card`, form field ids. Otherwise move specs to roles/names (see reminders specs in the #111 commit for examples: `getByRole('dialog')`, `getByRole('checkbox', { disabled: false })`, `page.getByRole('main').locator('table')`).
5. Error-alert selector for migrated pages: `[data-slot="alert"][data-variant="destructive"]` (legacy `.alert-error` no longer exists on migrated pages). Update only the specs for your domains: cost-centers-utils, balance-confirmations-*, inventory-utils, fixed-assets, settings, email-settings, plugins-settings, cash-flow, data-verification-utils, visual-dashboard.
6. Add every migrated file or folder to the `@source` allow-list in `frontend/src/tailwind.css` (Tailwind only scans listed files). Example: `@source './routes/journal';`.
7. Every new user-visible string goes in `messages/en.json` **and** `messages/et.json`.
8. Unlabelled controls (checkboxes, file inputs, icon buttons) get an `aria-label`.

---

## Failed approaches — do not repeat

| What was tried | Why it failed | Why not to retry |
|---|---|---|
| Put shortcut text in an accessible name ("Hide sidebar (Ctrl+B)") | Matched an E2E regex `\+` for the "new invoice" button | Put shortcuts in `aria-keyshortcuts`/`title`, never in the name |
| Bare `border` class without colour | Rendered in `currentColor` (no preflight) | Fixed globally now; still add `border-border` inside `[data-slot]` overrides if a legacy rule interferes |
| Utility overriding `.app-authenticated h1/h2` | Legacy selector (0,1,1) beats utilities | Use the `!` suffix, e.g. `text-base!` |
| Wide table inside a `Dialog.Content` (grid) | Grid item min-width pushed content off-screen | Add `min-w-0` to the form/child |
| Two dialogs open at once (form + nested ContactFormModal) | Same z-index; the one declared first in markup portals first and ends up underneath | Declare the dialog that opens second **later** in the markup |
| `container.querySelector` in component tests | Dialog content portals to `<body>` | Use `screen`/`document.querySelector` |
| `Object.defineProperty(input, 'files', { value })` in tests | shadcn `Input` binds `files` → assignment throws | Add `writable: true` |
| Running E2E while another agent runs E2E on the same demo DB | Seeded counts change (contacts showed 9 rows, expected 7) | Use your own DB + API (see Factual context) |
| `git commit -F -` with heredoc | Repo hook consumed stdin → "empty commit message" | Write the message to a file, `git commit -F <file> </dev/null` |
| Commit trailers `Co-Authored-By: Claude` / "Generated with Claude Code" | Pre-push hook `scripts/verify-contributor-attribution.sh` rejects them | Never add them |
| `bun update <pkg>` to fix an audit finding | Added it as a direct dependency | Use `overrides` in `package.json` |

---

## Key decisions

| Decision | Rationale | Alternatives considered |
|---|---|---|
| Rescale shadcn to 16px-equivalent inside `[data-slot]`, `.ui-root`, `.svar-root` while the root stays 14px | Legacy pages still assume 14px root until Phase 7 | Switching root to 16px now (breaks every legacy page) |
| Overlays use `z-(--z-overlay)` (1100) | Must sit above legacy modals (z 100–1000) | — |
| SVAR is English-only | User decision | — |
| Gantt/Calendar deferred to Phase 6 | User decision | — |
| Visual baselines regenerated on this machine | User decision | CI-generated baselines |
| Everything tokenized | User decision; `design-tokens.test.ts` enforces token use | — |
| Commit per issue, local commits; push/PR only when the user asks | User instruction | — |

---

## Factual and record context

- **First agent's worktree:** `/mnt/docker-ssd/opencode-data/v2/data/opencode/worktree/a10373/svar-kanban-spike`, branch `feat/ui-shadcn-svar` (tracks `origin/feat/ui-shadcn-svar`). Do not work in it.
- **Plan docs:** `docs/plans/2026-12-01-ui-transition-plan.md` (phases, issues, decisions), `docs/plans/2026-12-01-ui-shadcn-svar.md`.
- **Stack:** SvelteKit + Svelte 5, Tailwind v4.3.5 with preflight off, shadcn-svelte 1.8.2, bits-ui 2.22.0, SVAR (`@svar-ui/*`), paraglide (en, et), Playwright, Vitest.
- **SVAR theme:** `svar-theme.css`, `svar-icons.css`; popups mount at `body > .wx-willow-theme`. Demos at `/dev/svar`.
- **Running services (first agent's — do not reuse for E2E):** Vite on `:5174`, API on `:18080`, Postgres container `oa-ui-spike-db` on `127.0.0.1:55432` (`postgres:16-alpine`, db/user `openaccounting`). API start script `/tmp/opencode/oa-api.sh` contains secrets: **never print it**; copy it with `sed` substitutions only.
- **Your own services:** run a second Postgres (e.g. `oa-ui-spike-db2` on `55433`), an API on e.g. `:18081` from your worktree (same script, port/DB/origins changed via `sed`; `DEMO_MODE=true`), Vite on e.g. `:5175` with `PUBLIC_API_URL=http://localhost:18081`. **[UNVERIFIED]** whether the API applies migrations and demo seed on start or needs a migrate step / `POST /api/demo/reset?user=N` (header `X-Demo-Secret`) — check `cmd/` and the repo README.
- **Demo login:** `demo1@example.com` / `demo12345`. E2E demo users rotate across `user=2..4` by worker.
- **Test commands** (from `frontend/`, with a scratch config that sets `testDir` to `e2e` and the line reporter):
  - `bun run check`, `bun run lint`, `bunx vitest run` (796 tests pass at handoff)
  - `PUBLIC_API_URL=… BASE_URL=… PW_CHROMIUM_PATH=/usr/bin/google-chrome bunx playwright test --config=<cfg> --project=demo-chromium|smoke-chromium|visual-desktop|visual-tablet|visual-mobile`
  - Baselines: `--update-snapshots=changed` (bare `--update-snapshots <path>` is a CLI error). Snapshots exist per project **including `demo-chromium`**.
- **Visual baselines:** regenerate with `--workers=1` after warming the routes, then open every changed PNG. A 1280×720 snapshot can be a captured 500 error page from a Vite reload; this happened once.
- **Known pre-existing E2E failures (not yours):** `env-health-auth` wrong-password alert step; `visual-dashboard` (waits for `.summary-grid`, which `main` doesn't have either); dashboard snapshot flaky (#123).
- **Unused components, leave alone:** `FormModal.svelte`, `LineItemsEditor.svelte` (no callers).
- **Untracked, not ours:** `frontend/src/routes/prototype/`, `docs/plans/2026-12-01-ui-shadcn-svar-phase1-status.md` — do not commit them.

---

## Current state

**Working:** Phases 1–3, #110 (`a997b8ec`) and #111 (`8bc9184c`) committed; check, lint, 796 unit tests and the invoice/quote/order/reminder/documents/contacts E2E pass.
**Broken / unresolved:** #111 is complete (`8bc9184c`). Visual baselines will need regenerating after both branches merge. #121 needs an API adapter design — no file-manager endpoints were reviewed yet **[UNVERIFIED]** what the backend exposes for documents/matter folders.

---

## Resume instructions

1. Confirm `8bc9184c` is on `feat/ui-shadcn-svar`: `git log --oneline -3 feat/ui-shadcn-svar` — expected: `8bc9184c feat(ui): migrate invoices, quotes and orders…` on top of `a997b8ec`.
2. Create your worktree: `git worktree add -b feat/ui-shadcn-svar-admin <path> feat/ui-shadcn-svar`, then `bun install` in `frontend/` — expected: `bun run check` reports 0 errors.
3. Start your own DB, API and Vite on separate ports (Factual context) — expected: login works at your Vite port and `/journal` loads demo data.
4. #113: migrate `routes/journal` and `routes/accounts` per the pattern; add `@source`; fix their E2E specs; run check, lint, vitest, the domain's E2E specs; screenshot desktop + 390px; commit `Refs #113` — expected: domain specs pass, no style blocks left in migrated files.
5. #114 reports, then #115 settings/admin/etc., same loop, one commit each.
6. #120: swap the upload control in `DocumentManager` for the SVAR uploader, keeping upload behaviour and `DocumentManager.test.ts` green; commit `Refs #120`.
7. #121: read the documents/matters API in the Go backend first, write the adapter in `frontend/src/lib/`, wire the SVAR file manager on a page agreed in the plan doc; commit `Refs #121`.
8. Update the plan doc's result lines; report to the user with the commit list and any shared-file changes. Do not push.

---

## Warnings

- **Never print, log, commit or copy secrets**: the M2M secret in `~/.hermes/.env`, and everything in `/tmp/opencode/oa-api.sh`.
- Do not touch `open-accounting-local-*` containers (ports 7010/7011).
- Do not run E2E against the first agent's API/DB (`:18080` / `55432`).
- No `Co-Authored-By: Claude` or "Generated with Claude Code" lines in commits or PRs.
- Push or open PRs only when the user asks.
- Stop after #121 — no Phase 6.
