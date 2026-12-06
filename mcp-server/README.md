# Linchpin MCP Server

Model Context Protocol (MCP) server for Linchpin, enabling AI assistants to interact with practice-management features programmatically.

## Installation

```bash
cd mcp-server
bun install
bun run build
```

## Configuration

Set environment variables:
- `LINCHPIN_API_URL` - API base URL (default: `http://localhost:8080`).
- `LINCHPIN_API_TOKEN` - JWT or API token for authentication.

## Usage with Claude Code

Add to your Claude Code configuration:

```bash
claude mcp add linchpin -- bun run /path/to/mcp-server/src/index.ts
```

Or after building:

```bash
claude mcp add linchpin -- node /path/to/mcp-server/dist/index.js
```

## Available Tools

The server exposes practice tools only. Finance tools (invoices, payments, reports, accounts) are not part of this server. Finance implementation is distributed separately; this core repository promises no CLI route for Finance workflows.

| Tool | Description |
|------|-------------|
| `list_contacts` | List customers and vendors |

## Development

```bash
bun run dev    # Run with Bun (hot reload)
bun run build  # Build TypeScript
bun run start  # Run built version
```

## Team tasks and deadlines (Stage 3 draft)

The task adapter supports board and matter task lists, personal deadlines, task edits and history, and board, column and template management. Each tool call takes its access token and selected tenant from the host session. The Linchpin API checks membership, matter access and role permissions and records the actor.

Use `whole_matter: true` when creating or updating the task whose board column represents the matter’s stage. Each matter can have one such task on each board. The board and matter task lists accept `whole_matter`, `pending_review` and `needs_my_review` filters.

The built-in chat panel is the MCP client. When the Stage 2 task routes and AI agent are available, each signed-in chat turn opens a private stdio server using the browser request’s verified personal access token and selected tenant. The model receives tool schemas and results. Each tool sends its REST request to the API on loopback for a fresh permission check. Changing tenant starts a fresh conversation. Viewers can ask about tasks and the task API enforces their read-only role.

The API image bundles the chat server and Bun. For source development, run `bun install --frozen-lockfile` in `mcp-server`, then start the API from the repository root with Bun on its PATH. The external accounting stdio entry point continues to use its separate configuration.

