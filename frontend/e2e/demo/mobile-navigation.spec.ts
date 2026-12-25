import { expect, test } from '@playwright/test';
import {
	expectMobileMenuButtonVisible,
	openMobileDrawer,
	openMobileRoute,
	prepareMobileDemo
} from './mobile-utils';

test.describe('Mobile Navigation', () => {
	test.use({ viewport: { width: 375, height: 667 } });

	test.beforeEach(async ({ page }, testInfo) => {
		await prepareMobileDemo(page, testInfo);
	});

	test('mobile drawer supports top-level, grouped, and link navigation', async ({ page }, testInfo) => {
		await openMobileRoute(page, '/dashboard', testInfo);

		await expectMobileMenuButtonVisible(page);

		const drawer = await openMobileDrawer(page);
		// Today and Workflows sit in the dock; the drawer holds the other practice sections.
		const dock = page.getByRole('navigation', { name: 'Mobile navigation' });
		for (const name of ['Today', 'Workflows']) {
			await expect(dock.getByRole('link', { name, exact: true })).toBeVisible();
		}
		for (const name of ['Matters', 'Contacts', 'Files']) {
			await expect(drawer.getByRole('link', { name, exact: true })).toBeVisible();
		}
		await expect(drawer.getByRole('heading', { name: /finance|billing|accounting|reports/i })).toHaveCount(0);

		await drawer.getByRole('link', { name: 'Contacts', exact: true }).click();

		await expect(page).toHaveURL(/\/contacts/);
		await expect(page.getByRole('heading', { name: /contacts/i }).first()).toBeVisible();
		await expect(drawer).toBeHidden();
	});
});
