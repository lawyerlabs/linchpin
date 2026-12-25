import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import { ensureAuthenticated, getDemoCredentials, navigateTo } from './utils';

test('mobile dock exposes Workflows and keeps the workspace across navigation', async ({ page, request, baseURL }, testInfo) => {
	const apiURL = process.env.PUBLIC_API_URL;
	const loopback = (url: string) => ['localhost', '127.0.0.1', '[::1]'].includes(new URL(url).hostname);
	test.skip(!baseURL || !apiURL || !loopback(baseURL) || !loopback(apiURL), 'Provisions a second workspace on the disposable local API');

	await page.setViewportSize({ width: 320, height: 700 });
	await ensureAuthenticated(page, testInfo);
	await navigateTo(page, '/dashboard', testInfo);
	const { tenantId } = getDemoCredentials(testInfo);
	const dock = page.getByRole('navigation', { name: 'Mobile navigation' });
	await expect(dock.getByRole('link', { name: 'Today' })).toHaveAttribute('aria-current', 'page');
	await dock.getByRole('link', { name: 'Workflows' }).click();
	await expect(page).toHaveURL(new RegExp(`/boards\\?tenant=${tenantId}`));
	await expect(dock.getByRole('link', { name: 'Workflows' })).toHaveAttribute('aria-current', 'page');

	const trigger = dock.getByRole('button', { name: 'Open navigation' });
	await trigger.press('Enter');
	const menu = page.getByRole('dialog', { name: 'Workspace menu' });
	await expect(menu.getByRole('link', { name: 'Matters', exact: true })).toHaveAttribute('href', `/matters?tenant=${tenantId}`);
	await page.keyboard.press('Escape');
	await expect(menu).toBeHidden();
	await expect(trigger).toBeFocused();
	await trigger.click();
	await menu.getByRole('link', { name: 'Matters', exact: true }).click();
	await expect(page).toHaveURL(new RegExp(`/matters\\?tenant=${tenantId}`));
	await expect(menu).toBeHidden();

	const suffix = randomUUID();
	const tenantName = `Dock workspace ${suffix.slice(0, 8)}`;
	const token = await page.evaluate(() => sessionStorage.getItem('access_token') ?? localStorage.getItem('access_token'));
	expect(token).toBeTruthy();
	const created = await request.post(`${apiURL}/api/v1/tenants`, {
		headers: { Authorization: `Bearer ${token}` },
		data: { name: tenantName, slug: `dock-${suffix}` }
	});
	await expect(created).toBeOK();
	const { id: switchedId } = await created.json();
	await trigger.click();
	await menu.getByRole('button', { name: /Demo Company/ }).click();
	await page.getByRole('menuitem', { name: new RegExp(tenantName) }).click();
	await expect(menu).toBeHidden();
	await expect(page).toHaveURL(new RegExp(`tenant=${switchedId}`));
	await dock.getByRole('link', { name: 'Workflows' }).click();
	await expect(page).toHaveURL(new RegExp(`/boards\\?tenant=${switchedId}`));
});

test('Today wraps long references and both rails are reachable on a narrow dashboard', async ({ page }, testInfo) => {
	await page.setViewportSize({ width: 320, height: 800 });
	await ensureAuthenticated(page, testInfo);
	const { tenantId } = getDemoCredentials(testInfo);
	const matterIds = ['matter-a', 'matter-b', 'matter-c'];
	await page.addInitScript(({ tenantId, matterIds }) => {
		localStorage.setItem(`recent-matters:${tenantId}`, JSON.stringify(matterIds));
	}, { tenantId, matterIds });
	await page.route(`**/api/v1/tenants/${tenantId}/matters`, (route) =>
		route.fulfill({ json: matterIds.map((id) => ({ id, name: id, client_name: 'Synthetic client' })) })
	);
	const longTitle = 'Closing' + '1234567890'.repeat(17);
	await page.route(`**/api/v1/tenants/${tenantId}/deadlines?*`, (route) =>
		route.fulfill({ json: { items: [{ id: 'task-a', title: longTitle, matter_id: matterIds[0] }], total: 1 } })
	);
	await page.route(`**/api/v1/tenants/${tenantId}/tasks?*`, (route) =>
		route.fulfill({ json: { items: [{ id: 'review-a', title: longTitle, matter_id: matterIds[0] }], total: 1 } })
	);
	await navigateTo(page, '/dashboard', testInfo);
	const panels = page.getByTestId('today-panels');
	await expect(panels.getByText(longTitle, { exact: true }).first()).toBeVisible();

	for (const width of [320, 390, 768, 1024]) {
		await page.setViewportSize({ width, height: 800 });
		await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
		for (const heading of ['Due & overdue', 'Waiting on me']) {
			await expect.poll(() => panels.getByRole('region', { name: heading }).evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
		}
	}

	await page.setViewportSize({ width: 320, height: 800 });
	for (const label of ['Recent matters']) {
		const rail = page.getByRole('region', { name: `${label} cards` });
		const next = page.getByRole('button', { name: `Next – ${label}` });
		await expect(next).toBeEnabled();
		await next.press('Enter');
		await expect.poll(() => rail.evaluate((el) => el.scrollLeft)).toBeGreaterThan(0);
		await rail.locator(':scope > *').last().scrollIntoViewIfNeeded();
		await expect.poll(() => rail.evaluate((el) => el.scrollWidth - el.clientWidth - el.scrollLeft)).toBeLessThanOrEqual(1);
	}

	await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
	const lastAction = page.getByTestId('today-quick-links').getByRole('link', { name: 'Contacts', exact: true });
	const chat = page.getByRole('button', { name: 'Ask', exact: true });
	await expect.poll(async () => {
		const [actionBounds, chatBounds] = await Promise.all([lastAction.boundingBox(), chat.boundingBox()]);
		return actionBounds && chatBounds ? actionBounds.y + actionBounds.height - chatBounds.y : Infinity;
	}).toBeLessThanOrEqual(1);
});
