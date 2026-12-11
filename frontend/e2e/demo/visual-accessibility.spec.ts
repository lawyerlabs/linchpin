import { contrastViolations } from './contrast';
import { test, expect, type Page, type TestInfo } from '@playwright/test';
import { DEMO_URL, getDemoCredentials } from './utils';

/**
 * Visual regression + accessibility checks on representative authenticated routes.
 *
 * Fully deterministic and self-contained:
 * - Auth is seeded directly into localStorage (access_token/refresh_token), bypassing
 *   the real login flow so no live demo credentials or API are required.
 * - All /api requests are fulfilled with fixed JSON fixtures; there are no live API
 *   calls, so snapshots and checks are reproducible run to run.
 *
 * Run per breakpoint via the visual-desktop / visual-tablet / visual-mobile projects:
 *   BASE_URL=http://127.0.0.1:7010 npx playwright test --config=playwright.demo.config.ts --project=visual-desktop
 * Update baselines after intentional UI changes with --update-snapshots.
 */

const TENANT_ID = 'b0000000-0000-0000-0001-000000000001';
const ROUTES = ['/dashboard', '/contacts'];
const FIXED_NOW = new Date('2026-06-15T12:00:00Z');

const tenant = {
  id: TENANT_ID,
  name: 'Test Company',
  slug: 'test-company',
  schema_name: 'test_company',
  is_active: true,
  onboarding_completed: true,
  settings: {
    country_code: 'CA',
    timezone: 'America/Toronto',
    date_format: 'YYYY-MM-DD',
  },
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
};

async function seedAuth(page: Page, testInfo: TestInfo) {
  await page.addInitScript(
    ({ access, refresh }) => {
      localStorage.setItem('remember_me', 'true');
      localStorage.setItem('access_token', access);
      localStorage.setItem('refresh_token', refresh);
    },
    { access: `mock-access-${getDemoCredentials(testInfo).tenantId}`, refresh: 'mock-refresh' },
  );
}

async function mockApi(page: Page) {
  await page.route('**/api/**', async (route) => {
    const request = route.request();
    if (request.method() !== 'GET') {
      await route.fulfill({ status: 200, contentType: 'application/json', body: '{}' });
      return;
    }
    const path = new URL(request.url()).pathname;
    let body: unknown = [];
    if (path.endsWith('/api/v1/me')) {
      body = { id: 'u1', email: 'test@example.com', name: 'Test User', is_instance_operator: true, created_at: '2026-01-01T00:00:00Z' };
    } else if (path.endsWith('/api/v1/me/tenants')) {
      body = [{ tenant, role: 'owner', is_default: true }];
    } else if (/\/api\/v1\/tenants\/[\w-]+$/.test(path)) {
      body = tenant;
    } else if (path.endsWith('/admin/plugins/permissions')) {
      body = {};
    } else if (path.endsWith('/deadlines') || path.endsWith('/tasks')) {
      body = { items: [], total: 0, limit: 5, offset: 0 };
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
  });
}

async function waitForRouteVisualReady(page: Page, route: string) {
  await page.waitForLoadState('domcontentloaded');
  if ((page.viewportSize()?.width ?? 0) >= 1024) {
    // Sidebar membership loading disables the workspace switcher even after the route is ready.
    await expect(page.getByRole('button', { name: 'Test Company', exact: true })).toBeEnabled();
  }
  await expect(page.getByText(/^Loading\.\.\.$|^Laadimine\.\.\.$/i).filter({ visible: true })).toHaveCount(0, { timeout: 10000 });
  await expect(page.locator('.summary-loading, .review-loading').filter({ visible: true })).toHaveCount(0, { timeout: 10000 });
  await page.evaluate(async () => {
    if ('fonts' in document) {
      await document.fonts.ready;
    }
  });
}


test.describe('visual and accessibility regression (mocked, deterministic)', () => {
  // Reduced motion keeps any entry animation from landing mid-capture on full-page screenshots.
  test.use({ reducedMotion: 'reduce' });

  test.beforeEach(async ({ page }, testInfo) => {
    await page.clock.install({ time: FIXED_NOW });
    await mockApi(page);
    await seedAuth(page, testInfo);
  });

  for (const route of ROUTES) {
    test(`visual snapshot ${route}`, async ({ page }) => {
      await page.goto(`${DEMO_URL}${route}?tenant=${TENANT_ID}`);
      await waitForRouteVisualReady(page, route);
      await expect(page).toHaveScreenshot(`${route.slice(1) || 'home'}.png`, {
        fullPage: true,
        animations: 'disabled',
        caret: 'hide',
      });
    });
  }

  test('no obvious WCAG contrast failures on representative routes', async ({ page }) => {
    for (const route of ROUTES) {
      await page.goto(`${DEMO_URL}${route}?tenant=${TENANT_ID}`);
      await waitForRouteVisualReady(page, route);
      const violations = await contrastViolations(page);
      expect(violations, `${route} contrast violations`).toEqual([]);
    }
  });
});