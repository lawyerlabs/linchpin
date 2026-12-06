# Phase 1 status: shadcn-svelte + Tailwind wiring

Date: 2026-12-01. Branch: `feat/ui-shadcn-svar`. Plan: `docs/plans/2026-12-01-ui-shadcn-svar.md`.
**Phase 1 is uncommitted.** Phases 0 and the plan are committed (`11f76e68`, `06a834a0`).

## Summary

Most of Phase 1 is built. `svelte-check` and the unit tests pass. Two items remain before commit:

1. Small layout changes on 3 legacy pages that previously used `utilities.css`.
2. The visual baseline comparison is still running.

## Done

| Item | Detail |
|---|---|
| Packages | `tailwindcss` / `@tailwindcss/vite` 4.3.5, `tw-animate-css`, `clsx`, `tailwind-merge`, `tailwind-variants`, `bits-ui`, `@lucide/svelte`, `svelte-sonner`, `@internationalized/date`. `mode-watcher` added by the CLI, then removed (dark mode out of scope). |
| shadcn setup | `frontend/components.json` (hand-written); `cn()` at `src/lib/utils/cn.ts`. |
| Components | 13 in `src/lib/components/ui/`: button, input, label, field, card, badge, table, dialog, alert-dialog, select, tabs, sonner, separator. |
| Component tweaks | Badge gains `success`, `warning`, `info`, `pending` variants. Sonner is fixed to the light theme and uses token variables. |
| Tokens | Shared `tokens.css` vendored to `src/lib/styles/tokens.css`, with a header naming the source (shared commit `62800ab`). LegalX overrides, including `pending` and `sidebar`, are in `src/tailwind.css`. |
| CSS entry | `src/tailwind.css` is imported from `routes/+layout.svelte` and replaces the direct `app.css` import. `vite.config.ts` has the `tailwindcss()` plugin. |
| Legacy CSS | Colliding variables renamed across 57 files: `--text-*` → `--legacy-text-*`, `--radius-xs/sm/md/lg` → `--legacy-radius-*`. Legacy colours with identical values now alias the tokens (`--color-primary: var(--primary)`, etc.). |
| `utilities.css` | Deleted, along with its imports in 4 pages. Tailwind now generates those classes. Only listed files are scanned (`@source`), and a `container` override keeps the legacy `.container`. |
| Focus | Shadcn components get a solid 2px `--ring` outline with 2px offset, replacing the translucent ring. |
| 14px root | Shadcn components and `.ui-root` rescale spacing and text to 16px equivalents. This is marked as a `shortcut:` to remove in Phase 7. |
| Sample page | `src/routes/dev/ui/` (returns 404 unless `dev`). Shows buttons, status badges, an invoice table, an invoice form with a validation error, a dialog and a toast, next to the legacy button and input styles. |

## Checks

| Check | Result |
|---|---|
| `bun run check` | 0 errors, 0 warnings |
| `bun run test` | 48 files, 792 tests passed |
| Before/after screenshots (12 pages) | 5 identical: login, accounts, contacts, journal, settings. Dashboard, invoices, payments and reports differ between two runs of the same code, so their differences are noise. **Real differences on 3 pages:** banking (page 7px shorter), banking/import (headings shifted about 2px), settings/cost-centers. All three previously used `utilities.css`. |
| Committed visual baselines (`e2e/demo/visual-accessibility.spec.ts-snapshots`) | These fail on **unmodified `HEAD`** on this machine too (font rendering; different page heights). The committed images can't be used here. Fresh `HEAD` baselines were generated in a temporary worktree (9 passed); the branch comparison against them was interrupted. |
| Smoke E2E | Not run yet. |

## Fix made during verification

At first, `app.css` and the Tailwind utilities were in cascade layers. Layered rules lose to unlayered Svelte component `<style>` blocks, so pages shifted (banking headings, buttons). The fix keeps both unlayered, with utilities loaded last. That is the same cascade the old static `utilities.css` had. Only Tailwind's theme layer and the scoped `base` reset stay layered.

## Open issues

1. **3-page layout changes, cause not yet found.** Example: on banking/import, the `h2.text-lg` computes to 19.25px with the legacy h2 rule winning, which matches the old behaviour. Remaining suspects:
   - `@theme` values from the vendored `tokens.css` (for example `--font-sans`, `--radius-*`);
   - utility output differences between Tailwind 4.1.18 (old static file) and 4.3.5;
   - the scoped `base` border reset.

   Next step: diff computed styles of the changed elements between `HEAD` and the branch.
2. **Visual baselines.** Compare the branch against the locally generated `HEAD` baselines instead of the committed ones. Ask before replacing the committed images.
3. **Smoke E2E** still to run.
4. **Sample review.** `/dev/ui` has been screenshotted but not yet checked by eye.

## Where things are

- Before screenshots: `/tmp/opencode/shots/before/`
- After screenshots (including `dev_ui.png`): `/tmp/opencode/shots/after/`
- Noise check run: `/tmp/opencode/shots/after2/`
- Diff tools: `/tmp/opencode/diff.mjs` (pixel diff), `/tmp/opencode/probe.mjs` (computed styles)
- Old `app.css` backup: `/tmp/opencode/app.css.bak`

## Cleanup when Phase 1 is done

- Background: branch API on `:18080`, vite dev on `:5174`, Docker container `oa-ui-spike-db` (`127.0.0.1:55432`).
- Temporary `HEAD` worktree at `/tmp/opencode/base`: remove with `git worktree remove /tmp/opencode/base`. Its `node_modules` is a symlink, so delete the link only, not its target.
- Leave the user's stack (`open-accounting-local-*`, ports 7010/7011) untouched.

## Next steps

1. Find and fix the 3-page layout changes, then retake and diff the screenshots.
2. Run the visual baselines against local `HEAD` baselines, then the smoke E2E.
3. Review `/dev/ui` and share the screenshot.
4. Commit Phase 1, then clean up.

## Handoff (for the next agent)

State when this chat closed:
- Phase 1 is uncommitted in this worktree. Nothing has been pushed.
- Running:
  - `oa-ui-spike-db` (`127.0.0.1:55432`);
  - branch API on `:18080`;
  - a listener on `127.0.0.1:5174`, whose process is unconfirmed (the original vite job exited).
- Temporary worktree `/tmp/opencode/base` (detached `HEAD`) holds locally generated `HEAD` visual baselines (9 passed).

To resume:
1. Read `docs/plans/2026-12-01-ui-transition-plan.md` (full plan) and this file.
2. Start the frontend:

   ```
   cd frontend && PUBLIC_API_URL=http://localhost:18080 bunx vite dev --port 5174 --strictPort
   ```

   Free port 5174 first if it is still taken.
3. If the API is down, start it with `/tmp/opencode/oa-api.sh` (log: `/tmp/opencode/oa-api.log`).
4. Continue at "Next steps" step 1 above.

Clean up when Phase 1 is committed:
- stop the API and vite;
- `docker rm -f oa-ui-spike-db`;
- `git worktree remove --force /tmp/opencode/base`. Its `node_modules` is a symlink; the target must stay.

Do not touch `open-accounting-local-*` (ports 7010/7011).
