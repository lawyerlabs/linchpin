import { test, expect, type Page } from '@playwright/test';
import { ensureAuthenticated, getDemoCredentials, DEMO_URL, DEMO_API_URL, DEMO_CREDENTIALS } from './utils';

// ee only: the finance routes exist when the frontend is built with the ee edition link.
test.skip(process.env.FINANCE_E2E !== '1', 'Set FINANCE_E2E=1 against an ee build and ee API');

async function accessToken(page: Page): Promise<string> {
	const token = await page.evaluate(() => localStorage.getItem('access_token'));
	expect(token, 'logged-in session').toBeTruthy();
	return token as string;
}

async function openFinance(page: Page, path: string, tenantId: string) {
	await page.goto(`${DEMO_URL}/finance/${path}?tenant=${tenantId}`);
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
}

test('account → draft → post → trial balance → void', async ({ page }, testInfo) => {
	await ensureAuthenticated(page, testInfo);
	const { tenantId } = getDemoCredentials(testInfo);
	const run = Date.now().toString().slice(-6);
	const cash = { code: `1${run}`, name: `E2E Cash ${run}` };
	const revenue = { code: `4${run}`, name: `E2E Revenue ${run}` };

	await openFinance(page, 'accounts', tenantId);
	for (const [acct, type] of [[cash, 'ASSET'], [revenue, 'REVENUE']] as const) {
		await page.getByLabel('Code').fill(acct.code);
		await page.getByLabel('Name').fill(acct.name);
		await page.getByLabel('Type').selectOption(type);
		await page.getByRole('button', { name: 'Add account' }).click();
		await expect(page.getByRole('cell', { name: acct.name })).toBeVisible();
	}

	await openFinance(page, 'journal', tenantId);
	const description = `E2E rent ${run}`;
	await page.getByLabel('Date').fill('2026-12-01');
	await page.getByLabel('Description').fill(description);
	await page.getByLabel('Account for line 1').selectOption({ label: `${cash.code} ${cash.name}` });
	await page.locator('#line-debit-0').fill('125.50');
	await page.getByLabel('Account for line 2').selectOption({ label: `${revenue.code} ${revenue.name}` });
	await page.locator('#line-credit-1').fill('125.50');
	const created = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/modules/finance/journal-entries'));
	await page.getByRole('button', { name: 'Save entry' }).click();
	const entry = await (await created).json();
	expect(entry.status).toBe('DRAFT');
	const row = page.getByRole('row').filter({ hasText: description });
	await expect(row).toBeVisible();

	await row.getByLabel('Reason').fill('Approved for E2E');
	await row.getByRole('button', { name: `Post ${entry.entry_number}` }).click();
	await expect(row.getByRole('button', { name: `Void ${entry.entry_number}` })).toBeVisible();

	await openFinance(page, 'trial-balance', tenantId);
	const cashRow = page.getByRole('row').filter({ hasText: cash.name });
	await expect(cashRow).toContainText('125.50');
	await expect(page.getByText('Debits and credits do not balance')).toHaveCount(0);

	await openFinance(page, 'journal', tenantId);
	const posted = page.getByRole('row').filter({ hasText: description });
	await posted.getByLabel('Reason').fill('Reversed in E2E');
	await posted.getByRole('button', { name: `Void ${entry.entry_number}` }).click();
	await expect(posted.getByRole('button', { name: `Void ${entry.entry_number}` })).toHaveCount(0);

	// The reversal nets both new accounts to zero, so they leave the trial balance.
	await openFinance(page, 'trial-balance', tenantId);
	await expect(page.getByRole('cell', { name: 'Total' })).toBeVisible();
	await expect(page.getByRole('row').filter({ hasText: cash.name })).toHaveCount(0);
});

test('finance API refuses unauthenticated and cross-firm requests', async ({ page, request }, testInfo) => {
	await ensureAuthenticated(page, testInfo);
	await page.goto(`${DEMO_URL}/dashboard`);
	const own = getDemoCredentials(testInfo);
	const other = DEMO_CREDENTIALS.find((c) => c.tenantId !== own.tenantId)!;
	const path = (t: string) => `${DEMO_API_URL}/api/v1/tenants/${t}/modules/finance/reports/trial-balance`;
	const token = await accessToken(page);

	expect((await request.get(path(own.tenantId))).status()).toBe(401);
	expect((await request.get(path(own.tenantId), { headers: { Authorization: `Bearer ${token}` } })).status()).toBe(200);
	expect((await request.get(path(other.tenantId), { headers: { Authorization: `Bearer ${token}` } })).status()).toBe(403);
});
