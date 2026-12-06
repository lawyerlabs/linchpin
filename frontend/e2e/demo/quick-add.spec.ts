import { expect, test } from '@playwright/test';
import { randomUUID } from 'node:crypto';

test('phone quick add puts the open matter first and opens a new task on the chosen matter', async ({
	page,
	request,
	baseURL
}) => {
	const apiURL = process.env.PUBLIC_API_URL;
	const loopback = (url: string) => ['localhost', '127.0.0.1', '[::1]'].includes(new URL(url).hostname);
	test.skip(!baseURL || !apiURL || !loopback(baseURL) || !loopback(apiURL), 'Provisions synthetic records on a disposable local stack');

	const api = apiURL + '/api/v1';
	const suffix = randomUUID();
	const credentials = { email: `quick-add-${suffix}@example.com`, password: randomUUID() };
	await expect(await request.post(api + '/auth/register', { data: { ...credentials, name: 'Synthetic lawyer' } })).toBeOK();
	const login = await request.post(api + '/auth/login', { data: credentials });
	await expect(login).toBeOK();
	const tokens = await login.json();
	const headers = { Authorization: 'Bearer ' + tokens.access_token };
	const post = async (url: string, data: object) => {
		const response = await request.post(url, { headers, data });
		await expect(response).toBeOK();
		return response.json();
	};
	const tenant = await post(api + '/tenants', { name: 'Synthetic quick-add firm', slug: 'quick-' + suffix });
	const root = api + '/tenants/' + tenant.id;
	const client = await post(root + '/contacts', { name: 'Synthetic client', contact_type: 'CUSTOMER' });
	const lease = await post(root + '/contacts/' + client.id + '/matters', { name: 'Lease negotiation' });
	const shares = await post(root + '/contacts/' + client.id + '/matters', { name: 'Share purchase' });
	const board = await post(root + '/task-boards', { name: 'Drafting' });
	await post(root + '/task-boards/' + board.id + '/columns', { name: 'To do', position: 0, completed: false });

	await page.addInitScript(({ access_token, refresh_token }) => {
		sessionStorage.setItem('access_token', access_token);
		sessionStorage.setItem('refresh_token', refresh_token);
	}, tokens);
	await page.setViewportSize({ width: 320, height: 640 });

	// Open the second matter so it is the one on screen.
	await page.goto(`/matters/${shares.id}?tenant=${tenant.id}`);
	await expect(page.getByRole('heading', { level: 1, name: shares.name })).toBeVisible();

	const bar = page.getByRole('navigation', { name: 'Mobile navigation' });
	await bar.getByRole('button', { name: 'Open navigation' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Quick add' }).click();
	const sheet = page.getByRole('dialog', { name: 'Quick add' });
	const options = sheet.getByRole('list', { name: 'Matters' }).getByRole('link');
	await expect(options).toHaveCount(2);
	await expect(options.first()).toContainText(`Task on ${shares.name}`);
	await expect(options.nth(1)).toContainText(`Task on ${lease.name}`);
	expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(1);

	await sheet.getByRole('searchbox', { name: 'Find a matter' }).fill('lease');
	await expect(options).toHaveCount(1);
	await options.first().click();

	await expect(page).toHaveURL(new RegExp(`/boards\\?.*matter=${lease.id}`));
	const dialog = page.getByRole('dialog', { name: 'Create task' });
	await expect(dialog).toBeVisible();
	await dialog.getByLabel('Title').fill('Draft renewal notice');
	await dialog.getByRole('button', { name: 'Create task' }).click();
	await expect(dialog).toBeHidden();

	const tasks = await request.get(`${root}/matters/${lease.id}/tasks`, { headers });
	await expect(tasks).toBeOK();
	expect((await tasks.json()).items.map((task: { title: string }) => task.title)).toContain('Draft renewal notice');
});
