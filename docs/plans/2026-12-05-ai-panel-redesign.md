# AI assistant panel redesign

Issues: #314 (strip, page context, suggestions, markdown, trust footer), #315 (attach record, `/` commands; depends on #314).
Prototype: `/tmp/opencode/proto/index.html` (approved layout; copy to `docs/prototypes/ai-panel.html` in PR 1 so it survives).

## Scope

Front end plus per-page suggestion text. One small API change in PR 5 (attachments). No other API change.

## Out of scope

Dark mode polish, new agents, conversation search, record links beyond the `navigate` targets that already exist.

## PRs

Each PR branches from `origin/dev` (PR 2+ stacks on the prior PR until it merges), targets `dev`, and is independently shippable. Order matters.

### PR 1 — Right-edge strip and panel shell (#314)

- `ChatBubble.svelte`: desktop panel stays a sticky column (`h-dvh`, `border-l`); mobile keeps `Sheet.Root`.
- New `shell/ChatStrip.svelte` replaces `ChatFab.svelte` (delete it). Always visible 48 px column, vertical "Ask" label, `⌘J` hint, new-chat and history buttons at the bottom. Click toggles `open`.
- `+layout.svelte`: render order `AppSidebar | Sidebar.Inset | ChatStrip`; panel sits between inset and strip. Mobile keeps a bottom-corner trigger (strip is hidden under `md`).
- Shortcut: `Ctrl/⌘ J` toggles. Ignore when focus is in an input/textarea/contenteditable outside the panel (K = search, B = sidebar are taken; J is free).
- Header: agent name, `⋯` menu (Popover) that takes the model `<select>` from the history popover. History popover keeps only chat list.
- Tests: update `ChatBubble.test.ts` (FAB selectors → strip), add strip toggle + shortcut tests.
- Done when: no overlap with page content at 1440 px, focus returns to the strip on close, `aria-expanded` reflects state.

### PR 2 — Page chip and page suggestions (#314)

- Chip shows the current page label from `pageContext` (`page.url.pathname` first segment). `×` stops following: sends `page_context: undefined` for that chat.
- Page label and suggestions keyed by page in a new `lib/utils/aiPageSuggestions.ts` (invoices, journal, matters, contacts, payments, dashboard, reports, settings, banking, tasks; default = agent `starters`). Strings go in `messages/en.json` as `assist_page_*` / `assist_suggest_*`.
- Placeholder becomes "Ask about {page}".
- Tests: suggestions per page, chip removal clears `page_context` in the request, fallback to `agent.starters`.

### PR 3 — Trust line and capability bullets (#314)

- Empty state: "Drafts only. Nothing is saved until you confirm." and three capability bullets. Footer note: "Assistant can make mistakes. Check figures before you rely on them."
- Text only; no behavior change. Can merge into PR 2 if small.

### PR 4 — Markdown answers (#314)

- Add `marked` and `dompurify` to `frontend/package.json`. Render assistant messages through one `renderMarkdown()` helper in `lib/utils/markdown.ts`: `marked` then `DOMPurify.sanitize` with an allowlist (p, strong, em, ul, ol, li, code, pre, a, br, table family). Links: only `https:` and relative paths; add `rel="noopener noreferrer"`.
- Render only after the stream ends or per delta with the same sanitizer; never assign unsanitized HTML.
- Record refs (`INV-…`, `M-…`) stay plain text in this PR.
- Scoped `.prose`-style CSS using existing tokens; drop `white-space: pre-wrap` for assistant bubbles only.
- Security-sensitive: this is the one PR that gets `code-reviewer`. Tests: script/`javascript:` URL/`onerror` payloads are stripped.

### PR 5 — Attach record (#315)

- API: `ChatRequest.Attachments []struct{Type, ID string}` (`json:"attachments,omitempty"`), cap 5 in `validate`, `Type` allowlist (invoice, matter, contact, entry). Agent resolves each through the existing tenant-scoped services before adding it to the system context; unknown or not-visible records are dropped with an audit log line, not an error leak. Add `AIChatRequest.attachments` in `api.ts`.
- Check first: `WorkspaceSearch` result types cover tasks and matters only. Either extend the search source with invoices/contacts/entries or limit v1 to what it returns. Decide at start of PR; default is limit v1 and file a follow-up.
- UI: 📎 "Attach record" pill opens a Popover hosting the search; chips above the textarea with `×`; send includes `attachments`; chips clear after send.
- Tests: Go validate (cap, bad type, cross-tenant ID rejected) and frontend chip add/remove/send payload.

### PR 6 — `/` commands (#315)

- Pure frontend. When input starts with `/` and no space yet, show a listbox above the box: `/new`, `/feedback`, `/model`, `/journal`. Arrow keys, Enter, Escape; `aria-activedescendant` on the textarea. Filtering by prefix.
- `/new` → `newChat()`. `/feedback` → `draftFeedback()`. `/model` → opens `⋯` menu. `/journal` → `startPrompt()` with a journal-entry starter.
- Commands defined in one array in `ChatBubble.svelte`; no registry.
- Tests: open on `/`, filter, keyboard select, Escape closes without clearing text.

## Sequencing and parallelism

PR 1 first. PR 2/3 and PR 4 are independent after PR 1 and can run in parallel branches. PR 5 and 6 need PR 1 and 2 (placeholder, input row). Delegate each PR to `coder`; review with `cavecrew-reviewer` except PR 4 and PR 5 (`code-reviewer`).

## Acceptance for the whole set

- `npm run check`, `npm run lint`, `npx vitest run src/tests/components/ChatBubble.test.ts` pass; Go tests for `internal/ai` pass after PR 5.
- Keyboard-only path works: `⌘J`, type, `/`, attach, send, close.
- Demo E2E (`linchpin-demo-e2e`) still opens the panel via the strip.

## Risks

- Layout: third column narrows page content below ~1100 px. Panel width stays `clamp(20rem, 34vw, 27rem)`; verify tables on invoices and journal pages.
- Markdown XSS: mitigated by sanitizer + tests above.
- Attachments: cross-tenant leakage if IDs aren't resolved through tenant-scoped services. Covered by PR 5 test.
- Paraglide: new messages require the compile step; keep keys flat `assist_*` like the existing ones.

## Open questions

1. Strip on mobile: hide and keep a corner button (assumed), or bottom bar?
2. Attach v1 types: whatever `WorkspaceSearch` returns now (assumed), or extend search first?
