# API Reference

Complete API reference for Linchpin. Interactive documentation available at `/swagger/` when running the server.

## Base URL

```
http://localhost:8080/api/v1
```

Operational endpoints are mounted outside the versioned `/api/v1` prefix:

```http
GET /health
GET /api/demo/status?user=1
POST /api/demo/reset
POST /api/demo/reset?user=1
```

`/health` returns plain text `OK`. The demo endpoints are available only when demo mode is enabled and require the `X-Demo-Secret` header. `GET /api/demo/status` requires a `user` query parameter. `POST /api/demo/reset` resets all demo users unless `user` is set to a specific demo user number.

## Workspace add-ons

```http
GET /tenants/{tenantId}/modules
PUT /tenants/{tenantId}/modules/{moduleId}
```

The list reports the installed modules and the workspace's enabled, read and write access. Owners and administrators send `{"enabled":true}` to enable a purchased module or `{"enabled":false}` to disable it. Activation returns 204, 403 when the workspace lacks a grant, or 503 when the licensing authority is unavailable.

Each module entry has `unlock: true` only where email unlock can run for that module: self-hosted, licensing configured, and the assistant installed. Unlocked means `access.enabled` is true.

Each paid module entry has `activate: true` only where it can be activated with a code: self-hosted and not the public demo.

```http
POST /tenants/{tenantId}/modules/{moduleId}/activate
```

Activates a paid module such as Finance with a code bought from the licensing service, then enables it. Takes `{"code":"K7Q2M-9XWFD-3HTRP-B6YNC"}`; case, spaces and dashes are ignored. Owners and administrators only, interactive sessions only (API tokens get 403). Self-hosted installs only; hosted and public demo installs get 404. It works while the module is read-only after its paid period ended, so a workspace can renew. Returns 204 when the module is active. Status mapping: 400 malformed code or the assistant (which uses email unlock), 403 code not valid (unknown, cancelled, used elsewhere or for another module), 404 module not installed, 409 the workspace is activated on another installation, 429 too many attempts, 503 licensing service unavailable. The server never logs or echoes the code.

```http
POST /tenants/{tenantId}/modules/assistant/unlock/start
POST /tenants/{tenantId}/modules/assistant/unlock/confirm
```

Email unlock for the AI assistant. Owners and administrators only, interactive sessions only (API tokens get 403). Self-hosted installs only; hosted and public demo installs get 404. `start` takes `{"email":"..."}` and returns 202 `{"status":"code_sent"}`. `confirm` takes `{"email":"...","code":"123456"}`, verifies the receipt, stores it and enables the module, returning 204. Codes are single-use and enforced by the licensing authority. Status mapping: 400 bad input, 403 bad or used code, 429 rate limited, 502 send failed, 503 email not configured on the authority. The server never logs the email address.

### Finance operator routes (EE)

The routes below use the workspace's finance entitlement and the signed-in member's live permissions.

Finance writes need `create_entries` (owner, admin, accountant). Ledger-final actions need `approve_entries` (owner and admin only), so an accountant can prepare work but an owner or admin finalizes it:

- `POST .../journal-entries/{id}/post` and `.../void`
- `POST .../journal-entry-templates/{id}/apply`, `.../{id}/generate` and `.../generate-due` when the body sets `"post":true` (drafts need only `create_entries`)
- `POST .../expenses/{id}/approve` and `.../post`
- `POST .../bank-reconciliations/{id}/complete`
- `POST .../periods/close` and `.../periods/reopen`
- `POST .../ledger/backfill` with `{"apply":true}`

A member without `approve_entries` gets 403. Drafts, invoices, payments, quotes, imports, matching, categorization and asset depreciation keep `create_entries`.

```http
GET /tenants/{tenantID}/modules/finance/ledger-checks
POST /tenants/{tenantID}/modules/finance/ledger/backfill
POST /tenants/{tenantID}/modules/finance/bank-accounts/{accountID}/import
```

Ledger checks require report access. The response includes reconciled totals and findings. A report containing restricted financial data returns 403.

Owners and administrators can preview historical postings with `{"apply":false}` (manage settings) and apply them with `{"apply":true}` (manage settings and `approve_entries`). The response gives invoice and payment counts (`would_post`, `posted`, `skipped`). A preview counts eligible visible records. Applying posts on the original dates and enforces ordinary ledger validation. Closed periods and documents with an existing unlinked journal entry are skipped. A posting failure rolls back the entire request. Repeating a successful request skips documents that already have linked entries.

Bank import accepts the existing JSON row request or one multipart file named `file` of up to 10 MiB. Multipart supports generic CSV, OFX/QFX and camt.053. Optional query parameters are `format` (default `auto`), `dry_run` (default `false`), `skip_duplicates` (default `true`) and `all_or_nothing` (default `true`). The response includes row errors and a `committed` flag. A preview returns row outcomes without inserting transactions.

### Expense receipts (EE)

```http
GET /tenants/{tenantID}/modules/finance/expenses/{expenseID}/receipts
POST /tenants/{tenantID}/modules/finance/expenses/{expenseID}/receipts
DELETE /tenants/{tenantID}/modules/finance/expenses/{expenseID}/receipts/{documentID}
```

A receipt links an existing core document to an expense. Listing needs report permission; attaching and detaching need entry permission. `POST` takes `{"document_id":"..."}` and returns `201` with the receipt (`expense_id`, `document_id`, `matter_id`, `file_name`, `linked_by`, `linked_at`). Download the file through the core route `GET /tenants/{tenantID}/files/{documentID}/download`.

The document must be active and belong to a matter the caller can write, as for journal evidence. It does not need review approval. A missing document, a document in another workspace, a task document and a document on a matter the caller cannot access all return the same `404`. Linking a document twice returns `409`.

Receipts can be attached in any status. Once an expense is posted, detaching returns `409`: the receipts are the posted entry's support.

Approving an expense with `requires_receipt` set returns `409` until it has at least one receipt whose document is still `ACTIVE`. New expenses require a receipt unless the request sets `requires_receipt` to `false`.

If an expense has a receipt on a matter the caller cannot see, the expense is left out of `GET /expenses`, and the expense, its receipts and its actions return `404`. Its posted journal entry carries the receipt's matter, so ledger reports and the cash forecast treat it as a restricted entry and refuse with `403`.

### Financial reports (EE)

Use `GET /tenants/{tenantID}/modules/finance/reports/{report}` with report permission. For `aged-receivables`, `aged-payables`, `balance-sheet` and `trial-balance`, supply `as_of_date`. For `cash-flow`, `general-ledger` and `income-statement`, supply inclusive `start_date` and `end_date`. Dates use YYYY-MM-DD. General ledger also accepts `account_id`.

`GET /tenants/{tenantID}/modules/finance/dashboard` (report permission) returns the firm Finance dashboard through one cutoff: `as_of_date`, or today in the firm's timezone (UTC when unset). It covers the 12 calendar months ending with the cutoff's month; the current month is marked `partial` and ends at the cutoff. Cards (cash, receivables, overdue receivables, payables, month-to-date net income) and each month's revenue, expenses, net income and net cash use the aging, income statement and cash-flow reports for the same dates. `top_customers` lists up to five customers by revenue posted by their sales invoices less credit notes over the 12 months. `recent_activity` lists the ten latest posted entries by date, entry number and ID. The dashboard has six sections: `income` (monthly revenue, expenses and net income, and month-to-date net income), `cash` (monthly net cash and the cash card), `receivables` (receivables and overdue receivables), `payables`, `top_customers` and `recent_activity`. If a section would include an entry on a matter the caller can't see, that section's fields are `null` and its name is listed in `restricted`; the other sections are returned as usual. `restricted` is `[]` when nothing is withheld.

`GET /tenants/{tenantID}/modules/finance/reports/cash-forecast` (report permission) returns a 13-week cash forecast in base currency from the cutoff (`as_of_date`, or the firm's today). Week *n* covers cutoff+7(n−1)+1 through cutoff+7n. `opening_cash` is the cash-flow report's closing cash at the cutoff.

- Booked: the receivables and payables open in aging at the cutoff, placed in the week of their due date. Overdue amounts fall in week 1; amounts due after week 13 are in `beyond_horizon`. `receivables` and `payables` show that `within_horizon + beyond_horizon` equals the aging total. Week `closing_cash` rolls forward booked flows only.
- Expected business, current state (not as of the cutoff), reported in `expected_receipts`/`expected_payments` and added only to `closing_with_expected`:
  - A scheduled recurring template's runs, issued on each run date and due `payment_terms_days` later. An overdue template catches up one run a day from the cutoff, as the scheduler does. No run is issued after `end_date`. A run's amount is computed from the template lines at its exchange rate, with each line's tax code at its rate on the run's issue date, as generation resolves it.
  - Draft invoices from a recurring template or a converted quote, at their due date. Once sent they are booked, unless issued after the cutoff.
  - Sent invoices issued after the cutoff, at their due date. Aging does not count them open at the cutoff.
- `undated`: accepted quotes not yet converted, approved expenses not yet posted, and active templates the scheduler skips or cannot generate: their matter schedule is unapproved, or a line's tax code is inactive or not usable on the document. These are listed at the template's stored rates. None has a reliable payment date, so none is placed in a week. Held templates (source not yet verified) are left out, as recurring hides them until verified.

Credit notes count negative. Add `format=table|csv|pdf|xlsx` for the report rows. If any restricted source would contribute, the whole response is refused with 403.

The default response is structured JSON. Use `format=table` for the display rows or `format=csv`, `format=pdf` or `format=xlsx` for downloads. The screen and downloads use the same rows and visibility checks. Oversized formatted results return 413. Narrow the period or filter the general ledger by account.

Aging groups outstanding balances by contact and days since the due date, in the firm's base currency. Cash flow shows opening cash, inflows, outflows and closing cash by cash account using posted ledger movements. Transfers between cash accounts appear on both accounts and net to zero across the firm.

### Contact statements and balance confirmations (EE)

With report permission, `GET /tenants/{tenantID}/modules/finance/contacts/{contactID}/statement?start_date=&end_date=` returns a contact's opening balance, dated invoices, credit notes, payments, payment reversals, credit applications and voids, running balances and closing balance, in the firm's base currency. Receivables and payables are separate sections; a contact of type `BOTH` gets both. Payables are positive when the firm owes the contact, as in aged payables. Same-day lines are ordered: documents, payments, credit applications, reversals, voids, then reference. A credit applied between two documents of the same contact nets to zero and is omitted.

`GET .../contacts/{contactID}/balance-confirmation?as_of_date=` returns the contact's receivable and payable aging buckets on that date. `GET .../reports/contact-balances?as_of_date=` lists contacts with a non-zero receivable or payable.

Opening balances use the aging on the day before `start_date`; closing balances and confirmations use the aging on `end_date` or `as_of_date`, so they equal the aging reports. Each endpoint accepts the same `format` values as the financial reports. A statement or confirmation is refused with 403 if activity on a matter the caller cannot see contributes to its opening balance, period lines or closing balance; the firm-wide list is refused if either aging report would be.

### Reporting groups (EE)

A reporting group joins two or more firms for group reports (ADR-014). Only a signed-in owner of every member firm can use a group; workspace API tokens and agent tokens get 403. The `{tenantID}` in the URL can be any of the caller's firms with Finance.

```http
GET    /tenants/{tenantID}/modules/finance/groups
POST   /tenants/{tenantID}/modules/finance/groups
GET    /tenants/{tenantID}/modules/finance/groups/{groupID}
PUT    /tenants/{tenantID}/modules/finance/groups/{groupID}
DELETE /tenants/{tenantID}/modules/finance/groups/{groupID}
GET    /tenants/{tenantID}/modules/finance/groups/{groupID}/consolidation
PUT    /tenants/{tenantID}/modules/finance/groups/{groupID}/consolidation
GET    /tenants/{tenantID}/modules/finance/groups/{groupID}/reports/trial-balance?as_of_date=YYYY-MM-DD
GET    /tenants/{tenantID}/modules/finance/groups/{groupID}/reports/consolidated-trial-balance?as_of_date=YYYY-MM-DD[&start_date=YYYY-MM-DD][&format=...]
GET    /tenants/{tenantID}/modules/finance/groups/{groupID}/reports/consolidated-balance-sheet?as_of_date=YYYY-MM-DD[&start_date=YYYY-MM-DD][&format=...]
GET    /tenants/{tenantID}/modules/finance/groups/{groupID}/reports/consolidated-income-statement?start_date=YYYY-MM-DD&end_date=YYYY-MM-DD[&format=...]
```

`POST` takes `{"name":"...","reporting_currency":"CAD","firm_ids":["...","..."]}` (2 to 50 distinct firms). `PUT` takes `name`, `firm_ids` or both; `firm_ids` replaces the members. The list returns only groups where the caller is now an owner of every member firm. Each check runs live on every firm: the firm and the membership are active, the role is owner, and Finance is enabled. Writes hold the same row locks as ledger writes, so a revocation waits for them. A missing group, an unknown firm or failure of any check in any firm returns the same 403 `Reporting group unavailable`, which names no firm. Invalid input returns 400.

The group trial balance returns each firm's own trial balance at the cutoff, read in one snapshot with each firm's report rules, plus `combined`: balances added by account code and type and netted to one side. Its `basis` is `combined`. It is not consolidated: there are no eliminations or currency translation. `combined` is `null` when the firms' base currencies differ. If any firm's report would be refused, for example because of a restricted source, the whole report returns 403. Each report writes an audit event (`finance.group-report`) in every member firm, with the user, group, report and cutoff and no amounts.

`PUT .../consolidation` replaces group-owned consolidation configuration: the supported perimeter flag, account and contact maps, intercompany account maps and dated closing/average/historical translation rates. It runs through the group owner lock and validates account and contact IDs in their member-firm schemas; invalid references return 400 without naming a firm.

The three consolidated statements follow the rules in [ADR-014 "Implementation"](adr-014-group-financial-reporting.md#implementation-77-first-version). The trial balance and balance sheet run from `start_date` (default 1 January of the `as_of_date` year) to `as_of_date`; the income statement runs from `start_date` to `end_date`. Each firm's source column is that firm's own trial balance and income statement, run in one snapshot with the caller as actor, so a firm report that would be refused refuses the group report (403, naming no firm). Each row carries `source` and `translated` per firm ID, `elimination`, `adjustment` and `consolidated`; a cell is `null` when its rate is missing. Asset and liability accounts translate at the closing rate dated the end, revenue and expense at the average rate dated the end, and equity and opening retained earnings at the historical rate dated the day before the start, matched exactly. Each firm's translation difference is its own `cta` row. The response lists `firms` (with links to their source reports), `rates` (type, date, value, source, rate ID or `missing_rate`), `intercompany_pairs` (`matched`, `unmatched`, `unbalanced` or `missing_rate`), `eliminations` (firm, account, counterparty firm, amount and mapping), `adjustments` and `issues`. `status` is `consolidated` only with no issues; otherwise it is `draft`. A group flagged as an unsupported structure returns 400. `format` accepts `json` (default), `table`, `csv`, `xlsx` and `pdf`; downloads have the same `Content-Disposition` and `Cache-Control: private, no-store` as the per-firm reports. Each request writes one `finance.group-report` audit event in every member firm with the report, period and format, and no amounts.

### Bank reconciliation drafts (EE)

Use `GET /tenants/{tenantID}/modules/finance/bank-reconciliations/{id}?preview=true` to review an open statement and its outstanding ledger lines. Use `PUT` on the same resource to correct its statement date, opening balance and closing balance before completion. Supply the original `bank_account_id`. A later statement starts after the last completed statement and uses its closing balance as the opening balance.

`GET` on a completed reconciliation returns the proof frozen at completion. `proof_review` is `CURRENT` when the live ledger still matches it, `CHANGED` after a later difference (a backdated bank GL entry, a changed allocation or matched source, an edited statement row or journal description), and `UNVERIFIED` for statements completed before proofs were fingerprinted. It returns 403 only when the viewer cannot see a source frozen into the proof: a statement row, its matched journal or payment allocations, or a bank GL line summed into the ledger balance. Statements completed before sources were recorded are shown only to viewers who can see every matter.

## Workspace agent members

```http
GET /tenants/{tenantId}/agent-members
POST /tenants/{tenantId}/agent-members
PATCH /tenants/{tenantId}/agent-members/{agentId}
DELETE /tenants/{tenantId}/agent-members/{agentId}
PUT /tenants/{tenantId}/agent-members/pause
```

Owners and admins can list, create, rename and revoke non-login agent members. Create and rename accept `{"name":"Drafting agent"}`. The list returns `paused` and an `agents` array with `id`, `name` and `revoked`. Revocation preserves attribution on earlier tasks. Only the owner may change the workspace pause switch with `{"paused":true}` or `{"paused":false}`.

### Runner credentials and runs

```http
GET /tenants/{tenantId}/agent-members/{agentId}/runner-credentials
POST /tenants/{tenantId}/agent-members/{agentId}/runner-credentials
DELETE /tenants/{tenantId}/agent-members/{agentId}/runner-credentials/{credentialId}
GET /tenants/{tenantId}/agent-members/{agentId}/runs
POST /agent-runs/claim
PATCH /agent-runs/{runId}
```

An owner or admin can issue a runner credential in Team settings or through the API. The issue response includes the secret once. The credential expires within 90 days. The list and recent runs endpoints return metadata.

The runner polls the claim endpoint every 30 seconds using its runner credential. An empty queue returns 204. A claim returns the run ID, task ID, instructions, expiry and a task-bound token. The runner uses its own credential to send an empty JSON object as a heartbeat or report `progress` and `status` (`claimed`, `finished`, `failed` or `cancelled`). The model receives only the task-bound token. That token expires when the run ends or after 24 hours, whichever comes first.

### Assigned task access

```http
GET /agent-work/{taskId}
GET /agent-work/{taskId}/documents/{documentId}
POST /agent-work/{taskId}/generate-draft
POST /agent-work/{taskId}/drafts
PATCH /agent-work/{taskId}/column
```

These routes require a run credential bound to the agent, tenant and requested task. The API rechecks assignment, membership and the workspace pause switch on each request. Its file list includes active files attached or explicitly shared to the bound task or its matter. Removing the last qualifying share revokes subsequent downloads. Personal session and API tokens receive 403. A move accepts `{"column_id":"<uuid>"}`. Draft submission accepts `expected_version`, `body` and `source_refs`. The verified run supplies the review, approval and changes columns. Only eligible signed-in people can approve a draft or request changes.

## Workspace files

```http
GET /tenants/{tenantId}/files
POST /tenants/{tenantId}/files
GET /tenants/{tenantId}/files/{fileId}/download
POST /tenants/{tenantId}/files/{fileId}/shares
DELETE /tenants/{tenantId}/files/{fileId}/shares/{scope}/{scopeId}
```

List files in the selected workspace. To list a single destination, pass both `scope` (`matter` or `task`) and `scope_id` (the record UUID). Each result includes `id`, `file_name`, `content_type`, `file_size`, `created_at`, `can_share` and `scopes`. Each visible scope includes its type, ID and name. A scope with `can_unshare: true` is a reference the caller can remove. Listing and downloading require current access to at least one destination.

Upload one file per multipart request using the fields `file`, `scope` and `scope_id`. The file size limit is 10 MiB. A successful upload returns 201 and its metadata. Downloads use attachment disposition and private, non-cacheable responses.

To share an existing file, display the destination and audience to the user, then submit the explicit confirmation:

```json
{"scope":"matter","scope_id":"<matter UUID>","confirmed":true}
```

A successful share returns updated file metadata and creates a reference to the existing bytes. Removing a secondary reference returns 204 and preserves the original. To add or remove a reference, the caller needs write access to both the original and the destination. A person with access only through a reference can download the file. Viewers cannot write.

The reference runner sends an empty POST to `generate-draft` using the claimed run token. Draft generation needs the private assistant module: without it, or when the module is not enabled for the workspace, the endpoint returns `404`. Linchpin checks the run, loads the run instructions and authorized files, passes them to the module, resolves the workspace provider for the module's model call after checking its data-sharing acknowledgement, and audits the provider call. After the call it checks the run and files again. It returns `body` and `source_refs` for versioned submission. Each run permits two generation attempts. The input supports up to 64 files and 8 MiB total. Text is sent as text, images and binary documents use the configured provider’s OpenAI-compatible attachment support. Public providers require HTTPS. For a private provider the operator can pin the exact base URL with `AI_TRUSTED_PROVIDER_URL`. Private HTTP sends credentials and content over the configured network in cleartext. Pinning grants network access only. The workspace must still supply its own endpoint, model, key and data-sharing acknowledgement. Provider errors are returned without matter content or secrets.

## AI Chat

Send a natural-language request to the Workspace Guide. Core serves only the Guide; the Matter Assistant, Product Feedback, saved conversations and attachments come from the private assistant module under its own routes. The endpoint may return an optional action hint for frontend navigation or other supported UI actions.

```http
POST /tenants/{tenantId}/ai/chat
Content-Type: application/json
Authorization: Bearer <access-token>

{
  "agent": "guide",
  "message": "Where do I invite a team member?",
  "history": [],
  "page_context": "dashboard"
}
```

The endpoint returns a JSON chat reply. Each turn runs on the provider and model assigned to the selected agent (see [Agent model assignments](#agent-model-assignments)). It returns `503` when the provider key store is not configured, and `409` with a message when the agent has no assignment or its provider is not configured or acknowledged. Nothing is sent to a model in those cases. On OpenRouter, a model with no provider that meets the [privacy routing](#openrouter) returns `409` with `No provider for this model meets the privacy settings; choose another model`; a streamed turn sends the same text in its `error` event.

Requests are validated before any model call:

- `agent` must be `guide` or omitted. Other agent IDs return `403`. Chat requires a signed-in JWT access token, and the Guide must be enabled and available in the workspace.
- History messages may not carry `attachments` (`400`).
- `model` is ignored. The model comes from the agent's assignment, so a client cannot choose a model.
- `history` may hold at most 20 messages, each with role `user` or `assistant` only. `system` and `tool` messages return `400`.
- `message` and each history message may be at most 8000 characters. Bodies over 256 KiB return `413`.

Within one request the Guide may call its `navigate` tool for up to 4 rounds. If it reaches that limit it answers without further tool calls, and the reply text ends with a note that the request needed too many steps and may be incomplete.If several `navigate` calls are made, the last one is returned.

### Workspace agent roster

`GET /tenants/{tenantId}` includes `chat_agents`, a list of agent IDs, names, descriptions, starter prompts, and `enabled` and `available` flags. `enabled` is the workspace decision. `available` reflects installation configuration: the Guide needs the provider key store, and the other agents need the assistant module installed and enabled. New workspaces use the installation defaults, with the agents enabled.

Owners and admins can update a single entry with `PUT /tenants/{tenantId}` and a standalone body such as `{"chat_agent":{"id":"guide","enabled":false}}`.

### Streaming replies

Send `Accept: text/event-stream` to receive the reply as server-sent events instead of one JSON object. Without that header the response is the JSON reply described above.

Validation runs before the stream starts, so a rejected request still gets a normal JSON `400` or `413` (and `501` when the agent is not configured). Once the stream has started the status is `200` and the stream carries these events:

| Event | Data | Meaning |
|-------|------|---------|
| `delta` | `{"text": "..."}` | Next fragment of reply text. Zero or more, in order. |
| `done` | the JSON chat reply: `{"text", "navigate"?}` | The turn finished. Ends the stream. |
| `error` | `{"message": "..."}` | The model call failed or timed out. Ends the stream. The message is safe to show to the user. |

```text
event: delta
data: {"text":"You have "}

event: delta
data: {"text":"3 tasks due this week."}

event: done
data: {"text":"You have 3 tasks due this week.","navigate":{"path":"/boards","label":"Boards"}}
```

Tool rounds run between model calls, so a stream may pause while the assistant looks up data. `done.text` is the authoritative reply text: a model can emit short text alongside a tool call, and that text may appear in `delta` events without being part of the final reply. Clients should replace the streamed text with `done.text`.

Closing the connection cancels the model request. The turn is bounded by the server request timeout.

### Matter Assistant Finance mode

An owner or admin can set `{"finance_assistant_provider":true}` or `false` in a standalone authenticated `PUT /tenants/{tenantId}` request from an interactive session. The workspace defaults to off. `GET /tenants/{tenantId}` reports the current consent. Enabling it allows the assigned Matter Assistant provider to receive Finance mode prompts and requested invoice summaries.

Send `{"agent":"matter","finance_context":true,"message":"…","history":[]}` to `POST /tenants/{tenantId}/modules/assistant/chat`. Finance turns reject attachments, page context, prior history and conversation IDs. The reply has `Cache-Control: private, no-store` and the assistant never saves the turn. With SSE, only the final `done` event carries the answer. The host requires live workspace membership, report access, assistant and finance module access, and finance provider opt-in. The read-only `get_invoice` tool requires an invoice UUID supplied in the current message and returns invoice number, status, due date, currency and total for a visible invoice. Hidden and missing invoices produce the same tool result. Revocation takes effect before subsequent model calls. The provider may already have received data from calls sent before revocation.

A reply may include a `journal_proposal` with `entry_date`, `description`, `reference` and proposed `lines` (each with `account_code`, `debit`, and `credit`). The journal editor lets the user review and edit these fields. Saving uses the standard journal create endpoint and produces a draft. Posting uses the separate standard post endpoint, which needs `approve_entries`; the assistant never posts.



All endpoints (except `/auth/*`, `/invitations/*`, and demo reset/status endpoints when enabled) require a Bearer token:

```bash
curl -H "Authorization: Bearer <access_token-or-api-token>" \
     https://api.example.com/api/v1/me
```

Bearer auth supports two token types:

- JWT access tokens from `/auth/login` and `/auth/refresh`
- tenant-scoped API tokens created under `/tenants/{tenantId}/api-tokens`

Refresh tokens are accepted only by `/auth/refresh`; they cannot authorize API requests. Access tokens cannot be used as refresh tokens. Suspended tenant memberships cannot use tenant endpoints, and tenant-scoped API tokens stop validating while their owning membership is suspended.

### Register

Create a new user account.

When the API runs with `SIGNUP_FIRST_USER_ONLY=true` (the self-hosted template sets it), only the first account can register. Once any user exists, this returns `403 Forbidden` and further users join through tenant invitations. The same setting limits the installation to one firm (see [Create Tenant](#create-tenant)). The public demo (`DEMO_PUBLIC=true`) always returns `403`.

```http
POST /auth/register
Content-Type: application/json

{
  "email": "user@example.com",
  "password": "securepassword",
  "name": "John Doe"
}
```

**Response (201 Created):**

```json
{
  "id": "uuid",
  "email": "user@example.com",
  "name": "John Doe"
}
```

**First-owner mode (optional `firm_name`):** On self-hosted installs with `SIGNUP_FIRST_USER_ONLY=true` and `DEMO_PUBLIC` not enabled, send a non-empty `firm_name` to create the first owner and the firm atomically:

```json
{
  "email": "owner@example.com",
  "password": "securepassword",
  "name": "Owner",
  "firm_name": "Acme Law"
}
```

**Response (201 Created):** the same fields plus `tenant`. Password hashes are never returned.

```json
{
  "id": "uuid",
  "email": "owner@example.com",
  "name": "Owner",
  "tenant": { "id": "uuid", "slug": "acme-law", "onboarding_completed": false }
}
```

- The slug is derived server-side from `firm_name`. Non-ASCII names with no ASCII letters or digits fall back to `firm-<8 chars of tenant id>`.
- Omitting `firm_name` keeps the original owner-only response. `"firm_name": null` is treated as absent.
- `firm_name` present but blank returns 400. `firm_name` longer than 120 characters returns 400. `firm_name` outside first-user-only mode returns 400 and writes nothing.
- An installation that already has a user returns 403. One that already has a firm, even one with no users, returns 409.
- Validation failures return 400 with a user-facing reason. Unexpected server errors return a generic 500 with no internal detail.


### Registration Status

Report whether self-service sign-up is open. The login page uses it to show the sign-up form, or "Create owner account" on a fresh self-hosted install.

```http
GET /auth/registration
```

**Response (200 OK):**

```json
{
  "open": true,
  "first_user": true
}
```

`first_user` is `true` only in `SIGNUP_FIRST_USER_ONLY` mode while no account exists.

### Login

Authenticate and receive JWT tokens.

```http
POST /auth/login
Content-Type: application/json

{
  "email": "user@example.com",
  "password": "securepassword",
  "tenant_id": "uuid"  // Optional: login directly to a tenant
}
```

**Response (200 OK):**

```json
{
  "access_token": "eyJhbGc...",
  "refresh_token": "eyJhbGc...",
  "token_type": "Bearer",
  "expires_in": 900,
  "user": {
    "id": "uuid",
    "email": "user@example.com",
    "name": "John Doe"
  }
}
```

### Refresh Token

Exchange a refresh token for a new access token. The token must be a JWT refresh token issued by `/auth/login`; access tokens are rejected here.

```http
POST /auth/refresh
Content-Type: application/json

{
  "refresh_token": "eyJhbGc...",
  "tenant_id": "uuid"  // Optional: switch tenant context
}
```

The response includes a replacement `refresh_token`; store the new refresh token and discard the old one.

### Logout

Revoke a refresh token session.

```http
POST /auth/logout
Content-Type: application/json

{
  "refresh_token": "eyJhbGc..."
}
```

### Change Password

Change the authenticated user's password. The current password must match, the new password must be at least 8 characters, and active refresh-token sessions are revoked after a successful change.

```http
PUT /auth/password
Authorization: Bearer <access-token-or-api-token>
Content-Type: application/json

{
  "current_password": "old-password",
  "new_password": "new-password"
}
```

### Password Reset

Request a one-time password reset token. The endpoint returns the same accepted response whether the account exists or not. Token issuance is throttled for repeated active-account requests. In production, configure `PASSWORD_RESET_BASE_URL` plus `PASSWORD_RESET_SMTP_*` settings to send the token by email; `PASSWORD_RESET_EXPOSE_TOKEN=true` is intended only for local/development automation.

```http
POST /auth/password-reset/request
Content-Type: application/json

{
  "email": "user@example.com"
}
```

Confirm the reset with the one-time token and a new password. The token must be unused and unexpired, the new password must be at least 8 characters, and active refresh-token sessions are revoked after a successful reset.

```http
POST /auth/password-reset/confirm
Content-Type: application/json

{
  "token": "reset-token",
  "new_password": "new-password"
}
```

### Auth Sessions

List and revoke refresh-token sessions for the authenticated user.

```http
GET /auth/sessions
Authorization: Bearer <access-token-or-api-token>
```

Pass `include_inactive=true` to include revoked and expired sessions.

```http
DELETE /auth/sessions/{sessionID}
Authorization: Bearer <access-token-or-api-token>
```

Use the collection delete endpoint to revoke every active refresh-token session for the authenticated user.

```http
DELETE /auth/sessions
Authorization: Bearer <access-token-or-api-token>
```

### Security Events

List recent auth security audit events where the authenticated user is the actor or target.

```http
GET /auth/security-events?limit=50
Authorization: Bearer <access-token-or-api-token>
```

### Passkeys

Passkeys are optional. Password sign-in, reset, refresh and logout are unchanged, and a person can use either method. Passkeys are enabled only when the server sets `WEBAUTHN_RP_ID` (the registrable domain, for example `example.com`) and `WEBAUTHN_RP_ORIGINS` (a comma-separated list of exact browser origins inside that domain, for example `https://app.example.com`; `https` is required in production). `WEBAUTHN_RP_DISPLAY_NAME` is optional and defaults to `Linchpin`. Without that configuration every passkey endpoint returns `503`. When the frontend and API are served from different hosts, list the frontend's origin; the API host does not need to be an origin.

Every ceremony has two steps. `begin` returns WebAuthn `options` for `navigator.credentials.create()` / `get()` and an opaque `ceremony` token. The browser that started the ceremony must send that token back to `finish`. Ceremonies are stored server-side, expire after five minutes, are bound to their purpose (enrollment or sign-in) and, for enrollment, to the signed-in user, and can be finished only once. Passkeys must be discoverable and must use user verification (PIN or biometric). No attestation is requested.

Sign in with a passkey. No email is needed: the authenticator chooses the account. A successful `finish` returns exactly the same response as `POST /auth/login`, with the same account, tenant membership and suspension checks, and creates an ordinary refresh session. Pass `tenant_id` to select a tenant. These endpoints have their own per-IP rate limit. A failed check returns `401` without saying why.

```http
POST /auth/passkeys/login/begin
```

```http
POST /auth/passkeys/login/finish
Content-Type: application/json

{
  "ceremony": "<ceremony-token-from-begin>",
  "credential": { "id": "...", "rawId": "...", "type": "public-key", "response": { ... } },
  "tenant_id": "uuid"  // Optional
}
```

Manage your own passkeys. These endpoints accept only a personal sign-in session. API tokens get `403`. Enrolling and removing a passkey require the current password. A wrong password returns `403` (not `401`, because the session is still valid) and counts toward the sign-in lockout. A failed enrollment check returns `400`. Each person can have up to 20 passkeys. The list contains only display metadata, never key material. Removing a passkey that is not yours returns `404`.

```http
GET /me/passkeys
Authorization: Bearer <access-token>
```

```http
POST /me/passkeys/register/begin
Authorization: Bearer <access-token>
Content-Type: application/json

{
  "password": "current-password"
}
```

```http
POST /me/passkeys/register/finish
Authorization: Bearer <access-token>
Content-Type: application/json

{
  "ceremony": "<ceremony-token-from-begin>",
  "credential": { "id": "...", "rawId": "...", "type": "public-key", "response": { ... } },
  "label": "Work laptop"  // Optional, up to 100 characters
}
```

**Response (201 Created):**
```json
{
  "id": "uuid",
  "label": "Work laptop",
  "created_at": "2026-12-03T10:00:00Z"
}
```

```http
DELETE /me/passkeys/{passkeyId}
Authorization: Bearer <access-token>
Content-Type: application/json

{
  "password": "current-password"
}
```

Sign-ins are recorded as `login` security events with `auth_method` set to `password` or `passkey`. Enrollment and removal are recorded as `passkey_registered` and `passkey_removed`.

---

## API Tokens

Tenant-scoped API tokens are intended for CLI and automation usage. They are valid only for the tenant path they were created for, and only while the owning user's tenant membership is active.

Token management needs an interactive session (a JWT access token). An API token gets `403` on every `/api-tokens` route, including the admin routes under `/users/{userId}/api-tokens`, so a leaked token cannot create a successor that outlives its revocation. In the app, members manage their tokens under **Settings → API access**.

### List API Tokens

```http
GET /tenants/{tenantId}/api-tokens
Authorization: Bearer <jwt>
```

### Create API Token

```http
POST /tenants/{tenantId}/api-tokens
Authorization: Bearer <jwt>
Content-Type: application/json

{
  "name": "CI automation",
  "expires_at": "2026-06-01T00:00:00Z"  // Optional
}
```

**Response (201 Created):**

```json
{
  "token": "oa_...",
  "api_token": {
    "id": "uuid",
    "tenant_id": "uuid",
    "user_id": "uuid",
    "name": "CI automation",
    "token_prefix": "oa_1234abcd5678",
    "expires_at": "2026-06-01T00:00:00Z",
    "created_at": "2026-03-12T00:00:00Z"
  }
}
```

The raw `token` value is returned only once at creation time. Token creation is recorded in auth security events.

### Revoke API Token

```http
DELETE /tenants/{tenantId}/api-tokens/{tokenId}
Authorization: Bearer <jwt>
```

Revoking a token records an auth security event.

---

## Agent model assignments

Each chat agent runs on one provider entry and model that an admin assigns to it. Provider entries are `ai` (the default) and named entries `ai.<slug>`, where the slug is lowercase letters, digits, and hyphens up to 32 characters. A named entry stores a `label`, `base_url`, optional `model`, and `api_key`. There is no installation-wide fallback. An agent with no assignment returns `409`.

Only owners and admins on an interactive session may use these routes (other roles and API tokens get `403`).

```http
GET /tenants/{tenantId}/agent-models
PUT /tenants/{tenantId}/agent-models/{agentID}     {"provider": "ai.second", "model": "gpt-4.1-mini"}
DELETE /tenants/{tenantId}/agent-models/{agentID}
POST /tenants/{tenantId}/credentials/{provider}/test
```

`PUT` returns `404` for an unknown agent or provider. Assignments are audited as tenant audit events. Responses never include API keys. The test endpoint calls the provider's `/v1/models` and returns its model list or `502` without echoing the upstream reply.

`AI_TRUSTED_PROVIDER_URL` (operator setting) lets one exact base URL use plain HTTP or a private network address, for a self-hosted provider. It admits only that endpoint.

### OpenRouter

An AI provider entry (`ai` or `ai.<slug>`) whose base URL is `https://openrouter.ai/...` (host exactly `openrouter.ai`, over HTTPS) is called through the official OpenRouter Go SDK instead of the generic OpenAI-compatible client. The entry's ID does not matter; the "Connect OpenRouter" button saves it as `ai.openrouter` with base URL `https://openrouter.ai/api`. Every other base URL keeps the generic client.

- **Privacy routing is always on.** Every request asks OpenRouter for providers that do not collect data (`provider.data_collection: "deny"`) and keep zero data retention (`provider.zdr: true`). A model with no such provider fails with the message `No provider for this model meets the privacy settings; choose another model`.
- **Tool-capable models only.** The provider test lists only models whose `supported_parameters` include `tools`, at most 200, since the assistant's agents call tools.
- **No retries.** A failed call is not repeated, so a half-streamed reply or a turn that ran tools is never sent twice.
- **Attribution.** Every install sends the same `X-Title: Linchpin` and `HTTP-Referer: https://github.com/lawyerlabs/linchpin`. OpenRouter groups apps by referer in its public rankings, so an install's own address is never sent.
- **Environment.** The SDK can read `OPENROUTER_API_KEY`, `OPENROUTER_HTTP_REFERER` and `OPENROUTER_X_TITLE`. Linchpin sets the key, referer and title explicitly on every client, so those variables have no effect; the key always comes from the workspace's saved provider key.

The same destination checks as other providers apply: the call may only reach a public address.

## Provider Keys

Provider keys let Linchpin call outside services for a workspace, such as the AI assistant's endpoint or a plugin's API ([ADR-007](adr-007-tenant-credentials.md)). They are stored encrypted with a per-workspace data key wrapped by the operator master key (`CREDENTIALS_MASTER_KEY`). Without that key every route below returns `503`.

For a new installation, generate a 32-byte key with `openssl rand -base64 32` and mount the resulting file for the API process using `CREDENTIALS_MASTER_KEY_FILE`. Keep a recoverable copy in the operator's secret store separately from database backups. Restoring the encrypted rows also requires the corresponding master key. Changing the provider endpoint requires entering the provider key again. A rollback refuses to discard credentials, acknowledgements or provider call history.


Only owners and admins on an interactive session may use these routes; other roles and API tokens get `403`. Secret values are never returned: a secret field shows `last4` (for values of 12 characters or more), and non-secret fields such as `base_url` show their value.

### List Provider Keys

```http
GET /tenants/{tenantId}/credentials
Authorization: Bearer <jwt>
```

**Response (200 OK):**

```json
[
  {
    "id": "ai",
    "label": "AI assistant",
    "available": true,
    "configured": true,
    "fields": [
      {"name": "base_url", "label": "Base URL", "secret": false, "configured": true, "value": "https://llm.example.com/v1"},
      {"name": "model", "label": "Model", "secret": false, "configured": true, "value": "gpt-4.1-mini"},
      {"name": "api_key", "label": "API key", "secret": true, "configured": true, "last4": "9c1e"}
    ],
    "acknowledgement": {"acknowledged_by": "uuid", "acknowledged_at": "2026-12-03T00:00:00Z"}
  }
]
```

`available: false` marks stored values for a provider that is no longer offered, such as a removed plugin; they can still be deleted.

### Save Provider Keys

```http
PUT /tenants/{tenantId}/credentials/{provider}
Authorization: Bearer <jwt>
Content-Type: application/json

{"values": {"api_key": "sk-..."}}
```

Fields left out keep their stored values. Every required field must be set once the change is applied.

### Remove Provider Keys

```http
DELETE /tenants/{tenantId}/credentials/{provider}
Authorization: Bearer <jwt>
```

### Acknowledge Data Sharing

```http
PUT /tenants/{tenantId}/credentials/{provider}/acknowledgement
DELETE /tenants/{tenantId}/credentials/{provider}/acknowledgement
Authorization: Bearer <jwt>
```

### Connect OpenRouter

```http
POST /tenants/{tenantId}/credentials/openrouter/connect/start      {"acknowledge_data_sharing": true}
POST /tenants/{tenantId}/credentials/openrouter/connect/complete   {"code": "..."}
Authorization: Bearer <jwt>
```

Connects OpenRouter with its OAuth PKCE sign-in instead of a pasted key. The admin agrees to data sharing with OpenRouter before leaving for openrouter.ai: `start` refuses with `400` unless `acknowledge_data_sharing` is `true`, and sets no cookie. `start` returns `{"authorization_url": "https://openrouter.ai/auth?..."}` and sets a 10-minute, HttpOnly, Secure, SameSite=Lax cookie scoped to these two routes. The cookie holds the PKCE verifier, workspace, user and expiry, encrypted and authenticated (AES-256-GCM) with the workspace data key. The callback is `{Origin}/settings/api-access/openrouter/callback`, where `Origin` must be one of `ALLOWED_ORIGINS`; any other origin gets `400`. Both calls must send cookies (`credentials: "include"`).

`complete` checks the cookie (same workspace and user, not expired), clears it, exchanges the code with `https://openrouter.ai/api/v1/auth/keys` (no redirects, 15-second timeout) and saves the key as the `ai.openrouter` entry: label `OpenRouter`, `base_url` `https://openrouter.ai/api`, no model. In the same transaction it records the data-sharing acknowledgement given at start, by the same admin, with a `provider_acknowledged` audit event (`source: openrouter_oauth`). A cancelled or failed sign-in records neither. It returns that entry's provider status. A missing, expired or foreign sign-in, or a code OpenRouter refuses, returns `400` (start again); OpenRouter being unreachable returns `502`. The key is never returned or logged. An admin still picks a model before agents can use it.

Linchpin is not an intermediary for OpenRouter traffic: the workspace's own Linchpin server calls OpenRouter directly with the workspace's key, and OpenRouter bills that account. No Lawyer Labs service relays prompts, replies or keys.

Credentials are released for an outbound call only while an acknowledgement exists. Each release or refusal adds a row to `provider_call_audit` (tenant, user, provider, feature, outcome) with no prompt or document content. Saving, removing and acknowledging are recorded as tenant audit events.

---

## User Endpoints

### Get Current User

```http
GET /me
Authorization: Bearer <token>
```

**Response:**

```json
{
  "id": "uuid",
  "email": "user@example.com",
  "name": "John Doe",
  "phone": "+1 416 555 0100",
  "jurisdiction": "ON",
  "license_type": "lawyer",
  "license_number": "12345A",
  "is_instance_operator": false,
  "created_at": "2025-01-01T00:00:00Z"
}
```

### Update Current User

```http
PUT /me
Authorization: Bearer <token>
Content-Type: application/json

{
  "name": "John Doe",
  "phone": "+1 416 555 0100",
  "jurisdiction": "ON",
  "license_type": "lawyer",
  "license_number": "12345A"
}
```

Every field is optional; omitted fields are unchanged and the response matches `GET /me`. These details belong to the person, not the firm.

- `name`: 1 to 255 characters.
- `phone`: up to 50 characters; an empty string clears it.
- `jurisdiction`: two- or three-letter code such as `ON`; an empty string clears it.
- `license_type`: `none`, `lawyer` or `paralegal`. Setting `none` clears `license_number`.
- `license_number`: up to 20 letters, digits or hyphens, stored upper-case. Needs a `license_type` of `lawyer` or `paralegal`.

Invalid values return `400`.

### List User's Tenants

```http
GET /me/tenants
Authorization: Bearer <token>
```

**Response:**

```json
[
  {
    "tenant": {
      "id": "uuid",
      "name": "My Company",
      "slug": "my-company"
    },
    "role": "owner",
    "is_default": true
  }
]
```

---

## Tenant Endpoints

### Create Tenant

```http
POST /tenants
Authorization: Bearer <token>
Content-Type: application/json

{
  "name": "Acme Corp",
  "slug": "acme-corp",
  "settings": {
    "default_currency": "CAD",
    "country_code": "EE",
    "timezone": "America/Toronto"
  }
}
```

With `SIGNUP_FIRST_USER_ONLY=true` (the self-hosted template), an installation holds one firm: the first user creates it, and any later create returns `409 Conflict`. Staff join it by invitation.

### Get Tenant

```http
GET /tenants/{tenantId}
Authorization: Bearer <token>
```

The core API is practice-only. It has no ledger, invoice, payment, banking, tax or report routes. Tenant outbound webhooks return later (#383).

### Update Tenant

```http
PUT /tenants/{tenantId}
Authorization: Bearer <token>
Content-Type: application/json

{
  "name": "Acme Corp",
  "settings": {
    "email": "office@acme.example"
  }
}
```

Practice profile settings are available in every deployment mode, including practice-only, and are also accepted in `settings` on `POST /tenants`:

```json
{
  "settings": {
    "firm_type": "law",
    "province": "ON",
    "firm_size": "2-5",
    "practice_areas": [
      { "code": "10", "name": "Corporate & Commercial" },
      { "code": "20", "name": "Dispute Resolution" }
    ],
    "primary_practice_area": "10",
    "clients_served": ["businesses"],
    "practice_description": "Corporate and commercial work for owner-managed businesses.",
    "matter_label": "File",
    "matter_label_plural": "Files"
  }
}
```

- `firm_type`: `law`, `paralegal`, `consulting` or `other`.
- `firm_size`: `solo`, `2-5`, `6-15` or `16+`.
- `province`: two-letter code.
- `practice_areas`: the firm's own numbered list, at most 50 entries. Each `code` is two digits and unique; each `name` is 1 to 60 characters. Sending a non-empty list replaces the whole list; an empty list leaves it unchanged. The suggested starter list is 00 Firm / Internal, 10 Corporate & Commercial, 15 Employment, 20 Dispute Resolution, 30 Criminal, 40 Family, 50 Wills, Estates & Elder Law, 60 Administrative & Tribunals, 70 Real Estate.
- `primary_practice_area`: the `code` of one of `practice_areas`.
- `clients_served`: any of `individuals`, `businesses`, `nonprofits`, `government`.
- `practice_description`: up to 2000 characters. It is sent to the workspace AI provider with each agent draft request as context on the firm's work.
- `matter_label`, `matter_label_plural`: up to 40 characters each.

Omitted fields are left unchanged. For most fields, an empty string is also left unchanged. Exception: `matter_label`, `matter_label_plural`, and `practice_description` are cleared (set to empty) when the request explicitly sends `""`. Invalid values return `400`.

`period_lock_date` is returned on tenant reads, but it is no longer mutable through the generic tenant settings endpoint. Use the explicit period close/reopen endpoints below so changes are audited.

### Complete Onboarding

```http
POST /tenants/{tenantId}/complete-onboarding
Authorization: Bearer <token>
```

## Contacts

### List Contacts

```http
GET /tenants/{tenantId}/contacts
Authorization: Bearer <token>
```

**Query Parameters:**

- `type` (string): `CUSTOMER`, `SUPPLIER`, or `BOTH`
- `active_only` (boolean): Return active contacts only
- `search` (string): Search by name or email

### Create Contact

```http
POST /tenants/{tenantId}/contacts
Authorization: Bearer <token>
Content-Type: application/json

{
  "name": "ABC Supplier",
  "contact_type": "SUPPLIER",
  "email": "contact@abc.com",
  "phone": "+372 555 1234",
  "address_line1": "123 Main St",
  "city": "Toronto",
  "country_code": "CA",
  "tags": ["referral"]
}
```

Contacts and matters carry `tags`, a list of up to 20 labels of at most 40 characters each. Tags are trimmed, lowercased and deduplicated. `sample` is reserved for the firm's sample client and matter: sending it on create returns 400, and on update it is ignored. The database also refuses to add or remove `sample` on an existing client or matter.

### Get Contact

```http
GET /tenants/{tenantId}/contacts/{contactId}
Authorization: Bearer <token>
```

### Client matters

A contact of type `CUSTOMER` or `BOTH` may have multiple matters. A matter belongs to one tenant and one client.

```http
POST /tenants/{tenantId}/contacts/{contactId}/matters
Authorization: Bearer <token>
Content-Type: application/json

{"name": "Commercial lease", "tags": ["urgent"]}
```

```http
GET /tenants/{tenantId}/contacts/{contactId}/matters
GET /tenants/{tenantId}/matters/{matterId}
```

Owners and admins can inspect or replace the access list. Management permission alone gives an unnamed admin no access to restricted content.

```http
GET /tenants/{tenantId}/matters/{matterId}/access
PUT /tenants/{tenantId}/matters/{matterId}/access
```

PUT accepts `{"restricted":true,"user_ids":[]}` and returns 204. An empty restricted list grants content access only to the tenant owner.


Creating a matter requires permission to manage contacts.

### Workspace search

```http
GET /tenants/{tenantId}/search?q=lease
Authorization: Bearer <token>
```

Returns up to 10 results per group, case-insensitive:

- `matters`: name or client name contains `q`. Only matters visible to the acting user are matched.
- `contacts`: active contacts whose name, code or email contains `q`.

A blank `q` returns empty groups; `q` over 200 characters is rejected.

```json
{
  "matters": [{"id": "…", "name": "Commercial lease", "contact_id": "…", "client_name": "Synthetic Holdings"}],
  "contacts": [{"id": "…", "name": "Synthetic Holdings", "contact_type": "CUSTOMER", "email": "billing@example.test"}]
}
```

### Update Contact

```http
PUT /tenants/{tenantId}/contacts/{contactId}
Authorization: Bearer <token>
Content-Type: application/json

{
  "email": "billing@example.com",
  "is_active": true
}
```

`tags` is optional on update. Leave it out to keep the current tags; send a list to replace them.

### Delete Contact

```http
DELETE /tenants/{tenantId}/contacts/{contactId}
Authorization: Bearer <token>
```

Contacts are soft-deleted by deactivating them.

### Import Contacts

```http
POST /tenants/{tenantId}/contacts/import
Authorization: Bearer <token>
Content-Type: application/json

{
  "file_name": "contacts.csv",
  "csv_content": "contact_id,name,type,email\n11111111-1111-1111-1111-111111111111,Northwind OU,CUSTOMER,ap@northwind.example\n,Supply Partner,SUPPLIER,purchases@supply.example\n"
}
```

Supported header aliases include `id` / `contact_id`, `name` / `contact_name` / `company` / `company_name`, `type` / `contact_type` / `role`, `code` / `contact_code`, `reg_code` / `registration_code` / `registry_code`, `email` / `e_mail`, `phone` / `telephone`, `address` / `address_line1` / `street` / `street_address`, `address_line2`, `city`, `postal_code` / `postcode` / `zip` / `zip_code`, `country` / `country_code`, and `notes`. Optional imported IDs must be valid UUIDs and are preserved.

---

## Email

### SMTP Settings

```http
GET /tenants/{tenantId}/settings/smtp
PUT /tenants/{tenantId}/settings/smtp
POST /tenants/{tenantId}/settings/smtp/test
Authorization: Bearer <token>
```

Update SMTP settings:

```json
{
  "smtp_host": "smtp.example.com",
  "smtp_port": 587,
  "smtp_username": "robot",
  "smtp_password": "secret",
  "smtp_from_email": "billing@example.com",
  "smtp_from_name": "Billing",
  "smtp_use_tls": true
}
```

The password is stored encrypted with the workspace data key wrapped by `CREDENTIALS_MASTER_KEY`, the same as provider keys. `GET` never returns it. Leave `smtp_password` out or blank to keep the saved one. Without a master key, a request that sets a password returns `503`. A password saved before encryption was added is encrypted the next time it is used once a master key is set.

Test SMTP settings:

```json
{
  "recipient_email": "you@example.com"
}
```

### Email Log

```http
GET /tenants/{tenantId}/email-log?limit=50
Authorization: Bearer <token>
```

SMTP settings and the email log stay in the core. Workspace invitations and password resets use the tenant SMTP configuration.

## Backup status

```http
GET /admin/backup-status
Authorization: Bearer <token>
```

Reports the health of a self-hosted installation's backups. Like the other admin endpoints, it requires an instance operator; everyone else gets `403`. It is available in practice-only mode too.

The API reads the backup service's status file from `BACKUP_STATUS_FILE`. When that setting is unset, or the file is missing, unreadable, not valid JSON or a version other than 1, the response is `not_configured`. Development installs and hosted deployments look like this.

```json
{
  "state": "failing",
  "last_success_at": "2026-12-03T03:00:41Z",
  "last_attempt_at": "2026-12-04T03:00:00Z",
  "offsite_configured": true,
  "repositories": [
    {"name": "local", "configured": true, "result": "ok", "last_success_at": "2026-12-04T03:00:41Z", "last_attempt_at": "2026-12-04T03:00:00Z", "error_code": ""},
    {"name": "offsite", "configured": true, "result": "failed", "last_success_at": "2026-12-03T03:00:41Z", "last_attempt_at": "2026-12-04T03:00:00Z", "error_code": "repo_unreachable"}
  ]
}
```

`state` is, in order of precedence: `not_configured` (no usable status file); `failing` (a configured repository's latest `result` is `failed`); `stale` (no full success yet, or the last one was more than 26 hours ago); otherwise `ok`. `last_success_at` is the end of the last run in which the database dump and every configured repository succeeded. Repository `result` is `ok`, `failed`, `running` or `not_configured`. `error_code` is empty or one of `dump_failed`, `repo_locked`, `repo_unreachable`, `auth_failed`, `backup_failed`, `prune_failed` or `unknown`. The response never includes the status file's error text, file paths or repository locations.

---

## Plugins

### Admin Registries

```http
GET /admin/plugin-registries
POST /admin/plugin-registries
DELETE /admin/plugin-registries/{id}
POST /admin/plugin-registries/{id}/sync
Authorization: Bearer <token>
```

`POST /admin/plugin-registries` accepts `name`, `url`, and optional `description`.
Admin endpoints act on the whole installation, so they require an instance operator, not a firm role. Firm owners and admins who are not operators get `403` (`Instance operator required`), and `X-Tenant-ID` makes no difference. The installation's first account is an operator; on upgrade, a server with exactly one firm makes that firm's active owners operators, and a server with several firms starts with none. Grant or revoke with `migrate -db "$DATABASE_URL" operator grant|revoke <email>`. The flag is read on every request, so a revoke takes effect at once.

### Admin Plugins

```http
GET /admin/plugins
GET /admin/plugins/search?q=vat
GET /admin/plugins/permissions
POST /admin/plugins/install
GET /admin/plugins/{id}
POST /admin/plugins/{id}/enable
POST /admin/plugins/{id}/disable
GET /admin/plugins/{id}/runtime
POST /admin/plugins/{id}/runtime/restart
DELETE /admin/plugins/{id}
Authorization: Bearer <token>
```

Install requests accept `repository_url`. Enable requests accept `granted_permissions`.
Runtime status returns lifecycle, health, plugin/contract version metadata, crash/backoff, restart count, and sanitized last error/output fields (never runtime secrets). Runtime restart is only supported for supervised `backend.runtime: package` plugins.

### Tenant Plugins

```http
GET /tenants/{tenantId}/plugins
POST /tenants/{tenantId}/plugins/{pluginId}/enable
POST /tenants/{tenantId}/plugins/{pluginId}/disable
GET /tenants/{tenantId}/plugins/{pluginId}/settings
PUT /tenants/{tenantId}/plugins/{pluginId}/settings
GET /tenants/{tenantId}/plugins/{pluginId}/runtime/*
POST /tenants/{tenantId}/plugins/{pluginId}/runtime/*
PUT /tenants/{tenantId}/plugins/{pluginId}/runtime/*
PATCH /tenants/{tenantId}/plugins/{pluginId}/runtime/*
DELETE /tenants/{tenantId}/plugins/{pluginId}/runtime/*
Authorization: Bearer <token>
```

Tenant plugin enable and settings update requests accept arbitrary plugin-specific JSON settings.
Tenant plugin list responses include each plugin manifest. Frontend slot entries may declare safe `card`, `link`, or `action` runtime metadata with `label`, `description`, internal `path`, `badge`, and `order` fields. Backend hook and route declarations can run through an out-of-process HTTP runtime when the manifest declares `backend.runtime: http` and a loopback `backend.base_url`, or through a supervised package runtime when the manifest declares `backend.runtime: package`; tenant routes are exposed under `/api/v1/tenants/{tenantID}/plugins/{pluginID}/runtime/...` after tenant enablement.
Tenant runtime routes support `GET`, `POST`, `PUT`, `PATCH`, and `DELETE`. The API preserves the raw query string, enforces a `1 MiB` request and response body limit (returning `413 Request Entity Too Large` for oversized requests), strips caller `Authorization`, `X-Linchpin-*`, and hop-by-hop request headers before proxying with the host's per-runtime bearer secret and authoritative tenant/plugin headers, and returns the plugin runtime status code, response headers, and raw response body without wrapping successful responses in an Linchpin envelope. Runtime route calls require normal tenant access for the current user and the plugin must be enabled for that tenant.

---

## User Management

### Invite User

```http
POST /tenants/{tenantId}/invitations
Authorization: Bearer <token>
Content-Type: application/json

{
  "email": "newuser@example.com",
  "role": "accountant"
}
```

**Roles:** `admin`, `accountant`, `viewer`

**Response (201):** the invitation fields plus `email_sent`. The invite link is emailed when SMTP is configured and `PASSWORD_RESET_BASE_URL` is set. The link is built from that base URL's scheme and host only, never from request headers.

- `email_sent: true`: the email was sent. No `invite_url` is returned.
- `email_sent: false`: the email was not sent, so the response includes `invite_url` (the link, `/invite?token=...`). It is shown once. A send failure does not fail the invitation.

The token is never returned by list or get endpoints.

### List Invitations

```http
GET /tenants/{tenantId}/invitations
Authorization: Bearer <token>
```

### Revoke Invitation

```http
DELETE /tenants/{tenantId}/invitations/{invitationId}
Authorization: Bearer <token>
```

### Get Invitation (Public)

```http
GET /invitations/{token}
```

The accept page at `/invite?token=...` (frontend) calls this to show the firm, email, and role.

### Accept Invitation (Public)

```http
POST /invitations/accept
Content-Type: application/json

{
  "token": "invitation-token",
  "password": "newpassword",  // Required for new users; leave blank to join with an existing account
  "name": "New User"          // Required for new users
}
```

Existing Linchpin users leave `password` and `name` blank and accept, then sign in.

### List Tenant Users

```http
GET /tenants/{tenantId}/users
Authorization: Bearer <token>
```

### List Tenant Audit Events

```http
GET /tenants/{tenantId}/audit-events?limit=50
Authorization: Bearer <token>
```

Requires an owner or admin role. Returns recent tenant administration audit events for user role changes, user status changes, user session/API-token revocations, user removals, invitation creation, and invitation revocation. `limit` defaults to `50` and must be between `1` and `200`.

### List Tenant User Sessions

```http
GET /tenants/{tenantId}/users/{userId}/sessions
Authorization: Bearer <token>
```

Pass `include_inactive=true` to include revoked and expired refresh-token sessions. Requires an owner or admin role, and the target user must belong to the tenant.

### List Tenant User API Tokens

```http
GET /tenants/{tenantId}/users/{userId}/api-tokens
Authorization: Bearer <token>
```

Requires an owner or admin role. Returns active API tokens owned by the target tenant user.

### Revoke Tenant User API Token

```http
DELETE /tenants/{tenantId}/users/{userId}/api-tokens/{tokenId}
Authorization: Bearer <token>
```

Requires an owner or admin role. Revokes one active API token owned by the target tenant user and records auth and tenant audit events.

### List Tenant User Security Events

```http
GET /tenants/{tenantId}/users/{userId}/security-events?limit=50
Authorization: Bearer <token>
```

Requires an owner or admin role. Returns recent auth security events where the target tenant user is actor or target. `limit` defaults to `50` and must be between `1` and `200`.

### Update Tenant User Status

```http
PUT /tenants/{tenantId}/users/{userId}/status
Authorization: Bearer <token>
Content-Type: application/json

{
  "is_active": false
}
```

Requires an owner or admin role. Users cannot suspend or restore themselves, and owner memberships cannot be suspended. Suspended users cannot log in, refresh tokens, use existing tenant-scoped access tokens, or validate tenant-scoped API tokens for that tenant; suspending a user revokes active refresh sessions and records tenant and auth security audit events.

### Revoke Tenant User Session

```http
DELETE /tenants/{tenantId}/users/{userId}/sessions/{sessionId}
Authorization: Bearer <token>
```

Requires an owner or admin role. The revocation is recorded in both auth security events and tenant audit events.

### Revoke All Tenant User Sessions

```http
DELETE /tenants/{tenantId}/users/{userId}/sessions
Authorization: Bearer <token>
```

Requires an owner or admin role. Revokes every active refresh-token session for the target tenant user and records auth and tenant audit events.

### Remove Tenant User

```http
DELETE /tenants/{tenantId}/users/{userId}
Authorization: Bearer <token>
```

Requires an owner or admin role. Users cannot remove themselves, and owner memberships cannot be removed through this endpoint.

### Update User Role

```http
PUT /tenants/{tenantId}/users/{userId}/role
Authorization: Bearer <token>
Content-Type: application/json

{
  "role": "admin"
}
```

Requires an owner or admin role. Assignable roles are `admin`, `accountant`, and `viewer`; `owner` is creation-only and cannot be granted with this endpoint. Users cannot update their own role.

---

## Error Responses

All errors return JSON with an `error` field:

```json
{
  "error": "Description of what went wrong"
}
```

### Common Status Codes

| Code | Meaning                              |
| ---- | ------------------------------------ |
| 400  | Bad Request - Invalid input          |
| 401  | Unauthorized - Missing/invalid token |
| 403  | Forbidden - Insufficient permissions |
| 404  | Not Found - Resource doesn't exist   |
| 500  | Internal Server Error                |

## Practice workflows, tasks and deadlines

These routes are relative to `/api/v1/tenants/{tenantID}`. The server selects the authenticated actor and checks current tenant membership. Every task belongs to one matter and one board column. Boards and template definitions are tenant-wide. Matter access controls task data, history and totals.

| Method and route | Request or result |
|---|---|
| GET /task-boards | Array of boards ordered by name and ID |
| POST /task-boards, PUT /task-boards/{boardID} | Send `name`. Returns the created or updated board |
| GET /task-boards/{boardID}/columns | Array ordered by position and stable column ID |
| POST /task-boards/{boardID}/columns, PUT /task-boards/{boardID}/columns/{columnID} | Send `name`, integer `position` and boolean `completed`. A completed column removes its tasks from open deadlines. Owners and admins can also configure a column handoff as described below |
| DELETE /task-boards/{boardID}/columns/{columnID} | 204 on deletion. A task or template item referencing the column blocks deletion with 409 |
| GET /task-boards/{boardID}/templates | Templates with ordered items |
| POST /task-boards/{boardID}/templates, PUT /task-boards/{boardID}/templates/{templateID} | Send `name` and a nonempty `items` array. Each item contains `column_id`, `title` and optional `description`. PUT replaces the definition |
| GET /starter-templates | Shipped starters: `key`, `name`, `description`, `version`, `reviewed`, `practice_areas` (codes they suit), ordered `stages` and `tasks` (`stage`, `title`). `reviewed: false` means a draft that has not had a lawyer's review |
| POST /starter-templates/{key}/install | Owners and admins. Creates a board named after the starter, one column per stage (the last marked completed) and a task template, in one transaction. Returns 201 with `board`, `columns` and `template`. 404 for an unknown key, 409 if the firm already has a board with that name. Later starter changes never alter installed boards |
| POST /sample-matter | Owners and admins. Creates the firm's sample client and matter, both tagged `sample`, with the firm's primary practice area. Optional body `{"template_id":"<uuid>"}` applies that task template in the same transaction. Returns `matter` and `tasks`. 409 if the firm already has a sample |
| POST /matters/{matterID}/task-templates/{templateID}/apply | Creates every item as a separate unassigned task in one transaction and returns the array. Applying it again creates another set |
| GET /tasks, GET /matters/{matterID}/tasks | Page of accessible tasks |
| POST /matters/{matterID}/tasks | Send `board_id`, `column_id`, `title`, and optional `description`, `assignee_user_id` and `due_date` |
| GET or PATCH /tasks/{taskID}, GET or PATCH /matters/{matterID}/tasks/{taskID} | Read or update a task. A mismatched matter gives 404 |
| PUT /tasks/{taskID}/pin | Pin a visible task for the authenticated person. Repeated requests are idempotent. |
| DELETE /tasks/{taskID}/pin | Remove the caller’s personal pin. |
| GET /matter-activity | Activity across visible matters, newest event ID first. Optional `matter_id` and exclusive `before` event ID. Returns up to 200 events with recorded assignee and stage. |
| GET /tasks/{taskID}/history | Creation, priority, column, assignee and due-date events in commit order for the task, with actor and time |
| GET /deadlines | The acting user's incomplete tasks with dates. Use `period=upcoming` (default, includes today) or `period=overdue` (before today). Today uses the tenant's configured timezone |

An optional `handoff` object names a `handler_id` from active workspace members and may include `instructions`. An agent handoff requires three distinct destinations on this board: `review_column_id` for draft submission, `next_column_id` for approval and `back_column_id` for changes. The review column must differ from the handoff's own column. Omit `handoff` on update to preserve it, or send `"handoff":{}` to clear it.

Creating a task in a configured column or moving it there applies the handoff in the same transaction. Member handoffs require access to the matter. Agent handoffs assign a step task, snapshot the instructions and route, and queue one active run per task. The task response includes the latest `run_status` and `run_progress` when available. Task history records the handler and whether the handoff queued a run. A revoked handler appears unconfigured. Legal draft review remains available to authorized signed-in lawyers and workspace owners or admins, including non-lawyer admins.

Task reads include shared `high_priority`, the caller’s `pinned` state and the assigned member’s display name when available. Authorized task writers can PATCH `high_priority` as a boolean. Pinning requires a personal session and works for viewers with access to the matter.

Task and deadline lists return `{"items":[],"total":0,"limit":50,"offset":0}`. Filter by `board_id`, `column_id` (workflow status), `matter_id`, `assignee`, `incomplete=true` (exclude completed-column tasks), `due_before` and `due_after`. Both date bounds are inclusive calendar dates in YYYY-MM-DD form. Results sort by due date, undated last, then stable ID. The total uses the same filters and database snapshot as the items. Page size defaults to 50 and is capped at 200. Deadline requests always use the acting user and always exclude completed-column tasks, even when called with `incomplete=false`.

PATCH accepts title, description, column_id, assignee_user_id and due_date. Omitted fields are preserved. Send JSON null to clear an assignee or due date. Creating a task derives the client from the matter. An assignee must already have access. Removing access preserves assignments and history. Changing a template affects future applications. Moving into a completed column changes only the task.

Owners and admins manage board definitions. An owner, admin or accountant with matter access can change tasks. Viewers can read accessible tasks. An unnamed admin cannot read restricted tasks. Missing and inaccessible task or matter identifiers return the same 404. A viewer write or unauthorized board administration returns 403. Malformed input returns 400.

### Matter workspace and draft review

```http
GET /tenants/{tenantID}/matters
PUT /tenants/{tenantID}/matters/{matterID}/metadata
GET /tenants/{tenantID}/tasks/{taskID}/review
POST /tenants/{tenantID}/tasks/{taskID}/drafts
POST /tenants/{tenantID}/tasks/{taskID}/review
```

The workspace returns one row per accessible matter, including client, reference, responsible lawyer, practice area, stage, next key date and outstanding review count. A missing key date is null. Stage is derived from the board and column of each whole-matter task. Set `whole_matter=true` when creating or updating the task that represents the matter on a board. Each matter can have one such task per board. Filter with `whole_matter=true` to locate those tasks. Drafts belong to step tasks. An owner or admin with current matter access can replace metadata. The request accepts `reference`, `responsible_lawyer_id`, `next_key_date` and `practice_area`. Every field is replaced, so send the current value of any field you are not changing. `practice_area` is a two-digit code. A new code must be on the firm's `practice_areas` setting; a matter can keep a code that has since been removed from the list. Send null to clear it. Optional `tags` replaces the matter's tags under the contact tag rules; leave it out to keep them. Supply the previously displayed values in an `expected` object to reject concurrent edits with 409. The editor uses this check before changing a responsible lawyer or date.

Submit a draft with its `body`, `source_refs` (an array of strings), `review_column_id`, `approved_column_id`, `changes_column_id` and `expected_version` (zero for the first draft). The review response includes draft versions, decisions and the current user's `can_review`. Send the displayed `version` and a `decision` of `approve` or `request_changes`. A stale version or duplicate decision returns 409. Reload the panel to read the current version before deciding again.

A tenant owner, an admin, or the designated responsible lawyer with write permission can decide a draft on a matter they can access. The decision and personal review queue require a signed-in user session. API tokens may read visible review history with `can_review=false`. The reviewer comes from the authenticated request. Each decision and its task move commit together. A revision opens a fresh review. Use `pending_review=true` for outstanding reviews on accessible matters and `needs_my_review=true` for the current reviewer's queue.
