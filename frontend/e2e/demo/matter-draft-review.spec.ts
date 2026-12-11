import { expect, test } from '@playwright/test';
import { randomUUID } from 'node:crypto';

test('decide one exact draft from a two-matter client workspace', async ({ page, request, baseURL }) => {
	const apiURL = process.env.PUBLIC_API_URL;
	const loopback = (url: string) => ['localhost', '127.0.0.1', '[::1]'].includes(new URL(url).hostname);
	test.skip(!baseURL || !apiURL || !loopback(baseURL) || !loopback(apiURL), 'Provisions synthetic records on a disposable local stack');

	const api = apiURL + '/api/v1';
	const suffix = randomUUID();
	const credentials = { email: `review-${suffix}@example.com`, password: randomUUID() };
	await expect(await request.post(api + '/auth/register', {
		data: { ...credentials, name: 'Synthetic reviewer' }
	})).toBeOK();
	const login = await request.post(api + '/auth/login', { data: credentials });
	await expect(login).toBeOK();
	const tokens = await login.json();
	const headers = { Authorization: 'Bearer ' + tokens.access_token };
	const post = async (url: string, data: object) => {
		const response = await request.post(url, { headers, data });
		await expect(response).toBeOK();
		return response.json();
	};
	const tenant = await post(api + '/tenants', { name: 'Synthetic review firm', slug: 'review-' + suffix });
	const root = api + '/tenants/' + tenant.id;
	const client = await post(root + '/contacts', { name: 'Synthetic client', contact_type: 'CUSTOMER' });
	const createMatter = (name: string) => post(root + '/contacts/' + client.id + '/matters', { name });
	const first = await createMatter('Lease negotiation');
	const second = await createMatter('Incorporation');
	for (const [matter, reference] of [[first, 'LEASE'], [second, 'CORP']] as const) {
		await expect(await request.put(root + '/matters/' + matter.id + '/metadata', {
			headers, data: { reference, next_key_date: null, responsible_lawyer_id: null }
		})).toBeOK();
	}

	const board = await post(root + '/task-boards', { name: 'Drafting' });
	const column = (name: string, position: number, completed = false) =>
		post(root + '/task-boards/' + board.id + '/columns', { name, position, completed });
	const editing = await column('Drafting', 0);
	const review = await column('Review', 1);
	const done = await column('Approved', 2, true);
	for (const [matter, stageName] of [[first, 'Negotiation'], [second, 'Closing']] as const) {
		const stage = await column(stageName, matter.id === first.id ? 3 : 4);
		await post(root + '/matters/' + matter.id + '/tasks', {
			board_id: board.id, column_id: stage.id, title: matter.name, whole_matter: true
		});
	}
	const titles = ['Review lease rider', 'Review lease schedule'];
	const taskIds: string[] = [];
	for (const title of titles) {
		const task = await post(root + '/matters/' + first.id + '/tasks', {
			board_id: board.id, column_id: editing.id, title
		});
		taskIds.push(task.id);
		await post(root + '/tasks/' + task.id + '/drafts', {
			expected_version: 0, body: title + ' draft text', source_refs: ['Synthetic client instructions'],
			review_column_id: review.id, approved_column_id: done.id, changes_column_id: editing.id
		});
	}
	await page.addInitScript(({ access_token, refresh_token }) => {
		sessionStorage.setItem('access_token', access_token);
		sessionStorage.setItem('refresh_token', refresh_token);
	}, tokens);
	const actor = await request.get(api + '/me', { headers });
	await expect(actor).toBeOK();
	const reviewerId = (await actor.json()).id;
	const workspace = '/matters?tenant=' + tenant.id;
	await page.goto(workspace);
	const row = page.getByRole('row').filter({ hasText: first.name });
	const count = row.locator('a[href*="pending_review"]');
	const otherRow = page.getByRole('row').filter({ hasText: second.name });
	await expect(row).toContainText('Drafting › Negotiation');
	await expect(otherRow).toContainText('Drafting › Closing');
	await expect(count).toContainText('2');
	await page.goto('/settings?tenant=' + tenant.id);
	await page.getByRole('button', { name: 'Search workspace', exact: true }).click();
	const search = page.getByRole('dialog', { name: 'Search workspace' });
	await search.getByRole('combobox').fill(titles[0]);
	await search.getByRole('option').filter({ hasText: titles[0] }).click();
	await expect(page).toHaveURL(url => url.pathname === '/boards' &&
		url.searchParams.get('tenant') === tenant.id && url.searchParams.get('task') === taskIds[0]);
	const sheet = page.getByTestId('task-detail-sheet');
	await expect(sheet.getByText(titles[0] + ' draft text')).toBeVisible();
	await expect(sheet.getByText('Synthetic client instructions')).toBeVisible();
	const saved = page.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/tasks/' + taskIds[0] + '/review'));
	await sheet.getByRole('button', { name: 'Approve draft v1' }).click();
	const response = await saved;
	expect(response.status()).toBe(200);
	expect((await response.json()).decisions[0]).toMatchObject({ version: 1, decision: 'approve', reviewer_id: reviewerId });
	const moved = await request.get(root + '/tasks/' + taskIds[0], { headers });
	await expect(moved).toBeOK();
	expect((await moved.json()).column_id).toBe(done.id);
	await page.goto(workspace);
	await expect(count).toContainText('1');
	await expect(row).toContainText('Drafting › Negotiation');
	await expect(otherRow).toContainText('Drafting › Closing');
	await count.click();
	await expect(page.getByTestId('workflow-list-item-' + taskIds[1])).toBeVisible();
	await expect(page.getByTestId('workflow-list-item-' + taskIds[0])).toHaveCount(0);

	await page.setViewportSize({ width: 320, height: 568 });
	const dock = page.getByRole('navigation', { name: 'Mobile navigation' });
	await dock.getByRole('button', { name: 'Open navigation' }).press('Enter');
	await page.getByRole('dialog', { name: 'Workspace menu' }).getByRole('link', { name: 'Matters' }).press('Enter');
	await row.getByRole('link', { name: first.name, exact: true }).click();
	await expect(page.getByRole('heading', { name: first.name })).toBeVisible();
	await expect(page.getByText('Drafting › Negotiation', { exact: true })).toBeVisible();
	await page.locator('section[aria-labelledby="matter-tasks-heading"]').getByRole('link', { name: 'All tasks on the board' }).click();
	await expect(page).toHaveURL(new RegExp('/boards\\?.*matter=' + first.id));
	await expect(page.getByTestId('workflow-board-scroll')).toBeVisible();
});
