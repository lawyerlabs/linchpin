# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

**Primary:** lawyers and legal staff at small Ontario firms — solo practitioners and teams up to about ten people. Low-to-medium technical comfort. Often migrating from spreadsheets or a service like Clio.

**Installer:** the firm owner (self-hosts on a private server) or an IT helper following the plain-language setup guide. Once installed, day-to-day users are the lawyers and staff, not a technical administrator.

## Product Purpose

Linchpin is practice-management software a small law firm runs on its own server. It keeps clients, matters, task boards, deadlines, and files in one place. The firm owns its data entirely.

Success means a lawyer can open the app, find any matter, see what is due, and know where every file and task stands — without asking a colleague or searching a shared drive.

## Positioning

Linchpin is self-hosted. The firm's data never touches a third-party SaaS server. For firms where client confidentiality and data sovereignty are non-negotiable, that is the position no cloud-only product can copy.

## Operating Context

Lawyers work at a desk, mostly on a laptop or desktop. They move between client files throughout the day, often under time pressure. Staff handle intake, filing, and scheduling on the same interface. The app is open for hours at a time, not visited once and closed.

The aha moment is seeing a first matter on a starter workflow board — tasks, columns, and deadlines visible — within a few clicks of first sign-in. That is the moment the product stops being an installation and starts being a practice tool.

## Capabilities and Constraints

**Core (always present):** clients and matters, matter-level access for staff, task boards with columns and deadlines, reviews (draft → approve), workspace files, matter files and evidence.

**Modules (optional, licensed separately):** finance (in progress in `ee/finance`, ee edition only, not in release images), trust accounting (not built yet), AI assistant (free Workspace Guide in core; full assistant is a separate module).

**Not in scope:** invoicing, payments, billing rates, or any financial ledger — those are a separate finance module. The core never handles money.

**Platform:** web app (SvelteKit frontend, Go API, PostgreSQL). Desktop-first; must work at 320 px width.

**Multi-tenancy:** each firm is a tenant in its own PostgreSQL schema. One install can host one or many firms.

## Brand Commitments

**Name:** Linchpin.

**Voice:** calm, precise, professional. Plain English throughout — no jargon except established legal terms. Labels and messages read like a careful colleague, not a software manual.

**Tone inside the app:** neutral and task-focused. No marketing language, no congratulatory copy, no AI hype. The interface steps back so the lawyer's judgment stays in front.

## Product Principles

1. **The matter is the hub.** Work, files, contacts, and tasks hang off matters. Navigation starts there.
2. **Professional judgment stays with the lawyer.** The app organises and surfaces information; it does not make decisions or hide actions behind AI automation.
3. **Data sovereignty.** Self-hosted by default. No required cloud dependency, no telemetry, no vendor lock-in.
4. **Calm over clever.** Features earn their place by reducing cognitive load, not by adding options. When in doubt, do less.

## Anti-Goals

- No marketing language or motivational copy inside the authenticated app.
- No hidden AI actions — every AI-assisted step is labelled and can be turned off.
- No finance features in the practice core (ledger, invoices, payments belong in the finance module).

## Accessibility & Inclusion

WCAG 2.1 AA. All text and controls meet contrast minimums. Focus is always visible. Motion respects `prefers-reduced-motion`. Tap targets are at least 44 px on screens narrower than 48 rem.
