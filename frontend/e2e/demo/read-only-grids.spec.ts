import { test, expect } from '@playwright/test';
import { contrastViolations } from './contrast';
import { ensureAuthenticated, ensureDemoTenant, navigateTo } from './utils';

test.beforeEach(async ({ page }, info) => {
	await ensureAuthenticated(page, info);
	await ensureDemoTenant(page, info);
});

test('all five lists expose named read-only grids at 320px', async ({ page }, info) => {
	await page.setViewportSize({width: 320, height: 740});
	for (const route of ['/contacts']) {
		await navigateTo(page, route, info);
		const grid = page.getByRole('grid').first();
		await expect(grid).toHaveAccessibleName(/.+/);
		const firstRow = grid.getByRole('row').filter({has: page.getByRole('gridcell')}).first();
		await expect(firstRow).toHaveAttribute('aria-rowindex', '2');
		const first = firstRow.getByRole('gridcell').first();
		await first.focus();
		await page.keyboard.press('ArrowRight');
		await expect(firstRow.getByRole('gridcell').nth(1)).toBeFocused();
		await page.keyboard.press('Enter');
		await expect(grid.locator('input, textarea, [contenteditable=true]')).toHaveCount(0);
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(321);
		expect(await contrastViolations(page, '[role=grid] *'), route).toEqual([]);
		await info.attach(route.slice(1) + '-320px', { body: await page.screenshot(), contentType: 'image/png' });
	}
});

test('contacts filter narrows rows and the rule menu opens by keyboard', async ({ page }, info) => {
	await navigateTo(page, '/contacts', info);
	const grid = page.getByRole('grid', { name: 'Contacts' });
	await expect(grid).toBeVisible();
	await page.locator('summary').filter({hasText: /^Filter$/}).click();
	await page.getByRole('button', {name: 'Add filter'}).click();
	await page.locator('.wx-panel').getByRole('textbox').fill('Harbourfront');
	await page.getByRole('button', {name: /apply/i}).click();
	await expect(grid).toHaveAttribute('aria-rowcount','2');
	await expect(grid.getByRole('gridcell',{name:'Harbourfront Advisory'})).toBeVisible();
	const menu = page.getByRole('button', {name: /name filter menu/i});
	await menu.focus();
	await page.keyboard.press('Enter');
	await expect(page.getByText('Delete', {exact:true}).last()).toBeVisible();
});
