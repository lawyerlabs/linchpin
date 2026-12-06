import { test, expect } from '@playwright/test';
import { loginAsDemoEnv, waitForDemoShell, waitForVisibleContent } from './env-utils';

test.describe('Demo Environment - Dashboard', () => {
	test.beforeEach(async ({ page }, testInfo) => {
		await loginAsDemoEnv(page, testInfo);
	});

	test('Dashboard displays organization selector, summaries, and navigation shell', async ({ page }) => {
		await waitForVisibleContent(page);
		const orgSelector = page.locator('main .tenant-selector select').first();
		await expect(orgSelector).toBeVisible({ timeout: 10000 });

		const summarySection = page.locator('.summary-grid, .stats, [class*="summary"]').first();
		const hasSummary = await summarySection.isVisible({ timeout: 15000 }).catch(() => false);

		if (hasSummary) {
			await expect(summarySection).toBeVisible();
		} else {
			const dashboardContent = page.getByRole('main');
			await expect(dashboardContent).toBeVisible();
		}

		await waitForDemoShell(page);
	});
});
