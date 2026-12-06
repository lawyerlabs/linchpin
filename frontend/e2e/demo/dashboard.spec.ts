import { test, expect, type Page, type TestInfo } from '@playwright/test';
import { ensureAuthenticated, ensureDemoTenant, navigateTo } from './utils';

/**
 * Wait for Today panels to finish loading data
 */
async function waitForDashboardLoaded(page: Page) {
	await expect(page.getByTestId('today-panels')).toBeVisible({ timeout: 15000 });
	await expect(page.getByRole('status', { name: /^Loading\.\.\.$/i })).toHaveCount(0, { timeout: 15000 });
}

function waitForDashboardResponse(page: Page, pathPattern: RegExp): Promise<void> {
	return page
		.waitForResponse((response) => {
			const url = new URL(response.url());
			return (
				response.request().method() === 'GET' &&
				pathPattern.test(url.pathname) &&
				response.status() === 200
			);
		})
		.then(() => undefined);
}

async function openDashboard(page: Page, testInfo: TestInfo) {
	const tenantsLoaded = waitForDashboardResponse(page, /\/api\/v1\/me\/tenants$/);

	await navigateTo(page, '/dashboard', testInfo, { waitForNetworkIdle: false });
	await tenantsLoaded;
	await waitForDashboardLoaded(page);
}

async function expectDashboardShell(page: Page) {
	const tenantSelector = page.locator('.tenant-selector select').first();
	await expect(tenantSelector).toBeVisible();
	const selectedTenant = await tenantSelector.locator('option:checked').textContent();
	expect(selectedTenant?.trim().length, 'Tenant selector should have selected text').toBeGreaterThan(0);

	await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible();
	await expect(page.getByRole('button', { name: /New Organization|uus organisatsioon|\+/i }).first()).toBeVisible();

	const nav = page.getByRole('navigation');
	await expect(nav).toBeVisible();
	await expect(async () => {
		expect(await nav.getByRole('link').count()).toBeGreaterThan(0);
	}).toPass({ timeout: 15000 });

	const panels = page.getByTestId('today-panels');
	await expect(panels.getByRole('heading', { name: 'Due & overdue' })).toBeVisible();
	await expect(panels.getByRole('heading', { name: 'Waiting on me' })).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Quick Actions' })).toBeVisible();
}

test.describe('Demo Dashboard - Seeded Data Verification', () => {
	test.beforeEach(async ({ page }, testInfo) => {
		await ensureAuthenticated(page, testInfo);
		await ensureDemoTenant(page, testInfo);
		await openDashboard(page, testInfo);
	});

	test('renders tenant Today panels and navigation shell', async ({ page }) => {
		await expectDashboardShell(page);
	});

	test('shows a network error when dashboard API requests fail', async ({ page }) => {
		await page.route('**/api/v1/**', (route) => route.abort('failed'));
		await page.reload();

		await expect(page.getByRole('alert')).toContainText('Network error. Please try again.', { timeout: 15000 });
	});
});
