import { expect, type Page, type TestInfo } from '@playwright/test';
import { ensureAuthenticated, ensureDemoTenant, navigateTo, waitForRouteReady } from './utils';

const routeReadySelectors: Record<string, string> = {
	'/dashboard': 'main h1, .dashboard-header, [data-testid="dashboard"], .summary-grid, .tenant-selector',
	'/contacts': 'main h1, table, .empty-state'
};

export async function prepareMobileDemo(page: Page, testInfo: TestInfo): Promise<void> {
	await ensureAuthenticated(page, testInfo);
	await ensureDemoTenant(page, testInfo);
}

export async function openMobileRoute(page: Page, path: string, testInfo: TestInfo): Promise<void> {
	await navigateTo(page, path, testInfo, { waitForNetworkIdle: false });
	await waitForRouteReady(page, routeReadySelectors[path] ?? 'main h1, main, [role="main"]');
}

function mobileMenuButton(page: Page) {
	return page.getByRole('button', {
		name: /open navigation/i
	});
}

export async function expectMobileMenuButtonVisible(page: Page): Promise<void> {
	await page
		.getByText(/^Loading\.\.\.$|^Laadimine\.\.\.$/i)
		.waitFor({ state: 'hidden', timeout: 10000 })
		.catch(() => {});
	await expect(mobileMenuButton(page)).toBeVisible({ timeout: 10000 });
}

export async function openMobileDrawer(page: Page) {
	await expectMobileMenuButtonVisible(page);
	await mobileMenuButton(page).click();

	const drawer = page.locator('#mobile-navigation');
	await expect(drawer).toBeVisible();
	return drawer;
}

export async function expectNoHorizontalOverflow(page: Page): Promise<void> {
	const { scrollWidth, viewportWidth } = await page.evaluate(() => ({
		scrollWidth: Math.max(document.body.scrollWidth, document.documentElement.scrollWidth),
		viewportWidth: window.innerWidth
	}));

	expect(scrollWidth).toBeLessThanOrEqual(viewportWidth);
}
