import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { expect, test, type Browser } from '@playwright/test';

const fixtureDir = process.env.FINANCE_HST_FIXTURE_DIR;
test.skip(!fixtureDir, 'Requires a disposable local EE fixture with an owner and independent reviewer');
test.use({ trace: 'off', video: 'off' });

async function openHST(browser: Browser, baseURL: string, firm: string, path: string, user: 'owner' | 'reviewer') {
	const credentials = JSON.parse(await readFile(join(path, user), 'utf8'));
	const context = await browser.newContext({ acceptDownloads: true });
	await context.addInitScript(({ access_token, refresh_token }) => {
		localStorage.setItem('remember_me', 'true');
		localStorage.setItem('access_token', access_token);
		localStorage.setItem('refresh_token', refresh_token);
	}, { access_token: credentials.access_token, refresh_token: credentials.refresh_token });
	const page = await context.newPage();
	const route = new URL('/finance/hst', baseURL);
	route.searchParams.set('tenant', firm);
	const [list] = await Promise.all([
		page.waitForResponse((r) => r.request().method() === 'GET' && r.url().endsWith('/tax/hst/workpapers')),
		page.goto(route.href)
	]);
	expect(list.status()).toBe(200);
	await expect(page.getByRole('heading', { name: 'GST/HST workpapers' })).toBeVisible();
	return { page, periods: await list.json() as { period_start: string; period_end: string }[] };
}

test('prepares, independently approves and downloads an HST workpaper', async ({ browser, baseURL }) => {
	// Fixture files are local data. Use two separate browser contexts for the two signed-in users.
	if (!baseURL || !['localhost', '127.0.0.1'].includes(new URL(baseURL).hostname)) {
		throw new Error('HST fixture requires a loopback frontend URL');
	}
	const path = fixtureDir!;
	const firm = (await readFile(join(path, 'firm'), 'utf8')).trim();
	const { page: owner, periods } = await openHST(browser, baseURL, firm, path, 'owner');
	const period = Array.from({ length: 12 }, (_, month) => ({
		start: new Date(Date.UTC(2025, month, 1)).toISOString().slice(0, 10),
		end: new Date(Date.UTC(2025, month + 1, 0)).toISOString().slice(0, 10)
	})).find((candidate) => !periods.some((existing) => existing.period_start <= candidate.end && existing.period_end >= candidate.start));
	expect(period, 'Fixture must have an unused 2025 period').toBeDefined();
	const { start, end } = period!;
	await owner.getByLabel('Period start').fill(start);
	await owner.getByLabel('Period end').fill(end);
	const [prepared] = await Promise.all([
		owner.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/tax/hst/workpapers')),
		owner.getByRole('button', { name: 'Prepare workpaper', exact: true }).click()
	]);
	expect(prepared.status()).toBe(201);
	const draft = await prepared.json();
	expect(draft).toMatchObject({ period_start: start, period_end: end, status: 'draft', flags: [] });
	await expect(owner.getByText('Another owner or administrator must approve this workpaper.')).toBeVisible();
	await expect(owner.getByRole('button', { name: 'Approve workpaper' })).toHaveCount(0);

	const { page: reviewer } = await openHST(browser, baseURL, firm, path, 'reviewer');
	const note = 'Independent browser review';
	await reviewer.getByRole('button', { name: `Review ${end}, version ${draft.version}` }).click();
	await reviewer.getByLabel('Approval note').fill(note);
	const [approval] = await Promise.all([
		reviewer.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith(`/workpapers/${draft.id}/approve`)),
		reviewer.getByRole('button', { name: 'Approve workpaper' }).click()
	]);
	expect(approval.status()).toBe(200);
	const approved = await approval.json();
	expect(approved.status).toBe('approved');
	expect(approved.reviewed_by).not.toBe(approved.prepared_by);
	await expect(reviewer.getByText(note)).toBeVisible();

	const [download, exported] = await Promise.all([
		reviewer.waitForEvent('download'),
		reviewer.waitForResponse((r) => r.url().endsWith(`/workpapers/${draft.id}/export`)),
		reviewer.getByRole('button', { name: 'Export CSV' }).click()
	]);
	expect(exported.status()).toBe(200);
	expect(download.suggestedFilename()).toBe(`hst-${start}-${end}-v${draft.version}.csv`);
	const csv = await readFile(await download.path(), 'utf8');
	expect(csv).toContain(`${start},${end},${draft.version},approved,regular`);
	expect(csv).toContain(note);
	expect(csv).toContain('return_line,amount');
});
