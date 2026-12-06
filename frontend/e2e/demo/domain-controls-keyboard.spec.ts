import { expect, test } from '@playwright/test';
import { ensureAuthenticated, ensureDemoTenant, navigateTo } from './utils';

test.use({ viewport: { width: 320, height: 800 } });

const dialogs = [
	{ route: '/dashboard', action: /new organization/i },
	{ route: '/admin/plugins', action: /install from url/i }
];

for (const { route, action } of dialogs) {
	test(`${route} dialog supports keyboard entry and dismissal at 320px`, async ({ page }, info) => {
		await ensureAuthenticated(page, info);
		await ensureDemoTenant(page, info);
		await navigateTo(page, route, info);
		const trigger = page.getByRole('main').getByRole('button', { name: action }).first();
		await expect(trigger).toBeVisible();
		await trigger.press('Enter');
		const dialog = page.getByRole('dialog');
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
