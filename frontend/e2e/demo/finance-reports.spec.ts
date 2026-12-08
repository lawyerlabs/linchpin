import { test, expect } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { ensureAuthenticated, getDemoCredentials, DEMO_URL, DEMO_API_URL } from './utils';

test.skip(process.env.FINANCE_E2E !== '1', 'Requires an enabled EE Finance workspace');

test('aged invoice appears in the report and its downloads', async ({ page, request }, testInfo) => {
	await ensureAuthenticated(page, testInfo);
	const { tenantId } = getDemoCredentials(testInfo);
	await page.goto(`${DEMO_URL}/finance/reports?tenant=${tenantId}`);
	await expect(page.getByRole('table', { name: 'Aged receivables' })).toBeVisible();
	const token = await page.evaluate(() => localStorage.getItem('access_token'));
	const headers = { Authorization: `Bearer ${token}` };
	const base = `${DEMO_API_URL}/api/v1/tenants/${tenantId}`;
	const name = 'Report client ' + Date.now();
	const contact = await request.post(base + '/contacts', { headers, data: { name, contact_type: 'CUSTOMER' } });
	expect(contact.status()).toBe(201);
	const invoice = await request.post(base + '/modules/finance/invoices', {
		headers, data: { invoice_type: 'SALES', contact_id: (await contact.json()).id, issue_date: '2026-03-01',
			due_date: '2026-03-15', lines: [{ description: 'Consultation', quantity: '1', unit_price: '100', tax_code: 'HST13' }] }
	});
	expect(invoice.status()).toBe(201);
	const sent = await request.post(base + '/modules/finance/invoices/' + (await invoice.json()).id + '/send', { headers });
	expect(sent.status()).toBe(200);
	await page.getByLabel('As of').fill('2026-04-01');
	await expect(page.getByText('2026-04-01 · CAD', { exact: true })).toBeVisible();
	await expect(page.getByRole('row').filter({ hasText: name }).getByRole('cell').nth(2)).toHaveText('113.00');
	for (const format of ['csv', 'pdf', 'xlsx']) {
		const downloaded = page.waitForEvent('download');
		await page.getByRole('button', { name: 'Export ' + format.toUpperCase() }).click();
		const file = await downloaded;
		expect(file.suggestedFilename()).toBe('aged-receivables-2026-04-01.' + format);
		const bytes = await readFile((await file.path())!);
		if (format === 'csv') expect(bytes.toString()).toContain(name + ',0.00,113.00,');
		else if (format === 'pdf') expect(bytes.subarray(0, 5).toString()).toBe('%PDF-');
		else expect(bytes.subarray(0, 2).toString()).toBe('PK');
	}
	for (const [slug, label] of [['aged-payables', 'Aged payables'], ['cash-flow', 'Cash flow'], ['trial-balance', 'Trial balance'], ['balance-sheet', 'Balance sheet'], ['income-statement', 'Income statement'], ['general-ledger', 'General ledger']]) {
		await page.getByLabel('Report', { exact: true }).selectOption(slug);
		await expect(page.getByRole('heading', { name: label, exact: true })).toBeVisible();
	}
});
