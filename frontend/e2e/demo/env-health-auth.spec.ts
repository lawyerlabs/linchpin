import { test, expect } from '@playwright/test';
import { DEMO_API_URL as DEMO_API, DEMO_URL } from './utils';
import { loginAsDemoEnv } from './env-utils';

test.describe('Demo Environment - Health Checks', () => {
	test('verifies health, login form, authentication, and logout', async ({ page, request }) => {
		const response = await request.get(`${DEMO_API}/health`);
		expect(response.ok()).toBeTruthy();

		await page.goto(DEMO_URL);
		await expect(page).toHaveTitle(/linchpin/i);

		await page.goto(`${DEMO_URL}/login`);
		await page.waitForLoadState('domcontentloaded');
		await page.waitForLoadState('networkidle').catch(() => {});
		await expect(page.getByRole('heading', { name: /welcome|login|sign in/i })).toBeVisible();
		await expect(page.getByLabel(/email/i)).toBeVisible();
		await expect(page.locator('#password')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Sign In', exact: true })).toBeVisible();

		for (let attempt = 1; attempt <= 2; attempt += 1) {
			await page.getByLabel(/email/i).fill('invalid@example.com');
			await page.locator('#password').fill('wrongpassword');
			const loginResponsePromise = page
				.waitForResponse(
					(res) => res.request().method() === 'POST' && res.url().includes('/api/v1/auth/login'),
					{ timeout: 5000 }
				)
				.catch(() => null);
			await page.getByRole('button', { name: 'Sign In', exact: true }).click();
			const loginResponse = await loginResponsePromise;
			if (loginResponse) {
				expect(loginResponse.status()).toBe(401);
				break;
			}
			if (attempt === 2) {
				throw new Error(`Invalid login form did not submit to API (URL: ${page.url()})`);
			}
			await page.goto(`${DEMO_URL}/login`);
			await page.waitForLoadState('networkidle').catch(() => {});
		}

		const errorAlert = page.locator('.alert-error, [role="alert"]').first();
		await expect(errorAlert).toBeVisible({ timeout: 5000 });
		await expect(page).toHaveURL(/login/);

		await loginAsDemoEnv(page);
		await expect(page).toHaveURL(/dashboard/);
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();

		await page.getByRole('button', { name: 'Settings', exact: true }).click();
		const logoutButton = page.getByRole('button', { name: /logout|sign out/i }).first();
		await expect(logoutButton).toBeVisible();
		await logoutButton.click();
		await page.waitForURL(/login/, { timeout: 10000 });
		await expect(page).toHaveURL(/login/);
	});
});
