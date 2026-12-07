---
name: Linchpin
mode: operate
description: An intentionally structured legal-work platform where professional judgment remains visible and in control.
base: shadcn-svelte (Tailwind v4) with @lawtrepreneur/ui token roles
colors:
  background: "#ffffff"
  foreground: "#0d1117"
  card: "#ffffff"
  card-foreground: "#0d1117"
  popover: "#ffffff"
  popover-foreground: "#0d1117"
  primary: "#1a3a5c"
  primary-foreground: "#ffffff"
  secondary: "#f1f3f5"
  secondary-foreground: "#0d1117"
  muted: "#f1f3f5"
  muted-foreground: "#5d6673"
  accent: "#f1f3f5"
  accent-foreground: "#0d1117"
  destructive: "#a51d2d"
  destructive-foreground: "#ffffff"
  border: "#d1d5db"
  input: "#d1d5db"
  ring: "#0e5a96"
  success: "#1f6b45"
  success-foreground: "#ffffff"
  warning: "#765700"
  warning-foreground: "#ffffff"
  info: "#244f7e"
  info-foreground: "#ffffff"
  pending: "#5b3c88"
  pending-foreground: "#ffffff"
  sidebar: "#f8f9fa"
  sidebar-foreground: "#0d1117"
  sidebar-primary: "#1a3a5c"
  sidebar-primary-foreground: "#ffffff"
  sidebar-accent: "#f1f3f5"
  sidebar-accent-foreground: "#0d1117"
  sidebar-border: "#d1d5db"
  sidebar-ring: "#0e5a96"
typography:
  sans: "Geist Variable"
  mono: "Geist Mono Variable"
  serif: "Newsreader Variable (issued documents only)"
radius: "0.5rem"
---

# Linchpin authenticated application

## Purpose

Linchpin is an intentionally structured legal-work platform where professional judgment remains visible and in control. The interface optimises legal record clarity, review state, evidence, and predictable workflows. It is an Operate-mode professional instrument, not a marketing surface.

## North star

**Sovereignty Through Structure.** Visual restraint and modular architecture make important structure legible by removing accidental complexity.

## System

The app uses the **shadcn-svelte** look on **Tailwind CSS v4**. Token role names follow shadcn and the shared `@lawtrepreneur/ui` package (`~/sites/shared/packages/ui/src/tokens.css`). This app vendors that file and overrides its values with the Linchpin brand below. The shared values are defaults, not policy (shared ADR-0002).

Component ownership:

- **shadcn-svelte** owns every primitive control: button, input, textarea, select, checkbox, radio, switch, dialog, alert dialog, sheet, popover, dropdown menu, tabs, badge, card, table, tooltip, toast (Sonner), sidebar.
- **SVAR** (`@svar-ui/svelte-*`, MIT editions only) owns composite widgets: grid, filter, export popup, Excel import, uploader, file manager, calendar, kanban, editor, comments, tasklist, gantt. SVAR Core, Menu, and Toolbar are dependencies of those widgets and are not used directly on screens.
- SVAR widgets are themed by mapping their `--wx-*` variables to the tokens in this file. A widget must not introduce colours, radii, or fonts that are not defined here.

Do not add a third component library. Do not hand-roll a primitive that shadcn-svelte provides.

## Colour

Values are in the front matter. These rules govern use.

- **Surfaces.** `background` is the white working space. `card` and `popover` are also white and are separated by `border`, not by tint. `muted` and `secondary` are the raised neutral (#f1f3f5) for quiet regions, table headers, and secondary buttons. `sidebar` is a slightly cooler neutral.
- **Primary.** Navy `#1a3a5c` carries primary actions and intentional emphasis only. Do not use it for decoration or large fills.
- **Ring.** Focus blue `#0e5a96` is used only for keyboard focus.
- **Status roles.** `success`, `warning`, `destructive`, `info`, and `pending` communicate state. `info` replaces the former "verification" role. `pending` (violet) means "pending review" and is a Linchpin extension to the shared token set. Status colour is never the only signal; always pair it with a text label or icon with an accessible name.
- **Status badges.** Pill-shaped (the shadcn default). Use a tinted background with role-coloured text and border: `bg-<role>/10 text-<role> border-<role>/30`. Solid fills with `<role>-foreground` text are reserved for primary-weight actions, such as a destructive confirm button.
- **No decoration.** No gradients and no glassmorphism.

A parallel token PR will raise the `--border` and `--input` values to meet the WCAG 1.4.11 3:1 minimum via a dedicated control-border token; dividers and card rings stay at the current light value.

Why the brand overrides the shared defaults: the shared zinc `success`, `info`, and `warning` values measure 3.5:1, 3.3:1, and 2.9:1 against white, which fails WCAG AA for text. The Linchpin values measure 6.5:1, 8.4:1, and 6.7:1. Navy primary measures 11.6:1, and `muted-foreground` measures 5.8:1.

Dark mode is out of scope. The shared `.dark` block is incomplete, and this app does not ship a `.dark` class until every role above has a verified dark value.

## Typography

- **Geist Variable** is used for all UI text, self-hosted through the `geist` npm package. There are no remote font requests.
- **Geist Mono** is used for machine identifiers (document numbers, account codes, audit IDs, references) and for tabular figures where alignment matters.
- **Scale.**
  - Controls and table body text use `text-sm` (0.875rem), the shadcn default.
  - Running text uses 1rem with 1.5 line-height.
  - Page titles use 700 weight, `clamp(1.75rem, 2.4vw, 2rem)`, 1.2 line-height, and -0.025em tracking.
  - Labels use `text-sm` at 500 weight, shadcn `Label`.
  - Sidebar group labels use the eyebrow treatment: `text-xs`, 600 weight, 0.065em tracking, uppercase, `muted-foreground`.
- **Numbers.** Amounts use `tabular-nums` and are right-aligned in tables.
- **Newsreader (serif)** is used only for issued-document artefacts:
  - document titles and firm names on issued PDFs;
  - printed report titles and section openers;
  - on-screen previews of those issued documents.

  It is never used for navigation, forms, tables, figures, totals, or KPIs.

Dense information is welcome when it reduces context switching, but it must remain scannable at a desk and complete at 320px.

## Shape and depth

- Keep the shadcn component defaults. Buttons, inputs and selects are `rounded-lg`; cards are `rounded-xl`; status badges are pills. Routine buttons are not pills; reserve `rounded-full` for avatars and compact status dots.
- Cards are outlined with a 1px ring (`ring-1 ring-foreground/10`), not a shadow. Reserve shadows (`shadow-md` and above) for overlays: popovers, menus, dialogs, and sheets.
- Until the 14px root moves to 16px (plan Phase 7), shadcn components rescale their rem-based sizes so these values render as written.

## Spacing and width

- **Spacing** follows the Tailwind 4px scale, the same scale as the shared ux-reference.
- **Card padding** is 16–24px (`p-4`–`p-6`).
- **Section gaps:** major page sections are 24–32px apart (`gap-6`–`gap-8`).
- **Width roles** come from the shared ux-reference. Choose a width by what the content does, not by device:

| Role | Width | Use |
|---|---|---|
| compact | 32.5rem | Single task or form column |
| content | 40rem | Listings, short blocks |
| section | 50rem | Prose with a supporting figure |
| wide | 60rem | Grids, tables, multi-column regions |
| shell | 67.5rem | Full framed region |
| prose | 65ch | Running text |

Data-heavy workflows (the board, grids) may use the full content width.

## Density and targets

- **Controls:**
  - default height is 32px (`h-8`), the shadcn default;
  - large height is 36px (`h-9`); compact height is 28px (`h-7`) and is allowed only in toolbars and table rows;
  - on screens narrower than 48rem, interactive targets are at least 44px.
- **Table rows** are 40–52px tall.
- **Records and tables** use quiet `muted` headers, readable identifiers, and `accent` row hover. Selection uses `primary/10` with a visible non-colour indicator.

## Components

- **Page header.** `WorkflowHero` is the canonical page header for authenticated workflows. It holds an optional eyebrow, a concise title, a one-sentence description, a status or key figures, and a small action group. It is a work header, not a marketing hero.
- **Forms.** Use shadcn `Field`. Labels sit above controls. Helper text uses `muted-foreground`. Validation appears next to the affected field (`aria-invalid`, `aria-describedby`) and also in a summary on long forms.
- **Destructive actions** use the `destructive` variant and sit apart from primary save actions. Irreversible actions (void, reverse, close period) go through `AlertDialog` with an explicit consequence statement. Never use `window.confirm()`.
- **Grids.** SVAR Grid is read-only. Values are never edited in a grid cell. All writes go through the existing forms and API validation.

## Shared patterns

These patterns are being standardised across all authenticated surfaces:

- **PageHeader** — one `WorkflowHero` per page: title, optional description, action group. No bare `h1` pages.
- **ConfirmDialog** — destructive confirmations use `AlertDialog` with a consequence statement. `window.confirm()` is banned.
- **EmptyState** — icon, one-line reason, one primary CTA. No bare muted-text placeholders.
- **Skeleton loading** — replace bare "Loading…" text with skeleton shapes matched to the content region.
- **StatusBadge** — always use semantic role tokens (`success`, `warning`, `destructive`, `info`, `pending`). Raw palette classes (`bg-green-100`, `text-amber-700`) are banned.
- **No hardcoded values** — no literal px/rem in `<style>` blocks, no hex/rgb outside tokens.css, no raw `<button>`/`<input>`/`<select>` where shadcn-svelte primitives exist. A design-guard ratchet in CI prevents new violations.

## Focus, motion, and accessibility

- **Focus.** Focus is always visible. shadcn's default focus style is a translucent ring (`ring-ring/50`), which may not reach 3:1 contrast. Override it with a solid 2px `ring` outline with a 2px offset (matching the shared ux-reference `--focus-width` and `--focus-offset`).
- **Motion.** Hover and focus transitions take 120ms; expansion and overlays take up to 180ms. Never animate layout or record counts. All transitions respect `prefers-reduced-motion`; use `@media (prefers-reduced-motion: reduce)` guards in app.css and component styles.
- **Contrast.** Text and controls meet WCAG AA (4.5:1 for text, 3:1 for non-text UI). Any SVAR widget that cannot meet these rules after theming is wrapped or dropped.

## Responsive behaviour

Desktop density must collapse without hiding required context. Tables may scroll horizontally inside their own focusable region when column relationships matter; otherwise rows convert to labelled blocks. Verify every screen at 320px width and at 200% zoom.

## Transition from legacy CSS

During Phases 1–4 of `docs/plans/2026-12-01-ui-shadcn-svar.md`, the legacy variables in `frontend/src/app.css` are kept as aliases of the new tokens so that untouched screens do not shift:

| Legacy variable | Token |
|---|---|
| `--color-primary` | `--primary` |
| `--color-primary-dark` | `--primary` at hover (`primary/90`) |
| `--color-bg` | `--background` |
| `--color-surface`, `--color-card` | `--muted` (legacy tint; new cards use `--card`) |
| `--color-text` | `--foreground` |
| `--color-text-secondary`, `--color-text-muted`, `--color-secondary` | `--muted-foreground` |
| `--color-border`, `--color-border-strong` | `--border` |
| `--color-focus` | `--ring` |
| `--color-success`, `--color-warning`, `--color-info` | same-named roles |
| `--color-error` | `--destructive` |
| `--radius-control` / `--radius-panel` | `rounded-lg` / `rounded-xl` |

Remove each alias when the last screen that uses it has been migrated (Phase 7).
