# ee/assistant

The Linchpin `assistant` module ([ADR-012](https://github.com/lawyerlabs/linchpin/blob/dev/docs/adr-012-ai-assistant-module.md)).
It is an in-process module under ADR-005 and imports only `github.com/lawyerlabs/linchpin/pkg/moduleapi`.
A test (`TestNoCoreInternalImports`) fails if any package depends on core `internal/` packages.

## What it provides

- Module ID `assistant`, capability `assistant`, version in `module.go`.
- Migrations, which own their tables outright (core no longer creates them) and only add:
  - `001_chat_history.sql`: `public.chat_conversations`, `public.chat_turns` (with `attachments`) and their indexes.
  - `002_product_feedback_receipts.sql`: `public.product_feedback_receipts`, one row per approved feedback send.
- `Module.DraftGenerator`: writes ADR-010 agent drafts through `AIServices.DraftModel()` with core's former prompt and
  part order (JSON metadata, then a `Source document:<id> ("<name>")` label (the name Go-quoted, so it cannot inject lines) and the file for each document). The host
  keeps access checks, limits, the attempt reservation and revalidation.
- Routes, mounted by the host at `/api/v1/tenants/{tenantID}/modules/assistant/...` behind the licensing gate (404
  when not entitled, 403 for writes when read-only):
  - `POST /chat`, gated on `view_reports` like core `/ai/chat`. `Accept: text/event-stream` gives SSE (`delta`, then
    `done` or `error`), otherwise one JSON reply. `agent` is `matter` (default) or `feedback`.
    - The workspace per-agent switch (`settings.chat_agents`, read with `AIServices.AgentEnabled`) is checked after
      request validation and before history or any model call. A disabled agent gets `403 {"error":"This agent is
      unavailable in this workspace"}`, as core `/ai/chat` did. Agent drafts are not gated by it, as in core.
    - Matter Assistant: tools `search_matters`, `get_matter` and read-only `list_matter_tasks`, `list_my_deadlines`,
      `get_task` (at most 8 calls per round). Attachments may be `matter` or `task`.
    - Product Feedback: core's prompt; the model sees only the message (no page, history, tools or attachments). A
      reply starting `DRAFT` returns `feedback_preview` and `feedback_id`. `send_feedback` returns 503 (see open
      items).
    - `save_conversation` saves the turn (a feedback preview is appended to the answer, as core did) and returns
      `conversation_id`; `conversation_id` continues a saved conversation and is checked before the model runs.
  - `GET /conversations`, `GET /conversations/{id}`, `DELETE /conversations/{id}`: saved history for the module's
    agents (`matter`, `feedback`). Delete always passes that agent list, so Guide conversations are never deleted here.
- Host sentinel errors map like core: not found `404`, invalid `400`, AI off and session or workspace required `403`.
  Anything else is `503`. Host or provider text is never echoed.

## Paid build

In a release checkout of the core, with this module resolvable by Go:

```sh
scripts/generate-module-imports.sh github.com/lawyerlabs/linchpin/ee/assistant
go build ./cmd/api
```

The generated file calls `assistant.Register(Installed)`.

## Local development

`go.mod` contains `replace github.com/lawyerlabs/linchpin => ../app-linchpin`, so this repo builds against a sibling
core checkout. **The release build removes the replace** and requires a tagged core version.

```sh
go build ./... && go vet ./... && go test ./...
```

## Open items

Each item names the host call `pkg/moduleapi` would need. None exists at core `feat/assistant-agent-toggle` (4fdcfd8).

### Before shipping

- **Product Feedback sending.** `send_feedback` returns 503. Core's `internal/feedback` service (at 884873e) needed:
  SMTP mail delivery to `AI_FEEDBACK_RECIPIENT`, the signed-in user's email as the reply address (`feedback_reply`),
  and a transactional receipt row in `product_feedback_receipts` keyed by tenant, user and `feedback_id` with a
  SHA-256 fingerprint so a retry cannot email twice. The module has no mail service, no user email and no SQL access
  (`Transaction` offers only `SaveOperationResult` and `Audit`). Needs e.g.
  `AIServices.Feedback() interface { Available() bool; Send(ctx, requestID, page, text string, reply bool) error }`
  with the host owning recipient config, receipts and delivery. Until then the roster should not offer Product
  Feedback as sendable.
- After core is tagged, replace the `replace` directive in `go.mod` with a `require` on the tagged version.

### Matter Assistant task tools

Core's MCP task tools (at 884873e, `mcp-server/src/tools/tasks.ts`) are only partly ported. `moduleapi.Tasks` has
`ListMatter`, `MyDeadlines` and `Get`. Missing:

- Reads: `list_board_tasks` (board task list with column, assignee, review and due filters), `get_task_history`,
  `list_task_boards`, `list_task_columns`, `list_task_templates`; also the `list_matter_tasks` filters
  (`column_id`, `assignee`, `whole_matter`, `pending_review`, `needs_my_review`, `due_before`, `due_after`).
- Writes (core's `matterWriteTools`): `create_task` (matter, board, column, title, description, whole_matter,
  assignee, due date), `update_task` (same fields, partial; null clears assignee or due date) and
  `apply_task_template` (matter, template). They need host `Tasks.Create`, `Tasks.Update` and
  `Tasks.ApplyTemplate` with the task routes' permission, visibility and audit rules, and must run inside the
  module transaction so the audit is written with them. Core also refused writes until exactly one matter was
  resolved and the task belonged to it; port that guard with the writes.
- The prompt says tasks are read-only in this version. Restore core's write-capable prompt with the writes.

### Frontend

A module cannot ship UI. `moduleapi.Module.Navigation` only adds rail links to paths the core SPA already serves, and
the core frontend has no module route mount or component slot. Core `ChatBubble.svelte` is Guide-only, so nothing
calls these routes yet. Parity needs a core decision on how module UI ships, then the chat panel for `matter` and
`feedback` (agent picker, record picker attachments, feedback preview and send, saved conversation list) and the
chat retention setting, as at core 884873e.

### Other

- Retention: `public.tenants.chat_retention_days` and the expiry cleanup stay in core, which runs them only when this
  module is installed.


### Finance mode

Firm owners and admins can enable Finance mode's provider sharing in the workspace AI settings. Each Finance mode request starts fresh. The host lists Finance's declared read-only tools and authorizes each call before dispatch. Invoice summaries include only invoice number, status, currency, due date and total. Model replies and proposals are excluded from chat history. The journal proposal tool returns fields for the normal editor. The editor uses the regular finance API to save a draft, and posting is a separate user action.
