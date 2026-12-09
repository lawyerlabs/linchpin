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

// Uses a deterministic assistant response. The journal create/post calls still go to the demo API.
test('an assistant proposal is edited and confirmed as a draft before posting', async ({ page, request }, testInfo) => {
	await ensureAuthenticated(page, testInfo);
	const { tenantId } = getDemoCredentials(testInfo);
	const unique = Date.now().toString().slice(-7);
	const cash = { code: `1${unique}`, name: `Assistant cash ${unique}` };
	const revenue = { code: `4${unique}`, name: `Assistant revenue ${unique}` };

	await openFinance(page, 'accounts', tenantId);
	for (const [acct, type] of [[cash, 'ASSET'], [revenue, 'REVENUE']] as const) {
		await page.getByLabel('Code').fill(acct.code);
		await page.getByLabel('Name').fill(acct.name);
		await page.getByLabel('Type').selectOption(type);
		await page.getByRole('button', { name: 'Add account' }).click();
		await expect(page.getByRole('cell', { name: acct.name })).toBeVisible();
	}

	const tenantEndpoint = `**/api/v1/tenants/${tenantId}`;
	const auth = { Authorization: `Bearer ${await accessToken(page)}` };
	const tenantAPI = `${DEMO_API_URL}/api/v1/tenants/${tenantId}`;
	const assistantAPI = `${tenantAPI}/modules/assistant/chat`;
	const financeTurn = { agent: 'matter', finance_context: true, message: 'Suggest a draft' };
	const revoke = await request.put(tenantAPI, { headers: auth, data: { finance_assistant_provider: false } });
	expect(revoke.ok()).toBeTruthy();
	expect((await request.post(assistantAPI, { headers: auth, data: financeTurn })).status()).toBe(403);
	await page.goto(`${DEMO_URL}/settings/users?tenant=${tenantId}&tab=agents`);
	await expect(page.getByText('Finance sharing is off.')).toBeVisible({ timeout: 15000 });
	await page.getByRole('button', { name: 'Enable finance sharing' }).click();
	await page.getByRole('alertdialog').getByRole('button', { name: 'Enable finance sharing' }).click();
	await expect(page.getByText('Finance sharing is on.').first()).toBeVisible();
	await page.route(tenantEndpoint, async (route) => {
		if (route.request().method() !== 'GET') return route.fallback();
		const response = await route.fetch();
		await route.fulfill({ response, json: {
			...await response.json(), ai_enabled: true,
			chat_agents: [{ id: 'matter', name: 'Matter Assistant', description: '', enabled: true, available: true, starters: [] }],
		} });
	});
	const financeRequests: Record<string, unknown>[] = [];
	await page.route(`${tenantEndpoint}/modules/assistant/chat`, (route) => {
		financeRequests.push(route.request().postDataJSON());
		return route.fulfill({
			contentType: 'text/event-stream',
			body: `event: done\ndata: ${JSON.stringify({ text: 'Review the proposed entry in the journal.', journal_proposal: {
				entry_date: '2026-12-01', description: `Assistant proposal ${unique}`, reference: '',
				lines: [{ account_code: cash.code, debit: '25.00', credit: '0' }, { account_code: revenue.code, debit: '0', credit: '25.00' }],
			} })}\n\n`,
		});
	});

	const edited = `Reviewed proposal ${unique}`;
	const writes: string[] = [];
	page.on('request', (req) => {
		if (req.method() === 'POST' && req.url().includes('/modules/finance/journal-entries')) writes.push(req.url());
	});
	await openFinance(page, 'accounts', tenantId);
	await page.getByRole('button', { name: 'AI Assistant', exact: true }).click();
	await page.getByRole('button', { name: 'Finance mode' }).click();
	await page.getByRole('textbox', { name: /message/i }).fill('Suggest an entry for the rental payment.');
	await page.getByRole('button', { name: 'Send', exact: true }).click();
	await page.getByRole('button', { name: 'Review in Journal' }).click();
	await expect(page.getByRole('heading', { name: 'Journal entry proposal' })).toBeVisible();
	expect(financeRequests).toEqual([expect.objectContaining({ finance_context: true, history: [], save_conversation: false })]);
	expect(writes).toEqual([]);

	await page.getByLabel('Description').fill(edited);
	const created = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/modules/finance/journal-entries'));
	await page.getByRole('button', { name: 'Save draft' }).click();
	const create = await created;
	expect(create.status()).toBe(201);
	const entry = await create.json();
	expect(entry).toMatchObject({ status: 'DRAFT', description: edited });
	expect(writes).toHaveLength(1);

	const row = page.getByRole('row').filter({ hasText: edited });
	await row.getByLabel('Reason').fill('Reviewed the proposal.');
	const posted = page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`/journal-entries/${entry.id}/post`));
	await row.getByRole('button', { name: `Post ${entry.entry_number}` }).click();
	const post = await posted;
	expect(post.status()).toBe(200);
	expect(await post.json()).toMatchObject({ status: 'POSTED' });
	await expect(row).toContainText('POSTED');

	await page.goto(`${DEMO_URL}/settings/users?tenant=${tenantId}&tab=agents`);
	await page.getByRole('button', { name: 'Turn off finance sharing' }).click();
	await expect(page.getByText('Finance sharing is off.').first()).toBeVisible();
	expect((await request.post(assistantAPI, { headers: auth, data: financeTurn })).status()).toBe(403);
});
