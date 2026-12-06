import { expect, test } from '@playwright/test';
import { DEMO_URL } from './utils';

test('all pinned SVAR widgets mount with local assets', async ({ page }) => {
	const errors: string[] = [];
	const external: string[] = [];
	page.on('pageerror', err => errors.push(err.message));
	page.on('request', request => {
		if (new URL(request.url()).hostname.endsWith('svar.dev')) external.push(request.url());
	});
	const response = await page.goto(DEMO_URL + '/dev/svar');
	// /dev/svar is a dev-only sample page. Production builds, which the demo suite runs
	// against, serve it as a 404, so this check runs only under `vite dev`.
	test.skip(response?.status() === 404, 'dev-only route; run against vite dev');
	const widgets = page.locator('section[data-testid] .svar-root');
	await expect(widgets).toHaveCount(12);
	for (const widget of await widgets.all()) {
		await expect.poll(() => widget.evaluate(el => !!el.textContent?.trim() || !!el.querySelector('input,button'))).toBe(true);
	}
	await expect(page.getByTestId('svar-svelte-kanban')).toContainText('Globex: lease review');
	await expect(page.getByTestId('svar-svelte-gantt')).toContainText('Due diligence');
	await expect(page.getByTestId('svar-svelte-comments')).toContainText('signed engagement letter');
	await expect(page.getByTestId('svar-svelte-tasklist')).toContainText('Conflict check');
	await expect(page.getByTestId('svar-svelte-filemanager')).toContainText('Matters');
	expect(errors).toEqual([]);
	expect(external).toEqual([]);
});
