# Linchpin Frontend

SvelteKit-based web application for Linchpin.

## Quick Start

```bash
# Install dependencies
bun install

# Compile translations (required before first run)
bun run paraglide

# Start development server
bun run dev

# Access at http://localhost:5173
```

## Prerequisites

- Bun 1.0+ (or Node.js 22+)
- Running backend API at http://localhost:8080

## Available Scripts

| Script | Description |
|--------|-------------|
| `bun run dev` | Start development server with HMR |
| `bun run build` | Build for production |
| `bun run preview` | Preview production build |
| `bun run check` | TypeScript type checking |
| `bun run check:watch` | Watch mode type checking |
| `bun run lint` | Run ESLint |
| `bun run format` | Format code with Prettier |
| `bun run test` | Run unit tests (Vitest) |
| `bun run test:watch` | Watch mode unit tests |
| `bun run test:coverage` | Run tests with coverage report |
| `bun run test:e2e` | Run E2E tests (Playwright) |
| `bun run test:e2e:ui` | E2E tests with UI |
| `bun run test:e2e:debug` | Debug E2E tests |

## Project Structure

```
frontend/
├── src/
│   ├── lib/
│   │   ├── api.ts              # Typed API client and shared API types
│   │   ├── components/         # Reusable UI components
│   │   │   ├── StatusBadge.svelte      # Generic status badge
│   │   │   ├── TenantSelector.svelte   # Multi-tenant selector
│   │   │   ├── ErrorAlert.svelte       # Error display component
│   │   │   ├── FormModal.svelte        # Reusable modal wrapper
│   │   │   ├── DateRangeFilter.svelte  # Date filtering
│   │   │   └── ContactFormModal.svelte # Contact CRUD modal
│   │   ├── stores/             # Svelte stores (auth, tenant)
│   │   ├── utils/              # Utility functions
│   │   └── paraglide/          # Generated translations (do not edit)
│   │
│   └── routes/                 # SvelteKit file-based routing
│       ├── +layout.svelte      # Root layout with navigation
│       ├── dashboard/          # Today: the practice dashboard
│       ├── matters/            # Client matters
│       ├── boards/             # Workflow boards
│       ├── contacts/           # Clients and contacts
│       ├── files/              # Workspace files
│       ├── settings/           # Company, members, email, plugins, API access
│       └── admin/              # Instance administration
│
├── e2e/                        # Playwright E2E tests
│   └── demo/                   # Demo environment tests
├── messages/                   # Translation source files
│   └── en.json                 # English
└── static/                     # Static assets
```

## Technology Stack

| Technology | Version | Purpose |
|------------|---------|---------|
| **SvelteKit** | 2.49+ | Full-stack framework |
| **Svelte** | 5.16+ | Component framework (runes) |
| **Vite** | 7.3+ | Build tool |
| **TypeScript** | 5.7+ | Type safety |
| **Paraglide-JS** | 2.7+ | Compile-time i18n |
| **Chart.js** | 4.5+ | Dashboard charts |
| **Vitest** | 4.0+ | Unit testing |
| **Playwright** | 1.57+ | E2E testing |

## Svelte 5 Runes

This project uses Svelte 5 with runes for reactivity:

```svelte
<script lang="ts">
  // Props with $props()
  let { value, onChange }: Props = $props();

  // Reactive state with $state()
  let count = $state(0);

  // Derived values with $derived()
  let doubled = $derived(count * 2);

  // Bindable props with $bindable()
  let { open = $bindable() }: Props = $props();
</script>
```

## Component Library

### StatusBadge

Generic status badge with configurable styling:

```svelte
<script>
  import StatusBadge from '#lib/components/StatusBadge.svelte';

  const taskConfig = {
    OPEN: { class: 'secondary', label: 'Open' },
    IN_REVIEW: { class: 'info', label: 'In review' },
    DONE: { class: 'success', label: 'Done' },
    OVERDUE: { class: 'danger', label: 'Overdue' }
  };
</script>

<StatusBadge status="DONE" config={taskConfig} />
```

### TenantSelector

Multi-tenant company selector (appears in navbar):

```svelte
<script>
  import TenantSelector from '#lib/components/TenantSelector.svelte';
</script>

<TenantSelector {tenantId} {tenants} />
```

### ErrorAlert

Dismissible error display:

```svelte
<script>
  import ErrorAlert from '#lib/components/ErrorAlert.svelte';
  let error = $state('');
</script>

<ErrorAlert bind:error />
```

## API Client

The API client (`src/lib/api.ts`) provides typed methods for all backend endpoints:

```typescript
import { api, type Contact } from '#lib/api.ts';

// List contacts
const contacts = await api.listContacts(tenantId);

// Create a contact
const contact = await api.createContact(tenantId, {
  name: 'Acme Corp',
  email: 'billing@acme.com',
  is_customer: true
});

// Authentication is handled automatically via JWT
// Token refresh on 401 errors is built-in
```

## Design Token Guard

`scripts/design-guard.mjs` is a ratchet that prevents hardcoded design values from growing.

### What it counts

| Category | What is detected |
|----------|-----------------|
| `hex` | Hex colour literals (`#rgb`, `#rrggbb`, `#rrggbbaa`) in style/class contexts |
| `rgb` | `rgb()`, `rgba()`, `hsl()`, `hsla()`, `oklch()` literals not wrapped in `var()` |
| `palette` | Raw Tailwind palette classes, e.g. `bg-blue-500`, `text-red-200` |
| `arbitrary` | Tailwind arbitrary values, e.g. `mt-[12px]`, `w-[calc(100%-2rem)]` |
| `rawControl` | Bare `<button>`, `<input>`, `<select>`, `<textarea>` in `src/routes/**` |
| `styleLiteral` | CSS declarations (in `<style>` blocks, `style="…"` attributes, `style:prop` directives, and non-token `.css` files) with a raw `px`/`rem`/`em` length, `font-weight` number, `z-index` number or `ms`/`s` transition/animation duration, outside `var()`. `0` and `1px` hairline borders are allowed. A multi-line value counts once. Only static literal values count; interpolated expressions are skipped. |

Excluded from scanning: `tokens.css` (fully excluded); `tailwind.css` and `app.css` are scanned but their `:root {}`, `.dark {}` and `@theme {}` token-definition blocks are masked. Vendored UI (`src/lib/components/ui`), generated files (`src/lib/paraglide`), dev routes, and tests are excluded entirely.

### Ratchet rule

The baseline (`design-guard-baseline.json`) records the current count per file per category. CI runs the guard in compare mode; it exits 1 if **any** file exceeds its baseline in any category. New files with non-zero counts also fail.

```bash
# Check (compare mode — used in CI)
bun run design:guard

# After removing hardcoded values, lower the baseline (commit the JSON)
node scripts/design-guard.mjs --write
```

The goal is **0** in every category. When you replace a hardcoded value with a design token, re-run `--write` to ratchet the baseline down. Don't use `--write` to raise it: use a token or a `ui/` component instead.

## Testing

### Unit Tests (Vitest)

```bash
# Run all unit tests
bun run test

# Watch mode
bun run test:watch

# With coverage
bun run test:coverage
```

Test files: `src/**/*.test.ts`

### E2E Tests (Playwright)

```bash
# Run E2E tests
bun run test:e2e

# With UI
bun run test:e2e:ui

# Debug mode
bun run test:e2e:debug
```

Test files: `e2e/**/*.spec.ts`

E2E tests run against the demo environment with seeded data.

## Internationalization

Translations are managed with Paraglide-JS (compile-time i18n):

1. **Source file**: `messages/en.json` (English only today)
2. **Compile**: `bun run paraglide`
3. **Generated**: `src/lib/paraglide/messages.js`

Usage in components:

```svelte
<script>
  import * as m from '#lib/paraglide/messages.js';
</script>

<h1>{m.dashboard_title()}</h1>
```

Adding new translations:

1. Add key to `messages/en.json`
2. Run `bun run paraglide`
3. Import and use in component

## Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `VITE_API_URL` | Backend API URL | `http://localhost:8080` |

## Code Style

- **Formatting**: Prettier with svelte-plugin
- **Linting**: ESLint with TypeScript rules
- **Components**: PascalCase filenames
- **Functions**: camelCase
- **Types**: PascalCase interfaces

```bash
# Format all files
bun run format

# Check linting
bun run lint
```

## Building for Production

```bash
# Build
bun run build

# Preview build
bun run preview

# Output in 'build/' directory
```

The production build uses `@sveltejs/adapter-node` for server deployment.

## Common Issues

### "Translations not found"

Run `bun run paraglide` to compile translations before starting dev server.

### "API connection refused"

Ensure the backend is running at http://localhost:8080.

### "Type errors in generated files"

Run `bun run check` to regenerate SvelteKit types.

## Related Documentation

- [Main README](../README.md) - Project overview
- [API Documentation](../docs/API.md) - Backend API reference
- [Architecture](../docs/ARCHITECTURE.md) - System design
