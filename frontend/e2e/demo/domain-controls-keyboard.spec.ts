import { expect, test, type Page } from '@playwright/test';
import { ensureAuthenticated, ensureDemoTenant, navigateTo } from './utils';
import { openMobileDrawer } from './mobile-utils';

test.use({ viewport: { width: 320, height: 800 } });

// Organization creation lives in the tenant selector menu on mobile, not the main content area.
const dialogs = [
	{ route: '/dashboard', name: 'Create Organization', open: async (page: Page) => {
		const drawer = await openMobileDrawer(page);
		await drawer.locator('.tenant-selector button').first().press('Enter');
		await page.getByRole('menuitem', { name: /create organization/i }).press('Enter');
	} },
	{ route: '/admin/plugins', name: 'Install Plugin from URL', open: async (page: Page) => {
		await page.getByRole('main').getByRole('button', { name: /install from url/i }).first().press('Enter');
	} }
];

for (const { route, name, open } of dialogs) {
	test(`${route} dialog supports keyboard entry and dismissal at 320px`, async ({ page }, info) => {
		await ensureAuthenticated(page, info);
		await ensureDemoTenant(page, info);
		await navigateTo(page, route, info);
		await open(page);
		const dialog = page.getByRole('dialog', { name });
		await expect(dialog).toHaveAccessibleName(/\S/);
		await page.keyboard.press('Tab');
		await expect(dialog.locator(':focus')).toBeVisible();
		const bounds = await dialog.boundingBox();
		expect(bounds).toBeTruthy();
		expect(bounds!.x).toBeGreaterThanOrEqual(0);
		expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(321);
		await page.keyboard.press('Escape');
		await expect(dialog).toBeHidden();
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(321);
	});
}
