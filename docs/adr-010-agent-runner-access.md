# ADR-010: How an AI agent runner gets access to matter work

**Status:** Accepted
**Date:** 2026-12-03
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-007](adr-007-tenant-credentials.md), [ADR-009](adr-009-practice-navigation.md), `docs/plans/2026-12-01-ui-transition-plan.md` (decision 9), `docs/plans/2026-12-03-api-keys-and-provider-credentials.md`
**Tracking:** #224 (#220 agent members, #221 agent runs, #222 column handoffs, #223 reference runner)

## Context

Phase 6 planned an AI "drafting agent" that works on matter tasks: it picks up a task assigned to it, drafts, and submits the draft for a lawyer's review. #126 and #211 left the runner out of scope. Drafts are synthetic until it exists. The transition plan records the blocker as decision 9, "Scoped runner token for the matter board (security change)", still open.

What exists on main:

- **Review is human-only.** Approving or requesting changes requires a signed-in browser session (`personalReviewSession` in `cmd/api/handlers_tasks.go`). API tokens get `can_review: false`. Ordinary moves cannot resolve or bypass a review (`guardReviewMove`).
- **Submitting a draft is open to any caller who can edit the task**, including an API token.
- **API tokens carry their owner's full tenant role** (`apitoken.ValidateAPIToken`). They have no scopes, and the #212 plan deferred scopes because nothing needed them yet. A token can also mint further tokens (deferred gap in that plan).
- **Matter access** (#196) restricts a matter to named users plus the owner. A token sees what its owner sees.
- **The chat assistant** (#199) acts as the signed-in person, for one turn, with that person's session. Nothing acts on its own.
- **A non-login actor already exists**: the "Scheduled automation" user (migration 078) records who created scheduler output.
- **AI provider keys** move to the encrypted per-tenant store (ADR-007, #160). The runner would use the tenant's own key.

The question: what identity and permissions does an unattended agent act with? Whatever is chosen, a leaked credential or a misbehaving model must not be able to approve work, read matters it was not given, touch the books, or mint more access.

## Options

### A. A person's API token (no change)

A lawyer creates a personal token and gives it to the runner.

- **For:** works today; no new code.
- **Against:** the agent acts with that person's full role and every matter they can see, including restricted ones. Its work is attributed to the person, so the audit trail cannot tell lawyer from model. A leaked token can read the whole tenant, edit tasks and mint more tokens. Revoking it also cuts off the person's own tools.

### B. Scopes on personal tokens

Add a scope list to `api_tokens` (for example `tasks:read`, `drafts:submit`, `documents:read`), and optionally a matter or board allow-list. A request is allowed only if both the owner's role and the token's scopes allow it.

- **For:** reuses the token table, UI (#212) and CLI. Useful beyond agents (read-only reporting tokens).
- **Against:** the work is still attributed to a person. Every handler needs a scope check, a new authorization model across the API. Agent access still depends on one person's membership and matter grants, so it breaks when they leave.

### C. Agent members (chosen)

An owner or admin creates an **agent**: a non-login user, like the scheduled-automation actor, added to the tenant with a new fixed role `agent`. The agent has its own tokens, and its work is recorded under its own name ("Drafting agent").

The `agent` role allows only:

- reading tasks **assigned to the agent**, with their matter, client and documents;
- submitting drafts on those tasks;
- moving its own tasks between non-review columns.

It cannot decide reviews (already session-only), see unassigned tasks, manage tokens, members, credentials or matter access, or call any accounting, billing or trust endpoint. Its tokens must expire (90 days at most) and cannot mint tokens.

- **For:** clear attribution, so the board and history show what the model did. Least privilege falls out of assignment: a lawyer decides what the agent sees by assigning it a task, and restricted matters stay closed unless such a task exists. Revoking the agent stops it without touching anyone's access. Fits the "Drafting agent" assignee in the Phase 6 prototype.
- **Against:** new role and member type in `tenant_users`, invitation and settings UI, plus role checks. The assigned-only read rule is a new filter in tasks, matters and documents.

### D. Short-lived task grants

When a task is assigned to an agent, the API mints a grant valid only for that task: read its matter context, submit one draft. The grant ends when the draft is submitted or the task is reassigned.

- **For:** the narrowest access; nothing long-lived to leak.
- **Against:** needs a dispatcher that reacts to assignments or column moves and hands grants to the runner, a new token type and its lifecycle. The most work, and the runner still needs some identity to receive grants. Combined with C, its per-task token is adopted for each run (see Tokens).

### E. Runner inside the API process

Run the agent as a server-side worker, like the scheduler, acting internally as the agent identity. No bearer token exists to leak.

- **For:** no credential in transit; uses ADR-007 keys directly.
- **Against:** model latency, retries and cost run inside the API server; the firm cannot run or swap its own runner. Still needs C's identity and permission rules. Worth revisiting if self-hosted firms want a built-in agent.

## Comparison

| | Attribution | Least privilege | Leak impact | Work |
|---|---|---|---|---|
| A. Person's token | Person | None | Whole tenant as that person | None |
| B. Scoped tokens | Person | Per scope | Scoped, but owner's matters | Medium, every handler |
| **C. Agent members** | **Agent** | **Assigned tasks only** | **Assigned tasks only** | **Medium** |
| D. Task grants | Agent | One task | One task, short-lived | High |
| E. In-process | Agent | As C | No bearer token | Medium, plus ops |

## Decision

Adopt **C, agent members**, with D's per-task tokens for each run (section "Tokens" below). E stays open for a built-in agent.

Decided by the product owner on 2026-12-03:

1. **Option:** C, agent members.
2. **Agents** are created and revoked by owners and admins.
3. **Read rule:** limited. An agent reads only tasks assigned to it.
4. **Documents:** limited. An agent reads only documents on the assigned task's matter.
7. **Kill switch:** an owner can pause all agents in a tenant at once. Paused agents can't claim work, and their open run tokens stop working.

Accepted on 2026-12-03 as well, following Multica's design:

5. **Tokens:** a claim-only runner credential plus per-run tokens (below).
6. **Finding work:** 30-second claim polling (below).
8. **Column handoffs:** per-column triggers (below).

### Tokens (decision 5)

Two tiers, following Multica (`multica-ai/multica`, task-scoped `mat_` tokens):

- **Runner credential.** A long-lived token for the runner process, at most 90 days, that can only claim work, report progress and send heartbeats. It reads no matter data.
- **Run token.** When the runner claims a task, the API mints a token bound to that agent and that task. It can read the task, its matter and the matter's documents, and submit drafts or move the task as the column handoff allows. It expires when the run ends, or after 24 hours at most. The runner passes only this token to the model process, never its own credential.

Any request made with a run token is treated as the agent, whatever headers it sends. So a model that leaks or misuses its token reaches one task for at most a day.

### Finding work (decision 6)

The runner calls a claim endpoint every 30 seconds and receives any queued runs with their run tokens. A push signal (Server-Sent Events or WebSocket) can cut the wait later; polling stays as the fallback, as in Multica.

### Column handoffs (decision 8)

Each column on a board can have a **handoff**:

- **Handler:** none, a member, or an agent.
- **Instructions:** text the agent's run receives, for example "Draft the lease issue list from the attached lease."
- **Next column:** where the task goes when the handler finishes.
- **Back column:** where the task goes if the handler sends it back.

When a task enters a column whose handler is an agent, the API assigns the task to the agent and queues a run. The run submits a draft. For legal work the next column is usually a review column, where #211's rules apply: a lawyer approves (the task moves on) or requests changes (the task goes back, and the agent can run again). A member handler only assigns the task. Agents never decide reviews; that stays limited to signed-in people.

Handoffs are recorded in task history like any other change, as the agent or the person who moved the task.

## Consequences

- New `agent` role. Role checks reject it everywhere except the task, draft and read endpoints above.
- Agent members are listed separately in Settings → Users and can't sign in.
- Task history and the board show the agent's name for its changes.
- New tables for run tokens and queued runs; new claim endpoint; column handoff settings in the board's column dialog.
- Personal tokens stay as they are; #212's deferred gaps (token-minted tokens, no scopes) are unchanged and tracked separately.
- The transition plan's decision 9 is closed by this ADR.
