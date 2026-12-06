# Practice-first onboarding: design

Linchpin replaces its accounting-company onboarding wizard with a practice-first flow for small Ontario law, paralegal and consulting firms. The wizard has four steps: About you → Your firm → Your practice (with starter templates) → Try a sample matter. Starter templates are versioned repo data copied into a matter when applied. "Set up books" moves to the Setup Center and appears only when Finance is enabled. The clickable prototype is at [practice-onboarding-visual.html](practice-onboarding-visual.html).

## Terms

- **Firm type**: stored tenant setting naming the kind of practice (law, paralegal, consulting, other). It drives defaults such as the matter label and, when Finance is on, the silent chart-of-accounts pick. *Avoid:* industry, COA template.
- **Practice area**: one entry in the firm's own numbered list (two-digit code plus name), attached to the firm and to each matter. Firms start from a suggested list and may rename or add areas. *Avoid:* category, matter type, area of law.
- **Starter template**: versioned repo data (stage board plus task list) copied into a matter when applied. Later template edits never reach existing matters. *Avoid:* workflow, playbook.

## Why

The existing onboarding asks bookkeeping questions (chart of accounts, industry) of people who are business owners and lawyers, not bookkeepers. The owner rejected that flow and asked for a Clio-style setup: describe the firm and its practice, get a working matter board from a template, and only then deal with books if Finance is enabled.

## Locked decisions

### Firm types (Q1)

| Option | UX | Correctness | Risk | Cost |
|---|---|---|---|---|
| **A. law, paralegal, consulting, other** | good | good | good | good |
| B. law, consulting, other (paralegal folded into law) | mixed | mixed | mixed | good |
| C. law only, for now | poor | good | poor | good |

**Decision: A.** Paralegals are licensed separately by the LSO with a narrower scope, so they are their own firm type (the practice-area filter that once depended on this was later dropped). Consulting is a stated target market. Best on every axis; the only cost is one more enum value. B lost because folding paralegals into law makes the practice-area filter (Q3) impossible. C lost because it locks out consulting firms and paralegals, a target market. Adding a type later is cheap (an enum value plus a COA mapping); removing one is a data migration.

### Unreviewed templates ship with a Draft badge (Q7)

| Option | UX | Correctness | Risk | Cost |
|---|---|---|---|---|
| **A. Ship all with a visible "Draft: review before relying on it" badge in the picker and on the copied board** | mixed | good | mixed | good |
| B. Ship only reviewed templates; hide the rest | poor | good | good | good |
| C. Ship all with no marking | good | poor | poor | good |

**Decision: A.** Firms get usable boards on day one, and the badge makes clear these are starting points, not legal advice. The weakest axes are UX (a draft badge looks unfinished) and risk (a badge does not stop someone relying on a wrong step). Once a template is reviewed, its badge comes off with a one-line data change. B lost because no template has been reviewed yet, so onboarding would offer nothing. C lost because procedure-heavy templates (Residential purchase, Litigation, Family) could mislead without a warning.

### Stage patterns (Q9)

| Option | UX | Correctness | Risk | Cost |
|---|---|---|---|---|
| **A. Intake → Strategy session → Draft → Review with client → Complete for the transactional templates and the no-template fallback; Litigation, Family and Residential purchase keep procedure-specific stages** | good | good | good | good |
| B. One stage board for all seven templates; only the task lists differ | mixed | mixed | mixed | good |
| C. Only Startup package uses them | mixed | good | good | good |

**Decision: A.** A shared board keeps advisory matters consistent and replaces a bare Open/In progress/Closed fallback. Procedure-driven matters get stages that match how they actually move (pleadings and discoveries; requisitions and closing). Best on every axis; the cost is two stage patterns to maintain. B lost because court and closing procedure does not fit an advisory pipeline. C lost because it leaves the other transactional templates without a stage pattern.

## Routine choices

- **Starter templates (Q2):** seven ship: Contract review, Incorporation, Startup package, Residential purchase, Litigation, Wills, Family. Consulting engagement and a separate consulting template were dropped; consulting firms use Contract review or the fallback board.
- **Practice areas (revised after the grill):** the LSO list is dropped from the product. Firms get a numbered starter list they can rename and extend: 00 Firm / Internal, 10 Corporate & Commercial, 15 Employment, 20 Dispute Resolution, 30 Criminal, 40 Family, 50 Wills, Estates & Elder Law, 60 Administrative & Tribunals, 70 Real Estate. No paralegal filter (supersedes Q3). The code may later prefix matter numbers; that is not required now.
- **Contract review (Q4):** one generic commercial contract review template for either side of a deal, including a negotiation stage.
- **No matching template (Q5):** nothing is pre-selected; the first matter uses the five-stage board from Q9.
- **Startup package (Q6):** Incorporation plus one agreement plus an NDA. The Incorporation steps are repeated in both templates and must be kept in sync by hand when either is reviewed.
- **Startup package agreement (Q8):** the client chooses which agreement; the template has a generic agreement task group the lawyer renames per matter.

## Wizard layout (from prototype feedback)

1. **About you:** full name, email, phone; location as country, province/territory and jurisdiction; licence type (Lawyer / Paralegal / Not licensed) and LSO licence number, shown only when licensed.
2. **Your firm:** firm name, firm type, firm size, logo upload, optional team invites (name, email, role). Matter label sits under an "Advanced" disclosure.
3. **Your practice:** practice areas from the firm's numbered list with a primary area; a practice description that also feeds AI drafting; all seven templates in one grid, each with Draft badge and Preview. The user picks up to three; templates matching the chosen areas start pre-selected (max three) and are tagged Recommended; at three, the rest disable with "Deselect one to choose another". One pick is starred primary. "Start blank" stays available.
4. **Try a sample matter:** a matter labelled Sample, built from the primary template, with a placeholder client. Buttons: "Explore sample matter" and "Skip, I'll create my own". The sample can be deleted any time.

Styling uses the app's own tokens from `frontend/src/app.css` and `frontend/src/tailwind.css`. Horizontal scroll applies to stage boards (template preview and sample matter) using the app's existing `overflow-x-auto` scroll with the snapping pattern from `DashboardRail.svelte` (the matters page is a scrolling table, not a snapping board). The template picker is a wrapped grid on desktop and a snap-scroll row below ~640px. Form steps stay vertical.

## Verified facts

- `matter_label` is read by the frontend but never persisted.
- `UpdatePracticeProfile` and `practiceSettings` (`cmd/api/handlers.go`) whitelist which settings fields are saved; two mock repos implement `UpdatePracticeProfile`.
- `tasks.Repository.SaveBoard` / `SaveColumn` / `SaveTemplate` each open their own transaction; `database.InTransaction` and `database.Session` nest through the context, so a single-transaction install endpoint is feasible.
- `ApplyTemplate` already exists at `POST /matters/{matterID}/task-templates/{templateID}/apply`.
- The latest migration is `097`; a practice-area column on matters would be `098`.
- Not built: time entries, conflicts, intake, tenant profiles, board seeding, trust.
- The chat system prompt (`internal/ai/agent.go`) still calls the product "a double-entry bookkeeping app".

## Risks

- Unreviewed templates may contain wrong or missing procedural steps; the Draft badge mitigates but does not prevent reliance.
- Incorporation steps are duplicated in Startup package and can drift.
- A sample matter and placeholder client live in real tables (if Q10 lands on A). They must be flagged so reports, invoices and conflict checks skip them, and deletion must remove both.
- Owner and licence fields go beyond the current user record (name, email), so storing them needs a migration whose shape depends on Q11.

## Answered after the grill

The owner accepted the recommendation (A) on Q10, Q11 and Q12 after Finish. The text below records the options considered.

- **Q10: sample matter or real first matter?** Options: (A, recommended) sample matter with placeholder client, labelled Sample, deletable in one click, with "Create my own" as the alternative; (B) real first matter only; (C) both. The prototype shows A. Blocks slice 4 (frontend) and any matter `is_sample` flag.
- **Q11: where do owner and licence details live?** Options: (A, recommended) per user: phone, jurisdiction, licence type and number on the user profile, the firm storing its owner's user id; (B) per firm in practice settings; (C) per firm membership on the tenant-user link. Blocks slice 1, since A adds a users-table migration.
- **Q12: is three templates a hard cap?** Options: (A, recommended) hard cap of three in onboarding, the rest installable later from Settings; (B) recommend three, allow any number. The prototype shows A. Requires the install endpoint (slice 2) to work outside onboarding.

## Open threads

- Stages and tasks for Litigation, Family and Residential purchase in the prototype are placeholders and need the owner's input before the template data is written.
- The prototype preselects firm type from licence type in step 1 until the user picks one; not yet confirmed.
- Matter label moved under "Advanced"; whether its default follows firm type (e.g. "Engagement" for consulting) was not discussed.
